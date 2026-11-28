package mcp

import (
	"errors"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeDoctorRunner struct {
	report  domain.DoctorReport
	err     error
	applied []domain.DoctorFix
	options []domain.DoctorOptions
}

func (f *fakeDoctorRunner) DiagnoseWith(opts domain.DoctorOptions) (domain.DoctorReport, error) {
	f.options = append(f.options, opts)
	return f.Diagnose()
}

func (f *fakeDoctorRunner) Diagnose() (domain.DoctorReport, error) {
	r := f.report
	r.Schema = domain.DoctorSchema
	return r, f.err
}

func (f *fakeDoctorRunner) ApplyFixes(fixes []domain.DoctorFix) []domain.DoctorFixResult {
	f.applied = append(f.applied, fixes...)
	out := make([]domain.DoctorFixResult, 0, len(fixes))
	for _, fix := range fixes {
		out = append(out, domain.DoctorFixResult{Action: fix.Action, Subject: fix.Subject, Status: "applied"})
	}
	return out
}

func doctorWithFixes() *fakeDoctorRunner {
	return &fakeDoctorRunner{report: domain.DoctorReport{
		OK:     true,
		Checks: []domain.DoctorCheck{},
		Fixes:  []domain.DoctorFix{{Action: domain.DoctorFixRemoveEntry, Subject: "ws", Description: "remove registry entry 'ws'"}},
	}}
}

func TestDoctor_ReadOnlyByDefault(t *testing.T) {
	fake := doctorWithFixes()
	out, _ := callJSON(t, makeDoctorHandler(MCPServices{Doctor: fake}), map[string]any{})
	if out["schema"] != domain.DoctorSchema || len(fake.applied) != 0 {
		t.Fatalf("read-only doctor must return the report and apply nothing: %v applied=%v", out, fake.applied)
	}
}

func TestDoctor_FixNeedsConfirmation(t *testing.T) {
	fake := doctorWithFixes()
	h := makeDoctorHandler(MCPServices{Doctor: fake})

	out, _ := callJSON(t, h, map[string]any{"fix": true})
	if out["needs_user_input"] != true || out["fixed"] != false || len(fake.applied) != 0 {
		t.Fatalf("fix without confirm must ask and apply nothing: %v applied=%v", out, fake.applied)
	}

	out, _ = callJSON(t, h, map[string]any{"fix": true, "confirm": true})
	if len(fake.applied) != 1 || out["applied"] == nil {
		t.Fatalf("fix with confirm must apply the listed fixes: %v applied=%v", out, fake.applied)
	}
}

func TestDoctor_FixWithNothingToFixDoesNotAsk(t *testing.T) {
	fake := &fakeDoctorRunner{report: domain.DoctorReport{OK: true, Checks: []domain.DoctorCheck{}, Fixes: []domain.DoctorFix{}}}
	out, _ := callJSON(t, makeDoctorHandler(MCPServices{Doctor: fake}), map[string]any{"fix": true})
	if out["needs_user_input"] != nil || len(fake.applied) != 0 {
		t.Fatalf("nothing to fix must not ask: %v", out)
	}
}

func TestDoctor_DiagnoseErrorIsToolError(t *testing.T) {
	_, res := callJSON(t, makeDoctorHandler(MCPServices{Doctor: &fakeDoctorRunner{err: errors.New("registry unreadable")}}), map[string]any{})
	if !res.IsError {
		t.Fatal("a diagnose failure must be a tool error")
	}
}

func TestDoctor_BaseAndPruneWorktreesAreForwarded(t *testing.T) {
	fake := doctorWithFixes()
	callJSON(t, makeDoctorHandler(MCPServices{Doctor: fake}), map[string]any{"base": " develop ", "prune_worktrees": true})
	if len(fake.options) != 1 || fake.options[0].Base != "develop" || !fake.options[0].PruneWorktrees {
		t.Fatalf("options = %+v", fake.options)
	}
}
