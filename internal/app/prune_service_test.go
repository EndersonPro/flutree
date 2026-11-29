package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakePruneRegistry struct {
	RegistryPort
	records []domain.RegistryRecord
}

func (f *fakePruneRegistry) Get(name string) (domain.RegistryRecord, error) {
	for _, r := range f.records {
		if r.Name == name {
			return r, nil
		}
	}
	return domain.RegistryRecord{}, os.ErrNotExist
}

func TestRemoveBrokenFolderGuards(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	managed := filepath.Join(root, "ws", "root", "app")
	stray := filepath.Join(outside, "ws", "root", "app")
	for _, p := range []string{managed, stray, filepath.Join(root, "ws", "other")} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "evil")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	reg := &fakePruneRegistry{records: []domain.RegistryRecord{
		{Name: "ws", Path: managed},
		{Name: "stray", Path: stray},
		{Name: "evil", Path: filepath.Join(link, "ws", "root", "app")},
		{Name: "shallow", Path: filepath.Join(root, "ws", "other")},
		{Name: "rootitself", Path: root},
	}}
	svc := NewPruneService(nil, reg, nil).WithWorktreesRoot(root)

	for _, name := range []string{"stray", "evil", "shallow", "rootitself"} {
		rec, _ := reg.Get(name)
		if err := svc.removeBrokenFolder(rec); err == nil {
			t.Errorf("%s: removal must be refused", name)
		}
	}
	for _, p := range []string{stray, root, filepath.Join(root, "ws", "other")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s must still exist: %v", p, err)
		}
	}
	// A path that is not what the registry holds is refused too.
	if err := svc.removeBrokenFolder(domain.RegistryRecord{Name: "ws", Path: filepath.Join(root, "ws", "root", "x")}); err == nil {
		t.Error("a path the registry does not manage must be refused")
	}

	rec, _ := reg.Get("ws")
	if err := svc.removeBrokenFolder(rec); err != nil {
		t.Fatalf("a managed folder inside the root is removed: %v", err)
	}
	if _, err := os.Stat(managed); !os.IsNotExist(err) {
		t.Error("the managed folder must be gone")
	}
}

func TestStaleDaysConfigKey(t *testing.T) {
	store := &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1}}
	svc := NewConfigService(store)
	if got, err := svc.Get("cleanup.stale_days"); err != nil || got != "60" {
		t.Fatalf("default = %q, %v", got, err)
	}
	if got, err := svc.Set("cleanup.stale_days", " 15 "); err != nil || got != "15" || store.savedDoc.Cleanup.StaleDays != 15 {
		t.Fatalf("set = %q, %v, %+v", got, err, store.savedDoc)
	}
	store.loadDoc = store.savedDoc
	if got, _ := svc.Get("cleanup.stale_days"); got != "15" {
		t.Fatalf("get = %q", got)
	}
	for _, bad := range []string{"0", "-1", "x", "2.5", ""} {
		if _, err := svc.Set("cleanup.stale_days", bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

// refusingGit lists one linked worktree whose folder is gone and refuses to
// drop its metadata unless the path is the resolved one, like git does when the
// registry stores a path through a symlink.
type refusingGit struct {
	fakeGit
	repo      string
	listed    string // path git prints (resolved)
	acceptsAt string // the only path RemoveWorktreeMetadata accepts
	removed   bool
}

func (g *refusingGit) ListWorktrees(string) ([]domain.GitWorktreeEntry, error) {
	if g.removed {
		return []domain.GitWorktreeEntry{{Path: g.repo}}, nil
	}
	return []domain.GitWorktreeEntry{{Path: g.repo}, {Path: g.listed, Branch: "feature/ws"}}, nil
}

func (g *refusingGit) RemoveWorktreeMetadata(_, path string) error {
	if g.acceptsAt != "" && path != g.acceptsAt {
		return errors.New("fatal: '" + path + "' is not a working tree")
	}
	g.removed = true
	return nil
}

func goneWorkspace(t *testing.T, viaSymlink bool) (workspaceMembers, string) {
	t.Helper()
	real := t.TempDir()
	base := real
	if viaSymlink {
		base = filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(real, base); err != nil {
			t.Fatal(err)
		}
	}
	rec := domain.RegistryRecord{
		Name: "ws", Branch: "feature/ws", RepoRoot: filepath.Join(real, "repo"),
		Path: filepath.Join(base, "worktrees", "ws", "root", "app"),
	}
	if err := os.MkdirAll(rec.RepoRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	return workspaceMembers{root: rec}, filepath.Join(real, "worktrees", "ws", "root", "app")
}

func TestRemoveGoneWorkspaceNeverClaimsMetadataRemovedWhenGitRefused(t *testing.T) {
	ws, resolved := goneWorkspace(t, true)
	git := &refusingGit{repo: ws.root.RepoRoot, listed: resolved, acceptsAt: "never"}
	reg := &fakeRegistry{records: []domain.RegistryRecord{ws.root}}
	svc := NewPruneService(git, reg, nil).WithWorktreesRoot(t.TempDir())

	res := svc.remove(domain.PruneCandidate{Name: "ws"}, ws, map[string]worktreeState{"ws": {Status: domain.StatusMissing}})
	if res.Status != domain.PruneRemoved {
		t.Fatalf("the registry entry is gone, status = %q (%s)", res.Status, res.Message)
	}
	if strings.Contains(res.Message, "git metadata removed") || !strings.Contains(res.Message, "NOT removed") {
		t.Errorf("the message must say git metadata was NOT removed: %q", res.Message)
	}
	if len(res.GitMetadata) != 1 || res.GitMetadata[0].Status != fixFailed || !strings.Contains(res.GitMetadata[0].Message, "not a working tree") {
		t.Errorf("the error must be propagated per entry: %+v", res.GitMetadata)
	}
}

func TestRemoveGoneWorkspaceThroughASymlinkResolvesThePathForGit(t *testing.T) {
	ws, resolved := goneWorkspace(t, true)
	git := &refusingGit{repo: ws.root.RepoRoot, listed: resolved, acceptsAt: resolved}
	reg := &fakeRegistry{records: []domain.RegistryRecord{ws.root}}
	svc := NewPruneService(git, reg, nil).WithWorktreesRoot(t.TempDir())

	res := svc.remove(domain.PruneCandidate{Name: "ws"}, ws, map[string]worktreeState{"ws": {Status: domain.StatusMissing}})
	if !git.removed || len(res.GitMetadata) != 1 || res.GitMetadata[0].Status != fixApplied {
		t.Fatalf("git must be asked about the resolved path %q: %+v (%s)", resolved, res.GitMetadata, res.Message)
	}
	if !strings.Contains(res.Message, "git metadata removed") {
		t.Errorf("message = %q", res.Message)
	}
}

func TestRemoveGoneWorkspaceKeepsItsPreviousResultWhenGitNoLongerLists(t *testing.T) {
	ws, _ := goneWorkspace(t, false)
	git := &refusingGit{repo: ws.root.RepoRoot, listed: ws.root.Path, removed: true, acceptsAt: "never"}
	reg := &fakeRegistry{records: []domain.RegistryRecord{ws.root}}
	svc := NewPruneService(git, reg, nil).WithWorktreesRoot(t.TempDir())

	res := svc.remove(domain.PruneCandidate{Name: "ws"}, ws, map[string]worktreeState{"ws": {Status: domain.StatusMissing}})
	if res.Status != domain.PruneRemoved || res.Message != "registry entry and git metadata removed (the folders were already gone); branches kept" {
		t.Errorf("metadata git no longer tracks is not an error: %q %q", res.Status, res.Message)
	}
}
