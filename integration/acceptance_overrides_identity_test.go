//go:build !windows

// Not built on Windows: it reuses the hub fixtures, which assert POSIX paths.

package integration_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// I7: the pubspec_overrides.yaml files of a workspace do not depend on whether
// the workspace was ever linked. Every create, add-repo, remove-repo,
// link-remote, unlink-remote and sync regenerates them through one function.

// overrideFiles returns the content of every pubspec_overrides.yaml under the
// workspace folder, keyed by its path relative to that folder. The files hold
// relative paths only, so two workspaces compare byte for byte.
func overrideFiles(t *testing.T, home, name string) map[string]string {
	t.Helper()
	base := filepath.Join(home, "Documents", "worktrees", name)
	out := map[string]string{}
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".dart_tool") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "pubspec_overrides.yaml" {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(base, path)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func requireSameOverrideFiles(t *testing.T, what string, want, got map[string]string) {
	t.Helper()
	keys := map[string]bool{}
	for k := range want {
		keys[k] = true
	}
	for k := range got {
		keys[k] = true
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		w, wok := want[k]
		g, gok := got[k]
		switch {
		case wok && !gok:
			t.Errorf("%s: %s is gone, it held:\n%s", what, k, w)
		case !wok && gok:
			t.Errorf("%s: %s appeared:\n%s", what, k, g)
		case w != g:
			t.Errorf("%s: %s differs.\nwant:\n%s\ngot:\n%s", what, k, w, g)
		}
	}
}

// freshCreate creates a second workspace with the same repositories and
// selection as the scenario's.
func (s *hubScenario) freshCreate(t *testing.T, name string, repos ...string) {
	t.Helper()
	if len(repos) == 0 {
		repos = s.repos[1:]
	}
	args := []string{"create", name, "--scope", s.scope, "--root-repo", "root-app", "--yes", "--non-interactive"}
	for _, repo := range repos {
		args = append(args, "--package", repo, "--package-base", repo+"=main")
	}
	runE2E(t, s.root, s.env, args...).requireCode(t, 0)
}

// recreate makes the workspace under test a fresh one, created now: the
// fixture creates its own before the pub cache and the lockfiles that tell the
// graph through a hub exist, and a workspace is only comparable to another one
// created from the same state.
func (s *hubScenario) recreate(t *testing.T, name string) {
	t.Helper()
	s.freshCreate(t, name)
	s.name, s.branch = name, "feature/"+name
	base := filepath.Join(s.home, "Documents", "worktrees", name)
	s.wt["root-app"] = filepath.Join(base, "root", "root-app")
	for _, repo := range s.repos[1:] {
		s.wt[repo] = filepath.Join(base, "packages", repo)
	}
}

func accOverridesIdentity(t *testing.T, opts hubOptions, wantFiles []string) {
	t.Helper()
	opts.seedCache = true
	s := newHubScenario(t, opts)
	s.recreate(t, "ticket-base")
	afterCreate := overrideFiles(t, s.home, s.name)
	for _, f := range wantFiles {
		if _, ok := afterCreate[f]; !ok {
			t.Fatalf("create must write %s; got %v", f, afterCreate)
		}
	}
	s.pushAll(t)
	s.link(t)
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	requireSameOverrideFiles(t, "after create, link-remote and unlink-remote", afterCreate, overrideFiles(t, s.home, s.name))

	s.freshCreate(t, "ticket-fresh")
	requireSameOverrideFiles(t, "fresh create of the same workspace", overrideFiles(t, s.home, "ticket-fresh"), overrideFiles(t, s.home, s.name))
}

func TestACC_LNK34_OverridesAreIdenticalWhetherOrNotTheWorkspaceWasLinkedFHub(t *testing.T) {
	// pkg_a reaches pkg_b only through the hub (the cached hub pubspec says so).
	accOverridesIdentity(t, hubOptions{}, []string{"root/root-app/pubspec_overrides.yaml", "packages/pkg-a/pubspec_overrides.yaml"})
}

func TestACC_LNK34_OverridesAreIdenticalWhetherOrNotTheWorkspaceWasLinkedFDirect(t *testing.T) {
	// pkg_a declares pkg_b directly.
	accOverridesIdentity(t, hubOptions{aDirectB: true}, []string{"root/root-app/pubspec_overrides.yaml", "packages/pkg-a/pubspec_overrides.yaml"})
}

// attach points the scenario at the workspace name, created by hand.
func (s *hubScenario) attach(name string) {
	s.name, s.branch = name, "feature/"+name
	base := filepath.Join(s.home, "Documents", "worktrees", name)
	s.wt["root-app"] = filepath.Join(base, "root", "root-app")
	for _, repo := range s.repos[1:] {
		s.wt[repo] = filepath.Join(base, "packages", repo)
	}
}

// add-repo regenerates through the same function as create: a workspace that
// grew by one repository has the files of a fresh create of the final selection.
func TestACC_ADD06_AddRepoGivesTheOverridesOfAFreshCreateOfTheFinalSelection(t *testing.T) {
	s := newHubScenario(t, hubOptions{aDirectB: true, seedCache: true})
	s.freshCreate(t, "ticket-grown", "pkg-a")
	s.run(t, "add-repo", "ticket-grown", "--scope", s.scope, "--repo", "pkg-b", "--package-base", "pkg-b=main",
		"--sync-policy", "never", "--non-interactive", "--yes").requireCode(t, 0)
	s.freshCreate(t, "ticket-whole")
	grown := overrideFiles(t, s.home, "ticket-grown")
	if _, ok := grown["packages/pkg-a/pubspec_overrides.yaml"]; !ok {
		t.Fatalf("add-repo must give pkg-a its override for pkg_b: %v", grown)
	}
	requireSameOverrideFiles(t, "add-repo vs a fresh create of the final selection", overrideFiles(t, s.home, "ticket-whole"), grown)
}

// remove-repo too: what is left equals a fresh create of the remaining selection.
func TestACC_RMV06_RemoveRepoGivesTheOverridesOfAFreshCreateOfTheRemainingSelection(t *testing.T) {
	s := newHubScenario(t, hubOptions{aDirectB: true, seedCache: true})
	s.freshCreate(t, "ticket-shrunk")
	s.run(t, "remove-repo", "ticket-shrunk", "--repo", "pkg-b", "--yes").requireCode(t, 0)
	s.freshCreate(t, "ticket-small", "pkg-a")
	requireSameOverrideFiles(t, "remove-repo vs a fresh create of the remaining selection", overrideFiles(t, s.home, "ticket-small"), overrideFiles(t, s.home, "ticket-shrunk"))
}

// sync regenerates after a pubspec.yaml change upstream and writes the same
// bytes the workspace already had.
func TestACC_SYN05_SyncRegeneratesTheSameOverrideBytes(t *testing.T) {
	s := newHubScenario(t, hubOptions{aDirectB: true, seedCache: true})
	s.recreate(t, "ticket-sync")
	before := overrideFiles(t, s.home, s.name)
	if len(before) < 2 {
		t.Fatalf("precondition: root and pkg-a overrides expected, got %v", before)
	}
	accRegAdvanceOrigin(t, s.linkScenario, "pkg-b", "pubspec.yaml", "name: pkg_b\n# changed upstream\n"+linkSDK)
	res := s.run(t, "sync", s.name, "--yes", "--json")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, `"overrides_regenerated": true`) && !strings.Contains(res.stdout, `"overrides_regenerated":true`) {
		t.Fatalf("the pubspec change must regenerate the overrides:\n%s", res.stdout)
	}
	requireSameOverrideFiles(t, "after sync", before, overrideFiles(t, s.home, s.name))
}
