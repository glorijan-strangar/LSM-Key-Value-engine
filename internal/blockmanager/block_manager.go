package blockmanager

import (
	"LSM-Key-Value-engine/internal/wal/syncing"
	"errors"
	"fmt"
	"os"
)

type cachedBlock struct {
	path        string
	blockNumber uint32
	data        []byte
}
type BlockManager struct {
	blockSize     uint32 // block size in bytes, converted once from the config's KB value
	blockCacheCap int    // block cache capacity in whole blocks (block_cache_size_kb / block_size_kb)
	blockCache    []cachedBlock
	currFile      *os.File // pointer to the currently open file
	currPath      string   // string path to the currently open file
}

var (
	ErrSizeMismatch = errors.New("[BLOCK_MANAGER]: The data you're trying to store doesn't match the block size specified")
	ErrClosingFile  = errors.New("[BLOCK_MANAGER]: Failed to close file")
)

// NewBlockManager builds a block manager from the block size and block cache
// size, both given in KB (the block_size_kb and block_cache_size_kb settings).
// The KB values are converted once here: the block size is stored in bytes and
// the cache capacity as a whole number of blocks, so every operation below
// works in those units instead of re-deriving them from KB each time.
func NewBlockManager(blockSizeKb, blockCacheSizeKb uint32) *BlockManager {
	capacityInBlocks := 0
	if blockSizeKb > 0 {
		capacityInBlocks = int(blockCacheSizeKb / blockSizeKb)
	}

	return &BlockManager{
		blockSize:     blockSizeKb * 1024,
		blockCacheCap: capacityInBlocks,
		blockCache:    make([]cachedBlock, 0, capacityInBlocks),
	}
}

func (bm *BlockManager) ReadBlock(path string, blockNumber uint32) ([]byte, error) {
	// TODO: implement reading
	return nil, nil
}

func (bm *BlockManager) WriteBlock(path string, blockNumber uint32, data []byte) error {
	if uint32(len(data)) != bm.blockSize {
		return fmt.Errorf("%w: got %d bytes, want %d", ErrSizeMismatch, len(data), bm.blockSize)
	}

	if bm.currPath != path {
		if bm.currFile != nil {
			if err := bm.currFile.Close(); err != nil {
				return fmt.Errorf("%w: %v", ErrClosingFile, err)
			}
		}

		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0644)
		if err != nil {
			return err
		}

		bm.currFile = f
		bm.currPath = path
	}

	offset := int64(blockNumber) * int64(bm.blockSize)
	if _, err := bm.currFile.WriteAt(data, offset); err != nil {
		return err
	}

	return syncing.Fdatasync(bm.currFile)
}
