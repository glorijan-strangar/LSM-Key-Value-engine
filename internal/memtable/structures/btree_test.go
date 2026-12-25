package structures

import (
	"LSM-Key-Value-engine/internal/record"
	"errors"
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
