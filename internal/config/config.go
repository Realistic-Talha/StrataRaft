// Package config describes one cluster deployment: sites, the emulated network,
// the servers, the clients and protocol parameters. The bench orchestrator
// writes it as JSON and every process reads the same file.
package config

import (
	"encoding/json"
	"os"
)

const (
	Raft   = "raft"   // classic Raft, one group of all servers, leader fixed (paper: Beijing)
	FR     = "fr"     // CD-Raft with Fast Return only, Global Leader fixed like Raft
	CDRaft = "cdraft" // Fast Return + Optimal Global Leader Position (the paper)
	PRaft  = "praft"  // our extension: CD-Raft + linearizable lease-based local reads + joint placement

	// further baselines of the paper (Section IV-B)
	GeoLM    = "geolm"    // Raft whose leader is placed in the latency-optimal domain (Xu et al., INFOCOM'25)
	PigPaxos = "pigpaxos" // Raft/Multi-Paxos with relay groups, one per domain (Charapko et al., SIGMOD'21)
	Mencius  = "mencius"  // multi-leader, round-robin instance ownership (Mao et al., OSDI'08)
)

// SingleGroup: protocols whose servers form one consensus group (one leader).
func SingleGroup(p string) bool { return p == Raft || p == GeoLM || p == PigPaxos || p == Mencius }

type NodeInfo struct {
	ID    int    `json:"id"`
	Site  int    `json:"site"`
	Group int    `json:"group"` // consensus group (domain); all 0 for classic Raft
	Addr  string `json:"addr"`
}

type ClientInfo struct {
	ID      int    `json:"id"`
	Site    int    `json:"site"`
	Addr    string `json:"addr"`
	Threads int    `json:"threads"`
}

type Cluster struct {
	Protocol string       `json:"protocol"`
	Sites    []string     `json:"sites"`
	RTT      [][]float64  `json:"rtt_ms"`    // round-trip time between sites (diagonal = intra-site)
	JitterMs float64      `json:"jitter_ms"` // per-message one-way jitter (half-normal sigma)
	Nodes    []NodeInfo   `json:"nodes"`
	Clients  []ClientInfo `json:"clients"`
	Groups   int          `json:"groups"`

	InitialDL   []int `json:"initial_dl"`   // per group: node id of the initial Domain Leader
	GLGroup     int   `json:"gl_group"`     // group holding the initial Global Leader
	LeaseGroups []int `json:"lease_groups"` // LeaseRaft: groups whose DL holds a read lease

	HeartbeatMs      int `json:"heartbeat_ms"`
	DomainElectionMs int `json:"domain_election_ms"`
	GlobalElectionMs int `json:"global_election_ms"`
	LeaseMs          int `json:"lease_ms"`

	// Online placement (CD-Raft / LeaseRaft): re-evaluate the latency model every
	// TpMs using observed load and measured RTTs, migrate the GL if it pays.
	Adaptive bool    `json:"adaptive"`
	TpMs     int     `json:"tp_ms"`
	MinGain  float64 `json:"min_gain"` // e.g. 0.1: migrate only for >10% lower modelled latency
}

func Load(path string) (*Cluster, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Cluster{}
	return c, json.Unmarshal(b, c)
}

func (c *Cluster) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// GroupOfSite maps a client's site to the consensus group it belongs to.
func (c *Cluster) GroupOfSite(site int) int {
	if c.Groups == 1 {
		return 0
	}
	return site
}

func (c *Cluster) IsLeaseGroup(g int) bool {
	for _, x := range c.LeaseGroups {
		if x == g {
			return true
		}
	}
	return false
}
