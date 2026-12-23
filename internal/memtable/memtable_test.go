package memtable

import (
	"LSM-Key-Value-engine/internal/enums"
	"LSM-Key-Value-engine/internal/memtable/structures"
	"LSM-Key-Value-engine/internal/record"
	"bytes"
	"errors"
	"testing"
)

func TestGetAfterDelete(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, m *Memtable)
		want error // nil means the key must be found
	}{
		{
			name: "live key",
			run:  func(t *testing.T, m *Memtable) { mustPut(t, m, "key", "value") },
		},
		{
			name: "deleted key",
			run: func(t *testing.T, m *Memtable) {
				mustPut(t, m, "key", "value")
				mustDelete(t, m, "key")
			},
			want: structures.ErrKeyDeleted,
		},
		{
			// the key can still exist in an SSTable, so the tombstone must be kept
			name: "deleted key that was never in the memtable",
			run:  func(t *testing.T, m *Memtable) { mustDelete(t, m, "key") },
			want: structures.ErrKeyDeleted,
		},
		{
			name: "key written again after a delete",
			run: func(t *testing.T, m *Memtable) {
				mustPut(t, m, "key", "old")
				mustDelete(t, m, "key")
				mustPut(t, m, "key", "value")
			},
		},
		{
			name: "neighbour of a deleted key",
			run: func(t *testing.T, m *Memtable) {
				mustPut(t, m, "key", "value")
				mustDelete(t, m, "kex")
				mustDelete(t, m, "kez")
			},
		},
		{
			name: "missing key",
			run:  func(t *testing.T, m *Memtable) { mustPut(t, m, "other", "value") },
			want: structures.ErrKeyNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := NewMemtable(enums.SkipList, 4)
			tt.run(t, m)

			got, err := m.Get("key")
			if !errors.Is(err, tt.want) {
				t.Fatalf("Get() error = %v, want %v", err, tt.want)
			}
			if tt.want != nil {
				if got != nil {
					t.Errorf("Get() = %q, want no value", got)
				}
				return
			}
			if want := serialized("key", "value"); !bytes.Equal(got, want) {
				t.Errorf("Get() = %q, want %q", got, want)
			}
		})
	}
}

func TestGetRejectsInvalidRecord(t *testing.T) {
	m := NewMemtable(enums.SkipList, 4)
	if err := m.Put("key", []byte("not a record")); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Get("key"); !errors.Is(err, record.ErrInvalidRecord) {
		t.Fatalf("Get() error = %v, want %v", err, record.ErrInvalidRecord)
	}
}

func serialized(key, value string) []byte {
	r := record.Record{Timestamp: 1, Key: key, Value: []byte(value)}
	return r.Serialize()
}

func mustPut(t *testing.T, m *Memtable, key, value string) {
	t.Helper()
	if err := m.Put(key, serialized(key, value)); err != nil {
		t.Fatalf("Put(%q) error = %v", key, err)
	}
}

func mustDelete(t *testing.T, m *Memtable, key string) {
	t.Helper()
	if err := m.Delete(key, 2); err != nil {
		t.Fatalf("Delete(%q) error = %v", key, err)
	}
}
