package sstable

import (
	"LSM-Key-Value-engine/internal/bloom"
	"LSM-Key-Value-engine/internal/record"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// fakeStore glumi block manager: blokove čuva u mapi umesto na disku.
type fakeStore struct {
	files map[string][][]byte // putanja -> blokovi tog fajla
}

func newFakeStore() *fakeStore {
	return &fakeStore{files: make(map[string][][]byte)}
}

func (s *fakeStore) ReadBlock(path string, blockNumber uint32) ([]byte, error) {
	if int(blockNumber) >= len(s.files[path]) {
		return nil, errors.New("blok ne postoji")
	}
	return bytes.Clone(s.files[path][blockNumber]), nil
}

func (s *fakeStore) WriteBlock(path string, blockNumber uint32, data []byte) error {
	if int(blockNumber) != len(s.files[path]) {
		return errors.New("blokovi ne idu redom")
	}
	s.files[path] = append(s.files[path], bytes.Clone(data))
	return nil
}

// file spaja sve blokove jednog fajla u jedan niz bajtova.
func (s *fakeStore) file(name string) []byte {
	return bytes.Join(s.files[filepath.Join("sst", name)], nil)
}

// makeRecords pravi zapise k00, k01, k02... svaki od 38 bajtova.
func makeRecords(n int) [][]byte {
	var records [][]byte
	for i := 0; i < n; i++ {
		rec := record.Record{
			Key:   fmt.Sprintf("k%02d", i),
			Value: []byte(fmt.Sprintf("vrednost%02d", i)),
		}
		records = append(records, rec.Serialize())
	}
	return records
}

// Isti podaci moraju da se dobiju za svaku veličinu bloka.
func TestCreate(t *testing.T) {
	for _, blockSize := range []int{16, 64, 4096} {
		store := newFakeStore()
		records := makeRecords(10)

		err := Create(store, blockSize, "sst", records, 5)
		if err != nil {
			t.Fatal(err)
		}

		// Data: svi zapisi redom, jedan za drugim
		data := store.file("data.db")
		if !bytes.HasPrefix(data, bytes.Join(records, nil)) {
			t.Fatalf("blok %d: Data nije dobar", blockSize)
		}

		// Index: k07 je na mestu 7*19 = 133, i pokazuje na 7*38 = 266
		index := store.file("index.db")
		e, err := readEntry(bytes.NewReader(index[133:]))
		if err != nil {
			t.Fatal(err)
		}
		if e.key != "k07" || e.offset != 266 {
			t.Fatalf("blok %d: Index: dobio %s -> %d, treba k07 -> 266", blockSize, e.key, e.offset)
		}

		// Summary: count, min, max, pa k00 -> 0 i k05 -> 95
		r := bytes.NewReader(store.file("summary.db"))
		countBytes, err := readBytes(r, 8)
		if err != nil {
			t.Fatal(err)
		}
		count := binary.LittleEndian.Uint64(countBytes)
		minKey, err := readKey(r)
		if err != nil {
			t.Fatal(err)
		}
		maxKey, err := readKey(r)
		if err != nil {
			t.Fatal(err)
		}
		if count != 2 || minKey != "k00" || maxKey != "k09" {
			t.Fatalf("blok %d: Summary zaglavlje: %d %s %s", blockSize, count, minKey, maxKey)
		}
		first, err := readEntry(r)
		if err != nil {
			t.Fatal(err)
		}
		second, err := readEntry(r)
		if err != nil {
			t.Fatal(err)
		}
		if first.key != "k00" || first.offset != 0 || second.key != "k05" || second.offset != 95 {
			t.Fatalf("blok %d: Summary redovi: %v %v", blockSize, *first, *second)
		}

		// Filter: dužina, pa filter koji prepoznaje sve ključeve
		r = bytes.NewReader(store.file("filter.db"))
		sizeBytes, err := readBytes(r, 8)
		if err != nil {
			t.Fatal(err)
		}
		filterBytes, err := readBytes(r, binary.LittleEndian.Uint64(sizeBytes))
		if err != nil {
			t.Fatal(err)
		}
		filter, err := bloom.Deserialize(filterBytes)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 10; i++ {
			key := fmt.Sprintf("k%02d", i)
			if !filter.MayContain(key) {
				t.Fatalf("blok %d: filter ne prepoznaje %s", blockSize, key)
			}
		}
	}
}

// Primer sa crteža: BBBBB se preseče, a ostatak bloka su nule.
func TestBlockWriter(t *testing.T) {
	tests := []struct {
		parts []string
		want  string
	}{
		{[]string{"AAAAA", "BBBBB"}, "AAAAABBBBB\x00\x00\x00\x00\x00\x00"},
		{[]string{"AAAA", "BBBB"}, "AAAABBBB"}, // tačno pun blok: close ne dodaje prazan
	}
	for _, tt := range tests {
		store := newFakeStore()
		w := newBlockWriter(store, filepath.Join("sst", "x.db"), 8)
		for _, part := range tt.parts {
			if err := w.write([]byte(part)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.close(); err != nil {
			t.Fatal(err)
		}
		if got := string(store.file("x.db")); got != tt.want {
			t.Errorf("dobio %q, treba %q", got, tt.want)
		}
	}
}
