package mcp

import (
	"context"
	"fmt"

	mcplib "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Narrow service interfaces so tool handlers stay testable without wiring real infra.

type listRunner interface {
	Run(input domain.ListInput) ([]domain.ListRow, error)
}

type createRunner interface {
	BuildDryPlan(input domain.CreateInput) (domain.CreateDryPlan, error)
	Apply(plan domain.CreateDryPlan, opts domain.CreateApplyOptions) (domain.CreateResult, error)
}

type addRepoRunner interface {
	Run(input domain.AddRepoInput) (domain.AddRepoResult, error)
}

type completeRunner interface {
	Run(input domain.CompleteInput) (domain.CompleteResult, error)
}

type pubGetRunner interface {
	Run(input domain.PubGetInput) (domain.PubGetResult, error)
}

type cleanRunner interface {
	Run(input domain.CleanInput) (domain.CleanResult, error)
}

// inspectRunner serves the read-only discovery and status tools and resources.
type inspectRunner interface {
	DiscoverRepos(scope string) ([]domain.RepoSummary, error)
	InspectRepo(path string) (domain.RepoInspection, error)
	ListBranches(repoPath string) (domain.BranchList, error)
	WorkspaceStatus(name string) (domain.WorkspaceStatus, error)
}

type configRunner interface {
	Get(key string) (string, error)
	Set(key, value string) (string, error)
}

// projectConfigRunner is the per-project half of the config service. It is
// optional: the config tools accept `project` only when Config implements it
// (the real service does), so older fakes and embedders keep working.
type projectConfigRunner interface {
	GetProject(key, root string) (string, domain.ConfigSource, error)
	SetProject(root, key, value string) (string, error)
	UnsetProject(root, key string) error
	ProjectSettings(root string) ([]domain.ConfigEntry, error)
	ProjectRoots() ([]string, error)
	GlobalSettings() ([]domain.ConfigEntry, error)
}

// MCPServices holds all application-layer service interfaces that MCP tool
// handlers invoke. All interface fields must be non-nil (except Project, which is optional); BuildServer returns
// an error listing every nil field so callers get an explicit failure rather
// than an opaque panic at call time. withPanicRecovery remains as a last resort.
//
// Version is intentionally NOT a field here; BuildServer receives version as an
// explicit parameter and passes it directly to makeGetVersionHandler, keeping
// a single authoritative source and preventing silent divergence.
type MCPServices struct {
	List     listRunner
	Create   createRunner
	AddRepo  addRepoRunner
	Complete completeRunner
	PubGet   pubGetRunner
	Clean    cleanRunner
	Config   configRunner
	Inspect  inspectRunner
	Doctor   doctorRunner
	Prune    pruneRunner
	// VerifyRemote runs the verify_remote tool.
	VerifyRemote verifyRemoteRunner
	// LinkRemote runs link_remote, unlink_remote and check_unlinked.
	LinkRemote linkRemoteRunner
	// Project reads the root repository's project section of the local config
	// so plan_create and create_workspace can tell which inputs it already
	// provides. Optional:
	// without it every input is required as before.
	Project projectConfigReader
	// Profile serves the team profile tools. Optional: without it they answer
	// with a precondition error.
	Profile profileRunner
	// Sync serves sync_workspace. Optional: without it the tool answers with a
	// precondition error.
	Sync syncRunner
	// RemoveRepo serves remove_repo. Optional: without it the tool answers with
	// a precondition error.
	RemoveRepo removeRepoRunner
	// Push serves push_workspace. Optional: without it the tool answers with a
	// precondition error.
	Push pushRunner
	// BinaryPath is the flutree binary the client config launches (the stable
	// path). When set, every tool result carries server_outdated while that
	// binary reports a newer version than this server runs. Optional.
	BinaryPath string
}

// projectConfigReader reads a root repository's project section (nil when absent).
type projectConfigReader interface {
	LoadProjectConfig(repoRoot string) (*domain.ProjectConfig, error)
}

// BuildServer constructs and returns a fully registered MCP server, or an
// error if any required service field in services is nil.
// All tools, resources and the server instructions are registered here; actual handler implementations live in tools.go.
func BuildServer(version string, services MCPServices) (*mcpserver.MCPServer, error) {
	var nilFields []string
	if services.List == nil {
		nilFields = append(nilFields, "List")
	}
	if services.Create == nil {
		nilFields = append(nilFields, "Create")
	}
	if services.AddRepo == nil {
		nilFields = append(nilFields, "AddRepo")
	}
	if services.Complete == nil {
		nilFields = append(nilFields, "Complete")
	}
	if services.PubGet == nil {
		nilFields = append(nilFields, "PubGet")
	}
	if services.Clean == nil {
		nilFields = append(nilFields, "Clean")
	}
	if services.Config == nil {
		nilFields = append(nilFields, "Config")
	}
	if services.Inspect == nil {
		nilFields = append(nilFields, "Inspect")
	}
	if services.Doctor == nil {
		nilFields = append(nilFields, "Doctor")
	}
	if services.Prune == nil {
		nilFields = append(nilFields, "Prune")
	}
	if services.VerifyRemote == nil {
		nilFields = append(nilFields, "VerifyRemote")
	}
	if services.LinkRemote == nil {
		nilFields = append(nilFields, "LinkRemote")
	}
	if len(nilFields) > 0 {
		return nil, fmt.Errorf("BuildServer: nil service fields: %v", nilFields)
	}

	s := mcpserver.NewMCPServer("flutree", version,
		newVersionDrift(version, services.BinaryPath).middleware(),
		mcpserver.WithInstructions(serverInstructions),
		mcpserver.WithResourceCapabilities(false, false),
		mcpserver.WithPromptCapabilities(false),
		mcpserver.WithElicitation(),
	)

	s.AddTool(buildListWorktreesTool(), makeListWorktreesHandler(services))
	s.AddTool(buildCreateWorktreeTool(), makeCreateWorktreeHandler(services))
	s.AddTool(buildAddRepoTool(), makeAddRepoHandler(services))
	s.AddTool(buildRemoveRepoTool(), makeRemoveRepoHandler(services))
	s.AddTool(buildCompleteWorktreeTool(), makeCompleteWorktreeHandler(services))
	s.AddTool(buildPubGetTool(), makePubGetHandler(services))
	s.AddTool(buildCleanWorktreeTool(), makeCleanWorktreeHandler(services))
	s.AddTool(buildGetConfigTool(), makeGetConfigHandler(services))
	s.AddTool(buildSetConfigTool(), makeSetConfigHandler(services))
	s.AddTool(buildUnsetConfigTool(), makeUnsetConfigHandler(services))
	s.AddTool(buildListConfigTool(), makeListConfigHandler(services))
	s.AddTool(buildGetVersionTool(), makeGetVersionHandler(version, services))

	s.AddTool(buildDiscoverReposTool(), makeDiscoverReposHandler(services))
	s.AddTool(buildInspectRepoTool(), makeInspectRepoHandler(services))
	s.AddTool(buildListBranchesTool(), makeListBranchesHandler(services))
	s.AddTool(buildPlanCreateTool(), makePlanCreateHandler(services))
	s.AddTool(buildCreateWorkspaceTool(), makeCreateWorkspaceHandler(services))
	s.AddTool(withDescriptionSuffix(buildWorkspaceStatusTool(), linkedStatusNote), makeWorkspaceStatusHandler(services))
	s.AddTool(withDescriptionSuffix(buildDoctorTool(), linkedDoctorNote), makeDoctorHandler(services))
	s.AddTool(buildPruneTool(), makePruneHandler(services))
	s.AddTool(buildVerifyRemoteTool(), makeVerifyRemoteHandler(services))
	s.AddTool(buildLinkRemoteTool(), makeLinkRemoteHandler(services))
	s.AddTool(buildUnlinkRemoteTool(), makeUnlinkRemoteHandler(services))
	s.AddTool(buildCheckUnlinkedTool(), makeCheckUnlinkedHandler(services))
	s.AddTool(buildSyncWorkspaceTool(), makeSyncWorkspaceHandler(services))
	s.AddTool(buildPushWorkspaceTool(), makePushWorkspaceHandler(services))

	s.AddTool(buildListProfilesTool(), makeListProfilesHandler(services))
	s.AddTool(buildGetProfileTool(), makeGetProfileHandler(services))
	s.AddTool(buildImportProfileTool(), makeImportProfileHandler(services))
	s.AddTool(buildExportProfileTool(), makeExportProfileHandler(services))
	s.AddTool(buildSyncProfileTool(), makeSyncProfileHandler(services))
	s.AddTool(buildRemoveProfileTool(), makeRemoveProfileHandler(services))
	s.AddTool(buildShowConfigTool(), makeShowConfigHandler(services))

	registerResources(s, services)
	registerPrompts(s)

	return s, nil
}

// ServeStdio blocks on stdin and serves MCP requests until the client closes the connection.
func ServeStdio(s *mcpserver.MCPServer) error {
	return mcpserver.ServeStdio(s)
}

// toolHandler is the function signature expected by mcp-go AddTool.
type toolHandler = func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error)

// buildListWorktreesTool defines the tool schema for list_worktrees.
func buildListWorktreesTool() mcplib.Tool {
	return mcplib.NewTool("list_worktrees",
		mcplib.WithDescription("List the workspaces flutree manages (name, branch, root path, status, reason, package_count, member_count when a repository holds several packages in subfolders). status is validated for every worktree, never assumed: active (folder exists, git accepts it, the source repo lists it), missing (folder gone), broken (the folder exists but git does not accept it; reason is source_repo_missing, gitdir_missing or not_registered_in_source) or completed. A workspace takes the worst status of its worktrees (broken, then missing, then active). Use it first to see what already exists, and to check that a name is free before planning a new workspace. Read-only. Same data as the flutree://workspaces resource."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithBoolean("show_all", mcplib.Description("Also list git worktrees that flutree does not manage (default false).")),
		mcplib.WithBoolean("global_scope", mcplib.Description("List workspaces of every repository, not only the repository of the server's working directory. Agents usually want true (default false).")),
	)
}

// buildCreateWorktreeTool defines the tool schema for create_worktree.
// base_branch is required — agents must ask the user rather than guess.
// sync_with_remote fetches origin/<base_branch> before creating so the
// worktree starts from the latest remote state.
func buildCreateWorktreeTool() mcplib.Tool {
	return mcplib.NewTool("create_worktree",
		mcplib.WithDescription("Legacy one-shot creation of a workspace: plans and creates immediately, with no confirmation step. Prefer plan_create followed by create_workspace (confirm=true), which lets the user review the plan first. Kept for backward compatibility. base_branch is required: ask the user which branch to use instead of guessing; use sync_with_remote=true to fetch origin/<base_branch> first."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Name of the new workspace; lowercased and slugified for folders, and the default branch is feature/<name>.")),
		mcplib.WithString("root_repo", mcplib.Required(), mcplib.Description("Absolute path to the root repository.")),
		mcplib.WithString("scope", mcplib.Required(), mcplib.Description("Execution scope path.")),
		mcplib.WithString("branch", mcplib.Description("Branch name to create.")),
		mcplib.WithString("base_branch", mcplib.Required(), mcplib.Description("Git branch to base the new worktree on (e.g. 'main', 'develop'). Required — if the user has not specified one, ask them instead of guessing.")),
		mcplib.WithBoolean("sync_with_remote", mcplib.Description("Fetch the base branch from origin and branch from origin/<base_branch> instead of the local ref. Recommended to get the latest changes before creating. After a successful fetch the local base branch may also be fast-forwarded when safe, per sync.update_local_base (ask|always|never, default ask); see local_base_updates in the result.")),
		mcplib.WithBoolean("no_package", mcplib.Description("Skip package discovery.")),
		mcplib.WithArray("packages", mcplib.Description("Package selectors; \"<repo>:<subpath>\" for a package of a repository with no pubspec.yaml at its root.")),
		mcplib.WithObject("package_base_branches", mcplib.Description("Per-package base branch overrides.")),
		mcplib.WithBoolean("yes", mcplib.Description("Auto-confirm prompts (default true).")),
		mcplib.WithBoolean("reuse_existing_branch", mcplib.Description("Reuse a branch if it already exists.")),
		mcplib.WithBoolean("generate_workspace", mcplib.Description("Generate a Flutter workspace file.")),
		mcplib.WithArray("copy_root_files", mcplib.Description("Root files to copy into the worktree. Pass [] to drop the project config's copy_root_files; omit it to use them.")),
	)
}

// buildAddRepoTool defines the tool schema for add_repo.
func buildAddRepoTool() mcplib.Tool {
	return mcplib.NewTool("add_repo",
		mcplib.WithDescription("Attach more Flutter repositories as package worktrees to an existing workspace and regenerate its pubspec_overrides.yaml. Use it when the user wants another package in a workspace that already exists (use create_workspace for a new one). Ask the user for the base branch of each added repo (package_base). A repository with no pubspec.yaml at its root (packages in subfolders, listed by discover_repos with a selector) is attached one package at a time as \"<repo>:<subpath>\": the first one creates the repository's single worktree, later ones join that same worktree (no new branch); a bare repository name is an input error that lists the candidates. The result lists added_repos (new worktrees) and added_packages (every \"<repo>:<subpath>\" attached). LINKED WORKSPACES: when link_remote linked the workspace (managed blocks in its pubspec.yaml files), add_repo re-runs link_remote for the new repositories (on_unpushed=continue: the new branch is not on origin yet, so the result warns) and reports link_refresh{applied, repos[{repo, status: linked|unchanged|unlinked, entries[{package, url, ref, path?, repo, reason}]}], warnings[], error?}; link_refresh is absent when the workspace is not linked. Pass relink=false only when the user asks to leave the managed blocks as they are (link_refresh.applied is then false and warns that link_remote must run again). When the refresh fails the repositories stay added, link_refresh.error says why and the tool result is an error: tell the user and fix the cause (usually origin unreachable) before running link_remote. Changes the filesystem and git branches."),
		mcplib.WithString("workspace_name", mcplib.Required(), mcplib.Description("Target workspace name.")),
		mcplib.WithArray("repos", mcplib.Required(), mcplib.Description("Repository selectors to add: name, package name or path to a Flutter repo, or \"<repo>:<subpath>\" for a package of a repository with no pubspec.yaml at its root (the exact selectors come from discover_repos)."), mcplib.WithStringItems()),
		mcplib.WithString("scope", mcplib.Description("Execution scope path.")),
		mcplib.WithObject("package_branch_source", mcplib.Description("Per-package branch source overrides.")),
		mcplib.WithObject("package_base", mcplib.Description("Per-repository base branch, {\"<repo folder name or path>\": \"<branch>\"}; the packages of one repository share it (\"hub\", not \"hub:pkg_a\"). Ask the user.")),
		mcplib.WithString("sync_policy", mcplib.Description("Sync policy: auto|always|never (default auto). When it syncs, the local base branch may also be fast-forwarded when safe, per sync.update_local_base; see local_base_updates in the result.")),
		mcplib.WithBoolean("reuse_existing_branch", mcplib.Description("Reuse existing branches.")),
		mcplib.WithArray("copy_root_files", mcplib.Description("Root files to copy. Pass [] to drop the project config's copy_root_files; omit it to use them.")),
		mcplib.WithBoolean("relink", mcplib.Description("On a linked workspace, re-run link_remote so the managed blocks cover the new repositories (default true). Pass false only when the user asks to leave the blocks as they are.")),
	)
}

// buildCompleteWorktreeTool defines the tool schema for complete_worktree.
func buildCompleteWorktreeTool() mcplib.Tool {
	return mcplib.NewTool("complete_worktree",
		mcplib.WithDescription("DESTRUCTIVE, needs the user's approval: finish a workspace by removing its root and package worktrees from disk and marking it completed in the registry. Local branches are kept unless delete_merged_branches=true. Use it only when the user says the work is done. It refuses worktrees with uncommitted changes unless force=true: call workspace_status first, show the user what is dirty and ask before forcing. Refusal and warnings: when it refuses a dirty worktree the error carries details.at_risk[{name, repo_root, branch, dirty_files[], dirty_count, unpushed_commits, unpushed[{sha, subject}]}] per repository (show it to the user before any force); a successful result lists the same shape in at_risk[] (absent when nothing is dirty or unpushed). Unpushed commits (on no origin ref) warn but never block: the branch is kept. With delete_merged_branches=true, once the worktrees are gone each workspace branch is checked with the same merge detector prune and doctor use: merged into origin/<base> is deleted with git branch -d (merge_method ancestor); a squash or rebase merge whose content is proven to be in origin/<base> is deleted with git branch -D (merge_method squash), only because of that proof; anything unproven is kept with a reason, and -D is never used otherwise. A branch with unpushed commits is never deleted (unpushed_commits says how many). A record without a recorded base gets an inferred one (configured default base, then origin/HEAD, then the closest of develop, main and master): the branch outcome then has base_branch, base_inferred=true and base_source; on a tie (base_ambiguous=true, base_candidates[{base, compared_to, merged, merge_method}]) the branch is kept: tell the user and never guess. The result lists every branch as deleted or kept with the reason in branches[{repo_root, branch, status, reason?, compared_to?, merge_method?, unpushed_commits?, base_branch?, base_inferred?, base_source?, base_ambiguous?, base_candidates?}]."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithBoolean("force", mcplib.Description("Force removal even if the worktree is dirty.")),
		mcplib.WithBoolean("delete_merged_branches", mcplib.Description("After removing the worktrees, delete each workspace branch whose merge into origin/<base> is proven: git branch -d, or git branch -D only when the merge detector proves a squash or rebase merge (merge_method). Unmerged, unpushed, unproven and tied-base branches are kept and reported with a reason (for a tie there is no base argument: ask the user which base is right and record it with set_config project=<root> key=base_branch, then call again).")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved this removal. Required when the client cannot ask the user itself; a client that can ask still asks.")),
	)
}

// buildPubGetTool defines the tool schema for pubget.
func buildPubGetTool() mcplib.Tool {
	return mcplib.NewTool("pubget",
		mcplib.WithDescription("Run pub get (flutter or dart, auto-detected) in every package worktree of the workspace in parallel, then in the root. Use it after create_workspace or add_repo so dependencies resolve through pubspec_overrides.yaml. Takes the workspace name."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithBoolean("force", mcplib.Description("Force pub get even if up to date.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user approved a forced pub get. Required with force=true when the client cannot ask the user itself.")),
	)
}

// buildCleanWorktreeTool defines the tool schema for clean_worktree.
func buildCleanWorktreeTool() mcplib.Tool {
	return mcplib.NewTool("clean_worktree",
		mcplib.WithDescription("Run flutter/dart clean in the managed worktree that contains the server's working directory (the process must run inside a managed worktree). It does not take a workspace name; rarely useful for agents. force=true also removes pubspec.lock."),
		mcplib.WithBoolean("force", mcplib.Description("Force clean without confirmation.")),
	)
}

const projectKeysDescription = "packages, copy_root_files, base_branch, package_base.<selector>, sdk.manager, sync.update_local_base, branch_template, branch_pattern"

const projectArgDescription = "Absolute path of a ROOT repository (an existing folder). When given, the call reads or changes that project's section of the user's local flutree config instead of the global config. Per-project keys: " + projectKeysDescription + ". Precedence when creating: explicit tool arguments > project section > global config > defaults."

// buildGetConfigTool defines the tool schema for get_config.
func buildGetConfigTool() mcplib.Tool {
	return mcplib.NewTool("get_config",
		mcplib.WithDescription("Read one flutree configuration value: scope.root (default folder to discover repositories), workspace.generate (true/false), sdk.manager (auto|fvm|puro|none) cleanup.stale_days (days after which a workspace is stale, default 60), sync.update_local_base (ask|always|never, default ask) or create.base_source (local|origin, default local: where create starts each worktree). All of them at once: flutree://config or list_config. With project (a root repository path) it reads the effective value for that project and returns {project, key, value, source: project|global|default}; project also accepts the per-project keys "+projectKeysDescription+" (list values are comma-joined)."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithString("key", mcplib.Required(), mcplib.Description("Config key: scope.root, workspace.generate, sdk.manager, cleanup.stale_days, sync.update_local_base or create.base_source. With project also: "+projectKeysDescription+".")),
		mcplib.WithString("project", mcplib.Description(projectArgDescription)),
	)
}

// buildSetConfigTool defines the tool schema for set_config.
func buildSetConfigTool() mcplib.Tool {
	return mcplib.NewTool("set_config",
		mcplib.WithDescription("Persist one flutree configuration value. Only change configuration when the user asks for it. scope.root must be an existing directory; workspace.generate takes true|false; sdk.manager takes auto|fvm|puro|none; cleanup.stale_days takes a positive whole number of days; sync.update_local_base takes ask|always|never; create.base_source takes local|origin (origin: create starts every worktree from refs/remotes/origin/<base> as the local refs have it, without moving the source repositories). With project (a root repository path) the value is saved as a per-project default in the user's local config (never inside the repository) and applies only to that root, so a later plan_create/create_workspace for it needs fewer arguments; accepted keys: "+projectKeysDescription+" with exactly the validation of `flutree config set --project`. Returns {project, key, value} with the stored (normalized) value. Remove a project value with unset_config."),
		mcplib.WithString("key", mcplib.Required(), mcplib.Description("Config key: scope.root, workspace.generate, sdk.manager, cleanup.stale_days, sync.update_local_base or create.base_source. With project also: "+projectKeysDescription+" (packages and copy_root_files take a comma-separated list; branch_template needs at least one of the placeholders {name} (slug of the workspace name), {ticket} (verbatim) or {desc} (slug of the description), e.g. feature/{ticket}/{desc}; branch_pattern is a Go regular expression that create, create --from-existing and add-repo require the branch to match).")),
		mcplib.WithString("value", mcplib.Required(), mcplib.Description("New value to set.")),
		mcplib.WithString("project", mcplib.Description(projectArgDescription)),
	)
}

// buildUnsetConfigTool defines the tool schema for unset_config.
func buildUnsetConfigTool() mcplib.Tool {
	return mcplib.NewTool("unset_config",
		mcplib.WithDescription("Remove a per-project default from the user's local flutree config (`flutree config unset --project`): one key, or the whole project section when key is omitted. Only change configuration when the user asks for it. Removing something that is not set succeeds. Only per-project values can be unset (project is required). Returns {project, key}."),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithString("project", mcplib.Required(), mcplib.Description("Absolute path of the ROOT repository whose project config to change.")),
		mcplib.WithString("key", mcplib.Description("Per-project key to remove: "+projectKeysDescription+". Omit it to remove the whole project section.")),
	)
}

// buildListConfigTool defines the tool schema for list_config.
func buildListConfigTool() mcplib.Tool {
	return mcplib.NewTool("list_config",
		mcplib.WithDescription("List flutree configuration (`flutree config list`). Without project: {settings:[{key, value, source}], projects:[root paths that have a project section]}. With project (a root repository path): {project, settings:[{key, value, source:\"project\"}]} with the values that project section sets (empty when none). Use it to see which defaults a project already has before asking the user or calling set_config."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithString("project", mcplib.Description("Absolute path of a ROOT repository to list the project section of. Omit it to list the global settings and the roots that have a project section.")),
	)
}

// buildGetVersionTool defines the tool schema for get_version.
func buildGetVersionTool() mcplib.Tool {
	return mcplib.NewTool("get_version",
		mcplib.WithDescription("Return the version of the flutree binary this server runs. Takes no arguments."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}
