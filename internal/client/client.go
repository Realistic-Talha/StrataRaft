// Package client is a YCSB-style closed-loop load generator.
//
// One client process runs in each site (as in the paper: one client node per
// domain) with several worker threads. Keys follow a (scrambled) Zipfian
// distribution with theta = 0.99, keys are 16 bytes and values 1 KB.
package client

import (
	"encoding/json"
	"hash/fnv"
	"math"
	"math/rand"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"cdraft/internal/config"
	"cdraft/internal/node"
	"cdraft/internal/proto"
	"cdraft/internal/transport"
)

type Params struct {
	ReadRatio float64
	Insert    bool // YCSB "Load": insert-only
	Records   int
	Warmup    time.Duration
	Duration  time.Duration
	Timeout   time.Duration
	Out       string
	Check     bool          // record every operation for the linearizability checker
	Phases    []int         // optional: active threads per phase (workload shift)
	PhaseDur  time.Duration // length of each phase
}

// OpRec is one completed operation (for the linearizability checker). Times
// are wall-clock nanoseconds; all processes run on one machine, one clock.
type OpRec struct {
	Key  string `json:"k"`
	Read bool   `json:"r"`
	Val  uint64 `json:"v"` // write: value id written; read: value id returned
	Inv  int64  `json:"i"`
	Resp int64  `json:"c"`
}

type Result struct {
	Site     int          `json:"site"`
	Reads    []float32    `json:"reads"`
	Writes   []float32    `json:"writes"`
	LocalRds int          `json:"local_reads"`
	Retries  int          `json:"retries"`
	Failed   int          `json:"failed"`
	Timeline [][2]float64 `json:"timeline"` // per 100 ms bin since start: {ops, mean latency ms}
	Seconds  float64      `json:"seconds"`
}

type Client struct {
	cfg   *config.Cluster
	me    config.ClientInfo
	net   *transport.Net
	group int

	mu      sync.Mutex
	waiters map[uint64]chan *proto.Msg
	seq     atomic.Uint64
	glHint  atomic.Int64
	dlHint  atomic.Int64
	rr      atomic.Uint64
}

func New(cfg *config.Cluster, id int) (*Client, error) {
	c := &Client{cfg: cfg, waiters: map[uint64]chan *proto.Msg{}}
	var eps []transport.Endpoint
	for _, n := range cfg.Nodes {
		eps = append(eps, transport.Endpoint{ID: n.ID, Site: n.Site, Addr: n.Addr})
	}
	for _, ci := range cfg.Clients {
		eps = append(eps, transport.Endpoint{ID: ci.ID, Site: ci.Site, Addr: ci.Addr})
		if ci.ID == id {
			c.me = ci
		}
	}
	t, err := transport.New(transport.Endpoint{ID: id, Site: c.me.Site, Addr: c.me.Addr}, eps, cfg.RTT, cfg.JitterMs)
	if err != nil {
		return nil, err
	}
	c.net = t
	c.group = cfg.GroupOfSite(c.me.Site)
	c.glHint.Store(int64(cfg.InitialDL[cfg.GLGroup]))
	if cfg.Groups > 1 {
		c.dlHint.Store(int64(cfg.InitialDL[c.group]))
	} else {
		c.dlHint.Store(-1)
	}
	go c.recv()
	return c, nil
}

func (c *Client) recv() {
	for m := range c.net.In {
		if m.Type != proto.MClientResp {
			continue
		}
		if m.GLeader >= 0 && !m.Local {
			c.glHint.Store(int64(m.GLeader))
		}
		if c.cfg.Groups > 1 && m.Leader >= 0 && m.Leader < len(c.cfg.Nodes) && c.cfg.Nodes[m.Leader].Site == c.me.Site {
			c.dlHint.Store(int64(m.Leader)) // only a Domain Leader answers from my site
		}
		c.mu.Lock()
		ch := c.waiters[m.Req]
		delete(c.waiters, m.Req)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

// LeaseRaft clients send reads to their local DL: it answers if it holds a
// lease (the lease set can change at run time) and forwards to the GL if not.
func (c *Client) localReads() bool {
	return c.cfg.Protocol == config.PRaft
}

func (c *Client) target(op proto.Op, attempt int) int {
	if attempt%2 == 1 {
		// after a timeout try some other server; it forwards to the leader it knows
		i := c.rr.Add(1)
		return c.cfg.Nodes[int(i)%len(c.cfg.Nodes)].ID
	}
	if c.cfg.Protocol == config.Mencius {
		// Mencius: every server leads its own slots, so a client uses the
		// servers of its own domain (spread over them); after a timeout, any.
		var local []int
		for _, nd := range c.cfg.Nodes {
			if nd.Site == c.me.Site {
				local = append(local, nd.ID)
			}
		}
		i := int(c.rr.Add(1))
		if attempt%2 == 0 && len(local) > 0 {
			return local[i%len(local)]
		}
		return c.cfg.Nodes[i%len(c.cfg.Nodes)].ID
	}
	if attempt == 0 && c.cfg.Protocol == config.PRaft {
		// LeaseRaft: reads go to the local lease holder; writes go to the local DL,
		// which announces the write intent and forwards it to the GL.
		if op == proto.OpPut || c.localReads() {
			if d := c.dlHint.Load(); d >= 0 {
				return int(d)
			}
		}
	}
	return int(c.glHint.Load())
}

// nextLocal moves the Domain Leader hint to the next server of our site after
// the hinted one stopped answering; a follower forwards to its current DL, and
// the DL's first local answer corrects the hint.
func (c *Client) nextLocal(dead int) {
	var local []int
	for _, nd := range c.cfg.Nodes {
		if nd.Site == c.me.Site {
			local = append(local, nd.ID)
		}
	}
	for i, id := range local {
		if id == dead {
			c.dlHint.CompareAndSwap(int64(dead), int64(local[(i+1)%len(local)]))
			return
		}
	}
}

// Do performs one operation and returns (ok, local, retries).
func (c *Client) Do(op proto.Op, key string, val []byte, timeout time.Duration) (*proto.Msg, int) {
	start := time.Now()
	for attempt := 0; time.Since(start) < 15*time.Second; attempt++ {
		req := c.seq.Add(1)<<8 | uint64(c.me.ID&0xff)
		ch := make(chan *proto.Msg, 1)
		c.mu.Lock()
		c.waiters[req] = ch
		c.mu.Unlock()
		to := c.target(op, attempt)
		c.net.Send(to, &proto.Msg{Type: proto.MClientReq, From: c.me.ID, Op: op, Key: key, Val: val,
			Client: c.me.ID, Req: req, Site: c.me.Site})
		t := time.NewTimer(timeout)
		select {
		case r := <-ch:
			t.Stop()
			return r, attempt
		case <-t.C:
			c.mu.Lock()
			delete(c.waiters, req)
			c.mu.Unlock()
			if int64(to) == c.dlHint.Load() {
				c.nextLocal(to)
			}
		}
	}
	return nil, 0
}

// ---------------------------------------------------------------- Zipfian (YCSB)

type zipf struct {
	n                        int
	theta, alpha, zetan, eta float64
	items                    float64
	half                     float64
}

// newScrambledZipf reproduces YCSB's ScrambledZipfianGenerator: a Zipfian
// over 10^10 items (theta 0.99, precomputed zeta 26.469...) whose output is
// FNV-hashed onto the record space.
func newScrambledZipf(records int) *zipf {
	const itemCount = 10000000000
	z := &zipf{n: records, theta: 0.99, zetan: 26.46902820178302, items: itemCount}
	zeta2 := 1 + 1/math.Pow(2, 0.99)
	z.alpha = 1 / (1 - z.theta)
	z.eta = (1 - math.Pow(2/float64(itemCount), 1-z.theta)) / (1 - zeta2/z.zetan)
	z.half = 1 + math.Pow(0.5, z.theta)
	return z
}

func newZipf(n int, theta float64) *zipf {
	zeta := func(k int) float64 {
		s := 0.0
		for i := 1; i <= k; i++ {
			s += 1 / math.Pow(float64(i), theta)
		}
		return s
	}
	z := &zipf{n: n, theta: theta}
	z.zetan = zeta(n)
	zeta2 := zeta(2)
	z.alpha = 1 / (1 - theta)
	z.eta = (1 - math.Pow(2/float64(n), 1-theta)) / (1 - zeta2/z.zetan)
	z.half = 1 + math.Pow(0.5, theta)
	return z
}

func (z *zipf) next(r *rand.Rand) int {
	u := r.Float64()
	uz := u * z.zetan
	var v int
	switch {
	case uz < 1:
		v = 0
	case uz < z.half:
		v = 1
	default:
		n := float64(z.n)
		if z.items > 0 {
			n = z.items
		}
		v = int(n * math.Pow(z.eta*u-z.eta+1, z.alpha))
	}
	// scramble so that hot keys are spread over the key space (YCSB "zipfian")
	h := fnv.New64a()
	var b [8]byte
	for i := 0; i < 8; i++ {
		b[i] = byte(v >> (8 * i))
	}
	h.Write(b[:])
	return int(h.Sum64() % uint64(z.n))
}

// ---------------------------------------------------------------- run

func (c *Client) Run(p Params) error {
	threads := c.me.Threads
	z := newScrambledZipf(p.Records)
	val := make([]byte, 1024)
	rand.Read(val)

	var ops []OpRec
	type sample struct {
		at   time.Duration
		lat  float64
		read bool
	}
	var (
		mu       sync.Mutex
		samples  []sample
		retries  int
		failed   int
		local    int
		insertNo atomic.Int64
	)
	start := time.Now()
	end := start.Add(p.Warmup + p.Duration)
	var wg sync.WaitGroup
	for t := 0; t < threads; t++ {
		wg.Add(1)
		go func(t int) {
			defer wg.Done()
			r := rand.New(rand.NewSource(time.Now().UnixNano() + int64(c.me.ID*1000+t)))
			for time.Now().Before(end) {
				if len(p.Phases) > 0 {
					ph := 0
					if el := time.Since(start) - p.Warmup; el > 0 {
						ph = int(el / p.PhaseDur)
					}
					if ph >= len(p.Phases) {
						ph = len(p.Phases) - 1
					}
					if t >= p.Phases[ph] {
						time.Sleep(10 * time.Millisecond)
						continue
					}
				}
				read := !p.Insert && r.Float64() < p.ReadRatio
				var key string
				if p.Insert {
					key = node.KeyName(p.Records + int(insertNo.Add(1))*16 + c.me.ID%16)
				} else {
					key = node.KeyName(z.next(r))
				}
				op := proto.OpPut
				var v []byte = val
				var id uint64
				if p.Check && !read {
					// unique value id: client id in the top bits, a sequence below
					id = uint64(c.me.ID)<<40 | uint64(insertNo.Add(1))
					v = make([]byte, 1024)
					copy(v, val)
					for b := 0; b < 8; b++ {
						v[b] = byte(id >> (8 * b))
					}
				}
				if read {
					op, v = proto.OpGet, nil
				}
				t0 := time.Now()
				resp, att := c.Do(op, key, v, p.Timeout)
				t1 := time.Now()
				lat := float64(t1.Sub(t0).Microseconds()) / 1000
				mu.Lock()
				if p.Check && resp != nil {
					rec := OpRec{Key: key, Read: read, Val: id, Inv: t0.UnixNano(), Resp: t1.UnixNano()}
					if read {
						rec.Val = 0
						for b := 0; b < 8 && b < len(resp.Val); b++ {
							rec.Val |= uint64(resp.Val[b]) << (8 * b)
						}
					}
					ops = append(ops, rec)
				}
				retries += att
				if resp == nil {
					failed++
				} else {
					samples = append(samples, sample{time.Since(start), lat, read})
					if resp.Local {
						local++
					}
				}
				mu.Unlock()
			}
		}(t)
	}
	wg.Wait()

	res := Result{Site: c.me.Site, Retries: retries, Failed: failed, LocalRds: local, Seconds: p.Duration.Seconds()}
	bins := int((p.Warmup+p.Duration)/(100*time.Millisecond)) + 1
	cnt := make([]float64, bins)
	sum := make([]float64, bins)
	for _, s := range samples {
		b := int(s.at / (100 * time.Millisecond))
		if b < bins {
			cnt[b]++
			sum[b] += s.lat
		}
		if s.at < p.Warmup {
			continue
		}
		if s.read {
			res.Reads = append(res.Reads, float32(s.lat))
		} else {
			res.Writes = append(res.Writes, float32(s.lat))
		}
	}
	for b := 0; b < bins; b++ {
		m := 0.0
		if cnt[b] > 0 {
			m = sum[b] / cnt[b]
		}
		res.Timeline = append(res.Timeline, [2]float64{cnt[b], math.Round(m*100) / 100})
	}
	if p.Check {
		b, _ := json.Marshal(ops)
		os.WriteFile(p.Out+".ops", b, 0o644)
	}
	f, err := os.Create(p.Out)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(res)
}
