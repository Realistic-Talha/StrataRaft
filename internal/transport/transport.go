// Package transport is a TCP message layer with emulated wide-area delays.
//
// Every endpoint (server or client) belongs to a site. A message from site s to
// site d is held for RTT[s][d]/2 (+ jitter) before it is written to the socket,
// so cross-domain messages experience the configured one-way delay while
// intra-domain messages see only the (small) diagonal delay. Delivery per link
// is FIFO, as with TCP.
package transport

import (
	"bufio"
	"encoding/gob"
	"log"
	"math"
	"math/rand"
	"net"
	"sync"
	"time"

	"cdraft/internal/proto"
)

const sleepSlack = 500 * time.Microsecond

type Endpoint struct {
	ID   int
	Site int
	Addr string
}

type Net struct {
	self   Endpoint
	eps    map[int]Endpoint
	rtt    [][]float64
	jitter float64

	In chan *proto.Msg

	mu    sync.Mutex
	links map[int]*link
	rng   *rand.Rand
	ln    net.Listener
}

type item struct {
	at time.Time
	m  *proto.Msg
}

type link struct {
	q    chan item
	last time.Time
}

func New(self Endpoint, eps []Endpoint, rtt [][]float64, jitter float64) (*Net, error) {
	n := &Net{
		self:   self,
		eps:    map[int]Endpoint{},
		rtt:    rtt,
		jitter: jitter,
		In:     make(chan *proto.Msg, 1<<16),
		links:  map[int]*link{},
		rng:    rand.New(rand.NewSource(time.Now().UnixNano() + int64(self.ID))),
	}
	for _, e := range eps {
		n.eps[e.ID] = e
	}
	ln, err := net.Listen("tcp", self.Addr)
	if err != nil {
		return nil, err
	}
	n.ln = ln
	go n.accept()
	return n, nil
}

func (n *Net) accept() {
	for {
		c, err := n.ln.Accept()
		if err != nil {
			return
		}
		if tc, ok := c.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		go func(c net.Conn) {
			defer c.Close()
			dec := gob.NewDecoder(bufio.NewReaderSize(c, 1<<16))
			for {
				m := &proto.Msg{}
				if err := dec.Decode(m); err != nil {
					return
				}
				n.In <- m
			}
		}(c)
	}
}

func (n *Net) delay(to Endpoint) time.Duration {
	if to.Site == n.self.Site {
		return 0 // intra-domain: real localhost latency (below the emulation precision)
	}
	ms := n.rtt[n.self.Site][to.Site] / 2
	if n.jitter > 0 {
		ms += math.Abs(n.rng.NormFloat64()) * n.jitter
	}
	return time.Duration(ms * float64(time.Millisecond))
}

// Send queues m for delivery to endpoint `to`. The caller must not modify m
// afterwards (the same message may be sent to several destinations).
func (n *Net) Send(to int, m *proto.Msg) {
	ep, ok := n.eps[to]
	if !ok {
		return
	}
	if to == n.self.ID {
		n.In <- m
		return
	}
	n.mu.Lock()
	l := n.links[to]
	if l == nil {
		l = &link{q: make(chan item, 1<<15)}
		n.links[to] = l
		go n.run(ep, l)
	}
	at := time.Now().Add(n.delay(ep))
	if at.Before(l.last) {
		at = l.last // keep the link FIFO
	}
	l.last = at
	n.mu.Unlock()
	select {
	case l.q <- item{at, m}:
	default: // queue overflow: drop, like a congested network
	}
}

func (n *Net) run(ep Endpoint, l *link) {
	var (
		conn     net.Conn
		bw       *bufio.Writer
		enc      *gob.Encoder
		nextDial time.Time
	)
	for it := range l.q {
		// time.Sleep overshoots by ~0.5 ms on Windows; compensate.
		if d := time.Until(it.at) - sleepSlack; d > 0 {
			time.Sleep(d)
		}
		if conn == nil {
			if time.Now().Before(nextDial) {
				continue // peer considered down: drop
			}
			c, err := net.DialTimeout("tcp", ep.Addr, 200*time.Millisecond)
			if err != nil {
				nextDial = time.Now().Add(300 * time.Millisecond)
				continue
			}
			if tc, ok := c.(*net.TCPConn); ok {
				tc.SetNoDelay(true)
			}
			conn = c
			bw = bufio.NewWriterSize(c, 1<<16)
			enc = gob.NewEncoder(bw)
		}
		err := enc.Encode(it.m)
		if err == nil {
			err = bw.Flush()
		}
		if err != nil {
			conn.Close()
			conn = nil
			nextDial = time.Now().Add(300 * time.Millisecond)
		}
	}
}

func init() { log.SetFlags(log.Lmicroseconds) }
