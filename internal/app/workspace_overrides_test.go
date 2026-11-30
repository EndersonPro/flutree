package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestRegenerateWorkspaceOverridesWritesRootAndPackageFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/root/pubspec.yaml", "name: root\n")
	write("src/pkg_a/pubspec.yaml", "name: pkg_a\ndependencies:\n  pkg_b:\n    path: ../pkg_b\n")
	write("src/pkg_b/pubspec.yaml", "name: pkg_b\n")
	write("ws/root/pubspec.yaml", "name: root\ndependencies:\n  pkg_a:\n    path: ../pkg_a\n  pkg_b:\n    path: ../pkg_b\n")
	write("ws/pkg_a/pubspec.yaml", "name: pkg_a\ndependencies:\n  pkg_b:\n    path: ../pkg_b\n")
	write("ws/pkg_b/pubspec.yaml", "name: pkg_b\n")
	write("ws/ws.code-workspace", "{}")
	root := domain.RegistryRecord{Name: "ws", Path: filepath.Join(dir, "ws", "root"), RepoRoot: filepath.Join(dir, "src", "root"), Status: "active"}
	pkgs := []domain.RegistryRecord{
		{Name: "ws__pkg__pkg_a", Path: filepath.Join(dir, "ws", "pkg_a"), RepoRoot: filepath.Join(dir, "src", "pkg_a"), Status: "active"},
		{Name: "ws__pkg__pkg_b", Path: filepath.Join(dir, "ws", "pkg_b"), RepoRoot: filepath.Join(dir, "src", "pkg_b"), Status: "active"},
	}
	ex := &recordingExclude{}
	results, err := regenerateWorkspaceOverrides(ex, root, pkgs, filepath.Join(dir, "ws"))
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(root.Path, overrideFileName))
	if err != nil {
		t.Fatalf("root override file: %v", err)
	}
	for _, want := range []string{"pkg_a:\n    path: ../pkg_a", "pkg_b:\n    path: ../pkg_b"} {
		if !strings.Contains(string(content), want) {
			t.Fatalf("root overrides must contain %q:\n%s", want, content)
		}
	}
	if len(ex.patterns) == 0 || !strings.HasPrefix(ex.patterns[0], root.Path+" ") {
		t.Fatalf("root must be excluded first, got %v", ex.patterns)
	}
	if pkgA, err := os.ReadFile(filepath.Join(dir, "ws", "pkg_a", overrideFileName)); err != nil || !strings.Contains(string(pkgA), "pkg_b:\n    path: ../pkg_b") {
		t.Fatalf("pkg_a overrides = %q, %v", pkgA, err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %+v", results)
	}
	ws, err := os.ReadFile(filepath.Join(dir, "ws", "ws.code-workspace"))
	if err != nil || !strings.Contains(string(ws), "pkg_a") {
		t.Fatalf("code-workspace must list the packages: %q, %v", ws, err)
	}
}

// A package reaches a sibling only through a dependency that is not a workspace
// package: pubspec.lock names it, so create-time regeneration overrides it, and
// without a lockfile or a cached hub it is simply unknown (never an error).
func TestRegenerateOverrideFilesFollowsAHubThroughThePubspecLock(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PUB_CACHE", filepath.Join(dir, "cache"))
	write := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hubDep := "dependencies:\n  hub_pkg:\n    git:\n      url: https://example.invalid/hub.git\n      path: hubsub\n"
	write("src/root/pubspec.yaml", "name: root\n"+hubDep)
	write("src/pkg_a/pubspec.yaml", "name: pkg_a\n"+hubDep)
	write("src/pkg_b/pubspec.yaml", "name: pkg_b\n")
	for _, repo := range []string{"root", "pkg_a", "pkg_b"} {
		body := "name: " + repo + "\n"
		if repo != "pkg_b" {
			body += hubDep
		}
		write("ws/"+repo+"/pubspec.yaml", body)
	}
	root := plannedFromRecord(domain.RegistryRecord{Name: "ws", Path: filepath.Join(dir, "ws", "root"), RepoRoot: filepath.Join(dir, "src", "root")})
	pkgs := []domain.PlannedWorktree{
		plannedFromRecord(domain.RegistryRecord{Name: "ws__pkg__pkg_a", Path: filepath.Join(dir, "ws", "pkg_a"), RepoRoot: filepath.Join(dir, "src", "pkg_a")}),
		plannedFromRecord(domain.RegistryRecord{Name: "ws__pkg__pkg_b", Path: filepath.Join(dir, "ws", "pkg_b"), RepoRoot: filepath.Join(dir, "src", "pkg_b")}),
	}
	aFile := filepath.Join(dir, "ws", "pkg_a", overrideFileName)

	if _, err := regenerateOverrideFiles(&recordingExclude{}, root.Path, root.Repo.RepoRoot, pkgs, nil); err != nil {
		t.Fatalf("an unreadable hub must not fail the regeneration: %v", err)
	}
	if _, err := os.Stat(aFile); err == nil {
		t.Fatal("without a lockfile or a cached hub pkg_a has no known sibling and no file")
	}

	write("ws/pkg_a/pubspec.lock", "packages:\n  hub_pkg:\n    dependency: direct main\n  pkg_b:\n    dependency: transitive\n")
	if _, err := regenerateOverrideFiles(&recordingExclude{}, root.Path, root.Repo.RepoRoot, pkgs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(aFile)
	if err != nil || !strings.Contains(string(got), "pkg_b:\n    path: ../pkg_b") {
		t.Fatalf("pkg_a must override pkg_b once its lockfile lists it: %v\n%s", err, got)
	}
	// Running it again changes nothing: one function, same state, same bytes.
	if _, err := regenerateOverrideFiles(&recordingExclude{}, root.Path, root.Repo.RepoRoot, pkgs, nil); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(aFile)
	if string(again) != string(got) {
		t.Fatalf("regeneration is not idempotent:\n%s\nvs\n%s", got, again)
	}
}
