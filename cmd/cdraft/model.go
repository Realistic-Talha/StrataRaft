package main

import (
	"flag"
	"fmt"

	"cdraft/internal/bench"
	"cdraft/internal/placement"
)

// runModel prints what the latency models decide for the paper's setups.
func runModel(args []string) {
	fs := flag.NewFlagSet("model", flag.ExitOnError)
	fs.Parse(args)
	sites := [][]string{{"BJ", "SH", "GZ"}, {"BJ", "SH", "GY"}, {"BJ", "GZ", "GY"}, {"SH", "GZ", "GY"}, {"BJ", "SH"}, {"BJ", "SH", "GZ", "GY"}}
	for _, s := range sites {
		N := len(s)
		l := make([][]float64, N)
		for i := range s {
			l[i] = make([]float64, N)
			for j := range s {
				if i != j {
					l[i][j] = bench.RTT(s[i], s[j]) / 2
				}
			}
		}
		for _, rr := range []float64{0, 0.5, 0.95, 1} {
			W := make([]float64, N)
			R := make([]float64, N)
			for i := range W {
				W[i] = (1 - rr) / float64(N)
				R[i] = rr / float64(N)
			}
			z, c := placement.BestCDRaft(l, W, R)
			pz, ls, pc := placement.BestPRaft(l, W, R)
			var lsn []string
			for _, g := range ls {
				lsn = append(lsn, s[g])
			}
			fmt.Printf("%-12v read=%.2f  CD-Raft GL=%s (model %.1f ms/op)   LeaseRaft GL=%s leases=%v (model %.1f ms/op)\n",
				s, rr, s[z], c, s[pz], lsn, pc)
		}
	}
}
