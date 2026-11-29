package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeInspectRunner struct {
	repos     []domain.RepoSummary
	inspected domain.RepoInspection
	branches  domain.BranchList
	status    domain.WorkspaceStatus
	err       error
}

func (f *fakeInspectRunner) DiscoverRepos(string) ([]domain.RepoSummary, error) {
	return f.repos, f.err
}
func (f *fakeInspectRunner) InspectRepo(string) (domain.RepoInspection, error) {
	return f.inspected, f.err
}
func (f *fakeInspectRunner) ListBranches(string) (domain.BranchList, error) {
	return f.branches, f.err
}
func (f *fakeInspectRunner) WorkspaceStatus(name string) (domain.WorkspaceStatus, error) {
	s := f.status
	s.Name = name
	return s, f.err
}

func callJSON(t *testing.T, h toolHandler, args map[string]any) (map[string]any, *mcplib.CallToolResult) {
	t.Helper()
	res, err := h(context.Background(), makeRequest(args))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var out map[string]any
	if !res.IsError {
		if jsonErr := json.Unmarshal([]byte(extractTextContent(t, res.Content)), &out); jsonErr != nil {
			t.Fatalf("result is not a JSON object: %v", jsonErr)
		}
		if res.StructuredContent == nil {
			t.Fatal("expected structuredContent")
		}
	}
	return out, res
}

func TestDiscoverRepos_ReturnsStructuredRepos(t *testing.T) {
	svc := MCPServices{Inspect: &fakeInspectRunner{repos: []domain.RepoSummary{{Name: "app", PackageName: "app", RepoRoot: "/r/app", CurrentBranch: "main"}}}}
	out, _ := callJSON(t, makeDiscoverReposHandler(svc), map[string]any{"scope": "/r"})
	if repos, _ := out["repos"].([]any); len(repos) != 1 {
		t.Fatalf("repos = %v", out)
	}
}

func TestDiscoverRepos_MissingScopeAndServiceError(t *testing.T) {
	svc := MCPServices{Inspect: &fakeInspectRunner{err: domain.NewError(domain.CategoryPrecondition, 3, "no repos", "look elsewhere", nil)}}
	_, res := callJSON(t, makeDiscoverReposHandler(svc), nil)
	if !res.IsError || !strings.Contains(extractTextContent(t, res.Content), `"category":"input"`) {
		t.Fatalf("missing scope must be an input error: %+v", res)
	}
	_, res = callJSON(t, makeDiscoverReposHandler(svc), map[string]any{"scope": "/r"})
	text := extractTextContent(t, res.Content)
	if !res.IsError || !strings.Contains(text, "precondition") || !strings.Contains(text, "look elsewhere") {
		t.Fatalf("service error must keep category and hint: %s", text)
	}
}

func TestInspectAndBranchesToolsRequireTheirPath(t *testing.T) {
	svc := MCPServices{Inspect: &fakeInspectRunner{}}
	for name, h := range map[string]toolHandler{"inspect_repo": makeInspectRepoHandler(svc), "list_branches": makeListBranchesHandler(svc)} {
		_, res := callJSON(t, h, nil)
		if !res.IsError {
			t.Errorf("%s without a path must fail", name)
		}
	}
	out, _ := callJSON(t, makeInspectRepoHandler(svc), map[string]any{"path": "/r"})
	if _, ok := out["path_dependencies"]; !ok {
		t.Errorf("inspect_repo result lacks path_dependencies: %v", out)
	}
}

func TestPlanCreate_NeverApplies(t *testing.T) {
	fake := &fakeCreateRunner{}
	svc := MCPServices{Create: fake, Config: &fakeConfigRunner{}}
	out, _ := callJSON(t, makePlanCreateHandler(svc), map[string]any{
		"name": "w", "root_repo": "/r/app", "base_branch": "main",
		"packages": []string{"/r/core"}, "package_base": map[string]string{"core": "main"},
	})
	if out["name"] != "w" {
		t.Fatalf("plan = %v", out)
	}
	if fake.applied {
		t.Fatal("plan_create must not call Apply")
	}
}

func TestPlanCreate_AsksForMissingDecisions(t *testing.T) {
	svc := MCPServices{Create: &fakeCreateRunner{}, Config: &fakeConfigRunner{}}
	h := makePlanCreateHandler(svc)
	cases := map[string]map[string]any{
		"name":         {"root_repo": "/r/app", "base_branch": "main"},
		"root_repo":    {"name": "w", "base_branch": "main"},
		"base_branch":  {"name": "w", "root_repo": "/r/app"},
		"package base": {"name": "w", "root_repo": "/r/app", "base_branch": "main", "packages": []string{"/r/core"}},
		"scope":        {"name": "w", "root_repo": "app", "base_branch": "main"},
	}
	for label, args := range cases {
		_, res := callJSON(t, h, args)
		text := extractTextContent(t, res.Content)
		if !res.IsError || !strings.Contains(text, `"category":"input"`) || !strings.Contains(text, `"hint"`) {
			t.Errorf("%s: expected input error with hint, got %s", label, text)
		}
	}
}

func TestPlanCreate_UsesConfiguredScopeAndWorkspaceDefault(t *testing.T) {
	fake := &fakeCreateRunner{}
	svc := MCPServices{Create: fake, Config: &fakeConfigRunner{getVal: "/configured"}}
	callJSON(t, makePlanCreateHandler(svc), map[string]any{"name": "w", "root_repo": "app", "base_branch": "main"})
	if fake.capturedScope != "/configured" {
		t.Errorf("scope = %q, want configured scope.root", fake.capturedScope)
	}
}

func TestCreateWorkspace_RequiresConfirm(t *testing.T) {
	fake := &fakeCreateRunner{}
	svc := MCPServices{Create: fake, Config: &fakeConfigRunner{}}
	h := makeCreateWorkspaceHandler(svc)
	args := map[string]any{"name": "w", "root_repo": "/r/app", "base_branch": "main"}

	out, _ := callJSON(t, h, args)
	if out["created"] != false || out["status"] != "confirmation_required" || fake.applied {
		t.Fatalf("without confirm: %v applied=%v", out, fake.applied)
	}

	args["confirm"] = true
	out, _ = callJSON(t, h, args)
	if out["created"] != true || !fake.applied {
		t.Fatalf("with confirm: %v applied=%v", out, fake.applied)
	}
}

func TestCreateWorkspace_ApplyErrorIsToolError(t *testing.T) {
	svc := MCPServices{Create: &fakeCreateRunner{applyErr: errors.New("boom")}, Config: &fakeConfigRunner{}}
	_, res := callJSON(t, makeCreateWorkspaceHandler(svc), map[string]any{"name": "w", "root_repo": "/r/app", "base_branch": "main", "confirm": true})
	if !res.IsError || !strings.Contains(extractTextContent(t, res.Content), "boom") {
		t.Fatalf("apply error must surface as a tool error: %+v", res)
	}
}

func TestWorkspaceStatus_PassesNameAndReportsErrors(t *testing.T) {
	svc := MCPServices{Inspect: &fakeInspectRunner{}}
	out, _ := callJSON(t, makeWorkspaceStatusHandler(svc), map[string]any{"name": "w"})
	if out["name"] != "w" {
		t.Fatalf("status = %v", out)
	}
	svc = MCPServices{Inspect: &fakeInspectRunner{err: errors.New("nope")}}
	_, res := callJSON(t, makeWorkspaceStatusHandler(svc), map[string]any{"name": "w"})
	if !res.IsError {
		t.Fatal("service error must be a tool error")
	}
}

func TestBuildServerRegistersInstructionsAndResources(t *testing.T) {
	s, err := BuildServer("0.0.0-test", fullServices())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(serverInstructions, "plan_create") || !strings.Contains(guideMarkdown, "plan_create") {
		t.Error("instructions and guide must describe the recommended flow")
	}
	_ = s
}

func TestCreateWorkspaceResultCarriesAgentDirFromTheService(t *testing.T) {
	fake := &fakeCreateRunner{result: domain.CreateResult{ContainerPath: "/w/x", AgentDir: "/w/x", AgentDirReason: "r", NextStep: "cd /w/x/root/app"}}
	svc := MCPServices{Create: fake, Config: &fakeConfigRunner{}}
	res, err := makeCreateWorkspaceHandler(svc)(context.Background(), makeRequest(map[string]any{
		"name": "x", "root_repo": "/r/app", "base_branch": "main", "confirm": true, "scope": "/r",
	}))
	if err != nil || res.IsError {
		t.Fatalf("create_workspace failed: %v %v", err, res)
	}
	var out struct {
		Result map[string]any `json:"result"`
	}
	_ = json.Unmarshal([]byte(extractTextContent(t, res.Content)), &out)
	if out.Result["agent_dir"] != "/w/x" || out.Result["container_path"] != "/w/x" || out.Result["agent_dir_reason"] != "r" || out.Result["next_step"] != "cd /w/x/root/app" {
		t.Errorf("result = %v", out.Result)
	}
}

// hasPackageBase backs both the create pre-validation and the elicitation form:
// project keys (relative, name, absolute) and explicit keys all match the
// package by repository identity.
func TestHasPackageBase_MatchesByRepositoryIdentity(t *testing.T) {
	svc := MCPServices{}
	// Absolute for the current OS (drive letter on Windows), as real repo roots are.
	abs := func(p string) string { a, _ := filepath.Abs(filepath.FromSlash(p)); return a }
	codeRoot, codeCore, codeOther := abs("/code/app"), abs("/code/core"), abs("/code/other")
	project := &domain.ProjectConfig{}
	project.PackageBase = map[string]string{"../core": "develop"}
	if !hasPackageBase(svc, "", nil, project, codeRoot, codeCore) {
		t.Error("a project-relative key must match the package passed as an absolute path")
	}
	if hasPackageBase(svc, "", nil, project, codeRoot, codeOther) {
		t.Error("another repository must not match")
	}
	byName := &domain.ProjectConfig{}
	byName.PackageBase = map[string]string{"core": "develop"}
	if !hasPackageBase(svc, "", nil, byName, codeRoot, codeCore) {
		t.Error("a folder-name key must match")
	}
	if !hasPackageBase(svc, "", map[string]string{codeCore: "main"}, nil, "", codeCore+string(filepath.Separator)) {
		t.Error("an explicit absolute key must match the cleaned path")
	}
}

// A "<repo>:<subpath>" package selector names a package of a repository without
// a root pubspec.yaml: bases belong to the repository, never to the package.
func TestHasPackageBase_SubpathSelectorsUseTheRepositoryBase(t *testing.T) {
	svc := MCPServices{}
	if !hasPackageBase(svc, "", map[string]string{"hub": "main"}, nil, "", "hub:pkg_a") {
		t.Error("a base keyed by the repository covers every package selected from it")
	}
	if hasPackageBase(svc, "", map[string]string{"core": "main"}, nil, "", "hub:pkg_a") {
		t.Error("another repository's base does not count")
	}
	if got := repoPart("hub:pkg_a"); got != "hub" {
		t.Errorf("repoPart = %q", got)
	}
	if got := repoPart("core"); got != "core" {
		t.Errorf("repoPart of a plain selector = %q", got)
	}
}

func TestPlanViewListsTheMembersOfARepositoryWithSubpaths(t *testing.T) {
	plan := domain.CreateDryPlan{
		NormalizedName: "ws", ContainerPath: "/w/ws",
		Root: domain.PlannedWorktree{Role: "root", Path: "/w/ws/root/app", Repo: domain.DiscoveredFlutterRepo{Name: "app"}},
		Packages: []domain.PlannedWorktree{{Role: "package", Path: "/w/ws/packages/hub", Branch: "feature/ws", BaseBranch: "main",
			Repo: domain.DiscoveredFlutterRepo{Name: "hub", RepoRoot: "/r/hub", Members: []domain.RepoPackage{{Name: "pkg_a", Subpath: "pkg_a"}, {Name: "pkg_b", Subpath: "pkg_b"}}}}},
	}
	view := toPlanView(plan)
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"members":[{"name":"pkg_a","subpath":"pkg_a"},{"name":"pkg_b","subpath":"pkg_b"}]`, `"package_name":""`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("plan view must contain %s:\n%s", want, raw)
		}
	}
	if !strings.Contains(describePlanForUser(view), "member pkg_b (pkg_b)") {
		t.Fatal("the confirmation question names every member")
	}
	// An ordinary package keeps the shape it had: no members key.
	plan.Packages[0].Repo = domain.DiscoveredFlutterRepo{Name: "core", PackageName: "core"}
	if raw, _ := json.Marshal(toPlanView(plan)); strings.Contains(string(raw), "members") {
		t.Fatalf("an ordinary package must not gain members:\n%s", raw)
	}
}

func TestInstructionsAndGuideExplainSubpathSelectors(t *testing.T) {
	for name, text := range map[string]string{"instructions": serverInstructions, "guide": guideMarkdown} {
		for _, want := range []string{"<repo>:<subpath>", "hub:pkg_a", "members"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s must mention %q", name, want)
			}
		}
	}
	for _, tool := range []mcplib.Tool{buildDiscoverReposTool(), buildInspectRepoTool(), buildPlanCreateTool(), buildCreateWorkspaceTool(), buildAddRepoTool()} {
		raw, _ := json.Marshal(tool)
		text := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(raw))
		if !strings.Contains(text, "<repo>:<subpath>") {
			t.Errorf("tool %s must explain the <repo>:<subpath> selector", tool.Name)
		}
	}
}
