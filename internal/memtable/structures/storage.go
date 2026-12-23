package structures

import "errors"

var (
	ErrKeyNotFound = errors.New("[STORAGE]: Key not found")
)

type Storage interface {
	Get(key string) ([]byte, error)
	Put(key string, value []byte) error
	Delete(key string) error
	Size() uint64
}
