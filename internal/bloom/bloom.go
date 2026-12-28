package bloom

import (
	"crypto/md5"
	"encoding/binary"
	"errors"
	"math"
)

const headerSize = 12 //podaci na disku o filteru, 12 jer je m 8 bajtiva, a k 4

var (
	ErrInvalidParams = errors.New("[BLOOM]: Expected keys must be at least 1 and the rate between 0 and 1")
	ErrInvalidData   = errors.New("[BLOOM]: Data is not a valid filter")
)

type Filter struct {
	m    uint64 //broj bitova
	k    uint32 //broj hash funkcije
	bits []byte //bitovi
}

func New(expectedKeys int, falsePositiveRate float64) (*Filter, error) {
	if expectedKeys < 1 || falsePositiveRate <= 0 || falsePositiveRate >= 1 {
		return nil, ErrInvalidParams
	}

	n := float64(expectedKeys)
	m := math.Ceil(-n * math.Log(falsePositiveRate) / (math.Ln2 * math.Ln2))
	k := math.Round(m / n * math.Ln2)

	return &Filter{
		m:    uint64(m),
		k:    uint32(max(k, 1)),
		bits: make([]byte, bytesFor(uint64(m))),
	}, nil
}

func (f *Filter) Add(key string) {
	for i := uint32(0); i < f.k; i++ {
		position := hash(key, i) % f.m
		f.bits[position/8] |= 1 << (position % 8)
	}
}

func (f *Filter) MayContain(key string) bool {
	for i := uint32(0); i < f.k; i++ {
		position := hash(key, i) % f.m

		if f.bits[position/8]&(1<<(position%8)) == 0 {
			return false
		}
	}
	return true
}

func (f *Filter) Serialize() []byte {
	data := make([]byte, headerSize, headerSize+len(f.bits))
	binary.LittleEndian.PutUint64(data[0:8], f.m)
	binary.LittleEndian.PutUint32(data[8:12], f.k)

	return append(data, f.bits...)
}

func Deserialize(data []byte) (*Filter, error) {
	if len(data) < headerSize {
		return nil, ErrInvalidData
	}

	m := binary.LittleEndian.Uint64(data[0:8])
	k := binary.LittleEndian.Uint32(data[8:12])
	rest := data[headerSize:]

	if m == 0 || k == 0 || m > uint64(len(rest))*8 {
		return nil, ErrInvalidData
	}

	bits := make([]byte, bytesFor(m))
	copy(bits, rest)

	return &Filter{m: m, k: k, bits: bits}, nil
}

func hash(key string, seed uint32) uint64 {
	data := binary.LittleEndian.AppendUint32([]byte(key), seed)
	sum := md5.Sum(data)
	return binary.LittleEndian.Uint64(sum[:8])
}

func bytesFor(m uint64) uint64 {
	return (m + 7) / 8
}
