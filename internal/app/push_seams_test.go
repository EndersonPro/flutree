package app

import (
	"errors"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// pushSeamRegistry serves a fixed list of records to PushService.Run.
type pushSeamRegistry struct {
	RegistryPort
	records []domain.RegistryRecord
}

func (r pushSeamRegistry) ListRecords() ([]domain.RegistryRecord, error) { return r.records, nil }

// pushSeamGit is the smallest git a push plan needs before the first origin
// question: the checked out branch plus the base inference answers. Planning
// the first step fails with errPlanWentOn, which proves the plan went on when
// it should have stopped before.
type pushSeamGit struct {
	PushGitPort
	branch        string
	originDefault string
	ties          []string
}

var errPlanWentOn = errors.New("the plan went on past the checks that should have stopped it")

func (g pushSeamGit) UnpushedCommits(string, string) ([]domain.CommitRef, bool, error) {
	return nil, false, errPlanWentOn
}
func (g pushSeamGit) CurrentBranch(string) (string, error) { return g.branch, nil }
func (g pushSeamGit) BaseBranchExists(string, string) (bool, error) {
	return true, nil
}
func (g pushSeamGit) OriginDefaultBranch(string) (string, bool) {
	return g.originDefault, g.originDefault != ""
}
func (g pushSeamGit) ClosestBase(string, string, []string) (string, bool) { return "", false }
func (g pushSeamGit) ClosestBases(string, string, []string) ([]string, bool) {
	return g.ties, len(g.ties) > 0
}

type errOrder struct{ err error }

func (o errOrder) WorkspacePushOrder(string) ([]domain.LinkRemotePushStep, []string, error) {
	return nil, nil, o.err
}

func pushSeamRecords(t *testing.T, base string) []domain.RegistryRecord {
	t.Helper()
	dir := t.TempDir()
	return []domain.RegistryRecord{{Name: "ws", Path: dir, RepoRoot: dir, Branch: "feature/x", BaseBranch: base}}
}

func TestPushOrderErrorStopsThePlanUnlessTheGraphIsUndetectable(t *testing.T) {
	recs := func(t *testing.T) []domain.RegistryRecord {
		r := pushSeamRecords(t, "main")
		pkgDir := t.TempDir()
		return append(r, domain.RegistryRecord{Name: "ws__pkg__a", Path: pkgDir, RepoRoot: pkgDir, Branch: "feature/x", BaseBranch: "main"})
	}

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"unreadable pubspec", domain.NewError(domain.CategoryPrecondition, 3, "Cannot read pubspec.yaml of pkg_a.", "", nil)},
		{"registry", errors.New("registry is locked")},
		{"git", domain.NewError(domain.CategoryGit, 1, "git exploded", "", nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewPushService(pushSeamRegistry{records: recs(t)}, pushSeamGit{branch: "feature/x"}, errOrder{tc.err})
			_, err := svc.Run(domain.PushInput{Name: "ws", DryRun: true, Offline: true})
			if err == nil || !errors.Is(err, tc.err) && err.Error() != tc.err.Error() {
				t.Fatalf("a real order error must stop the plan with that error, got %v", err)
			}
		})
	}
}
