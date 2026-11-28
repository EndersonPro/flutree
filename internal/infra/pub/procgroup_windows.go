//go:build windows

package pub

import "os/exec"

// configureProcessGroup is a no-op on Windows: exec.CommandContext kills the
// started process on cancellation.
func configureProcessGroup(_ *exec.Cmd) {}
