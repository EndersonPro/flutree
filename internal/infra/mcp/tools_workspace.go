package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// This file holds the agent-oriented tools: discovery (discover_repos,
// inspect_repo, list_branches), planning (plan_create), gated creation
// (create_workspace) and inspection (workspace_status). Their results are
// JSON objects delivered both as structuredContent and as text.

// ── input errors ─────────────────────────────────────────────────────────────

func inputError(message, hint string) *mcpCallToolResult {
	return toToolError(domain.NewError(domain.CategoryInput, 2, message, hint, nil))
}

func missingArg(name, hint string) *mcpCallToolResult {
	return inputError("Missing required argument: "+name+".", hint)
}

// marshalStructured returns v as structuredContent plus its JSON text, for
// clients that only read text content.
func marshalStructured(v any) (*mcpCallToolResult, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return toToolError(domain.NewError(domain.CategoryUnexpected, 1,
			"failed to marshal result: "+err.Error(), "", err)), nil
	}
	return mcplib.NewToolResultStructured(v, string(raw)), nil
}

// ── discover_repos ───────────────────────────────────────────────────────────

func buildDiscoverReposTool() mcplib.Tool {
	return mcplib.NewTool("discover_repos",
		mcplib.WithDescription("List the Flutter repositories found under a folder (any git repo with a pubspec.yaml that has a name). Use it at the start of a create flow to learn which repositories can be the root or a package. A git repo with NO pubspec.yaml at its root but packages exactly one level below it (for example a hub with pkg_a/ and pkg_b/) is listed once per package, with subpath and selector set (selector is \"<repo>:<subpath>\", for example \"hub:pkg_a\"): pass that exact selector in packages (plan_create, create_workspace) or repos (add_repo), never the bare repository name, and never as root_repo (a root needs its own pubspec.yaml). Read-only. Returns {repos:[{name, package_name, repo_root, current_branch, subpath?, selector?}]}. Fails with category precondition when the folder does not exist or holds no Flutter repository."),
		mcplib.WithString("scope", mcplib.Required(), mcplib.Description("Absolute path of the folder to search recursively (for example the user's code folder, or scope.root from get_config).")),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}

func makeDiscoverReposHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			scope := strings.TrimSpace(req.GetString("scope", ""))
			if scope == "" {
				return missingArg("scope", "Pass the folder to search; get_config scope.root gives the user's default."), nil
			}
			repos, err := svc.Inspect.DiscoverRepos(scope)
			if err != nil {
				return toToolError(err), nil
			}
			if repos == nil {
				repos = []domain.RepoSummary{}
			}
			return marshalStructured(map[string]any{"repos": repos})
		})
	}
}

// ── inspect_repo ─────────────────────────────────────────────────────────────

func buildInspectRepoTool() mcplib.Tool {
	return mcplib.NewTool("inspect_repo",
		mcplib.WithDescription("Describe one repository before choosing it as root or package: whether it is a Flutter repo, its package name, repo root, current branch, local branches, the Flutter SDK pin (fvm_version from .fvmrc, puro_env from .puro.json) and its pubspec path dependencies (dependency name -> path, as written in dependencies and dev_dependencies). Use path_dependencies to find which other repos a root needs as packages. Read-only. A folder that is not a Flutter repo is a valid answer (is_flutter=false with a reason); a path that does not exist is an input error. A git repo with no pubspec.yaml at its root but packages exactly one level below it answers is_flutter=false with packages:[{name, subpath}]: select them as \"<repo>:<subpath>\" in plan_create/create_workspace packages or add_repo repos."),
		mcplib.WithString("path", mcplib.Required(), mcplib.Description("Path of the repository folder (absolute, ~ is not expanded here).")),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}

func makeInspectRepoHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			path := strings.TrimSpace(req.GetString("path", ""))
			if path == "" {
				return missingArg("path", "Pass the path of the repository to inspect."), nil
			}
			result, err := svc.Inspect.InspectRepo(path)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}

// ── list_branches ────────────────────────────────────────────────────────────

func buildListBranchesTool() mcplib.Tool {
	return mcplib.NewTool("list_branches",
		mcplib.WithDescription("List the branches a repository can start a worktree from: local branches and origin/* remote-tracking branches, plus the current branch. Use it to offer the user real choices for base_branch and package_base. Reads local refs only (no fetch), so remote branches may be stale. Read-only. Returns {repo_path, current, local[], remote[]}."),
		mcplib.WithString("repo_path", mcplib.Required(), mcplib.Description("Path of the git repository (a repo_root from discover_repos).")),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}

func makeListBranchesHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			path := strings.TrimSpace(req.GetString("repo_path", ""))
			if path == "" {
				return missingArg("repo_path", "Pass the repository path, for example a repo_root from discover_repos."), nil
			}
			result, err := svc.Inspect.ListBranches(path)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}

// ── plan_create / create_workspace ───────────────────────────────────────────

// createToolOptions are the arguments shared by plan_create and
// create_workspace; the second one adds confirm and the apply options.
func createToolOptions() []mcplib.ToolOption {
	return []mcplib.ToolOption{
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Name of the new workspace. Lowercased and slugified for the folder name; the default branch is feature/<name>. It must not already exist (see list_worktrees).")),
		mcplib.WithString("root_repo", mcplib.Required(), mcplib.Description("The root repository: a folder name or package name found by discover_repos, or a path (absolute, ~ or relative to the server's working directory), which may lie outside scope.")),
		mcplib.WithString("base_branch", mcplib.Description("Branch (or tag/commit) the ROOT worktree starts from, for example 'main' or 'develop'. Ask the user; do not guess. Use list_branches to offer choices. Required unless the root repository's project config (flutree config set --project) sets base_branch; an explicit value always wins over it.")),
		mcplib.WithArray("packages", mcplib.Description("Package repositories to create worktrees for; same selector forms as root_repo. A repository with no pubspec.yaml at its root (packages in subfolders) is selected one package at a time as \"<repo>:<subpath>\" (for example [\"hub:pkg_a\", \"hub:pkg_b\"]; discover_repos lists the exact selectors): the repository gets ONE worktree and every selected package is a workspace member; a bare repository name for such a repository is an input error that lists the candidates, so ask the user which packages. Empty creates a root-only workspace; omitted uses the packages of the root repository's project config, or none. Every repository needs a package_base entry (a package_base of the project config counts)."), mcplib.WithStringItems()),
		mcplib.WithObject("package_base", mcplib.Description("Base branch per repository, {\"<package folder name or repo path>\": \"<branch>\"}. One entry per repository: all the \"<repo>:<subpath>\" packages of one repository share it and its worktree, so the key is the repository name (\"hub\"), never \"hub:pkg_a\". Required for every repository of packages unless the root repository's project config has a package_base for it. Ask the user; the branch must exist locally or as origin/<branch>.")),
		mcplib.WithString("scope", mcplib.Description("Folder searched for repositories when root_repo or packages are names. Defaults to the configured scope.root. Not needed when every selector is a path.")),
		mcplib.WithString("branch", mcplib.Description("Name of the new branch created in every worktree, used exactly as given (case is kept; only folders are lowercased). Defaults to branch_template (argument, else project config, else team profile) rendered with name, ticket and desc, else feature/<name>. A branch that does not match the branch_pattern of the project config or profile is an input error.")),
		mcplib.WithString("branch_template", mcplib.Description("Branch name template for this call, for example \"feature/{ticket}/{desc}\". Placeholders: {name} (slug of name), {ticket} (the ticket argument, verbatim: case is kept) and {desc} (slug of the desc argument); at least one is required. Ranks below branch and above the project config / profile branch_template. A placeholder the template uses whose argument is missing is an input error naming it (\"Branch template '...' needs --ticket.\"): ask the user for the value.")),
		mcplib.WithString("ticket", mcplib.Description("Ticket id for the {ticket} placeholder of the effective branch_template, used verbatim, e.g. \"ABC-123\". Ask the user for it when the template (see list_profiles / get_config branch_template) uses {ticket}; with name=\"x\" it never changes the workspace folder, which stays the slug of name.")),
		mcplib.WithString("desc", mcplib.Description("Short description for the {desc} placeholder of the effective branch_template (slugified, e.g. \"refactor taxes\" gives refactor-taxes). Ask the user for it when the template uses {desc}.")),
		mcplib.WithBoolean("generate_workspace", mcplib.Description("Write a VSCode <name>.code-workspace file. Defaults to the workspace.generate config (true unless changed).")),
		mcplib.WithArray("copy_root_files", mcplib.Description("Extra file patterns to copy from each source repo into its worktree. .env and .env.* are always copied. Overrides the project config's copy_root_files; pass [] to copy only the always-copied patterns even when the project config lists more. Omit it to use the project config."), mcplib.WithStringItems()),
		mcplib.WithBoolean("from_existing", mcplib.Description("Join or restore a ticket whose branches already exist (pushed by a teammate, or kept after complete) instead of creating new ones. Use it when the user says the branch/ticket already exists, or when branch_plan of a plain plan shows branches that exist. Per repository it uses the branch that exists, matched case-insensitively with its REAL name (reported in branch_plan[].branch, requested_branch when it differs), locally or on origin, and creates it from base_branch/package_base only when neither has it; it never creates a branch that exists. Origin branches are fetched (fetch only; nothing is reset, rebased or forced) and tracked (upstream set); a local branch behind origin is fast-forwarded; a local branch with commits of its own is kept as it is. A local branch that DIVERGED from origin refuses the whole plan with a precondition error and details {repo, branch, ahead, behind}: show it to the user, never work around it. Names that differ only by case in one repository at the SAME commit are one branch (branch_plan[].case_variants, resolution \"same_commit\"; the local branch is reused and tracks the remote's real spelling); at DIFFERENT commits the plan is refused (precondition, details.refs[{ref, commit, against[{other, ahead, behind}]}]): ask the user which ref and pass branch_for. A branch checked out in another worktree refuses the plan naming that worktree (and, for a registered workspace, names it: work in that workspace or complete it first). Needs the network (origin is asked); an unreachable origin is a typed fetch error (category git, message 'fetch failed'), never a guess from stale refs. Default false. Adds branch_plan[{repo, branch, requested_branch?, source: local|origin|both|new, ahead, behind, diverged, upstream?}] to the plan and to the created result; show it to the user and say which repositories join an existing branch and which get a new one before they approve.")),
		mcplib.WithObject("branch_for", mcplib.Description("Only with from_existing=true: the exact ref to use for one repository, {\"<repo name or path>\": \"<exact branch>\"} (case-sensitive; refs/heads/ and origin/ prefixes are accepted). branch applies to every other repository. Use it when plan_create refuses because branches of one repository differ only by case and point at DIFFERENT commits (the error details list each ref with its commit and ahead/behind counts): show those to the user, ask which one to use, then pass it here. Branches that differ only by case at the SAME commit need nothing: they resolve as one branch (branch_plan[].case_variants and resolution \"same_commit\"). A key that is not a repository of the workspace is an input error.")),
		mcplib.WithBoolean("offline", mcplib.Description("Only with from_existing=true: read the local refs (including origin/* as last fetched) instead of asking origin, so no network is used. The result then carries a warning that the refs may be stale; tell the user. Default false. Passing it without from_existing is an input error.")),
	}
}

const newBranchCasePlan = "New branch ref paths are checked only against local refs under refs/heads (loose or packed). An exact spelling under the same parent wins; remote-tracking refs never block a new branch. A local case collision on a case-sensitive repository is a plan warning. On a case-insensitive repository (core.ignorecase=true) it is an input error (exit 2) with details {repo, branch, collisions[{prefix, existing, refs[]}], suggested_branch, omitted_refs?}. Across all collisions at most five refs are shown; omitted_refs counts any additional refs. Ask the user whether to use the suggested local spelling."

func buildPlanCreateTool() mcplib.Tool {
	opts := append([]mcplib.ToolOption{
		mcplib.WithDescription("Dry-run a workspace creation. Use it AFTER asking the user for the name, root repo, packages and base branches, and BEFORE create_workspace. It validates everything (selectors, that every base branch exists, that the target folder is free) and returns the exact plan without creating any directory, branch or registry entry (root and packages carry base_source: flag, project, global, profile:<name>, prompt, or a detected origin_head or local_default; tell the user where each base came from): root and package worktree paths, branches and base branches, the full pubspec_overrides.yaml content of the root and of each package worktree that needs one (package_overrides), and the workspace file. With from_existing=true it also asks origin (fetch only) about each repository's branch and returns branch_plan[{repo, branch, requested_branch?, source: local|origin|both|new, ahead, behind, diverged, upstream?}], refusing a diverged branch (precondition error, details {repo, branch, ahead, behind}) before anything is created; use it to join or restore a ticket whose branches already exist. Show the plan to the user and wait for an explicit yes. A repository with no pubspec.yaml at its root (packages in subfolders) is selected per package as \"<repo>:<subpath>\" (discover_repos gives the selectors) and appears ONCE in packages[] with its members[] ({name, subpath}). If the root repository has a project section in the user's local flutree config (set with `flutree config set --project <root> <key> <value>`: packages, base_branch, package_base.<selector>, branch_template, branch_pattern, copy_root_files, sdk.manager, sync.update_local_base) it fills every value you did not pass; explicit arguments win, and the project section wins over the global config. Check warnings[] and tell the user: a local base behind origin/<base> (local refs; pass sync_with_remote=true to both plan_create and create_workspace to start from origin/<base>, or run sync with ff_only after creating), and a stray local branch named origin/<x> (ambiguous refs, never deleted). " + newBranchCasePlan + " With create.base_source=origin root and packages carry start_ref (refs/remotes/origin/<base>). Returns {name, container_path, agent_dir (the directory the agent should be opened from once the workspace exists), root, packages[], override_path, override_content, package_overrides[], workspace_file, workspace_folders, copy_root_files, config_file, config_sources{setting: flag|project|global|default}} (the last two only when the root has a project section)."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	}, createToolOptions()...)
	opts = append(opts, mcplib.WithBoolean("sync_with_remote", mcplib.Description("Pass the same value you will pass to create_workspace: true means the bases will be fetched from origin, so the plan does not warn about a local base behind origin/<base>. Default false.")))
	return mcplib.NewTool("plan_create", opts...)
}

func buildCreateWorkspaceTool() mcplib.Tool {
	opts := append([]mcplib.ToolOption{
		mcplib.WithDescription("Create a workspace: git worktrees for the root and every package on a new branch, the generated pubspec_overrides.yaml (git-excluded), the registry entry, the optional .code-workspace file and fvm/puro SDK setup. Takes the same arguments as plan_create plus confirm. " + newBranchCasePlan + " It creates NOTHING unless confirm=true: without it the result is {created:false, status:\"confirmation_required\", plan} so you can show the plan. Set confirm=true only after the user explicitly approved that plan. Preferred over the legacy create_worktree. On success returns {created:true, status:\"created\", result:{record, selected_packages, workspace_path, container_path, agent_dir, agent_dir_reason, sdk_setup[], next_step, and with from_existing: branch_plan[], warnings[], linked, linked_files[{file, workspace, line}], linked_as}, plan}; with from_existing=true the plan's branch_plan shows, per repository, whether its branch exists (source local|origin|both|new): show it to the user before they approve, and after creating tell them when linked=true (a flutree managed block came with the pushed pubspec files; linked_as names the original workspace when it differs: nothing was changed, do not run link-remote again unless they ask). selected_packages lists the name of every package, the members of a repository with packages in subfolders included; then call workspace_status and pubget. AFTER creating, tell the user where the workspace is (container_path) and the exact directory to open the coding agent from (agent_dir: the workspace folder when it has packages, the root worktree when it is root-only); never make them guess. If creation fails midway flutree rolls back what it made. After each worktree is created flutree checks that its HEAD resolves (git rev-parse --verify HEAD); when it does not (a ref path spelled with other case on a case-insensitive file system), the whole create is rolled back (worktrees and only the branches this run created) and it fails with a git error whose details are {repo, branch, head_ref, rolled_back: true}: tell the user."),
		mcplib.WithDestructiveHintAnnotation(false),
	}, createToolOptions()...)
	opts = append(opts,
		mcplib.WithBoolean("confirm", mcplib.Description("Must be true to create. Set it only after the user approved the plan returned by plan_create. Default false.")),
		mcplib.WithBoolean("sync_with_remote", mcplib.Description("Fetch each base branch from origin and branch from origin/<base> instead of the local ref (needs network). Default false. After a successful fetch the local base branch may also be fast-forwarded when safe, per sync.update_local_base (ask|always|never, default ask); see local_base_updates in the result.")),
		mcplib.WithBoolean("reuse_existing_branch", mcplib.Description("Reuse the branch when it already exists instead of failing. Default false.")),
	)
	return mcplib.NewTool("create_workspace", opts...)
}

// CreatePlanDocument is the plan_create document (the JSON shape of a dry
// plan). `flutree create --dry-run --json` and the plan_only envelope of
// `create --non-interactive` print the same document.
func CreatePlanDocument(plan domain.CreateDryPlan) any { return toPlanView(plan) }

// planView is the JSON shape of a dry plan.
type planView struct {
	Name          string `json:"name"`
	ContainerPath string `json:"container_path"`
	// AgentDir is the directory to open a coding agent from once created.
	AgentDir        string        `json:"agent_dir"`
	Root            plannedView   `json:"root"`
	Packages        []plannedView `json:"packages"`
	OverridePath    string        `json:"override_path,omitempty"`
	OverrideContent string        `json:"override_content,omitempty"`
	// PackageOverrides are the pubspec_overrides.yaml files of the package
	// worktrees (selected packages that depend on other selected packages, or
	// that carry their own dependency_overrides).
	PackageOverrides []domain.PackageOverridePlan `json:"package_overrides,omitempty"`
	WorkspaceFile    string                       `json:"workspace_file,omitempty"`
	WorkspaceFolders []string                     `json:"workspace_folders,omitempty"`
	CopyRootFiles    []string                     `json:"copy_root_files"`
	Notes            []string                     `json:"notes,omitempty"`
	// ConfigFile and ConfigSources are present only when the root repository
	// has a project section in the local config; the sources say which layer decided each value.
	ConfigFile    string               `json:"config_file,omitempty"`
	ConfigSources domain.ConfigSources `json:"config_sources,omitempty"`
	// Profile names the team profile applied to the plan (omitted without one).
	// Tell the user which profile decided the values marked profile:<name>.
	Profile string `json:"profile,omitempty"`
	// FromExisting plans carry the per-repository branch decision (see
	// domain.BranchPlanEntry) and the warnings (for example offline refs).
	BranchPlan []domain.BranchPlanEntry `json:"branch_plan,omitempty"`
	Warnings   []string                 `json:"warnings,omitempty"`
}

type plannedView struct {
	Role     string `json:"role"`
	RepoName string `json:"repo_name"`
	// PackageName is empty for a repository whose packages live in subfolders:
	// Members lists them (name and subpath) and the repository has one worktree.
	PackageName string               `json:"package_name"`
	Members     []domain.RepoPackage `json:"members,omitempty"`
	RepoRoot    string               `json:"repo_root"`
	Path        string               `json:"path"`
	Branch      string               `json:"branch"`
	BaseBranch  string               `json:"base_branch"`
	// BaseSource: flag, project, global, profile:<name>, prompt,
	// or detected (origin_head, local_default).
	BaseSource string `json:"base_source,omitempty"`
	// StartRef is the full ref a new branch starts from when it is not the
	// local base (refs/remotes/origin/<base> with create.base_source=origin).
	StartRef string `json:"start_ref,omitempty"`
}

func toPlannedView(p domain.PlannedWorktree) plannedView {
	return plannedView{
		Role:        p.Role,
		RepoName:    p.Repo.Name,
		PackageName: p.Repo.PackageName,
		Members:     p.Repo.Members,
		RepoRoot:    p.Repo.RepoRoot,
		Path:        p.Path,
		Branch:      p.Branch,
		BaseBranch:  p.BaseBranch,
		BaseSource:  p.BaseSource,
		StartRef:    p.StartRef,
	}
}

func toPlanView(plan domain.CreateDryPlan) planView {
	agentDir, _ := domain.AgentDirFor(plan.ContainerPath, plan.Root.Path, len(plan.Packages) > 0)
	view := planView{
		Name:             plan.NormalizedName,
		ContainerPath:    plan.ContainerPath,
		AgentDir:         agentDir,
		Root:             toPlannedView(plan.Root),
		Packages:         make([]plannedView, 0, len(plan.Packages)),
		OverridePath:     plan.OverridePath,
		OverrideContent:  plan.OverrideContent,
		PackageOverrides: plan.PackageOverrides,
		WorkspaceFile:    plan.WorkspacePath,
		WorkspaceFolders: plan.WorkspaceFolders,
		CopyRootFiles:    plan.RootFiles,
		ConfigFile:       plan.ConfigFile,
		ConfigSources:    plan.ConfigSources,
		Profile:          plan.Profile,
		BranchPlan:       plan.BranchPlan,
		Warnings:         plan.Warnings,
	}
	for _, pkg := range plan.Packages {
		view.Packages = append(view.Packages, toPlannedView(pkg))
	}
	if len(plan.Packages) == 0 {
		view.Notes = append(view.Notes, "Root-only workspace: no pubspec_overrides.yaml is generated.")
	}
	return view
}

// buildCreateInput turns plan_create / create_workspace arguments into a
// CreateInput, applying the config defaults for scope and workspace
// generation. Missing user decisions are reported as input errors that tell the
// agent to ask the user, never defaulted.
func buildCreateInput(svc MCPServices, req mcplib.CallToolRequest) (domain.CreateInput, *mcpCallToolResult) {
	name := strings.TrimSpace(req.GetString("name", ""))
	if name == "" {
		return domain.CreateInput{}, missingArg("name", "Ask the user for the workspace name.")
	}
	rootRepo := strings.TrimSpace(req.GetString("root_repo", ""))
	if rootRepo == "" {
		return domain.CreateInput{}, missingArg("root_repo", "Ask the user which repository is the root; discover_repos lists candidates.")
	}
	scope := strings.TrimSpace(req.GetString("scope", ""))
	if scope == "" {
		if configured, err := svc.Config.Get("scope.root"); err == nil {
			scope = strings.TrimSpace(configured)
		}
	}
	// The root repository's project section fills what the agent did not pass.
	project, rootPath := projectConfigFor(svc, scope, rootRepo)

	baseBranch := strings.TrimSpace(req.GetString("base_branch", ""))
	if baseBranch == "" && projectBase(project) == "" {
		return domain.CreateInput{}, missingArg("base_branch", "Ask the user which branch the root worktree starts from; list_branches lists candidates.")
	}

	_, packagesGiven := req.GetArguments()["packages"]
	_, rootFilesGiven := req.GetArguments()["copy_root_files"]
	packages := req.GetStringSlice("packages", nil)
	packageBase := getStringMap(req, "package_base")
	for _, pkg := range packages {
		if !hasPackageBase(svc, scope, packageBase, project, rootPath, pkg) {
			return domain.CreateInput{}, inputError(
				"Missing base branch for package '"+pkg+"'.",
				"Ask the user for the base branch of '"+pkg+"' and pass it in package_base as {\""+filepath.Base(repoPart(pkg))+"\": \"<branch>\"}.")
		}
	}

	if scope == "" && !allPathSelectors(append([]string{rootRepo}, packages...)) {
		return domain.CreateInput{}, inputError(
			"Missing required argument: scope.",
			"root_repo and packages are names, so a folder to search is needed. Pass scope, or use paths for every repository, or set scope.root with set_config.")
	}

	fromExisting, offline := req.GetBool("from_existing", false), req.GetBool("offline", false)
	if offline && !fromExisting {
		return domain.CreateInput{}, inputError("Argument offline requires from_existing=true.", "Set from_existing=true, or drop offline.")
	}

	generate := true
	if _, given := req.GetArguments()["generate_workspace"]; given {
		generate = req.GetBool("generate_workspace", true)
	} else if configured, err := svc.Config.Get("workspace.generate"); err == nil {
		generate = configured != "false"
	}

	branchFor := getStringMap(req, "branch_for")
	if len(branchFor) > 0 && !fromExisting {
		return domain.CreateInput{}, inputError("Argument branch_for requires from_existing=true.", "Set from_existing=true, or drop branch_for.")
	}

	return domain.CreateInput{
		SyncWithRemote: req.GetBool("sync_with_remote", false),
		Name:           name,
		Branch:         req.GetString("branch", ""),
		BranchTemplate: strings.TrimSpace(req.GetString("branch_template", "")),
		Ticket:         strings.TrimSpace(req.GetString("ticket", "")),
		Desc:           strings.TrimSpace(req.GetString("desc", "")),
		BaseBranch:     baseBranch,
		ExecutionScope: scope,
		RootSelector:   rootRepo,
		// Omitted packages fall back to the project file; an empty list is an
		// explicit root-only workspace.
		NoPackage:         len(packages) == 0 && (packagesGiven || len(projectPackages(project)) == 0),
		PackageSelectors:  packages,
		PackageBaseBranch: packageBase,
		RootFiles:         req.GetStringSlice("copy_root_files", nil),
		RootFilesGiven:    rootFilesGiven,
		GenerateWorkspace: generate,
		Yes:               true,
		NonInteractive:    true,
		// An agent must ask the user for a missing base, never default it.
		RequirePackageBase: true,
		FromExisting:       fromExisting,
		Offline:            offline,
		BranchFor:          branchFor,
	}, nil
}

// projectConfigFor returns the project section of the local config for the
// root repository and the root's path, or nil when there is none (or the root
// cannot be located cheaply). An invalid section is reported by BuildDryPlan,
// not here.
func projectConfigFor(svc MCPServices, scope, rootRepo string) (*domain.ProjectConfig, string) {
	if svc.Project == nil {
		return nil, ""
	}
	path := resolveRepoPath(svc, scope, rootRepo)
	if path == "" {
		return nil, ""
	}
	project, err := svc.Project.LoadProjectConfig(path)
	if err != nil {
		return nil, ""
	}
	return project, path
}

// hasPackageBase reports whether the package named by selector already has a base
// branch, either in the explicit package_base argument or in the root's project
// section. Both sides are matched by repository identity (the same matching the
// application resolver uses): folder name, package name or repository root,
// with project keys resolved relative to the root repository.
func hasPackageBase(svc MCPServices, scope string, explicit map[string]string, project *domain.ProjectConfig, rootPath, selector string) bool {
	repo := resolveRepo(svc, scope, selector)
	if _, ok := explicit[strings.TrimSpace(selector)]; ok {
		return true
	}
	if _, ok := domain.LookupPackageBase(explicit, repo); ok {
		return true
	}
	if project != nil {
		if _, ok := domain.LookupPackageBase(project.ResolvedPackageBase(rootPath), repo); ok {
			return true
		}
		// The matching team profile ranks below the user's own section.
		_, ok := domain.LookupPackageBase(project.ResolvedProfilePackageBase(rootPath), repo)
		return ok
	}
	return false
}

// allPathSelectors reports whether every selector is a path (so no discovery
// scope is needed): it starts with ~ or . or contains a path separator.
func allPathSelectors(selectors []string) bool {
	for _, sel := range selectors {
		sel = strings.TrimSpace(sel)
		if !(domain.LooksLikePath(sel) || filepath.IsAbs(sel)) {
			return false
		}
	}
	return true
}

func makePlanCreateHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			req, declined := elicitCreateInputs(ctx, svc, req, map[string]any{"planned": false})
			if declined != nil {
				return declined, nil
			}
			input, bad := buildCreateInput(svc, req)
			if bad != nil {
				return bad, nil
			}
			plan, err := svc.Create.BuildDryPlan(input)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(toPlanView(plan))
		})
	}
}

// describePlanForUser renders what create_workspace will create, for the
// confirmation question.
func describePlanForUser(v planView) string {
	var b strings.Builder
	b.WriteString("Create workspace '" + v.Name + "' in " + v.ContainerPath + "?\n")
	sources := map[string]string{}
	for _, e := range v.BranchPlan {
		sources[e.Repo] = e.Source
	}
	branchNote := func(p plannedView) string {
		switch sources[p.RepoName] {
		case "":
			return "new branch " + p.Branch + " from " + p.BaseBranch
		case domain.BranchSourceNew:
			return "new branch " + p.Branch + " from " + p.BaseBranch + " (it exists nowhere yet)"
		case domain.BranchSourceOrigin:
			return "existing branch " + p.Branch + " from origin, tracked"
		case domain.BranchSourceBoth:
			return "existing branch " + p.Branch + " (local and origin), tracked"
		default:
			return "existing local branch " + p.Branch + " (not on origin)"
		}
	}
	b.WriteString("- root: " + v.Root.Path + " (" + branchNote(v.Root) + ")\n")
	for _, pkg := range v.Packages {
		b.WriteString("- package: " + pkg.Path + " (" + branchNote(pkg) + ")\n")
		for _, member := range pkg.Members {
			b.WriteString("  - member " + member.Name + " (" + member.Subpath + ")\n")
		}
	}
	if v.OverridePath != "" {
		b.WriteString("- generated: " + v.OverridePath + "\n")
	}
	for _, po := range v.PackageOverrides {
		if po.Content != "" {
			b.WriteString("- generated: " + po.Path + "\n")
		}
	}
	if v.WorkspaceFile != "" {
		b.WriteString("- generated: " + v.WorkspaceFile + "\n")
	}
	for _, w := range v.Warnings {
		b.WriteString("Warning: " + w + "\n")
	}
	b.WriteString("Nothing existing is deleted; the original repositories only gain the new branches and worktree entries.")
	return b.String()
}

func makeCreateWorkspaceHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			req, declined := elicitCreateInputs(ctx, svc, req, map[string]any{"created": false})
			if declined != nil {
				return declined, nil
			}
			input, bad := buildCreateInput(svc, req)
			if bad != nil {
				return bad, nil
			}
			plan, err := svc.Create.BuildDryPlan(input)
			if err != nil {
				return toToolError(err), nil
			}
			view := toPlanView(plan)
			instruction := "Nothing was created. Show this plan to the user and ask them to approve it. Only after they explicitly say yes, call create_workspace again with the same arguments and confirm=true."
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describePlanForUser(view),
				Pending:     map[string]any{"created": false, "status": "confirmation_required", "plan": view},
				Instruction: instruction,
			}); !ok {
				return res, nil
			}
			result, err := svc.Create.Apply(plan, domain.CreateApplyOptions{
				NonInteractive:      true,
				ReuseExistingBranch: req.GetBool("reuse_existing_branch", false),
				SyncWithRemote:      req.GetBool("sync_with_remote", false),

				ConfirmLocalBaseUpdate: localBaseConfirmer(ctx),
			})
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(map[string]any{
				"created": true,
				"status":  "created",
				"result":  result,
				"plan":    view,
			})
		})
	}
}

// ── workspace_status ─────────────────────────────────────────────────────────

func buildWorkspaceStatusTool() mcplib.Tool {
	return mcplib.NewTool("workspace_status",
		mcplib.WithDescription("Inspect one existing workspace: for the root and every package its path, branch, status (active|missing|broken|completed, with a reason when broken: source_repo_missing, gitdir_missing or not_registered_in_source; the workspace status is the worst of its worktrees), whether the folder still exists and whether it has uncommitted changes (dirty), plus the workspace file and whether pubspec_overrides.yaml exists with its parsed entries (for the root and, under pubspec_overrides, for each package). Use it after creating or changing a workspace, and BEFORE complete_worktree to see what would be lost. For each worktree it also reports base_branch plus ahead (commits in the worktree HEAD not in the base) and behind (commits in the base not in HEAD); when the registry has no base for a worktree (created by an older flutree) or the base no longer resolves, ahead/behind are omitted and ahead_behind_note says why. When origin/<base> exists, ahead/behind are measured against it (compared_to names the ref) and local_base_behind reports how many commits the local <base> is behind origin/<base>, with a base_warning when it is stale. Nothing is fetched: refs are used as they are. It also returns, only when the root reaches workspace packages through a hub (a member or a git dependency of the root that is not one; a hub that is not a member is found from the pub cache or a local clone, and also from its origin with remote=true), release_plan[{step, description, command: string|null, manual}] (present ONLY when the root reaches workspace packages through a hub, a workspace member or a git dependency of the root that is not one: the full release order, 1 merge the package PRs, 2 tag the packages if the team does so, 3 update the hub on a ticket branch to the merged or tagged refs and merge and tag it, 4 pin the hub tag in the root and remove the overrides it covers with unlink_remote pin_dependency + drop_covered, 5 merge the root; tell the user each step and which are manual). It also returns ready_to_push{repos[{repo, role, branch, unpushed_commits, on_origin: true|false|null, on_origin_local?: true|false|\"unknown\", refs_fetched_at?, new_branch}], total_unpushed, missing_on_origin[], remote_checked}: the commits not on origin and the branches origin does not have yet, computed from local refs only (status stays fetch-free). on_origin is true when refs/remotes/origin/<branch> exists, false when the repository has origin remote-tracking refs but not that branch, and \"unknown\" when it has no origin ref at all (never fetched or pushed, or no origin remote); new_branch is on_origin=false; missing_on_origin lists only new branches that have commits of their own (a new branch with no commits beyond its base has nothing to push, as push_workspace says: it stays visible per repo with new_branch=true, unpushed_commits=0). Tell the user what is ready to push and, when they want it pushed, use push_workspace (dry_run first). Each repo also has remote_checked, remote_source (origin|local_refs) and local_refs_fetched_at (mtime of FETCH_HEAD, absent when unknown): in the default mode tell the user the answer is \"based on local refs from <time>, may be stale\". Origin was not checked in the default mode (remote_checked false): on_origin is then null and the local answer above is in on_origin_local (true|false|\"unknown\") with refs_fetched_at; for a branch the local refs do not show, say \"not seen on origin (local refs from <time>, may be stale)\", never \"branch not on origin\". remote=true asks origin with git ls-remote instead (network). An origin that cannot be queried NEVER fails the call: that repo reports on_origin null, remote_checked false and remote_error{kind: network|credentials|no_origin|unreachable, message, hint}, and is not in missing_on_origin; tell the user \"origin not checked: <reason>\" (never \"branch not on origin\") and ask whether to fix access. ready_to_push.remote_source is origin|local_refs|mixed. Read-only. Fails with category precondition when the name is not registered. Every existing active worktree carries head_ok (git rev-parse --verify HEAD succeeds) and head_ref; head_ok=false means an unborn HEAD: status broken with reason \"HEAD does not resolve (<ref>)\", dirty not checked, no ahead/behind (ahead_behind_note says what to check). Tell the user; never report it as clean."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithBoolean("remote", mcplib.Description("Ask origin (git ls-remote, no fetch) whether each workspace branch exists, so ready_to_push.on_origin is exact instead of read from local refs. Needs network; an origin that cannot be queried degrades per repository (on_origin null, remote_error) instead of failing. Default false.")),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}

// remoteStatusRunner is the optional half of the status service behind
// workspace_status remote=true.
type remoteStatusRunner interface {
	WorkspaceStatusWithRemote(name string, remote bool) (domain.WorkspaceStatus, error)
}

func makeWorkspaceStatusHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass the workspace name from list_worktrees."), nil
			}
			var status domain.WorkspaceStatus
			var err error
			if remote := req.GetBool("remote", false); remote {
				withRemote, ok := svc.Inspect.(remoteStatusRunner)
				if !ok {
					return toToolError(domain.NewError(domain.CategoryPrecondition, 3, "remote=true is not available in this server.", "Call workspace_status without remote.", nil)), nil
				}
				status, err = withRemote.WorkspaceStatusWithRemote(name, true)
			} else {
				status, err = svc.Inspect.WorkspaceStatus(name)
			}
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(status)
		})
	}
}

// repoPart drops the "<subpath>" of a "<repo>:<subpath>" selector: bases and
// worktrees belong to the repository.
func repoPart(selector string) string {
	base, _ := domain.SplitRepoSelector(selector)
	return base
}
