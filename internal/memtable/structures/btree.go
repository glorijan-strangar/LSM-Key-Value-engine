package structures

import "LSM-Key-Value-engine/internal/record"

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


func readValue(val []byte) ([]byte, error){
	rec, err := record.Deserialize(val)
	if err != nil{
		return nil, err
	}


	if rec.Tombstone == 1{
		return nil, ErrKeyDeleted
	}

	return val, nil
}

func (bt *BTree) Get(key string) ([]byte, error){
	current := bt.root

	for{
		i, found := current.find(key)
		if found{
			return readValue(current.entries[i].val)
		}
		if len(current.children) == 0{
			return nil, ErrKeyNotFound
		}
		current = current.children[i]
	}
}
