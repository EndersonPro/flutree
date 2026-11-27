package mcp

import (
	"errors"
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
	_, res := callJSON(t, makePruneHandler(MCPServices{Prune: &fakePruneRunner{}}), map[string]any{"stale_days": 0})
	if !res.IsError {
		t.Fatal("stale_days 0 must be a tool error")
	}
	_, res = callJSON(t, makePruneHandler(MCPServices{Prune: &fakePruneRunner{err: errors.New("registry unreadable")}}), map[string]any{})
	if !res.IsError {
		t.Fatal("a prune failure must be a tool error")
	}
}
