package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeSyncRunner struct {
	inputs []domain.SyncInput
	result domain.SyncResult
	err    error
}

func (f *fakeSyncRunner) Run(in domain.SyncInput) (domain.SyncResult, error) {
	f.inputs = append(f.inputs, in)
	r := f.result
	r.DryRun = in.DryRun
	return r, f.err
}

func syncPlan() domain.SyncResult {
	return domain.SyncResult{
		Schema: domain.SyncSchema, Workspace: "ws", Strategy: domain.SyncStrategyMerge,
		Repos:   []domain.SyncRepo{{Repo: "core", Action: domain.SyncActionFastForward, Base: "main", Behind: 2}},
		Summary: domain.SyncSummary{Repos: 1, Updated: 1},
	}
}

func TestSyncWorkspaceAsksBeforeApplyingAndPassesTheArguments(t *testing.T) {
	fake := &fakeSyncRunner{result: syncPlan()}
	h := makeSyncWorkspaceHandler(MCPServices{Sync: fake})

	out, isErr := callTool(t, h, map[string]any{"name": "ws", "strategy": "rebase", "repo": "core", "offline": true})
	if isErr || out["needs_user_input"] != true || out["applied"] != false {
		t.Fatalf("without confirm nothing is applied: %v", out)
	}
	for _, in := range fake.inputs {
		if !in.DryRun {
			t.Fatalf("only the plan may run before the confirmation: %+v", fake.inputs)
		}
	}
	if in := fake.inputs[0]; in.Name != "ws" || in.Strategy != "rebase" || in.Repo != "core" || !in.Offline {
		t.Errorf("input = %+v", in)
	}

	fake.inputs = nil
	done, _ := callTool(t, h, map[string]any{"name": "ws", "confirm": true})
	if done["schema"] != domain.SyncSchema || done["dry_run"] != false || fake.inputs[len(fake.inputs)-1].DryRun {
		t.Fatalf("confirm=true must apply: %v %+v", done, fake.inputs)
	}
}

func TestSyncWorkspaceDryRunAndNothingToDoNeedNoConfirmation(t *testing.T) {
	fake := &fakeSyncRunner{result: syncPlan()}
	h := makeSyncWorkspaceHandler(MCPServices{Sync: fake})
	out, _ := callTool(t, h, map[string]any{"name": "ws", "dry_run": true})
	if out["dry_run"] != true || out["needs_user_input"] != nil {
		t.Fatalf("dry_run returns the plan without asking: %v", out)
	}

	idle := syncPlan()
	idle.Summary = domain.SyncSummary{Repos: 1, UpToDate: 1}
	h = makeSyncWorkspaceHandler(MCPServices{Sync: &fakeSyncRunner{result: idle}})
	out, _ = callTool(t, h, map[string]any{"name": "ws"})
	if out["needs_user_input"] != nil || out["schema"] != domain.SyncSchema {
		t.Fatalf("nothing to change is not worth a confirmation: %v", out)
	}
}

func TestSyncWorkspaceErrorsAndDescription(t *testing.T) {
	h := makeSyncWorkspaceHandler(MCPServices{Sync: &fakeSyncRunner{err: errors.New("boom")}})
	if _, isErr := callTool(t, h, map[string]any{"name": "ws"}); !isErr {
		t.Error("a service error must be a tool error")
	}
	if _, isErr := callTool(t, h, map[string]any{}); !isErr {
		t.Error("a missing name must be a tool error")
	}
	if _, isErr := callTool(t, makeSyncWorkspaceHandler(MCPServices{}), map[string]any{"name": "ws"}); !isErr {
		t.Error("a server without the sync service answers with an error")
	}
	desc := buildSyncWorkspaceTool().Description
	for _, want := range []string{"dry_run=true", "confirm=true", "NEVER moved", "skipped", "conflict", "flutree.sync/v1", "rebase", "ff-only", "link_remote"} {
		if !strings.Contains(desc, want) {
			t.Errorf("sync_workspace description lacks %q", want)
		}
	}
}
