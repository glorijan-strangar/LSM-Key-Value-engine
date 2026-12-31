package sstable

type BlockStore interface {
	ReadBlock(path string, blockNumber uint32) ([]byte, error)
	WriteBlock(path string, blockNumber uint32, data []byte) error
}

type blockWriter struct {
	store       BlockStore
	path        string
	block       []byte
	used        int
	blockNumber uint32
}

func newBlockWriter(store BlockStore, path string, blockSize int) *blockWriter {
	return &blockWriter{
		store:       store,
		path:        path,
		block:       make([]byte, blockSize),
		used:        0,
		blockNumber: 0,
	}
}

func (bw *blockWriter) write(data []byte) error {
	for len(data) > 0 {
		n := copy(bw.block[bw.used:], data)
		bw.used += n
		data = data[n:]
		if bw.used == len(bw.block) {
			err := bw.flush()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (bw *blockWriter) flush() error {
	err := bw.store.WriteBlock(bw.path, bw.blockNumber, bw.block)
	if err != nil {
		return err
	}
	bw.blockNumber += 1
	bw.used = 0
	clear(bw.block)
	return nil
}

func (bw *blockWriter) close() error {
	if bw.used == 0 {
		return nil
	}
	err := bw.flush()
	if err != nil {
		return err
	}
	return nil
}
