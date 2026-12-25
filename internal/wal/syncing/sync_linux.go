package syncing

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

var ErrWhileFlushing = errors.New("[BLOCK_MANAGER]: Error whilst trying to flush")

// Fdatasync flushes the file's data and only the metadata required to read it
// back (such as the file size) to the disk.
func Fdatasync(f *os.File) error {
	rawConn, err := f.SyscallConn()
	if err != nil {
		return err
	}

	var flushErr error
	err = rawConn.Control(func(fd uintptr) {
		for {
			flushErr = syscall.Fdatasync(int(fd))
			if flushErr != syscall.EINTR { // interrupted by a signal, so try again
				return
			}
		}
	})
	if err != nil {
		return err
	}
	if flushErr != nil {
		return fmt.Errorf("%w: %w", ErrWhileFlushing, flushErr)
	}

	return nil
}