package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestPushRefusesTheBaseBranchWithoutARecordedBase(t *testing.T) {
	run := func(t *testing.T, git pushSeamGit, branch string) error {
		git.branch = branch
		recs := pushSeamRecords(t, "") // no base_branch recorded
		_, err := NewPushService(pushSeamRegistry{records: recs}, git, nil).Run(domain.PushInput{Name: "ws", DryRun: true, Offline: true})
		return err
	}
	refused := func(t *testing.T, err error, branch string) {
		t.Helper()
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Category != domain.CategoryPrecondition || !strings.Contains(appErr.Message, "Refusing to push the base branch '"+branch+"'") {
			t.Fatalf("want a base branch refusal for %q, got %v", branch, err)
		}
	}

	t.Run("inferred from origin HEAD", func(t *testing.T) {
		refused(t, run(t, pushSeamGit{originDefault: "main"}, "main"), "main")
	})
	t.Run("ambiguous: refuses any candidate", func(t *testing.T) {
		refused(t, run(t, pushSeamGit{ties: []string{"develop", "main"}}, "main"), "main")
	})
	t.Run("a work branch is not refused when the base cannot be inferred", func(t *testing.T) {
		if err := run(t, pushSeamGit{}, "feature/x"); !errors.Is(err, errPlanWentOn) {
			t.Fatalf("a work branch must reach the plan, got %v", err)
		}
	})
	t.Run("a work branch is not refused when the inferred base differs", func(t *testing.T) {
		if err := run(t, pushSeamGit{originDefault: "main"}, "feature/x"); !errors.Is(err, errPlanWentOn) {
			t.Fatalf("a work branch must reach the plan, got %v", err)
		}
	})
}
