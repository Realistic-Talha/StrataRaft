// Package bench orchestrates experiments: it builds a cluster description,
// starts every server and client as a separate OS process, injects faults,
// and aggregates the client measurements.
package bench

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"cdraft/internal/client"
	"cdraft/internal/config"
	"cdraft/internal/placement"
)

// Calibrated round-trip times (ms) between the paper's four cities. The paper
// does not publish them; they were inferred from the Raft bars of Figs. 8-11
// (e.g. Raft read latency with 80% of clients in one city gives RTT(BJ,SH) and
// RTT(BJ,GZ) directly). See REPORT.md, "Calibration".
var cityRTT = map[[2]string]float64{
	{"BJ", "SH"}: 24, {"BJ", "GZ"}: 33, {"BJ", "GY"}: 34,
	{"SH", "GZ"}: 24, {"SH", "GY"}: 28, {"GZ", "GY"}: 18,
}

const intraRTT = 0.5 // ms, inside one data centre

func RTT(a, b string) float64 {
	if a == b {
		return intraRTT
	}
	if v, ok := cityRTT[[2]string{a, b}]; ok {
		return v
	}
	return cityRTT[[2]string{b, a}]
}

type Fault struct {
	AtSec   float64 `json:"at_sec"`                // seconds after the measurement window starts
	What    string  `json:"what"`                  // gl-follower | gl | domain | gl-domain | all
	Restart float64 `json:"restart_sec,omitempty"` // restart the killed servers after this many seconds (0 = never)
}

type Run struct {
	Exp       string   `json:"exp"`
	Label     string   `json:"label"`
	Protocol  string   `json:"protocol"`
	Sites     []string `json:"sites"`
	Share     []int    `json:"threads"` // client threads per site
	ReadRatio float64  `json:"read_ratio"`
	Insert    bool     `json:"insert"`
	Faults    []Fault  `json:"faults,omitempty"`
	Records   int      `json:"records,omitempty"`  // override the record count
	Check     bool     `json:"check,omitempty"`    // record ops for the linearizability checker
	Adaptive  bool     `json:"adaptive,omitempty"` // CD-Raft/LeaseRaft: online placement (paper III-E)
	Phases    [][]int  `json:"phases,omitempty"`   // workload shift: per phase, threads per site
	PhaseSec  float64  `json:"phase_sec,omitempty"`
}

type Stats struct {
	N   int     `json:"n"`
	Avg float64 `json:"avg"`
	P50 float64 `json:"p50"`
	P99 float64 `json:"p99"`
}

type Result struct {
	Run
	GLSite     string       `json:"gl_site"`
	LeaseSites []string     `json:"lease_sites"`
	All        Stats        `json:"all"`
	Read       Stats        `json:"read"`
	Write      Stats        `json:"write"`
	PerSite    []Stats      `json:"per_site"`
	Throughput float64      `json:"throughput"`
	LocalReads int          `json:"local_reads"`
	Retries    int          `json:"retries"`
	Failed     int          `json:"failed"`
	Timeline   [][2]float64 `json:"timeline,omitempty"`
	WarmupSec  float64      `json:"warmup_sec"`
	ReplayMs   []float64    `json:"replay_ms,omitempty"`  // restart: time to load WAL
	CatchUpMs  []float64    `json:"catchup_ms,omitempty"` // restart: time until caught up with the leader
	Elections  []string     `json:"elections,omitempty"`
	Reps       int          `json:"reps"`
}

type Options struct {
	Exe      string
	WorkDir  string
	Warmup   time.Duration
	Duration time.Duration
	Records  int
	Jitter   float64
	Reps     int
	DataRoot string // where servers keep their WAL ("" = in-memory servers)
	port     int
}

func stats(v []float32) Stats {
	if len(v) == 0 {
		return Stats{}
	}
	s := make([]float64, len(v))
	sum := 0.0
	for i, x := range v {
		s[i] = float64(x)
		sum += s[i]
	}
	sort.Float64s(s)
	pct := func(p float64) float64 {
		i := int(math.Ceil(p*float64(len(s)))) - 1
		if i < 0 {
			i = 0
		}
		return s[i]
	}
	r := func(x float64) float64 { return math.Round(x*100) / 100 }
	return Stats{N: len(s), Avg: r(sum / float64(len(s))), P50: r(pct(0.5)), P99: r(pct(0.99))}
}

func leaderSite(sites []string) int {
	for _, want := range []string{"BJ", "SH"} {
		for i, s := range sites {
			if s == want {
				return i
			}
		}
	}
	return 0
}

// Build turns a Run into a cluster description (and chooses leader positions).
func Build(r Run, o *Options) *config.Cluster {
	N := len(r.Sites)
	c := &config.Cluster{Protocol: r.Protocol, Sites: r.Sites, JitterMs: o.Jitter,
		HeartbeatMs: 50, DomainElectionMs: 300, GlobalElectionMs: 800, LeaseMs: 1000}
	c.RTT = make([][]float64, N)
	oneWay := make([][]float64, N)
	for i := range r.Sites {
		c.RTT[i] = make([]float64, N)
		oneWay[i] = make([]float64, N)
		for j := range r.Sites {
			c.RTT[i][j] = RTT(r.Sites[i], r.Sites[j])
			if i != j {
				oneWay[i][j] = c.RTT[i][j] / 2
			}
		}
	}
	base := o.port
	for s := 0; s < N; s++ {
		for k := 0; k < 3; k++ {
			id := s*3 + k
			g := s
			if config.SingleGroup(r.Protocol) {
				g = 0
			}
			c.Nodes = append(c.Nodes, config.NodeInfo{ID: id, Site: s, Group: g, Addr: "127.0.0.1:" + strconv.Itoa(base+id)})
		}
		c.Clients = append(c.Clients, config.ClientInfo{ID: 1000 + s, Site: s, Addr: "127.0.0.1:" + strconv.Itoa(base+50+s), Threads: r.Share[s]})
	}
	W := make([]float64, N)
	R := make([]float64, N)
	share := r.Share
	if len(r.Phases) > 0 {
		share = r.Phases[0] // initial placement for the first phase
	}
	tot := 0
	for _, t := range share {
		tot += t
	}
	for i := range r.Sites {
		f := float64(share[i]) / float64(tot)
		W[i] = f * (1 - r.ReadRatio)
		R[i] = f * r.ReadRatio
	}
	ls := leaderSite(r.Sites)
	switch r.Protocol {
	case config.Raft, config.PigPaxos, config.Mencius:
		// Raft and PigPaxos: leader fixed in Beijing (else Shanghai), as in the
		// paper. Mencius has no leader; InitialDL is only used for reporting.
		c.Groups = 1
		c.InitialDL = []int{ls * 3}
		c.GLGroup = 0
	case config.GeoLM:
		z, _ := placement.BestGeoLM(oneWay, W, R, 3)
		c.Groups = 1
		c.InitialDL = []int{z * 3}
		c.GLGroup = 0
	case config.FR:
		c.Groups = N
		c.GLGroup = ls
	case config.CDRaft:
		c.Groups = N
		c.GLGroup, _ = placement.BestCDRaft(oneWay, W, R)
	case config.PRaft:
		c.Groups = N
		c.GLGroup, c.LeaseGroups, _ = placement.BestPRaft(oneWay, W, R)
	}
	if r.Adaptive && (r.Protocol == config.CDRaft || r.Protocol == config.PRaft) {
		// Tp = 100 x the cross-domain RTT, i.e. the RTT between the GL's domain
		// and its nearest other domain (paper IV-A / III-E).
		near := math.Inf(1)
		for j := range r.Sites {
			if j != c.GLGroup && c.RTT[c.GLGroup][j] < near {
				near = c.RTT[c.GLGroup][j]
			}
		}
		c.Adaptive, c.TpMs, c.MinGain = true, int(100*near), 0.10
	}
	if c.Groups > 1 {
		for g := 0; g < N; g++ {
			c.InitialDL = append(c.InitialDL, g*3)
		}
	}
	return c
}

func glSite(c *config.Cluster) int {
	return c.Nodes[c.InitialDL[c.GLGroup]].Site
}

// Execute runs one experiment point with real processes.
func Execute(r Run, o *Options) (*Result, error) {
	if o.port < 21000 || o.port > 25000 {
		o.port = 21000
	} else {
		o.port += 100
	}
	dir := filepath.Join(o.WorkDir, fmt.Sprintf("%s_%s_%s", r.Exp, r.Label, r.Protocol))
	os.MkdirAll(dir, 0o755)
	cfg := Build(r, o)
	cfgPath := filepath.Join(dir, "cluster.json")
	if err := cfg.Save(cfgPath); err != nil {
		return nil, err
	}

	records := o.Records
	if r.Records > 0 {
		records = r.Records
	}
	dataDir := ""
	if o.DataRoot != "" {
		dataDir = filepath.Join(o.DataRoot, filepath.Base(dir))
		os.RemoveAll(dataDir)
		defer os.RemoveAll(dataDir)
	}
	var (
		pmu      sync.Mutex
		procs    []*exec.Cmd
		nodeProc = map[int]*exec.Cmd{}
		logs     []*os.File
	)
	startNode := func(id int) error {
		lf, _ := os.OpenFile(filepath.Join(dir, fmt.Sprintf("node%d.log", id)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		args := []string{"node", "-config", cfgPath, "-id", strconv.Itoa(id), "-records", strconv.Itoa(records)}
		if dataDir != "" {
			args = append(args, "-data", filepath.Join(dataDir, fmt.Sprintf("node%d", id)))
		}
		cmd := exec.Command(o.Exe, args...)
		cmd.Stdout, cmd.Stderr = lf, lf
		if err := cmd.Start(); err != nil {
			return err
		}
		pmu.Lock()
		procs = append(procs, cmd)
		nodeProc[id] = cmd
		logs = append(logs, lf)
		pmu.Unlock()
		return nil
	}
	for _, n := range cfg.Nodes {
		os.Remove(filepath.Join(dir, fmt.Sprintf("node%d.log", n.ID)))
		if err := startNode(n.ID); err != nil {
			return nil, err
		}
	}
	defer func() {
		pmu.Lock()
		defer pmu.Unlock()
		for _, p := range procs {
			p.Process.Kill()
			p.Wait()
		}
		for _, l := range logs {
			l.Close()
		}
	}()
	time.Sleep(2 * time.Second) // servers load the table and connect

	// fault injection
	gl := cfg.InitialDL[cfg.GLGroup]
	glGroupSite := glSite(cfg)
	victims := func(what string) []int {
		switch what {
		case "gl-follower":
			return []int{glGroupSite*3 + 1}
		case "gl":
			return []int{gl}
		case "domain": // a whole domain that does not hold the GL
			s := (glGroupSite + 1) % len(r.Sites)
			return []int{s * 3, s*3 + 1, s*3 + 2}
		case "gl-domain":
			return []int{glGroupSite * 3, glGroupSite*3 + 1, glGroupSite*3 + 2}
		case "all":
			var all []int
			for _, n := range cfg.Nodes {
				all = append(all, n.ID)
			}
			return all
		}
		return nil
	}
	for _, f := range r.Faults {
		f := f
		go func() {
			time.Sleep(o.Warmup + time.Duration(f.AtSec*float64(time.Second)))
			vs := victims(f.What)
			for _, id := range vs {
				pmu.Lock()
				p := nodeProc[id]
				pmu.Unlock()
				p.Process.Kill()
				p.Wait()
			}
			if f.Restart > 0 {
				time.Sleep(time.Duration(f.Restart * float64(time.Second)))
				for _, id := range vs {
					startNode(id)
				}
			}
		}()
	}

	var wg sync.WaitGroup
	outs := make([]string, len(cfg.Clients))
	errs := make([]error, len(cfg.Clients))
	for i, ci := range cfg.Clients {
		outs[i] = filepath.Join(dir, fmt.Sprintf("client%d.json", ci.ID))
		if ci.Threads == 0 {
			continue
		}
		args := []string{"client", "-config", cfgPath, "-id", strconv.Itoa(ci.ID),
			"-read", strconv.FormatFloat(r.ReadRatio, 'f', 3, 64),
			"-records", strconv.Itoa(records),
			"-warmup", o.Warmup.String(), "-dur", o.Duration.String(), "-out", outs[i]}
		if r.Insert {
			args = append(args, "-insert")
		}
		if r.Check {
			args = append(args, "-check")
		}
		if len(r.Phases) > 0 {
			var ph []string
			for _, p := range r.Phases {
				ph = append(ph, strconv.Itoa(p[i]))
			}
			args = append(args, "-phases", strings.Join(ph, ","), "-phasedur", fmt.Sprintf("%.0fs", r.PhaseSec),
				"-dur", fmt.Sprintf("%.0fs", r.PhaseSec*float64(len(r.Phases))))
		}
		lf, _ := os.Create(filepath.Join(dir, fmt.Sprintf("client%d.log", ci.ID)))
		cmd := exec.Command(o.Exe, args...)
		cmd.Stdout, cmd.Stderr = lf, lf
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = cmd.Run()
		}(i)
	}
	wg.Wait()
	for i, e := range errs {
		if e != nil {
			return nil, fmt.Errorf("client %d: %v", i, e)
		}
	}

	res := &Result{Run: r, GLSite: r.Sites[glGroupSite], WarmupSec: o.Warmup.Seconds()}
	if config.SingleGroup(r.Protocol) {
		res.GLSite = r.Sites[cfg.Nodes[cfg.InitialDL[0]].Site]
	}
	for _, g := range cfg.LeaseGroups {
		res.LeaseSites = append(res.LeaseSites, r.Sites[g])
	}
	// The paper gives every client the same number of operations (8:1:1 in the
	// distribution experiment). Our clients are closed-loop, so a client near
	// the leader completes more operations; to weight sites as in the paper we
	// take from each site a number of samples proportional to its share.
	var siteAll, siteRd, siteWr [][]float32
	for i, ci := range cfg.Clients {
		if ci.Threads == 0 {
			res.PerSite = append(res.PerSite, Stats{})
			continue
		}
		b, err := os.ReadFile(outs[i])
		if err != nil {
			return nil, err
		}
		var cr client.Result
		if err := json.Unmarshal(b, &cr); err != nil {
			return nil, err
		}
		mine := interleave(cr.Reads, cr.Writes)
		siteAll = append(siteAll, mine)
		siteRd = append(siteRd, cr.Reads)
		siteWr = append(siteWr, cr.Writes)
		res.PerSite = append(res.PerSite, stats(mine))
		res.LocalReads += cr.LocalRds
		res.Retries += cr.Retries
		res.Failed += cr.Failed
		for b, v := range cr.Timeline {
			if b >= len(res.Timeline) {
				res.Timeline = append(res.Timeline, [2]float64{})
			}
			t := res.Timeline[b]
			n := t[0] + v[0]
			m := 0.0
			if n > 0 {
				m = (t[0]*t[1] + v[0]*v[1]) / n
			}
			res.Timeline[b] = [2]float64{n, math.Round(m*100) / 100}
		}
	}
	var w []int
	total := 0
	for _, ci := range cfg.Clients {
		if ci.Threads > 0 {
			w = append(w, ci.Threads)
			total += len(siteAll[len(w)-1])
		}
	}
	res.All, res.Read, res.Write = stats(weighted(siteAll, w)), stats(weighted(siteRd, w)), stats(weighted(siteWr, w))
	// recovery and election events from the server logs
	reNum := regexp.MustCompile(`\(([0-9.]+) ms\)|, ([0-9.]+) ms after restart`)
	for _, n := range cfg.Nodes {
		b, _ := os.ReadFile(filepath.Join(dir, fmt.Sprintf("node%d.log", n.ID)))
		for _, line := range strings.Split(string(b), "\n") {
			switch {
			case strings.Contains(line, "recovered from disk"):
				if m := reNum.FindStringSubmatch(line); m != nil {
					v, _ := strconv.ParseFloat(m[1], 64)
					res.ReplayMs = append(res.ReplayMs, v)
				}
			case strings.Contains(line, "caught up"):
				if m := reNum.FindStringSubmatch(line); m != nil {
					v, _ := strconv.ParseFloat(m[2], 64)
					res.CatchUpMs = append(res.CatchUpMs, v)
				}
			case strings.Contains(line, "became"):
				if len(line) > 16 {
					res.Elections = append(res.Elections, line[16:])
				}
			}
		}
	}
	measured := o.Duration.Seconds()
	if len(r.Phases) > 0 {
		measured = r.PhaseSec * float64(len(r.Phases))
	}
	res.Throughput = math.Round(float64(total)/measured*10) / 10
	if len(r.Faults) == 0 && len(r.Phases) == 0 {
		res.Timeline = nil
	}
	return res, nil
}

// interleave keeps reads and writes in the proportion they were issued.
func interleave(a, b []float32) []float32 {
	out := make([]float32, 0, len(a)+len(b))
	return append(append(out, a...), b...)
}

// weighted takes from site s floor(M*w_s) evenly spaced samples, M as large as
// possible, so every site contributes in proportion to its client share.
func weighted(sites [][]float32, w []int) []float32 {
	M := math.Inf(1)
	for s, v := range sites {
		if w[s] == 0 {
			continue
		}
		if m := float64(len(v)) / float64(w[s]); m < M {
			M = m
		}
	}
	if math.IsInf(M, 1) || M == 0 {
		return nil
	}
	var out []float32
	for s, v := range sites {
		k := int(M * float64(w[s]))
		for j := 0; j < k; j++ {
			out = append(out, v[j*len(v)/k])
		}
	}
	return out
}
