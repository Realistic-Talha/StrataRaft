// cdraft: Raft / CD-Raft / LeaseRaft replicated key-value store and benchmark.
//
//	cdraft node   -config cluster.json -id 3          run one server process
//	cdraft client -config cluster.json -id 1000 ...   run one YCSB-style client process
//	cdraft bench  -exp overall,dist,...               run experiments (spawns the above)
//	cdraft model                                      print the latency-model placement decisions
//	cdraft report                                     build results/REPORT.md tables + SVG charts
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cdraft/internal/bench"
	"cdraft/internal/client"
	"cdraft/internal/config"
	"cdraft/internal/node"
	"cdraft/internal/transport"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: cdraft node|client|bench|model|report [flags]")
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "node":
		runNode(args)
	case "client":
		runClient(args)
	case "bench":
		runBench(args)
	case "model":
		runModel(args)
	case "report":
		runReport(args)
	case "lincheck":
		runLincheck(args)
	default:
		log.Fatalf("unknown command %q", cmd)
	}
}

func runNode(args []string) {
	fs := flag.NewFlagSet("node", flag.ExitOnError)
	cfgPath := fs.String("config", "", "cluster json")
	id := fs.Int("id", 0, "node id")
	records := fs.Int("records", 100000, "pre-loaded records")
	data := fs.String("data", "", "data directory for the WAL and hard state (empty: in-memory, no persistence)")
	fs.Parse(args)
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	var eps []transport.Endpoint
	var self transport.Endpoint
	for _, n := range cfg.Nodes {
		e := transport.Endpoint{ID: n.ID, Site: n.Site, Addr: n.Addr}
		eps = append(eps, e)
		if n.ID == *id {
			self = e
		}
	}
	for _, c := range cfg.Clients {
		eps = append(eps, transport.Endpoint{ID: c.ID, Site: c.Site, Addr: c.Addr})
	}
	t, err := transport.New(self, eps, cfg.RTT, cfg.JitterMs)
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Protocol == config.Mencius {
		m := node.NewMencius(cfg, *id, *records, *data)
		m.Attach(t)
		log.Printf("node %d up (%s, site %s)", *id, cfg.Protocol, cfg.Sites[self.Site])
		m.Run()
		return
	}
	nd := node.New(cfg, *id, *records, *data)
	nd.Attach(t)
	log.Printf("node %d up (%s, site %s)", *id, cfg.Protocol, cfg.Sites[self.Site])
	nd.Run()
}

func runClient(args []string) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	cfgPath := fs.String("config", "", "cluster json")
	id := fs.Int("id", 1000, "client id")
	read := fs.Float64("read", 0.5, "read ratio")
	insert := fs.Bool("insert", false, "insert-only (YCSB Load)")
	records := fs.Int("records", 100000, "record count")
	warm := fs.Duration("warmup", 2*time.Second, "warm-up (not measured)")
	dur := fs.Duration("dur", 10*time.Second, "measured duration")
	to := fs.Duration("timeout", 300*time.Millisecond, "request timeout before retry")
	out := fs.String("out", "client.json", "output file")
	check := fs.Bool("check", false, "record operations for the linearizability checker")
	phases := fs.String("phases", "", "active threads per phase, e.g. 16,2 (workload shift)")
	phaseDur := fs.Duration("phasedur", 10*time.Second, "phase length")
	fs.Parse(args)
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	c, err := client.New(cfg, *id)
	if err != nil {
		log.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := c.Run(client.Params{ReadRatio: *read, Insert: *insert, Records: *records, Warmup: *warm,
		Duration: *dur, Timeout: *to, Out: *out, Check: *check, Phases: parseInts(*phases), PhaseDur: *phaseDur}); err != nil {
		log.Fatal(err)
	}
}

func runBench(args []string) {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	exps := fs.String("exp", "overall", "comma separated: overall,dist,topo,domains,readratio,fault")
	dur := fs.Duration("dur", 10*time.Second, "measured duration per run")
	warm := fs.Duration("warmup", 2*time.Second, "warm-up per run")
	threads := fs.Int("threads", 8, "client threads per site")
	records := fs.Int("records", 100000, "pre-loaded records")
	jitter := fs.Float64("jitter", 0.5, "one-way jitter sigma (ms)")
	outDir := fs.String("out", "results", "output directory")
	protos := fs.String("protocols", "", "restrict protocols (comma separated)")
	reps := fs.Int("reps", 3, "repetitions per point (median is reported)")
	labels := fs.String("labels", "", "restrict runs to these labels (comma separated), e.g. gl")
	data := fs.String("data", filepath.Join(os.TempDir(), "cdraft-data"), "where servers keep their WAL; \"none\" = in-memory servers")
	fs.Parse(args)
	exe, _ := os.Executable()
	os.MkdirAll(*outDir, 0o755)
	if *protos != "" {
		bench.Protocols = strings.Split(*protos, ",")
	}
	if *labels != "" {
		bench.Labels = strings.Split(*labels, ",")
	}
	o := &bench.Options{Exe: exe, WorkDir: *outDir, Warmup: *warm, Duration: *dur, Records: *records, Jitter: *jitter, Reps: *reps, DataRoot: *data}
	if *data == "none" {
		o.DataRoot = ""
	}
	for _, e := range strings.Split(*exps, ",") {
		if err := bench.RunAll(e, *threads, o); err != nil {
			log.Fatal(err)
		}
	}
}

func parseInts(s string) []int {
	var out []int
	for _, f := range strings.Split(s, ",") {
		if f == "" {
			continue
		}
		var v int
		fmt.Sscan(f, &v)
		out = append(out, v)
	}
	return out
}
