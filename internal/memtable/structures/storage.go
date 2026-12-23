package structures

import "errors"

var (
	ErrKeyNotFound = errors.New("[STORAGE]: Key not found")
	// ErrKeyDeleted means the key has a tombstone, so the search must stop here
	// instead of continuing to the cache and SSTables
	ErrKeyDeleted = errors.New("[STORAGE]: Key is deleted")
)

// Storage keeps serialized records (record.Serialize), so value must be one too.
type Storage interface {
	Get(key string) ([]byte, error)
	Put(key string, value []byte) error
	Delete(key string) error
	Size() uint64
}
