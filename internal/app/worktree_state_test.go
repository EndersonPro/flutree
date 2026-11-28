package app

import (
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestRollupStatesTakesTheWorstStatusAndItsReason(t *testing.T) {
	cases := []struct {
		name   string
		states []worktreeState
		want   worktreeState
	}{
		{"all active", []worktreeState{{Status: "active"}, {Status: "active"}}, worktreeState{Status: "active"}},
		{"missing beats active", []worktreeState{{Status: "active"}, {Status: "missing"}}, worktreeState{Status: "missing"}},
		{"broken beats missing", []worktreeState{{Status: "missing"}, {Status: "broken", Reason: domain.ReasonGitdirMissing}}, worktreeState{Status: "broken", Reason: domain.ReasonGitdirMissing}},
		{"root wins ties", []worktreeState{{Status: "broken", Reason: domain.ReasonGitdirMissing}, {Status: "broken", Reason: domain.ReasonSourceRepoMissing}}, worktreeState{Status: "broken", Reason: domain.ReasonGitdirMissing}},
	}
	for _, tc := range cases {
		if got := rollupStates(tc.states); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestLocalBaseWarningWording(t *testing.T) {
	if got, want := localBaseWarning("develop", 270, "origin/develop"), "local develop is 270 commits behind origin/develop; ahead/behind is measured against origin/develop"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := localBaseWarning("main", 1, "origin/main"); got != "local main is 1 commit behind origin/main; ahead/behind is measured against origin/main" {
		t.Errorf("singular form: %q", got)
	}
}

func TestValidateReportsMissingWithoutProbingGit(t *testing.T) {
	v := newWorktreeValidator(&fakeGit{})
	got := v.Validate(domain.RegistryRecord{Name: "ws", Path: "/definitely/not/here", RepoRoot: "/src", Status: "active"})
	if got.Status != domain.StatusMissing || got.Reason != "" {
		t.Errorf("got %+v", got)
	}
	if done := v.Validate(domain.RegistryRecord{Name: "ws", Path: "/x", Status: "completed"}); done.Status != domain.StatusCompleted {
		t.Errorf("completed stays completed: %+v", done)
	}
}
