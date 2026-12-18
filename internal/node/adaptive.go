package node

// Online Global Leader placement (paper Section III-E), for CD-Raft and LeaseRaft.
//
//   - Every DL pings the DLs of the other domains and keeps an EWMA of the
//     round-trip time; DLs report their row to the GL with every append reply.
//   - The GL counts writes (by origin domain) and reads it serves; LeaseRaft lease
//     holders report how many reads they served locally.
//   - Every Tp the GL evaluates the latency model on the observed W_i, R_i and
//     the measured l_ij. If another position is better by more than MinGain it
//     migrates: it stops ordering new writes, waits until the chosen DL has the
//     whole log, and tells it to start a global election immediately (Raft's
//     leadership transfer). LeaseRaft also hands over its lease table so the new
//     GL need not wait for old leases to expire; if only the lease set should
//     change, the GL just changes it.

import (
	"log"
	"time"

	"cdraft/internal/placement"
	"cdraft/internal/proto"
)

const pingEvery = 200 * time.Millisecond

func (n *Node) adaptive() bool { return n.cfg.Adaptive && !n.raft }

func (n *Node) inLeaseSet(g int) bool {
	for _, x := range n.leaseSet {
		if x == g {
			return true
		}
	}
	return false
}

// gob drops empty slices, so lease sets travel with a -1 sentinel.
func encodeSet(s []int) []int { return append([]int{-1}, s...) }
func decodeSet(s []int) ([]int, bool) {
	if len(s) == 0 || s[0] != -1 {
		return nil, false
	}
	return append([]int{}, s[1:]...), true
}

func (n *Node) rttVector() []float64 {
	if !n.adaptive() {
		return nil
	}
	v := make([]float64, n.cfg.Groups)
	for g, r := range n.rttMine {
		if g < len(v) {
			v[g] = r
		}
	}
	return v
}

func (n *Node) pingTick(now time.Time) {
	if !n.adaptive() || !n.isDL() || now.Sub(n.lastPing) < pingEvery {
		return
	}
	n.lastPing = now
	for g, dl := range n.dlOf {
		if g != n.group && dl >= 0 {
			n.send(dl, &proto.Msg{Type: proto.MPing, SentAt: now.UnixNano(), Group: n.group})
		}
	}
}

func (n *Node) onPing(m *proto.Msg) {
	// answer directly (not through the outbox) so that the fsync of an
	// unrelated batch does not inflate the measured RTT
	n.net.Send(m.From, &proto.Msg{Type: proto.MPong, From: n.id, SentAt: m.SentAt, Group: n.group})
}

func (n *Node) onPong(m *proto.Msg) {
	rtt := float64(time.Now().UnixNano()-m.SentAt) / 1e6
	if old, ok := n.rttMine[m.Group]; ok {
		n.rttMine[m.Group] = 0.8*old + 0.2*rtt
	} else {
		n.rttMine[m.Group] = rtt
	}
}

// latency matrix l_ij (one-way, ms) from measurements, falling back to the
// configured RTT where nothing has been measured yet.
func (n *Node) latencyMatrix() [][]float64 {
	N := n.cfg.Groups
	row := func(i int) []float64 {
		if i == n.group {
			return n.rttVector()
		}
		return n.rttRows[i]
	}
	siteOf := make([]int, N)
	for g := 0; g < N; g++ {
		siteOf[g] = n.cfg.Nodes[n.cfg.InitialDL[g]].Site
	}
	l := make([][]float64, N)
	for i := 0; i < N; i++ {
		l[i] = make([]float64, N)
		for j := 0; j < N; j++ {
			if i == j {
				continue
			}
			var v float64
			if r := row(i); j < len(r) && r[j] > 0 {
				v = r[j]
			} else if r := row(j); i < len(r) && r[i] > 0 {
				v = r[i]
			} else {
				v = n.cfg.RTT[siteOf[i]][siteOf[j]]
			}
			l[i][j] = v / 2
		}
	}
	return l
}

func (n *Node) countWrite(origin int) {
	if n.adaptive() && origin >= 0 && origin < len(n.winW) {
		n.winW[origin]++
	}
}

func (n *Node) countRead(site int) {
	if n.adaptive() {
		g := n.cfg.GroupOfSite(site)
		if g >= 0 && g < len(n.winR) {
			n.winR[g]++
		}
	}
}

// GL: a DL reported its cumulative local-read counter and RTT row.
func (n *Node) noteReport(g int, m *proto.Msg) {
	if !n.adaptive() || g < 0 || g >= len(n.winR) {
		return
	}
	if m.RTTs != nil {
		n.rttRows[g] = m.RTTs
	}
	last := n.lastCnt[g]
	if m.Count >= last {
		n.winR[g] += float64(m.Count - last)
	}
	n.lastCnt[g] = m.Count
}

func (n *Node) decide(now time.Time) {
	if !n.adaptive() || !n.isGL() || n.transferTo >= 0 {
		return
	}
	tp := time.Duration(n.cfg.TpMs) * time.Millisecond
	if now.Sub(n.lastDecision) < tp {
		return
	}
	n.lastDecision = now
	W, R := n.winW, n.winR
	n.winW = make([]float64, n.cfg.Groups)
	n.winR = make([]float64, n.cfg.Groups)
	total := 0.0
	for i := range W {
		total += W[i] + R[i]
	}
	if total < 50 {
		return
	}
	l := n.latencyMatrix()
	z := n.group
	var cur, best float64
	var bz int
	var bs []int
	if n.praft {
		S := make([]bool, n.cfg.Groups)
		for _, g := range n.leaseSet {
			S[g] = true
		}
		cur = placement.PRaftCost(l, W, R, z, S)
		bz, bs, best = placement.BestPRaft(l, W, R)
	} else {
		cur = placement.CDRaftCost(l, W, R, z)
		bz, best = placement.BestCDRaft(l, W, R)
	}
	if best >= cur*(1-n.cfg.MinGain) {
		return
	}
	log.Printf("node %d: placement: L_s(z=%d, S=%v)=%.0f, best z=%d S=%v L_s=%.0f (W=%v R=%v)",
		n.id, z, n.leaseSet, cur, bz, bs, best, W, R)
	if bz == z {
		n.leaseSet = bs // LeaseRaft: only the lease set changes
		return
	}
	target := n.dlOf[bz]
	if target < 0 {
		return
	}
	log.Printf("node %d: migrating Global Leader to group %d (node %d)", n.id, bz, target)
	n.transferTo, n.transferGroup = target, bz
	n.transferLease = bs
	n.transferSent = false
	n.transferDeadline = now.Add(2 * time.Second)
}

// transferTick drives an ongoing leadership transfer at the old GL.
func (n *Node) transferTick(now time.Time) {
	if n.transferTo < 0 {
		return
	}
	if !n.isGL() {
		return // stepped down; held writes are forwarded once the new GL is known
	}
	if now.After(n.transferDeadline) {
		log.Printf("node %d: transfer to node %d timed out, staying Global Leader", n.id, n.transferTo)
		n.transferTo = -1
		held := n.held
		n.held = nil
		for _, m := range held {
			n.onClient(m)
		}
		return
	}
	if !n.transferSent && n.gMatch[n.transferGroup] >= n.last() {
		n.transferSent = true
		tm := &proto.Msg{Type: proto.MTimeoutNow, GTerm: n.gTerm}
		if n.praft {
			tm.LeaseGroups = encodeSet(n.transferLease)
			for h, exp := range n.holders {
				tm.Holders = append(tm.Holders, h)
				tm.HolderExp = append(tm.HolderExp, exp.UnixNano())
			}
		}
		n.send(n.transferTo, tm)
	}
}

func (n *Node) onTimeoutNow(m *proto.Msg) {
	if !n.isDL() || m.GTerm != n.gTerm || m.From != n.gLeader {
		return
	}
	if n.praft {
		n.seedHolders = map[int]time.Time{}
		for i, h := range m.Holders {
			n.seedHolders[h] = time.Unix(0, m.HolderExp[i])
		}
		n.seedLease, _ = decodeSet(m.LeaseGroups)
	}
	log.Printf("node %d: leadership transfer requested by node %d", n.id, m.From)
	n.startGlobalElection(true)
}

// forwardHeld sends writes held during a transfer to the new GL.
func (n *Node) forwardHeld() {
	if n.transferTo < 0 || n.gLeader < 0 || n.gLeader == n.id {
		return
	}
	for _, m := range n.held {
		n.forward(n.gLeader, m)
	}
	n.held = nil
	n.transferTo = -1
}
