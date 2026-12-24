package lru

import (
	"errors"
	"slices"
	"testing"
)

func TestAddNewestKeepsOrder(t *testing.T) {
	l, _ := newTestList("a", "b", "c")
	assertOrder(t, l, "c", "b", "a")
}

func TestRemove(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   []string // newest to oldest
	}{
		{"newest", "c", []string{"b", "a"}},
		{"middle", "b", []string{"c", "a"}},
		{"oldest", "a", []string{"c", "b"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, nodes := newTestList("a", "b", "c")
			if err := l.Remove(nodes[tt.target]); err != nil {
				t.Fatalf("Remove() error = %v", err)
			}
			assertOrder(t, l, tt.want...)
		})
	}
}

// The list must be usable again after its only node is gone.
func TestRemoveOnlyNode(t *testing.T) {
	l, nodes := newTestList("a")
	if err := l.Remove(nodes["a"]); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	assertOrder(t, l)

	l.AddNewest(NewNode("b", 0))
	assertOrder(t, l, "b")
}

func TestMoveToNewest(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   []string // newest to oldest
	}{
		{"already newest", "c", []string{"c", "b", "a"}},
		{"middle", "b", []string{"b", "c", "a"}},
		{"oldest", "a", []string{"a", "c", "b"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, nodes := newTestList("a", "b", "c")
			if err := l.MoveToNewest(nodes[tt.target]); err != nil {
				t.Fatalf("MoveToNewest() error = %v", err)
			}
			assertOrder(t, l, tt.want...)
		})
	}
}

func TestPeekOldest(t *testing.T) {
	l, nodes := newTestList("a", "b", "c")

	got, err := l.PeekOldest()
	if err != nil {
		t.Fatalf("PeekOldest() error = %v", err)
	}
	if got != nodes["a"] {
		t.Fatalf("PeekOldest() returned the node with key %q, want %q", got.key, "a")
	}
	assertOrder(t, l, "c", "b", "a") // looking must not change the list
}

func TestEmptyListReportsError(t *testing.T) {
	l := NewLRUList[string, int]()

	if _, err := l.PeekOldest(); !errors.Is(err, ErrEmptyList) {
		t.Errorf("PeekOldest() error = %v, want ErrEmptyList", err)
	}
	if err := l.Remove(NewNode("a", 0)); !errors.Is(err, ErrEmptyList) {
		t.Errorf("Remove() error = %v, want ErrEmptyList", err)
	}
	if err := l.MoveToNewest(NewNode("a", 0)); !errors.Is(err, ErrEmptyList) {
		t.Errorf("MoveToNewest() error = %v, want ErrEmptyList", err)
	}
}

// The example from lecture 10, page 13: four places, reading 1 2 3 4 5 2 6.
// The list has no limit of its own, so the test evicts like the LRU will.
func TestListFollowsLectureExample(t *testing.T) {
	l, nodes := newTestList("1", "2", "3", "4")

	evictOldest(t, l, "1")
	l.AddNewest(NewNode("5", 0))
	assertOrder(t, l, "5", "4", "3", "2")

	if err := l.MoveToNewest(nodes["2"]); err != nil {
		t.Fatalf("MoveToNewest() error = %v", err)
	}
	assertOrder(t, l, "2", "5", "4", "3")

	evictOldest(t, l, "3")
	l.AddNewest(NewNode("6", 0))
	assertOrder(t, l, "6", "2", "5", "4")
}

// newTestList adds the keys in the given order, so the last one is the newest.
func newTestList(keys ...string) (*LRUList[string, int], map[string]*Node[string, int]) {
	l := NewLRUList[string, int]()
	nodes := make(map[string]*Node[string, int])
	for i, key := range keys {
		nodes[key] = NewNode(key, i)
		l.AddNewest(nodes[key])
	}
	return l, nodes
}

func evictOldest(t *testing.T, l *LRUList[string, int], wantKey string) {
	t.Helper()
	oldest, err := l.PeekOldest()
	if err != nil {
		t.Fatalf("PeekOldest() error = %v", err)
	}
	if oldest.key != wantKey {
		t.Fatalf("PeekOldest() returned the node with key %q, want %q", oldest.key, wantKey)
	}
	if err := l.Remove(oldest); err != nil {
		t.Fatalf("Remove(%q) error = %v", oldest.key, err)
	}
}

// assertOrder walks the list in both directions, because a wrong prev pointer
// is invisible when only next is followed.
func assertOrder(t *testing.T, l *LRUList[string, int], want ...string) {
	t.Helper()
	var forward, backward []string
	for n := l.head.next; n != nil && n != l.tail; n = n.next {
		forward = append(forward, n.key)
	}
	for n := l.tail.prev; n != nil && n != l.head; n = n.prev {
		backward = append(backward, n.key)
	}
	slices.Reverse(backward)

	if !slices.Equal(forward, want) {
		t.Errorf("newest to oldest = %q, want %q", forward, want)
	}
	if !slices.Equal(backward, want) {
		t.Errorf("order through prev = %q, want %q", backward, want)
	}
	if l.size != uint64(len(want)) {
		t.Errorf("size = %d, want %d", l.size, len(want))
	}
}
