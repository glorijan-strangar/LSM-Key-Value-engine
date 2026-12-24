package lru

import (
	"errors"
	"fmt"
)

type LRU[K comparable, V any] struct {
	lruMap  map[K]*Node[K, V]
	lruList *LRUList[K, V]

	// sizing is universal, not of single unit
	// because the LRU will be used in the block cache and read cache
	// units could be: block data (block cache), record (read cache)
	capacity uint64
	sizeOf   func(key K, val V) uint64 // tells us how big one unit is (1 for blocks)
	used     uint64
}

var (
	ErrEmptyCache      = errors.New("[LRU]: The LRU cache is currently empty")
	ErrElementNotFound = errors.New("[LRU]: Element not found")
)

func NewLRU[K comparable, V any](capacity uint64, sizeOf func(key K, val V) uint64) *LRU[K, V] {
	lruMap := make(map[K]*Node[K, V])
	lruList := NewLRUList[K, V]()

	return &LRU[K, V]{
		lruMap:   lruMap,
		lruList:  lruList,
		capacity: capacity,
		sizeOf:   sizeOf,
		used:     uint64(0),
	}
}

func (l *LRU[K, V]) evictExcess() error {
	for l.used > l.capacity {
		oldest, err := l.lruList.PeekOldest()
		if err != nil {
			return err
		}

		delete(l.lruMap, oldest.key)
		err = l.lruList.Remove(oldest)
		if err != nil {
			return err
		}

		l.used -= l.sizeOf(oldest.key, oldest.val)
	}

	return nil
}

func (l *LRU[K, V]) Get(key K) (V, error) {
	var val V

	node := l.lruMap[key]
	if node == nil {
		return val, fmt.Errorf("%w: key = %v", ErrElementNotFound, key)
	}

	err := l.lruList.MoveToNewest(node)
	if err != nil {
		return val, err
	}

	return node.val, nil
}

func (l *LRU[K, V]) Put(key K, val V) error {
	sizeOf := l.sizeOf(key, val)
	node := l.lruMap[key]
	if node == nil {
		node = NewNode(key, val)

		l.lruMap[key] = node
		l.lruList.AddNewest(node)
		l.used += sizeOf
	} else {
		// we have to remove the old size nad add new since
		// in read cache 2 records could have different sizes
		oldSizeOf := l.sizeOf(node.key, node.val)

		node.val = val
		err := l.lruList.MoveToNewest(node)
		if err != nil {
			return err
		}

		l.used = l.used - oldSizeOf + sizeOf
	}

	err := l.evictExcess()
	if err != nil {
		return err
	}

	return nil
}

func (l *LRU[K, V]) Remove(key K) error {
	node := l.lruMap[key]
	if node == nil {
		return fmt.Errorf("%w: key = %v", ErrElementNotFound, key)
	}
	sizeOf := l.sizeOf(node.key, node.val)

	delete(l.lruMap, node.key)
	err := l.lruList.Remove(node)
	if err != nil {
		return err
	}

	l.used -= sizeOf
	return nil
}
