package lru

import (
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func TestGetReturnsStoredValue(t *testing.T) {
	l := NewLRU(3, countEntries)
	mustPut(t, l, "a", "1")
	mustPut(t, l, "b", "2")

	assertValue(t, l, "a", "1")
	assertValue(t, l, "b", "2")
}

// The caller recognizes a miss by this error and then reads from disk.
func TestGetReportsMissingKey(t *testing.T) {
	l := NewLRU(3, countEntries)
	assertMissing(t, l, "a") // empty cache

	mustPut(t, l, "a", "1")
	assertMissing(t, l, "b")
}

// The example from lecture 10, page 13: four places, reading 1 2 3 4 5 2 6.
func TestLRUFollowsLectureExample(t *testing.T) {
	l := NewLRU(4, countEntries)
	for _, key := range []string{"1", "2", "3", "4", "5", "2", "6"} {
		if _, err := l.Get(key); err != nil {
			mustPut(t, l, key, "block "+key)
		}
	}
	assertKeys(t, l, "6", "2", "5", "4")
}

func TestPutEvictsOldest(t *testing.T) {
	l := NewLRU(2, countEntries)
	mustPut(t, l, "a", "1")
	mustPut(t, l, "b", "2")
	mustPut(t, l, "c", "3")

	assertKeys(t, l, "c", "b")
	assertMissing(t, l, "a")

	// an evicted key can come back
	mustPut(t, l, "a", "4")
	assertKeys(t, l, "a", "c")
	assertValue(t, l, "a", "4")
}

func TestPutReplacesExistingKey(t *testing.T) {
	tests := []struct {
		name     string
		newValue string
	}{
		{"smaller value", "123"},
		{"same size", "abcde"},
		{"larger value", "1234567890"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLRU(100, countBytes)
			mustPut(t, l, "a", "12345")
			mustPut(t, l, "b", "12345")
			mustPut(t, l, "a", tt.newValue)

			assertKeys(t, l, "a", "b")
			assertValue(t, l, "a", tt.newValue)
		})
	}
}

// Records differ in size, so one entry may have to push out several others.
func TestPutEvictsUntilItFits(t *testing.T) {
	t.Run("new key", func(t *testing.T) {
		l := NewLRU(10, countBytes)
		mustPut(t, l, "a", "123")
		mustPut(t, l, "b", "123")
		mustPut(t, l, "c", "123")
		mustPut(t, l, "d", "1234567")
		assertKeys(t, l, "d", "c")
	})

	t.Run("existing key grows", func(t *testing.T) {
		l := NewLRU(10, countBytes)
		mustPut(t, l, "a", "123")
		mustPut(t, l, "b", "123")
		mustPut(t, l, "c", "123")
		mustPut(t, l, "a", "1234567")
		assertKeys(t, l, "a", "c")
	})
}

// An entry that can never fit is not cached, and its old version must not stay.
func TestPutDoesNotCacheOversizedEntry(t *testing.T) {
	l := NewLRU(5, countBytes)
	mustPut(t, l, "a", "123")
	mustPut(t, l, "a", "123456")
	assertMissing(t, l, "a")

	mustPut(t, l, "b", "12345")
	assertKeys(t, l, "b")
}

func TestRemoveKey(t *testing.T) {
	l := NewLRU(100, countBytes)
	mustPut(t, l, "a", "1")
	mustPut(t, l, "b", "22")
	mustPut(t, l, "c", "333")

	if err := l.Remove("b"); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	assertKeys(t, l, "c", "a")
	assertMissing(t, l, "b")

	if err := l.Remove("b"); !errors.Is(err, ErrElementNotFound) {
		t.Errorf("second Remove() error = %v, want ErrElementNotFound", err)
	}

	mustPut(t, l, "b", "4444")
	assertKeys(t, l, "b", "c", "a")
}

// The block cache uses a struct key, where both fields decide the match.
func TestLRUWithStructKey(t *testing.T) {
	type blockKey struct {
		path        string
		blockNumber uint32
	}
	l := NewLRU(4, func(blockKey, []byte) uint64 { return 1 })
	blocks := map[blockKey][]byte{
		{"a.log", 0}: {1},
		{"a.log", 1}: {2},
		{"b.log", 0}: {3},
	}

	for key, block := range blocks {
		if err := l.Put(key, block); err != nil {
			t.Fatalf("Put(%v) error = %v", key, err)
		}
	}
	for key, want := range blocks {
		if got, err := l.Get(key); err != nil || !slices.Equal(got, want) {
			t.Errorf("Get(%v) = %v, %v, want %v", key, got, err, want)
		}
	}
}

// Random operations are compared with a simple slice that does the same thing
// slowly. Its first key is the newest.
func TestLRUMatchesSimpleModel(t *testing.T) {
	const capacity = 20
	random := rand.New(rand.NewSource(1))
	l := NewLRU(capacity, countBytes)

	var order []string
	values := make(map[string]string)
	forget := func(key string) {
		order = slices.DeleteFunc(order, func(k string) bool { return k == key })
		delete(values, key)
	}
	total := func() (sum int) {
		for _, value := range values {
			sum += len(value)
		}
		return sum
	}

	for step := 0; step < 5000 && !t.Failed(); step++ {
		key := fmt.Sprintf("k%d", random.Intn(12))
		want, cached := values[key]

		switch random.Intn(5) {
		case 0:
			if err := l.Remove(key); (err == nil) != cached {
				t.Fatalf("step %d: Remove(%q) error = %v, cached = %v", step, key, err, cached)
			}
			forget(key)
		case 1, 2:
			got, err := l.Get(key)
			if (err == nil) != cached || got != want {
				t.Fatalf("step %d: Get(%q) = %q, %v, want %q, cached = %v", step, key, got, err, want, cached)
			}
			if cached {
				forget(key)
				order, values[key] = slices.Insert(order, 0, key), want
			}
		default:
			value := strings.Repeat("x", 1+random.Intn(8))
			mustPut(t, l, key, value)
			forget(key)
			order, values[key] = slices.Insert(order, 0, key), value
			for total() > capacity {
				forget(order[len(order)-1])
			}
		}
		assertKeys(t, l, order...)
	}
}

func countEntries(string, string) uint64 { return 1 }

func countBytes(_ string, value string) uint64 { return uint64(len(value)) }

func mustPut(t *testing.T, l *LRU[string, string], key, value string) {
	t.Helper()
	if err := l.Put(key, value); err != nil {
		t.Fatalf("Put(%q) error = %v", key, err)
	}
}

func assertValue(t *testing.T, l *LRU[string, string], key, want string) {
	t.Helper()
	got, err := l.Get(key)
	if err != nil {
		t.Fatalf("Get(%q) error = %v", key, err)
	}
	if got != want {
		t.Fatalf("Get(%q) = %q, want %q", key, got, want)
	}
}

func assertMissing(t *testing.T, l *LRU[string, string], key string) {
	t.Helper()
	got, err := l.Get(key)
	if !errors.Is(err, ErrElementNotFound) {
		t.Fatalf("Get(%q) = %q, %v, want ErrElementNotFound", key, got, err)
	}
	if !strings.Contains(err.Error(), key) {
		t.Errorf("Get(%q) error = %q, want it to name the key", key, err)
	}
}

// assertKeys checks the order from newest to oldest, and that the map, the list
// and used all describe the same entries.
func assertKeys(t *testing.T, l *LRU[string, string], want ...string) {
	t.Helper()
	var keys []string
	var used uint64
	for n := l.lruList.head.next; n != nil && n != l.lruList.tail; n = n.next {
		keys = append(keys, n.key)
		used += l.sizeOf(n.key, n.val)
		if l.lruMap[n.key] != n {
			t.Errorf("the map does not point to the list node of %q", n.key)
		}
	}

	if !slices.Equal(keys, want) {
		t.Errorf("newest to oldest = %q, want %q", keys, want)
	}
	if len(l.lruMap) != len(keys) {
		t.Errorf("the map has %d entries, the list has %d", len(l.lruMap), len(keys))
	}
	if l.used != used {
		t.Errorf("used = %d, but the entries take %d", l.used, used)
	}
	if l.used > l.capacity {
		t.Errorf("used = %d is over the capacity of %d", l.used, l.capacity)
	}
}
