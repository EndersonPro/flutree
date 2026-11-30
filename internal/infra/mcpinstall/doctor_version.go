package mcpinstall

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// OutdatedHint is the sentence every "your running server is older than the
// binary on disk" warning carries.
const OutdatedHint = "restart the MCP client to load the new tools"

// ServerOutdated says a running flutree process is older than the binary on
// disk. It is the `server_outdated` field of MCP tool results and of
// `mcp doctor --json`.
type ServerOutdated struct {
	Running   string `json:"running"`
	Installed string `json:"installed"`
	Hint      string `json:"hint"`
}

// InstalledVersion runs `<binary> --version` and returns its trimmed output
// ("2.4.0"), or an error when the binary cannot be run within timeout.
func InstalledVersion(binary string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return "", nil
	}
	return fields[len(fields)-1], nil
}

// parsedVersion is a semantic version without build metadata.
type parsedVersion struct {
	nums [3]int
	pre  string
}

func parseVersion(s string) (parsedVersion, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var v parsedVersion
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v.nums[i] = n
	}
	return v, true
}

// VersionNewer reports whether installed is a strictly newer version than
// running. Versions that do not parse (for example "dev") never compare as
// newer, so an unknown version never produces a warning.
func VersionNewer(installed, running string) bool {
	a, ok := parseVersion(installed)
	if !ok {
		return false
	}
	b, ok := parseVersion(running)
	if !ok {
		return false
	}
	for i := range a.nums {
		if a.nums[i] != b.nums[i] {
			return a.nums[i] > b.nums[i]
		}
	}
	// Equal numbers: a release is newer than its own pre-release.
	return a.pre == "" && b.pre != ""
}

// OutdatedFor returns the warning when installed is newer than running, else nil.
func OutdatedFor(running, installed string) *ServerOutdated {
	if !VersionNewer(installed, running) {
		return nil
	}
	return &ServerOutdated{Running: running, Installed: installed, Hint: OutdatedHint}
}
