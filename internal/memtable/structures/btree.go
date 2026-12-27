package structures

import (
	"LSM-Key-Value-engine/internal/record"
	"errors"
	"slices"
)

var ErrPhysicalDelete = errors.New("[BTREE]: Physical delete is not supported, put a tombstone instead")

type entry struct {
	key string
	val []byte
}

type node struct {
	entries  []entry
	children []*node
}

type BTree struct {
	root  *node
	order int //najvise dece po cvoru
	size  uint64
}

func NewBTree(order int) *BTree {
	return &BTree{
		root:  &node{},
		order: order,
	}
}

func (bt *BTree) Size() uint64 {
	return bt.size
}

func (n *node) find(key string) (int, bool) {
	i := 0
	for i < len(n.entries) && n.entries[i].key < key {
		i++
	}
	found := i < len(n.entries) && n.entries[i].key == key
	return i, found
}

func readValue(val []byte) ([]byte, error) {
	rec, err := record.Deserialize(val)
	if err != nil {
		return nil, err
	}

	if rec.Tombstone == 1 {
		return nil, ErrKeyDeleted
	}

	return val, nil
}

func (bt *BTree) Get(key string) ([]byte, error) {
	current := bt.root

	for {
		i, found := current.find(key)
		if found {
			return readValue(current.entries[i].val)
		}
		if len(current.children) == 0 {
			return nil, ErrKeyNotFound
		}
		current = current.children[i]
	}
}

func (bt *BTree) Put(key string, value []byte) error {
	bt.insert(bt.root, key, value)

	if len(bt.root.entries) == bt.order {
		oldRoot := bt.root
		bt.root = &node{children: []*node{oldRoot}}
		bt.root.splitChild(0)
	}
	return nil
}

func (bt *BTree) insert(n *node, key string, val []byte) {
	i, found := n.find(key)

	if found {
		bt.size -= uint64(len(n.entries[i].val))
		bt.size += uint64(len(val))
		n.entries[i].val = val
		return
	}

	if len(n.children) == 0 {
		n.entries = slices.Insert(n.entries, i, entry{key: key, val: val})
		bt.size += uint64(len(key) + len(val))
		return
	}

	bt.insert(n.children[i], key, val)

	if len(n.children[i].entries) == bt.order {
		n.splitChild(i)
	}
}

func (n *node) splitChild(i int) {
	left := n.children[i]
	mid := len(left.entries) / 2
	middle := left.entries[mid]

	right := &node{}
	right.entries = slices.Clone(left.entries[mid+1:])
	left.entries = left.entries[:mid]

	if len(left.children) > 0 {
		right.children = slices.Clone(left.children[mid+1:])
		left.children = left.children[:mid+1]
	}

	n.entries = slices.Insert(n.entries, i, middle)
	n.children = slices.Insert(n.children, i+1, right)
}

func (bt *BTree) Delete(key string) error {
	return ErrPhysicalDelete
}

func (bt *BTree) Sorted() [][]byte {
	return bt.root.collect(nil)
}

func (n *node) collect(result [][]byte) [][]byte {
	for i, e := range n.entries {
		if len(n.children) > 0 {
			result = n.children[i].collect(result)
		}
		result = append(result, e.val)
	}

	if len(n.children) > 0 {
		last := len(n.children) - 1
		result = n.children[last].collect(result)
	}

	return result
}
