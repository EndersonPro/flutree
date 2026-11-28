package mcpinstall_test

import (
	"errors"
	"testing"

	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
)

func TestIsVersionedPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/opt/homebrew/Cellar/flutree/2.1.0/bin/flutree", true},
		{"/usr/local/Cellar/flutree/2.1.0/bin/flutree", true},
		{"/home/linuxbrew/.linuxbrew/Cellar/flutree/2.1.0/bin/flutree", true},
		{`C:\Users\me\scoop\apps\flutree\2.1.0\flutree.exe`, true},
		{`C:\Users\me\scoop\apps\flutree\current\flutree.exe`, false},
		{"/home/me/scoop/apps/flutree/2.1.0/flutree", true},
		{`C:\Users\me\scoop\apps\other\1.0\other.exe`, false},
		{"/opt/homebrew/bin/flutree", false},
		{"/usr/local/bin/flutree", false},
		{`C:\Users\me\scoop\shims\flutree.exe`, false},
		{"/opt/homebrew/Cellar/flutree", false},
		{"/home/me/go/bin/flutree", false},
	}
	for _, c := range cases {
		if got := mcpinstall.IsVersionedPath(c.path); got != c.want {
			t.Errorf("IsVersionedPath(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

const cellarBin = "/opt/homebrew/Cellar/flutree/2.1.0/bin/flutree"

// fakeFS builds a resolver over an in-memory set of symlinks and files.
func fakeResolver(exe string, links map[string]string, onPath string, goos, home string) mcpinstall.StableResolver {
	resolve := func(p string) string {
		if t, ok := links[p]; ok {
			return t
		}
		return p
	}
	return mcpinstall.StableResolver{
		Executable:   func() (string, error) { return exe, nil },
		EvalSymlinks: func(p string) (string, error) { return resolve(p), nil },
		LookPath: func(string) (string, error) {
			if onPath == "" {
				return "", errors.New("not found")
			}
			return onPath, nil
		},
		SameFile: func(a, b string) bool {
			_, aok := links[a]
			_, bok := links[b]
			return (aok || a == b || bok) && resolve(a) == resolve(b)
		},
		GOOS: goos, Home: home,
	}
}

func TestResolveStable_PathEntryKeptUnresolved(t *testing.T) {
	r := fakeResolver(cellarBin, map[string]string{"/opt/homebrew/bin/flutree": cellarBin}, "/opt/homebrew/bin/flutree", "darwin", "/Users/me")
	got, err := r.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "/opt/homebrew/bin/flutree" || got.Avoided != cellarBin || got.Warning != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveStable_UnresolvedExecutableWhenNotVersioned(t *testing.T) {
	r := fakeResolver("/home/me/bin/flutree", map[string]string{"/home/me/bin/flutree": "/home/me/src/flutree"}, "", "linux", "/home/me")
	got, _ := r.Resolve()
	if got.Path != "/home/me/bin/flutree" || got.Avoided != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveStable_KnownShimWhenNotOnPath(t *testing.T) {
	r := fakeResolver(cellarBin, map[string]string{"/usr/local/bin/flutree": cellarBin}, "", "darwin", "/Users/me")
	got, _ := r.Resolve()
	if got.Path != "/usr/local/bin/flutree" || got.Avoided != cellarBin {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveStable_ScoopShim(t *testing.T) {
	app := `C:\Users\me\scoop\apps\flutree\2.1.0\flutree.exe`
	shim := `C:\Users\me\scoop\shims\flutree.exe`
	r := fakeResolver(app, map[string]string{shim: app}, "", "windows", `C:\Users\me`)
	got, _ := r.Resolve()
	if got.Path != shim || got.Avoided != app {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveStable_FallsBackToResolvedWithWarning(t *testing.T) {
	r := fakeResolver(cellarBin, nil, "", "darwin", "/Users/me")
	got, _ := r.Resolve()
	if got.Path != cellarBin || got.Warning == "" {
		t.Fatalf("got %+v", got)
	}
}

func TestResolveStable_PathEntryForOtherBinaryIgnored(t *testing.T) {
	r := fakeResolver(cellarBin, map[string]string{"/usr/bin/flutree": "/elsewhere/flutree"}, "/usr/bin/flutree", "linux", "/home/me")
	got, _ := r.Resolve()
	if got.Path != cellarBin || got.Warning == "" {
		t.Fatalf("a PATH entry that is another file must not be used: %+v", got)
	}
}
