package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Helpers shared by the integration files that also run on Windows. Anything
// that needs sh scripts, a PTY or symlinks stays in files tagged !windows.

// buildCLI returns the flutree binary under test. It is compiled once per
// test run and shared by every e2e test (see TestMain in e2e_helpers_test.go).
func buildCLI(t *testing.T) string {
	t.Helper()
	cliBuild.once.Do(func() {
		cmd := exec.Command("go", "build", "-o", filepath.Join(cliBuild.dir, flutreeBinaryName()), "./cmd/flutree")
		cmd.Dir = projectRoot(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			cliBuild.err = err
			cliBuild.out = string(out)
		}
	})
	if cliBuild.err != nil {
		t.Fatalf("build failed: %v\n%s", cliBuild.err, cliBuild.out)
	}
	return filepath.Join(cliBuild.dir, flutreeBinaryName())
}

func runGit(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), noAutoCRLFEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return string(out)
}

// noAutoCRLFEnv pins core.autocrlf=false for every git process of the tests,
// the test's own and the ones flutree spawns. The CLI runs with a temporary HOME,
// so Git for Windows would otherwise fall back to its system default
// (core.autocrlf=true) and check worktrees out with CRLF, while the test's git
// (which sees the runner's global config) would report every file as modified.
// Requires git >= 2.31 (GIT_CONFIG_COUNT).
var noAutoCRLFEnv = []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.autocrlf", "GIT_CONFIG_VALUE_0=false"}

func initRepo(t *testing.T, path string) {
	t.Helper()
	initRepoWithPackageName(t, path, "sample")
}

func initRepoWithPackageName(t *testing.T, path, packageName string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, path, "init")
	runGit(t, path, "config", "user.email", "flutree@example.com")
	runGit(t, path, "config", "user.name", "Flutree Tests")
	if err := os.WriteFile(filepath.Join(path, "README.md"), []byte("seed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "pubspec.yaml"), []byte("name: "+packageName+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, path, "add", "README.md", "pubspec.yaml")
	runGit(t, path, "commit", "-m", "init")
	runGit(t, path, "checkout", "-B", "main")
	remote := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, filepath.Dir(remote), "init", "--bare", remote)
	runGit(t, path, "remote", "add", "origin", remote)
	runGit(t, path, "push", "-u", "origin", "main")
}

func testEnv(home string) []string {
	env := append(os.Environ(), noAutoCRLFEnv...)
	env = append(env, "HOME="+home)
	if runtime.GOOS == "windows" {
		// os.UserHomeDir reads USERPROFILE on Windows.
		env = append(env, "USERPROFILE="+home)
	}
	// Ensure terminal is wide enough for list table output in CI
	env = append(env, "COLUMNS=200")
	return env
}

func flutreeBinaryName() string {
	if runtime.GOOS == "windows" {
		return "flutree.exe"
	}
	return "flutree"
}

func decodeJSONInto(t *testing.T, text string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), into); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, text)
	}
}
