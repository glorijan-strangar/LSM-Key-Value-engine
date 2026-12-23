package syncing

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// FLUSH_FLAGS_FILE_DATA_SYNC_ONLY flushes file data and only the metadata
	// required to retrieve it, then issues a storage cache sync (NTFS only)
	flushFlagsFileDataSyncOnly uint32 = 0x00000004
)

var (
	modntdll                 = windows.NewLazySystemDLL("ntdll.dll")
	procNtFlushBuffersFileEx = modntdll.NewProc("NtFlushBuffersFileEx")

	ErrWhileFlushing = errors.New("[BLOCK_MANAGER]: Error whilst trying to flush")
)

type ioStatusBlock struct {
	Status      uint32
	Information uintptr
}

func Fdatasync(f *os.File) error {
	rawConn, err := f.SyscallConn()
	if err != nil {
		return err
	}

	var flushErr error
	err = rawConn.Control(func(fd uintptr) {
		var iosb ioStatusBlock

		r1, _, _ := procNtFlushBuffersFileEx.Call(
			fd,
			uintptr(flushFlagsFileDataSyncOnly),
			0,
			0,
			uintptr(unsafe.Pointer(&iosb)),
		)

		ntStatus := uint32(r1)
		if ntStatus != 0 { // 0 == STATUS_SUCCESS
			flushErr = fmt.Errorf("%w: status = %d", ErrWhileFlushing, ntStatus)
		}
	})
	if err != nil {
		return err
	}
	return flushErr
}
