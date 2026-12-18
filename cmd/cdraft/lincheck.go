package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"cdraft/internal/client"
)

// runLincheck looks for linearizability violations of the "stale / future read"
// kind in the recorded histories of every run directory matching -glob:
//
//   - a read returns the value of write W, but some write W' to the same key
//     was invoked after W completed and itself completed before the read was
//     invoked (W' must be ordered after W and before the read): STALE read;
//   - a read returns a value whose write was invoked after the read completed:
//     FUTURE read;
//   - a read returns a value id that was never written: PHANTOM read.
//
// Each write writes a unique value id; the pre-loaded value has id 0.
func runLincheck(args []string) {
	fs := flag.NewFlagSet("lincheck", flag.ExitOnError)
	glob := fs.String("glob", "results/lincheck_*", "run directories")
	fs.Parse(args)
	dirs, _ := filepath.Glob(*glob)
	sort.Strings(dirs)
	total := 0
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.ops"))
		var ops []client.OpRec
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var o []client.OpRec
			json.Unmarshal(b, &o)
			ops = append(ops, o...)
		}
		reads, writes, stale, future, phantom := check(ops)
		total += stale + future + phantom
		fmt.Printf("%-28s reads=%6d writes=%6d  stale=%d future=%d phantom=%d\n", filepath.Base(d), reads, writes, stale, future, phantom)
	}
	if total == 0 {
		fmt.Println("no violations found")
	} else {
		fmt.Println("VIOLATIONS FOUND:", total)
	}
}

func check(ops []client.OpRec) (reads, writes, stale, future, phantom int) {
	type w struct{ inv, comp int64 }
	byKey := map[string][]client.OpRec{}
	for _, o := range ops {
		byKey[o.Key] = append(byKey[o.Key], o)
	}
	for _, kops := range byKey {
		wr := map[uint64]w{}
		var ws []w
		for _, o := range kops {
			if !o.Read {
				wr[o.Val] = w{o.Inv, o.Resp}
				ws = append(ws, w{o.Inv, o.Resp})
				writes++
			}
		}
		// writes sorted by invocation; sufMin[i] = min completion among ws[i:]
		sort.Slice(ws, func(i, j int) bool { return ws[i].inv < ws[j].inv })
		suf := make([]int64, len(ws)+1)
		suf[len(ws)] = 1<<63 - 1
		for i := len(ws) - 1; i >= 0; i-- {
			suf[i] = ws[i].comp
			if suf[i+1] < suf[i] {
				suf[i] = suf[i+1]
			}
		}
		for _, o := range kops {
			if !o.Read {
				continue
			}
			reads++
			var after int64 // the returned write completed at...
			if o.Val == 0 {
				after = -1 // initial value: any completed write before the read makes it stale
			} else {
				src, ok := wr[o.Val]
				if !ok {
					phantom++
					continue
				}
				if src.inv > o.Resp {
					future++
					continue
				}
				after = src.comp
			}
			// any write invoked after `after` that completed before the read began?
			i := sort.Search(len(ws), func(i int) bool { return ws[i].inv > after })
			if suf[i] < o.Inv {
				stale++
			}
		}
	}
	return
}
