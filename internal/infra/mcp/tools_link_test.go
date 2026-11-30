package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeLinkRemoteRunner struct {
	plan     domain.LinkRemoteResult
	linked   domain.LinkRemoteResult
	unlinked domain.UnlinkRemoteResult
	check    domain.CheckUnlinkedResult
	err      error

	runs     []domain.LinkRemoteInput
	unlinks  []domain.UnlinkRemoteInput
	checks   []string
	applied  int
	unlinkOK int
}

func (f *fakeLinkRemoteRunner) Run(input domain.LinkRemoteInput) (domain.LinkRemoteResult, error) {
	f.runs = append(f.runs, input)
	if f.err != nil {
		return domain.LinkRemoteResult{}, f.err
	}
	if input.DryRun {
		r := f.plan
		r.Schema, r.DryRun = domain.LinkRemoteSchema, true
		return r, nil
	}
	f.applied++
	r := f.linked
	r.Schema, r.Applied = domain.LinkRemoteSchema, true
	return r, nil
}

func (f *fakeLinkRemoteRunner) Unlink(input domain.UnlinkRemoteInput) (domain.UnlinkRemoteResult, error) {
	f.unlinks = append(f.unlinks, input)
	if f.err != nil {
		return domain.UnlinkRemoteResult{}, f.err
	}
	f.unlinkOK++
	r := f.unlinked
	r.Schema, r.Unlinked = domain.UnlinkRemoteSchema, true
	return r, nil
}

func (f *fakeLinkRemoteRunner) CheckUnlinked(path string) (domain.CheckUnlinkedResult, error) {
	f.checks = append(f.checks, path)
	r := f.check
	r.Schema = domain.CheckUnlinkedSchema
	return r, f.err
}

func linkPlanFixture() domain.LinkRemoteResult {
	return domain.LinkRemoteResult{
		Workspace: "ws",
		Repos:     []domain.LinkRemoteRepo{{Repo: "app", Pubspec: "/w/app/pubspec.yaml", Entries: []domain.LinkRemoteEntry{{Package: "core"}}}},
		Conflicts: []domain.LinkRemoteConflict{},
		Unpushed:  []string{},
	}
}

func TestLinkRemoteDryRunWritesNothingAndNeedsNoConfirmation(t *testing.T) {
	fake := &fakeLinkRemoteRunner{plan: linkPlanFixture()}
	out, _ := callJSON(t, makeLinkRemoteHandler(MCPServices{LinkRemote: fake}), map[string]any{"name": "ws", "dry_run": true})
	if out["schema"] != domain.LinkRemoteSchema || out["dry_run"] != true || out["applied"] != false {
		t.Fatalf("result = %v", out)
	}
	if fake.applied != 0 || len(fake.runs) != 1 || !fake.runs[0].DryRun {
		t.Fatalf("dry_run must only plan: %+v", fake.runs)
	}
}

func TestLinkRemoteNeedsConfirmationAndShowsThePlan(t *testing.T) {
	fake := &fakeLinkRemoteRunner{plan: linkPlanFixture()}
	h := makeLinkRemoteHandler(MCPServices{LinkRemote: fake})

	out, _ := callJSON(t, h, map[string]any{"name": "ws"})
	if out["needs_user_input"] != true || out["status"] != "confirmation_required" || out["applied"] != false {
		t.Fatalf("without confirm nothing is written: %v", out)
	}
	if plan, _ := out["plan"].(map[string]any); plan["workspace"] != "ws" {
		t.Errorf("the pending result carries the plan for the agent to show: %v", out["plan"])
	}
	if fake.applied != 0 {
		t.Fatal("nothing may be written without confirm=true")
	}

	done, _ := callJSON(t, h, map[string]any{"name": "ws", "confirm": true, "on_conflict": "keep", "on_unpushed": "continue", "via_hub": true, "hub": "hub_pkg"})
	if done["applied"] != true || fake.applied != 1 {
		t.Fatalf("confirmed link must run: %v", done)
	}
	last := fake.runs[len(fake.runs)-1]
	if last.DryRun || last.OnConflict != "keep" || last.OnUnpushed != "continue" || !last.ViaHub || last.Hub != "hub_pkg" || !last.NonInteractive || last.Name != "ws" {
		t.Errorf("input = %+v", last)
	}
}

func TestLinkRemoteAsksForConflictsAndUnpushedBranchesInsteadOfGuessing(t *testing.T) {
	plan := linkPlanFixture()
	plan.Conflicts = []domain.LinkRemoteConflict{{Repo: "app", Package: "core"}}
	plan.Unpushed = []string{"core"}
	fake := &fakeLinkRemoteRunner{plan: plan}
	h := makeLinkRemoteHandler(MCPServices{LinkRemote: fake})

	out, _ := callJSON(t, h, map[string]any{"name": "ws", "confirm": true})
	if out["needs_user_input"] != true || out["status"] != "decision_required" || fake.applied != 0 {
		t.Fatalf("undecided choices must stop even with confirm=true: %v", out)
	}
	fields := map[string][]any{}
	for _, q := range out["questions"].([]any) {
		question := q.(map[string]any)
		fields[question["field"].(string)] = question["options"].([]any)
	}
	if len(fields["on_conflict"]) != 3 || len(fields["on_unpushed"]) != 2 {
		t.Fatalf("questions = %v", out["questions"])
	}

	// Answered conflict, still undecided on the unpushed branch.
	partial, _ := callJSON(t, h, map[string]any{"name": "ws", "confirm": true, "on_conflict": "take-over"})
	if len(partial["questions"].([]any)) != 1 || fake.applied != 0 {
		t.Fatalf("only the unanswered question is asked: %v", partial)
	}
	done, _ := callJSON(t, h, map[string]any{"name": "ws", "confirm": true, "on_conflict": "take-over", "on_unpushed": "abort"})
	if done["applied"] != true {
		t.Fatalf("with every answer it applies (the service enforces abort): %v", done)
	}
}

func TestLinkRemoteNothingToLinkIsNotAQuestion(t *testing.T) {
	fake := &fakeLinkRemoteRunner{plan: domain.LinkRemoteResult{Workspace: "ws", Warnings: []string{"no packages"}}}
	out, _ := callJSON(t, makeLinkRemoteHandler(MCPServices{LinkRemote: fake}), map[string]any{"name": "ws"})
	if out["needs_user_input"] != nil || out["applied"] != false || fake.applied != 0 {
		t.Fatalf("result = %v", out)
	}
}

func TestLinkRemoteRequiresNameAndMapsErrors(t *testing.T) {
	h := makeLinkRemoteHandler(MCPServices{LinkRemote: &fakeLinkRemoteRunner{}})
	if _, res := callJSON(t, h, map[string]any{}); !res.IsError {
		t.Fatal("missing name must be a tool error")
	}
	failing := makeLinkRemoteHandler(MCPServices{LinkRemote: &fakeLinkRemoteRunner{err: domain.NewFetchError("app", "origin", "x", "boom", nil)}})
	_, res := callJSON(t, failing, map[string]any{"name": "ws", "confirm": true})
	if !res.IsError || !strings.Contains(extractTextContent(t, res.Content), "fetch failed") {
		t.Fatalf("a typed fetch error must reach the agent: %+v", res)
	}
}

func TestUnlinkRemoteNeedsConfirmationAndPassesPins(t *testing.T) {
	fake := &fakeLinkRemoteRunner{}
	h := makeUnlinkRemoteHandler(MCPServices{LinkRemote: fake})

	out, _ := callJSON(t, h, map[string]any{"name": "ws", "pin": map[string]any{"core": "v1.2.3"}})
	if out["needs_user_input"] != true || out["unlinked"] != false || fake.unlinkOK != 0 {
		t.Fatalf("without confirm nothing changes: %v", out)
	}
	if prompt := out["questions"].([]any)[0].(map[string]any)["prompt"].(string); !strings.Contains(prompt, "core=v1.2.3") {
		t.Errorf("the question must name the pin: %v", out)
	}
	done, _ := callJSON(t, h, map[string]any{"name": "ws", "confirm": true, "pin": map[string]any{"core": "v1.2.3", "ui": 7}})
	if done["unlinked"] != true || fake.unlinkOK != 1 {
		t.Fatalf("confirmed unlink must run: %v", done)
	}
	if in := fake.unlinks[0]; in.Name != "ws" || len(in.Pin) != 1 || in.Pin["core"] != "v1.2.3" {
		t.Errorf("input = %+v", in)
	}
	if _, res := callJSON(t, h, map[string]any{}); !res.IsError {
		t.Fatal("missing name must be a tool error")
	}
}

func TestCheckUnlinkedIsReadOnlyAndPassesThePath(t *testing.T) {
	fake := &fakeLinkRemoteRunner{check: domain.CheckUnlinkedResult{OK: false, Linked: []domain.LinkedFile{{File: "pubspec.yaml", Workspace: "ws", Line: 3}}}}
	h := makeCheckUnlinkedHandler(MCPServices{LinkRemote: fake})
	out, _ := callJSON(t, h, map[string]any{"path": " /repo "})
	if out["schema"] != domain.CheckUnlinkedSchema || out["ok"] != false || len(fake.checks) != 1 || fake.checks[0] != "/repo" {
		t.Fatalf("result = %v, calls = %v", out, fake.checks)
	}
	if _, res := callJSON(t, makeCheckUnlinkedHandler(MCPServices{LinkRemote: &fakeLinkRemoteRunner{err: errors.New("boom")}}), map[string]any{}); !res.IsError {
		t.Fatal("a service error must be a tool error")
	}
	snip, res := callJSON(t, h, map[string]any{"ci_snippet": "pwsh"})
	if res.IsError || snip["schema"] != domain.CISnippetSchema || snip["kind"] != "pwsh" || !strings.Contains(snip["snippet"].(string), "managed-begin") || len(fake.checks) != 1 {
		t.Fatalf("ci_snippet result = %v, calls = %v", snip, fake.checks)
	}
	if _, bad := callJSON(t, h, map[string]any{"ci_snippet": "bash"}); !bad.IsError {
		t.Fatal("an unknown ci_snippet is an input error")
	}
	tool := buildCheckUnlinkedTool()
	if tool.Annotations.ReadOnlyHint == nil || !*tool.Annotations.ReadOnlyHint {
		t.Error("check_unlinked is read-only")
	}
}

func TestLinkToolDescriptionsTellAnAgentWhatToAskAndWhatTheyEdit(t *testing.T) {
	link := buildLinkRemoteTool().Description
	for _, want := range []string{"EDITS pubspec.yaml", "dry_run=true", "on_conflict", "on_unpushed", "take-over", "push_order", "tracked_lockfiles", "NEVER commits", "unlink_remote", "confirm=true", "git ls-remote"} {
		if !strings.Contains(link, want) {
			t.Errorf("link_remote description lacks %q", want)
		}
	}
	unlink := buildUnlinkRemoteTool().Description
	for _, want := range []string{"byte-identical", "pin", "confirm=true", "never commits"} {
		if !strings.Contains(strings.ToLower(unlink), strings.ToLower(want)) {
			t.Errorf("unlink_remote description lacks %q", want)
		}
	}
	check := buildCheckUnlinkedTool().Description
	for _, want := range []string{"READ-ONLY", "check-unlinked", "unlink_remote", "ci_snippet", "github-actions"} {
		if !strings.Contains(check, want) {
			t.Errorf("check_unlinked description lacks %q", want)
		}
	}
}

func TestLinkRemotePassesTheRootRulePackageOverridesAndOfflineArguments(t *testing.T) {
	fake := &fakeLinkRemoteRunner{plan: linkPlanFixture()}
	h := makeLinkRemoteHandler(MCPServices{LinkRemote: fake})

	callJSON(t, h, map[string]any{"name": "ws", "dry_run": true, "root_only_graph": true, "package_overrides": "all", "offline": true})
	got := fake.runs[len(fake.runs)-1]
	if !got.RootOnlyGraph || !got.RootOnlyGraphSet || got.PackageOverrides != domain.PackageOverridesAll || !got.Offline {
		t.Errorf("input = %+v", got)
	}

	callJSON(t, h, map[string]any{"name": "ws", "dry_run": true})
	got = fake.runs[len(fake.runs)-1]
	if got.RootOnlyGraph || got.RootOnlyGraphSet || got.PackageOverrides != "" || got.Offline {
		t.Errorf("an argument the caller did not pass stays unset so the profile can supply it: %+v", got)
	}
}

func TestLinkRemoteToolDescribesTheGapsAnAgentNeedsToKnow(t *testing.T) {
	tool := buildLinkRemoteTool()
	for _, want := range []string{
		"EVERY workspace package", "root_only_graph", "package_overrides", "pubspec.lock", "pub cache",
		"could not check branches on origin", "offline", "remote_checked", "cycles", "reason", "delivery",
		"nothing would be linked is an error",
	} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("link_remote description lacks %q", want)
		}
	}
	for _, arg := range []string{"root_only_graph", "package_overrides", "offline"} {
		if _, ok := tool.InputSchema.Properties[arg]; !ok {
			t.Errorf("link_remote has no %s argument", arg)
		}
	}
	for _, want := range []string{"package_overrides", "root_only_graph", "could not check branches on origin", "cycles", "offline"} {
		if !strings.Contains(serverInstructions, want) {
			t.Errorf("the server instructions lack %q", want)
		}
		if !strings.Contains(guideMarkdown, want) {
			t.Errorf("flutree://guide lacks %q", want)
		}
	}
}

func TestToolArgumentWordingNamesToolArgumentsInsteadOfCLIFlags(t *testing.T) {
	orig := domain.NewError(domain.CategoryPrecondition, 3,
		"Cannot tell which sibling packages pkg_a reaches.",
		"Run pub get, or pass --package-overrides all or --package-overrides none; --root-only-graph and --on-conflict keep.", nil)
	got := toolArgumentWording(orig)
	var appErr *domain.AppError
	if !errors.As(got, &appErr) {
		t.Fatalf("want an AppError, got %T", got)
	}
	if strings.Contains(appErr.Hint, "--") {
		t.Errorf("hint still names a CLI flag: %q", appErr.Hint)
	}
	for _, want := range []string{"package_overrides all", "package_overrides none", "root_only_graph", "on_conflict"} {
		if !strings.Contains(appErr.Hint, want) {
			t.Errorf("hint = %q, want %q", appErr.Hint, want)
		}
	}
	if appErr.Category != domain.CategoryPrecondition || appErr.Code != 3 {
		t.Errorf("category and code are kept, got %s/%d", appErr.Category, appErr.Code)
	}
	if !strings.Contains(orig.Hint, "--package-overrides") {
		t.Errorf("the service error (the CLI wording) must stay untouched: %q", orig.Hint)
	}
	plain := errors.New("boom")
	if toolArgumentWording(plain) != plain {
		t.Error("non-app errors pass through")
	}
}
