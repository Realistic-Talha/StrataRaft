// Package node implements one replica of the key-value store.
//
// The same code runs four protocols:
//
//   - raft:   classic Raft. All servers form ONE group; its leader is the
//     "global leader". Commit = majority of all servers.
//   - fr:     CD-Raft with Fast Return only (Global Leader fixed like Raft).
//   - cdraft: CD-Raft (Wang et al. 2026): one Domain Leader (DL) per domain,
//     one of them is the Global Leader (GL). An entry is committed once it is
//     on a majority of the GL's domain AND a majority of one other domain.
//     Fast Return: the DL of the client's domain answers the client as soon as
//     its own domain has a majority and the GL has told it that the GL domain
//     has a majority, i.e. one cross-domain round trip.
//   - praft:  our extension. Selected Domain Leaders hold a read lease granted
//     by the GL and serve linearizable reads locally. To make that safe an
//     entry is only committed / acknowledged once every valid lease holder has
//     received it ("received" = in its log), so a lease holder always knows
//     about every write that may already be visible somewhere else.
//
// Reads (all protocols) use a per-key read index: a read of key k waits until
// the latest log entry for k that the serving node knows about is applied.
// This is the ReadIndex idea restricted to one key; linearizability is a local
// (per-object) property, so it is linearizable as a whole.
package node

import (
	"fmt"
	"log"
	"math/rand"
	"sort"
	"strings"
	"time"

	"cdraft/internal/config"
	"cdraft/internal/proto"
	"cdraft/internal/storage"
	"cdraft/internal/transport"
)

type role int

const (
	follower role = iota
	candidate
	leader
)

type pending struct {
	client int
	req    uint64
}

type readReq struct {
	client  int
	req     uint64
	key     string
	need    uint64
	local   bool
	since   time.Time
	site    int
	intents []reqKey // LeaseRaft: intents for key present when the read arrived
}

type reqKey struct {
	c int
	r uint64
}

// intentTTL bounds how long a write intent stays meaningful: the GL refuses to
// order a write announced more than intentTTL ago, counts intent acks only
// for 2*intentTTL, and holders forget intents after 3*intentTTL.
const intentTTL = 3 * time.Second

type Node struct {
	cfg      *config.Cluster
	id       int
	group    int
	site     int
	net      *transport.Net
	rng      *rand.Rand
	raft     bool // classic Raft mode (single group): raft, geolm, pigpaxos
	pig      bool // PigPaxos relaying (pigpaxos.go)
	pigBuf   map[int][]*proto.Msg
	relays   map[uint64]*relayBatch
	batchSeq uint64
	praft    bool

	members []int       // nodes of my group (incl. me)
	groupOf map[int]int // node -> group
	others  []int       // nodes outside my group

	// ---- in-domain Raft state
	dTerm    uint64
	dVoted   int
	dRole    role
	dLeader  int
	dHeard   time.Time
	dTimeout time.Duration
	dVotes   map[int]bool
	// Pre-Vote (Raft thesis 9.6): before raising its term a server asks
	// whether it could win. Servers that hear from a leader refuse, so a
	// server that merely missed the new leader cannot depose it.
	preVoting bool
	preVotes  map[int]bool
	next      map[int]uint64
	match     map[int]uint64
	lastAck   map[int]time.Time

	// ---- global state (CD-Raft / LeaseRaft)
	gTerm      uint64
	gVoted     int
	gLeader    int
	gHeard     time.Time
	gTimeout   time.Duration
	gVotes     map[int]bool
	gCand      bool
	dlOf       map[int]int    // group -> its DL as known
	gNext      map[int]uint64 // GL: per group
	gMatch     map[int]uint64
	gAck       map[int]uint64 // GL: per group, index on a majority of that group
	gMatched   uint64         // DL: highest index known to match the current GL
	glMaj      uint64         // DL: GL domain majority index (current gTerm)
	sentGLMaj  uint64
	sentGMaj   uint64
	sentCommit uint64

	// ---- log / state machine
	log        []proto.Entry // log[0] is a sentinel
	commit     uint64
	applied    uint64
	kv         map[string][]byte
	lastKeyIdx map[string]uint64

	pendWrites map[uint64]pending // replies owed on commit (GL / Raft leader)
	frPend     []uint64           // DL: Fast Return candidates (indexes)
	reads      []readReq

	// ---- LeaseRaft leases
	leaseUntil    time.Time
	leaseGTerm    uint64
	lastLeaseReq  time.Time
	holders       map[int]time.Time // GL: lease holder node -> expiry
	recvIdx       map[int]uint64    // receipt index from holders (GL and DLs)
	holderList    []int             // DL: holders as last told by the GL
	glCommitAfter time.Time
	leaseDur      time.Duration

	// ---- LeaseRaft write intents
	intents    map[string]map[reqKey]time.Time // holder: key -> announced, not yet in log
	seenReq    map[reqKey]uint64               // holder: requests already in the log
	gIntentAck map[reqKey]map[int]bool         // GL: holders that acked an intent
	dIntentAck map[reqKey]map[int]bool         // origin DL: holders that acked an intent

	hb time.Duration

	cTerm, cIndex uint64 // conflict info of the last failed append

	// ---- durability
	st        *storage.Store
	durable   uint64 // highest log index forced to disk
	lastHS    storage.HardState
	outbox    []outMsg
	restarted bool
	catchUp   uint64 // commit index seen first after a restart
	startedAt time.Time
	termStart uint64 // index of the current leader's first entry (its no-op)

	// ---- online placement (adaptive.go)
	leaseSet         []int // LeaseRaft: groups whose DL should hold a read lease
	winW, winR       []float64
	lastCnt          map[int]uint64
	localReads       uint64
	rttMine          map[int]float64
	rttRows          map[int][]float64
	lastPing         time.Time
	lastDecision     time.Time
	transferTo       int
	transferGroup    int
	transferLease    []int
	transferSent     bool
	transferDeadline time.Time
	held             []*proto.Msg
	seedHolders      map[int]time.Time
	seedLease        []int
	lastStatus       time.Time
}

type outMsg struct {
	to int
	m  *proto.Msg
}

// New creates a replica. dataDir == "" runs without persistence (in-memory).
func New(cfg *config.Cluster, id int, preload int, dataDir string) *Node {
	n := &Node{
		cfg:          cfg,
		id:           id,
		raft:         cfg.Protocol == config.Raft || cfg.Protocol == config.GeoLM || cfg.Protocol == config.PigPaxos,
		pig:          cfg.Protocol == config.PigPaxos,
		pigBuf:       map[int][]*proto.Msg{},
		relays:       map[uint64]*relayBatch{},
		praft:        cfg.Protocol == config.PRaft,
		groupOf:      map[int]int{},
		dVoted:       -1,
		dLeader:      -1,
		gVoted:       -1,
		gLeader:      -1,
		next:         map[int]uint64{},
		match:        map[int]uint64{},
		lastAck:      map[int]time.Time{},
		dlOf:         map[int]int{},
		gNext:        map[int]uint64{},
		gMatch:       map[int]uint64{},
		gAck:         map[int]uint64{},
		log:          []proto.Entry{{}},
		kv:           map[string][]byte{},
		lastKeyIdx:   map[string]uint64{},
		pendWrites:   map[uint64]pending{},
		holders:      map[int]time.Time{},
		recvIdx:      map[int]uint64{},
		intents:      map[string]map[reqKey]time.Time{},
		seenReq:      map[reqKey]uint64{},
		gIntentAck:   map[reqKey]map[int]bool{},
		dIntentAck:   map[reqKey]map[int]bool{},
		leaseSet:     append([]int{}, cfg.LeaseGroups...),
		winW:         make([]float64, cfg.Groups),
		winR:         make([]float64, cfg.Groups),
		lastCnt:      map[int]uint64{},
		rttMine:      map[int]float64{},
		rttRows:      map[int][]float64{},
		transferTo:   -1,
		lastDecision: time.Now(),
		hb:           time.Duration(cfg.HeartbeatMs) * time.Millisecond,
		leaseDur:     time.Duration(cfg.LeaseMs) * time.Millisecond,
		rng:          rand.New(rand.NewSource(time.Now().UnixNano() + int64(id)*7919)),
	}
	for _, ni := range cfg.Nodes {
		n.groupOf[ni.ID] = ni.Group
		if ni.ID == id {
			n.group, n.site = ni.Group, ni.Site
		}
	}
	for _, ni := range cfg.Nodes {
		if ni.Group == n.group {
			n.members = append(n.members, ni.ID)
		} else {
			n.others = append(n.others, ni.ID)
		}
	}
	// YCSB load phase: every replica starts from the same pre-loaded table.
	val := make([]byte, 1024)
	for i := 0; i < preload; i++ {
		n.kv[KeyName(i)] = val
	}

	n.startedAt = time.Now()
	if dataDir != "" {
		st, hs, lg, existed, err := storage.Open(dataDir)
		if err != nil {
			log.Fatalf("node %d: storage: %v", id, err)
		}
		n.st = st
		if existed {
			// Crash recovery: terms, votes and the log come back from disk; the
			// commit index and the state machine are rebuilt once a leader tells
			// us what is committed (standard Raft).
			n.restarted = true
			n.dTerm, n.dVoted, n.gTerm, n.gVoted = hs.DTerm, hs.DVoted, hs.GTerm, hs.GVoted
			n.lastHS = hs
			n.log = lg
			n.durable = n.last()
			for i := uint64(1); i <= n.last(); i++ {
				if e := n.log[i]; e.Op == proto.OpPut {
					n.lastKeyIdx[e.Key] = i
				}
			}
			n.dLeader, n.gLeader = -1, -1
			// dlOf keeps the configured DLs as hints; Announce messages and
			// NotDL redirects correct them.
			for g, dl := range cfg.InitialDL {
				n.dlOf[g] = dl
			}
			now := time.Now()
			n.dHeard, n.gHeard = now, now
			n.resetDomainTimer()
			n.resetGlobalTimer()
			log.Printf("node %d: recovered from disk: %d log entries, dterm %d, gterm %d (%.0f ms)",
				id, n.last(), n.dTerm, n.gTerm, float64(time.Since(n.startedAt).Microseconds())/1000)
			return n
		}
	}

	// Bootstrap: term 1 with the configured leaders (avoids a random initial
	// election, exactly as the paper fixes the initial leader positions).
	n.dTerm, n.gTerm = 1, 1
	n.dLeader = cfg.InitialDL[n.group]
	for g, dl := range cfg.InitialDL {
		n.dlOf[g] = dl
	}
	n.gLeader = cfg.InitialDL[cfg.GLGroup]
	if n.dLeader == id {
		n.becomeDL(false)
	}
	if !n.raft && n.gLeader == id {
		n.becomeGL(false)
	}
	// Start-up grace: processes start one after another, so early heartbeats
	// are lost. Do not start elections during the first seconds.
	now := time.Now().Add(3 * time.Second)
	n.dHeard, n.gHeard = now, now
	n.resetDomainTimer()
	n.resetGlobalTimer()
	return n
}

func KeyName(i int) string {
	// 16-byte keys, as in the paper
	const digits = "0123456789"
	b := []byte("user000000000000")
	for p := len(b) - 1; p >= 4 && i > 0; p-- {
		b[p] = digits[i%10]
		i /= 10
	}
	return string(b)
}

func (n *Node) Attach(t *transport.Net) { n.net = t }

// ---------------------------------------------------------------- helpers

func (n *Node) last() uint64     { return uint64(len(n.log) - 1) }
func (n *Node) lastTerm() uint64 { return n.log[n.last()].Term }
func (n *Node) isDL() bool       { return n.dRole == leader }
func (n *Node) isGL() bool       { return n.dRole == leader && n.gLeader == n.id }
func (n *Node) curTerm() uint64 {
	if n.raft {
		return n.dTerm
	}
	return n.gTerm
}

func (n *Node) resetDomainTimer() {
	b := n.cfg.DomainElectionMs
	n.dTimeout = time.Duration(b+n.rng.Intn(b)) * time.Millisecond
}
func (n *Node) resetGlobalTimer() {
	b := n.cfg.GlobalElectionMs
	n.gTimeout = time.Duration(b+n.rng.Intn(b/2+1)) * time.Millisecond
}

// send transmits a message. Messages that promise something about our durable
// state (acknowledgements, votes, replies to clients, receipt notices) are
// queued and leave only after the next fsync (see persist/flush). Replication
// and notification messages leave at once: as in the Raft thesis (10.2.1), a
// leader may send entries before writing them itself, because it counts
// itself in a majority only up to its durable index.
func (n *Node) send(to int, m *proto.Msg) {
	m.From = n.id
	switch m.Type {
	case proto.MAppendResp, proto.MVote, proto.MVoteResp, proto.MGVote, proto.MGVoteResp,
		proto.MClientResp, proto.MRecv, proto.MIntentAck:
		n.outbox = append(n.outbox, outMsg{to, m})
	default:
		n.net.Send(to, m)
	}
}

// persist forces new log records and a changed hard state to disk.
func (n *Node) persist() {
	if n.st == nil {
		n.durable = n.last()
		return
	}
	hs := storage.HardState{DTerm: n.dTerm, DVoted: n.dVoted, GTerm: n.gTerm, GVoted: n.gVoted}
	if hs != n.lastHS {
		if err := n.st.SaveHardState(hs); err != nil {
			log.Fatalf("node %d: hard state: %v", n.id, err)
		}
		n.lastHS = hs
	}
	if err := n.st.Sync(); err != nil {
		log.Fatalf("node %d: wal: %v", n.id, err)
	}
	n.durable = n.last()
}

func (n *Node) flush() {
	for _, o := range n.outbox {
		if o.to == n.id {
			n.relayAck(o.m) // PigPaxos: the relay's own (now durable) reply
			continue
		}
		n.net.Send(o.to, o.m)
	}
	n.outbox = n.outbox[:0]
}

func (n *Node) upToDate(lastTerm, lastIndex uint64) bool {
	if lastTerm != n.lastTerm() {
		return lastTerm > n.lastTerm()
	}
	return lastIndex >= n.last()
}

// ---------------------------------------------------------------- main loop

func (n *Node) Run() {
	tick := time.NewTicker(5 * time.Millisecond)
	lastHB := time.Now()
	for {
		select {
		case m := <-n.net.In:
			n.handle(m)
			for i := 0; i < 128; i++ { // drain a batch, then do bookkeeping once
				select {
				case m := <-n.net.In:
					n.handle(m)
					continue
				default:
				}
				break
			}
		case <-tick.C:
			n.tick()
			if time.Since(lastHB) >= n.hb {
				lastHB = time.Now()
				n.heartbeat()
			}
		}
		n.flushRelay() // PigPaxos: one message per site
		n.persist()    // group commit: one fsync for the whole batch
		n.progress()   // may now count our own entries up to n.durable
		n.flushRelay()
		n.flush() // replies, acks and votes leave only after the fsync
	}
}

func (n *Node) handle(m *proto.Msg) {
	switch m.Type {
	case proto.MClientReq:
		n.onClient(m)
	case proto.MAppend:
		if m.Scope == proto.ScopeDomain {
			n.onDomainAppend(m)
		} else {
			n.onGlobalAppend(m)
		}
	case proto.MRelay:
		n.onRelay(m)
	case proto.MRelayResp:
		n.onRelayResp(m)
	case proto.MAppendResp:
		if m.Batch != 0 && n.relays[m.Batch] != nil {
			n.relayAck(m)
			return
		}
		if m.Scope == proto.ScopeDomain {
			n.onDomainAppendResp(m)
		} else {
			n.onGlobalAppendResp(m)
		}
	case proto.MPreVote:
		n.onPreVote(m)
	case proto.MPreVoteResp:
		n.onPreVoteResp(m)
	case proto.MVote:
		n.onVote(m)
	case proto.MVoteResp:
		n.onVoteResp(m)
	case proto.MGVote:
		n.onGVote(m)
	case proto.MGVoteResp:
		n.onGVoteResp(m)
	case proto.MGLMaj:
		n.onGLMaj(m)
	case proto.MCommit:
		n.onCommit(m)
	case proto.MAnnounce:
		n.onAnnounce(m)
	case proto.MLeaseReq:
		n.onLeaseReq(m)
	case proto.MLeaseGrant:
		n.onLeaseGrant(m)
	case proto.MPing:
		n.onPing(m)
	case proto.MPong:
		n.onPong(m)
	case proto.MTimeoutNow:
		n.onTimeoutNow(m)
	case proto.MIntent:
		n.onIntent(m)
	case proto.MIntentAck:
		n.onIntentAck(m)
	case proto.MRecv:
		if m.GTerm == n.gTerm {
			if m.Index > n.recvIdx[m.From] {
				n.recvIdx[m.From] = m.Index
			}
		}
	}
}

// ---------------------------------------------------------------- clients

func (n *Node) onClient(m *proto.Msg) {
	if m.Op == proto.OpGet {
		switch {
		case n.isGL() || (n.raft && n.isDL()):
			n.countRead(m.Site)
			n.serveRead(m, false)
		case n.praft && n.isDL() && n.leaseValid():
			n.localReads++
			n.serveRead(m, true)
		case n.praft && !n.isDL() && n.dLeader >= 0 && m.From != n.dLeader:
			n.forward(n.dLeader, m)
		default:
			n.forward(n.gLeaderHint(), m)
		}
		return
	}
	// write
	origin := n.cfg.GroupOfSite(m.Site)
	if !(n.isGL() || (n.raft && n.isDL())) {
		if n.praft && n.isDL() && origin == n.group && m.SentAt == 0 {
			n.announceIntent(m)
		}
		if n.praft && !n.isDL() && origin == n.group && n.dLeader >= 0 && m.From != n.dLeader && m.SentAt == 0 {
			n.forward(n.dLeader, m) // our DL announces the intent
			return
		}
		n.forward(n.gLeaderHint(), m)
		return
	}
	if m.SentAt != 0 && time.Since(time.Unix(0, m.SentAt)) > intentTTL {
		return // too old to order safely (its intents may have been forgotten)
	}
	if n.transferTo >= 0 {
		n.held = append(n.held, m) // migrating: the new GL will order it
		return
	}
	n.countWrite(origin)
	e := proto.Entry{Term: n.curTerm(), Index: n.last() + 1, Op: proto.OpPut, Key: m.Key, Val: m.Val,
		Client: m.Client, Req: m.Req, Origin: origin, SentAt: m.SentAt}
	n.appendLocal(e)
	// The leader always answers on commit. For a client in another domain the
	// DL of that domain answers earlier (Fast Return); the client keeps the
	// first answer, so the GL's late copy only matters if that DL has failed.
	n.pendWrites[e.Index] = pending{m.Client, m.Req}
	n.replicate()
}

func (n *Node) forward(to int, m *proto.Msg) {
	if to < 0 || to == n.id {
		return // unknown leader: drop, the client will time out and retry
	}
	fm := *m
	n.send(to, &fm)
}

// announceIntent (LeaseRaft, origin DL): tell every lease holder that a write to
// m.Key is coming, then forward the write to the GL (m.SentAt is set so the GL
// knows intents exist). Runs in parallel with the GL round trip.
func (n *Node) announceIntent(m *proto.Msg) {
	m.SentAt = time.Now().UnixNano()
	rk := reqKey{m.Client, m.Req}
	acks := map[int]bool{}
	n.dIntentAck[rk] = acks
	im := &proto.Msg{Type: proto.MIntent, GTerm: n.gTerm, Key: m.Key, Client: m.Client, Req: m.Req, SentAt: m.SentAt}
	for _, h := range n.holderList {
		if h == n.id {
			n.addIntent(m.Key, rk)
			acks[h] = true
			continue
		}
		if h != n.gLeader {
			n.send(h, im)
		}
	}
}

func (n *Node) addIntent(key string, rk reqKey) {
	if _, done := n.seenReq[rk]; done {
		return
	}
	mm := n.intents[key]
	if mm == nil {
		mm = map[reqKey]time.Time{}
		n.intents[key] = mm
	}
	mm[rk] = time.Now()
}

// holder side
func (n *Node) onIntent(m *proto.Msg) {
	if !n.praft || !n.isDL() || m.GTerm != n.gTerm {
		return // not a holder: no ack, the GL/origin fall back to log receipt
	}
	n.addIntent(m.Key, reqKey{m.Client, m.Req})
	ack := &proto.Msg{Type: proto.MIntentAck, GTerm: n.gTerm, Client: m.Client, Req: m.Req}
	n.send(m.From, ack)
	if n.gLeader >= 0 && n.gLeader != m.From {
		n.send(n.gLeader, ack)
	}
}

func (n *Node) onIntentAck(m *proto.Msg) {
	if m.GTerm != n.gTerm {
		return
	}
	rk := reqKey{m.Client, m.Req}
	if n.isGL() {
		a := n.gIntentAck[rk]
		if a == nil {
			a = map[int]bool{}
			n.gIntentAck[rk] = a
		}
		a[m.From] = true
		return
	}
	if a := n.dIntentAck[rk]; a != nil {
		a[m.From] = true
	}
}

// holderKnows: does holder h already know about entry i (log receipt or intent)?
func holderKnows(recv uint64, e *proto.Entry, acks map[reqKey]map[int]bool, h int, now time.Time) bool {
	if recv >= e.Index {
		return true
	}
	if e.SentAt == 0 || now.Sub(time.Unix(0, e.SentAt)) > 2*intentTTL {
		return false
	}
	return acks[reqKey{e.Client, e.Req}][h]
}

func (n *Node) serveRead(m *proto.Msg, local bool) {
	need := n.lastKeyIdx[m.Key]
	if n.raft {
		// classic Raft ReadIndex: only committed writes can have been
		// acknowledged, so the read index is the commit index - but a new
		// leader must first commit an entry of its own term (its no-op), or
		// its commit index may still be behind the previous leader's.
		if need > n.commit {
			need = n.commit
		}
		if need < n.termStart {
			need = n.termStart
		}
	}
	r := readReq{client: m.Client, req: m.Req, key: m.Key, need: need, local: local, since: time.Now(), site: m.Site}
	// A write acknowledged before this read started is either in the log
	// (need) or announced by an intent the holder has acked: wait for both.
	// Only a lease holder needs this; the GL orders every write itself, so an
	// acknowledged write is always in its log already (intents it still holds
	// from an earlier lease may belong to writes that will never arrive).
	if local {
		for rk := range n.intents[m.Key] {
			r.intents = append(r.intents, rk)
		}
	}
	if n.readReady(&r) {
		n.answerRead(r)
		return
	}
	n.reads = append(n.reads, r)
}

func (n *Node) readReady(r *readReq) bool {
	if r.need > n.applied {
		return false
	}
	for len(r.intents) > 0 {
		idx, seen := n.seenReq[r.intents[0]]
		if !seen || idx > n.applied {
			return false
		}
		r.intents = r.intents[1:]
	}
	return true
}

func (n *Node) answerRead(r readReq) {
	n.send(r.client, &proto.Msg{Type: proto.MClientResp, Client: r.client, Req: r.req, OK: true,
		Val: n.kv[r.key], Leader: n.id, GLeader: n.gLeaderHint(), Local: r.local})
}

func (n *Node) gLeaderHint() int {
	if n.raft {
		return n.dLeader
	}
	return n.gLeader
}

func (n *Node) answerWrite(p pending, idx uint64) {
	n.send(p.client, &proto.Msg{Type: proto.MClientResp, Client: p.client, Req: p.req, OK: true,
		Leader: n.id, GLeader: n.gLeaderHint(), Index: idx})
}

// ---------------------------------------------------------------- log

func (n *Node) appendLocal(e proto.Entry) {
	n.log = append(n.log, e)
	if n.st != nil {
		n.st.Append(&n.log[len(n.log)-1])
	}
	if e.Op == proto.OpPut {
		n.lastKeyIdx[e.Key] = e.Index
		if n.praft && e.Client > 0 {
			rk := reqKey{e.Client, e.Req}
			n.seenReq[rk] = e.Index
			if mm := n.intents[e.Key]; mm != nil {
				delete(mm, rk) // from now on lastKeyIdx blocks reads of the key
				if len(mm) == 0 {
					delete(n.intents, e.Key)
				}
			}
		}
	}
}

func (n *Node) truncate(after uint64) {
	n.log = n.log[:after+1]
	if n.st != nil {
		n.st.Truncate(after)
	}
	if n.durable > after {
		n.durable = after
	}
	for f, mi := range n.match {
		if mi > after {
			n.match[f] = after
		}
	}
	if n.gMatched > after {
		n.gMatched = after
	}
	// rebuild the per-key index for the unapplied tail
	for k, idx := range n.lastKeyIdx {
		if idx > after {
			delete(n.lastKeyIdx, k)
		}
	}
	for i := n.applied + 1; i <= after; i++ {
		if n.log[i].Op == proto.OpPut {
			n.lastKeyIdx[n.log[i].Key] = i
		}
	}
	// drop Fast Return candidates that no longer exist
	k := 0
	for _, i := range n.frPend {
		if i <= after {
			n.frPend[k] = i
			k++
		}
	}
	n.frPend = n.frPend[:k]
}

// appendFrom applies an AppendEntries body; returns ok and the new match index.
// On a mismatch it sets n.cTerm / n.cIndex (Raft's conflict-term optimisation).
func (n *Node) appendFrom(m *proto.Msg) (bool, uint64) {
	n.cTerm, n.cIndex = 0, 0
	if m.Prev > n.last() {
		return false, n.last()
	}
	if n.log[m.Prev].Term != m.PrevTerm {
		ct := n.log[m.Prev].Term
		ci := m.Prev
		for ci > 1 && n.log[ci-1].Term == ct {
			ci--
		}
		n.cTerm, n.cIndex = ct, ci
		return false, ci - 1
	}
	for _, e := range m.Entries {
		if e.Index <= n.last() {
			if n.log[e.Index].Term == e.Term {
				continue
			}
			if e.Index <= n.commit {
				log.Printf("node %d: refusing to truncate committed entry %d", n.id, e.Index)
				return false, n.commit
			}
			n.truncate(e.Index - 1)
		}
		n.appendLocal(e)
		if n.isDL() && !n.raft && e.Origin == n.group && e.Client > 0 && n.gLeader != n.id {
			n.frPend = append(n.frPend, e.Index)
		}
	}
	return true, m.Prev + uint64(len(m.Entries))
}

// ---------------------------------------------------------------- replication

const maxBatch = 256

func (n *Node) replicate() {
	n.replicateDomain()
	if !n.raft && n.isGL() {
		n.replicateGlobal()
	}
}

func (n *Node) replicateDomain() {
	if !n.isDL() {
		return
	}
	for _, f := range n.members {
		if f != n.id {
			n.sendDomain(f, false)
		}
	}
}

func (n *Node) sendDomain(f int, hb bool) {
	nx := n.next[f]
	end := n.last()
	if nx == 0 {
		nx = 1
	}
	if nx > end+1 {
		// our own log was truncated (a new GL overwrote entries) after
		// this follower's index advanced: back up and let it re-check
		nx = end + 1
		n.next[f] = nx
	}
	if nx > end && !hb {
		return
	}
	if end-nx+1 > maxBatch {
		end = nx + maxBatch - 1
	}
	var ents []proto.Entry
	if nx <= end {
		ents = n.log[nx : end+1]
		n.next[f] = end + 1
	}
	n.sendRepl(f, &proto.Msg{Type: proto.MAppend, Scope: proto.ScopeDomain, Term: n.dTerm, GTerm: n.gTerm,
		GLeader: n.gLeaderHint(), Prev: nx - 1, PrevTerm: n.log[nx-1].Term, Entries: ents, Commit: n.commit})
}

func (n *Node) replicateGlobal() {
	for g, dl := range n.dlOf {
		if g != n.group {
			n.sendGlobal(g, dl, false)
		}
	}
}

func (n *Node) sendGlobal(g, dl int, hb bool) {
	nx := n.gNext[g]
	end := n.last()
	if nx == 0 {
		nx = 1
	}
	if nx > end+1 {
		// our own log was truncated (a new GL overwrote entries) after
		// this follower's index advanced: back up and let it re-check
		nx = end + 1
		n.gNext[g] = nx
	}
	if nx > end && !hb {
		return
	}
	if end-nx+1 > maxBatch {
		end = nx + maxBatch - 1
	}
	var ents []proto.Entry
	if nx <= end {
		ents = n.log[nx : end+1]
		n.gNext[g] = end + 1
	}
	n.send(dl, &proto.Msg{Type: proto.MAppend, Scope: proto.ScopeGlobal, GTerm: n.gTerm, GLeader: n.id,
		Prev: nx - 1, PrevTerm: n.log[nx-1].Term, Entries: ents, Commit: n.commit, GLMaj: n.groupMaj(),
		Holders: n.validHolders(), LeaseGroups: n.leaseMsg()})
}

func (n *Node) heartbeat() {
	if n.isDL() {
		for _, f := range n.members {
			if f != n.id {
				n.sendDomain(f, true)
			}
		}
	}
	if !n.raft && n.isGL() {
		for g, dl := range n.dlOf {
			if g != n.group {
				n.sendGlobal(g, dl, true)
			}
		}
	}
}

// follower side, in-domain
func (n *Node) onDomainAppend(m *proto.Msg) {
	replyTo := m.From
	if m.Relay > 0 {
		replyTo = m.Relay - 1
	}
	if m.Term < n.dTerm {
		n.send(replyTo, &proto.Msg{Type: proto.MAppendResp, Scope: proto.ScopeDomain, Term: n.dTerm, Batch: m.Batch})
		return
	}
	if m.Term > n.dTerm || n.dRole != follower {
		n.stepDownDomain(m.Term)
	}
	n.dLeader = m.From
	n.dHeard = time.Now()
	n.preVoting = false
	if n.restarted && n.catchUp == 0 && m.Commit > 0 {
		n.catchUp = m.Commit
	}
	if m.GTerm >= n.gTerm {
		n.gTerm = m.GTerm
		if m.GLeader >= 0 {
			n.gLeader = m.GLeader
		}
	}
	ok, match := n.appendFrom(m)
	if ok && m.Commit > n.commit {
		c := m.Commit
		if c > match {
			c = match
		}
		if c > n.commit {
			n.commit = c
		}
	}
	n.send(replyTo, &proto.Msg{Type: proto.MAppendResp, Scope: proto.ScopeDomain, Term: n.dTerm, Success: ok, Match: match,
		LastTerm: n.cTerm, LastIndex: n.cIndex, Batch: m.Batch})
}

func (n *Node) onDomainAppendResp(m *proto.Msg) {
	if m.Term > n.dTerm {
		n.stepDownDomain(m.Term)
		return
	}
	if !n.isDL() || m.Term != n.dTerm {
		return
	}
	n.lastAck[m.From] = time.Now()
	if m.Success {
		if m.Match > n.match[m.From] {
			n.match[m.From] = m.Match
		}
		if n.next[m.From] < m.Match+1 {
			n.next[m.From] = m.Match + 1
		}
		if n.next[m.From] <= n.last() {
			n.sendDomain(m.From, false)
		}
		return
	}
	n.next[m.From] = n.backoff(m)
	n.sendDomain(m.From, true)
}

// DL side of the global layer
func (n *Node) onGlobalAppend(m *proto.Msg) {
	if m.GTerm < n.gTerm {
		n.send(m.From, &proto.Msg{Type: proto.MAppendResp, Scope: proto.ScopeGlobal, GTerm: n.gTerm})
		return
	}
	n.adoptGTerm(m.GTerm, m.From)
	n.gHeard = time.Now()
	if !n.isDL() {
		n.send(m.From, &proto.Msg{Type: proto.MAppendResp, Scope: proto.ScopeGlobal, GTerm: n.gTerm,
			NotDL: true, Leader: n.dLeader, Group: n.group})
		return
	}
	n.holderList = m.Holders
	if ls, ok := decodeSet(m.LeaseGroups); ok {
		n.leaseSet = ls
	}
	ok, match := n.appendFrom(m)
	if ok {
		if match > n.gMatched {
			n.gMatched = match
		}
		if m.GLMaj > n.glMaj {
			n.glMaj = m.GLMaj
		}
		n.advanceCommitTo(m.Commit)
		n.replicateDomain()
		if n.praft && (n.inLeaseSet(n.group) || n.leaseValid()) {
			r := &proto.Msg{Type: proto.MRecv, GTerm: n.gTerm, Index: n.gMatched}
			for g, dl := range n.dlOf { // the GL and the other Domain Leaders
				if g != n.group {
					n.send(dl, r)
				}
			}
		}
	}
	gm := n.reportedGroupMaj()
	n.sentGMaj = gm
	n.send(m.From, &proto.Msg{Type: proto.MAppendResp, Scope: proto.ScopeGlobal, GTerm: n.gTerm,
		Success: ok, Match: match, GroupMaj: gm, Group: n.group, LastTerm: n.cTerm, LastIndex: n.cIndex,
		Count: n.localReads, RTTs: n.rttVector()})
}

func (n *Node) adoptGTerm(t uint64, gl int) {
	defer n.forwardHeld()
	if t > n.gTerm {
		n.gTerm = t
		n.gVoted = -1
		n.gCand = false
		n.glMaj = 0
		n.gMatched = 0
		n.sentGMaj = 0
		n.recvIdx = map[int]uint64{}
		n.leaseUntil = time.Time{}
	}
	if gl >= 0 && gl != n.id {
		n.gLeader = gl
		n.gCand = false
	}
}

func (n *Node) advanceCommitTo(c uint64) {
	if c > n.gMatched {
		c = n.gMatched
	}
	if c > n.commit {
		n.commit = c
	}
}

func (n *Node) reportedGroupMaj() uint64 {
	gm := n.groupMaj()
	if gm > n.gMatched {
		gm = n.gMatched
	}
	return gm
}

// GL side
func (n *Node) onGlobalAppendResp(m *proto.Msg) {
	if m.GTerm > n.gTerm {
		n.adoptGTerm(m.GTerm, -1)
		if n.gLeader == n.id {
			n.gLeader = -1
		}
		return
	}
	if !n.isGL() || m.GTerm != n.gTerm {
		return
	}
	if m.NotDL {
		if m.Leader >= 0 && m.Leader != m.From {
			n.dlOf[m.Group] = m.Leader
			n.gNext[m.Group] = 1 + n.last()
			n.sendGlobal(m.Group, m.Leader, true)
		}
		return
	}
	g := m.Group
	if n.dlOf[g] != m.From {
		n.dlOf[g] = m.From
	}
	n.noteReport(g, m)
	if m.Success {
		if m.Match > n.gMatch[g] {
			n.gMatch[g] = m.Match
		}
		if n.gNext[g] < m.Match+1 {
			n.gNext[g] = m.Match + 1
		}
		if m.GroupMaj > n.gAck[g] {
			n.gAck[g] = m.GroupMaj
		}
		if n.gNext[g] <= n.last() {
			n.sendGlobal(g, m.From, false)
		}
		return
	}
	n.gNext[g] = n.backoff(m)
	n.sendGlobal(g, m.From, true)
}

func (n *Node) onGLMaj(m *proto.Msg) {
	if m.GTerm != n.gTerm || !n.isDL() {
		return
	}
	n.gHeard = time.Now()
	if m.GLMaj > n.glMaj {
		n.glMaj = m.GLMaj
	}
	if m.Holders != nil {
		n.holderList = m.Holders
	}
	if ls, ok := decodeSet(m.LeaseGroups); ok {
		n.leaseSet = ls
	}
	n.advanceCommitTo(m.Commit)
}

func (n *Node) leaseMsg() []int {
	if !n.praft {
		return nil
	}
	return encodeSet(n.leaseSet)
}

func (n *Node) onCommit(m *proto.Msg) {
	if m.GTerm != n.gTerm || !n.isDL() {
		return
	}
	n.gHeard = time.Now()
	n.advanceCommitTo(m.Commit)
}

func (n *Node) onAnnounce(m *proto.Msg) {
	if m.GTerm < n.gTerm {
		return
	}
	n.dlOf[m.Group] = m.From
	if n.isGL() {
		n.gNext[m.Group] = m.LastIndex + 1
		if n.gNext[m.Group] > n.last()+1 {
			n.gNext[m.Group] = n.last() + 1
		}
		n.gMatch[m.Group] = 0
		n.gAck[m.Group] = 0
		n.sendGlobal(m.Group, m.From, true)
	}
}

// backoff: next index to try after a rejected append (conflict-term rule).
func (n *Node) backoff(m *proto.Msg) uint64 {
	if m.LastTerm == 0 {
		return m.Match + 1 // follower log too short
	}
	for j := n.last(); j > 0; j-- {
		if n.log[j].Term == m.LastTerm {
			return j + 1
		}
		if n.log[j].Term < m.LastTerm {
			break
		}
	}
	if m.LastIndex == 0 {
		return 1
	}
	return m.LastIndex
}

// ---------------------------------------------------------------- majority / commit

// groupMaj: highest index stored on a majority of my group (valid when DL).
func (n *Node) groupMaj() uint64 {
	if !n.isDL() {
		return 0
	}
	v := make([]uint64, 0, len(n.members))
	for _, f := range n.members {
		if f == n.id {
			v = append(v, n.durable) // only what is on our own disk counts
		} else {
			v = append(v, n.match[f])
		}
	}
	sort.Slice(v, func(i, j int) bool { return v[i] > v[j] })
	return v[len(v)/2]
}

func (n *Node) validHolders() []int {
	if !n.praft {
		return nil
	}
	now := time.Now()
	var hs []int
	for h, exp := range n.holders {
		if now.Before(exp) {
			hs = append(hs, h)
		}
	}
	sort.Ints(hs)
	if hs == nil {
		hs = []int{}
	}
	return hs
}

// GL commit rule.
func (n *Node) glCommit() {
	lm := n.groupMaj()
	var c uint64
	if n.raft {
		c = lm
	} else {
		var other uint64
		for g, a := range n.gAck {
			if g != n.group && a > other {
				other = a
			}
		}
		c = lm
		if other < c {
			c = other
		}
		if n.praft {
			if time.Now().Before(n.glCommitAfter) {
				return
			}
			hs := n.validHolders()
			if len(hs) > 0 {
				now := time.Now()
				i := n.commit + 1
				for ; i <= c; i++ {
					e := &n.log[i]
					ok := true
					for _, h := range hs {
						if !holderKnows(n.recvIdx[h], e, n.gIntentAck, h, now) {
							ok = false
							break
						}
					}
					if !ok {
						break
					}
				}
				c = i - 1
			}
		}
	}
	for c > n.commit && n.log[c].Term != n.curTerm() {
		c-- // Raft rule: only commit entries of the current term directly
	}
	if c > n.commit {
		if n.praft {
			for i := n.commit + 1; i <= c; i++ {
				delete(n.gIntentAck, reqKey{n.log[i].Client, n.log[i].Req})
			}
		}
		n.commit = c
	}
}

// progress runs after every batch of messages / ticks.
func (n *Node) progress() {
	if n.isGL() || (n.raft && n.isDL()) {
		n.glCommit()
		if !n.raft {
			lm := n.groupMaj()
			if lm > n.sentGLMaj || n.commit > n.sentCommit {
				n.sentGLMaj = lm
				n.sentCommit = n.commit
				msg := &proto.Msg{Type: proto.MGLMaj, GTerm: n.gTerm, GLMaj: lm, Commit: n.commit, Holders: n.validHolders(),
					LeaseGroups: n.leaseMsg()}
				for g, dl := range n.dlOf {
					if g != n.group {
						n.send(dl, msg)
					}
				}
			}
		}
	} else if n.isDL() && !n.raft {
		if gm := n.reportedGroupMaj(); gm > n.sentGMaj && n.gLeader >= 0 {
			n.sentGMaj = gm
			n.send(n.gLeader, &proto.Msg{Type: proto.MAppendResp, Scope: proto.ScopeGlobal, GTerm: n.gTerm,
				Success: true, Match: n.gMatched, GroupMaj: gm, Group: n.group, Count: n.localReads, RTTs: n.rttVector()})
		}
	}
	n.apply()
	n.fastReturn()
}

func (n *Node) apply() {
	if n.restarted && n.catchUp > 0 && n.applied >= n.catchUp {
		n.restarted = false
		log.Printf("node %d: caught up to commit %d, %.0f ms after restart", n.id, n.catchUp,
			float64(time.Since(n.startedAt).Microseconds())/1000)
	}
	for n.applied < n.commit && n.applied < n.last() {
		n.applied++
		e := n.log[n.applied]
		if e.Op == proto.OpPut {
			n.kv[e.Key] = e.Val
		}
		if p, ok := n.pendWrites[n.applied]; ok {
			delete(n.pendWrites, n.applied)
			if n.isGL() || (n.raft && n.isDL()) {
				n.answerWrite(p, n.applied)
			}
		}
	}
	if len(n.reads) > 0 {
		k := 0
		now := time.Now()
		for _, r := range n.reads {
			if n.readReady(&r) {
				n.answerRead(r)
			} else if r.local && now.Sub(r.since) > time.Second && n.gLeader >= 0 {
				// an intent that never got ordered: let the GL serve it (always safe)
				n.send(n.gLeader, &proto.Msg{Type: proto.MClientReq, Op: proto.OpGet, Key: r.key, Client: r.client, Req: r.req, Site: r.site})
			} else {
				n.reads[k] = r
				k++
			}
		}
		n.reads = n.reads[:k]
	}
}

// Fast Return at a (non-GL) Domain Leader: answer the client once the entry is
// on a majority of this domain and on a majority of the GL domain (and, in
// LeaseRaft, received by every lease holder) - or once it is known committed.
func (n *Node) fastReturn() {
	if len(n.frPend) == 0 || !n.isDL() {
		return
	}
	gm := n.reportedGroupMaj()
	ok := func(i uint64) bool {
		if i <= n.commit {
			return true
		}
		if i > gm || i > n.glMaj || i > n.gMatched {
			return false
		}
		if n.praft {
			e := &n.log[i]
			now := time.Now()
			for _, h := range n.holderList {
				if h == n.id || h == n.gLeader {
					continue
				}
				if !holderKnows(n.recvIdx[h], e, n.dIntentAck, h, now) {
					return false
				}
			}
		}
		return true
	}
	k := 0
	for _, i := range n.frPend {
		if i <= n.last() && ok(i) {
			e := n.log[i]
			n.answerWrite(pending{e.Client, e.Req}, i)
			delete(n.dIntentAck, reqKey{e.Client, e.Req})
		} else {
			n.frPend[k] = i
			k++
		}
	}
	n.frPend = n.frPend[:k]
}

// ---------------------------------------------------------------- elections

func (n *Node) tick() {
	now := time.Now()
	if now.Sub(n.lastStatus) >= 2*time.Second {
		n.lastStatus = now
		log.Printf("node %d status: role=%d dterm=%d dl=%d gterm=%d gl=%d last=%d durable=%d commit=%d applied=%d reads=%d held=%d frpend=%d lease=%v leaseValid=%v holders=%v intents=%d transfer=%d",
			n.id, n.dRole, n.dTerm, n.dLeader, n.gTerm, n.gLeader, n.last(), n.durable, n.commit, n.applied,
			len(n.reads), len(n.held), len(n.frPend), n.leaseSet, n.leaseValid(), n.validHolders(), len(n.intents), n.transferTo)
		if n.isDL() {
			var b strings.Builder
			for _, f := range n.members {
				if f != n.id {
					fmt.Fprintf(&b, " %d:next=%d,match=%d,ack=%dms", f, n.next[f], n.match[f], now.Sub(n.lastAck[f]).Milliseconds())
				}
			}
			log.Printf("node %d followers:%s pending=%d", n.id, b.String(), len(n.pendWrites))
		}
	}
	if n.praft && now.UnixNano()%1000 < 5 { // ~ every second on average
		n.gcIntents(now)
	}
	if n.isDL() {
		// check-quorum: a DL that cannot reach a majority of its domain steps down
		alive := 1
		for _, f := range n.members {
			if f != n.id && now.Sub(n.lastAck[f]) < time.Duration(2*n.cfg.DomainElectionMs)*time.Millisecond {
				alive++
			}
		}
		if alive <= len(n.members)/2 {
			log.Printf("node %d: lost domain quorum, stepping down", n.id)
			n.stepDownDomain(n.dTerm)
			n.dLeader = -1
			n.dHeard = now
		}
	} else if now.Sub(n.dHeard) > n.dTimeout {
		n.startPreVote()
	}

	if !n.raft && n.isDL() && !n.isGL() && now.Sub(n.gHeard) > n.gTimeout {
		n.startGlobalElection(false)
	}
	n.pingTick(now)
	n.relayTick(now)
	n.decide(now)
	n.transferTick(now)

	if n.praft && n.isDL() && !n.isGL() && n.inLeaseSet(n.group) && n.gLeader >= 0 &&
		now.Sub(n.lastLeaseReq) > n.leaseDur/4 {
		n.lastLeaseReq = now
		n.send(n.gLeader, &proto.Msg{Type: proto.MLeaseReq, GTerm: n.gTerm, SentAt: now.UnixNano(), Group: n.group})
	}
}

func (n *Node) stepDownDomain(t uint64) {
	if t > n.dTerm {
		n.dTerm = t
		n.dVoted = -1
		n.dLeader = -1 // the leader of the new term is not known yet (no stickiness)
	}
	wasGL := n.isGL()
	n.dRole = follower
	n.frPend = nil
	n.leaseUntil = time.Time{}
	if wasGL {
		n.gLeader = -1
	}
	// No election-timer reset here (Raft 5.2): the timer restarts only when we
	// hear from the current leader, grant a vote, or start an election. A
	// candidate that cannot win (stale log) must not silence the servers that
	// can - with cities at different log positions that livelocked elections.
}

func (n *Node) startPreVote() {
	n.preVoting = true
	n.preVotes = map[int]bool{n.id: true}
	n.dHeard = time.Now()
	n.resetDomainTimer()
	if len(n.members) == 1 {
		n.startDomainElection()
		return
	}
	for _, f := range n.members {
		if f != n.id {
			n.send(f, &proto.Msg{Type: proto.MPreVote, Term: n.dTerm + 1, LastIndex: n.last(), LastTerm: n.lastTerm()})
		}
	}
}

// onPreVote grants only what a real vote would grant, and only if this server
// has not heard from a leader within the minimum election timeout. It changes
// no state, so a refused or stale candidate disturbs nobody.
func (n *Node) onPreVote(m *proto.Msg) {
	minTO := time.Duration(n.cfg.DomainElectionMs) * time.Millisecond
	heardLeader := n.isDL() || (n.dLeader >= 0 && time.Since(n.dHeard) < minTO)
	grant := m.Term > n.dTerm && !heardLeader && n.upToDate(m.LastTerm, m.LastIndex)
	t := n.dTerm // a refusal reports our own term, never the candidate's
	if grant {
		t = m.Term
	}
	n.send(m.From, &proto.Msg{Type: proto.MPreVoteResp, Term: t, Granted: grant})
}

func (n *Node) onPreVoteResp(m *proto.Msg) {
	if !m.Granted {
		if m.Term > n.dTerm {
			n.stepDownDomain(m.Term)
			n.preVoting = false
		}
		return
	}
	if !n.preVoting || n.isDL() || m.Term != n.dTerm+1 {
		return
	}
	n.preVotes[m.From] = true
	if len(n.preVotes) > len(n.members)/2 {
		n.preVoting = false
		n.startDomainElection()
	}
}

func (n *Node) startDomainElection() {
	n.preVoting = false
	n.dTerm++
	log.Printf("node %d: starting election for term %d (last %d/%d, heard leader %d %dms ago)", n.id, n.dTerm, n.last(), n.lastTerm(), n.dLeader, time.Since(n.dHeard).Milliseconds())
	n.dRole = candidate
	n.dVoted = n.id
	n.dVotes = map[int]bool{n.id: true}
	n.dHeard = time.Now()
	n.resetDomainTimer()
	for _, f := range n.members {
		if f != n.id {
			n.send(f, &proto.Msg{Type: proto.MVote, Term: n.dTerm, LastIndex: n.last(), LastTerm: n.lastTerm()})
		}
	}
}

func (n *Node) onVote(m *proto.Msg) {
	minTO := time.Duration(n.cfg.DomainElectionMs) * time.Millisecond
	if n.dRole == follower && n.dLeader >= 0 && time.Since(n.dHeard) < minTO {
		return // leader stickiness: ignore disruptive candidates
	}
	if n.isDL() {
		return
	}
	if m.Term > n.dTerm {
		n.stepDownDomain(m.Term)
	}
	grant := m.Term == n.dTerm && (n.dVoted == -1 || n.dVoted == m.From) && n.upToDate(m.LastTerm, m.LastIndex)
	if grant {
		n.dVoted = m.From
		n.dHeard = time.Now()
	}
	n.send(m.From, &proto.Msg{Type: proto.MVoteResp, Term: n.dTerm, Granted: grant})
}

func (n *Node) onVoteResp(m *proto.Msg) {
	if m.Term > n.dTerm {
		n.stepDownDomain(m.Term)
		return
	}
	if n.dRole != candidate || m.Term != n.dTerm || !m.Granted {
		return
	}
	n.dVotes[m.From] = true
	if len(n.dVotes) > len(n.members)/2 {
		n.becomeDL(true)
	}
}

func (n *Node) becomeDL(elected bool) {
	n.dRole = leader
	n.dLeader = n.id
	now := time.Now()
	for _, f := range n.members {
		n.next[f] = n.last() + 1
		n.match[f] = 0
		n.lastAck[f] = now
	}
	n.gMatched = 0
	n.sentGMaj = 0
	if !elected {
		return
	}
	log.Printf("node %d: became domain leader of group %d (term %d)", n.id, n.group, n.dTerm)
	if n.raft {
		n.gLeader = n.id
		n.termStart = n.last() + 1
		n.appendLocal(proto.Entry{Term: n.dTerm, Index: n.last() + 1, Op: proto.OpNoop})
		n.replicate()
		return
	}
	n.dlOf[n.group] = n.id
	ann := &proto.Msg{Type: proto.MAnnounce, GTerm: n.gTerm, Group: n.group, LastIndex: n.last()}
	for _, o := range n.others {
		n.send(o, ann)
	}
	n.gHeard = now
	n.replicateDomain()
}

func (n *Node) startGlobalElection(transfer bool) {
	n.gTerm++
	n.gVoted = n.id
	n.gCand = true
	n.gVotes = map[int]bool{n.group: true}
	n.gLeader = -1
	n.glMaj, n.gMatched, n.sentGMaj = 0, 0, 0
	n.recvIdx = map[int]uint64{}
	n.gHeard = time.Now()
	n.resetGlobalTimer()
	log.Printf("node %d: starting global election, gterm %d", n.id, n.gTerm)
	for _, o := range n.others {
		n.send(o, &proto.Msg{Type: proto.MGVote, GTerm: n.gTerm, LastIndex: n.last(), LastTerm: n.lastTerm(), Group: n.group, Transfer: transfer})
	}
	if len(n.gVotes) >= n.cfg.Groups-1 {
		n.becomeGL(true)
	}
}

func (n *Node) onGVote(m *proto.Msg) {
	if !n.isDL() {
		return
	}
	minTO := time.Duration(n.cfg.GlobalElectionMs) * time.Millisecond
	if !m.Transfer && !n.isGL() && n.gLeader >= 0 && time.Since(n.gHeard) < minTO {
		return // still hearing from a live GL
	}
	if n.isGL() {
		if !(m.Transfer && n.transferTo == m.From) {
			return // a working GL keeps its role; check-quorum will demote it if it is isolated
		}
		n.gLeader = -1 // hand over: we asked for this election
		log.Printf("node %d: stepping down for node %d (leadership transfer)", n.id, m.From)
	}
	if m.GTerm > n.gTerm {
		n.adoptGTerm(m.GTerm, -1)
		n.gLeader = -1
	}
	grant := m.GTerm == n.gTerm && (n.gVoted == -1 || n.gVoted == m.From) && n.upToDate(m.LastTerm, m.LastIndex)
	if grant {
		n.gVoted = m.From
		n.gHeard = time.Now()
	}
	n.send(m.From, &proto.Msg{Type: proto.MGVoteResp, GTerm: n.gTerm, Granted: grant, Group: n.group})
}

func (n *Node) onGVoteResp(m *proto.Msg) {
	if m.GTerm > n.gTerm {
		n.adoptGTerm(m.GTerm, -1)
		return
	}
	if !n.gCand || m.GTerm != n.gTerm || !m.Granted || !n.isDL() {
		return
	}
	n.gVotes[m.Group] = true
	// CD-Raft: at least N-1 Domain Leaders (including the candidate) take part
	if len(n.gVotes) >= n.cfg.Groups-1 {
		n.becomeGL(true)
	}
}

func (n *Node) becomeGL(elected bool) {
	n.gLeader = n.id
	n.gCand = false
	for g := range n.dlOf {
		n.gNext[g] = n.last() + 1
		n.gMatch[g] = 0
		n.gAck[g] = 0
	}
	n.holders = map[int]time.Time{}
	n.recvIdx = map[int]uint64{}
	n.sentGLMaj, n.sentCommit = 0, 0
	if !elected {
		return
	}
	log.Printf("node %d: became GLOBAL leader (gterm %d)", n.id, n.gTerm)
	n.lastDecision = time.Now()
	n.winW = make([]float64, n.cfg.Groups)
	n.winR = make([]float64, n.cfg.Groups)
	if n.praft {
		if n.seedHolders != nil {
			// leadership transfer: the old GL handed over its lease table
			n.holders = n.seedHolders
			n.leaseSet = n.seedLease
			n.glCommitAfter = time.Now()
		} else {
			// leases granted by the previous GL may still be in force
			n.glCommitAfter = time.Now().Add(n.leaseDur)
		}
		n.seedHolders, n.seedLease = nil, nil
	}
	n.termStart = n.last() + 1
	n.appendLocal(proto.Entry{Term: n.gTerm, Index: n.last() + 1, Op: proto.OpNoop})
	n.replicate()
}

func (n *Node) gcIntents(now time.Time) {
	for k, mm := range n.intents {
		for rk, t := range mm {
			if now.Sub(t) > 3*intentTTL {
				delete(mm, rk)
			}
		}
		if len(mm) == 0 {
			delete(n.intents, k)
		}
	}
	for rk, idx := range n.seenReq {
		if idx+200000 < n.applied {
			delete(n.seenReq, rk)
		}
	}
	if len(n.dIntentAck) > 100000 {
		n.dIntentAck = map[reqKey]map[int]bool{}
	}
}

// ---------------------------------------------------------------- LeaseRaft leases

func (n *Node) leaseValid() bool {
	return n.isDL() && n.leaseGTerm == n.gTerm && time.Now().Before(n.leaseUntil)
}

func (n *Node) onLeaseReq(m *proto.Msg) {
	if !n.praft || !n.isGL() || m.GTerm != n.gTerm || !n.inLeaseSet(m.Group) || n.transferTo >= 0 {
		return
	}
	if n.dlOf[m.Group] != m.From {
		return
	}
	// only grant once every entry has been sent to the requester: FIFO links then
	// guarantee it receives all of them before it starts serving local reads.
	if n.gNext[m.Group] <= n.last() {
		return
	}
	n.holders[m.From] = time.Now().Add(n.leaseDur)
	n.send(m.From, &proto.Msg{Type: proto.MLeaseGrant, GTerm: n.gTerm, SentAt: m.SentAt, LeaseDur: int64(n.leaseDur)})
}

func (n *Node) onLeaseGrant(m *proto.Msg) {
	if m.GTerm != n.gTerm || !n.isDL() {
		return
	}
	until := time.Unix(0, m.SentAt).Add(time.Duration(m.LeaseDur) - 10*time.Millisecond)
	if until.After(n.leaseUntil) {
		n.leaseUntil = until
		n.leaseGTerm = m.GTerm
	}
}
