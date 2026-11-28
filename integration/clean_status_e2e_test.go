//go:build !windows

// Not built on Windows: uses the sh-based helpers of the link-remote scenario.

package integration_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// statusLines returns the non-empty lines of `git status --porcelain` in dir.
func statusLines(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(runGit(t, dir, "status", "--porcelain"), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

// withoutManagedBlock removes every line from the begin marker to the end
// marker (markers included).
func withoutManagedBlock(content string) string {
	var kept []string
	inside := false
	for _, line := range strings.SplitAfter(content, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "# flutree:managed-begin"):
			inside = true
		case strings.HasPrefix(trimmed, "# flutree:managed-end"):
			inside = false
		case !inside:
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}

// requireNoGitignore checks that flutree never created or changed a .gitignore.
func requireNoGitignore(t *testing.T, label string, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, ".gitignore")); err == nil {
			t.Errorf("%s: flutree must never write a .gitignore (%s)", label, dir)
		}
	}
}

// TestCreateLinkAndCompleteLeaveEveryRepoCleanExceptTheManagedBlock pins the
// hard constraint of the team-profile work: flutree adds nothing to the
// repositories. Everything it writes (pubspec_overrides.yaml) is excluded
// through .git/info/exclude; the only tracked-file edit is the explicit,
// opt-in managed block that link-remote writes into pubspec.yaml. A team
// profile is applied on top to prove that using one changes nothing either.
func TestCreateLinkAndCompleteLeaveEveryRepoCleanExceptTheManagedBlock(t *testing.T) {
	s := newLinkScenario(t)
	file := writeProfileFile(t, originOf(t, s.root), "hub: pkg_hub\nlink_remote:\n  on_unpushed: continue\n")
	runE2E(t, t.TempDir(), s.env, "profile", "import", file, "--yes").requireCode(t, 0)

	sources := map[string]string{}
	for _, repo := range s.repos {
		sources[repo] = filepath.Join(s.scope, repo)
	}
	var srcDirs, wtDirs []string
	for _, repo := range s.repos {
		srcDirs = append(srcDirs, sources[repo])
		wtDirs = append(wtDirs, s.wt[repo])
	}
	sort.Strings(srcDirs)

	requireClean := func(label string, dirs []string) {
		t.Helper()
		for _, dir := range dirs {
			if got := statusLines(t, dir); len(got) != 0 {
				t.Errorf("%s: git status --porcelain in %s must be empty, got %v", label, dir, got)
			}
		}
	}

	// 1. After create: every source repo and every worktree is clean, nothing in .gitignore,
	// and the generated override file is excluded locally.
	requireClean("after create (sources)", srcDirs)
	requireClean("after create (worktrees)", wtDirs)
	requireNoGitignore(t, "after create", append(append([]string{}, srcDirs...), wtDirs...)...)
	overrides := filepath.Join(s.wt["root-app"], "pubspec_overrides.yaml")
	if !exists(overrides) {
		t.Fatal("create must write pubspec_overrides.yaml in the root worktree")
	}
	exclude, err := os.ReadFile(filepath.Join(sources["root-app"], ".git", "info", "exclude"))
	if err != nil || !strings.Contains(string(exclude), "pubspec_overrides.yaml") {
		t.Fatalf("pubspec_overrides.yaml must be excluded through .git/info/exclude: %v\n%s", err, exclude)
	}

	// 2. After link-remote: only pubspec.yaml changes, only inside the managed block.
	res := s.link(t)
	if !res.Applied || res.Profile != "acme" {
		t.Fatalf("link-remote: %+v", res)
	}
	requireClean("after link-remote (sources)", srcDirs)
	requireNoGitignore(t, "after link-remote", append(append([]string{}, srcDirs...), wtDirs...)...)
	linked := 0
	for _, repo := range s.repos {
		status := statusLines(t, s.wt[repo])
		if len(status) == 0 {
			continue
		}
		linked++
		if len(status) != 1 || !strings.HasSuffix(strings.TrimSpace(status[0]), "pubspec.yaml") || !strings.HasPrefix(strings.TrimSpace(status[0]), "M") {
			t.Errorf("%s: only pubspec.yaml may be modified, got %v", repo, status)
		}
		now, err := os.ReadFile(filepath.Join(s.wt[repo], "pubspec.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(now), "# flutree:managed-begin") {
			t.Errorf("%s: the edit must be a managed block", repo)
		}
		if got := withoutManagedBlock(string(now)); got != s.pubspec[repo] {
			t.Errorf("%s: everything outside the managed block must be untouched:\n%s\nwant\n%s", repo, got, s.pubspec[repo])
		}
	}
	if linked == 0 {
		t.Fatal("link-remote must have linked at least one repository")
	}

	// 3. After unlink-remote: byte-identical, every worktree clean again.
	runE2E(t, s.root, s.env, "unlink-remote", s.name).requireCode(t, 0)
	s.requirePubspecsUnchanged(t, "after unlink-remote")
	requireClean("after unlink-remote (worktrees)", wtDirs)

	// 4. After complete: the worktrees are gone (complete refuses dirty ones, so this also
	// proves they were clean) and the source repositories are still clean.
	runE2E(t, s.root, s.env, "complete", s.name, "--yes", "--non-interactive").requireCode(t, 0)
	for _, repo := range s.repos {
		if exists(s.wt[repo]) {
			t.Errorf("%s: complete must remove the worktree", repo)
		}
	}
	requireClean("after complete (sources)", srcDirs)
	requireNoGitignore(t, "after complete", srcDirs...)
}

// TestProfileCommandsNeverTouchTheProductRepositories is the zero-files guarantee for
// profile commands: importing, exporting and applying a profile touches only
// the user's local config and the file the user names.
func TestProfileCommandsNeverTouchTheProductRepositories(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	before := map[string][]string{}
	repos := []string{ps.root, filepath.Join(ps.scope, "core-pkg"), filepath.Join(ps.scope, "util-pkg")}
	for _, repo := range repos {
		before[repo] = statusLines(t, repo)
	}
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
	runE2E(t, ps.root, env, "profile", "import", file, "--yes").requireCode(t, 0)
	runE2E(t, ps.root, env, "profile", "export", "acme", "--out", filepath.Join(t.TempDir(), "x.yaml")).requireCode(t, 0)
	ps.create(t, env, "ws-clean").requireCode(t, 0)
	for _, repo := range repos {
		if got := statusLines(t, repo); strings.Join(got, "|") != strings.Join(before[repo], "|") {
			t.Errorf("%s changed: %v", repo, got)
		}
		requireNoGitignore(t, "profile commands", repo)
	}
}
