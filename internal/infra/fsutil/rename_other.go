//go:build !windows

package fsutil

import "errors"

// posixRename is only implemented on Windows; POSIX renames already have these
// semantics.
func posixRename(src, dst string) error {
	return errors.New("not supported")
}
