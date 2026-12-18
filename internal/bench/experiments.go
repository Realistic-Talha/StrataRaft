package bench

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
)

// Paper order (Fig. 8): Raft, PigPaxos, Mencius, GeoLM, FR, CD-Raft; then ours.
var Protocols = []string{"raft", "pigpaxos", "mencius", "geolm", "fr", "cdraft", "praft"}

// Labels, if set, restricts an experiment to the runs with these labels.
var Labels []string

func even(n, t int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = t
	}
	return s
}

// Experiments mirrors Section IV of the paper (Figs. 8-11) plus our own
// failure and read-ratio experiments.
func Experiments(name string, threads int) []Run {
	std := []string{"BJ", "SH", "GZ"}
	var runs []Run
	add := func(r Run) {
		for _, p := range Protocols {
			x := r
			x.Protocol = p
			x.Adaptive = true // only affects cdraft / praft (FR and Raft have fixed leaders)
			runs = append(runs, x)
		}
	}
	switch name {
	case "overall": // Fig. 8: YCSB Load, A, B, C on BJ-SH-GZ
		for _, w := range []struct {
			l   string
			rr  float64
			ins bool
		}{{"Load", 0, true}, {"A", 0.5, false}, {"B", 0.95, false}, {"C", 1, false}} {
			add(Run{Exp: name, Label: w.l, Sites: std, Share: even(3, threads), ReadRatio: w.rr, Insert: w.ins})
		}
	case "dist": // Fig. 9: 8-1-1 client distribution, 50% reads
		for s := range std {
			sh := even(3, threads/4)
			sh[s] = threads * 2
			add(Run{Exp: name, Label: std[s] + "80", Sites: std, Share: sh, ReadRatio: 0.5})
		}
	case "topo": // Fig. 10: four three-domain topologies
		for _, t := range [][]string{{"BJ", "SH", "GY"}, {"BJ", "SH", "GZ"}, {"BJ", "GZ", "GY"}, {"SH", "GZ", "GY"}} {
			add(Run{Exp: name, Label: t[0] + "-" + t[1] + "-" + t[2], Sites: t, Share: even(3, threads), ReadRatio: 0.5})
		}
	case "domains": // Fig. 11: 2, 3, 4 domains
		for _, t := range [][]string{{"BJ", "SH"}, {"BJ", "SH", "GZ"}, {"BJ", "SH", "GZ", "GY"}} {
			add(Run{Exp: name, Label: fmt.Sprintf("%dD", len(t)), Sites: t, Share: even(len(t), threads), ReadRatio: 0.5})
		}
	case "readratio": // ours: where does LeaseRaft pay off?
		for _, rr := range []float64{0, 0.25, 0.5, 0.75, 0.9, 0.95, 0.99, 1} {
			for _, p := range []string{"cdraft", "praft"} {
				runs = append(runs, Run{Exp: name, Label: fmt.Sprintf("R%02.0f", rr*100), Protocol: p, Sites: std,
					Share: even(3, threads), ReadRatio: rr})
			}
		}
	case "lincheck": // ours: stale-read check under heavy contention (100 hot keys)
		for _, p := range Protocols {
			for _, rr := range []float64{0.5, 0.95} {
				runs = append(runs, Run{Exp: name, Label: fmt.Sprintf("R%02.0f", rr*100), Protocol: p, Sites: std,
					Share: even(3, threads), ReadRatio: rr, Records: 100, Check: true})
			}
		}
	case "fault": // ours (proposal objective 4): availability under failures, workload A.
		// The killed servers restart from their disk 2 s later and must catch up.
		// Mencius cannot restart a server from disk (that needs state transfer),
		// so its failures are permanent and exercise slot revocation instead.
		for _, f := range []string{"gl-follower", "gl", "domain", "gl-domain"} {
			for _, p := range Protocols {
				if p == "fr" {
					continue // fails exactly like CD-Raft
				}
				restart := 2.0
				if p == "mencius" {
					restart = 0
				}
				runs = append(runs, Run{Exp: name, Label: f, Protocol: p, Sites: std, Share: even(3, threads),
					ReadRatio: 0.5, Check: true, Adaptive: true, Faults: []Fault{{AtSec: 3, What: f, Restart: restart}}})
			}
		}
	case "adaptive": // paper III-E: periodic placement under a workload shift.
		// 12 s with 80% of the clients in BJ, then 12 s with 80% in GZ; 50% reads.
		ph := [][]int{{threads * 2, threads / 4, threads / 4}, {threads / 4, threads / 4, threads * 2}}
		for _, p := range []string{"cdraft", "praft"} {
			for _, ad := range []bool{false, true} {
				l := "static"
				if ad {
					l = "adaptive"
				}
				runs = append(runs, Run{Exp: name, Label: l, Protocol: p, Sites: std, Share: []int{threads * 2, threads / 4, threads * 2},
					ReadRatio: 0.5, Adaptive: ad, Phases: ph, PhaseSec: 12})
			}
		}
	case "crash": // ours: every server crashes at once and recovers from disk;
		// the linearizability checker then verifies no acknowledged write was lost.
		for _, p := range Protocols {
			if p == "mencius" {
				continue // no restart from disk (see fault)
			}
			runs = append(runs, Run{Exp: name, Label: "all", Protocol: p, Sites: std, Share: even(3, threads),
				ReadRatio: 0.5, Records: 1000, Check: true, Faults: []Fault{{AtSec: 3, What: "all", Restart: 1}}})
		}
	}
	return runs
}

// median combines repetitions: every reported number is the median over reps.
func median(rs []*Result) *Result {
	if len(rs) == 1 {
		return rs[0]
	}
	med := func(f func(*Result) float64) float64 {
		v := make([]float64, len(rs))
		for i, r := range rs {
			v[i] = f(r)
		}
		sort.Float64s(v)
		return v[len(v)/2]
	}
	st := func(g func(*Result) *Stats) Stats {
		return Stats{N: int(med(func(r *Result) float64 { return float64(g(r).N) })),
			Avg: med(func(r *Result) float64 { return g(r).Avg }),
			P50: med(func(r *Result) float64 { return g(r).P50 }),
			P99: med(func(r *Result) float64 { return g(r).P99 })}
	}
	out := *rs[len(rs)/2]
	out.All = st(func(r *Result) *Stats { return &r.All })
	out.Read = st(func(r *Result) *Stats { return &r.Read })
	out.Write = st(func(r *Result) *Stats { return &r.Write })
	out.Throughput = med(func(r *Result) float64 { return r.Throughput })
	for s := range out.PerSite {
		s := s
		out.PerSite[s] = st(func(r *Result) *Stats { return &r.PerSite[s] })
	}
	out.Reps = len(rs)
	return &out
}

func RunAll(name string, threads int, o *Options) error {
	runs := Experiments(name, threads)
	if len(runs) == 0 {
		return fmt.Errorf("unknown experiment %q", name)
	}
	if len(Labels) > 0 {
		var keep []Run
		for _, r := range runs {
			for _, l := range Labels {
				if r.Label == l {
					keep = append(keep, r)
				}
			}
		}
		runs = keep
	}
	out := filepath.Join(o.WorkDir, name+".json")
	var results []*Result
	for i, r := range runs {
		log.Printf("[%s %d/%d] %s %s ...", name, i+1, len(runs), r.Label, r.Protocol)
		var reps []*Result
		for k := 0; k < o.Reps; k++ {
			res, err := Execute(r, o)
			if err != nil {
				log.Printf("  FAILED: %v", err)
				continue
			}
			reps = append(reps, res)
		}
		if len(reps) == 0 {
			continue
		}
		res := median(reps)
		if len(r.Faults) > 0 || len(r.Phases) > 0 {
			// timelines come from one representative run: the median one
			sort.Slice(reps, func(i, j int) bool { return reps[i].All.Avg < reps[j].All.Avg })
			res = reps[len(reps)/2]
		}
		log.Printf("  GL=%s lease=%v avg=%.1f p99=%.1f rd=%.1f wr=%.1f tput=%.0f/s local=%d failed=%d",
			res.GLSite, res.LeaseSites, res.All.Avg, res.All.P99, res.Read.Avg, res.Write.Avg, res.Throughput, res.LocalReads, res.Failed)
		results = append(results, res)
		b, _ := json.MarshalIndent(results, "", " ")
		os.WriteFile(out, b, 0o644)
	}
	return nil
}
