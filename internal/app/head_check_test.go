package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// fakeHeadGit is fakeCreateGit whose worktree HEAD does not resolve under
// brokenAt (a forced case collision in the ref path).
type fakeHeadGit struct {
	*fakeCreateGit
	brokenAt string
}

func (f *fakeHeadGit) HeadResolves(path string) (bool, string) {
	if strings.HasSuffix(path, f.brokenAt) {
		return false, "refs/heads/feature/ABC-1/x"
	}
	return true, "refs/heads/feature/ABC-1/x"
}

// K1: the post-create check catches an unborn HEAD and rolls back: the
// worktrees are removed and only the branches this run created are deleted.
func TestApplyRollsBackAWorktreeWhoseHeadDoesNotResolve(t *testing.T) {
	root := t.TempDir()
	setTestHome(t, t.TempDir())
	rootRepo, pkgA := filepath.Join(root, "root-app"), filepath.Join(root, "pkg-a")
	g := &fakeHeadGit{fakeCreateGit: &fakeCreateGit{repos: []domain.DiscoveredFlutterRepo{
		{Name: "root-app", RepoRoot: rootRepo, PackageName: "root_app"},
		{Name: "pkg-a", RepoRoot: pkgA, PackageName: "pkg_a"},
	}}, brokenAt: filepath.Join("packages", "pkg-a")}
	svc := NewCreateService(g, &fakeRegistry{}, &fakeCreatePrompt{})
	plan, err := svc.BuildDryPlan(domain.CreateInput{
		Name: "head-" + strings.ReplaceAll(filepath.Base(root), "_", "-"), Branch: "feature/ABC-1/x", BaseBranch: "main", ExecutionScope: root,
		RootSelector: "root-app", PackageSelectors: []string{"pkg-a"},
		PackageBaseBranch: map[string]string{"pkg-a": "main"}, NonInteractive: true,
	})
	if err != nil {
		t.Fatalf("build plan failed: %v", err)
	}
	_, err = svc.Apply(plan, domain.CreateApplyOptions{NonInteractive: true})
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Category != domain.CategoryGit || !strings.Contains(appErr.Message, "HEAD does not resolve") {
		t.Fatalf("want a typed git error about HEAD, got %v", err)
	}
	if d, _ := appErr.Details.(map[string]any); d["rolled_back"] != true || d["repo"] != "pkg-a" {
		t.Fatalf("details = %v", appErr.Details)
	}
	if len(g.removed) != 2 || !strings.Contains(strings.Join(g.removed, " "), filepath.Join("packages", "pkg-a")) {
		t.Fatalf("worktrees not removed: %v", g.removed)
	}
	if len(g.deleted) != 2 || g.deleted[1] != rootRepo+"::feature/ABC-1/x" || g.deleted[0] != pkgA+"::feature/ABC-1/x" {
		t.Fatalf("branches deleted: %v", g.deleted)
	}
}
