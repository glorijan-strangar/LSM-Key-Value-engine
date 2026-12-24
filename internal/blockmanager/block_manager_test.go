package blockmanager

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const (
	testBlockSizeKb = 4
	testBlockSize   = testBlockSizeKb * 1024
	testCacheSizeKb = 64
)

// Blocks are read out of order, so a wrong offset cannot go unnoticed.
func TestReadBlockReturnsWrittenBlocks(t *testing.T) {
	for _, blockSizeKb := range []uint32{4, 8, 16} {
		t.Run(fmt.Sprintf("%dKB", blockSizeKb), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "blocks.db")
			bm := newTestBlockManager(t, blockSizeKb)
			blockSize := int(blockSizeKb) * 1024

			for i := uint32(0); i < 3; i++ {
				mustWrite(t, bm, path, i, testBlock(blockSize, byte(i+1)))
			}
			for _, i := range []uint32{2, 0, 1} {
				assertBlock(t, bm, path, i, testBlock(blockSize, byte(i+1)))
			}
		})
	}
}

// After a restart the file already exists and nothing has been written yet.
func TestReadBlockFromExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.db")
	mustWrite(t, newTestBlockManager(t, testBlockSizeKb), path, 0, testBlock(testBlockSize, 1))

	assertBlock(t, newTestBlockManager(t, testBlockSizeKb), path, 0, testBlock(testBlockSize, 1))
}

// io.EOF tells the WAL and SSTable readers that there are no more blocks.
func TestReadBlockReportsEndOfFile(t *testing.T) {
	tests := []struct {
		name        string
		fileSize    int
		blockNumber uint32
	}{
		{"empty file", 0, 0},
		{"first block after the last", 2 * testBlockSize, 2},
		{"far past the end", 2 * testBlockSize, 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := newTestFile(t, tt.fileSize)
			bm := newTestBlockManager(t, testBlockSizeKb)

			got, err := bm.ReadBlock(path, tt.blockNumber)
			if !errors.Is(err, io.EOF) {
				t.Fatalf("ReadBlock() error = %v, want io.EOF", err)
			}
			if got != nil {
				t.Fatalf("ReadBlock() returned %d bytes together with an error, want nil", len(got))
			}
		})
	}
}

// A crash can leave the last block shorter than a full block. That is not a
// clean end of file, and the missing bytes must not be passed off as data.
func TestReadBlockReportsCutOffBlock(t *testing.T) {
	path := newTestFile(t, testBlockSize+100)
	bm := newTestBlockManager(t, testBlockSizeKb)

	if _, err := bm.ReadBlock(path, 0); err != nil {
		t.Fatalf("ReadBlock() of the complete block error = %v", err)
	}

	got, err := bm.ReadBlock(path, 1)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ReadBlock() error = %v, want io.ErrUnexpectedEOF", err)
	}
	if got != nil {
		t.Fatalf("ReadBlock() returned %d bytes together with an error, want nil", len(got))
	}
}

func TestReadBlockDoesNotCreateMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	bm := newTestBlockManager(t, testBlockSizeKb)

	if _, err := bm.ReadBlock(path, 0); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ReadBlock() error = %v, want os.ErrNotExist", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("reading a missing file created it (stat error = %v)", err)
	}
}

// The open file is shared by reads and writes, so a file that was first opened
// by a read must still be writable.
func TestWriteBlockAfterReadBlock(t *testing.T) {
	path := newTestFile(t, testBlockSize)
	bm := newTestBlockManager(t, testBlockSizeKb)

	if _, err := bm.ReadBlock(path, 0); err != nil {
		t.Fatalf("ReadBlock() error = %v", err)
	}
	mustWrite(t, bm, path, 0, testBlock(testBlockSize, 7))
	assertBlock(t, bm, path, 0, testBlock(testBlockSize, 7))
}

func TestReadBlockSwitchesBetweenFiles(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.db"), filepath.Join(dir, "second.db")
	bm := newTestBlockManager(t, testBlockSizeKb)

	mustWrite(t, bm, first, 0, testBlock(testBlockSize, 1))
	mustWrite(t, bm, second, 0, testBlock(testBlockSize, 2))

	assertBlock(t, bm, first, 0, testBlock(testBlockSize, 1))
	assertBlock(t, bm, second, 0, testBlock(testBlockSize, 2))
	assertBlock(t, bm, first, 0, testBlock(testBlockSize, 1))
}

// The WAL rewrites its current block on every append.
func TestReadBlockSeesRewrittenBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.db")
	bm := newTestBlockManager(t, testBlockSizeKb)

	mustWrite(t, bm, path, 0, testBlock(testBlockSize, 1))
	assertBlock(t, bm, path, 0, testBlock(testBlockSize, 1))

	mustWrite(t, bm, path, 0, testBlock(testBlockSize, 2))
	assertBlock(t, bm, path, 0, testBlock(testBlockSize, 2))
}

// Neither the slice given to WriteBlock nor the one returned by ReadBlock may
// be shared with later reads. This has to stay true once blocks are cached.
func TestReadBlockDoesNotShareMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.db")
	bm := newTestBlockManager(t, testBlockSizeKb)

	written := testBlock(testBlockSize, 1)
	mustWrite(t, bm, path, 0, written)
	clear(written) // the WAL clears and reuses its block buffer
	assertBlock(t, bm, path, 0, testBlock(testBlockSize, 1))

	got, err := bm.ReadBlock(path, 0)
	if err != nil {
		t.Fatalf("ReadBlock() error = %v", err)
	}
	clear(got)
	assertBlock(t, bm, path, 0, testBlock(testBlockSize, 1))
}

// A file that cannot be opened must not break access to the file that was open
// before it.
func TestBlockManagerRecoversFromFailedOpen(t *testing.T) {
	tests := []struct {
		name string
		fail func(bm *BlockManager, dir string) error
	}{
		{"failed write", func(bm *BlockManager, dir string) error {
			return bm.WriteBlock(filepath.Join(dir, "no-such-dir", "a.db"), 0, testBlock(testBlockSize, 9))
		}},
		{"failed read", func(bm *BlockManager, dir string) error {
			_, err := bm.ReadBlock(filepath.Join(dir, "missing.db"), 0)
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "blocks.db")
			bm := newTestBlockManager(t, testBlockSizeKb)
			mustWrite(t, bm, path, 0, testBlock(testBlockSize, 1))

			if err := tt.fail(bm, dir); err == nil {
				t.Fatal("opening the file succeeded, want an error")
			}

			mustWrite(t, bm, path, 1, testBlock(testBlockSize, 2))
			assertBlock(t, bm, path, 0, testBlock(testBlockSize, 1))
			assertBlock(t, bm, path, 1, testBlock(testBlockSize, 2))
		})
	}
}

func TestWriteBlockRejectsWrongSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.db")
	bm := newTestBlockManager(t, testBlockSizeKb)

	for _, size := range []int{0, testBlockSize - 1, testBlockSize + 1} {
		if err := bm.WriteBlock(path, 0, make([]byte, size)); !errors.Is(err, ErrSizeMismatch) {
			t.Errorf("WriteBlock() with %d bytes error = %v, want ErrSizeMismatch", size, err)
		}
	}
}

// newTestBlockManager closes the open file at the end of the test, because
// Windows cannot remove a directory that contains an open file.
func newTestBlockManager(t *testing.T, blockSizeKb uint32) *BlockManager {
	t.Helper()
	bm := NewBlockManager(blockSizeKb, testCacheSizeKb)
	t.Cleanup(func() {
		if bm.currFile == nil {
			return
		}
		if err := bm.currFile.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Errorf("closing the open file: %v", err)
		}
	})
	return bm
}

// newTestFile creates a file of the given size without using the block manager.
func newTestFile(t *testing.T, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blocks.db")
	if err := os.WriteFile(path, testBlock(size, 5), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func testBlock(size int, fill byte) []byte {
	return bytes.Repeat([]byte{fill}, size)
}

func mustWrite(t *testing.T, bm *BlockManager, path string, blockNumber uint32, data []byte) {
	t.Helper()
	if err := bm.WriteBlock(path, blockNumber, data); err != nil {
		t.Fatalf("WriteBlock(%s, %d) error = %v", filepath.Base(path), blockNumber, err)
	}
}

func assertBlock(t *testing.T, bm *BlockManager, path string, blockNumber uint32, want []byte) {
	t.Helper()
	got, err := bm.ReadBlock(path, blockNumber)
	if err != nil {
		t.Fatalf("ReadBlock(%s, %d) error = %v", filepath.Base(path), blockNumber, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("ReadBlock(%s, %d) returned %d bytes with the wrong content, want %d bytes of %d",
			filepath.Base(path), blockNumber, len(got), len(want), want[0])
	}
}
