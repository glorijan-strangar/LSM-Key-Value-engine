package sstable

import (
	"encoding/binary"
	"io"
)

type entry struct {
	key    string
	offset uint64
}

func serializeKey(key string) []byte {
	var data []byte
	data = binary.LittleEndian.AppendUint64(data, uint64(len(key)))
	data = append(data, key...)
	return data
}

func (e *entry) serialize() []byte {
	data := serializeKey(e.key)
	data = binary.LittleEndian.AppendUint64(data, e.offset)
	return data
}

func readBytes(r io.Reader, size uint64) ([]byte, error) {
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func readKey(r io.Reader) (string, error) {
	data, err := readBytes(r, 8)
	if err != nil {
		return "", err
	}
	size := binary.LittleEndian.Uint64(data)
	data, err = readBytes(r, size)
	if err != nil {
		return "", err
	}
	key := string(data)
	return key, nil
}

func readEntry(r io.Reader) (*entry, error) {
	key, err := readKey(r)
	if err != nil {
		return nil, err
	}
	data, err := readBytes(r, 8)
	if err != nil {
		return nil, err
	}
	offset := binary.LittleEndian.Uint64(data)
	return &entry{
		key:    key,
		offset: offset,
	}, nil
}
