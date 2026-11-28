// Package fsutil holds small cross-platform filesystem helpers.
package fsutil

import (
	"os"
	"runtime"
	"time"
)

// ReplaceFile atomically renames src over dst. On Windows the rename fails with
// a sharing violation or access denied while any other handle has dst open
// without FILE_SHARE_DELETE (Go's os.Open does not request it, and antivirus or
// indexers do the same), so the rename is retried for a short while. POSIX
// renames never fail for that reason and are attempted once.
//
// On Windows it first tries a POSIX-semantics rename (Windows 10 1607+, NTFS),
// which replaces dst even while readers hold it open with FILE_SHARE_DELETE
// (see ReadFile); readers keep the old content until they close it.
func ReplaceFile(src, dst string) error {
	if runtime.GOOS == "windows" && posixRename(src, dst) == nil {
		return nil
	}
	err := os.Rename(src, dst)
	if err == nil || runtime.GOOS != "windows" {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for delay := time.Millisecond; time.Now().Before(deadline); {
		time.Sleep(delay)
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
		if delay < 50*time.Millisecond {
			delay *= 2
		}
	}
	return err
}
