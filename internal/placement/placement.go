// Package placement implements the CD-Raft latency model (Section III-E of
// Wang et al., Eqs. 1-4) and our extension of it for LeaseRaft, which chooses the
// Global Leader domain z AND the set S of domains whose Domain Leader holds a
// read lease, jointly minimising the modelled total latency L_s.
//
// l[i][j] is the ONE-WAY latency between domains i and j (RTT/2), W[i] and
// R[i] the write and read request counts (or rates) from clients in domain i.
package placement

import (
	"math"
	"sort"
)

func minOther(l [][]float64, z int) float64 {
	m := math.Inf(1)
	for j := range l {
		if j != z && l[z][j] < m {
			m = l[z][j]
		}
	}
	if math.IsInf(m, 1) {
		return 0
	}
	return m
}

// CDRaftCost is L_s(z) from the paper (all domains available):
//
//	i == z : L_i = 2*min_j(l_zj)*W_i            (Eq. 1)
//	i != z : L_i = 2*l_iz*(W_i + R_i)            (Eq. 2)
//	L_s    = sum_i L_i                           (Eq. 4)
func CDRaftCost(l [][]float64, W, R []float64, z int) float64 {
	var s float64
	for i := range l {
		if i == z {
			s += 2 * minOther(l, z) * W[i]
		} else {
			s += 2 * l[i][z] * (W[i] + R[i])
		}
	}
	return s
}

// BestCDRaft returns argmin_z L_s(z).
func BestCDRaft(l [][]float64, W, R []float64) (int, float64) {
	best, bc := 0, math.Inf(1)
	for z := range l {
		if c := CDRaftCost(l, W, R, z); c < bc-1e-9 {
			best, bc = z, c
		}
	}
	return best, bc
}

// PRaftWrite is the modelled cross-domain latency of a write issued in domain i
// when the GL is in z and the domains in S hold read leases. A write is
// acknowledged once (a) a majority of z and of one other domain store it and
// (b) every lease holder knows about it. For i != z, DL_i sends a write
// intent to every holder c in parallel with forwarding the write to the GL,
// so (b) costs one round trip i <-> c:
//
//	i == z : max( 2*min_j l_zj , max_{c in S} 2*l_zc )
//	i != z : max( 2*l_iz , max_{c in S, c != i} 2*l_ic )
func PRaftWrite(l [][]float64, z int, S []bool, i int) float64 {
	if i == z {
		w := 2 * minOther(l, z)
		for c := range l {
			if S[c] && c != z && 2*l[z][c] > w {
				w = 2 * l[z][c]
			}
		}
		return w
	}
	w := 2 * l[i][z]
	for c := range l {
		if S[c] && c != z && c != i && 2*l[i][c] > w {
			w = 2 * l[i][c]
		}
	}
	return w
}

// PRaftRead: local (0) in the GL domain and in lease domains, else one RTT.
func PRaftRead(l [][]float64, z int, S []bool, i int) float64 {
	if i == z || S[i] {
		return 0
	}
	return 2 * l[i][z]
}

func PRaftCost(l [][]float64, W, R []float64, z int, S []bool) float64 {
	var s float64
	for i := range l {
		s += PRaftWrite(l, z, S, i)*W[i] + PRaftRead(l, z, S, i)*R[i]
	}
	return s
}

// BestPRaft searches all z and all lease sets S (2^(N-1) of them; N is small).
// Ties prefer fewer leases (cheaper failure behaviour), then the lower z.
func BestPRaft(l [][]float64, W, R []float64) (z int, lease []int, cost float64) {
	N := len(l)
	cost = math.Inf(1)
	bestCnt := N + 1
	for zz := 0; zz < N; zz++ {
		for mask := 0; mask < 1<<N; mask++ {
			if mask&(1<<zz) != 0 {
				continue
			}
			S := make([]bool, N)
			cnt := 0
			for c := 0; c < N; c++ {
				if mask&(1<<c) != 0 {
					S[c] = true
					cnt++
				}
			}
			c := PRaftCost(l, W, R, zz, S)
			if c < cost-1e-9 || (math.Abs(c-cost) <= 1e-9 && cnt < bestCnt) {
				cost, z, bestCnt = c, zz, cnt
				lease = lease[:0]
				for g := 0; g < N; g++ {
					if S[g] {
						lease = append(lease, g)
					}
				}
			}
		}
	}
	if lease == nil {
		lease = []int{}
	}
	return
}

// RaftCost is the latency model for classic (single-group) Raft with its
// leader in domain z, servers per domain `per`: a write from domain i costs
// the round trip to the leader plus the leader's quorum round trip (the RTT to
// the closest set of domains that completes a majority); a read costs the
// round trip to the leader (leader-local ReadIndex).
func RaftCost(l [][]float64, W, R []float64, z, per int) float64 {
	N := len(l)
	q := quorumRTT(l, z, per)
	var c float64
	for i := 0; i < N; i++ {
		c += W[i]*(2*l[i][z]+q) + R[i]*2*l[i][z]
	}
	return c
}

func quorumRTT(l [][]float64, z, per int) float64 {
	N := len(l)
	need := N*per/2 + 1 - per // the leader's own domain supplies `per` votes
	var d []float64
	for j := 0; j < N; j++ {
		if j != z {
			d = append(d, 2*l[z][j])
		}
	}
	sort.Float64s(d)
	q := 0.0
	for _, x := range d {
		if need <= 0 {
			break
		}
		q = x
		need -= per
	}
	return q
}

// BestGeoLM: GeoLM's choice - the leader domain with the lowest modelled latency.
func BestGeoLM(l [][]float64, W, R []float64, per int) (int, float64) {
	best, bc := 0, math.Inf(1)
	for z := range l {
		if c := RaftCost(l, W, R, z, per); c < bc {
			best, bc = z, c
		}
	}
	return best, bc
}
