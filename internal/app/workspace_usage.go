package app

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Workspace size and age, shared by list and prune.
//
// Size is the sum of the regular files under every worktree folder of the
// workspace (root plus packages). It counts everything, build outputs and SDK
// caches included, and skips symlinks, so a link never counts its target and
// never leads the walk out of the folder.
//
// Age is measured from the created_at of the root registry record. Records
// written before that field existed fall back to the modification time of the
// workspace container folder (<root>/<workspace>), and then of the root
// worktree folder; when neither exists the age is 0.

// workspaceSize sums the disk size of the given worktree folders.
func workspaceSize(records []domain.RegistryRecord) int64 {
	var total int64
	for _, rec := range records {
		total += dirSize(rec.Path)
	}
	return total
}

// workspaceAgeDays returns the whole days since the workspace was created.
func workspaceAgeDays(root domain.RegistryRecord, now time.Time) int {
	created, ok := parseCreatedAt(root.CreatedAt)
	if !ok {
		created, ok = folderModTime(root)
	}
	if !ok {
		return 0
	}
	days := int(now.Sub(created).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

func parseCreatedAt(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// folderModTime is the age fallback: the workspace container's mtime, else the
// root worktree folder's.
func folderModTime(root domain.RegistryRecord) (time.Time, bool) {
	path := filepath.Clean(root.Path)
	candidates := []string{path}
	if filepath.Base(filepath.Dir(path)) == "root" {
		candidates = []string{filepath.Dir(filepath.Dir(path)), path}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil {
			return info.ModTime(), true
		}
	}
	return time.Time{}, false
}

// resolveStaleDays reads the configured threshold, falling back to the default
// when it is unavailable or not positive.
func resolveStaleDays(source func() (int, error)) int {
	if source == nil {
		return domain.DefaultStaleDays
	}
	days, err := source()
	if err != nil || days <= 0 {
		return domain.DefaultStaleDays
	}
	return days
}

// parallelEach runs fn for every index in [0,n) with a small worker pool: the
// size walks are I/O bound and independent per workspace.
func parallelEach(n int, fn func(i int)) {
	const workers = 8
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < workers && w < n; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				fn(i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		next <- i
	}
	close(next)
	wg.Wait()
}

// newCreatedAt is the created_at stamp of a new registry record (RFC 3339, UTC).
func newCreatedAt() string { return time.Now().UTC().Format(time.RFC3339) }
