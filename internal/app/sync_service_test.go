package app

import (
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// syncFake is fakeGit plus the sync capability, with scripted answers.
type syncFake struct {
	fakeGit
	state     domain.SyncWorktreeState
	fetchErr  error
	hasRef    bool
	ahead     int
	behind    int
	conflicts []string
	updates   []string
}

func (f *syncFake) FetchOriginBase(string, string) error                       { return f.fetchErr }
func (f *syncFake) OriginBaseExists(string, string) bool                       { return f.hasRef }
func (f *syncFake) SyncWorktreeState(string) (domain.SyncWorktreeState, error) { return f.state, nil }
func (f *syncFake) AheadBehindOrigin(string, string) (int, int, error) {
	return f.ahead, f.behind, nil
}
func (f *syncFake) PredictSyncConflicts(string, string) ([]string, error) { return nil, nil }
func (f *syncFake) UpstreamChangedFiles(string, string) ([]string, error) { return nil, nil }
func (f *syncFake) HeadSHA(string) (string, error)                        { return "abc", nil }
func (f *syncFake) ChangedFiles(string, string, string) ([]string, error) { return nil, nil }
func (f *syncFake) SyncUpdate(_, _, action string) ([]string, error) {
	f.updates = append(f.updates, action)
	return f.conflicts, nil
}

func syncService(t *testing.T, fake *syncFake) *SyncService {
	t.Helper()
	dir := t.TempDir()
	reg := &fakeRegistry{records: []domain.RegistryRecord{
		{Name: "ws", Branch: "feature/ws", Path: dir, RepoRoot: "/src/app", BaseBranch: "main", Status: "active"},
	}}
	return NewSyncService(reg, fake)
}

func TestSyncPicksTheActionFromTheStrategyAndTheDivergence(t *testing.T) {
	cases := []struct {
		strategy      string
		ahead, behind int
		want          string
	}{
		{"", 0, 2, domain.SyncActionFastForward},
		{"", 1, 2, domain.SyncActionMerge},
		{domain.SyncStrategyRebase, 1, 2, domain.SyncActionRebase},
		{domain.SyncStrategyFFOnly, 1, 2, domain.SyncActionSkipped},
		{"", 3, 0, domain.SyncActionUpToDate},
	}
	for _, tc := range cases {
		fake := &syncFake{state: domain.SyncWorktreeState{Branch: "feature/ws"}, hasRef: true, ahead: tc.ahead, behind: tc.behind}
		res, err := syncService(t, fake).Run(domain.SyncInput{Name: "ws", Strategy: tc.strategy})
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Repos[0].Action; got != tc.want {
			t.Errorf("strategy %q ahead %d behind %d: action %s, want %s", tc.strategy, tc.ahead, tc.behind, got, tc.want)
		}
	}
}

func TestSyncDryRunNeverUpdatesAndSkipsAreReasoned(t *testing.T) {
	fake := &syncFake{state: domain.SyncWorktreeState{Branch: "feature/ws"}, hasRef: true, behind: 1}
	res, err := syncService(t, fake).Run(domain.SyncInput{Name: "ws", DryRun: true})
	if err != nil || len(fake.updates) != 0 || res.Repos[0].Applied || res.ExitCode() != 0 {
		t.Fatalf("dry run: %+v %v updates=%v", res, err, fake.updates)
	}

	for name, state := range map[string]domain.SyncWorktreeState{
		"detached": {Detached: true}, "merge": {Branch: "b", Operation: "merge"},
	} {
		res, _ := syncService(t, &syncFake{state: state, hasRef: true, behind: 1}).Run(domain.SyncInput{Name: "ws"})
		if r := res.Repos[0]; r.Action != domain.SyncActionSkipped || r.Reason == "" || res.ExitCode() != 3 {
			t.Errorf("%s: %+v exit %d", name, r, res.ExitCode())
		}
	}

	res, _ = syncService(t, &syncFake{state: domain.SyncWorktreeState{Branch: "b"}, fetchErr: domain.ErrOriginBaseMissing}).Run(domain.SyncInput{Name: "ws"})
	if r := res.Repos[0]; r.Action != domain.SyncActionSkipped || !strings.Contains(r.Reason, "origin has no branch") {
		t.Errorf("missing base on origin: %+v", r)
	}
}

func TestSyncRejectsAnUnknownStrategyOrRepo(t *testing.T) {
	svc := syncService(t, &syncFake{})
	if _, err := svc.Run(domain.SyncInput{Name: "ws", Strategy: "squash"}); err == nil {
		t.Error("unknown strategy must be an input error")
	}
	if _, err := svc.Run(domain.SyncInput{Name: "ws", Repo: "nope"}); err == nil {
		t.Error("unknown repo must be an input error")
	}
}

func TestSyncFetchFailureHintIsAboutSyncNotCreate(t *testing.T) {
	fetchErr := domain.NewFetchError("app", "origin", "https://u:tok@example.com/app.git", "fatal: unable to access", nil)
	fake := &syncFake{state: domain.SyncWorktreeState{Branch: "feature/ws"}, fetchErr: fetchErr}
	res, err := syncService(t, fake).Run(domain.SyncInput{Name: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	repo := res.Repos[0]
	if repo.Action != domain.SyncActionFailed {
		t.Fatalf("action = %s, want failed", repo.Action)
	}
	for _, want := range []string{"fetch failed", "unable to access", "was not synced", "--offline"} {
		if !strings.Contains(repo.Reason, want) {
			t.Errorf("reason %q must contain %q", repo.Reason, want)
		}
	}
	for _, bad := range []string{"Nothing was created", "stale ref", "tok@"} {
		if strings.Contains(repo.Reason, bad) {
			t.Errorf("reason %q must not contain %q", repo.Reason, bad)
		}
	}
}
