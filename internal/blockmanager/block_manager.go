package blockmanager

import (
	"errors"
	"fmt"
)

type cachedBlock struct {
	path        string
	blockNumber uint32
	data        []byte
}
type BlockManager struct {
	blockSize      uint8  // KB, from config
	blockCacheSize uint16 // KB, from config
	blockCache     []cachedBlock
}

var (
	ErrSizeMismatch = errors.New("[BLOCK_MANAGER]: The data you're trying to store doesn't match the block size specified")
)

func (bm *BlockManager) ReadBlock(path string, blockNumber uint32) ([]byte, error) {
	// TODO: implement reading
}

func (bm *BlockManager) WriteBlock(path string, blockNumber uint32, data []byte) error {
	if uint8(len(data)) != bm.blockSize {
		return fmt.Errorf("%w: %d", ErrSizeMismatch, len(data))
	}

	if uint8(len(bm.blockCache)) == bm.blockSize {
		// TODO: call the flushing to the disk

		bm.blockCache = []cachedBlock{}
	}

	bm.blockCache = append(bm.blockCache, cachedBlock{
		path:        path,
		blockNumber: blockNumber,
		data:        data,
	})

	return nil
}
