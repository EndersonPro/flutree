package mcpinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// binaryName is the executable name looked up on PATH.
const binaryName = "flutree"

// IsVersionedPath reports whether p lives inside a per-version install
// directory that package managers delete on upgrade: a Homebrew or Linuxbrew
// "Cellar/<name>/<version>/..." segment, or a Scoop "apps/flutree/<version>/..."
// segment where "current" is the stable alias. Both unix and Windows
// separators are understood on every OS.
func IsVersionedPath(p string) bool {
	segs := strings.Split(strings.ReplaceAll(p, `\`, "/"), "/")
	for i, s := range segs {
		// Need the name and a non-empty version segment after the marker.
		switch {
		case strings.EqualFold(s, "Cellar") && i+2 < len(segs):
			if segs[i+1] != "" && segs[i+2] != "" {
				return true
			}
		case strings.EqualFold(s, "apps") && i+2 < len(segs):
			if strings.EqualFold(segs[i+1], binaryName) && segs[i+2] != "" && !strings.EqualFold(segs[i+2], "current") {
				return true
			}
		}
	}
	return false
}

// StablePath is the outcome of resolving the path to write in client configs.
type StablePath struct {
	// Path is the path to store in client configs.
	Path string
	// Avoided is the versioned path of the running binary that was not used.
	Avoided string
	// Warning is set when no stable path exists and a versioned one is used.
	Warning string
}

// StableResolver resolves the binary path that survives package upgrades. The
// function fields are injectable so tests never touch the real filesystem.
type StableResolver struct {
	Executable   func() (string, error)
	LookPath     func(string) (string, error)
	EvalSymlinks func(string) (string, error)
	// SameFile reports whether both paths exist and name the same file.
	SameFile func(a, b string) bool
	GOOS     string
	// Home is the user home directory, used for the Scoop shim.
	Home string
}

// NewStableResolver returns a resolver bound to the real OS.
func NewStableResolver() StableResolver {
	home, _ := os.UserHomeDir()
	return StableResolver{
		Executable:   os.Executable,
		LookPath:     exec.LookPath,
		EvalSymlinks: filepath.EvalSymlinks,
		SameFile:     sameFile,
		GOOS:         runtime.GOOS,
		Home:         home,
	}
}

func sameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

// ResolveStablePath resolves the stable path for the running binary with the
// real OS.
func ResolveStablePath() (StablePath, error) {
	return NewStableResolver().Resolve()
}

func (r StableResolver) shims() []string {
	if r.GOOS == "windows" {
		if r.Home == "" {
			return nil
		}
		return []string{strings.TrimRight(r.Home, `\/`) + `\scoop\shims\flutree.exe`}
	}
	return []string{
		"/opt/homebrew/bin/flutree",
		"/usr/local/bin/flutree",
		"/home/linuxbrew/.linuxbrew/bin/flutree",
	}
}

// abs makes p absolute, except for paths of a foreign OS (injected in tests).
func (r StableResolver) abs(p string) string {
	if r.GOOS != runtime.GOOS {
		return p
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// Resolve picks, in order: (a) the PATH entry for flutree when it is the
// running binary, kept unresolved; (b) the unresolved executable path when it
// is not versioned; (c) a known stable shim that is the running binary; (d)
// the resolved path, with a warning when it is versioned.
func (r StableResolver) Resolve() (StablePath, error) {
	exe, err := r.Executable()
	if err != nil {
		return StablePath{}, err
	}
	exe = r.abs(exe)
	resolved := exe
	if rp, rerr := r.EvalSymlinks(exe); rerr == nil {
		resolved = rp
	}
	avoided := func(chosen string) string {
		for _, c := range []string{resolved, exe} {
			if c != chosen && IsVersionedPath(c) {
				return c
			}
		}
		return ""
	}

	if lp, lerr := r.LookPath(binaryName); lerr == nil && lp != "" {
		lp = r.abs(lp)
		if !IsVersionedPath(lp) && r.SameFile(lp, resolved) {
			return StablePath{Path: lp, Avoided: avoided(lp)}, nil
		}
	}
	if !IsVersionedPath(exe) {
		return StablePath{Path: exe, Avoided: avoided(exe)}, nil
	}
	for _, s := range r.shims() {
		if r.SameFile(s, resolved) {
			return StablePath{Path: s, Avoided: avoided(s)}, nil
		}
	}
	sp := StablePath{Path: resolved}
	if IsVersionedPath(resolved) {
		sp.Warning = "binary lives in a versioned directory (" + resolved + ") and no stable path was found; " +
			"it breaks on upgrade. Put flutree on PATH through a stable symlink and re-run"
	}
	return sp, nil
}

// resolveExecutable returns the stable path of the running binary.
func resolveExecutable() (string, error) {
	sp, err := ResolveStablePath()
	if err != nil {
		return "", err
	}
	return sp.Path, nil
}
