package mcp

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakePruneRunner struct {
	report domain.PruneReport
	err    error
	inputs []domain.PruneInput
}

func (f *fakePruneRunner) Run(input domain.PruneInput) (domain.PruneReport, error) {
	f.inputs = append(f.inputs, input)
	r := f.report
	r.Schema = domain.PruneSchema
	r.DryRun = !input.Apply
	return r, f.err
}

func pruneWithCandidates() *fakePruneRunner {
	return &fakePruneRunner{report: domain.PruneReport{Candidates: []domain.PruneCandidate{
		{Name: "safe-one", Safe: true, Reasons: []string{"merged"}},
		{Name: "dirty-one", Reasons: []string{"stale"}, WouldLose: &domain.PruneLoss{UncommittedFiles: 2}},
	}}}
}

func TestPrune_ReportIsReadOnlyByDefault(t *testing.T) {
	fake := pruneWithCandidates()
	out, _ := callJSON(t, makePruneHandler(MCPServices{Prune: fake}), map[string]any{})
	if out["schema"] != domain.PruneSchema || out["dry_run"] != true || len(fake.inputs) != 1 || fake.inputs[0].Apply {
		t.Fatalf("a plain prune must only report: %v inputs=%v", out, fake.inputs)
	}
}

func TestPrune_ApplyNeedsConfirmationAndOnlyRemovesWhatWasShown(t *testing.T) {
	fake := pruneWithCandidates()
	h := makePruneHandler(MCPServices{Prune: fake})

	out, _ := callJSON(t, h, map[string]any{"apply": true})
	if out["needs_user_input"] != true || out["pruned"] != false {
		t.Fatalf("apply without confirm must ask: %v", out)
	}
	for _, in := range fake.inputs {
		if in.Apply {
			t.Fatalf("nothing may be applied before confirmation: %v", fake.inputs)
		}
	}

	callJSON(t, h, map[string]any{"apply": true, "confirm": true})
	last := fake.inputs[len(fake.inputs)-1]
	if !last.Apply || len(last.Only) != 1 || last.Only[0] != "safe-one" {
		t.Fatalf("a confirmed apply removes only the eligible candidates: %+v", last)
	}
}

func TestPrune_SelectIsForwardedAndNothingToRemoveDoesNotAsk(t *testing.T) {
	fake := pruneWithCandidates()
	callJSON(t, makePruneHandler(MCPServices{Prune: fake}), map[string]any{"select": []any{"dirty-one"}, "stale_days": 5})
	if in := fake.inputs[0]; len(in.Select) != 1 || in.Select[0] != "dirty-one" || in.StaleDays != 5 {
		t.Fatalf("input = %+v", in)
	}

	empty := &fakePruneRunner{}
	out, _ := callJSON(t, makePruneHandler(MCPServices{Prune: empty}), map[string]any{"apply": true})
	if out["needs_user_input"] != nil {
		t.Fatalf("nothing to remove must not ask: %v", out)
	}
}

func TestPrune_BadStaleDaysAndServiceErrorAreToolErrors(t *testing.T) {
	_, res := callJSON(t, makePruneHandler(MCPServices{Prune: &fakePruneRunner{}}), map[string]any{"stale_days": -1})
	if !res.IsError {
		t.Fatal("a negative stale_days must be a tool error")
	}
	_, res = callJSON(t, makePruneHandler(MCPServices{Prune: &fakePruneRunner{err: errors.New("registry unreadable")}}), map[string]any{})
	if !res.IsError {
		t.Fatal("a prune failure must be a tool error")
	}
}

func TestPrune_StaleDaysZeroAllBaseAndUnregisteredAreForwarded(t *testing.T) {
	fake := pruneWithCandidates()
	_, res := callJSON(t, makePruneHandler(MCPServices{Prune: fake}), map[string]any{
		"stale_days": 0, "all": true, "include_unregistered": true, "base": " develop ",
	})
	if res.IsError {
		t.Fatal("stale_days 0 means everything is stale and must be accepted")
	}
	in := fake.inputs[0]
	if !in.StaleDaysSet || in.StaleDays != 0 || !in.All || !in.IncludeUnregistered || in.Base != "develop" {
		t.Fatalf("input = %+v", in)
	}
}

func TestPrune_ApplyListsUnregisteredFoldersAndOnlyRemovesWhatWasShown(t *testing.T) {
	fake := pruneWithCandidates()
	fake.report.Unregistered = []domain.UnregisteredEntry{
		{Name: "legacy/packages/pkg", Kind: domain.UnregisteredDeadGit, Removable: true, Selected: true, Warning: "cannot verify unpushed work: branch b not found locally or on origin"},
		{Name: "other", Kind: domain.UnregisteredForeignGit, Removable: false},
	}
	h := makePruneHandler(MCPServices{Prune: fake})

	out, _ := callJSON(t, h, map[string]any{"apply": true, "include_unregistered": true})
	if out["needs_user_input"] != true {
		t.Fatalf("apply must ask: %v", out)
	}
	if msg := fmt.Sprint(out["questions"]); !strings.Contains(msg, "legacy/packages/pkg") || !strings.Contains(msg, "cannot verify unpushed work") {
		t.Errorf("the confirmation must show the unregistered folder and its warning: %v", out)
	}
	callJSON(t, h, map[string]any{"apply": true, "include_unregistered": true, "confirm": true})
	last := fake.inputs[len(fake.inputs)-1]
	if len(last.Only) != 2 || last.Only[0] != "safe-one" || last.Only[1] != "legacy/packages/pkg" {
		t.Fatalf("only the eligible candidates and folders may be removed: %+v", last)
	}
}

func TestPrune_FailedRemovalCarriesTheManualFix(t *testing.T) {
	fix := []string{"git -C /repo worktree remove --force --force /wt/a", "git -C /repo worktree prune", "flutree prune --yes"}
	fake := &fakePruneRunner{report: domain.PruneReport{
		Candidates: []domain.PruneCandidate{{Name: "a", Safe: true, Reasons: []string{"missing"}}},
		Removed: []domain.PruneRemoval{{Name: "a", Status: domain.PruneFailed, Message: "git metadata was NOT removed", GitMetadata: []domain.PruneMetadataResult{
			{Name: "a", Path: "/wt/a", Status: "failed", Message: "locked", ManualFix: fix},
		}}},
	}}
	out, _ := callJSON(t, makePruneHandler(MCPServices{Prune: fake}), map[string]any{"apply": true, "confirm": true})
	removed, _ := out["removed"].([]any)
	if len(removed) != 1 {
		t.Fatalf("removed = %v", out["removed"])
	}
	entry := removed[0].(map[string]any)
	meta := entry["git_metadata"].([]any)[0].(map[string]any)
	got, _ := meta["manual_fix"].([]any)
	if entry["status"] != "failed" || len(got) != 3 || got[2] != "flutree prune --yes" {
		t.Fatalf("the MCP result must carry status failed and manual_fix: %v", entry)
	}
}

func TestPrune_DescriptionAndInstructionsTellTheAgentToGiveTheManualFix(t *testing.T) {
	desc := buildPruneTool().Description
	for _, want := range []string{"manual_fix", "never retry blindly"} {
		if !strings.Contains(desc, want) {
			t.Errorf("prune description must mention %q", want)
		}
	}
	if !strings.Contains(serverInstructions, "manual_fix") {
		t.Error("the instructions must mention manual_fix")
	}
}
