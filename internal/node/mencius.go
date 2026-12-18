package node

// Mencius (Mao, Junqueira, Marzullo, OSDI'08): a multi-leader state machine
// replication protocol built from one instance of Coordinated Paxos per log
// slot. Slot i is coordinated by server i mod N, so every server is the leader
// of its own slots and a client always talks to a server in its own domain.
//
//   - A server with a client request proposes it in its next own slot
//     (ACCEPT to all). An acceptor stores it durably and replies ACCEPT-OK.
//     With a majority the slot is chosen and the coordinator tells everyone.
//   - Rule 1 (skipping): a server that sees an ACCEPT for slot k gives up all
//     of its own unused slots below k: it proposes no-ops there (SKIP), which
//     every server learns as chosen at once - in Coordinated Paxos only the
//     coordinator may propose a value in its slot while it is alive.
//   - Commands, reads included, execute in slot order, so a slot can execute
//     only when every lower slot is chosen or skipped. A client is answered by
//     the server it contacted once its command has executed.
//
// The commit latency is therefore max(majority round trip, round trip to the
// farthest server that has to skip), Mencius' known behaviour across a WAN.
//
// Reads use a per-key quorum read-index instead of a log slot: the server asks
// every server for the highest slot in which it accepted a write of the key,
// and with a majority of replies (its own included) waits until it has
// executed that slot, then answers from its own state. A write that completed
// before the read began was accepted by a majority, so at least one reply
// covers its slot: the read is linearizable and costs one round trip to the
// nearest majority, like a Raft leader's read. (The original Mencius orders
// reads in the log like writes; the paper's Mencius read latencies are close
// to Raft's, so its prototype also serves reads without a log slot.)
//
// Durability: accepted values and skips are written to the WAL and fsynced
// before ACCEPT-OK / SKIP leave (group commit, like the other protocols); the
// coordinator counts itself only after its own fsync. WAL records reuse the
// entry layout with the slot number in Term.
//
// Failure handling (revocation, Section 4.3 of the Mencius paper): when a
// server stays silent for revokeAfter, the live server with the lowest id
// runs Paxos with a higher ballot for every unfinished slot of the silent
// server: phase 1 learns any value it may have had accepted, phase 2 gets a
// majority to accept that value or a no-op. Revoked servers are revoked in
// blocks ahead of the execution point so the others keep making progress.

import (
	"log"
	"time"

	"cdraft/internal/config"
	"cdraft/internal/proto"
	"cdraft/internal/storage"
	"cdraft/internal/transport"
)

const (
	slotNone = iota
	slotAccepted
	slotChosen
)

const (
	mHeartbeat  = 50 * time.Millisecond
	revokeAfter = 800 * time.Millisecond
	revokeBlock = 64 // slots of a silent server revoked per round
)

type mslot struct {
	e      proto.Entry
	state  int
	noop   bool
	ballot uint64 // highest ballot accepted (0 = the coordinator's own proposal)
	acks   map[int]bool
	mine   bool
	client int
	req    uint64
	// revocation (phase 1 replies at the revoker)
	prom    map[int]bool
	bestB   uint64
	bestE   *proto.Entry
	bestNop bool
	revB    uint64
}

type Mencius struct {
	cfg     *config.Cluster
	id, N   int
	net     *transport.Net
	st      *storage.Store
	walSeq  uint64
	kv      map[string][]byte
	slots   map[uint64]*mslot
	nextOwn uint64
	exec    uint64 // next slot to execute
	outbox  []outMsg
	ownWait []uint64 // own proposals waiting for our fsync
	maj     int

	heard    map[int]time.Time
	promised map[uint64]uint64 // slot -> highest promised ballot (revocation)
	revoked  map[int]uint64    // silent server -> slots below this are being revoked
	ballot   uint64

	keySlot map[string]uint64 // highest slot+1 with an accepted write of the key
	rseq    uint64
	reads   map[uint64]*mread
}

type mread struct {
	client int
	req    uint64
	key    string
	acks   map[int]bool
	target uint64
	ready  bool
}

func NewMencius(cfg *config.Cluster, id, preload int, dataDir string) *Mencius {
	m := &Mencius{cfg: cfg, id: id, N: len(cfg.Nodes), kv: map[string][]byte{}, slots: map[uint64]*mslot{},
		nextOwn: uint64(id), heard: map[int]time.Time{}, promised: map[uint64]uint64{}, revoked: map[int]uint64{},
		reads: map[uint64]*mread{}, keySlot: map[string]uint64{}}
	m.maj = m.N/2 + 1
	val := make([]byte, 1024)
	for i := 0; i < preload; i++ {
		m.kv[KeyName(i)] = val
	}
	if dataDir != "" {
		st, _, _, existed, err := storage.Open(dataDir)
		if err != nil {
			log.Fatalf("node %d: storage: %v", id, err)
		}
		if existed {
			log.Printf("node %d: Mencius restart from disk is not supported; starting empty", id)
		}
		m.st = st
	}
	now := time.Now().Add(3 * time.Second) // start-up grace
	for _, nd := range cfg.Nodes {
		m.heard[nd.ID] = now
	}
	return m
}

func (m *Mencius) Attach(t *transport.Net) { m.net = t }

func (m *Mencius) owner(k uint64) int { return int(k % uint64(m.N)) }

func (m *Mencius) slot(k uint64) *mslot {
	s := m.slots[k]
	if s == nil {
		s = &mslot{}
		m.slots[k] = s
	}
	return s
}

func (m *Mencius) wal(k uint64, e *proto.Entry, noop bool) {
	if m.st == nil {
		return
	}
	m.walSeq++
	r := proto.Entry{Term: k, Index: m.walSeq, Op: proto.OpNoop}
	if !noop && e != nil {
		r = *e
		r.Term, r.Index = k, m.walSeq
	}
	m.st.Append(&r)
}

func (m *Mencius) send(to int, msg *proto.Msg) { // after the next fsync
	msg.From = m.id
	m.outbox = append(m.outbox, outMsg{to, msg})
}

func (m *Mencius) bcastNow(msg *proto.Msg) {
	msg.From = m.id
	for _, nd := range m.cfg.Nodes {
		if nd.ID != m.id {
			m.net.Send(nd.ID, msg)
		}
	}
}

func (m *Mencius) bcastDurable(msg *proto.Msg) {
	for _, nd := range m.cfg.Nodes {
		if nd.ID != m.id {
			m.send(nd.ID, msg)
		}
	}
}

func (m *Mencius) Run() {
	tick := time.NewTicker(5 * time.Millisecond)
	lastHB := time.Now()
	for {
		select {
		case msg := <-m.net.In:
			m.handle(msg)
			for i := 0; i < 128; i++ {
				select {
				case msg := <-m.net.In:
					m.handle(msg)
					continue
				default:
				}
				break
			}
		case <-tick.C:
			if time.Since(lastHB) >= mHeartbeat {
				lastHB = time.Now()
				// heartbeat = "skip nothing", tells the others we are alive and
				// how far our own slots go (lets them execute past us when idle)
				m.bcastNow(&proto.Msg{Type: proto.MMSkip, Match: m.nextOwn, LastIndex: m.nextOwn})
			}
			m.revokeTick()
		}
		if m.st != nil {
			if err := m.st.Sync(); err != nil {
				log.Fatalf("node %d: fsync: %v", m.id, err)
			}
		}
		for _, k := range m.ownWait { // our own vote counts once it is durable
			if s := m.slots[k]; s != nil && s.state == slotAccepted {
				m.ack(k, s, m.id)
			}
		}
		m.ownWait = m.ownWait[:0]
		m.execute()
		for _, o := range m.outbox {
			m.net.Send(o.to, o.m)
		}
		m.outbox = m.outbox[:0]
	}
}

func (m *Mencius) handle(msg *proto.Msg) {
	if msg.From >= 0 && msg.From < m.N {
		m.heard[msg.From] = time.Now()
	}
	switch msg.Type {
	case proto.MClientReq:
		m.onClient(msg)
	case proto.MMAccept:
		m.onAccept(msg)
	case proto.MMAcceptOK:
		if s := m.slots[msg.Index]; s != nil && s.state == slotAccepted && msg.Term == s.ballot {
			m.ack(msg.Index, s, msg.From)
		}
	case proto.MMCommit:
		m.onCommit(msg)
	case proto.MMSkip:
		m.onSkip(msg.From, msg.Match, msg.LastIndex)
	case proto.MMPrepare:
		m.onPrepare(msg)
	case proto.MMPromise:
		m.onPromise(msg)
	case proto.MMReadIdx:
		m.net.Send(msg.From, &proto.Msg{Type: proto.MMReadIdxOK, From: m.id, Req: msg.Req, Index: m.keySlot[msg.Key]})
	case proto.MMReadIdxOK:
		if r := m.reads[msg.Req]; r != nil && !r.ready {
			r.acks[msg.From] = true
			if msg.Index > r.target {
				r.target = msg.Index
			}
			if len(r.acks) >= m.maj {
				r.ready = true
			}
		}
	}
}

// ---------------------------------------------------------------- normal case

func (m *Mencius) seen(k uint64, e *proto.Entry) {
	if e.Op == proto.OpPut && k+1 > m.keySlot[e.Key] {
		m.keySlot[e.Key] = k + 1
	}
}

func (m *Mencius) onClient(msg *proto.Msg) {
	if msg.Op == proto.OpGet {
		m.rseq++
		m.reads[m.rseq] = &mread{client: msg.Client, req: msg.Req, key: msg.Key, acks: map[int]bool{m.id: true}, target: m.keySlot[msg.Key]}
		m.bcastNow(&proto.Msg{Type: proto.MMReadIdx, Req: m.rseq, Key: msg.Key})
		return
	}
	k := m.nextOwn
	m.nextOwn += uint64(m.N)
	e := proto.Entry{Op: msg.Op, Key: msg.Key, Val: msg.Val, Client: msg.Client, Req: msg.Req, Origin: msg.Site}
	m.seen(k, &e)
	s := m.slot(k)
	s.e, s.state, s.mine, s.client, s.req = e, slotAccepted, true, msg.Client, msg.Req
	s.acks = map[int]bool{}
	m.wal(k, &e, false)
	m.ownWait = append(m.ownWait, k)
	// ACCEPT leaves at once; our own acceptance counts after our fsync
	m.bcastNow(&proto.Msg{Type: proto.MMAccept, Index: k, Entries: []proto.Entry{e}})
}

func (m *Mencius) onAccept(msg *proto.Msg) {
	k := msg.Index
	if k < m.exec || msg.Term < m.promised[k] {
		return // already executed, or revocation in progress with a higher ballot
	}
	m.seen(k, &msg.Entries[0])
	s := m.slot(k)
	if s.state != slotChosen {
		s.e, s.state, s.ballot, s.noop = msg.Entries[0], slotAccepted, msg.Term, msg.Entries[0].Op == proto.OpNoop
		m.wal(k, &s.e, s.noop)
	}
	m.send(msg.From, &proto.Msg{Type: proto.MMAcceptOK, Index: k, Term: msg.Term})
	m.skipBelow(k)
}

// Rule 1: give up our own unused slots below k.
func (m *Mencius) skipBelow(k uint64) {
	if m.nextOwn >= k {
		return
	}
	from := m.nextOwn
	for m.nextOwn < k {
		s := m.slot(m.nextOwn)
		if s.state != slotChosen {
			s.state, s.noop = slotChosen, true
			m.wal(m.nextOwn, nil, true)
		}
		m.nextOwn += uint64(m.N)
	}
	m.bcastDurable(&proto.Msg{Type: proto.MMSkip, Match: from, LastIndex: m.nextOwn})
}

// onSkip: server `who` will never propose in its slots in [from, to).
func (m *Mencius) onSkip(who int, from, to uint64) {
	if from >= to {
		return
	}
	n := uint64(m.N)
	k := from - from%n + uint64(who)
	if k < from {
		k += n
	}
	if k < m.exec {
		k += (m.exec - k + n - 1) / n * n
	}
	for ; k < to; k += n {
		s := m.slot(k)
		if s.state != slotChosen {
			s.state, s.noop = slotChosen, true
		}
	}
}

func (m *Mencius) ack(k uint64, s *mslot, from int) {
	if s.acks == nil {
		s.acks = map[int]bool{}
	}
	s.acks[from] = true
	if len(s.acks) >= m.maj {
		s.state = slotChosen
		m.bcastNow(&proto.Msg{Type: proto.MMCommit, Index: k, Entries: []proto.Entry{s.e}, Success: s.noop})
	}
}

func (m *Mencius) onCommit(msg *proto.Msg) {
	s := m.slot(msg.Index)
	if s.state == slotChosen {
		return
	}
	s.state = slotChosen
	if len(msg.Entries) > 0 {
		s.e = msg.Entries[0]
	}
	s.noop = msg.Success || s.e.Op == proto.OpNoop
}

func (m *Mencius) execute() {
	defer m.answerReads()
	for {
		s := m.slots[m.exec]
		if s == nil || s.state != slotChosen {
			return
		}
		if !s.noop {
			var val []byte
			switch s.e.Op {
			case proto.OpPut:
				m.kv[s.e.Key] = s.e.Val
			case proto.OpGet:
				val = m.kv[s.e.Key]
			}
			if s.mine && s.client > 0 && s.e.Client == s.client && s.e.Req == s.req {
				m.net.Send(s.client, &proto.Msg{Type: proto.MClientResp, From: m.id, Client: s.client, Req: s.req,
					OK: true, Val: val, Leader: m.id, GLeader: -1, Index: m.exec})
			}
		}
		delete(m.slots, m.exec)
		delete(m.promised, m.exec)
		m.exec++
	}
}

// ---------------------------------------------------------------- revocation

func (m *Mencius) revokeTick() {
	now := time.Now()
	// the lowest-id live server is responsible for revoking
	for _, nd := range m.cfg.Nodes {
		if nd.ID == m.id {
			break
		}
		if now.Sub(m.heard[nd.ID]) < revokeAfter {
			return
		}
	}
	for _, nd := range m.cfg.Nodes {
		q := nd.ID
		if q == m.id || now.Sub(m.heard[q]) < revokeAfter {
			delete(m.revoked, q)
			continue
		}
		// keep a block of q's slots ahead of the execution point revoked
		if m.revoked[q] > m.exec+uint64(revokeBlock*m.N)/2 {
			continue
		}
		start := m.revoked[q]
		if start < m.exec {
			start = m.exec
		}
		end := start + uint64(revokeBlock*m.N)
		m.revoked[q] = end
		m.ballot++
		b := m.ballot<<8 | uint64(m.id+1)
		if start == m.exec {
			log.Printf("node %d: revoking slots of silent server %d from %d", m.id, q, start)
		}
		n := uint64(m.N)
		for k := start - start%n + uint64(q); k < end; k += n {
			if k < start {
				continue
			}
			s := m.slot(k)
			if s.state == slotChosen {
				continue
			}
			s.revB, s.prom, s.bestB, s.bestE, s.bestNop = b, map[int]bool{}, 0, nil, false
			m.promised[k] = b
			if s.state == slotAccepted {
				e := s.e
				s.bestE, s.bestB, s.bestNop = &e, s.ballot, s.noop
			}
			s.prom[m.id] = true
			m.bcastNow(&proto.Msg{Type: proto.MMPrepare, Index: k, Term: b})
		}
	}
}

func (m *Mencius) onPrepare(msg *proto.Msg) {
	k := msg.Index
	if msg.Term <= m.promised[k] {
		return
	}
	m.promised[k] = msg.Term
	r := &proto.Msg{Type: proto.MMPromise, Index: k, Term: msg.Term}
	if s := m.slots[k]; s != nil && s.state != slotNone {
		r.Entries = []proto.Entry{s.e}
		r.Match = s.ballot
		r.Success = s.noop
		r.OK = s.state == slotChosen
	} else if k < m.exec {
		return // already executed here; the revoker will learn it from others
	}
	m.send(msg.From, r)
}

func (m *Mencius) onPromise(msg *proto.Msg) {
	s := m.slots[msg.Index]
	if s == nil || s.revB != msg.Term || s.state == slotChosen || s.prom == nil {
		return
	}
	s.prom[msg.From] = true
	if len(msg.Entries) > 0 && (s.bestE == nil || msg.Match >= s.bestB || msg.OK) {
		e := msg.Entries[0]
		s.bestE, s.bestB, s.bestNop = &e, msg.Match, msg.Success
	}
	if len(s.prom) == m.maj {
		// phase 2: propose the highest-ballot value seen, else a no-op
		e := proto.Entry{Op: proto.OpNoop}
		if s.bestE != nil && !s.bestNop {
			e = *s.bestE
		}
		s.e, s.state, s.ballot, s.noop, s.mine = e, slotAccepted, msg.Term, e.Op == proto.OpNoop, false
		s.acks = map[int]bool{}
		m.wal(msg.Index, &e, s.noop)
		m.ownWait = append(m.ownWait, msg.Index)
		m.bcastNow(&proto.Msg{Type: proto.MMAccept, Index: msg.Index, Term: msg.Term, Entries: []proto.Entry{e}})
	}
}

func (m *Mencius) answerReads() {
	for id, r := range m.reads {
		if r.ready && m.exec >= r.target {
			m.net.Send(r.client, &proto.Msg{Type: proto.MClientResp, From: m.id, Client: r.client, Req: r.req,
				OK: true, Val: m.kv[r.key], Leader: m.id, GLeader: -1})
			delete(m.reads, id)
		}
	}
}
