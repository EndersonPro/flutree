package domain

import (
	"errors"
	"strings"
)

// NoDetectionSourcePrefix starts the precondition error reported when a
// package's dependency graph cannot be detected (no pubspec.lock, nothing in
// the pub cache).
const NoDetectionSourcePrefix = "Cannot tell which sibling packages"

// IsNoDetectionSource reports whether err is that undetectable-graph error.
func IsNoDetectionSource(err error) bool {
	var appErr *AppError
	return errors.As(err, &appErr) && appErr.Category == CategoryPrecondition && strings.HasPrefix(appErr.Message, NoDetectionSourcePrefix)
}
