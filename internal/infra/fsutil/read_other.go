//go:build !windows

package fsutil

import "os"

// ReadFile reads a whole file. See read_windows.go for why it exists.
func ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
