package wal

import (
	"LSM-Key-Value-engine/internal/blockmanager"
	"LSM-Key-Value-engine/internal/record"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
)

const (
	typeFull   byte = 1
	typeFirst  byte = 2
	typeMiddle byte = 3
	typeLast   byte = 4

	fragCrcSize    = 4
	fragSizeSize   = 2
	fragTypeSize   = 1
	fragLogNumSize = 8

	FragHeaderSize = fragCrcSize + fragSizeSize + fragTypeSize + fragLogNumSize

	fragCrcOff     = 0
	fragSizeOff    = fragCrcSize
	fragTypeOff    = fragSizeOff + fragSizeSize
	fragLogNumOff  = fragTypeOff + fragTypeSize
	fragPayloadOff = fragLogNumOff + fragLogNumSize
)

type WAL struct {
	dir                 string // directory path for where WAL segments are stored, SHOULD be data/wal/
	blockSize           uint32 // from config
	segmentSizeInBlocks uint16 // from config

	blockBossman *blockmanager.BlockManager
	cbn          uint64 // current block number
	blockBuf     []byte
	blockOff     uint32 // tells us how full the block is

	csn uint64 // current segment number
	lsn uint64
	lwm uint64 // index which tells us until where we can delete WAL
}

type Fragment struct {
	Size      uint16
	Type      byte
	LogNumber uint64
	Payload   []byte
}

var (
	endianness = binary.LittleEndian

	ErrCreatingFile = errors.New("[WAL]: Could not create WAL file")

	ErrCorruptedFragment = errors.New("[WAL]: Encountered corrupted fragment. CRC doesn't match")
	ErrInvalidFragment   = errors.New("[WAL]: Invalid fragment layout or unknown value spotted")
	ErrInvalidAppend     = errors.New("[WAL]: Invalid append input or buffer state")
	ErrWritingBlock      = errors.New("[WAL]: Could not write block")
	ErrLoadingWALDir     = errors.New("[WAL]: Could not load WAL directory")
)

func getFilePath(dir string, csn uint64) string {
	return filepath.Join(dir, fmt.Sprintf("wal_%06d.log", csn))
}

func findCsn(dir string) (uint64, error) {
	segments, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}

	csn := uint64(0)
	for _, segment := range segments {
		var num uint64
		if _, err := fmt.Sscanf(segment.Name(), "wal_%d.log", &num); err != nil {
			continue // not a WAL segment
		}

		if num > csn {
			csn = num
		}
	}

	return csn, nil
}

func NewWal(dir string, blockSize uint32, segmentSizeInBlocks uint16, blockBossman *blockmanager.BlockManager) (*WAL, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("%w: dir = %s", ErrCreatingFile, dir)
	}

	// in case we're not starting from scratch, csn isnt 1, so we have to find the last one
	csn, err := findCsn(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: dir = %s", ErrLoadingWALDir, dir)
	}

	cbn := uint64(0)
	if csn == 0 {
		csn = 1
	} else {
		info, err := os.Stat(getFilePath(dir, csn))
		if err != nil {
			return nil, fmt.Errorf("%w: dir = %s", ErrLoadingWALDir, dir)
		}

		// continue from the next free block,
		// rounded up so that we skip a block which was cut off by a crash
		cbn = (uint64(info.Size()) + uint64(blockSize) - 1) / uint64(blockSize)
		if cbn >= uint64(segmentSizeInBlocks) {
			// the last segment is full, so start a new one
			csn++
			cbn = 0
		}
	}

	return &WAL{
		dir:                 dir,
		blockSize:           blockSize,
		segmentSizeInBlocks: segmentSizeInBlocks,

		blockBossman: blockBossman,
		cbn:          cbn,
		blockBuf:     make([]byte, blockSize),
		blockOff:     0,

		csn: csn, // current segment number
		lsn: 0,
		lwm: 0,
	}, nil
}

// Append encodes rec with a trailing canary and appends its WAL fragment or
// fragments to the current in-memory block buffer. It returns an error if the
// record is nil or the configured block buffer is invalid.
func (w *WAL) Append(rec *record.Record) error {
	if rec == nil {
		return fmt.Errorf("%w: record is nil", ErrInvalidAppend)
	}
	if w.blockSize <= FragHeaderSize {
		return fmt.Errorf("%w: block size %d must exceed fragment header size %d", ErrInvalidAppend, w.blockSize, FragHeaderSize)
	}
	if w.blockSize > FragHeaderSize+uint32(^uint16(0)) {
		return fmt.Errorf("%w: block size %d exceeds maximum representable fragment size", ErrInvalidAppend, w.blockSize)
	}
	if uint64(len(w.blockBuf)) < uint64(w.blockSize) {
		return fmt.Errorf("%w: block buffer length %d is smaller than block size %d", ErrInvalidAppend, len(w.blockBuf), w.blockSize)
	}
	if w.blockOff > w.blockSize {
		return fmt.Errorf("%w: block offset %d exceeds block size %d", ErrInvalidAppend, w.blockOff, w.blockSize)
	}

	payload := rec.Serialize()
	canary := []byte{0xEF, 0xBE, 0xAD, 0xDE} // little endian of 0xDEADBEEF
	payload = append(payload, canary...)

	// prepare for iteration over data whilst writing
	remainingPayload := payload
	first := true

	var fragType byte
	for len(remainingPayload) > 0 {
		blockRemainingSpace := w.blockSize - w.blockOff

		if blockRemainingSpace <= FragHeaderSize { // no space for anything, add padding
			blockWritePath := getFilePath(w.dir, w.csn)
			err := w.blockBossman.WriteBlock(blockWritePath, uint32(w.cbn), w.blockBuf)
			if err != nil {
				// TODO: if a block write failed, stop the application,
				// TODO: and we will  have to restart the app and start recovery
				return fmt.Errorf("%w: block write failed with %w", ErrWritingBlock, err)
			}

			w.blockOff = 0
			clear(w.blockBuf)

			w.cbn++
			if w.cbn >= uint64(w.segmentSizeInBlocks) {
				w.csn++
				w.cbn = 0
			}
			continue
		}

		payloadSpace := blockRemainingSpace - FragHeaderSize // the space remaining for the record inside the block
		fits := (uint32(len(remainingPayload)) <= payloadSpace)

		switch {
		case first && fits:
			fragType = typeFull
		case !first && fits:
			fragType = typeLast
		case first && !fits:
			fragType = typeFirst
		case !first && !fits:
			fragType = typeMiddle
		}

		writeSize := payloadSpace
		if fits { // if it can fit whole then thats all the payload that we are writing
			writeSize = uint32(len(remainingPayload))
		}
		fragSize := uint16(writeSize)
		fragFullSize := uint16(FragHeaderSize) + fragSize
		fragment := make([]byte, fragFullSize)

		endianness.PutUint16(fragment[fragSizeOff:], fragSize)        // size 2B
		fragment[fragTypeOff] = fragType                              // fragment type 1B
		endianness.PutUint64(fragment[fragLogNumOff:], w.lsn+1)       // log number 8B
		copy(fragment[fragPayloadOff:], remainingPayload[:writeSize]) // payload fragSize B

		fragCrc := crc32.ChecksumIEEE(fragment[fragSizeOff:])
		endianness.PutUint32(fragment[fragCrcOff:], fragCrc) // CRC 4B

		copy(w.blockBuf[w.blockOff:], fragment)
		w.blockOff += uint32(fragFullSize)

		remainingPayload = remainingPayload[writeSize:]
		first = false
	}

	// if there is anything remaining of the payload, we have to write that down too
	writeBlockPath := getFilePath(w.dir, w.csn)
	err := w.blockBossman.WriteBlock(writeBlockPath, uint32(w.cbn), w.blockBuf)
	if err != nil {
		// TODO: if a block write failed, stop the application,
		// TODO: and we will  have to restart the app and start recovery
		return fmt.Errorf("%w: block write failed with %v", ErrWritingBlock, err)
	}

	w.lsn++ // increase log sequence number as we've finished writing
	return nil
}

// DecodeFragment decodes exactly one fragment, including its header and
// payload. frag must exclude block padding and any following fragments. The
// returned payload references frag's backing array.
func (w *WAL) DecodeFragment(frag []byte) (*Fragment, error) {
	if len(frag) < FragHeaderSize {
		return nil, fmt.Errorf("%w: frag length = %d, fragHeaderSize = %d", ErrInvalidFragment, len(frag), FragHeaderSize)
	}

	fragSize := endianness.Uint16(frag[fragSizeOff : fragSizeOff+fragSizeSize])

	if int(fragSize) != len(frag)-FragHeaderSize {
		return nil, fmt.Errorf("%w: fragSize = %d, frag length - FragHeaderSize = %d", ErrInvalidFragment, fragSize, len(frag)-FragHeaderSize)
	}

	fragCrc := endianness.Uint32(frag[fragCrcOff : fragCrcOff+fragCrcSize])
	// crc calculated on the spot
	crc := crc32.ChecksumIEEE(frag[fragSizeOff : FragHeaderSize+int(fragSize)])

	if crc != fragCrc {
		return nil, fmt.Errorf("%w: fragCrc = %x, crc = %x", ErrCorruptedFragment, fragCrc, crc)
	}

	fragType := frag[fragTypeOff]

	if fragType < byte(1) || fragType > byte(4) {
		return nil, fmt.Errorf("%w: fragType = %d", ErrInvalidFragment, fragType)
	}
	fragLogNum := endianness.Uint64(frag[fragLogNumOff : fragLogNumOff+fragLogNumSize])
	fragPayload := frag[fragPayloadOff : fragPayloadOff+int(fragSize)]

	return &Fragment{
		fragSize,
		fragType,
		fragLogNum,
		fragPayload,
	}, nil
}
