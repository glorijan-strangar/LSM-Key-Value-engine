package sstable

import (
	"LSM-Key-Value-engine/internal/bloom"
	"LSM-Key-Value-engine/internal/record"
	"encoding/binary"
	"path/filepath"
)

func Create(store BlockStore, blockSize int, dir string, records [][]byte, sparsity int) error {
	filter, err := bloom.New(len(records), 0.01)
	if err != nil {
		return err
	}

	var dataOffset uint64 = 0
	var indexOffset uint64 = 0
	var summaryByte []byte
	var maxKey string
	var minKey string
	var count uint64

	pathData := filepath.Join(dir, "data.db")
	pathIndex := filepath.Join(dir, "index.db")
	pathSummary := filepath.Join(dir, "summary.db")
	pathFilter := filepath.Join(dir, "filter.db")
	dataWriter := newBlockWriter(store, pathData, blockSize)
	indexWriter := newBlockWriter(store, pathIndex, blockSize)
	summaryWriter := newBlockWriter(store, pathSummary, blockSize)
	filterWriter := newBlockWriter(store, pathFilter, blockSize)

	for i, raw := range records {
		rec, err := record.Deserialize(raw)
		if err != nil {
			return err
		}
		filter.Add(rec.Key)

		if i == 0 {
			minKey = rec.Key
		}
		maxKey = rec.Key

		entryIndex := entry{key: rec.Key, offset: dataOffset}
		row := entryIndex.serialize()

		if i%sparsity == 0 {
			entrySummary := entry{key: rec.Key, offset: indexOffset}
			rowSummary := entrySummary.serialize()
			summaryByte = append(summaryByte, rowSummary...)
			count += 1
		}
		indexOffset += uint64(len(row))
		dataOffset += uint64(len(raw))

		err = dataWriter.write(raw)
		if err != nil {
			return err
		}
		err = indexWriter.write(row)
		if err != nil {
			return err
		}
	}

	err = dataWriter.close()
	if err != nil {
		return err
	}
	err = indexWriter.close()
	if err != nil {
		return err
	}

	var header []byte
	header = binary.LittleEndian.AppendUint64(header, count)
	header = append(header, serializeKey(minKey)...)
	header = append(header, serializeKey(maxKey)...)
	summaryByte = append(header, summaryByte...)
	err = summaryWriter.write(summaryByte)
	if err != nil {
		return err
	}
	err = summaryWriter.close()
	if err != nil {
		return err
	}

	var filterHeader []byte
	filterByte := filter.Serialize()
	filterHeader = binary.LittleEndian.AppendUint64(filterHeader, uint64(len(filterByte)))
	filterByte = append(filterHeader, filterByte...)
	err = filterWriter.write(filterByte)
	if err != nil {
		return err
	}
	err = filterWriter.close()
	if err != nil {
		return err
	}
	return nil
}
