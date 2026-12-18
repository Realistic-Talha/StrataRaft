package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"cdraft/internal/bench"
	"cdraft/internal/client"
)

// Categorical slots 1-7 of the validated reference palette; colour follows the
// protocol (slots 1-4 were assigned first, the added baselines take 5-7).
var protoColor = map[string]string{"raft": "#257de0", "fr": "#f47230", "cdraft": "#00b894", "praft": "#f2a600",
	"pigpaxos": "#ee7fac", "mencius": "#008a17", "geolm": "#6a4ce2",
	"cdraft-static": "#257de0", "cdraft-adaptive": "#f47230", "praft-static": "#00b894", "praft-adaptive": "#f2a600"}
var protoName = map[string]string{"raft": "Raft", "fr": "FR", "cdraft": "CD-Raft", "praft": "LeaseRaft (ours)",
	"pigpaxos": "PigPaxos", "mencius": "Mencius", "geolm": "GeoLM",
	"cdraft-static": "CD-Raft static", "cdraft-adaptive": "CD-Raft adaptive", "praft-static": "LeaseRaft static", "praft-adaptive": "LeaseRaft adaptive"}

const (
	txt1 = "#191919"
	txt2 = "#666666"
	grid = "#e6e6e6"
)

func load(dir, exp string) []bench.Result {
	b, err := os.ReadFile(filepath.Join(dir, exp+".json"))
	if err != nil {
		return nil
	}
	var r []bench.Result
	json.Unmarshal(b, &r)
	return r
}

func niceMax(v float64) float64 {
	if v <= 0 {
		return 1
	}
	step := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*step >= v {
			return m * step
		}
	}
	return 10 * step
}

// Chart geometry. The defaults suit the Markdown report; paper mode
// (CDRAFT_PAPER=1) draws narrower charts with larger text, so they stay
// legible when scaled to one column of a two-column paper.
var (
	cW  = 760.0
	fsc = 1.0
)

func fz(v float64) string { return fmt.Sprintf("%.0f", v*fsc) }

// legendRows lays out legend entries left to right, wrapping at maxX.
func legendRows(widths []float64, x0, maxX float64) (xs, rows []float64) {
	x, r := x0, 0.0
	for _, w := range widths {
		if x+w > maxX && x > x0 {
			x, r = x0, r+1
		}
		xs, rows = append(xs, x), append(rows, r)
		x += w
	}
	return
}

// axisMax: a y-axis top with 5 readable ticks, tighter than niceMax
// (108 -> 120 rather than 200), so the data fills the plot.
func axisMax(v float64) float64 {
	if v <= 0 {
		return 1
	}
	step := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		if m*step >= v {
			return m * step
		}
	}
	return 10 * step
}

func ticks(max float64) []float64 {
	var t []float64
	for i := 0; i <= 5; i++ {
		t = append(t, max*float64(i)/5)
	}
	return t
}

type metric struct {
	key, title string
	get        func(r *bench.Result) bench.Stats
}

var metrics = []metric{
	{"all", "Average latency (ms)", func(r *bench.Result) bench.Stats { return r.All }},
	{"write", "Average write latency (ms)", func(r *bench.Result) bench.Stats { return r.Write }},
	{"read", "Average read latency (ms)", func(r *bench.Result) bench.Stats { return r.Read }},
}

// barChart: grouped bars (average) with a P99 tick above each bar, as in the paper.
func barChart(path, title string, res []bench.Result, m metric) {
	var labels, protos []string
	seenL, seenP := map[string]bool{}, map[string]bool{}
	val := map[[2]string]bench.Stats{}
	for i := range res {
		r := &res[i]
		s := m.get(r)
		if s.N == 0 {
			continue
		}
		if !seenL[r.Label] {
			seenL[r.Label] = true
			labels = append(labels, r.Label)
		}
		if !seenP[r.Protocol] {
			seenP[r.Protocol] = true
			protos = append(protos, r.Protocol)
		}
		val[[2]string{r.Label, r.Protocol}] = s
	}
	if len(labels) == 0 {
		return
	}
	ymax := 0.0
	for _, s := range val {
		ymax = math.Max(ymax, s.P99)
	}
	ymax = axisMax(ymax * 1.05)
	W := cW
	L, R, B := 48+8*fsc, 16.0, 30+14*fsc
	var lw []float64
	for _, p := range protos {
		lw = append(lw, (18+float64(len(protoName[p]))*7)*fsc+12)
	}
	lw = append(lw, (26+8*7)*fsc)
	lxs, lrows := legendRows(lw, L, W-R)
	rowH := 18 * fsc
	T := 34 + rowH*(lrows[len(lrows)-1]+1) + 6
	ph := 252.0
	H := T + ph + B
	pw := W - L - R
	y := func(v float64) float64 { return T + ph - v/ymax*ph }
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" font-family="Segoe UI, Helvetica, Arial, sans-serif">`, W, H, W, H)
	fmt.Fprintf(&sb, `<rect width="100%%" height="100%%" fill="#ffffff"/>`)
	fmt.Fprintf(&sb, `<text x="%.0f" y="22" font-size="`+fz(15)+`" font-weight="600" fill="%s">%s</text>`, L, txt1, title)
	// legend
	sq := 12 * fsc
	for i, p := range protos {
		lx, ly := lxs[i], 34+rowH*lrows[i]
		fmt.Fprintf(&sb, `<rect x="%.0f" y="%.1f" width="%.1f" height="%.1f" rx="3" fill="%s"/><text x="%.1f" y="%.1f" font-size="`+fz(12)+`" fill="%s">%s</text>`, lx, ly, sq, sq, protoColor[p], lx+sq+4, ly+sq-1.5, txt1, protoName[p])
	}
	{
		i := len(lw) - 1
		lx, ly := lxs[i], 34+rowH*lrows[i]+sq/2
		fmt.Fprintf(&sb, `<line x1="%.0f" y1="%.1f" x2="%.0f" y2="%.1f" stroke="%s" stroke-width="2"/><circle cx="%.0f" cy="%.1f" r="3.5" fill="%s"/><text x="%.1f" y="%.1f" font-size="`+fz(12)+`" fill="%s">P99 tail</text>`, lx, ly, lx+14, ly, txt1, lx+7, ly, txt1, lx+20, ly+4*fsc, txt1)
	}
	for _, t := range ticks(ymax) {
		fmt.Fprintf(&sb, `<line x1="%.0f" y1="%.1f" x2="%.0f" y2="%.1f" stroke="%s"/>`, L, y(t), W-R, y(t), grid)
		fmt.Fprintf(&sb, `<text x="%.0f" y="%.1f" font-size="`+fz(11)+`" fill="%s" text-anchor="end">%g</text>`, L-6, y(t)+4*fsc, txt2, t)
	}
	gw := pw / float64(len(labels))
	bw := math.Min(28, (gw*0.75)/float64(len(protos)))
	for li, l := range labels {
		cx := L + gw*(float64(li)+0.5)
		x0 := cx - bw*float64(len(protos))/2
		for pi, p := range protos {
			s, ok := val[[2]string{l, p}]
			if !ok {
				continue
			}
			x := x0 + bw*float64(pi)
			h := y(0) - y(s.Avg)
			// bar with rounded data end anchored to the baseline; 2px gap between bars
			fmt.Fprintf(&sb, `<path d="M%.1f %.1f V%.1f a3 3 0 0 1 3 -3 H%.1f a3 3 0 0 1 3 3 V%.1f Z" fill="%s"><title>%s %s: avg %.1f ms, p99 %.1f ms</title></path>`,
				x+1, y(0), y(0)-math.Max(h-3, 0), x+bw-4, y(0), protoColor[p], l, protoName[p], s.Avg, s.P99)
			fmt.Fprintf(&sb, `<circle cx="%.1f" cy="%.1f" r="3.5" fill="%s" stroke="#ffffff" stroke-width="1.5"/>`, x+bw/2, y(s.P99), txt1)
		}
		fmt.Fprintf(&sb, `<text x="%.1f" y="%.0f" font-size="`+fz(12)+`" fill="%s" text-anchor="middle">%s</text>`, cx, H-B+18*fsc, txt1, l)
	}
	fmt.Fprintf(&sb, `<line x1="%.0f" y1="%.1f" x2="%.0f" y2="%.1f" stroke="%s"/>`, L, y(0), W-R, y(0), txt2)
	sb.WriteString(`</svg>`)
	os.WriteFile(path, []byte(sb.String()), 0o644)
}

// lineChart: x = numeric labels, one line per protocol.
func lineChart(path, title, xlab string, xs []float64, series map[string][]float64, order []string, ymaxHint float64) {
	W := cW
	L, R, B := 48+8*fsc, 24.0, 30+20*fsc
	var lw []float64
	var lp []string
	for _, p := range order {
		if series[p] != nil {
			lw = append(lw, (40+float64(len(protoName[p]))*7)*fsc)
			lp = append(lp, p)
		}
	}
	lxs, lrows := legendRows(lw, 12, W-R)
	rowH := 18 * fsc
	nrows := 1.0
	if len(lrows) > 0 {
		nrows = lrows[len(lrows)-1] + 1
	}
	T := 42 + rowH*nrows + 4
	ph := 232.0
	H := T + ph + B
	pw := W - L - R
	ymax := ymaxHint
	for _, v := range series {
		for _, x := range v {
			ymax = math.Max(ymax, x)
		}
	}
	ymax = axisMax(ymax * 1.05)
	xmin, xmax := xs[0], xs[len(xs)-1]
	X := func(v float64) float64 { return L + (v-xmin)/(xmax-xmin)*pw }
	Y := func(v float64) float64 { return T + ph - v/ymax*ph }
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" font-family="Segoe UI, Helvetica, Arial, sans-serif"><rect width="100%%" height="100%%" fill="#ffffff"/>`, W, H, W, H)
	fmt.Fprintf(&sb, `<text x="%.0f" y="22" font-size="`+fz(14)+`" font-weight="600" fill="%s">%s</text>`, 12.0, txt1, title)
	for _, t := range ticks(ymax) {
		fmt.Fprintf(&sb, `<line x1="%.0f" y1="%.1f" x2="%.0f" y2="%.1f" stroke="%s"/><text x="%.0f" y="%.1f" font-size="`+fz(11)+`" fill="%s" text-anchor="end">%g</text>`, L, Y(t), L+pw, Y(t), grid, L-6, Y(t)+4*fsc, txt2, t)
	}
	for _, t := range xticks(xmin, xmax) {
		fmt.Fprintf(&sb, `<text x="%.1f" y="%.0f" font-size="`+fz(11)+`" fill="%s" text-anchor="middle">%g</text>`, X(t), H-B+16*fsc, txt2, t)
	}
	fmt.Fprintf(&sb, `<text x="%.1f" y="%.0f" font-size="`+fz(12)+`" fill="%s" text-anchor="middle">%s</text>`, L+pw/2, H-8, txt1, xlab)
	fmt.Fprintf(&sb, `<line x1="%.0f" y1="%.1f" x2="%.0f" y2="%.1f" stroke="%s"/>`, L, Y(0), L+pw, Y(0), txt2)
	for _, p := range order {
		v := series[p]
		if v == nil {
			continue
		}
		var pts []string
		for i, x := range v {
			pts = append(pts, fmt.Sprintf("%.1f,%.1f", X(xs[i]), Y(x)))
		}
		fmt.Fprintf(&sb, `<polyline points="%s" fill="none" stroke="%s" stroke-width="2" stroke-linejoin="round"/>`, strings.Join(pts, " "), protoColor[p])
		if len(v) <= 12 {
			for i, x := range v {
				fmt.Fprintf(&sb, `<circle cx="%.1f" cy="%.1f" r="4" fill="%s" stroke="#ffffff" stroke-width="2"><title>%s: %.1f</title></circle>`, X(xs[i]), Y(x), protoColor[p], protoName[p], x)
			}
		}
	}
	// legend (own row under the title, wraps): identity never by color alone
	for i, p := range lp {
		lx, ly := lxs[i], 42+rowH*lrows[i]
		fmt.Fprintf(&sb, `<line x1="%.0f" y1="%.0f" x2="%.0f" y2="%.0f" stroke="%s" stroke-width="2"/><circle cx="%.0f" cy="%.0f" r="4" fill="%s"/><text x="%.0f" y="%.0f" font-size="`+fz(12)+`" fill="%s">%s</text>`,
			lx, ly, lx+18, ly, protoColor[p], lx+9, ly, protoColor[p], lx+24, ly+4*fsc, txt1, protoName[p])
	}
	sb.WriteString(`</svg>`)
	os.WriteFile(path, []byte(sb.String()), 0o644)
}

func xticks(a, b float64) []float64 {
	step := niceMax((b - a) / 6)
	var t []float64
	for v := math.Ceil(a/step) * step; v <= b+1e-9; v += step {
		t = append(t, v)
	}
	return t
}

func rangeStr(v []float64) string {
	if len(v) == 0 {
		return "-"
	}
	lo, hi := v[0], v[0]
	for _, x := range v {
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	if lo == hi {
		return fmt.Sprintf("%.0f", lo)
	}
	return fmt.Sprintf("%.0f-%.0f", lo, hi)
}

func pctDrop(base, v float64) string {
	if base == 0 {
		return "-"
	}
	return fmt.Sprintf("%+.1f%%", (v-base)/base*100)
}

func runReport(args []string) {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	dir := fs.String("dir", "results", "results directory")
	fs.Parse(args)
	charts := filepath.Join(*dir, "charts")
	if os.Getenv("CDRAFT_PAPER") == "1" {
		cW, fsc = 520, 1.45
		charts = filepath.Join(*dir, "charts_paper")
	}
	os.MkdirAll(charts, 0o755)
	var md strings.Builder
	md.WriteString("# Generated result tables\n\nAll latencies in ms; every number is the median of the repetitions. Δ columns are relative changes (negative = lower latency).\n\n")

	titles := map[string]string{
		"overall": "Fig. 8 - YCSB workloads, BJ-SH-GZ",
		"dist":    "Fig. 9 - 8-1-1 client distribution (50% reads)",
		"topo":    "Fig. 10 - geographic topologies (50% reads)",
		"domains": "Fig. 11 - number of domains (50% reads)",
	}
	for _, exp := range []string{"overall", "dist", "topo", "domains"} {
		res := load(*dir, exp)
		if res == nil {
			continue
		}
		for _, m := range metrics {
			barChart(filepath.Join(charts, exp+"_"+m.key+".svg"), titles[exp]+": "+strings.ToLower(m.title), res, m)
		}
		fmt.Fprintf(&md, "## %s\n\n![](charts/%s_all.svg)\n\n", titles[exp], exp)
		md.WriteString("| Config | Protocol | GL site | Leases | Avg | P99 | Read avg | Read P99 | Write avg | Write P99 | Thrpt (op/s) | Δavg vs Raft | ΔP99 vs Raft | CD-Raft vs this (avg / P99) | LeaseRaft vs CD-Raft (avg / P99) |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
		base := map[string]*bench.Result{}
		cd := map[string]*bench.Result{}
		for i := range res {
			if res[i].Protocol == "raft" {
				base[res[i].Label] = &res[i]
			}
			if res[i].Protocol == "cdraft" {
				cd[res[i].Label] = &res[i]
			}
		}
		for i := range res {
			r := &res[i]
			b, c := base[r.Label], cd[r.Label]
			d1, d2, d3, d4 := "-", "-", "-", "-"
			if b != nil && r.Protocol != "raft" {
				d1, d2 = pctDrop(b.All.Avg, r.All.Avg), pctDrop(b.All.P99, r.All.P99)
			}
			if c != nil && r.Protocol != "cdraft" && r.Protocol != "praft" {
				d3 = pctDrop(r.All.Avg, c.All.Avg) + " / " + pctDrop(r.All.P99, c.All.P99)
			}
			if c != nil && r.Protocol == "praft" {
				d4 = pctDrop(c.All.Avg, r.All.Avg) + " / " + pctDrop(c.All.P99, r.All.P99)
			}
			fmt.Fprintf(&md, "| %s | %s | %s | %s | %.1f | %.1f | %.1f | %.1f | %.1f | %.1f | %.0f | %s | %s | %s | %s |\n",
				r.Label, protoName[r.Protocol], r.GLSite, strings.Join(r.LeaseSites, ","), r.All.Avg, r.All.P99, r.Read.Avg, r.Read.P99,
				r.Write.Avg, r.Write.P99, r.Throughput, d1, d2, d3, d4)
		}
		fmt.Fprintf(&md, "\nWrite latency: ![](charts/%s_write.svg)\n\nRead latency: ![](charts/%s_read.svg)\n\n", exp, exp)
	}

	if res := load(*dir, "readratio"); res != nil {
		var xs []float64
		ser := map[string][]float64{}
		p99 := map[string][]float64{}
		md.WriteString("## Read-ratio sweep (ours): CD-Raft vs LeaseRaft, BJ-SH-GZ\n\n![](charts/readratio_avg.svg)\n\n![](charts/readratio_p99.svg)\n\n| Read % | Protocol | GL | Leases | Avg | P99 | Read avg | Write avg | Thrpt | Δavg vs CD-Raft |\n|---|---|---|---|---|---|---|---|---|---|\n")
		var cdAvg float64
		for i := range res {
			r := &res[i]
			if r.Protocol == "cdraft" {
				xs = append(xs, r.ReadRatio*100)
				cdAvg = r.All.Avg
			}
			ser[r.Protocol] = append(ser[r.Protocol], r.All.Avg)
			p99[r.Protocol] = append(p99[r.Protocol], r.All.P99)
			d := "-"
			if r.Protocol == "praft" {
				d = pctDrop(cdAvg, r.All.Avg)
			}
			fmt.Fprintf(&md, "| %.0f | %s | %s | %s | %.1f | %.1f | %.1f | %.1f | %.0f | %s |\n", r.ReadRatio*100, protoName[r.Protocol], r.GLSite,
				strings.Join(r.LeaseSites, ","), r.All.Avg, r.All.P99, r.Read.Avg, r.Write.Avg, r.Throughput, d)
		}
		if len(xs) > 1 {
			lineChart(filepath.Join(charts, "readratio_avg.svg"), "Average latency vs read ratio", "reads (%)", xs, ser, []string{"cdraft", "praft"}, 0)
			lineChart(filepath.Join(charts, "readratio_p99.svg"), "P99 latency vs read ratio", "reads (%)", xs, p99, []string{"cdraft", "praft"}, 0)
		}
		md.WriteString("\n")
	}

	if res := load(*dir, "adaptive"); res != nil {
		md.WriteString("## Online placement under a workload shift (paper III-E)\n\n50% reads; 0-12 s: 80% of clients in BJ, 12-24 s: 80% in GZ. Tp = 100 x cross-domain RTT.\n\n")
		md.WriteString("| Protocol | Placement | Phase 1 avg | Phase 2 avg | Phase 2, last 6 s | Leader changes |\n|---|---|---|---|---|---|\n")
		ser := map[string][]float64{}
		var xs []float64
		for i := range res {
			r := &res[i]
			w := int(r.WarmupSec * 10)
			ph := int(r.PhaseSec * 10)
			avg := func(a, b int) float64 {
				var n, s float64
				for k := a; k < b && k < len(r.Timeline); k++ {
					n += r.Timeline[k][0]
					s += r.Timeline[k][0] * r.Timeline[k][1]
				}
				if n == 0 {
					return 0
				}
				return s / n
			}
			ch := 0
			for _, e := range r.Elections {
				if strings.Contains(e, "GLOBAL") {
					ch++
				}
			}
			fmt.Fprintf(&md, "| %s | %s | %.1f | %.1f | %.1f | %d |\n", protoName[r.Protocol], r.Label, avg(w, w+ph), avg(w+ph, w+2*ph), avg(w+2*ph-60, w+2*ph), ch)
			key := r.Protocol + "-" + r.Label
			var v []float64
			xs = xs[:0]
			for sec := 0; sec < 2*ph/10; sec++ {
				v = append(v, avg(w+sec*10, w+sec*10+10))
				xs = append(xs, float64(sec))
			}
			ser[key] = v
		}
		lineChart(filepath.Join(charts, "adaptive.svg"), "Avg latency (ms), 1 s bins", "seconds (80% of clients move BJ -> GZ at 12 s)",
			append([]float64{}, xs...), ser, []string{"cdraft-static", "cdraft-adaptive", "praft-static", "praft-adaptive"}, 0)
		md.WriteString("\n![](charts/adaptive.svg)\n\n")
	}

	// linearizability of every recorded history
	var lin strings.Builder
	for _, g := range []string{filepath.Join(*dir, "lincheck_*"), filepath.Join(*dir, "fault_*"), filepath.Join(*dir, "crash_*"), filepath.Join("results_nodurable", "crash_*")} {
		dirs, _ := filepath.Glob(g)
		for _, d := range dirs {
			files, _ := filepath.Glob(filepath.Join(d, "*.ops"))
			if len(files) == 0 {
				continue
			}
			var ops []client.OpRec
			for _, f := range files {
				b, _ := os.ReadFile(f)
				var o []client.OpRec
				json.Unmarshal(b, &o)
				ops = append(ops, o...)
			}
			rd, wr, st, fu, ph := check(ops)
			name := filepath.Base(d)
			if strings.HasPrefix(g, "results_nodurable") {
				name += " (persistence OFF)"
			}
			fmt.Fprintf(&lin, "| %s | %d | %d | %d | %d | %d |\n", name, rd, wr, st, fu, ph)
		}
	}
	if lin.Len() > 0 {
		md.WriteString("## Linearizability check\n\n| Run | reads | writes | stale | future | phantom |\n|---|---|---|---|---|---|\n")
		md.WriteString(lin.String())
		md.WriteString("\n")
	}
	if res := load(*dir, "crash"); res != nil {
		md.WriteString("## Full-cluster crash: all 9 servers killed, restarted 1 s later from disk\n\n| Protocol | WAL replay per server (ms) | catch-up after restart (ms) | outage (s) |\n|---|---|---|---|\n")
		for i := range res {
			r := &res[i]
			w := int(r.WarmupSec * 10)
			f := w + int(r.Faults[0].AtSec*10)
			zero := 0
			for b := f; b < len(r.Timeline)-2; b++ {
				if r.Timeline[b][0] == 0 {
					zero++
				}
			}
			fmt.Fprintf(&md, "| %s | %s | %s | %.1f |\n", protoName[r.Protocol], rangeStr(r.ReplayMs), rangeStr(r.CatchUpMs), float64(zero)/10)
		}
		md.WriteString("\n")
	}

	if res := load(*dir, "fault"); res != nil {
		md.WriteString("## Failures (ours, proposal objective 4): workload A, BJ-SH-GZ, fault injected 3 s into the measured window\n\n")
		md.WriteString("| Scenario | Protocol | Outage (s, 100 ms bins with zero completions) | Ops in 2 s after fault vs 2 s before | Failed ops | Restarted servers caught up after (ms) |\n|---|---|---|---|---|---|\n")
		byLabel := map[string]map[string][]float64{}
		var order []string
		for i := range res {
			r := &res[i]
			w := int(r.WarmupSec * 10)
			f := w + int(r.Faults[0].AtSec*10)
			zero := 0
			var before, after float64
			for b := w; b < len(r.Timeline)-1; b++ {
				c := r.Timeline[b][0]
				if b >= f && c == 0 {
					zero++
				}
				if b >= f-20 && b < f {
					before += c
				}
				if b >= f && b < f+20 {
					after += c
				}
			}
			fmt.Fprintf(&md, "| %s | %s | %.1f | %.0f%% | %d | %s |\n", r.Label, protoName[r.Protocol], float64(zero)/10, after/math.Max(before, 1)*100, r.Failed, rangeStr(r.CatchUpMs))
			if byLabel[r.Label] == nil {
				byLabel[r.Label] = map[string][]float64{}
				order = append(order, r.Label)
			}
			var tp []float64
			for b := f - 20; b < f+60 && b < len(r.Timeline)-2; b++ {
				tp = append(tp, r.Timeline[b][0]*10)
			}
			byLabel[r.Label][r.Protocol] = tp
		}
		md.WriteString("\n")
		for _, l := range order {
			s := byLabel[l]
			n := 0
			for _, v := range s {
				if n == 0 || len(v) < n {
					n = len(v)
				}
			}
			var xs []float64
			for i := 0; i < n; i++ {
				xs = append(xs, float64(i-20)/10)
			}
			for k := range s {
				s[k] = s[k][:n]
			}
			lineChart(filepath.Join(charts, "fault_"+l+".svg"), "Throughput (op/s) around failure: "+l, "seconds since fault", xs, s, []string{"raft", "pigpaxos", "mencius", "geolm", "cdraft", "praft"}, 0)
			fmt.Fprintf(&md, "![](charts/fault_%s.svg)\n\n", l)
		}
	}
	os.WriteFile(filepath.Join(*dir, "TABLES.md"), []byte(md.String()), 0o644)
	fmt.Println("wrote", filepath.Join(*dir, "TABLES.md"), "and charts in", charts)
}
