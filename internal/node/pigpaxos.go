package node

// PigPaxos (Charapko, Ailijiang, Demirbas, SIGMOD'21) on top of our Raft
// replication: the leader does not talk to every follower. For each remote
// site it packs that site's AppendEntries into one message to a relay, a
// randomly chosen server of the site (re-chosen for every message, as in
// PigPaxos). The relay hands each sub-message to its addressee, collects the
// replies (each sent only after the replier's fsync) and returns them to the
// leader in one message, or whatever it has after relayTimeout. The leader
// processes every reply exactly as in Raft, so commit and safety are Raft's;
// what changes is the message pattern: one cross-domain message each way per
// site instead of one per follower.

import (
	"time"

	"cdraft/internal/proto"
)

const relayTimeout = 20 * time.Millisecond

type relayBatch struct {
	leader   int
	want     int
	acks     []*proto.Msg
	deadline time.Time
}

// sendRepl sends a domain AppendEntries, through a relay for remote sites.
func (n *Node) sendRepl(f int, m *proto.Msg) {
	if !n.pig || n.cfg.Nodes[f].Site == n.site {
		n.send(f, m)
		return
	}
	m.From = n.id
	m.To = f
	s := n.cfg.Nodes[f].Site
	n.pigBuf[s] = append(n.pigBuf[s], m)
}

func (n *Node) flushRelay() {
	if !n.pig {
		return
	}
	for s, msgs := range n.pigBuf {
		if len(msgs) == 0 {
			continue
		}
		var site []int
		for _, nd := range n.cfg.Nodes {
			if nd.Site == s {
				site = append(site, nd.ID)
			}
		}
		relay := site[n.rng.Intn(len(site))]
		n.batchSeq++
		id := uint64(n.id+1)<<48 | n.batchSeq
		n.net.Send(relay, &proto.Msg{Type: proto.MRelay, From: n.id, Batch: id, Sub: msgs})
		n.pigBuf[s] = nil
	}
}

// relay side
func (n *Node) onRelay(m *proto.Msg) {
	b := &relayBatch{leader: m.From, want: len(m.Sub), deadline: time.Now().Add(relayTimeout)}
	n.relays[m.Batch] = b
	for _, sub := range m.Sub {
		sub.Relay = n.id + 1
		sub.Batch = m.Batch
		if sub.To == n.id {
			n.handle(sub) // our reply goes through the outbox (after our fsync), then relayAck
		} else {
			n.net.Send(sub.To, sub)
		}
	}
}

func (n *Node) relayAck(m *proto.Msg) {
	b := n.relays[m.Batch]
	if b == nil {
		return // late reply after the batch was returned: Raft retries anyway
	}
	b.acks = append(b.acks, m)
	if len(b.acks) >= b.want {
		n.returnBatch(m.Batch, b)
	}
}

func (n *Node) returnBatch(id uint64, b *relayBatch) {
	delete(n.relays, id)
	if len(b.acks) > 0 {
		n.net.Send(b.leader, &proto.Msg{Type: proto.MRelayResp, From: n.id, Sub: b.acks})
	}
}

func (n *Node) relayTick(now time.Time) {
	for id, b := range n.relays {
		if now.After(b.deadline) {
			n.returnBatch(id, b)
		}
	}
}

// leader side
func (n *Node) onRelayResp(m *proto.Msg) {
	for _, r := range m.Sub {
		r.Batch = 0
		n.onDomainAppendResp(r)
	}
}
