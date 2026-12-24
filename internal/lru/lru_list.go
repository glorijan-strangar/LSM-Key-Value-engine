package lru

import (
	"errors"
	"fmt"
)

type Node[K comparable, V any] struct {
	key  K // could be of type string (read cache) or struct with path and block num (block cache)
	val  V // pointer to the record (read cache) or blocks bytes (block cache)
	prev *Node[K, V]
	next *Node[K, V]
}

func NewNode[K comparable, V any](key K, val V) *Node[K, V] {
	return &Node[K, V]{
		key: key,
		val: val,
	}
}

var (
	ErrEmptyList = errors.New("[LRU]: The list is currently empty")
)

type LRUList[K comparable, V any] struct {
	head *Node[K, V]
	tail *Node[K, V]
	size uint64
}

func NewLRUList[K comparable, V any]() *LRUList[K, V] {
	head := &Node[K, V]{}
	tail := &Node[K, V]{}
	head.next = tail
	tail.prev = head

	return &LRUList[K, V]{
		head: head,
		tail: tail,
		size: uint64(0),
	}
}

func (l *LRUList[K, V]) AddNewest(newest *Node[K, V]) {
	// l.head is a dummy and never changes, the new node goes right after it
	prevNewest := l.head.next

	newest.prev = l.head
	newest.next = prevNewest
	prevNewest.prev = newest
	l.head.next = newest
	l.size++
}

func (l *LRUList[K, V]) Remove(target *Node[K, V]) error {
	if l.size == 0 {
		return fmt.Errorf("%w: size = 0", ErrEmptyList)
	}

	target.prev.next = target.next
	target.next.prev = target.prev
	l.size--

	return nil
}

func (l *LRUList[K, V]) MoveToNewest(newest *Node[K, V]) error {
	if l.size == 0 {
		return fmt.Errorf("%w: size = 0", ErrEmptyList)
	}

	err := l.Remove(newest)
	if err != nil {
		return err
	}

	l.AddNewest(newest)
	return nil
}

func (l *LRUList[K, V]) PeekOldest() (*Node[K, V], error) {
	if l.size == 0 {
		return nil, fmt.Errorf("%w: size = 0", ErrEmptyList)
	}

	return l.tail.prev, nil
}
