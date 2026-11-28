//go:build windows

package fsutil

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var procSetFileInformationByHandle = syscall.NewLazyDLL("kernel32.dll").NewProc("SetFileInformationByHandle")

const (
	fileRenameInfoEx              = 22
	fileRenameFlagReplaceIfExists = 0x1
	fileRenameFlagPosixSemantics  = 0x2
	accessDelete                  = 0x00010000
)

// fileRenameInfo mirrors FILE_RENAME_INFO with the Flags member of the union.
type fileRenameInfo struct {
	Flags          uint32
	RootDirectory  syscall.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

// posixRename renames src over dst with FILE_RENAME_FLAG_POSIX_SEMANTICS, so
// the rename succeeds while other handles have dst open with FILE_SHARE_DELETE.
// It returns an error when the system or file system does not support it; the
// caller then falls back to os.Rename.
func posixRename(src, dst string) error {
	if err := procSetFileInformationByHandle.Find(); err != nil {
		return err
	}
	srcp, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	// With no RootDirectory the target must be a full path.
	abs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	name, err := syscall.UTF16FromString(abs)
	if err != nil {
		return err
	}
	name = name[:len(name)-1] // FileNameLength excludes the terminator.
	h, err := syscall.CreateFile(srcp, accessDelete|syscall.SYNCHRONIZE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)

	var info fileRenameInfo
	size := int(unsafe.Offsetof(info.FileName)) + (len(name)+1)*2
	buf := make([]uint64, (size+7)/8) // 8-byte aligned backing store.
	p := (*fileRenameInfo)(unsafe.Pointer(&buf[0]))
	p.Flags = fileRenameFlagReplaceIfExists | fileRenameFlagPosixSemantics
	p.FileNameLength = uint32(len(name) * 2)
	copy(unsafe.Slice(&p.FileName[0], len(name)+1), append(name, 0))

	r, _, callErr := procSetFileInformationByHandle.Call(uintptr(h), fileRenameInfoEx, uintptr(unsafe.Pointer(p)), uintptr(size))
	if r == 0 {
		return callErr
	}
	return nil
}
