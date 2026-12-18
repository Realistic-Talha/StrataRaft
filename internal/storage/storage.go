// Package storage makes a replica durable: a write-ahead log of entries and a
// small hard-state file (terms and votes), both forced to disk with fsync
// before the replica answers anyone (Raft's persistence rule).
//
// WAL record layout (little endian), each followed by a CRC32 of the record:
//
//	kind u8 (1 = entry, 2 = truncate)
//	entry:    term u64, index u64, op u8, client i64, req u64, origin i64,
//	          sentAt i64, keyLen u16, key, valLen u32, val
//	truncate: index u64  (drop every entry with a larger index)
//
// A torn record at the end of the file (crash during a write) fails its CRC
// and is ignored, together with everything after it.
package storage

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"

	"cdraft/internal/proto"
)

type HardState struct {
	DTerm  uint64 `json:"dterm"`
	DVoted int    `json:"dvoted"`
	GTerm  uint64 `json:"gterm"`
	GVoted int    `json:"gvoted"`
}

type Store struct {
	dir   string
	f     *os.File
	w     *bufio.Writer
	dirty bool
	buf   []byte
	Syncs int
}

const (
	recEntry    = 1
	recTruncate = 2
)

// Open opens (or creates) the store in dir and returns the recovered hard state
// and log (log[0] is a sentinel). existed reports whether there was prior state.
func Open(dir string) (s *Store, hs HardState, log []proto.Entry, existed bool, err error) {
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	hs = HardState{DVoted: -1, GVoted: -1}
	if b, e := os.ReadFile(filepath.Join(dir, "hardstate.json")); e == nil {
		existed = true
		json.Unmarshal(b, &hs)
	}
	log = []proto.Entry{{}}
	walPath := filepath.Join(dir, "wal.log")
	var good int64
	if f, e := os.Open(walPath); e == nil {
		existed = true
		log, good = replay(bufio.NewReaderSize(f, 1<<20))
		f.Close()
	}
	f, err := os.OpenFile(walPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return
	}
	if err = f.Truncate(good); err != nil { // cut off a torn tail
		return
	}
	if _, err = f.Seek(good, io.SeekStart); err != nil {
		return
	}
	s = &Store{dir: dir, f: f, w: bufio.NewWriterSize(f, 1<<20)}
	return
}

func replay(r *bufio.Reader) ([]proto.Entry, int64) {
	log := []proto.Entry{{}}
	var off int64
	for {
		rec, n, err := readRecord(r)
		if err != nil {
			return log, off
		}
		off += int64(n)
		switch rec.kind {
		case recEntry:
			e := rec.e
			if e.Index <= uint64(len(log)-1) {
				log = log[:e.Index] // implicit truncation
			}
			if e.Index == uint64(len(log)) {
				log = append(log, e)
			}
		case recTruncate:
			if rec.idx < uint64(len(log)-1) {
				log = log[:rec.idx+1]
			}
		}
	}
}

type record struct {
	kind uint8
	e    proto.Entry
	idx  uint64
}

var errBad = errors.New("bad record")

func readRecord(r *bufio.Reader) (record, int, error) {
	var rec record
	crc := crc32.NewIEEE()
	read := func(n int) ([]byte, error) {
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, err
		}
		crc.Write(b)
		return b, nil
	}
	total := 0
	k, err := read(1)
	if err != nil {
		return rec, 0, err
	}
	total++
	rec.kind = k[0]
	switch rec.kind {
	case recEntry:
		h, err := read(8 + 8 + 1 + 8 + 8 + 8 + 8 + 2)
		if err != nil {
			return rec, 0, err
		}
		total += len(h)
		le := binary.LittleEndian
		rec.e.Term = le.Uint64(h[0:])
		rec.e.Index = le.Uint64(h[8:])
		rec.e.Op = proto.Op(h[16])
		rec.e.Client = int(int64(le.Uint64(h[17:])))
		rec.e.Req = le.Uint64(h[25:])
		rec.e.Origin = int(int64(le.Uint64(h[33:])))
		rec.e.SentAt = int64(le.Uint64(h[41:]))
		kl := int(le.Uint16(h[49:]))
		key, err := read(kl)
		if err != nil {
			return rec, 0, err
		}
		rec.e.Key = string(key)
		vlb, err := read(4)
		if err != nil {
			return rec, 0, err
		}
		vl := int(le.Uint32(vlb))
		if vl > 64<<20 {
			return rec, 0, errBad
		}
		if vl > 0 {
			if rec.e.Val, err = read(vl); err != nil {
				return rec, 0, err
			}
		}
		total += kl + 4 + vl
	case recTruncate:
		b, err := read(8)
		if err != nil {
			return rec, 0, err
		}
		total += 8
		rec.idx = binary.LittleEndian.Uint64(b)
	default:
		return rec, 0, errBad
	}
	var c [4]byte
	if _, err := io.ReadFull(r, c[:]); err != nil {
		return rec, 0, err
	}
	if binary.LittleEndian.Uint32(c[:]) != crc.Sum32() {
		return rec, 0, errBad
	}
	return rec, total + 4, nil
}

func (s *Store) put(b []byte) {
	s.w.Write(b)
	var c [4]byte
	binary.LittleEndian.PutUint32(c[:], crc32.ChecksumIEEE(b))
	s.w.Write(c[:])
	s.dirty = true
}

// Append queues an entry for the next Sync.
func (s *Store) Append(e *proto.Entry) {
	le := binary.LittleEndian
	b := s.buf[:0]
	b = append(b, recEntry)
	b = le.AppendUint64(b, e.Term)
	b = le.AppendUint64(b, e.Index)
	b = append(b, byte(e.Op))
	b = le.AppendUint64(b, uint64(int64(e.Client)))
	b = le.AppendUint64(b, e.Req)
	b = le.AppendUint64(b, uint64(int64(e.Origin)))
	b = le.AppendUint64(b, uint64(e.SentAt))
	b = le.AppendUint16(b, uint16(len(e.Key)))
	b = append(b, e.Key...)
	b = le.AppendUint32(b, uint32(len(e.Val)))
	b = append(b, e.Val...)
	s.buf = b
	s.put(b)
}

// Truncate queues "drop every entry after index".
func (s *Store) Truncate(index uint64) {
	b := []byte{recTruncate}
	b = binary.LittleEndian.AppendUint64(b, index)
	s.put(b)
}

// Sync writes queued records and forces them to disk (one fsync per batch:
// group commit).
func (s *Store) Sync() error {
	if !s.dirty {
		return nil
	}
	if err := s.w.Flush(); err != nil {
		return err
	}
	s.dirty = false
	s.Syncs++
	return s.f.Sync()
}

// SaveHardState durably replaces the hard state (write, fsync, rename).
func (s *Store) SaveHardState(hs HardState) error {
	b, _ := json.Marshal(hs)
	tmp := filepath.Join(s.dir, "hardstate.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	f.Write(b)
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	f.Close()
	return os.Rename(tmp, filepath.Join(s.dir, "hardstate.json"))
}

// Close flushes and closes the WAL.
func (s *Store) Close() error {
	s.Sync()
	return s.f.Close()
}
