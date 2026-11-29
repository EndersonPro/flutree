package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeRemoveRepoRunner struct {
	plan   domain.RemoveRepoResult
	result domain.RemoveRepoResult
	err    error
	runs   []domain.RemoveRepoInput
}

func (f *fakeRemoveRepoRunner) Run(in domain.RemoveRepoInput) (domain.RemoveRepoResult, error) {
	f.runs = append(f.runs, in)
	if f.err != nil {
		return domain.RemoveRepoResult{}, f.err
	}
	if in.DryRun {
		return f.plan, nil
	}
	return f.result, nil
}

func removePlanFixture() domain.RemoveRepoResult {
	return domain.RemoveRepoResult{
		Schema: domain.RemoveRepoSchema, WorkspaceName: "ws", Repo: "core", Name: "ws__pkg__core", Path: "/w/ws/packages/core",
		Branch: "feature/ws", Packages: []string{"core_pkg"}, DryRun: true, BranchKept: true,
		BranchCommand: "git branch -d feature/ws", BranchRepo: "/src/core",
	}
}

func (f *fakeRemoveRepoRunner) applied() int {
	n := 0
	for _, in := range f.runs {
		if !in.DryRun {
			n++
		}
	}
	return n
}

func TestRemoveRepoToolIsListedDestructiveAndGated(t *testing.T) {
	tool := buildRemoveRepoTool()
	if tool.Name != "remove_repo" {
		t.Fatalf("name = %q", tool.Name)
	}
	for _, arg := range []string{"name", "repo", "force", "dry_run", "relink", "confirm"} {
		if _, ok := tool.InputSchema.Properties[arg]; !ok {
			t.Errorf("remove_repo has no %q argument", arg)
		}
	}
	if tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
		t.Error("remove_repo must be annotated destructive")
	}
	for _, want := range []string{"dry_run", "confirm", "force", "relink", "branch_command", "at_risk", "agent_dir", "complete_worktree", "ask the user"} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("the description must explain %q", want)
		}
	}
}

func TestRemoveRepoDryRunChangesNothingAndNeedsNoConfirmation(t *testing.T) {
	fake := &fakeRemoveRepoRunner{plan: removePlanFixture()}
	out, _ := callJSON(t, makeRemoveRepoHandler(MCPServices{RemoveRepo: fake}), map[string]any{"name": "ws", "repo": "core", "dry_run": true})
	if out["dry_run"] != true || out["removed"] == true || fake.applied() != 0 {
		t.Errorf("out=%v runs=%+v", out, fake.runs)
	}
}

func TestRemoveRepoWithoutConfirmationAsksAndRemovesNothing(t *testing.T) {
	fake := &fakeRemoveRepoRunner{plan: removePlanFixture(), result: domain.RemoveRepoResult{Removed: true}}
	h := makeRemoveRepoHandler(MCPServices{RemoveRepo: fake})
	out, res := callJSON(t, h, map[string]any{"name": "ws", "repo": "core"})
	if res.IsError || out["needs_user_input"] != true || fake.applied() != 0 {
		t.Fatalf("out=%v applied=%d", out, fake.applied())
	}
	if instruction, _ := out["instruction"].(string); !strings.Contains(instruction, "confirm=true") {
		t.Errorf("instruction = %q", instruction)
	}
	if plan, _ := out["plan"].(map[string]any); plan["path"] != "/w/ws/packages/core" {
		t.Errorf("the pending result carries the plan: %v", out["plan"])
	}
}

func TestRemoveRepoWithConfirmPassesTheArgumentsAndRelinkDefaultsToTrue(t *testing.T) {
	fake := &fakeRemoveRepoRunner{plan: removePlanFixture(), result: domain.RemoveRepoResult{Schema: domain.RemoveRepoSchema, Removed: true}}
	h := makeRemoveRepoHandler(MCPServices{RemoveRepo: fake})
	out, res := callJSON(t, h, map[string]any{"name": "ws", "repo": "core", "confirm": true})
	if res.IsError || out["removed"] != true || fake.applied() != 1 {
		t.Fatalf("out=%v runs=%+v", out, fake.runs)
	}
	last := fake.runs[len(fake.runs)-1]
	if last.WorkspaceName != "ws" || last.Repo != "core" || last.NoRelink || last.Force || last.DryRun || !last.Yes {
		t.Errorf("input = %+v", last)
	}

	fake = &fakeRemoveRepoRunner{plan: removePlanFixture(), result: domain.RemoveRepoResult{Removed: true}}
	h = makeRemoveRepoHandler(MCPServices{RemoveRepo: fake})
	callJSON(t, h, map[string]any{"name": "ws", "repo": "core", "confirm": true, "relink": false, "force": true})
	if last := fake.runs[len(fake.runs)-1]; !last.NoRelink || !last.Force {
		t.Errorf("relink=false and force=true must reach the service: %+v", last)
	}
}

func TestRemoveRepoRefusesAtRiskWorkWithoutForceBeforeAsking(t *testing.T) {
	plan := removePlanFixture()
	plan.RequiresForce = true
	plan.AtRisk = []domain.WorktreeAtRisk{{Name: "ws__pkg__core", DirtyFiles: []string{"a.dart"}, DirtyCount: 1}}
	fake := &fakeRemoveRepoRunner{plan: plan}
	res, err := makeRemoveRepoHandler(MCPServices{RemoveRepo: fake})(context.Background(), makeRequest(map[string]any{"name": "ws", "repo": "core", "confirm": true}))
	if err != nil || !res.IsError || fake.applied() != 0 {
		t.Fatalf("res=%+v err=%v applied=%d", res, err, fake.applied())
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(extractTextContent(t, res.Content)), &body); err != nil {
		t.Fatal(err)
	}
	details, _ := body["details"].(map[string]any)
	if body["category"] != "precondition" || details["at_risk"] == nil {
		t.Errorf("the refusal carries details.at_risk: %v", body)
	}
}

func TestRemoveRepoPartialResultIsAnErrorResultWithTheReport(t *testing.T) {
	fake := &fakeRemoveRepoRunner{plan: removePlanFixture(), result: domain.RemoveRepoResult{
		Removed: true, Partial: true, Errors: []domain.RemoveRepoStepError{{Step: "link", Message: "origin unreachable"}},
	}}
	res, err := makeRemoveRepoHandler(MCPServices{RemoveRepo: fake})(context.Background(), makeRequest(map[string]any{"name": "ws", "repo": "core", "confirm": true}))
	if err != nil || !res.IsError {
		t.Fatalf("a partial removal is an error result: %+v %v", res, err)
	}
	if text := extractTextContent(t, res.Content); !strings.Contains(text, `"partial":true`) || !strings.Contains(text, "origin unreachable") {
		t.Errorf("the body is the report: %s", text)
	}
}

func TestRemoveRepoServiceErrorsAndMissingServiceAreToolErrors(t *testing.T) {
	res, _ := makeRemoveRepoHandler(MCPServices{RemoveRepo: &fakeRemoveRepoRunner{err: errors.New("boom")}})(context.Background(), makeRequest(map[string]any{"name": "ws", "repo": "core"}))
	if !res.IsError {
		t.Error("a service error is a tool error")
	}
	res, _ = makeRemoveRepoHandler(MCPServices{})(context.Background(), makeRequest(map[string]any{"name": "ws", "repo": "core"}))
	if !res.IsError || !strings.Contains(extractTextContent(t, res.Content), "not available") {
		t.Errorf("without a service the tool says so: %+v", res)
	}
}

type capturingAddRepoRunner struct {
	result domain.AddRepoResult
	last   domain.AddRepoInput
}

func (f *capturingAddRepoRunner) Run(in domain.AddRepoInput) (domain.AddRepoResult, error) {
	f.last = in
	return f.result, nil
}

func TestAddRepoPartialRefreshIsAnErrorResultWithTheReport(t *testing.T) {
	fake := &capturingAddRepoRunner{result: domain.AddRepoResult{
		WorkspaceName: "ws", AddedRepos: []string{"core"},
		LinkRefresh: &domain.LinkRefresh{Repos: []domain.LinkRefreshRepo{}, Error: "origin unreachable"},
	}}
	res, err := makeAddRepoHandler(MCPServices{AddRepo: fake})(context.Background(), makeRequest(map[string]any{"workspace_name": "ws", "repos": []string{"core"}, "relink": false}))
	if err != nil || !res.IsError {
		t.Fatalf("a failed refresh is an error result: %+v %v", res, err)
	}
	if text := extractTextContent(t, res.Content); !strings.Contains(text, "added_repos") || !strings.Contains(text, "origin unreachable") {
		t.Errorf("the body keeps the add and carries link_refresh.error: %s", text)
	}
	if !fake.last.NoRelink {
		t.Error("relink=false must reach the service as NoRelink")
	}
}
