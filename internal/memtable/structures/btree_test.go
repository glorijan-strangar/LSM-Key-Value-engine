package structures

import (
	"LSM-Key-Value-engine/internal/record"
	"errors"
	"fmt"
	"testing"
)

func TestBTreeGet(t *testing.T) {
	live := record.Record{Key: "20", Value: []byte("ana")}
	dead := record.Record{Key: "40", Tombstone: 1}

	bt := NewBTree(4)
	bt.root = &node{
		entries: []entry{{key: "30", val: live.Serialize()}},
		children: []*node{
			{entries: []entry{{key: "20", val: live.Serialize()}}},
			{entries: []entry{{key: "40", val: dead.Serialize()}}},
		},
	}

	if _, err := bt.Get("20"); err != nil {
		t.Errorf("20: greška %v, a ključ postoji", err)
	}
	if _, err := bt.Get("40"); !errors.Is(err, ErrKeyDeleted) {
		t.Errorf("40: dobio %v, treba ErrKeyDeleted", err)
	}
	if _, err := bt.Get("99"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("99: dobio %v, treba ErrKeyNotFound", err)
	}
}

func TestBTreePut(t *testing.T) {
	bt := NewBTree(4)
	for _, key := range []string{"30", "10", "20"} {
		r := record.Record{Key: key, Value: []byte("ana")}
		if err := bt.Put(key, r.Serialize()); err != nil {
			t.Fatal(err)
		}
	}

	for i, want := range []string{"10", "20", "30"} {
		if got := bt.root.entries[i].key; got != want {
			t.Errorf("mesto %d: dobio %s, treba %s", i, got, want)
		}
	}

	before := bt.Size()
	r := record.Record{Key: "20", Value: []byte("eva")}
	if err := bt.Put("20", r.Serialize()); err != nil {
		t.Fatal(err)
	}
	if bt.Size() != before {
		t.Errorf("Size() = %d, treba %d", bt.Size(), before)
	}
}

func TestBTreeSplit(t *testing.T) {
	bt := NewBTree(4)
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("k%04d", i*7%1000)
		r := record.Record{Key: key, Value: []byte("ana")}
		if err := bt.Put(key, r.Serialize()); err != nil {
			t.Fatal(err)
		}
	}

	if len(bt.root.entries) > 3 {
		t.Errorf("koren ima %d ključeva, a sme najviše 3", len(bt.root.entries))
	}

	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("k%04d", i)
		if _, err := bt.Get(key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestBTreeSorted(t *testing.T) {
	bt := NewBTree(4)
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("k%04d", i*7%1000)
		r := record.Record{Key: key, Value: []byte("ana")}
		if err := bt.Put(key, r.Serialize()); err != nil {
			t.Fatal(err)
		}
	}

	sorted := bt.Sorted()
	if len(sorted) != 1000 {
		t.Fatalf("dobio %d zapisa, treba 1000", len(sorted))
	}

	for i, val := range sorted {
		r, err := record.Deserialize(val)
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("k%04d", i); r.Key != want {
			t.Fatalf("mesto %d: dobio %s, treba %s", i, r.Key, want)
		}
	}
}
