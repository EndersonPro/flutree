# new-groups plan (draft by a read-only Plan agent, 2026-11-28; decisions in acceptance-catalog.md Log)

Scope: catalog groups JON-01..06, ADD-02 + RMV-01/02, SYN-01..04 + STA-06, PSH-01..04 (odd/tasks/acceptance-catalog.catalog.md).

## Step 0 (shared, no behavior change)
- Extract the overrides regeneration inline in `internal/app/add_repo_service.go` (~340-365: writeOverrideFile, writePackageOverrides, updateWorkspaceIfExists) into `internal/app/workspace_overrides.go` as `regenerateWorkspaceOverrides(...)`. Used by ADD-02, RMV-01, SYN-04.
- Extract push order from `LinkRemoteService.Run` (`link_remote_service.go` pushOrder) into `WorkspacePushOrder(name)`. Used by PSH.
- Managed block refresh for ADD-02/RMV: call `LinkRemoteService.Run` (idempotent) and report `repos[].status`.
- New git adapter methods in new files (`internal/infra/git/sync.go`, `push.go`); new ports in new optional interfaces (like `UnpushedPort`, `ports.go:96`).
- Every capability: CLI with --json, MCP tool (server.go registration), instructions.go mention, docs/usage.md, docs/mcp.md, docs/acceptance.md.

## JON (decided: `create --from-existing`, MCP `from_existing` on plan_create/create_workspace)
- Turns on SyncWithRemote + ReuseExistingBranch; reuse never prompts/errors; missing branch becomes new. Reuses `createPlannedWorktree` (`create_service.go:424`) and `SyncBranchWithRemote` (`git.go:238`, refuses divergence, ff only when behind).
- Additive `branch_plan[{repo, branch (real name), source: local|origin|both|new, ahead, behind, diverged, upstream}]` in dry-run/plan_create.
- JON-01 set upstream for origin/both (new `SetUpstream`; verify first it is not already done).
- JON-02 plan shows source per repo; interactive asks once; non-interactive needs --yes; mixed plan is fine.
- JON-03 diverged refused in plan phase, exit 3, `details{repo, branch, ahead, behind}`; nothing created.
- JON-04 case-insensitive branch match (local, remote-tracking, ls-remote heads folded); real name used and reported; two names differing only by case is an error.
- JON-05 no deletion path; branch -f only when ahead==0; test that a local commit survives recreate.
- JON-06 after create scan worktree pubspecs with findLinkedWorkspaces/linkedPubspecs; `linked`, `linked_files[]` in CreateResult; no registry flag.
- Safety: fetch only, never reset/rebase/force; typed ErrFetchFailed; --offline uses local refs with a warning. Exit 0/2 input/3 diverged/1 git or network.

## ADD-02 + RMV
- ADD-02: when linked, add_repo calls LinkRemoteService.Run (on_unpushed=continue, warning for the new branch); `--no-relink` / MCP `relink=false`; additive `link_refresh{applied, repos[], error?}`; refresh failure keeps the add, reports error, exit 1 partial (decision D5).
- RMV: `remove-repo <ws> --repo <selector> [--force] [--dry-run] [--yes] [--no-relink]`, MCP `remove_repo(name, repo, force, dry_run, confirm)`, `remove_repo_service.go`. Risk check reuses `CompleteService.worktreeAtRisk` (`complete_service.go:281`): dirty/unpushed refused without --force (exit 3, details). Then RemoveWorktree, registry delete, regenerate overrides, .code-workspace, link refresh. Root refused (exit 2, hint complete). `repo:subpath` member refused in v1. Warn on dependents. Branch kept, `git branch -d` printed (decision D6). Partial on later failure.

## SYN + STA-06
- `sync <ws> [--dry-run] [--rebase | --ff-only] [--repo r] [--offline] [--yes]`, MCP `sync_workspace(name, strategy, dry_run, repo, offline, confirm)`. Per repo: fetch origin <base> (typed), skip dirty/detached/no base/mid-merge with reason; behind 0 up_to_date; ahead 0 ff-only; else merge --no-edit (decision D2); conflict → merge --abort, verify clean, report conflict files, continue others. Local base never moved. Pubspec changed → regenerate overrides (+ link refresh if linked). Result `flutree.sync/v1{workspace, dry_run, strategy, repos[{repo, role, branch, base, action, reason, behind, conflicts[], pubspec_changed, overrides_regenerated[]}], summary}`. Exit: 0 all ok, 1 conflict/failed, 3 skipped (decision D4). Apply needs --yes / MCP confirm; rebase only explicit and aborted on conflict.
- STA-06: `ready_to_push{repos[{repo, branch, unpushed_commits, on_origin: true|false|unknown, new_branch}], total_unpushed, missing_on_origin[]}` in WorkspaceStatus from local refs; opt-in `--remote` / MCP `remote=true` ls-remote (decision D7).

## PSH (decision D3)
- `push <ws> [--dry-run] [--yes] [--offline]`, MCP `push_workspace(name, dry_run, confirm)`, `push_service.go`. Order from WorkspacePushOrder; undetectable graph → packages before root with warning. Default (no --yes) prints the plan `{order, repo, branch, commits, set_upstream, action}`. --yes executes in order, stops at first failure, reports pushed[], failed, not_attempted[], exit 1 on failure. Only `push [-u] origin <branch>`; no force anywhere; non-ff rejection stops with hint to sync. Skip nothing-to-push. Never push the base branch or detached HEAD. Warn about uncommitted changes and uncommitted managed blocks. MCP confirmation always asks. Typed push errors.

## Parallelism
After step 0: W1 JON, W2 SYN, W3 STA-06 then PSH, W4 ADD-02 + RMV, each in a worktree; shared registrations (root.go, server.go, instructions.go, domain/types.go, docs) kept to one-line edits, new types in new domain files; parent merges.
