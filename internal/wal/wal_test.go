package wal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"LSM-Key-Value-engine/internal/blockmanager"
	"LSM-Key-Value-engine/internal/record"
)

const (
	testBlockSizeKb = 4
	testBlockSize   = testBlockSizeKb * 1024
)

var testCanary = []byte{0xEF, 0xBE, 0xAD, 0xDE}

func TestNewWalCreatesDirectory(t *testing.T) {
	dir := filepath.Join(newTestDir(t), "data", "wal")
	newTestWal(t, dir, testBlockSizeKb, 2)

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("WAL directory was not created: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("%s is not a directory", dir)
	}
}

func TestNewWalReportsDirectoryError(t *testing.T) {
	path := filepath.Join(newTestDir(t), "wal")
	if err := os.WriteFile(path, []byte("a file, not a directory"), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := NewWal(path, testBlockSize, 2, blockmanager.NewBlockManager(testBlockSizeKb, 64)); err == nil {
		t.Fatal("NewWal() error = nil, want an error when the directory cannot be created")
	}
}

// A restart must never overwrite records that were already confirmed. Writing
// continues in the last segment, from its next free block.
func TestNewWalKeepsExistingLog(t *testing.T) {
	const blockPayload = testBlockSize - FragHeaderSize // payload that fills one block

	tests := []struct {
		name        string
		segment     uint64 // the only segment on disk before the restart
		payloadSize int    // size of the record written before the restart
		wantSegment string
		wantBlock   int
	}{
		{name: "last segment has a free block", segment: 1, payloadSize: 50, wantSegment: "wal_000001.log", wantBlock: 1},
		{name: "last segment is full", segment: 1, payloadSize: 2 * blockPayload, wantSegment: "wal_000002.log", wantBlock: 0},
		{name: "older segments already deleted", segment: 5, payloadSize: 50, wantSegment: "wal_000005.log", wantBlock: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newTestDir(t)
			before := recordWithPayloadSize(1, tt.payloadSize)
			after := &record.Record{Timestamp: 2, Key: "after", Value: []byte("b")}

			w := newTestWal(t, dir, testBlockSizeKb, 2)
			w.csn = tt.segment
			mustAppend(t, w, before)

			restarted := newTestWal(t, dir, testBlockSizeKb, 2)
			mustAppend(t, restarted, after)

			fragments := readFragments(t, restarted)
			assertRecords(t, readRecords(t, fragments), before, after)
			last := fragments[len(fragments)-1]
			if last.segment != tt.wantSegment || last.block != tt.wantBlock {
				t.Errorf("record after the restart is in %s block %d, want %s block %d",
					last.segment, last.block, tt.wantSegment, tt.wantBlock)
			}
		})
	}
}

func TestAppendWritesFullFragment(t *testing.T) {
	tests := []struct {
		name   string
		offset uint32
	}{
		{name: "at start of block", offset: 0},
		{name: "after existing data", offset: 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const logSequenceNumber = 42

			w := newTestWal(t, newTestDir(t), testBlockSizeKb, 2)
			copy(w.blockBuf, bytes.Repeat([]byte{0xA5}, testBlockSize))
			w.blockOff = tt.offset
			w.lsn = logSequenceNumber - 1

			r := &record.Record{
				Timestamp: 123456,
				Tombstone: 0,
				Key:       "key",
				Value:     []byte("value"),
			}
			payload := append(r.Serialize(), testCanary...)
			mustAppend(t, w, r)

			// check the bytes that reached the disk, not the in-memory buffer
			block, err := os.ReadFile(getFilePath(w.dir, 1))
			if err != nil {
				t.Fatal(err)
			}
			if len(block) != testBlockSize {
				t.Fatalf("file size = %d, want one block (%d)", len(block), testBlockSize)
			}

			fragmentStart := int(tt.offset)
			fragmentEnd := fragmentStart + FragHeaderSize + len(payload)
			fragment := block[fragmentStart:fragmentEnd]

			if got, want := binary.LittleEndian.Uint16(fragment[fragSizeOff:]), uint16(len(payload)); got != want {
				t.Errorf("fragment payload size = %d, want %d", got, want)
			}
			if got := fragment[fragTypeOff]; got != typeFull {
				t.Errorf("fragment type = %d, want full (%d)", got, typeFull)
			}
			if got, want := binary.LittleEndian.Uint64(fragment[fragLogNumOff:]), uint64(logSequenceNumber); got != want {
				t.Errorf("fragment log number = %d, want %d", got, want)
			}
			if got, want := binary.LittleEndian.Uint32(fragment[fragCrcOff:]), crc32.ChecksumIEEE(fragment[fragSizeOff:]); got != want {
				t.Errorf("fragment CRC = %#x, want %#x", got, want)
			}
			if got := fragment[fragPayloadOff:]; !bytes.Equal(got, payload) {
				t.Errorf("fragment payload = %x, want %x", got, payload)
			}
			if got, want := w.blockOff, uint32(fragmentEnd); got != want {
				t.Errorf("block offset = %d, want %d", got, want)
			}
			if got, want := w.lsn, uint64(logSequenceNumber); got != want {
				t.Errorf("lsn = %d, want %d", got, want)
			}
			if !bytes.Equal(block[:tt.offset], bytes.Repeat([]byte{0xA5}, int(tt.offset))) {
				t.Error("append modified bytes before the starting block offset")
			}
		})
	}
}

func TestAppendSmallRecordsShareBlock(t *testing.T) {
	w := newTestWal(t, newTestDir(t), testBlockSizeKb, 2)
	for i := 1; i <= 3; i++ {
		mustAppend(t, w, &record.Record{Timestamp: uint64(i), Key: "k", Value: []byte("v")})
	}

	fragments := readFragments(t, w)
	if len(fragments) != 3 {
		t.Fatalf("found %d fragments, want 3", len(fragments))
	}
	for i, f := range fragments {
		if f.segment != "wal_000001.log" || f.block != 0 || f.Type != typeFull || f.LogNumber != uint64(i+1) {
			t.Errorf("fragment %d: %s block %d type %d log number %d, want a full fragment in block 0 of the first segment with log number %d",
				i, f.segment, f.block, f.Type, f.LogNumber, i+1)
		}
	}
}

// The first record leaves a chosen number of bytes free in block 0. A header
// takes 15 bytes, so a second record fits a fragment there only from 16 up.
func TestAppendAtBlockBoundary(t *testing.T) {
	type position struct {
		block        int
		fragmentType byte
	}
	tests := []struct {
		freeBytes int
		want      []position // where the second record's fragments belong
	}{
		{freeBytes: 0, want: []position{{1, typeFull}}},
		{freeBytes: 1, want: []position{{1, typeFull}}},
		{freeBytes: FragHeaderSize, want: []position{{1, typeFull}}},
		{freeBytes: FragHeaderSize + 1, want: []position{{0, typeFirst}, {1, typeLast}}},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d bytes free", tt.freeBytes), func(t *testing.T) {
			w := newTestWal(t, newTestDir(t), testBlockSizeKb, 2)
			first := recordWithPayloadSize(1, testBlockSize-FragHeaderSize-tt.freeBytes)
			second := &record.Record{Timestamp: 2, Key: "second", Value: []byte("v")}

			mustAppend(t, w, first)
			if got, want := w.blockOff, uint32(testBlockSize-tt.freeBytes); got != want {
				t.Fatalf("block offset after the first record = %d, want %d", got, want)
			}
			mustAppend(t, w, second)

			fragments := readFragments(t, w)
			var got []position
			for _, f := range fragments {
				if f.LogNumber == 2 {
					got = append(got, position{f.block, f.Type})
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("second record {block, type} = %v, want %v", got, tt.want)
			}
			assertRecords(t, readRecords(t, fragments), first, second)
		})
	}
}

func TestAppendContinuesRecordInNextSegment(t *testing.T) {
	w := newTestWal(t, newTestDir(t), testBlockSizeKb, 2)
	big := &record.Record{Timestamp: 1, Key: "big", Value: bytes.Repeat([]byte("x"), 10*1024)}
	mustAppend(t, w, big)

	fragments := readFragments(t, w)
	want := []struct {
		segment      string
		block        int
		fragmentType byte
	}{
		{"wal_000001.log", 0, typeFirst},
		{"wal_000001.log", 1, typeMiddle},
		{"wal_000002.log", 0, typeLast},
	}
	if len(fragments) != len(want) {
		t.Fatalf("found %d fragments, want %d", len(fragments), len(want))
	}
	for i, f := range fragments {
		if f.segment != want[i].segment || f.block != want[i].block || f.Type != want[i].fragmentType {
			t.Errorf("fragment %d: %s block %d type %d, want %s block %d type %d",
				i, f.segment, f.block, f.Type, want[i].segment, want[i].block, want[i].fragmentType)
		}
	}
	assertRecords(t, readRecords(t, fragments), big)

	if w.csn != 2 || w.cbn != 0 {
		t.Errorf("position = segment %d block %d, want segment 2 block 0", w.csn, w.cbn)
	}
}

func TestAppendRoundTrip(t *testing.T) {
	const segmentBlocks = 3

	for _, blockSizeKb := range []uint32{4, 8, 16} {
		t.Run(fmt.Sprintf("%d KB blocks", blockSizeKb), func(t *testing.T) {
			w := newTestWal(t, newTestDir(t), blockSizeKb, segmentBlocks)
			rng := rand.New(rand.NewSource(1)) // fixed seed, so a failure can be repeated

			var want []*record.Record
			for i := 1; i <= 150; i++ {
				r := &record.Record{Timestamp: uint64(i), Key: fmt.Sprintf("key%d", i), Value: []byte{}}
				switch rng.Intn(5) {
				case 0:
					r.Tombstone = 1
				case 1: // larger than a block, sometimes larger than a segment
					r.Value = make([]byte, rng.Intn(4*int(w.blockSize)))
				default:
					r.Value = make([]byte, rng.Intn(300))
				}
				rng.Read(r.Value)

				mustAppend(t, w, r)
				want = append(want, r)
			}

			got := readRecords(t, readFragments(t, w))
			assertRecords(t, got, want...)
			for i, r := range got {
				if r.logNumber != uint64(i+1) {
					t.Fatalf("record %d has log number %d, want %d", i, r.logNumber, i+1)
				}
			}

			// only the segment being written may be shorter than configured
			for csn := uint64(1); csn < w.csn; csn++ {
				info, err := os.Stat(getFilePath(w.dir, csn))
				if err != nil {
					t.Fatal(err)
				}
				if want := int64(segmentBlocks) * int64(w.blockSize); info.Size() != want {
					t.Errorf("segment %d has %d bytes, want %d", csn, info.Size(), want)
				}
			}
		})
	}
}

func TestAppendReportsFailedWrite(t *testing.T) {
	dir := filepath.Join(newTestDir(t), "wal")
	w := newTestWal(t, dir, testBlockSizeKb, 2)
	if err := os.Remove(dir); err != nil { // the segment file can no longer be created
		t.Fatal(err)
	}

	err := w.Append(&record.Record{Timestamp: 1, Key: "k", Value: []byte("v")})
	if !errors.Is(err, ErrWritingBlock) {
		t.Fatalf("Append() error = %v, want %v", err, ErrWritingBlock)
	}
	if w.lsn != 0 {
		t.Errorf("lsn = %d after a failed append, want 0", w.lsn)
	}
}

func TestAppendRejectsInvalidInputAndBufferState(t *testing.T) {
	validRecord := &record.Record{Timestamp: 1, Key: "k", Value: []byte("v")}
	tests := []struct {
		name string
		wal  *WAL
		rec  *record.Record
	}{
		{
			name: "nil record",
			wal:  &WAL{blockSize: 128, blockBuf: make([]byte, 128)},
		},
		{
			name: "block too small for fragment payload",
			wal:  &WAL{blockSize: uint32(FragHeaderSize), blockBuf: make([]byte, FragHeaderSize)},
			rec:  validRecord,
		},
		{
			name: "block larger than fragment size field supports",
			wal:  &WAL{blockSize: uint32(FragHeaderSize) + uint32(^uint16(0)) + 1, blockBuf: make([]byte, uint32(FragHeaderSize)+uint32(^uint16(0))+1)},
			rec:  validRecord,
		},
		{
			name: "block buffer shorter than block size",
			wal:  &WAL{blockSize: 128, blockBuf: make([]byte, 127)},
			rec:  validRecord,
		},
		{
			name: "offset beyond block",
			wal:  &WAL{blockSize: 128, blockBuf: make([]byte, 128), blockOff: 129},
			rec:  validRecord,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.wal.Append(tt.rec); !errors.Is(err, ErrInvalidAppend) {
				t.Fatalf("Append() error = %v, want %v", err, ErrInvalidAppend)
			}
		})
	}
}

func TestDecodeFragment(t *testing.T) {
	fragmentTypes := []byte{typeFull, typeFirst, typeMiddle, typeLast}
	for _, fragmentType := range fragmentTypes {
		t.Run(map[byte]string{
			typeFull:   "full",
			typeFirst:  "first",
			typeMiddle: "middle",
			typeLast:   "last",
		}[fragmentType], func(t *testing.T) {
			payload := []byte("record bytes")
			encoded := encodeTestFragment(fragmentType, 17, payload)

			got, err := new(WAL).DecodeFragment(encoded)
			if err != nil {
				t.Fatalf("DecodeFragment() error = %v", err)
			}
			if got.Size != uint16(len(payload)) {
				t.Errorf("fragment size = %d, want %d", got.Size, len(payload))
			}
			if got.Type != fragmentType {
				t.Errorf("fragment type = %d, want %d", got.Type, fragmentType)
			}
			if got.LogNumber != 17 {
				t.Errorf("log number = %d, want 17", got.LogNumber)
			}
			if !bytes.Equal(got.Payload, payload) {
				t.Errorf("payload = %q, want %q", got.Payload, payload)
			}
		})
	}
}

func TestDecodeFragmentRejectsInvalidInput(t *testing.T) {
	valid := encodeTestFragment(typeFull, 1, []byte("payload"))

	badCRC := append([]byte(nil), valid...)
	badCRC[fragPayloadOff] ^= 0xFF

	badType := append([]byte(nil), valid...)
	badType[fragTypeOff] = 0
	writeTestFragmentCRC(badType)

	badSize := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint16(badSize[fragSizeOff:], uint16(len(valid)))

	tests := []struct {
		name  string
		input []byte
		want  error
	}{
		{name: "short header", input: make([]byte, FragHeaderSize-1), want: ErrInvalidFragment},
		{name: "truncated payload", input: valid[:len(valid)-1], want: ErrInvalidFragment},
		{name: "declared size exceeds input", input: badSize, want: ErrInvalidFragment},
		{name: "bad CRC", input: badCRC, want: ErrCorruptedFragment},
		{name: "unknown type", input: badType, want: ErrInvalidFragment},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := new(WAL).DecodeFragment(tt.input); !errors.Is(err, tt.want) {
				t.Fatalf("DecodeFragment() error = %v, want %v", err, tt.want)
			}
		})
	}
}

// newTestDir replaces t.TempDir, which fails the test on Windows when a file in
// the directory is still open during cleanup.
// TODO: use t.TempDir once BlockManager has a Close method the tests can call.
func newTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "waltest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Logf("temporary directory was not removed: %v", err)
		}
	})
	return dir
}

func newTestWal(t *testing.T, dir string, blockSizeKb uint32, segmentSizeInBlocks uint16) *WAL {
	t.Helper()
	w, err := NewWal(dir, blockSizeKb*1024, segmentSizeInBlocks, blockmanager.NewBlockManager(blockSizeKb, 64))
	if err != nil {
		t.Fatalf("NewWal() error = %v", err)
	}
	return w
}

func mustAppend(t *testing.T, w *WAL, r *record.Record) {
	t.Helper()
	if err := w.Append(r); err != nil {
		t.Fatalf("Append(%q) error = %v", r.Key, err)
	}
}

// recordWithPayloadSize returns a record that takes exactly size bytes once it
// is serialized and followed by its canary.
func recordWithPayloadSize(timestamp uint64, size int) *record.Record {
	const key = "k"
	value := bytes.Repeat([]byte("v"), size-record.HeaderSize-len(key)-len(testCanary))
	return &record.Record{Timestamp: timestamp, Key: key, Value: value}
}

type storedFragment struct {
	*Fragment
	segment string
	block   int
}

type storedRecord struct {
	*record.Record
	logNumber uint64
}

// readFragments returns every fragment on disk in log order. It reads the files
// directly, so the tests check the real bytes independently of the block manager.
func readFragments(t *testing.T, w *WAL) []storedFragment {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(w.dir, "wal_*.log")) // sorted by name
	if err != nil {
		t.Fatal(err)
	}

	var fragments []storedFragment
	blockSize := int(w.blockSize)
	for _, path := range paths {
		segment := filepath.Base(path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(data)%blockSize != 0 || len(data) > int(w.segmentSizeInBlocks)*blockSize {
			t.Fatalf("%s has %d bytes, want whole blocks and at most %d of them", segment, len(data), w.segmentSizeInBlocks)
		}

		for b := 0; b < len(data)/blockSize; b++ {
			block := data[b*blockSize : (b+1)*blockSize]
			off := 0
			for blockSize-off > FragHeaderSize && block[off+fragTypeOff] != 0 {
				end := off + FragHeaderSize + int(binary.LittleEndian.Uint16(block[off+fragSizeOff:]))
				if end > blockSize {
					t.Fatalf("%s block %d offset %d: fragment crosses the block boundary", segment, b, off)
				}
				f, err := w.DecodeFragment(block[off:end])
				if err != nil {
					t.Fatalf("%s block %d offset %d: %v", segment, b, off, err)
				}
				fragments = append(fragments, storedFragment{Fragment: f, segment: segment, block: b})
				off = end
			}
			if len(bytes.Trim(block[off:], "\x00")) != 0 {
				t.Fatalf("%s block %d: padding from offset %d is not all zeros", segment, b, off)
			}
		}
	}
	return fragments
}

// readRecords joins fragments into records and checks the order of fragment
// types, the shared log number and the canary.
func readRecords(t *testing.T, fragments []storedFragment) []storedRecord {
	t.Helper()
	var records []storedRecord
	var payload []byte
	var logNumber uint64
	open := false // a FIRST was read and its LAST was not

	for i, f := range fragments {
		starts := f.Type == typeFull || f.Type == typeFirst
		if starts == open || (open && f.LogNumber != logNumber) {
			t.Fatalf("fragment %d (type %d, log number %d) does not follow the one before it", i, f.Type, f.LogNumber)
		}
		payload = append(payload, f.Payload...)
		logNumber = f.LogNumber
		open = f.Type == typeFirst || f.Type == typeMiddle
		if open {
			continue
		}

		if !bytes.HasSuffix(payload, testCanary) {
			t.Fatalf("record with log number %d does not end with the canary", logNumber)
		}
		r, err := record.Deserialize(payload[:len(payload)-len(testCanary)])
		if err != nil {
			t.Fatalf("record with log number %d: %v", logNumber, err)
		}
		records = append(records, storedRecord{Record: r, logNumber: logNumber})
		payload = nil
	}
	if open {
		t.Fatalf("record with log number %d has no last fragment", logNumber)
	}
	return records
}

func assertRecords(t *testing.T, got []storedRecord, want ...*record.Record) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("found %d records on disk, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i].Record, want[i]) {
			t.Fatalf("record %d on disk (key %q) differs from the appended one (key %q)", i, got[i].Key, want[i].Key)
		}
	}
}

func encodeTestFragment(fragmentType byte, logNumber uint64, payload []byte) []byte {
	fragment := make([]byte, FragHeaderSize+len(payload))
	binary.LittleEndian.PutUint16(fragment[fragSizeOff:], uint16(len(payload)))
	fragment[fragTypeOff] = fragmentType
	binary.LittleEndian.PutUint64(fragment[fragLogNumOff:], logNumber)
	copy(fragment[fragPayloadOff:], payload)
	writeTestFragmentCRC(fragment)
	return fragment
}

func writeTestFragmentCRC(fragment []byte) {
	binary.LittleEndian.PutUint32(fragment[fragCrcOff:], crc32.ChecksumIEEE(fragment[fragSizeOff:]))
}
