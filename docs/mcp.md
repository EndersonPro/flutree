# MCP server

`flutree mcp serve` runs a [Model Context Protocol](https://modelcontextprotocol.io) server over
stdio so AI agents can discover repositories, plan a workspace, create it and manage it. Install it
into an agent client with `flutree mcp install` (see the README).

stdout is the JSON-RPC transport: `--json` is rejected and nothing else is written there.

## Capabilities

| Capability | Content |
| --- | --- |
| `instructions` | A ~45 line summary of the model and the recommended flow, sent in the `initialize` result. |
| Resources | `flutree://guide`, `flutree://workspaces`, `flutree://config` and the template `flutree://workspace/{name}`. |
| Prompts | `create_workspace_flow(name?, root_path?)`, `add_package_flow(workspace)`, `finish_workspace_flow(workspace)`. |
| Elicitation | Asks the user directly when the client declares the `elicitation` capability; see [Asking the user](#asking-the-user). |
| Tools | 33 tools: 9 original ones plus `remove_repo`, `discover_repos`, `inspect_repo`, `list_branches`, `plan_create`, `create_workspace`, `workspace_status`, `doctor`, `prune`, `verify_remote`, `unset_config`, `list_config`, `link_remote`, `unlink_remote`, `check_unlinked`, `sync_workspace`, `push_workspace`, `list_profiles`, `get_profile`, `import_profile`, `export_profile`, `sync_profile`, `remove_profile`, `show_config`. |

Tool results are JSON in a text content block. The new tools also return the same object as
`structuredContent`. Errors are tool results with `isError: true` and a JSON body
`{"category", "message", "hint", "code"}`; categories are `input`, `precondition`, `git`,
`persistence` and `unexpected`. The CLI maps the category to the process exit code: `input` is `2`,
any other category `1` (for example a `precondition` refusal); only `flutree sync` exits `3`, when a
repository was skipped. An MCP tool never exits: read `isError` and `category`.

## Recommended flow

1. `get_config` / `list_worktrees` (or the resources) to see defaults and existing workspaces.
2. `discover_repos(scope)`, then `inspect_repo(path)` and `list_branches(repo_path)`.
3. Ask the user: workspace name, root repo, packages, base branch of the root and of every package.
4. `plan_create(...)` returns the plan and changes nothing. Show it to the user.
5. After an explicit yes, `create_workspace(..., confirm=true)`.
6. `workspace_status(name)` and `pubget(name)`. Then tell the user where the workspace is (`result.container_path`) and the exact directory to open the agent from (`result.agent_dir`).
7. `add_repo` to attach more repositories; `remove_repo` (`dry_run=true` first, then `confirm=true`) to take one package repository out (its branch stays); `complete_worktree` when the work is done.
8. Optional, only when the user wants CI to resolve the ticket branches: `link_remote(name, dry_run=true)`, show the plan, ask about conflicts and unpushed branches, then `link_remote(..., confirm=true)`; before merging `unlink_remote(name)`; `check_unlinked(path)` says whether a `pubspec.yaml` still holds the temporary block.

## Asking the user

Two kinds of decisions belong to the user, never to the agent: inputs the agent does not have
(base branch, packages) and approval before state-changing actions.

| Where | What is asked |
| --- | --- |
| `plan_create`, `create_workspace` | A missing `base_branch` (a string field; the repo's local and `origin/*` branches become an `enum`, the current branch the default). `packages` when the argument is omitted (the repos discovered near the root, except the root). A base branch for each package without one in `package_base`. |
| `create_workspace` without `confirm=true` | A yes/no confirmation that lists the root and package worktrees, branches and generated files. |
| `prune` (`apply=true`) | Always (even with `confirm=true`): a yes/no confirmation that lists every workspace to delete and, for dirty or unmerged ones named in `select`, what is lost. |
| `complete_worktree` | Always (even with `confirm=true`): a yes/no confirmation that lists every worktree folder to delete and the branches that are kept, marking dirty worktrees. |
| `pubget` with `force=true` | A yes/no confirmation. A plain `pubget` is not gated. |

CLI flags and MCP arguments map one to one: `--yes` is `confirm=true`, `--dry-run` is `dry_run=true` (`plan_create` for `create`), and `--non-interactive` without `--yes` ("plan only, exit 4, `category: plan_only`") is a call without `confirm`, which returns the plan and changes nothing (`status: "confirmation_required"`).

The confirmation gate is one function, `requiresConfirmation`, shared by all of them.

**Client with elicitation.** The server sends `elicitation/create` with a form schema and waits up
to 2 minutes. `accept` with data continues. `decline`, `cancel`, a timeout or `accept` with
`confirm=false` return a normal result (not an error) with `user_declined: true`,
`status: "declined_by_user"` or `"cancelled_by_user"` and `message: "... Nothing was executed ..."`;
the agent must not retry on its own. For `create_workspace`/`plan_create` the form questions are
only asked for what is missing, and `confirm=true` from the agent skips the create confirmation
when every input is present.

**Client without elicitation.** Nothing is executed. Missing inputs stay input errors with a hint
(unchanged). A missing confirmation returns a normal result:

```json
{
  "created": false,
  "status": "confirmation_required",
  "needs_user_input": true,
  "questions": [{"field": "confirm", "type": "boolean", "prompt": "Create workspace 'x' ...?"}],
  "instruction": "Nothing was created. Show this plan to the user ... call create_workspace again with the same arguments and confirm=true.",
  "plan": {}
}
```

`questions[]` entries have `field`, `prompt`, `type` and, when known, `options`. The agent asks the
user and calls the tool again with the answers or `confirm=true`. `complete_worktree` accepts
`confirm=true` for this path (it returns `completed: false`; `pubget` returns `executed: false`).

## Prompts

| Prompt | Arguments | Steps |
| --- | --- | --- |
| `create_workspace_flow` | `name?`, `root_path?` | `list_worktrees`, `get_config`, `discover_repos`, `inspect_repo`, ask the user (name, root, packages, base branches via `list_branches`), `plan_create`, show the plan, `create_workspace(confirm=true)`, `workspace_status`, `pubget`. |
| `add_package_flow` | `workspace` (required) | `workspace_status`, `discover_repos`, ask which repos and base branches, `add_repo`, `workspace_status`, `pubget`. |
| `finish_workspace_flow` | `workspace` (required) | `workspace_status`, flag dirty worktrees, ask for approval, `complete_worktree`, `list_worktrees`. |

## Resources

| URI | MIME | Content |
| --- | --- | --- |
| `flutree://guide` | `text/markdown` | Layout, branches, `pubspec_overrides.yaml`, registry, SDK setup, config, flow and examples. |
| `flutree://workspaces` | `application/json` | Array of `{name, branch, path, repo_root, status, reason?, package_count, member_count?}` (same rows as `list_worktrees` with `global_scope=true`). |
| `flutree://workspace/{name}` | `application/json` | The `workspace_status` object for `{name}`. An unknown name is a JSON-RPC error. |
| `flutree://config` | `application/json` | `{"scope.root", "workspace.generate", "sdk.manager", "cleanup.stale_days", "sync.update_local_base", "create.base_source"}` as strings (effective values; `scope.root` is empty when unset). |

## Tools

All paths in results are absolute, except the entries of `pubspec_overrides.yaml`, which are relative
to the root worktree.

### discover_repos

Read-only. Flutter repositories under a folder.

- Arguments: `scope` (string, required): folder searched recursively.
- Result: `{"repos": [{"name", "package_name", "repo_root", "current_branch", "subpath"?, "selector"?}]}`. A git repository with no `pubspec.yaml` at its root but packages exactly one level below it is listed once per package, with `subpath` and `selector` (`"hub:pkg_a"`) set: pass that exact selector in `packages` (`plan_create`, `create_workspace`) or `repos` (`add_repo`), never the bare repository name, and never as `root_repo`.
- Errors: `precondition` when the folder is missing or holds no Flutter repository; `input` without `scope`.

### inspect_repo

Read-only. Describes one repository.

- Arguments: `path` (string, required).
- Result: `{path, is_flutter, reason?, name, package_name, repo_root, current_branch, local_branches[], sdk_pin: {fvm_version?, puro_env?}, path_dependencies: {<dependency>: <path as written>}}`.
  `path_dependencies` covers `dependencies` and `dev_dependencies` entries with a `path:`; hosted and git dependencies are not listed.
- A git repository with no root `pubspec.yaml` but packages one level below it returns `is_flutter: false`, a `reason` and `packages: [{name, subpath}]`; select them as `<repo>:<subpath>`.
- A folder that is not a Flutter repo returns `is_flutter: false` and a `reason`. A path that does not exist is an `input` error.

### list_branches

Read-only. Local refs only (no fetch), so remote branches can be stale.

- Arguments: `repo_path` (string, required).
- Result: `{repo_path, current, local[], remote[]}`; `remote` holds `origin/<branch>` names without `origin/HEAD`.
- Errors: `input` for a missing path, `precondition` when it is not a git repository.

### plan_create

Read-only dry run of a workspace creation. Validates selectors, that the target folder is free and
that every package base branch exists, then returns the plan.

- Arguments:
  - `name` (required), `root_repo` (required), `base_branch` (required unless the root repository's project config sets `base_branch`);
  - `packages` (string array; omit for a root-only workspace; a package of a repository with no root `pubspec.yaml` is `"<repo>:<subpath>"`, for example `["hub:pkg_a", "hub:pkg_b"]`), `package_base` (object, required for every repository of `packages`, keyed by folder name or repo path; one entry per repository, `{"hub": "main"}`, not per package);
  - `scope` (defaults to the configured `scope.root`; not needed when every selector is a path);
  - `branch` (default `feature/<name>`), `generate_workspace` (default: the `workspace.generate` config), `copy_root_files` (extra patterns; `.env` and `.env.*` are always copied).
- Selectors (`root_repo`, `packages`) are a folder name, a package name or a path (absolute, `~`, or relative to the server's working directory), as in the CLI. The packages of a repository without a root `pubspec.yaml` are selected one at a time as `<repo>:<subpath>`: the repository gets ONE worktree and every selected package is a workspace member. A bare repository name for it is an `input` error whose message and hint list the candidates (`hub:pkg_a`, `hub:pkg_b`): ask the user which packages, never guess.
- Missing decisions are `input` errors whose hint tells the agent to ask the user: a missing `base_branch` or a package without a `package_base` entry is never defaulted.
- Project config: when the user stored a project section for the root repository in their local flutree config (`flutree config set --project <root> <key> <value>`: `packages`, `base_branch`, `package_base.<selector>`, `branch_template`, `branch_pattern`, `copy_root_files`, `sdk.manager`, `sync.update_local_base`), it fills every value the agent omitted. Precedence: explicit arguments > project section > global config > built-in defaults. An omitted `packages` uses the project's packages (an explicit empty list means root-only); an explicit `copy_root_files` (even `[]`, which copies only `.env` and `.env.*`) replaces the project's list, while omitting it uses the project's; a package still needs a base branch, from `package_base` of the call or of the project, otherwise it is an `input` error and the user is asked (project keys match the package by repository: folder name, package name or path, with relative keys resolved from the root repository, so a package passed as an absolute path matches a key stored as `../core`). An invalid stored value is an `input` error naming the key. `create_workspace` and `create_worktree` apply the same rules. `plan_create` reports `config_sources` and `config_file` only when a section exists.
- Result: `{name, container_path, root, packages[], override_path, override_content, package_overrides?, workspace_file, workspace_folders, copy_root_files, notes?, config_file?, config_sources?}`, where `config_file` and `config_sources` (`{setting: "flag"|"project"|"global"|"default"}`) are present only when the file exists, and where `root` and each package are `{role, repo_name, package_name, repo_root, path, branch, base_branch}` (a repository with packages in subfolders has an empty `package_name` and `members: [{name, subpath}]`). `package_overrides` lists, for each package worktree that needs a `pubspec_overrides.yaml`, `{repo, path, content, note?}` (a package that uses Dart pub workspaces is listed with a `note` and no `content`).
- No directory, branch, worktree or registry entry is created. (Like every flutree command, reading the configuration may create the default config file.)

### create_workspace

Same arguments as `plan_create`, plus:

- `confirm` (bool, default false): creates only when true.
- Plan warnings (`warnings[]`): a local base behind `origin/<base>` (local refs), a local branch named `origin/<x>`, and a new ref path that collides by case with a local ref on a case-sensitive repository. Remote-tracking refs do not block a new branch. On a case-insensitive repository (`core.ignorecase=true`) a local collision is an input error with `details {repo, branch, collisions[{prefix, existing, refs[]}], suggested_branch, omitted_refs?}`: there are up to five local ref examples in total, and `omitted_refs` is present only if there were more. Ask the user whether to use the suggested local spelling. With `create.base_source=origin`, `root` and `packages[]` carry `start_ref`. `create_workspace` checks every new worktree's `HEAD` and rolls back when it does not resolve (git error, `details {repo, branch, head_ref, rolled_back}`).
- `workspace_status`: every existing active worktree carries `head_ok` and `head_ref`; `head_ok: false` is `broken` with reason `HEAD does not resolve (<ref>)`, never clean, without ahead/behind.
- `sync_with_remote` (bool): fetch each base branch from origin and branch from `origin/<base>`. After the fetch the local base branch may be fast-forwarded when safe, per `sync.update_local_base` (`ask` default: a client that can elicit is asked, otherwise the update is skipped with a note; `always`; `never`). Never rebases, resets or forces.
- `reuse_existing_branch` (bool).

Both `plan_create` and `create_workspace` also take:

- `from_existing` (bool, default false): join or restore a ticket whose branches already exist. Ask the user whether the branch exists; do not guess. Per repository it uses the existing branch (local, `origin` or both; matched case-insensitively and reported with its real name) and creates it from the base branch only when neither has it; it never creates a branch that exists, resets, rebases or forces. `origin` is fetched, an origin-only branch becomes a tracking local branch, a local branch behind `origin` is fast-forwarded, one with commits of its own is kept, and the upstream is set. The plan and the created result carry `branch_plan: [{repo, branch, requested_branch?, source: "local"|"origin"|"both"|"new", ahead, behind, diverged, upstream?}]`: show it to the user before they approve. A diverged local branch refuses the plan with a `precondition` error whose `details` are `{repo, branch, ahead, behind, diverged[]}`; two names differing only by case in one repository are a `precondition` error as well; an unreachable origin is the typed `fetch failed` error (category `git`). The created result adds `linked`, `linked_files` (`[{file, workspace, line}]`) and `linked_as` when the pushed pubspec files already hold a flutree managed block (nothing is changed in them), and `warnings`.
- `branch_for` (object `{"<repo>": "<exact branch>"}`): only with `from_existing=true` (otherwise an `input` error). Picks the exact, case-sensitive branch for one repository; `branch` applies to the others. Use it after a `precondition` refusal for branches that differ only by case at different commits (`details.refs[]` lists `ref`, `commit` and `against[]` ahead/behind counts): ask the user which one. Same-commit variants need nothing and show `case_variants` and `resolution: "same_commit"` in `branch_plan`.
- A branch already checked out in another worktree is always refused (`details {repo, branch, worktree, registered, workspace}`); for a registered workspace the hint names it: tell the user to keep working in it (`get_status`, `add_repo` to grow it) or complete it first.
- `offline` (bool, default false): only with `from_existing=true` (otherwise an `input` error): read local refs instead of asking `origin`; the result warns that they may be stale. Use it only when the user agrees after a `fetch failed`.

Without `confirm=true` nothing is created and the result is
`{"created": false, "status": "confirmation_required", "message", "plan"}`. With it, the workspace is
created exactly as `flutree create` does (worktrees, `pubspec_overrides.yaml`, `.git/info/exclude`,
registry, optional `.code-workspace`, fvm/puro setup, rollback on failure) and the result is
`{"created": true, "status": "created", "result": {record, selected_packages (the name of every package, members of a repository with subfolders included), workspace_path, container_path, agent_dir, agent_dir_reason, sdk_setup[], post_create_dirty[]?, local_base_updates[]?, next_step}, "plan"}`. `container_path` is the workspace folder (`root/`, `packages/` and the `.code-workspace` file). `agent_dir` is where to open a coding agent: the container when the workspace has packages, the root worktree when it is root-only; `agent_dir_reason` says why. `next_step` is unchanged (`cd <root worktree>`). The agent must tell the user both paths after creating. `plan_create` already returns `agent_dir`, and `add_repo` returns `container_path`, `agent_dir` and `agent_dir_reason` too (additive fields). `sdk_setup[]` entries may carry `restored_files` and `warnings`; `post_create_dirty` is `[{repo, path, files}]` for new worktrees that are not clean besides the files flutree owns; `local_base_updates` is `[{repo, base, status: updated|up_to_date|skipped|failed, commits?, reason?}]`.

### workspace_status

Read-only state of one workspace.

- Arguments: `name` (required), `remote` (optional, default false: ask origin with `git ls-remote` which branches exist; needs network).
- Result: `{name, branch, status, reason?, container_path, workspace_file?, root, packages[], pubspec_overrides, linked, linked_files[], stale_overrides[], ready_to_push}`. `ready_to_push` is `{repos[{repo, role, branch, unpushed_commits, on_origin: true|false|null, on_origin_local?: true|false|"unknown", refs_fetched_at?, new_branch}], total_unpushed, missing_on_origin[], remote_checked}` from local refs only (status never fetches). `on_origin` is `true` when `refs/remotes/origin/<branch>` exists, `false` when the repository has origin remote-tracking refs but not this branch, and `"unknown"` when it has no origin ref at all (never fetched or pushed, or no origin remote); `remote=true` replaces the local answer with `git ls-remote` (`true`/`false`). Without it (`remote_checked: false`) `on_origin` is `null` and that local answer is reported as `on_origin_local` with `refs_fetched_at`: tell the user "not seen on origin (local refs from <time>, may be stale)", never "branch not on origin". `new_branch` is `on_origin == false`. For a branch whose `refs/remotes/origin/<branch>` exists, `unpushed_commits` counts the commits missing from that ref only (as `push_workspace` does), not from every origin ref. `missing_on_origin` lists only the new branches that have commits of their own (like `push_workspace`, a branch with no commits beyond its base is not listed: nothing to push, `unpushed_commits` is 0). Tell the user what is ready to push and use `push_workspace` when they want it pushed. Each repository also carries `remote_checked`, `remote_source` (`origin`|`local_refs`) and, from local refs, `local_refs_fetched_at` (mtime of FETCH_HEAD; text: "based on local refs from <time>, may be stale"); the block has `remote_source` (`origin`|`local_refs`|`mixed`). When origin cannot be queried, that repository degrades: `on_origin: null`, `remote_checked: false`, `remote_error: {kind: network|credentials|no_origin|unreachable, message, hint?}`; the call never fails because of the network. Tell the user origin was not checked and why, never that the branch is not on origin; it is not in `missing_on_origin`. `linked` is true when a `pubspec.yaml` of the workspace holds a `link_remote` block and `linked_files` lists those files (additive fields). `stale_overrides` is `[{file, package, ref, branch}]` (always present, empty when none): block overrides whose `ref` no longer matches the branch checked out in the repository they point to; tell the user to re-run `link_remote`. Read-only.
  `root` and each package are `{name, role, path, repo_root, branch, status, reason?, exists, dirty, dirty_error?, base_branch?, ahead?, behind?, ahead_behind_note?, compared_to?, local_base_behind?, base_warning?}`;
  `pubspec_overrides` is `{path, exists, entries: {<package>: <spec>}}`. Each package also carries its own `pubspec_overrides` with the same shape, so the agent can see whether its override file exists. These files do not depend on `link_remote`: every package carries path overrides to the siblings of its resolved graph from `create_workspace` on, and `create_workspace`, `add_repo`, `remove_repo`, `sync_workspace`, `link_remote` and `unlink_remote` regenerate them through one function, so linking and unlinking leave them byte-identical.
- `ahead` / `behind` compare each worktree `HEAD` with the base it was created from (`git rev-list --left-right --count <base>...HEAD`): `ahead` is the commits only in the worktree, `behind` the commits only in the base. The base is stored in the registry as the optional `base_branch` field and resolved like at creation (a local commit-ish, else `origin/<base>`).
- `status` is validated, never assumed (the same helper as `list_worktrees`, `flutree list` and `flutree status`): the folder exists, `git rev-parse --git-dir` succeeds inside it, the source repository exists and the worktree is in its `git worktree list`. It is `active`, `missing` (folder gone), `broken` or `completed`; `broken` carries `reason`: `source_repo_missing`, `gitdir_missing` or `not_registered_in_source`. The workspace `status` is the worst of its worktrees (`broken`, then `missing`, then `active`).
- When `refs/remotes/origin/<base>` exists, `ahead`/`behind` are measured against it and `compared_to` is `origin/<base>`; `local_base_behind` is how many commits the local `<base>` is behind it, and `base_warning` explains a non-zero value (`local develop is 270 commits behind origin/develop; ahead/behind is measured against origin/develop`). Without that ref the local base is used and `compared_to` is the local ref. Nothing is fetched.
- Worktrees created before the base was stored, or whose base no longer resolves, omit `ahead`/`behind` and carry a short `ahead_behind_note`. The status never fails because of it.
- Errors: `precondition` when the workspace is not registered.

### prune

- Arguments: `apply` (default false), `select` (workspace names, or unregistered folder names when `include_unregistered` is set, to remove even when dirty, unmerged or unverifiable), `stale_days` (override `cleanup.stale_days`; `0` treats every workspace as stale), `all` (select every registered workspace), `include_unregistered` (also remove the unregistered folders listed in `unregistered[]`), `base` (force the base branch of the merge checks), `confirm`.
- Read-only without `apply`. Result: `{schema: "flutree.prune/v1", dry_run, stale_days, candidates: [{name, branch, path, status, size_bytes, age_days, stale, dirty, merged, reasons, safe, selected, would_lose?, worktrees}], summary, removed[], unregistered[{name, path, kind, symlink?, repo_root?, branch?, size_bytes, dirty, dirty_files, unmerged_commits, base_branch?, base_inferred, base_source?, safe, selected, removable, warning?, would_lose?}]}`. A candidate is merged into `origin/<base>`, broken, missing or older than `cleanup.stale_days`; `safe` means removing it loses nothing, otherwise `would_lose` has `uncommitted_files` and `unmerged_commits`.
- Merge detection: A branch counts as merged when it is an ancestor of the base, when its content is already in the base (a squash or rebase merge: merging it would change nothing; `merge_method` is `squash`), or when origin deleted it and the GitHub CLI (`gh`) reports a merged pull request whose head is the branch's current tip, so later commits keep it unmerged (`merge_method` is `forge_pr`; `gh` is optional and is skipped silently when it is missing, fails or has no network). A merge state that cannot be told (for example a branch whose reflog is gone) stays unmerged, never merged. Records without a recorded base get an inferred one (`base_inferred: true`, `base_branch`, `base_source` in each `worktrees[]` entry; `base` forces one). When several bases are equally close (for example `develop` and `main` at the same distance) flutree never picks one silently: each worktree reports `base_ambiguous: true` and `base_candidates[{base, compared_to, merged, merge_method}]` with the merge state against every tied base (two bases on the same commit are one base, not a tie), and the text report names them. Merged into every tied base keeps the merged verdict; merged into only some of them, or into none, is reported but the worktree is never safe to remove on that guess (merged into only some counts as unverified; `unmerged_commits` keeps the real count against the first candidate); `doctor` lists the merge and the tie without acting on it, and `base` decides. `complete` does not infer bases, so it is unaffected. Details: [usage](usage.md#prune).
- `apply=true` removes the safe candidates plus the ones in `select`, only after the user confirms (elicitation, or `needs_user_input` with `pruned: false` until you call again with `confirm=true`). Only the workspaces and folders shown in the confirmation are removed. Branches are never deleted. Broken worktrees have their folder and registry entry deleted, only inside `~/Documents/worktrees`, and a workspace whose folders are already gone is removed whatever its layout. `unregistered[].kind` is `live_worktree`, `dead_git`, `empty_or_non_git` or `foreign_git` (owner cannot be resolved; never removed); a `live_worktree` of a repository the registry does not know has `owner_from_gitdir: true` and `repo_root` set to its owner (resolved from its `.git` file, removed with `git worktree remove` there); When the folders of a workspace are already gone, `removed[]` reports what happened to git's metadata per worktree in `git_metadata[{name, path, status, message, manual_fix}]` (`applied`, `already_gone`, `skipped` or `failed`); the message never says the metadata was removed when git still lists the worktree, and paths through a symlink are compared with symlinks resolved. When git refuses to drop the metadata (for example the worktree is locked), that workspace is reported as `failed`, its registry entry is kept so a later `prune` or `doctor --fix` can retry, `prune` exits non-zero, and the `git_metadata` entry carries `manual_fix`, the exact commands to run by hand (`git -C <repo> worktree remove --force --force <path>`, `git -C <repo> worktree prune`, then `flutree prune --yes`); the text output prints them under the failed entry. Safe ones are removed by `apply` with `include_unregistered`, the others only when named in `select`, and a `warning` such as `cannot verify unpushed work: branch <b> not found locally or on origin` means the loss cannot be known, so never select it without the user explicitly approving. Symlinks are removed as links, never followed.

### doctor

Health report and safe repairs.

- Arguments: `fix` (bool, default false), `prune_worktrees` (bool, default false: with `fix`, also run `git worktree prune` in every known source repository; it drops the metadata of non-flutree worktrees whose folder is gone too, so ask the user first), `base` (force the base branch of the `merged_branches` check), `confirm` (bool).
- Read-only by default. Result: `{schema: "flutree.doctor/v1", ok, summary: {ok, warn, err}, checks: [{id, title, status, items: [{status, subject?, message, path?, size_bytes?, kind?, base_branch?, base_inferred?, base_source?, merge_method?, base_ambiguous?, base_candidates?, stale_overrides?}]}], fixes: [{action, subject, description, diff?}], applied?: [{action, subject, status, message?, backup?}]}`. Unregistered folders appear in `registry_vs_disk` as `[WARN]` items with a `kind`; doctor never deletes them (use `prune` with `include_unregistered`). Check ids: `registry_vs_disk`, `worktree_health`, `prunable_worktrees`, `source_repos`, `merged_branches`, `dirty_worktrees`, `disk_usage`, `mcp_binary`, `git_refs` only when it finds something (a worktree whose `HEAD` does not resolve `err`, a source repository with a local branch named `origin/<x>` `warn`), and `linked_overrides` only when a workspace holds a `link_remote` block (`warn`, with the `unlink_remote` command), plus one extra `warn` item per stale override (`stale_overrides: [{file, package, ref, branch}]`, ref no longer matches the repository branch; re-run `link_remote`). It is a normal result even when `ok` is false.
- `fix=true` applies the actions listed in `fixes` (`repair_mcp_entry`: `subject` is the AI client whose flutree MCP entry points to a missing or version-pinned binary, for example a deleted `Cellar/<version>` path; it rewrites only that entry's `command` to the stable path, editing that one value in place (the rest of the file stays byte for byte), `diff` shows the change and the file is copied to `<file>.flutree-bak-<timestamp>` first, reported in `applied[].backup`; tell the user to restart that client. The CLI equivalent is `flutree mcp install --repair`, which has no MCP tool because an agent cannot run it from a client whose entry is already broken (`--repair` applies without asking, because passing it is the explicit order, and always reports each changed file and its backup; `flutree mcp doctor --fix` and this tool's `fix=true` ask for confirmation, and `mcp doctor --fix` requires `--yes` without a terminal); the repair is part of the confirmed `doctor` fixes. `remove_registry_entry`: drop registry entries whose folder is gone; `remove_worktree_metadata`: remove the git worktree metadata of a flutree worktree whose folder is gone, leaving every other worktree of that repository untouched; `prune_worktrees`, only with `prune_worktrees=true`: `git worktree prune` in a known source repository) and never deletes folders or branches. It uses the same confirmation as the other state-changing tools: a client that supports elicitation is asked yes/no, and any other client gets `needs_user_input: true` with `fixed: false` until the agent asks the user and calls again with `confirm=true`. After applying, the result is the new report plus `applied: [{action, subject, status, message?}]`.

### verify_remote

Checks that a workspace resolves, and optionally compiles, the way CI will, without its local `pubspec_overrides.yaml`.

- Arguments: `name` (required), `analyze` (bool, default false).
- **Read-only for the workspace, but it runs network commands** (git, hosted and path dependencies are fetched) and needs git credentials. It copies the root worktree's source tree to a temporary directory outside the workspace (without `.git`, `.dart_tool`, `build` and `pubspec_overrides.yaml`), runs `pub get` there (flutter or dart, auto-detected), with `analyze=true` the analyzer, and always removes the copy.
- Result: `{schema: "flutree.verify_remote/v1", workspace, root, tool, analyze, ok, steps: [{name: copy|pub_get|analyze, status: passed|failed|skipped, command?, exit_code?, output_tail?, output_truncated?, message?, kind?: network|credentials|interrupted}], warnings?, temp_dir, temp_dir_removed, worktree: {unchanged, checked[], differences?}}`. `worktree.unchanged` proves that `git status --porcelain` and every `pubspec_overrides.yaml` are identical before and after. `ok: false` is a normal result: show the failed step's `output_tail` to the user. Credentials inside URLs are redacted.
- Path dependencies that point outside the repository resolve against the copy's location; they are listed in `warnings` and not rewritten.
- A workspace that is not registered is a `precondition` error.

### link_remote

**Opt-in and the only tool that edits `pubspec.yaml`.** Writes temporary git overrides, pointing at the ticket branches, into the `pubspec.yaml` of every repository of a workspace so CI (which never sees `pubspec_overrides.yaml`) resolves them. Use it only when the user asks. It never commits or pushes.

- Arguments: `name` (required), `dry_run` (bool), `on_conflict` (`take-over` | `keep` | `abort`), `on_unpushed` (`continue` | `abort`), `via_hub` (bool), `hub` (package name), `root_only_graph` (bool), `package_overrides` (`graph` | `all` | `none`), `offline` (bool), `confirm` (bool).
- What it writes, between `# flutree:managed-begin <workspace>` and `# flutree:managed-end` with the note `Temporary: remove before merging into <base>`: a `git: {url, ref, path?}` override in `dependency_overrides`. Which repository gets which: the ROOT gets one for EVERY workspace package (its overrides apply to the whole graph, so they win over whatever a hub pins; `root_only_graph=true` limits it to what its `pubspec.yaml` reaches); each PACKAGE repository gets one for every sibling in its own resolved graph (pub ignores the overrides of a package's dependencies, so a package's CI needs its own), detected from its `pubspec.lock` (tracked or local), else from the hub's `pubspec.yaml` in the pub cache or in a local clone with the same origin URL, and when neither exists the tool stops with a `precondition` error and never assumes "no dependency" (run `pub get` there, or ask the user for `package_overrides=all|none`: `all` gives every package every sibling, `none` links only the root); a package that lives inside a repository gets its own block in its own `pubspec.yaml`. Each entry says why it is there in `reason` (`direct`, `lockfile`, `hub`, `all`). `url` is the `origin` URL of that package's repository, `ref` is the branch actually checked out in that worktree (never derived; the case can differ per repository) and `path` is the subfolder when the package is not at the repository root. Comments, order, blank lines and every entry outside the block stay byte-identical; `unlink_remote` restores the file byte for byte. `pubspec_overrides.yaml` of the root and of every package is regenerated so a local `pub get` keeps resolving to the worktrees.
- Flow for an agent that knows nothing: (1) `dry_run=true` returns the plan and writes nothing; (2) show it to the user, with `push_order` (leaf packages first, root last) and `tracked_lockfiles` (repositories that track `pubspec.lock`: it must be refreshed against the remote refs by running `pub get` in a clean checkout of the pushed branch, without `pubspec_overrides.yaml`; `verify_remote` only checks the root in a temporary copy and never changes `pubspec.lock`); (3) the user decides every `conflicts` entry (a manual override of the same package outside the block: `take-over`, `keep` or `abort`) and `unpushed` branches (`continue` or `abort`), and, when a package's graph cannot be detected, `package_overrides` (`all` or `none`): a client that can elicit is asked by the tool itself, any other client needs you to ask the user and pass the answers as `on_conflict` / `on_unpushed` / `package_overrides`; (4) after an explicit yes call it again with the same arguments, the answers and `confirm=true`.
- Branches are looked up with `git ls-remote --heads` (network, nothing is fetched) before anything is planned. When origin cannot be queried (authentication, HTTP 403, DNS, timeout) the tool stops with a `git` error whose message is `could not check branches on origin: <reason>` (the hint still says `fetch failed`); `on_unpushed=continue` does not hide it. Tell the user and, only if they agree, retry with `offline=true`: it plans without the check, warns, returns `remote_checked: false` and no `branches`.
- Delivery consequences, to tell the user (`delivery` in the result): a package's CI only passes once the sibling branches it points to are pushed, so `push_order` covers the packages, leaf first; repositories that override each other are listed in `cycles` and all of them must be pushed before any CI can pass; every repository with a block, packages included and not only the root, must run `unlink_remote` (or pin the released tag) before merging into its base; `check_unlinked` belongs in the CI of every repository.
- Decisions and confirmation: a client that supports elicitation is asked each missing decision with a closed-options form (`on_conflict`: `take-over` | `keep` | `abort`; `on_unpushed`: `continue` | `abort`; when a package's dependency graph cannot be detected, `package_overrides`: `all` | `none` | `cancel`, instead of the `precondition` stop; not with `dry_run=true`) and then yes/no; a declined or cancelled form changes nothing and returns `user_declined`, and an argument the agent passed explicitly (or a team profile supplies) is never asked again. Any other client gets `needs_user_input: true` with `status: "confirmation_required"` (and the `plan`) or, while a decision is missing, `status: "decision_required"` with `questions` for `on_conflict` / `on_unpushed`; nothing is written until the call is repeated with the answers and `confirm=true`. `dry_run=true` needs no confirmation.
- Result: `{schema: "flutree.link_remote/v1", workspace, applied, dry_run, hub?, repos: [{repo, role, package, pubspec, branch, base, status: linked|unchanged|unlinked|planned, entries: [{package, url, ref, path?, repo, took_over?, reason}], kept?}], conflicts: [{repo, package, pubspec, existing, resolution?}], branches: [{repo, branch, url, on_origin}], unpushed[], push_order: [{order, repo, role, branch, path}], tracked_lockfiles[], overrides[], warnings?, root_rule: all|graph|hub, package_overrides: graph|all|none, remote_checked, cycles: [[repo]], delivery[]}` (the last five fields and `reason` are additive). A workspace without package repositories has nothing to link (`applied: false` with a warning); a workspace WITH packages where nothing would be linked is a `precondition` error, never an empty plan.
- `via_hub=true` links the hub (an aggregator package that depends on two or more other workspace packages and that another repository depends on) instead of every package behind it; `hub` names it when the dependency graph has several candidates. When the root repository matches a team profile its `hub`, `via_hub`, `on_conflict`, `on_unpushed`, `package_overrides` and `root_only_graph` apply to whatever you do not pass: the result has `profile` and `profile_defaults`, and a decision the profile supplies is not asked again (tell the user which profile was applied).
- Errors: `input` for an invalid `on_conflict` / `on_unpushed` / `package_overrides` or an unknown `hub`; `precondition` when the workspace is not registered, a worktree folder is missing, a repository has no `origin`, a package's graph cannot be detected, nothing would be linked, a manual override conflicts and the decision is `abort`, or a branch is not on origin and the decision is not `continue`; `git` (`could not check branches on origin: <reason>`, `fetch failed`) when origin cannot be reached.
- Tell the user: the `pubspec.yaml` changes are temporary and uncommitted, which files changed (`repos[].pubspec`), and that `unlink_remote` (and `check_unlinked` in CI) takes them out before merging.

- Hub release plan: when the root reaches workspace packages through a hub (a member, or a git dependency of the root that is not one) `link_remote`, `push_workspace` (dry run) and `workspace_status` return `release_plan[{step, description, command, manual}]` (absent without a hub): merge the package PRs, tag them, update and tag the hub, pin the hub tag in the root (`unlink_remote` with `pin_dependency` and `drop_covered`), merge the root. Tell the user each step and which are manual.

### unlink_remote

Removes exactly the managed blocks `link_remote` wrote, gives back the manual entries a take-over kept and regenerates `pubspec_overrides.yaml`. If nothing else changed, every `pubspec.yaml` ends up byte-identical to its content before `link_remote`. Edits `pubspec.yaml` files, so it asks the user first.

- Arguments: `name` (required), `pin` (object `{package: tag-or-ref}`), `pin_dependency` (object `{package: ref}`), `drop_covered` (bool, default false), `offline` (bool, default false), `force` (bool, default false), `confirm` (bool).
- `pin_dependency` is the hub release step, root only: it edits only the `ref:` line of a regular git dependency of the root `pubspec.yaml` (show `pinned_dependencies[].diff` to the user), checks the ref on the origin of that dependency (missing: `input` error, nothing written; unreachable: typed `git` error; `offline` skips), never creates the tag, never touches `version:` and does not unlink. It returns `covered[{package, status: covered|unverified|not_covered, reason}]`: which managed overrides the pinned ref covers (`unverified` means it could not be proven: say so). `drop_covered: true` (only after the user agreed) removes exactly the covered entries (`dropped[]`) and keeps the rest; call `unlink_remote` again without it for what is left. Not combinable with `pin`; `drop_covered` needs `pin_dependency`.
- `pin` replaces that package's managed override with a pinned git override outside the block (same `url` and `path`, the given `ref`): the step after "merge the package, tag it". The pin stays in `pubspec.yaml` for the user to commit. Pinning a package without a managed override is an `input` error and changes nothing. Each pinned ref is first looked up on the origin of that package with `git ls-remote` over tags and branches: a tag or a branch of origin is accepted, a ref origin has as neither is an `input` error, a full 40-character commit sha cannot be looked up and is accepted with a warning (reported `checked: false` in `pins`), an origin that cannot be asked is a `git` error `could not check ref <ref> of <package> on origin: <reason>`, and the errors write nothing. `offline: true` skips the check (warning, `remote_checked: false`); ask the user first.
- `force`: if a managed block no longer holds exactly what `link_remote` wrote (a line changed, added or removed), the tool fails with a `precondition` error whose hint lists the changed lines per file and changes nothing in any repository. Show the lines to the user (a hand-edited `# flutree:sum` line is reported as "the checksum lines were edited"); only if they accept losing the edits, call again with `force: true`. Blocks written by older versions carry no fingerprint and are never checked.
- Confirmation like `link_remote` (elicitation, or `needs_user_input` with `unlinked: false` until called again with `confirm=true` after the user agreed). Running it on a workspace that is not linked changes nothing (`unlinked: false`).
- Result: `{schema: "flutree.unlink_remote/v1", workspace, unlinked, files: [{repo, pubspec, status: unlinked|unchanged|pinned_dependency, pinned?, restored?}], overrides[], warnings?, pins?: [{package, ref, kind: tag|branch|sha|ref, checked}], remote_checked}` (`remote_checked` is `true` only when origin was asked about at least one pin: it is `false` without a pin, with `offline: true`, and when every pin is a sha; `pins` is present only when something was pinned).
- Errors: `precondition` when the workspace is not registered, a worktree folder is missing or a block was edited (without `force`); `input` for a missing tag; `git` when origin cannot be queried.

### push_workspace

**Pushes to origin, needs the user's approval.** Pushes the workspace branch of every repository in dependency order (leaf packages first, the root last), only with `git push [-u] origin <branch>`: never forced, never the base branch or a detached HEAD, and it stops at the first failure.

- Arguments: `name` (required), `dry_run` (plan only, no confirmation), `confirm` (set only after the user approved), `offline` (plan from local refs, no ls-remote).
- Flow: 1) `push_workspace(name, dry_run=true)` and show the plan and warnings (uncommitted changes and managed blocks are not pushed). 2) After the user says yes, call again with `confirm=true`. A client that can elicit always asks the user itself; any other gets `needs_user_input` (`status: "confirmation_required"`, `pushed: false`) and nothing is pushed.
- Result: `{schema: "flutree.push/v1", workspace, dry_run, applied, order_source, plan[{order, repo, role, branch, path, commits, set_upstream, new_branch, action, reason}], pushed[], failed: null | {repo, branch, kind: rejected|network|credentials|git, message, hint, output?}, not_attempted[], warnings[]}`. `kind: rejected` means origin has commits the branch lacks: tell the user to run `flutree sync`.
- Errors: `precondition` (workspace not registered, worktree missing, detached HEAD, base branch checked out); `git` when origin cannot be queried (`could not check branches on origin`).

### check_unlinked

**Read-only.** Looks for flutree managed blocks in the `pubspec.yaml` files under a path; it is the same check as `flutree check-unlinked`, which CI and git hooks run to stop a temporary link from being merged.

- Arguments: `path` (a folder searched recursively, or a `pubspec.yaml`; default the server's working directory); `ci_snippet` (optional: `sh`, `pwsh` or `github-actions`).
- With `ci_snippet` nothing is checked: it returns `{schema: "flutree.ci_snippet/v1", kind, snippet}`, a copy-paste CI guard that needs only `git` (tracked `pubspec.yaml` files, same files and lines as the check; texts in [usage.md](usage.md#ci-guard-with-no-flutree-binary)). Show it to the user to add to their pipeline; flutree never writes it into their repositories. An unknown value is an `input` error.
- It only reads files, needs no registry, skips `.git`, `.dart_tool`, `build` and `node_modules` and never follows symlinks.
- Result: `{schema: "flutree.check_unlinked/v1", path, ok, checked, linked: [{file, workspace, line}]}`. `ok: false` is a normal result: show the files and tell the user to run `unlink_remote` with the workspace name.
- Errors: `input` when the path does not exist.

### sync_workspace

**Changes worktrees.** Brings `origin/<base>` into every repository of a workspace (root and packages), the MCP counterpart of `flutree sync`. Only the remote-tracking ref is fetched; the local `<base>` branch is never moved.

- Arguments: `name` (required), `strategy` (`merge` default: fast-forward when the branch has no own commits, else `git merge --no-edit origin/<base>`; `ff-only`; `rebase`, ask the user first because it rewrites commits), `repo` (one repository folder name), `dry_run`, `offline`, `confirm`.
- Flow: call with `dry_run=true` (changes no worktree, only fetches `origin/<base>`), show the plan, then call again without `dry_run` and with `confirm=true` after the user agreed. A client that can elicit asks the user itself; any other client gets `needs_user_input` (`status: "confirmation_required"`, `plan`) and nothing changes. A plan where nothing would change is returned as is, with nothing to confirm.
- A repository is skipped with a `reason` (uncommitted changes, detached HEAD, merge/rebase in progress, no base, no origin); never commit, stash or force for the user. A conflict is aborted and the worktree verified clean (`action: "conflict"`, `conflicts[]`) while the other repositories still sync; ask the user whether to resolve it by hand.
- When a `pubspec.yaml` changed, the overrides are regenerated (`pubspec_changed`, `overrides_regenerated`), and a linked workspace gets its managed blocks refreshed (`link_refresh`; `offline=true` keeps that refresh offline). A `pubspec.yaml` whose only uncommitted change is the `link_remote` managed block is set aside while git updates the branch and restored or regenerated afterwards (the file ends exactly as before when the update fails or conflicts); any other uncommitted change still skips the repository.
- Result: `{schema: "flutree.sync/v1", workspace, dry_run, offline, strategy, repos: [{repo, role, path, branch, base, action: up_to_date|fast_forward|merge|rebase|skipped|conflict|failed, applied, reason?, ahead, behind, conflicts[], pubspec_changed, overrides_regenerated[]}], summary: {repos, up_to_date, updated, skipped, conflicts, failed}, overrides_regenerated, overrides_error?, link_refresh?, warnings?}`. Read `summary`: skipped, conflicts or failed above zero is a partial sync (the CLI exits `3` for skipped, `1` for conflicts and failures).
- Errors: `precondition` when the workspace is not registered, `input` for an unknown `repo` or `strategy`; an unreachable origin is reported per repository (`action: "failed"`, typed git message).

### Team profiles

A **team profile** holds the defaults a team shares for one root repository (default `packages`, `base_branch`, `package_base`, `hub`, `branch_template`, `branch_pattern`, `sdk.manager`, `sync.update_local_base`, `copy_root_files`, `link_remote` defaults (`via_hub`, `on_unpushed`, `on_conflict`, `package_overrides`, `root_only_graph`), `cleanup.stale_days`). It lives in the user's local flutree config, never in a repository, and is matched to a root repository by its normalized origin URL (fallback: the root package name). flutree never adds, requires or reads a file committed in a repository, never fetches a profile on its own and never executes anything from one.

`plan_create`, `create_workspace`, `create_worktree`, `add_repo` and `link_remote` apply the matching profile automatically and report it: `plan_create` returns `profile` and `config_sources` entries `profile:<name>`, the `create_workspace` / `add_repo` results carry `profile`, `link_remote` carries `profile` and `profile_defaults`, and `prune` candidates carry `stale_profile` when the profile's `cleanup.stale_days` decided. Precedence: explicit tool arguments > the user's own project section > the matching profile > global config > defaults. A base branch or package list the profile decides is not asked again. Tell the user which profile was applied.

| Tool | Notes |
| --- | --- |
| `list_profiles` | Read-only. `{schema: "flutree.profile_list/v1", profiles: [{name, match: {origin?, package?}, packages?, base_branch?, package_base?, hub?, branch_template?, sdk?, sync?, copy_root_files?, link_remote?, cleanup?}]}`. |
| `get_profile` | `name` (required). Read-only. `{schema: "flutree.profile_show/v1", name, profile}`; an unknown name is an `input` error. |
| `import_profile` | `source` (a file path or an `https://` URL; ask the user where the team keeps it, never look inside a product repository), `dry_run`, `confirm`. Reads and validates the file (schema `flutree.profile/v1`, unknown keys and wrong types are `input` errors), writes nothing and returns `{status: "confirmation_required", applied: false, change: {schema: "flutree.profile_change/v1", name, source, new, changed, diff: [{key, old, new}], match}}`. Show the diff to the user and, only after an explicit yes, call again with the same `source` and `confirm=true` (a client that can elicit asks the user itself). `dry_run=true` only returns the change; an unchanged profile (`changed: false`) is never rewritten. Only `https://` URLs are accepted (a plain `http://` URL is an `input` error), redirects to non-https are refused, the download is limited to 1 MiB with a 15 second timeout; a failed fetch is a `precondition` error whose message starts with `Failed to fetch the profile` and the local profile is unchanged. |
| `sync_profile` | `dry_run`, `confirm`. Same flow as `import_profile` for the source in `FLUTREE_PROFILE_SOURCE` (wins) or the `profile.source` config key; no source is an `input` error (then ask the user for one and use `import_profile`). Never runs on its own. |
| `export_profile` | `name` (required), `out`, `confirm`. Without `out` nothing is written and the standalone YAML comes back in `content`; with `out` the file is written (an existing file is replaced) after the user confirms. `{schema: "flutree.profile_export/v1", name, path?, content}`. The file must not go into a product repository. |
| `remove_profile` | `name` (required), `confirm`. Always asks the user first. `{schema: "flutree.profile_change/v1", name, removed}`. |
| `show_config` | `project?` (absolute path of a root repository). Read-only. `{schema: "flutree.config_show/v1", project?, profile?, settings: [{key, value, source}]}` with `source` one of `project` (the user's own section), `profile:<name>`, `global` or `default`; the project section and the matching profile take part only with `project`. |

### Version drift: `server_outdated`

An MCP client keeps its server process alive across `brew upgrade flutree`, so the running server can
expose old tool schemas for days. On every tool call the server runs `<binary> --version` for the binary
its client config points to (the stable path, with a 2 second timeout, cached for about 60 seconds). When
that binary is newer (semantic version; an unparsable or `dev` version never warns, and a failing check
never fails the call), the result carries `server_outdated: {running, installed, hint}` with
`hint: "restart the MCP client to load the new tools"`, both in `structuredContent` and in the JSON text,
plus a text line starting with `WARNING server_outdated`. Tell the user to restart the client; never
restart or kill it. `flutree mcp doctor` reports `running_version`, `installed_version` and
`server_outdated` too (its handshake starts a fresh server, so it flags drift only when that fresh server
and `--version` disagree; the per-call check is what catches a long-running one). Test-only:
`FLUTREE_MCP_VERSION_CHECK_TTL` (a Go duration such as `0s`) replaces the 60 second cache; it is not a
supported setting.

### Existing tools

Names and arguments are unchanged apart from the new optional `confirm` on `complete_worktree` and `pubget`; descriptions now say when to use them.

| Tool | Notes |
| --- | --- |
| `list_worktrees` | `show_all`, `global_scope`. Read-only. Rows are `{name, branch, path, repo_root, status, reason?, package_count, member_count?}` (`package_count` is the number of package repositories, counted from every repository, not only the one you ran it in; `member_count` appears when a repository holds several packages in subfolders and is the number of packages); `status` is `active`, `missing`, `broken` (with `reason`) or `completed`, validated for every worktree of the workspace. |
| `create_worktree` | Legacy one-shot create without a confirmation step; prefer `plan_create` + `create_workspace`. |
| `add_repo` | `workspace_name`, `repos`, `scope`, `package_branch_source`, `package_base`, `sync_policy`, `reuse_existing_branch`, `copy_root_files`. `repos` entries are selectors, or `<repo>:<subpath>` for a package of a repository with no root `pubspec.yaml` (the first one creates its single worktree, later ones join it); the result lists `added_repos` (new worktrees) and `added_packages` (`<repo>:<subpath>`, present only for those repositories). `workspace_status` lists the members of such a repository under `members`, and `pubget` runs once per member. `relink` (default `true`): on a workspace that `link_remote` linked, `add_repo` re-runs `link_remote` (never asking, `on_unpushed=continue`) so the managed blocks cover the new repositories, and adds `link_refresh: {applied, repos[{repo, status, entries[]}], warnings[], error?}` (absent for a workspace that is not linked; the new branch is not on origin yet, so `warnings` says so). `relink=false` leaves the blocks as they are. When the refresh fails the repositories stay added, `link_refresh.error` says why and the tool result has `isError: true`: tell the user. |
| `remove_repo` | Destructive, asks the user first. `name`, `repo` (folder name, package name or path of a package repository), `force`, `dry_run`, `relink` (default `true`), `confirm`. Removes ONE package repository from a workspace: its worktree, registry entry, override entries and `.code-workspace` folder, and re-runs `link_remote` on a linked workspace. The branch is kept: `branch_command` is `git branch -d <branch>` (run in `branch_repo`). `dry_run=true` returns the plan with no confirmation. A worktree with uncommitted files or unpushed commits is refused with the tool error `details.at_risk[{name, repo_root, branch, dirty_files[], dirty_count, unpushed_commits, unpushed[{sha, subject}]}]` unless `force=true`; the root and `repo="<repo>:<subpath>"` are `input` errors (the hint says what to use instead). Without confirmation the result has `needs_user_input: true` and `plan`. Result `flutree.remove_repo/v1`: `{workspace_name, repo, name, path, branch, packages[], dry_run, removed, partial, requires_force?, at_risk[], branch_kept, branch_command, branch_repo, override_path?, package_overrides[], link_refresh?, warnings[], errors[{step, message}], container_path, agent_dir, agent_dir_reason}` (also as `structuredContent`). `warnings[]` names packages that still declare the removed one (never blocking). When a step after the removal fails the result is `partial: true` with `isError: true`; the worktree is already removed. Tell the user the location (`container_path`) and `agent_dir`. |
| `complete_worktree` | Destructive: removes the worktrees (branches stay). Refuses dirty worktrees unless `force`. Asks the user first (elicitation), or needs `confirm=true` after the agent asked. Check `workspace_status` first. A refused dirty worktree returns `details.at_risk: [{name, repo_root, branch, dirty_files[], dirty_count, unpushed_commits, unpushed[{sha, subject}]}]` in the tool error; the success result lists the same shape in `at_risk` (unpushed commits warn but never block, the branch is kept). Optional `delete_merged_branches=true` also deletes, after the worktrees are removed, each workspace branch whose merge into `origin/<base>` is proven by the detector prune and doctor use: `git branch -d` when merged (`merge_method: ancestor`), `git branch -D` only when a squash or rebase merge is proven (`merge_method: squash`); unproven, unpushed (`unpushed_commits`) and tied-base branches are kept. A record without a recorded base gets an inferred one (`base_branch`, `base_inferred`, `base_source`); on a tie `base_ambiguous: true` and `base_candidates[{base, compared_to, merged, merge_method}]` are reported and the branch is kept (there is no base argument here: ask the user which base is right, record it with `set_config` `project=<root>` `key=base_branch`, then call again). The result adds `branches: [{repo_root, branch, status: deleted|kept, reason?, compared_to?, merge_method?, unpushed_commits?, base_branch?, base_inferred?, base_source?, base_ambiguous?, base_candidates?}]`. |
| `pubget` | `name`, `force`, `confirm` (only needed with `force=true`). |
| `clean_worktree` | Acts on the managed worktree containing the server's working directory. |
| `get_config` / `set_config` | Keys `scope.root`, `workspace.generate`, `sdk.manager`, `cleanup.stale_days`, `sync.update_local_base`, `create.base_source` (`local`|`origin`). Optional `project` (absolute path of a root repository): the call then reads/writes that project's section of the user's local config with the per-project keys `packages`, `copy_root_files` (comma-separated), `base_branch`, `package_base.<selector>`, `sdk.manager`, `sync.update_local_base`, `branch_template`, `branch_pattern` and exactly the validation of `flutree config set --project` (invalid value: `input` error, nothing written). With `project`, `get_config` returns `{project, key, value, source}` (`project`, `global` or `default`) and `set_config` returns `{project, key, value}`; without it both are unchanged (`{key: value}`). Change configuration only when the user asks. |
| `unset_config` | `project` (required), `key?`. Removes one per-project key, or the whole section when `key` is omitted; removing something not set succeeds. Returns `{project, key}`. |
| `list_config` | `project?`. Without it: `{settings: [{key, value, source}], projects: [root paths with a section]}`; with it: `{project, settings: [{key, value, source: "project"}]}`. Read-only. |

Why separate tools: `unset_config` and `list_config` mirror `config unset` and `config list`, keep `get_config`/`set_config` single-purpose (one key in, one value out) and let clients mark the read-only and mutating tools differently. Saving project defaults lets a later workspace for the same repo be one `create_workspace` call with just the name.
| `get_version` | Binary version. |
