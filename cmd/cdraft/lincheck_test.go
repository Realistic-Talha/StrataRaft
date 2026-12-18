package main

import (
	"testing"

	"cdraft/internal/client"
)

func TestCheckerDetectsStaleRead(t *testing.T) {
	ops := []client.OpRec{
		{Key: "k", Val: 1, Inv: 0, Resp: 10},
		{Key: "k", Val: 2, Inv: 20, Resp: 30},
		{Key: "k", Read: true, Val: 1, Inv: 40, Resp: 50}, // stale: write 2 finished before
		{Key: "k", Read: true, Val: 2, Inv: 25, Resp: 28}, // fine: concurrent with write 2
		{Key: "k", Read: true, Val: 0, Inv: 15, Resp: 16}, // stale: initial value after write 1
		{Key: "k", Read: true, Val: 9, Inv: 15, Resp: 16}, // phantom
	}
	_, _, stale, future, phantom := check(ops)
	if stale != 2 || future != 0 || phantom != 1 {
		t.Fatalf("stale=%d future=%d phantom=%d", stale, future, phantom)
	}
}
