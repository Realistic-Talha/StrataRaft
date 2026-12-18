package storage

import (
	"os"
	"path/filepath"
	"testing"

	"cdraft/internal/proto"
)

func ent(term, idx uint64, key string) proto.Entry {
	return proto.Entry{Term: term, Index: idx, Op: proto.OpPut, Key: key, Val: []byte("v-" + key), Client: 1001, Req: idx, Origin: 2, SentAt: 7}
}

func TestRecoverTruncateAndTornTail(t *testing.T) {
	dir := t.TempDir()
	s, hs, log, existed, err := Open(dir)
	if err != nil || existed || len(log) != 1 || hs.DVoted != -1 {
		t.Fatalf("fresh open: %v %v %d %+v", err, existed, len(log), hs)
	}
	for i := uint64(1); i <= 5; i++ {
		e := ent(1, i, "k")
		s.Append(&e)
	}
	s.Truncate(3) // a new leader overwrote entries 4 and 5
	e4 := ent(2, 4, "x")
	s.Append(&e4)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveHardState(HardState{DTerm: 2, DVoted: 4, GTerm: 3, GVoted: 1}); err != nil {
		t.Fatal(err)
	}
	s.f.Close()

	// simulate a crash in the middle of writing the next record
	f, _ := os.OpenFile(filepath.Join(dir, "wal.log"), os.O_APPEND|os.O_WRONLY, 0o644)
	f.Write([]byte{recEntry, 1, 2, 3})
	f.Close()

	s2, hs2, log2, existed, err := Open(dir)
	if err != nil || !existed {
		t.Fatalf("reopen: %v %v", err, existed)
	}
	if hs2 != (HardState{DTerm: 2, DVoted: 4, GTerm: 3, GVoted: 1}) {
		t.Fatalf("hard state %+v", hs2)
	}
	if len(log2) != 5 || log2[4].Term != 2 || log2[4].Key != "x" || log2[3].Key != "k" || string(log2[2].Val) != "v-k" {
		t.Fatalf("log %+v", log2)
	}
	if log2[1].Client != 1001 || log2[1].Origin != 2 || log2[1].SentAt != 7 {
		t.Fatalf("fields lost: %+v", log2[1])
	}
	// the torn tail is cut off, so appending after recovery works
	e5 := ent(2, 5, "y")
	s2.Append(&e5)
	s2.Sync()
	s2.f.Close()
	s3, _, log3, _, _ := Open(dir)
	defer s3.Close()
	if len(log3) != 6 || log3[5].Key != "y" {
		t.Fatalf("after append: %d entries", len(log3)-1)
	}
}
