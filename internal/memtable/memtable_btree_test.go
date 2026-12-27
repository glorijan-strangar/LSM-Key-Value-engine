package memtable

import (
	"LSM-Key-Value-engine/internal/enums"
	"LSM-Key-Value-engine/internal/memtable/structures"
	"errors"
	"testing"
)

func TestMemtableWithBTree(t *testing.T) {
	m := NewMemtable(enums.BTree, 4)

	mustPut(t, m, "ana", "1")
	mustPut(t, m, "eva", "2")
	mustDelete(t, m, "eva")

	if _, err := m.Get("ana"); err != nil {
		t.Errorf("ana: greška %v, a ključ postoji", err)
	}
	if _, err := m.Get("eva"); !errors.Is(err, structures.ErrKeyDeleted) {
		t.Errorf("eva: dobio %v, treba ErrKeyDeleted", err)
	}
	if _, err := m.Get("iva"); !errors.Is(err, structures.ErrKeyNotFound) {
		t.Errorf("iva: dobio %v, treba ErrKeyNotFound", err)
	}
}
