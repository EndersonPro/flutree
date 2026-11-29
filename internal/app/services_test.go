package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeGit struct {
	currentRepo    string
	worktrees      map[string][]domain.GitWorktreeEntry
	dirtyByPath    map[string]bool
	dirtyErrByPath map[string]error
	removed        []string
	// aheadBehind maps a worktree path to {ahead, behind}; a missing path
	// makes AheadBehind fail like an unresolvable base.
	aheadBehind map[string][2]int
}

func (f *fakeGit) EnsureRepo() (string, error) { return f.currentRepo, nil }
func (f *fakeGit) ListWorktrees(repoRoot string) ([]domain.GitWorktreeEntry, error) {
	return f.worktrees[filepath.Clean(repoRoot)], nil
}
func (f *fakeGit) CreateWorktree(string, string, string, string) error { return nil }
func (f *fakeGit) CreateWorktreeNew(string, string, string, string) error {
	return nil
}
func (f *fakeGit) CreateWorktreeExisting(string, string, string) error { return nil }
func (f *fakeGit) BranchExists(string, string) (bool, error)           { return false, nil }
func (f *fakeGit) RemoteBranchExists(string, string) (bool, error)     { return false, nil }
func (f *fakeGit) SyncBranchWithRemote(string, string) error           { return nil }
func (f *fakeGit) SyncBaseBranch(string, string) (string, error)       { return "origin/main", nil }
func (f *fakeGit) RemoveWorktreeMetadata(string, string) error         { return nil }
func (f *fakeGit) RemoveWorktree(repoRoot, path string, force bool) error {
	f.removed = append(f.removed, repoRoot+"::"+path)
	return nil
}
func (f *fakeGit) EnsureLocalExclude(string, string) error { return nil }

func (f *fakeGit) IsDirty(path string) (bool, error) {
	if err := f.dirtyErrByPath[path]; err != nil {
		return false, err
	}
	if f.dirtyByPath == nil {
		return false, nil
	}
	return f.dirtyByPath[path], nil
}
func (f *fakeGit) DiscoverFlutterRepos(scope string) ([]domain.DiscoveredFlutterRepo, error) {
	return nil, nil
}
func (f *fakeGit) InspectFlutterRepo(string) (domain.DiscoveredFlutterRepo, bool, error) {
	return domain.DiscoveredFlutterRepo{}, false, nil
}
func (f *fakeGit) BaseBranchExists(string, string) (bool, error) { return true, nil }
func (f *fakeGit) DeleteBranch(string, string) error             { return nil }

type fakeRegistry struct {
	records   []domain.RegistryRecord
	completed []string
	removed   []string
}

func (f *fakeRegistry) ListRecords() ([]domain.RegistryRecord, error) { return f.records, nil }
func (f *fakeRegistry) Get(name string) (domain.RegistryRecord, error) {
	for _, rec := range f.records {
		if rec.Name == name {
			return rec, nil
		}
	}
	return domain.RegistryRecord{}, domain.NewError(domain.CategoryPrecondition, 3, "not found", "", nil)
}
func (f *fakeRegistry) Upsert(record domain.RegistryRecord) error {
	f.records = append(f.records, record)
	return nil
}
func (f *fakeRegistry) Remove(name string) (domain.RegistryRecord, error) {
	f.removed = append(f.removed, name)
	return domain.RegistryRecord{}, nil
}
func (f *fakeRegistry) MarkCompleted(name string) (domain.RegistryRecord, error) {
	f.completed = append(f.completed, name)
	return domain.RegistryRecord{}, nil
}

type fakePrompt struct{ ok bool }

func (f *fakePrompt) Confirm(message string, nonInteractive, assumeYes bool) (bool, error) {
	return f.ok, nil
}
func (f *fakePrompt) ConfirmWithToken(message, token string, nonInteractive, assumeYes bool) (bool, error) {
	return f.ok, nil
}
func (f *fakePrompt) SelectOne(message string, choices []string, nonInteractive bool) (string, error) {
	return "", nil
}
func (f *fakePrompt) SelectPackages(message string, choices []string, nonInteractive bool) ([]string, error) {
	return nil, nil
}
func (f *fakePrompt) AskText(message, defaultValue string, nonInteractive bool) (string, error) {
	return defaultValue, nil
}

func managedPaths(t *testing.T, name string) (container, rootPath, packagePath string) {
	t.Helper()
	home := t.TempDir()
	setTestHome(t, home)
	container = filepath.Join(destinationRoot(), normalizeWorktreeName(name))
	rootPath = filepath.Join(container, "root", "root-app")
	packagePath = filepath.Join(container, "packages", "core")
	return container, rootPath, packagePath
}

func TestCompleteUsesRecordRepoRootAndKeepsBranch(t *testing.T) {
	container, rootPath, _ := managedPaths(t, "demo")
	if err := os.MkdirAll(rootPath, 0o755); err != nil {
		t.Fatalf("failed to create root path: %v", err)
	}

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "demo", Branch: "feature/demo", Path: rootPath, RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	_, err := s.Run(domain.CompleteInput{Name: "demo", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(g.removed) != 1 || g.removed[0] != "/tmp/repo::"+rootPath {
		t.Fatalf("expected repo-root scoped removal, got %v", g.removed)
	}
	if len(r.completed) != 1 || r.completed[0] != "demo" {
		t.Fatalf("expected registry completion, got %v", r.completed)
	}
	if _, err := os.Stat(container); !os.IsNotExist(err) {
		t.Fatalf("expected container removal, stat err=%v", err)
	}
}

func TestCompleteRootAlsoCompletesAssociatedPackages(t *testing.T) {
	container, rootPath, packagePath := managedPaths(t, "demo")
	if err := os.MkdirAll(rootPath, 0o755); err != nil {
		t.Fatalf("failed to create root path: %v", err)
	}
	if err := os.MkdirAll(packagePath, 0o755); err != nil {
		t.Fatalf("failed to create package path: %v", err)
	}

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "demo", Branch: "feature/demo", Path: rootPath, RepoRoot: "/tmp/repo-root", Status: "active"},
		{Name: "demo__pkg__core", Branch: "feature/demo-core", Path: packagePath, RepoRoot: "/tmp/repo-core", Status: "active"},
		{Name: "other", Branch: "feature/other", Path: "/tmp/wt/other", RepoRoot: "/tmp/repo-other", Status: "active"},
	}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	_, err := s.Run(domain.CompleteInput{Name: "demo", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(g.removed) != 2 {
		t.Fatalf("expected root and package removals, got %v", g.removed)
	}
	if g.removed[0] != "/tmp/repo-root::"+rootPath {
		t.Fatalf("expected root removal first, got %v", g.removed)
	}
	if g.removed[1] != "/tmp/repo-core::"+packagePath {
		t.Fatalf("expected package removal second, got %v", g.removed)
	}

	if len(r.completed) != 2 {
		t.Fatalf("expected root and package completion, got %v", r.completed)
	}
	if r.completed[0] != "demo" || r.completed[1] != "demo__pkg__core" {
		t.Fatalf("unexpected completion order: %v", r.completed)
	}
	if _, err := os.Stat(container); !os.IsNotExist(err) {
		t.Fatalf("expected container removal, stat err=%v", err)
	}
}

func TestCompletePackageOnlyCompletesSelectedPackage(t *testing.T) {
	container, rootPath, packagePath := managedPaths(t, "demo")
	if err := os.MkdirAll(packagePath, 0o755); err != nil {
		t.Fatalf("failed to create package path: %v", err)
	}

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "demo", Branch: "feature/demo", Path: rootPath, RepoRoot: "/tmp/repo-root", Status: "active"},
		{Name: "demo__pkg__core", Branch: "feature/demo-core", Path: packagePath, RepoRoot: "/tmp/repo-core", Status: "active"},
	}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	_, err := s.Run(domain.CompleteInput{Name: "demo__pkg__core", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(g.removed) != 1 || g.removed[0] != "/tmp/repo-core::"+packagePath {
		t.Fatalf("expected only package removal, got %v", g.removed)
	}
	if len(r.completed) != 1 || r.completed[0] != "demo__pkg__core" {
		t.Fatalf("expected only package completion, got %v", r.completed)
	}
	if _, err := os.Stat(container); err != nil {
		t.Fatalf("expected container to remain for package-only completion, err=%v", err)
	}
}

func TestCompleteMissingPathCleansStaleRegistryEntry(t *testing.T) {
	_, rootPath, _ := managedPaths(t, "stale")

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "stale", Branch: "feature/stale", Path: rootPath, RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	result, err := s.Run(domain.CompleteInput{Name: "stale", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.StaleCleaned {
		t.Fatalf("expected stale cleanup result")
	}
	if len(g.removed) != 0 {
		t.Fatalf("expected no git remove call for missing path, got %v", g.removed)
	}
	if len(r.completed) != 1 || r.completed[0] != "stale" {
		t.Fatalf("expected stale record completion, got %v", r.completed)
	}
}

func TestCompleteExistingPathDoesNotMarkStaleCleanup(t *testing.T) {
	_, rootPath, _ := managedPaths(t, "fresh")
	if err := os.MkdirAll(rootPath, 0o755); err != nil {
		t.Fatalf("failed to create root path: %v", err)
	}

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "fresh", Branch: "feature/fresh", Path: rootPath, RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	result, err := s.Run(domain.CompleteInput{Name: "fresh", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StaleCleaned {
		t.Fatalf("did not expect stale cleanup for existing path")
	}
}

func TestCompleteRootRefusesContainerOutsideManagedScope(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "demo", Branch: "feature/demo", Path: "/tmp/external/demo/root/root-app", RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	_, err := s.Run(domain.CompleteInput{Name: "demo", Yes: true})
	if err == nil {
		t.Fatalf("expected safety error for container outside destination root")
	}
	if !strings.Contains(err.Error(), "outside managed destination root") {
		t.Fatalf("unexpected error message: %v", err)
	}
	if len(g.removed) != 0 {
		t.Fatalf("expected no worktree removals on safety failure, got %v", g.removed)
	}
}

func TestCompleteRootRefusesUnexpectedRootPathLayout(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)

	// The folder exists, so flutree cannot tell which container to delete.
	legacy := filepath.Join(destinationRoot(), "demo", "root-app")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "demo", Branch: "feature/demo", Path: legacy, RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	_, err := s.Run(domain.CompleteInput{Name: "demo", Yes: true})
	if err == nil {
		t.Fatalf("expected path layout validation error")
	}
	if !strings.Contains(err.Error(), "Cannot determine worktree container") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

// A legacy entry whose folder is gone has no container to delete: complete
// forgets the entry like doctor --fix does instead of demanding the layout.
func TestCompleteForgetsLegacyEntryWhoseFolderIsGone(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "demo", Branch: "feature/demo", Path: filepath.Join(destinationRoot(), "demo", "root-app"), RepoRoot: "/tmp/repo", Status: "active",
	}}}

	result, err := NewCompleteService(g, r, &fakePrompt{ok: true}).Run(domain.CompleteInput{Name: "demo", Yes: true})
	if err != nil {
		t.Fatalf("a legacy entry whose folder is gone must be completable: %v", err)
	}
	if !result.StaleCleaned || len(r.completed) != 1 || r.completed[0] != "demo" {
		t.Fatalf("the entry must be forgotten as stale: cleaned=%v completed=%v", result.StaleCleaned, r.completed)
	}
}

func TestCompleteMarksMissingPathAsStaleCleanup(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)

	missing := filepath.Join(destinationRoot(), "demo", "root", "root-app")
	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "demo", Branch: "feature/demo", Path: missing, RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	result, err := s.Run(domain.CompleteInput{Name: "demo", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.StaleCleaned {
		t.Fatalf("expected stale cleanup marker")
	}
	if len(g.removed) != 0 {
		t.Fatalf("expected no git removal for missing path, got %v", g.removed)
	}
	if len(r.completed) != 1 || r.completed[0] != "demo" {
		t.Fatalf("expected registry completion for stale entry, got %v", r.completed)
	}
}

func TestCompleteExistingPathDoesNotSetStaleCleanup(t *testing.T) {
	_, rootPath, _ := managedPaths(t, "demo-no-stale")
	if err := os.MkdirAll(rootPath, 0o755); err != nil {
		t.Fatalf("failed to create root path: %v", err)
	}

	g := &fakeGit{}
	r := &fakeRegistry{records: []domain.RegistryRecord{{
		Name: "demo-no-stale", Branch: "feature/demo-no-stale", Path: rootPath, RepoRoot: "/tmp/repo", Status: "active",
	}}}
	p := &fakePrompt{ok: true}

	s := NewCompleteService(g, r, p)
	result, err := s.Run(domain.CompleteInput{Name: "demo-no-stale", Yes: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.StaleCleaned {
		t.Fatalf("did not expect stale cleanup marker")
	}
}

func TestListHidesPackageRowsAndAnnotatesRootCount(t *testing.T) {
	g := &fakeGit{worktrees: map[string][]domain.GitWorktreeEntry{}}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "demo", Branch: "feature/demo", Path: "/tmp/wt/demo", RepoRoot: "/tmp/repo-root", Status: "active"},
		{Name: "demo__pkg__core", Branch: "feature/demo-core", Path: "/tmp/wt/demo/packages/core", RepoRoot: "/tmp/repo-core", Status: "active"},
		{Name: "other", Branch: "feature/other", Path: "/tmp/wt/other", RepoRoot: "/tmp/repo-other", Status: "active"},
	}}

	s := NewListService(g, r)
	rows, err := s.Run(domain.ListInput{ShowAll: false})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(rows) != 2 {
		t.Fatalf("expected only root rows, got %d", len(rows))
	}

	if rows[0].Name == "demo" {
		if rows[0].PackageCount != 1 {
			t.Fatalf("expected package count for demo root, got %d", rows[0].PackageCount)
		}
		if rows[1].PackageCount != 0 {
			t.Fatalf("expected no package count for other root, got %d", rows[1].PackageCount)
		}
		return
	}

	if rows[1].Name != "demo" || rows[1].PackageCount != 1 {
		t.Fatalf("expected demo row with package count 1, got %+v", rows)
	}
}

func TestListCountsPackagesOfOtherRepositoriesAndTheirSubfolderMembers(t *testing.T) {
	g := &fakeGit{worktrees: map[string][]domain.GitWorktreeEntry{}, currentRepo: "/tmp/repo-root"}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "demo", Branch: "feature/demo", Path: "/tmp/wt/demo", RepoRoot: "/tmp/repo-root", Status: "active"},
		{Name: "demo__pkg__hub", Branch: "feature/demo", Path: "/tmp/wt/demo/packages/hub", RepoRoot: "/tmp/hub", Status: "active", Subpaths: []string{"pkg_a", "pkg_b"}},
	}}
	rows, err := NewListService(g, r).Run(domain.ListInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].PackageCount != 1 || rows[0].MemberCount != 2 {
		t.Fatalf("one package repository holding two packages, listed from the root repository: %+v", rows)
	}
}

func TestListOutsideRepoFallsBackToGlobalRegistry(t *testing.T) {
	g := &fakeGit{
		worktrees: map[string][]domain.GitWorktreeEntry{
			"/tmp/repo-a": {{Path: "/tmp/wt/a", Branch: "feature/a"}},
			"/tmp/repo-b": {{Path: "/tmp/wt/b", Branch: "feature/b"}},
		},
	}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "a", Branch: "feature/a", Path: "/tmp/wt/a", RepoRoot: "/tmp/repo-a", Status: "active"},
		{Name: "b", Branch: "feature/b", Path: "/tmp/wt/b", RepoRoot: "/tmp/repo-b", Status: "active"},
	}}

	s := NewListService(g, r)
	rows, err := s.Run(domain.ListInput{ShowAll: false})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
}

func TestListGlobalScopeIgnoresCurrentRepoFilter(t *testing.T) {
	g := &fakeGit{
		currentRepo: "/tmp/repo-a",
		worktrees: map[string][]domain.GitWorktreeEntry{
			"/tmp/repo-a": {{Path: "/tmp/wt/a", Branch: "feature/a"}},
			"/tmp/repo-b": {{Path: "/tmp/wt/b", Branch: "feature/b"}},
		},
	}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "a", Branch: "feature/a", Path: "/tmp/wt/a", RepoRoot: "/tmp/repo-a", Status: "active"},
		{Name: "b", Branch: "feature/b", Path: "/tmp/wt/b", RepoRoot: "/tmp/repo-b", Status: "active"},
	}}

	s := NewListService(g, r)
	rows, err := s.Run(domain.ListInput{GlobalScope: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected global rows from all repos, got %d", len(rows))
	}
}

func TestListGlobalAllIncludesUnmanagedAcrossRegisteredRepos(t *testing.T) {
	// Native paths: filepath.Clean (used by the service) rewrites "/tmp/x" on Windows.
	base := t.TempDir()
	repoA := filepath.Join(base, "repo-a")
	repoB := filepath.Join(base, "repo-b")
	wt := func(name string) string { return filepath.Join(base, "wt", name) }
	g := &fakeGit{
		currentRepo: repoA,
		worktrees: map[string][]domain.GitWorktreeEntry{
			repoA: {
				{Path: wt("a"), Branch: "feature/a"},
				{Path: wt("a-unmanaged"), Branch: "feature/unmanaged-a"},
			},
			repoB: {
				{Path: wt("b"), Branch: "feature/b"},
				{Path: wt("b-unmanaged"), Branch: "feature/unmanaged-b"},
			},
		},
	}
	r := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "a", Branch: "feature/a", Path: wt("a"), RepoRoot: repoA, Status: "active"},
		{Name: "b", Branch: "feature/b", Path: wt("b"), RepoRoot: repoB, Status: "active"},
	}}

	s := NewListService(g, r)
	rows, err := s.Run(domain.ListInput{ShowAll: true, GlobalScope: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	unmanaged := 0
	for _, row := range rows {
		if row.Status == "unmanaged" {
			unmanaged++
		}
	}
	if unmanaged != 2 {
		t.Fatalf("expected unmanaged rows from both repos, got %d (%+v)", unmanaged, rows)
	}
}

func (f *fakeGit) CurrentBranch(string) (string, error) { return "main", nil }
func (f *fakeGit) ListBranches(string) ([]string, []string, error) {
	return []string{"main"}, []string{"origin/main"}, nil
}

func (f *fakeGit) AheadBehind(path, base string) (int, int, error) {
	if counts, ok := f.aheadBehind[path]; ok {
		return counts[0], counts[1], nil
	}
	return 0, 0, errors.New("base " + base + " does not resolve")
}

func (f *fakeGit) CompareBase(path, base string) (domain.BaseComparison, error) {
	ahead, behind, err := f.AheadBehind(path, base)
	if err != nil {
		return domain.BaseComparison{}, err
	}
	return domain.BaseComparison{ComparedTo: base, Ahead: ahead, Behind: behind}, nil
}
func (f *fakeGit) BranchMergedInto(string, string, string) (bool, string, error) {
	return false, "", nil
}
func (f *fakeGit) RevParseGitDir(string) error { return nil }

func (f *fakeGit) DeleteMergedBranch(string, string) error { return nil }
func (f *fakeGit) DirtyFileCount(string) (int, error)      { return 0, nil }

// setTestHome points the user home directory at dir on every OS:
// os.UserHomeDir reads HOME on POSIX and USERPROFILE on Windows.
func setTestHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// --- packages that live in subfolders of a repository without a root pubspec ----

type recordingExclude struct{ patterns []string }

func (r *recordingExclude) EnsureLocalExclude(worktree, pattern string) error {
	r.patterns = append(r.patterns, worktree+" "+pattern)
	return nil
}

func TestMemberViewsGiveEveryPackageItsOwnFolderAndExcludePattern(t *testing.T) {
	dir := t.TempDir()
	source, worktree := filepath.Join(dir, "src", "hub"), filepath.Join(dir, "wt", "packages", "hub")
	for _, base := range []string{source, worktree} {
		for pkg, body := range map[string]string{
			"pkg_a": "name: pkg_a\ndependencies:\n  pkg_b:\n    path: ../pkg_b\n  outside:\n    git: https://example.com/outside.git\n",
			"pkg_b": "name: pkg_b\n",
		} {
			if err := os.MkdirAll(filepath.Join(base, pkg), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(base, pkg, "pubspec.yaml"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	hub := domain.PlannedWorktree{Role: "package", Path: worktree, Repo: domain.DiscoveredFlutterRepo{
		Name: "hub", RepoRoot: source,
		Members: []domain.RepoPackage{{Name: "pkg_a", Subpath: "pkg_a"}, {Name: "pkg_b", Subpath: "pkg_b"}},
	}}
	outside := domain.PlannedWorktree{Role: "package", Path: filepath.Join(dir, "wt", "packages", "outside"),
		Repo: domain.DiscoveredFlutterRepo{Name: "outside", RepoRoot: filepath.Join(dir, "src", "outside"), PackageName: "outside"}}

	views := memberViews([]domain.PlannedWorktree{hub, outside})
	if len(views) != 3 || views[0].Path != filepath.Join(worktree, "pkg_a") || views[0].Repo.RepoRoot != filepath.Join(source, "pkg_a") || views[0].Repo.PackageName != "pkg_a" {
		t.Fatalf("views = %+v", views)
	}
	if again := memberViews(views); len(again) != 3 || again[0].Path != views[0].Path {
		t.Fatal("expanding views again must change nothing")
	}
	if got := overrideExcludeFor(views[1]); got != "/pkg_b/pubspec_overrides.yaml" {
		t.Fatalf("exclude pattern of a member = %q", got)
	}
	if got := overrideExcludeFor(outside); got != overrideExcludePattern {
		t.Fatalf("an ordinary package keeps %q, got %q", overrideExcludePattern, got)
	}

	ex := &recordingExclude{}
	results, err := writePackageOverrides(ex, []domain.PlannedWorktree{hub, outside})
	if err != nil {
		t.Fatal(err)
	}
	// pkg_a reaches pkg_b (inside the repository) and outside (another package).
	content, err := os.ReadFile(filepath.Join(worktree, "pkg_a", "pubspec_overrides.yaml"))
	if err != nil {
		t.Fatalf("pkg_a gets its own file: %v", err)
	}
	for _, want := range []string{"pkg_b:\n    path: ../pkg_b", "outside:\n    path: ../../outside"} {
		if !strings.Contains(string(content), want) {
			t.Fatalf("pkg_a overrides must contain %q:\n%s", want, content)
		}
	}
	if _, err := os.Stat(filepath.Join(worktree, "pkg_b", "pubspec_overrides.yaml")); err == nil {
		t.Fatal("pkg_b needs nothing, so it has no file")
	}
	if len(results) != 1 || results[0].Repo != "hub:pkg_a" || strings.Join(ex.patterns, ";") != filepath.Join(worktree, "pkg_a")+" /pkg_a/pubspec_overrides.yaml" {
		t.Fatalf("results = %+v, excludes = %v", results, ex.patterns)
	}
}

func TestPubGetRunsOncePerMemberOfARepositoryWithSubpaths(t *testing.T) {
	records := []domain.RegistryRecord{
		{Name: "ws", Path: "/wt/root/app", Status: "active"},
		{Name: "ws__pkg__hub", Path: "/wt/packages/hub", Subpaths: []string{"pkg_a", "pkg_b"}, Status: "active"},
		{Name: "ws__pkg__solo", Path: "/wt/packages/solo", Status: "active"},
	}
	pub := &fakePub{}
	result, err := NewPubGetService(&fakeRegistry{records: records}, pub).Run(domain.PubGetInput{Name: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, pkg := range result.Packages {
		got = append(got, pkg.Name+"|"+pkg.Path+"|"+pkg.Subpath)
	}
	want := []string{
		"ws__pkg__hub|" + filepath.Join("/wt/packages/hub", "pkg_a") + "|pkg_a",
		"ws__pkg__hub|" + filepath.Join("/wt/packages/hub", "pkg_b") + "|pkg_b",
		"ws__pkg__solo|/wt/packages/solo|",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("packages = %v, want %v", got, want)
	}
	if _, ranAtRoot := pub.opsByPath["/wt/packages/hub"]; ranAtRoot {
		t.Fatal("pub get must not run at the root of the repository, which has no pubspec.yaml")
	}
}
