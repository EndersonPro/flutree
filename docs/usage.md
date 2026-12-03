# Usage Guide

## Install and run

Homebrew install (macOS arm64). Linux and Windows users can use the release archives (with `checksums.txt`) or Scoop; see the README Installation section:

```bash
brew tap EndersonPro/flutree
brew install EndersonPro/flutree/flutree
flutree --help
```

Homebrew upgrade:

```bash
brew update
brew upgrade flutree
```

Build from source (Go `>=1.25`):

```bash
go build -o ./flutree ./cmd/flutree
./flutree --help
```

Run tests:

```bash
go test ./...
```

## Architecture support matrix

- Homebrew binary target: `darwin-arm64`.
- Release archives: `linux-amd64`, `linux-arm64`, `macos-arm64`, `windows-amd64`, `windows-arm64`.
- Scoop (Windows) installs the Windows archives.
- Anything else (for example Intel macOS `x86_64`): build from source with Go.

## Command Summary

`flutree create NAME [OPTIONS]`
- Creates a new worktree and branch.
- Persists metadata in the global registry.
- Runs preflight checkpoints before any mutation is applied.
- `--no-package` enables explicit root-only creation and skips package metadata flow.
- `--no-package` conflicts with `--package` and `--package-base`.
- If a target branch already exists, asks for explicit reuse confirmation (or requires `--reuse-existing-branch` in non-interactive mode).
- Syncs the configured base branch before any new branch worktree creation.

After `flutree create` succeeds
- The output says where the workspace is (`Location`) and `Open your agent from`: the workspace folder when it has packages, the root worktree when it is root-only. `--json` adds `container_path`, `agent_dir` and `agent_dir_reason` (`next_step` is unchanged). `add-repo` reports the same fields.

`flutree add-repo WORKSPACE [OPTIONS]`
- Attaches additional repositories to an existing managed workspace.
- In interactive mode, missing branch/base values can be entered per attached repo.
- In non-interactive mode, the command never prompts and uses deterministic defaults (`source=<workspace branch>`, `base=main`) unless explicit overrides are provided.
- `--sync-policy auto|always|never` controls pre-create remote sync behavior for attached repos.
- On a linked workspace it re-runs `link-remote` for the new repositories (`--no-relink` opts out); see [add-repo](#add-repo).

`flutree remove-repo WORKSPACE --repo SELECTOR [OPTIONS]`
- Takes one package repository out of a workspace; see [remove-repo](#remove-repo).

`flutree push WORKSPACE [--dry-run] [--yes] [--offline]`
- Pushes the workspace branch of every repository in dependency order (see [push](#push)). Without `--yes` it only prints the plan.

Team profiles (shared, no files in the product repositories)
- `flutree profile list|show|export|import|sync|remove`: a team profile holds shared defaults (packages, base branch per repository, hub package name, branch template, `sdk.manager`, `sync.update_local_base`, `copy_root_files`, `link_remote` defaults (`via_hub`, `on_unpushed`, `on_conflict`, `package_overrides`, `root_only_graph`), `cleanup.stale_days`) for one root repository, keyed by its normalized origin URL (fallback: the root package name). It lives in your local config and is exchanged as a standalone `schema: flutree.profile/v1` file (YAML, JSON accepted on import) that the team keeps outside the product repositories. flutree never adds, requires or reads a file committed in a repository; a `.flutree.yaml` or profile file in a repo is ignored. See the README section "profile".
- `create`, `add-repo` and `link-remote` pick the matching profile automatically and report it (`profile` in `--json`, `profile:<name>` in `config_sources`).
- `flutree profile import <file|https-url>` validates the file (schema, unknown keys, types), shows the diff against the stored profile and asks; `--yes` is required without a terminal, `--dry-run` shows the diff only. Only `https://` URLs are accepted, redirects to non-https are refused, the download is limited to 1 MiB with a 15 second timeout, and a failed fetch is a typed error that leaves the local profile unchanged.
- `FLUTREE_PROFILE_SOURCE` (or `flutree config set profile.source <file|https-url>`) names the source `flutree profile sync` refreshes from, on demand only; nothing is ever fetched automatically or executed.
- `flutree config show [--project <root>] [--origin]` prints every effective value with its source: `flag`, `project` (your own section), `profile:<name>`, `global` or `default`.
- Precedence: CLI flags > project section (`config set --project`) > matching profile > global config > built-in defaults.

Project config (per root repository, local)
- Per-project defaults are stored in your local flutree config, never in the repository: `flutree config set --project <root> <key> <value>` with the keys `packages` (comma-separated), `base_branch`, `package_base.<selector>`, `sdk.manager`, `sync.update_local_base`, `branch_template` (placeholders `{name}`, `{ticket}`, `{desc}`), `branch_pattern` (regular expression every branch must match) and `copy_root_files` (comma-separated). A `.flutree.yaml` in a repo is ignored. See the README section "Project config (per root repository)".
- The MCP tools `set_config`/`get_config` (with `project`), `unset_config` and `list_config` do the same from an agent, with the same validation.
- `flutree config get <key> --project <root>` prints the effective value and its source; `flutree config list [--project <root>] [--json]` lists what is set; `flutree config unset --project <root> [<key>]` removes a key or the whole section.
- Precedence: explicit CLI flags > project section > matching team profile > global config (`flutree config`) > built-in defaults. `create` uses every key; `add-repo` uses `package_base`, `copy_root_files`, `sdk.manager` and `sync.update_local_base`.
- With a section present the dry plan prints which layer decided each value and `--json` adds `config_sources` and `config_file`. An invalid value exits `2` naming the key.

`flutree verify-remote WORKSPACE [--analyze]`
- Runs `pub get` (and with `--analyze` the analyzer) in a temporary copy of the root worktree without `pubspec_overrides.yaml`, to see whether the code resolves against the git refs CI will use. See the `verify-remote` section below.

`flutree config set scope.root PATH` / `flutree config get scope.root`
- Persists and reads the default discovery scope root.
- Scope resolution precedence for `create` and `add-repo`: explicit `--scope` > persisted `scope.root` > `.`.
- `scope.root` must be an existing reachable directory.

`flutree list [--all] [--global]`
- Lists managed entries for the current repository when running inside a repo.
- If running outside a repo, it falls back to the global registry view.
- Each status is validated (see [list](#list)), never assumed from the registry.

`flutree status WORKSPACE [--json]`
- Shows the validated state of one workspace (see [status](#status)).

`flutree doctor [--json] [--fix] [--yes]`
- Read-only health report; `--fix` applies only the safe repairs after confirmation (see [doctor](#doctor)).
- `--global` forces global registry scope from any current directory.
- `--all` also includes unmanaged Git worktrees discovered from `git worktree list --porcelain` for discovered managed repos.

`flutree complete NAME [OPTIONS]`
- `--delete-merged-branches` deletes, after the worktrees are removed, each workspace branch whose merge into `origin/<base>` is proven: `git branch -d` when it is merged, `git branch -D` only when the merge detector prune and doctor use proves a squash or rebase merge (`merge_method`). It reports the ones kept and why; unproven branches, branches with unpushed commits and branches whose base is a tie are kept.
- A record without a recorded base gets an inferred one (configured default base, then `origin/HEAD`, then the closest of `develop`, `main`, `master`): the branch outcome shows `base_inferred` and `base_source`; on a tie `base_candidates` lists the bases and the branch is kept.
- A refused dirty worktree lists, per repository, the uncommitted files and the unpushed commits (`details.at_risk` in the `--json` error). Unpushed commits warn but never block: the branch is kept, and `at_risk` in the `--json` result lists them.
- Remove-only MVP completion flow.
- Removes the worktree and keeps the local branch.
- If a tracked worktree path is already missing, it cleans the stale registry entry and reports success.

`flutree pubget NAME [OPTIONS]`
- Runs `pub get` in all package repos for a managed workspace in parallel.
- Runs root repo `pub get` only after package phase completes.

`flutree --version` / `flutree version`
- Prints the CLI version only (stable, parseable output).

`flutree update [--check|--apply]`
- Brew-only automatic update flow for Homebrew installations.
- `--check` reports availability without mutating.
- Default behavior (`flutree update`) applies update flow; `--apply` is an explicit equivalent.

## create

Options:
- `--branch TEXT`: target branch name for the root worktree, used exactly as given (case is kept). If omitted: `--branch-template`, else the project/profile `branch_template`, else `feature/<normalized-name>`.
- `--branch-template TEXT`, `--ticket TEXT`, `--desc TEXT`: expand a template such as `feature/{ticket}/{desc}`; `{ticket}` is used verbatim, `{name}` and `{desc}` are slugs, and `create --ticket ABC-123 --desc "refactor taxes"` gives `feature/ABC-123/refactor-taxes`. A placeholder without its flag is an input error naming it. Without `<name>`, `--ticket`/`--desc` decide the (lowercase) workspace name. A `branch_pattern` in the profile or project config makes `create`, `--from-existing` and `add-repo` refuse a non-matching branch.
- `--base-branch TEXT`: source branch for root worktree creation. Default: the project config or profile `base_branch`, else detected: `origin/HEAD` (local refs), then the local default branch (`main`, `master` or `develop`: the checked-out one, or the only one that exists). The plan marks a detected base `(detected)` and says where every base came from (`base_source` in `--json`). A base that does not exist, or none detected, is refused at plan time (exit `2`) with the list of existing branches. Package bases without `--package-base` are detected the same way.
- `--dry-run` never prompts: it implies `--non-interactive`, uses detected defaults, and exits `2` with an input error naming the missing flag (`--root-repo`, `--base-branch`, `--package-base <repo>=<branch>`) when a value cannot be detected.
- `--scope PATH`: execution directory scope used to discover Flutter repositories (default: current directory).
  - if omitted, `create` uses persisted `scope.root` when configured.
- `--root-repo TEXT`: explicit root repository selector for non-interactive usage. Accepts a repository name, package name, or a path (absolute, `~`, or relative to the current directory) to a Flutter repository, even outside `--scope`.
- `--no-package`: explicit root-only mode; skip package selection and package metadata prompts.
- `--package TEXT`: explicit package repository selector (repeatable); accepts the same name or path forms as `--root-repo`, and `<repo>:<subpath>` for a package of a repository that has no `pubspec.yaml` at its root (`--package hub:pkg_a --package hub:pkg_b`). Such a repository gets ONE worktree and one branch, each selected package is a workspace member with its own name, and its overrides carry the subfolder. A bare repository name for it is an input error that lists the candidates (`hub:pkg_a`, `hub:pkg_b`); a root repository needs its own `pubspec.yaml`.
- `--repo TEXT`: alias of `--package` (repeatable).
- `--package-base TEXT`: per-package base branch override in `<selector>=<branch>` format (repeatable; default: project config or profile, else detected like `--base-branch`). One base per repository: the packages of `hub` share `--package-base hub=main`. Every package base branch must exist locally or on `origin`; otherwise `create` fails before changing anything with `Base branch '<b>' does not exist in <repo>.` (hint `Pass --package-base <repo>=<branch>.`, exit code 2).
- `--workspace/--no-workspace`: enable or disable VSCode `.code-workspace` generation (enabled by default).
- `--yes`: acknowledge dry plan automatically only when `--non-interactive` is enabled.
- `--non-interactive`: disable prompts; requires explicit `--yes` and `--root-repo`.
- `--reuse-existing-branch`: allow reusing existing local branches without interactive prompt (required in non-interactive mode when target branch already exists).
- `--sync-with-remote`: fetch each base branch from origin and start every worktree from `origin/<base>` (needs network). Without it each worktree starts from the local `<base>` (or from `refs/remotes/origin/<base>` with `create.base_source origin`), and the plan warns per repository when the local `<base>` is behind `origin/<base>` (local refs, no fetch), suggesting this flag or `flutree sync <workspace> --ff-only` right after creating.
- Case collisions: new branches are checked against local refs under `refs/heads` (loose or packed). An exact directory spelling wins under the same parent; remote-tracking refs never block the plan. On a case-insensitive repository (`core.ignorecase=true`), `feature/ABC-1/x` next to an existing `feature/abc-1/*` is refused at plan time with exit `2`, up to five local ref examples, the omitted count if any (`details.omitted_refs` with `--json`), and a local spelling to use (`--ticket abc-1` or `--branch feature/abc-1/x`). On a case-sensitive repository it only warns. After each worktree is created flutree checks that its `HEAD` resolves and rolls the create back when it does not.
- Bases are recorded as branch names and resolved with full ref names (`refs/heads/<base>`, `refs/remotes/origin/<base>`); a local branch literally named `origin/<x>` is warned about by `create` and `doctor` and never deleted.
- `--from-existing`: join or restore a ticket whose branches already exist (pushed by a teammate, or kept after `complete`). Per repository it uses the branch that exists, matched case-insensitively with its real name (`Feature/ABC-1/x` when that is what the repository has; `branch_plan[].requested_branch` keeps what you asked), locally or on `origin`, and creates it from the base branch only when neither has it; it never creates a branch that exists. `origin` is only fetched: nothing is reset, rebased or forced. An origin-only branch becomes a local branch tracking `origin/<branch>`, a local branch behind `origin` is fast-forwarded (no local commit is ever lost), one with commits of its own is kept as it is, and the upstream is set to `origin/<branch>`. A local branch that diverged from `origin` refuses the whole create before anything is made (`precondition` error, exit `1`, `details {repo, branch, ahead, behind}`); two branch names that differ only by case in one repository are an error too. The plan lists, per repository, the branch and its source (`local`, `origin`, `both`, `new`) with ahead/behind; `--json` adds `branch_plan` to the result. An unreachable `origin` is the typed `fetch failed` error. When a pushed pubspec already holds a flutree managed block, the result reports `linked`, `linked_files` (`{file, workspace, line}`) and, when the block names another workspace, `linked_as`; nothing is changed in those files.
- `--branch-for <repo>=<exact ref>` (repeatable): only with `--from-existing`; picks the exact branch spelling for one repository when its branches differ only by case at different commits; `--branch` keeps applying to every other repository. On a case-insensitive file system (git's `core.ignorecase=true`, as on macOS and Windows) the hint offers only the local spelling, and picking an origin spelling that would collide by case with an existing local branch is refused at plan time (nothing is created): use the local spelling or rename the local branch with `git branch -m`. Branches that differ only by case at the *same* commit need nothing: they are one branch (the local one is reused, it tracks the remote's real spelling, and the plan reports `case_variants` and `resolution: same_commit`). At different commits the refusal lists each ref with its commit and ahead/behind counts.
- A branch checked out in another worktree (also for plain `create`) is refused with an error that names that worktree; when it belongs to a registered workspace the hint names the workspace and suggests working in it (`flutree status <workspace>`, `flutree add-repo <workspace> --repo <repo>`) or completing it first. flutree never makes a second checkout of a branch.
- `--offline`: only with `--from-existing`; read local refs (including `origin/*` as last fetched) instead of asking `origin`, with a warning that they may be stale.

Interactive scope navigator:
- If the resolved scope (`--scope` > `scope.root` > current directory) has no Flutter repositories, the wizard opens a folder navigator instead of failing. On the root step, `ctrl+o` opens it at any time to change folder.
- Navigator keys: `Up`/`Down` (or `j`/`k`) move, `Enter` opens the highlighted folder (`..` goes up), `Tab` selects the current folder as scope, `Esc` goes up one folder (and, at the folder the navigator opened at, goes back or cancels when there is no previous scope). Folders that are Flutter repositories are marked `[flutter]`.
- Pressing `Tab` on a folder that is itself a Flutter repository selects it directly as the root (the root list is skipped) and offers the repositories of its parent folder as packages.
- On the packages step, `ctrl+o` opens the navigator in "add packages" mode: `Tab` on a Flutter repository adds it selected, `Tab` on any other folder adds the repositories found under it (unselected); then the wizard returns to the packages step. `Esc` returns without changes. Repeat to gather packages from unrelated folders.
- Discovery runs in the background and shows `Scanning <dir>…` until results arrive.
- Key hints wrap at narrow widths and long paths are shortened from the left with `…`.
- A package base branch that does not exist is reported on the branches step and the wizard does not proceed.
- A failed `create` deletes the branches it created in that run (never branches that already existed).
- Selecting a folder discovers its repositories; if none are found the navigator stays open and shows `No Flutter repositories found in <dir>.`.
- The root and package steps filter as you type (case-insensitive over repository name, package name and path); `Backspace` edits the filter, `Esc` clears it. Package selections made before filtering are kept.
- When the scope was chosen in the navigator and differs from `scope.root`, the review step shows `Save <dir> as default scope (scope.root)` (on by default, `s` toggles it). It is persisted only after a successful apply.
- Non-interactive mode and explicit flags are unchanged.

Two-phase flow:
- phase 1: dry-plan preview prints selected root/packages, branches, commands, and file outputs.
- phase 2: single final confirmation token gate before any `git worktree add` and file/registry mutation.

Examples:

```bash
flutree create auth-fix --branch feature/auth-fix --scope .
flutree create auth-fix --scope ~/code --root-repo app-root --no-package --yes --non-interactive
flutree create auth-fix --scope ~/code --root-repo app-root --package package-core --package package-ui
flutree create auth-fix --scope ~/code --root-repo app-root --package package-core --package-base package-core=develop --yes --non-interactive
flutree create auth-fix --scope ~/code --root-repo app-root --package hub:pkg_a --package hub:pkg_b --package-base hub=main --yes --non-interactive
```

Generated destination path format:

`~/Documents/worktrees/<worktree-name-slug>/`

Generated worktrees are grouped into:
- root: `~/Documents/worktrees/<worktree-name-slug>/root/<root-repo-folder>/`
- packages: `~/Documents/worktrees/<worktree-name-slug>/packages/<package-repo-folder>/`

Package override output:
- `flutree create` writes one `pubspec_overrides.yaml` in the selected root worktree when at least one package is selected; root-only workspaces (`--no-package`) get no override file.
  - It keeps every `dependency_overrides` entry already declared in the root `pubspec.yaml` (version, `path`, `git`, `hosted`), because a `pubspec_overrides.yaml` replaces those instead of merging with them. Relative paths that point outside the repository are rebased so they still resolve from the worktree; selected package worktrees win on conflict.
  - The file is ignored through `.git/info/exclude` (never committed); the tracked `.gitignore` is not modified.
- dependency paths target selected package worktree paths.
- Each selected package worktree also gets its own `pubspec_overrides.yaml`, because `flutree pubget` resolves inside every package and pub only reads the overrides of the package it resolves.
  - It points every selected package that package depends on, directly or through other selected packages, at that package's worktree. A sibling the package reaches only through a dependency that is not a workspace package (a hub) counts too when its `pubspec.lock`, or the hub's `pubspec.yaml` in the pub cache, lists it; when neither exists it is simply not known yet and `create` never fails because of it.
  - Same rule whether or not the workspace was ever linked: `create`, `add-repo`, `remove-repo`, `sync`, `link-remote` and `unlink-remote` regenerate these files with one function, so after `link-remote` and `unlink-remote` every `pubspec_overrides.yaml` is byte-identical to the one right after `create` (and to a fresh `create` of the same workspace). A local `pub get` in a package resolves its siblings from the worktrees, linked or not. Any dependency spec counts (`path`, `git`, hosted or version). It never lists the package itself or selected packages outside its graph; paths are relative to the package worktree.
  - It carries the package's own `dependency_overrides` with the same rules as the root file (relative paths that leave the repository are rebased, paths inside the repository are kept). Precedence: selected worktrees, then entries already in the file (your edits survive), then the package's own overrides, then derived path dependencies.
  - A package that needs no entry gets no file. A package that uses Dart pub workspaces (`resolution: workspace`) is skipped; the result reports a `skipped` entry with a note.
  - Each file is ignored through that package repository's `.git/info/exclude`, so the worktree stays clean and `complete` works without `--force`.
  - `create` and `add-repo` report them in the `package_overrides` list of the `--json` result (`{repo, path, status, note?}` with status `written`, `unchanged` or `skipped`). `add-repo` regenerates the files of all package worktrees, since a new package can be a dependency of existing ones.
- `pubspec.yaml` is never modified by this workflow. The one exception is the opt-in `flutree link-remote` (see [link-remote](#link-remote)), which writes a marked block into `dependency_overrides` and is undone by `flutree unlink-remote`.

VSCode workspace output (MVP):
- When `--workspace` is enabled, the generated workspace contains only:

```json
{
  "folders": [
    { "path": "root/root-app" },
    { "path": "packages/core-pkg" }
  ]
}
```

- `settings`, `tasks`, and `launch` are intentionally omitted in this phase.

## list

Options:
- `--all`: include unmanaged worktrees in the output table.
- `--global`: force global registry scope from any current directory.

Scope behavior:
- `flutree list`: repo-scoped when running inside a repository, global fallback outside repositories. Each row carries `package_count` (package repositories of the workspace, counted from every repository) and, when a repository holds several packages in subfolders, `member_count` (the packages themselves).
- `flutree list --global`: always global scope, independent of CWD.
- `flutree list --global --all`: global scope plus unmanaged rows across all selected repositories.

Output fields:
- `Name`: managed name, or `-` for unmanaged rows.
- `Branch`: tracked branch for managed, detected branch for unmanaged.
- `Path`: filesystem path.
- `Size` and `Age`: disk size of the workspace (every regular file, symlinks skipped) and days since creation (`created_at`, else the folder's modification time); older than `cleanup.stale_days` shows `(stale)`. `--json` adds `size_bytes`, `age_days` and `stale`.
- `Status`: `active`, `missing`, `broken`, `unmanaged`, or `completed`. A `broken` row shows its reason (`source_repo_missing`, `gitdir_missing` or `not_registered_in_source`; `reason` in `--json`).

Status validation, for every worktree of the workspace: the folder exists; `git -C <path> rev-parse --git-dir` succeeds; the source repository (`repo_root`) exists and is a git repository; the path appears in `git -C <repo_root> worktree list --porcelain`. The workspace status is the worst of its worktrees: `broken`, then `missing`, then `active`. One `git worktree list` runs per source repository.

Notes:
- In the current remove-only MVP flow, completed records are removed from registry, so `completed` is uncommon unless injected externally.

## status

`flutree status WORKSPACE [--json]` prints one row per worktree (root and packages) with its status (and reason when `broken`), dirty state and ahead/behind, plus warnings.

- `--json` prints the same object as the MCP `workspace_status` tool: `{name, branch, status, reason?, container_path, workspace_file?, root, packages[], pubspec_overrides, linked, linked_files[], stale_overrides[], ready_to_push}` (`linked` is true when a `pubspec.yaml` of the workspace holds a `link-remote` block; `stale_overrides` is `[{file, package, ref, branch}]`, empty when none, see [link-remote](#link-remote)); each worktree has `{name, role, path, repo_root, branch, status, reason?, exists, dirty, dirty_error?, base_branch?, ahead?, behind?, ahead_behind_note?, compared_to?, local_base_behind?, base_warning?}`. A repository whose packages live in subfolders (one worktree, several members) also has `members: [{package, subpath, path, pubspec_overrides: {path, exists, entries}}]` and no `pubspec_overrides` of its own.
- When `refs/remotes/origin/<base>` exists, `ahead`/`behind` are measured against it (`compared_to`), `local_base_behind` says how far the local `<base>` is behind it and `base_warning` explains it, for example `local develop is 270 commits behind origin/develop; ahead/behind is measured against origin/develop`. Without that ref the local base is used. flutree never fetches; run `git fetch` to refresh the refs.
- A worktree whose `HEAD` does not resolve is `broken: HEAD does not resolve (<ref>)`, never `clean`, without ahead/behind; the JSON carries `head_ok` (`false`) and `head_ref` for every existing active worktree.
- `ready_to_push` is `{repos[{repo, role, branch, unpushed_commits, on_origin: true|false|null, on_origin_local?: true|false|"unknown", refs_fetched_at?, new_branch}], total_unpushed, missing_on_origin[], remote_checked}`: the commits that no origin ref contains and the workspace branches origin does not have yet. It is computed from local refs only (status never fetches). `on_origin` is `true` when `refs/remotes/origin/<branch>` exists, `false` when the repository has origin remote-tracking refs but not this branch, and `"unknown"` when it has no origin ref at all (never fetched or pushed, or no origin remote); `--remote` replaces the local answer with `git ls-remote`. `new_branch` is `on_origin: false`; `missing_on_origin` lists only new branches with commits of their own, so a fresh workspace whose branches have no commits beyond the base reports `new_branch: true`, `unpushed_commits: 0`, an empty `missing_on_origin` and the text `nothing to push` (as `flutree push` does). The text also the text prints a short `Ready to push` line. `flutree status <ws> --remote` (MCP `remote=true`) asks origin with `git ls-remote` instead; an origin that cannot be queried never fails the command (exit 0): see below. Each repository also carries `remote_checked`, `remote_source` (`origin`|`local_refs`) and, from local refs, `local_refs_fetched_at` (mtime of FETCH_HEAD; text: "based on local refs from <time>, may be stale"); the block has `remote_source` (`origin`|`local_refs`|`mixed`). When origin cannot be queried (`--remote`), status never fails: that repository reports `on_origin: null`, `remote_checked: false` and `remote_error: {kind: network|credentials|no_origin|unreachable, message, hint?}`, the text says "origin not checked: <repo> (<kind>: <reason>)", and it is never in `missing_on_origin`. `flutree push` pushes what is listed. **When origin was not checked** (`remote_checked: false`, the default local-refs mode), `on_origin` is `null`: the local answer is in `on_origin_local` (`true`, `false`, or `"unknown"` with no origin ref at all) with `refs_fetched_at`, and the text says "not seen on origin: <repos> (local refs from <time>, may be stale)", never "branch not on origin"; only when origin was really checked (`--remote`) does `on_origin` carry `true`/`false` and the text say "branch not on origin".
- The exit code is `0` whenever the workspace is registered, whatever its status; an unknown workspace is a `precondition` error.

## doctor

`flutree doctor [--json] [--fix] [--yes] [--prune-worktrees] [--base BRANCH]` is a read-only health report grouped by check with `[OK]`, `[WARN]` and `[ERR]`: `registry_vs_disk` (entries without a folder `[ERR]`, unregistered folders under `~/Documents/worktrees` `[WARN]` with their `kind`: `live_worktree`, `dead_git`, `empty_or_non_git` or `foreign_git`; remove them with `flutree prune --include-unregistered`), `worktree_health` (broken worktrees), `prunable_worktrees` (per source repo, from `git worktree list --porcelain`), `source_repos` (source clone gone), `merged_branches` (merged into `origin/<base>`, or the local base without an origin ref: ancestors, squash or rebase merges and, with `gh`, branches origin deleted after a merged pull request; a record without a recorded base gets an inferred one marked `base_inferred`, and `--base BRANCH` forces one; a tie between equally close bases is listed with `base_ambiguous` and `base_candidates` and never acted on; a branch whose reflog is gone is reported as "merge state unknown: reflog unavailable", never as unmerged), `dirty_worktrees`, `disk_usage` (per workspace, symlinks skipped), `linked_overrides` (only when a workspace holds a `link-remote` block: `[WARN]` with the `unlink-remote` command, and one `[WARN]` per stale override), `mcp_binary` (path, live handshake, client entries) and `git_refs` (only when it finds something: a worktree whose `HEAD` does not resolve `[ERR]`, with what to check, and a source repository with a local branch named `origin/<x>` `[WARN]`).

- Exit code `0` when there is no `[ERR]`, `1` otherwise.
- `--json` prints `{schema: "flutree.doctor/v1", ok, summary: {ok, warn, err}, checks: [{id, title, status, items[]}], fixes[], applied?}`.
- `--fix` lists the safe actions (remove registry entries whose folder is gone, together with the git metadata of exactly those flutree worktrees, never worktrees you added yourself; a workspace whose root folder is gone while package folders still exist is skipped and the report suggests `flutree complete <ws> --force`), asks for confirmation and applies only those. Without a terminal it needs `--yes` and otherwise exits `2` without changing anything. With `--fix --prune-worktrees` it also plans `prune_worktrees` (`git worktree prune`) in every known source repository that lists worktrees whose folder is gone; that drops the metadata of worktrees flutree does not manage too, so it is opt-in. `--base BRANCH` forces the base of the `merged_branches` check. It never deletes folders or branches; removing folders is `flutree prune`.

## prune

`flutree prune [--dry-run] [--yes] [--all] [--select WORKSPACE]... [--stale-days N] [--include-unregistered] [--base BRANCH] [--json]` lists the workspaces that are merged into `origin/<base>` (or the local base without an origin ref), broken, missing or older than `cleanup.stale_days` (default 60), with size, age, dirty state and merge state.

- Without `--stale-days`, a workspace whose root repository matches a team profile that sets `cleanup.stale_days` uses that value (`stale_profile` in `--json`). A workspace whose root repository cannot be located keeps the global value; `--stale-days` always wins.

- Without `--yes` and without a terminal it is a dry run and exits `0`; in a terminal it offers a numbered selection.
- `--yes` removes only the safe candidates (merged and clean, or missing). A broken workspace whose folder still exists cannot be checked by git, so it may hold the only copy of uncommitted work: it is reported as unverified and needs `--select <workspace>`. Dirty or unmerged workspaces need `--select <workspace>`, and the report lists the uncommitted files and unmerged commits that would be lost.
- Healthy worktrees are removed like `flutree complete`; broken ones (source clone gone) have their folder and registry entry deleted, only inside `~/Documents/worktrees` and without following symlinks. A workspace whose folders are already gone is removed whatever its layout (registry entry plus git worktree metadata), through the same routine `complete` and `doctor --fix` use. Branches are always kept.
- Merge detection: A branch counts as merged when it is an ancestor of the base, when its content is already in the base (a squash or rebase merge: merging it would change nothing; `merge_method` is `squash`), or when origin deleted it and the GitHub CLI (`gh`) reports a merged pull request whose head is the branch's current tip, so later commits keep it unmerged (`merge_method` is `forge_pr`; `gh` is optional and is skipped silently when it is missing, fails or has no network). A merge state that cannot be told (for example a branch whose reflog is gone) stays unmerged, never merged.
- Base inference: A worktree recorded without `base_branch` is not skipped: its base is inferred, in this order, from the configured default base of the repository (`base_branch` or `package_base` of the project section, see `config set --project`), from `origin/HEAD` (the default branch of origin) and from the closest of `develop`, `main` and `master` by merge-base distance; an inferred base must exist in the repository. Inferred bases are marked: `base_inferred: true` (with `base_branch` and `base_source`: `config`, `origin_head`, `closest` or `flag`) in `--json` and "inferred" in the text. When no base can be inferred the worktree stays unverified (never safe, never merged). `--base <branch>` forces one base for every check, over the recorded one. When several bases are equally close (for example `develop` and `main` at the same distance) flutree never picks one silently: each worktree reports `base_ambiguous: true` and `base_candidates[{base, compared_to, merged, merge_method}]` with the merge state against every tied base (two bases on the same commit are one base, not a tie), and the text report names them. Merged into every tied base keeps the merged verdict; merged into only some of them, or into none, is reported but the worktree is never safe to remove on that guess (merged into only some counts as unverified; `unmerged_commits` keeps the real count against the first candidate); `doctor` lists the merge and the tie without acting on it, and `--base <branch>` decides. With `--delete-merged-branches`, `complete` infers the base the same way only for a record without `base_branch`; on a tie it keeps the branch and says so, and since `complete` has no `--base` the way out is `flutree config set --project <root> base_branch <branch>` (MCP: `set_config` with `project`) followed by running `complete` again.
- `--all` selects every registered workspace; the report still lists what would be lost and removal still needs `--yes` or the interactive confirmation. `--stale-days 0` treats every workspace as stale.
- Unregistered folders under `~/Documents/worktrees` are always listed with a `kind`: `live_worktree` (a worktree of a source repository; one the registry does not know has `owner_from_gitdir: true`, see below), `dead_git` (git metadata gone), `empty_or_non_git` (empty or plain folder, or a symlink) or `foreign_git` (the owner cannot be resolved; never removed). A live worktree of a repository the registry does not know is a `live_worktree` too, with `owner_from_gitdir: true`: its owner (`repo_root`) is resolved from the `gitdir` in its `.git` file and confirmed by that repository's own `git worktree list`; `prune --include-unregistered` removes it with `git worktree remove` in that repository under the usual rules (uncommitted files shown, unpushed commits refused unless named in `select`). `foreign_git` is kept only when the owner cannot be resolved. When the folders of a workspace are already gone, `removed[]` reports what happened to git's metadata per worktree in `git_metadata[{name, path, status, message, manual_fix}]` (`applied`, `already_gone`, `skipped` or `failed`); the message never says the metadata was removed when git still lists the worktree, and paths through a symlink are compared with symlinks resolved. When git refuses to drop the metadata (for example the worktree is locked), that workspace is reported as `failed`, its registry entry is kept so a later `prune` or `doctor --fix` can retry, `prune` exits non-zero, and the `git_metadata` entry carries `manual_fix`, the exact commands to run by hand (`git -C <repo> worktree remove --force --force <path>`, `git -C <repo> worktree prune`, then `flutree prune --yes`); the text output prints them under the failed entry. `--include-unregistered` removes them under the same rules: `--yes` takes only the safe ones, the others need `--select <path relative to ~/Documents/worktrees>`, nothing outside the root is touched, symlinks are removed as links and never followed, live worktrees go through `git worktree remove`. A checkout whose git metadata is gone cannot be verified (`cannot verify unpushed work: branch <b> not found locally or on origin`) and needs an explicit `--select`.
- `--json` prints `{schema: "flutree.prune/v1", dry_run, stale_days, candidates[], summary, removed[], unregistered[]}`.

## complete

Options:
- `--yes`: skip interactive confirmation.
- `--force`: force worktree removal (also allows dirty worktree completion).
- `--non-interactive`: disable prompts; requires explicit confirmation via `--yes`.

Examples:

```bash
flutree complete auth-fix --yes
flutree complete auth-fix --yes --delete-merged-branches
flutree complete auth-fix --non-interactive --yes
```

## pubget

Options:
- `--force`: run cleanup before `pub get` (`flutter clean` for Flutter repos, remove `.dart_tool` for Dart repos) and remove `pubspec.lock`.

A repository whose packages live in subfolders has no `pubspec.yaml` at its root, so `pub get` runs once per member, in the member's folder; `--json` lists one `packages[]` entry per member with a `subpath`.

Examples:

```bash
flutree pubget auth-fix
flutree pubget auth-fix --force
```

## verify-remote

`flutree verify-remote <workspace> [--analyze] [--json]`

- Copies the root worktree's source tree to a temporary directory outside the workspace (without `.git`, `.dart_tool`, `build` and `pubspec_overrides.yaml`), runs `pub get` there with the same tool detection as `pubget` (flutter or dart) and, with `--analyze`, `flutter analyze` / `dart analyze`. The copy is removed always, also on failure and on Ctrl-C.
- Never modifies the workspace: `git status --porcelain` and every `pubspec_overrides.yaml` are compared before and after and the report says so.
- Path dependencies that point outside the repository resolve against the copy's location, so they are reported as warnings and not rewritten.
- Needs the network and git credentials for git dependencies; git terminal prompts are disabled. Network and credential failures are named in the step (`kind`), URL credentials are redacted.
- Exit `0` when every step passes, `1` otherwise. `--json` prints schema `flutree.verify_remote/v1`.

```bash
flutree verify-remote auth-fix
flutree verify-remote auth-fix --analyze --json
```

## link-remote

`flutree link-remote <workspace> [--dry-run] [--on-conflict take-over|keep|abort] [--on-unpushed continue|abort] [--via-hub [--hub <package>]] [--root-only-graph] [--package-overrides graph|all|none] [--offline] [--non-interactive] [--yes] [--json]`

Opt-in, and the one place where flutree edits `pubspec.yaml`. While a ticket spans several repositories you resolve packages locally through `pubspec_overrides.yaml`, but CI resolves the committed `pubspec.yaml`. `link-remote` writes git overrides into the `pubspec.yaml` files of the workspace:

```yaml
dependency_overrides:
  # flutree:managed-begin feature-login
  # Temporary: remove before merging into develop
  core:
    git:
      url: git@github.com:team/core.git
      ref: Feature/ABC-1/login
      path: packages/core        # only when the package lives in a subfolder of its repository
  # flutree:managed-end
```

- The root gets an override for EVERY workspace package, even one it reaches only through a hub that is not a workspace member: the root's overrides apply to the whole graph, so they win over whatever the hub pins. `--root-only-graph` (or the profile's `link_remote.root_only_graph`) falls back to the strict graph: only what the root's `pubspec.yaml` reaches.
- Each package repository gets an override for every sibling in its own resolved graph, because pub ignores the overrides of a package's dependencies and a package's CI resolves that package alone. The graph is read from the package's `pubspec.lock` (tracked, or the local one `pub get` left), else from the hub's `pubspec.yaml` in the pub cache or in a local clone with the same origin URL; if neither exists link-remote stops and tells you to run `pub get` there or to pass `--package-overrides all` (every package gets every sibling) or `none` (only the root is linked). Every entry reports why it is there (`reason`: `direct`, `lockfile`, `hub`, `all`) in the text and in `--json`. A package inside a repository's subfolder gets its own block in its own `pubspec.yaml`. A sibling from the SAME repository that a package declares by git URL (not by a relative `path:`) also gets an override pointing at the ticket branch, because that package's own CI would resolve it from the default branch; `path:` siblings already follow the branch and stay untouched. `--package-overrides all` never gives a package an override for the root application and does not count its extra lines as dependencies, so `cycles` only lists real ones.
- A workspace with packages where nothing would be linked exits non-zero with an explanation instead of printing an empty plan.
- The `ref` is the branch checked out in that package's worktree (read from git, so the spelling and case can differ per repository); the `url` is the `origin` URL of its repository. An origin URL that embeds credentials is refused: it would end up in a committed file.
- Only whole lines between the markers are added. Comments, order, blank lines and every entry outside the block are untouched. If `dependency_overrides` is absent the block creates it (and `unlink-remote` removes it again); a `dependency_overrides` in flow style (`{}`) is refused with a clear error.
- A package may already have a manual override outside the block. Nothing is duplicated: you choose `take-over` (flutree replaces it while linked, moves the manual lines into the file's single managed block as `# flutree:was` comments tagged with the line they had, and gives them back on unlink exactly where they were), `keep` (the manual entry stays, nothing is linked for that package) or `abort`. In a terminal you are asked; with `--on-conflict` the choice is made for you; without a terminal and without the flag it aborts with an error and changes nothing.
- Before writing, each referenced branch is looked up on origin with `git ls-remote --heads` (nothing is fetched). This happens before anything is decided or written: if origin cannot be queried (authentication, HTTP 403, DNS, timeout) link-remote stops with `could not check branches on origin: <reason>`, and `--on-unpushed continue` does not hide it; `--offline` plans without the check (a warning, `remote_checked: false` in `--json`). An unpushed branch is a warning and you choose `continue` or `abort` (`--on-unpushed`; abort when there is no terminal). The result lists the recommended push order, packages included: leaf packages first, packages that depend on them next, the root last. Repositories that override each other are reported as a cycle (`cycles`): push all of them before either CI can pass. The plan also prints the delivery consequences (`delivery`): a package's CI only passes once the sibling branches it points to are pushed; every repository with a block, packages included, runs `unlink-remote` (or `--pin`) before merging into its base; `check-unlinked` belongs in every repository's CI.
- The `pubspec_overrides.yaml` of the root and of every package is regenerated: the committed overrides (the new git ones included) are carried and every workspace package, also one inside a repository's subfolder, is swapped to its worktree path, so a local `pub get` keeps resolving to the worktrees.
- Repositories that track `pubspec.lock` are reported (`tracked_lockfiles` and a warning): it must be refreshed against the remote refs: run `pub get` in a clean checkout of the pushed branch (without `pubspec_overrides.yaml`) and commit the result. `flutree verify-remote` does not do it: it only checks, in a temporary copy, that the root resolves against the remote refs, and never changes `pubspec.lock`.
- `--via-hub` links the hub (an aggregator package that depends on two or more other workspace packages and that another repository depends on) instead of every transitive package: the other repositories override the hub and the hub's own `pubspec.yaml` links its packages. The hub is detected from the dependency graph; several candidates need `--hub <package>`. A matching team profile (`flutree profile`) names the hub (`hub`) and supplies defaults for `--via-hub`, `--on-unpushed`, `--on-conflict`, `--package-overrides` and `--root-only-graph`; a flag always wins and `--json` reports `profile` and `profile_defaults`.
- `--dry-run` writes nothing (it still checks origin). flutree never commits or pushes: it only changes the files, and `git status` shows them as modified `pubspec.yaml`.
- `--json` prints `flutree.link_remote/v1`; see the README for the field list. A root-only workspace has nothing to link and reports a warning.

`status` and `doctor` show whether a workspace is linked: `flutree status <ws> --json` has `linked` and `linked_files`, and `doctor` adds a `linked_overrides` warning (only when something is linked). Both compare the `ref` of every managed override with the branch actually checked out in the repository it points to: a mismatch (the branch was renamed or switched after `link-remote`) is a stale override, shown as `Stale override:` in `status`, as an extra `[WARN]` of `linked_overrides` in `doctor`, and as `stale_overrides[{file, package, ref, branch}]` in `--json` (also in the MCP results). Re-run `flutree link-remote <workspace>` to refresh it. Read-only.

```bash
flutree link-remote feature-login --dry-run
flutree link-remote feature-login --on-conflict take-over --on-unpushed continue
flutree link-remote feature-login --via-hub --json
flutree link-remote feature-login --package-overrides all --offline --dry-run
```

When the root reaches workspace packages through a hub (a workspace member, or a git dependency of the root that is not one), `link-remote`, `push --dry-run` and `status` print the full release order, each step with the command that does it or "(manual)": (1) merge the package PRs; (2) tag the packages, if the team does so; (3) update the hub on a ticket branch to the merged or tagged refs, then merge and tag it; (4) pin the hub tag in the root and remove the overrides it covers (`flutree unlink-remote <workspace> --pin-dependency <hub>=<tag> --drop-covered`); (5) merge the root. See [unlink-remote](#unlink-remote) for step 4.

## unlink-remote

`flutree unlink-remote <workspace> [--pin <package>=<ref>]... [--pin-dependency <package>=<ref>]... [--drop-covered] [--offline] [--force] [--json]`

Removes exactly the managed blocks, gives back the manual entries a take-over kept and regenerates `pubspec_overrides.yaml`. If nothing else changed, each `pubspec.yaml` ends up byte-identical to its content before `link-remote` (also without a final newline and with CRLF). Running it on a workspace that is not linked changes nothing.

`--pin <package>=<ref>` (repeatable) replaces that package's managed override with a pinned git override outside the block (same `url` and `path`, the `ref` you give): the step after "merge the package, tag it". A package without a managed override cannot be pinned (input error, nothing changes). The pin stays in `pubspec.yaml`, so it is yours to commit. Before anything is written each pinned ref is looked up on the origin of that package (`git ls-remote` over tags and branches, nothing is fetched): a tag or a branch of origin is accepted; a full 40-character commit sha cannot be looked up, so it is accepted with a warning and reported `checked: false`; any other ref fails (`Ref '<ref>' of package '<package>' does not exist on origin`) and writes nothing; an origin that cannot be asked stops with `could not check ref <ref> of <package> on origin: <reason>` (same typed reasons as `link-remote`). `--offline` skips the check with a warning. `--json` has `pins[{package, ref, kind, checked}]` (only with a pin; `kind` is `tag`, `branch`, `sha` or `ref` when not looked up) and `remote_checked`, which is `true` only when origin was asked about at least one pin (`false` without `--pin`, with `--offline`, or when every pin is a sha).

`--pin-dependency <package>=<ref>` (repeatable, root only, opt-in) is the hub release step. It edits only the `ref:` line of a regular git dependency under `dependencies:` of the root `pubspec.yaml` (the hub, once it was merged and tagged), shows the diff before writing (`pinned_dependencies[{package, from_ref, to_ref, diff, checked}]` in `--json`), checks that the ref exists on the origin of that dependency (a missing ref is an input error, exit `2`, nothing written; an origin that cannot be asked is the typed `could not check ref ... on origin`, exit `1`; a full commit sha is accepted with a warning; `--offline` skips the check with a warning), never touches `version:` and never creates or moves a tag. It does not unlink: the managed block stays. It then reports which managed overrides the pinned ref now covers (`covered[{package, status: covered|unverified|not_covered, reason}]`): covered means the pubspec of the pinned dependency at that ref declares the same package at a ref that contains the ticket branch; anything that cannot be proven (offline, squash merges, a package reached only transitively) is `unverified`. In a terminal it offers to remove the covered overrides; `--drop-covered` removes exactly those (`dropped[]`) and keeps the rest of the block; without a terminal and without it, it only reports. Run `flutree unlink-remote <workspace>` afterwards for what is left. It cannot be combined with `--pin`. Inline (`git: {url: ..., ref: main, path: x}`) mappings are edited in place (only the ref value changes); an inline mapping without a `ref` is refused, and the edited file is re-parsed and compared with the original before anything is written.

If somebody edited a managed block by hand (a line changed, added or removed), `unlink-remote` lists the changed lines per file, fails with a `precondition` error (exit `1`) and changes nothing in any repository. `--force` removes the block anyway (the edits are lost). If the `# flutree:sum` lines themselves were edited, the refusal says "the checksum lines were edited" (and lists only the lines it can prove changed). Blocks written by older flutree versions have no fingerprint and are never checked.

```bash
flutree unlink-remote feature-login
flutree unlink-remote feature-login --pin core=v1.4.0
flutree unlink-remote feature-login --pin core=v1.4.0 --offline
flutree unlink-remote feature-login --force
flutree unlink-remote feature-login --pin-dependency hub_pkg=v2.1.0 --drop-covered
```

## sync

`flutree sync <workspace> [--dry-run] [--yes] [--ff-only | --rebase] [--repo <name>] [--offline] [--json]`

Brings `origin/<base>` into every repository of a workspace, one at a time. It fetches only `refs/remotes/origin/<base>`; the local `<base>` branch of the source repositories is never moved.

- A branch with no commits of its own is fast-forwarded, one with its own commits gets `git merge --no-edit origin/<base>`. `--ff-only` skips a diverged branch and creates no commit; `--rebase` replays your commits (aborted on conflict); both flags together are an input error (exit `2`).
- Skipped with a reason, never forced: uncommitted changes (a `pubspec.yaml` that only holds the link-remote managed block does not count), detached HEAD, a merge/rebase/cherry-pick in progress, no recorded base branch, no origin.
- A conflict is aborted, the worktree is checked to be back where it was, the files are listed in `conflicts[]` and the other repositories still sync.
- A changed `pubspec.yaml` regenerates `pubspec_overrides.yaml` and the `.code-workspace`; a linked workspace gets its managed blocks refreshed (with `--offline`, without asking origin).
- A `pubspec.yaml` whose only uncommitted change is the `link-remote` managed block (verified: removing the block gives back the committed file) is set aside while git updates the branch and put back afterwards, byte for byte when the update did not touch that file, regenerated on top of the new content when it did. A failed or conflicting update leaves the file exactly as it was. Any other uncommitted change still skips the repository; sync never stashes or autostashes.
- `--dry-run` fetches `origin/<base>` and changes no worktree; `--offline` uses the refs already local. Without `--dry-run` it needs `--yes` unless a terminal can confirm the plan.
- Exit: `0` all synced or up to date, `1` conflict or failure, `2` input or no confirmation, `3` a repository was skipped.
- `--json` prints `flutree.sync/v1` (see the README for the fields). MCP: `sync_workspace`.

```bash
flutree sync feature-login --dry-run
flutree sync feature-login --yes
flutree sync feature-login --ff-only --yes --json
```

## push

`flutree push WORKSPACE [--dry-run] [--yes] [--offline] [--json]` pushes the workspace branch of every repository, leaves first and the root last (the order `link-remote` reports), so the CI of each repository finds the sibling branches it points to.

- Without `--yes` (or with `--dry-run`) it only prints the plan and pushes nothing. `--json` prints `{schema: "flutree.push/v1", workspace, dry_run, applied, order_source, plan[{order, repo, role, branch, path, commits, set_upstream, new_branch, action: push|skip, reason}], pushed[{repo, branch, commits, set_upstream}], failed: null | {repo, branch, kind: rejected|network|credentials|git, message, hint, output?}, not_attempted[], warnings[]}`.
- With `--yes` it runs `git push [-u] origin <branch>` in that order and nothing else. There is no force option and no `+` refspec. It stops at the first failure and exits 1; `pushed`, `failed` and `not_attempted` say where it stopped. A non-fast-forward rejection (`kind: rejected`) comes with a hint to run `flutree sync`.
- `order_source` is `link_graph` (the dependency graph of `link-remote`) or `fallback`: when the graph cannot be detected the packages go before the root and a warning says so.
- Repositories with nothing to push are skipped (`action: skip`, with the reason). When `origin/<branch>` exists, the branch is compared with that ref alone (commits another origin branch holds do not count): `origin/<branch>..HEAD` above zero is pushed, a branch that only lags behind its own remote branch is skipped as `behind origin by N commit(s)`. `status` `ready_to_push.unpushed_commits` follows the same rule for a branch already on origin. The base branch and a detached HEAD are refused (`precondition` error, exit `1`). Uncommitted changes and uncommitted `link-remote` managed blocks are warned about: push sends commits only.
- The plan asks origin with `git ls-remote` which branches exist; an origin that cannot be queried is the typed error `could not check branches on origin: <reason>` (category `git`). `--offline` plans from the local refs without asking.
- MCP: `push_workspace(name, dry_run, confirm, offline)`; the user is always asked before it pushes. `status` (`ready_to_push`) shows what is waiting.

## check-unlinked

`flutree check-unlinked [path] [--json]`

Looks for flutree managed blocks in the `pubspec.yaml` files under `path` (default `.`; a `pubspec.yaml` is accepted too) and exits `1` when there is one, `0` when there is none, `2` for a path that does not exist. It only reads files, needs no registry and skips `.git`, `.dart_tool`, `build` and `node_modules`. `--json` prints `flutree.check_unlinked/v1`: `{schema, path, ok, checked, linked[{file, workspace, line}]}`.

A linked branch is meant to be pushed (CI resolves the ticket branches through the block), so what you guard is the merge into a protected branch. flutree never installs hooks or files in your repositories; run the check from tooling you already own.

Shared CI template (GitHub Actions; the same command works in any CI). Install flutree as described in the README ("Release archives") and run it on pull requests that target protected branches:

```yaml
name: no-temporary-links
on:
  pull_request:
    branches: [main, develop]
jobs:
  check-unlinked:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Install flutree
        run: |
          # see README, "Release archives": download the archive for linux, verify it and put flutree on PATH
          flutree --version
      - name: Fail when a link-remote block is still there
        run: flutree check-unlinked .
```

### CI guard with no flutree binary

For a shared pipeline that must not install flutree, this guard needs only `git`: it fails when any **tracked** `pubspec.yaml` has a line `# flutree:managed-begin`. It ignores `.dart_tool/`, `build/`, `node_modules/`, `.symlinks/` and `.pub-cache/` at any depth, prints every file and line found (`file:line:text`) and exits non-zero (`1`) when anything is found. It matches exactly what `flutree check-unlinked` matches: a line that, once trimmed, is the begin marker alone or followed by a space (leading and trailing whitespace and CRLF do not matter; `# flutree:managed-beginner` is not a marker). A begin marker without its end is found too (the check looks for begin markers only), and an end marker alone is not a finding. Both guards are tested against `check-unlinked` on the same fixtures (CHK-06).

One difference: the guard reads the files git tracks, while `check-unlinked` reads the folder on disk, untracked files included. On a CI checkout that is the same set.

`flutree check-unlinked --print-ci-snippet <sh|pwsh|github-actions>` prints these texts (the value is required; there is no default, so a missing or unknown value is an input error, exit `2`). It only prints, writes nothing and exits `0`. MCP: `check_unlinked` with `ci_snippet`.

POSIX shell (`sh`):

```sh
root=$(git rev-parse --show-toplevel) || exit 1
rc=0
git -C "$root" grep -n -E '^[[:space:]]*# flutree:managed-begin([[:space:]]*$| )' -- ':(glob)**/pubspec.yaml' ':(exclude,glob)**/.dart_tool/**' ':(exclude,glob)**/build/**' ':(exclude,glob)**/node_modules/**' ':(exclude,glob)**/.symlinks/**' ':(exclude,glob)**/.pub-cache/**' || rc=$?
if [ "$rc" -eq 0 ]; then
  echo "error: the pubspec.yaml lines above hold a flutree link-remote block; run 'flutree unlink-remote <workspace>' before merging" >&2
  exit 1
fi
[ "$rc" -eq 1 ] || exit "$rc"
```

PowerShell (`pwsh`, also Windows PowerShell 5.1):

```powershell
$root = git rev-parse --show-toplevel
if ($LASTEXITCODE -ne 0) { exit 1 }
git -C $root grep -n -E '^[[:space:]]*# flutree:managed-begin([[:space:]]*$| )' -- ':(glob)**/pubspec.yaml' ':(exclude,glob)**/.dart_tool/**' ':(exclude,glob)**/build/**' ':(exclude,glob)**/node_modules/**' ':(exclude,glob)**/.symlinks/**' ':(exclude,glob)**/.pub-cache/**'
$rc = $LASTEXITCODE
if ($rc -eq 0) {
  [Console]::Error.WriteLine("error: the pubspec.yaml lines above hold a flutree link-remote block; run 'flutree unlink-remote <workspace>' before merging")
  exit 1
}
if ($rc -ne 1) { exit $rc }
```

GitHub Actions step (`github-actions`, runs the shell guard):

```yaml
- name: No flutree link-remote block in pubspec.yaml
  shell: bash
  run: |
    root=$(git rev-parse --show-toplevel) || exit 1
    rc=0
    git -C "$root" grep -n -E '^[[:space:]]*# flutree:managed-begin([[:space:]]*$| )' -- ':(glob)**/pubspec.yaml' ':(exclude,glob)**/.dart_tool/**' ':(exclude,glob)**/build/**' ':(exclude,glob)**/node_modules/**' ':(exclude,glob)**/.symlinks/**' ':(exclude,glob)**/.pub-cache/**' || rc=$?
    if [ "$rc" -eq 0 ]; then
      echo "error: the pubspec.yaml lines above hold a flutree link-remote block; run 'flutree unlink-remote <workspace>' before merging" >&2
      exit 1
    fi
    [ "$rc" -eq 1 ] || exit "$rc"
```

### Managed block marker contract v1

The block `link-remote` writes into a `pubspec.yaml` is fenced by these two lines. They are a documented, versioned contract that the CI guards above, `check-unlinked`, `unlink-remote` and the teams' own tooling rely on:

```
# flutree:managed-begin <workspace>
# flutree:managed-end
```

- A begin line is a line that, trimmed, is `# flutree:managed-begin` alone or followed by a space and the workspace name.
- Changing either line, or how a begin line is recognised, is a breaking change: it needs a new contract version (`v2`), a major release and a `docs/MIGRATION.md` entry. Adding lines inside the block (`# flutree:was`, `# flutree:sum`) is not.

User-level global hook (`core.hooksPath`), for every repository of your machine and nothing inside the repositories. This one only blocks pushes to protected branches:

```sh
mkdir -p ~/.config/git/hooks
cat > ~/.config/git/hooks/pre-push <<'EOF'
#!/bin/sh
# Block a push to a protected branch while a flutree link-remote block is in the working tree.
protected='^refs/heads/(main|master|develop|release/.*)$'
while read -r local_ref local_sha remote_ref remote_sha; do
  if printf '%s\n' "$remote_ref" | grep -Eq "$protected"; then
    command -v flutree >/dev/null 2>&1 || exit 0
    flutree check-unlinked "$(git rev-parse --show-toplevel)" || exit 1
  fi
done
exit 0
EOF
chmod +x ~/.config/git/hooks/pre-push
git config --global core.hooksPath ~/.config/git/hooks
```

Note that `core.hooksPath` replaces the per-repository `.git/hooks` for every repository, so merge it with hooks you already use. The hook checks the working tree, not the pushed commits.

## Non-interactive use (`--non-interactive`, `--yes`, `--dry-run`)

Every command that can ask or write takes the same two flags: `create`, `add-repo`, `remove-repo`, `link-remote`, `unlink-remote`, `sync`, `push`, `complete`, `prune` and `doctor --fix`.

- `--non-interactive` never prompts.
- `--yes` accepts the plan that was shown and applies it.
- `--non-interactive` without `--yes` prints the plan (text, or JSON with `--json`), changes nothing and exits `4` with the error envelope `category: "plan_only"`, `code: 4` (the plan is on stdout and in `details.plan`). Re-run the same command with `--yes` to apply.
- `create --dry-run` prints the same plan and exits `0`; `--json` prints the document `plan_create` returns.
- Without `--non-interactive` nothing changes: a terminal asks, no terminal and no `--yes` refuses with exit `2` (`complete`, `remove-repo`, `sync`, `doctor --fix`) or stays a dry run (`push`, `prune`).

```bash
flutree create feature-login --root-repo app --no-package --dry-run
flutree complete feature-login --non-interactive          # plan, exit 4
flutree complete feature-login --non-interactive --yes    # applies
```

## Exit and Error Behavior

Exit code contract:
- `0` success
- `1` operational/precondition/process/git/update failure
- `2` input/cancel errors (invalid args, declined confirmation, no terminal and no `--yes`)
- `3` only `sync`, when a repository was skipped and nothing else failed
- `4` plan only, nothing done: `--non-interactive` without `--yes` on a command that can write (`create`, `add-repo`, `remove-repo`, `link-remote`, `unlink-remote`, `sync`, `push`, `complete`, `prune`, `doctor --fix`). The plan is printed (text, or the plan document with `--json`) and the error envelope has `category: "plan_only"`, `code: 4` and the plan in `details.plan`. Re-run with `--yes` to apply it. MCP equivalent: `confirm` omitted returns the plan.

The exit code comes from the error category: `input` is `2`, `plan_only` is `4`, every other category (`precondition`, `git`, `persistence`, `unexpected`) is `1`. Refusals such as `unlink-remote` on an edited block, `remove-repo` on dirty work or `push` of the base branch are `precondition` errors and exit `1`. With `--json` the error envelope has `category` and `code` (equal to the exit code); read `category` to tell a refusal from a failure.

Unexpected errors are reported as a concise `[unexpected] Command failed.` message.

## Go version compatibility

`flutree` source builds require Go `>=1.25` (see `go.mod`).

## Failure Remediation

Not in a repository (create flow):
- Error: `[precondition] Current directory is not inside a Git repository.`
- Fix: run create from a valid repo root or child folder.
- Note: `flutree list` now works outside repositories using global registry scope.
- Note: `flutree complete` also works outside repositories using record `repo_root`.

Branch already in use:
- Error category: `precondition`
- Fix: choose another branch or complete/remove the conflicting worktree.

Dirty worktree on complete:
- Error category: `precondition`
- Fix: commit or stash changes, or use `--force` deliberately.

Sync failed while creating or attaching (`create` with sync, `add-repo --sync-policy always`, MCP `sync_with_remote`):
- Error category: `git` (exit code 1, message ending in "fetch failed.") when the remote cannot be reached (network, authentication, unknown host, a path that is not a repository). The message names the repository and the remote; the hint carries git's output.
- A branch that is absent on a reachable origin is not an error: the worktree is created from the base. A repository with no `origin` remote keeps its previous behavior (the base-sync `git` error).
- Fix: check the network and credentials, or run without remote sync.

After `create` or `add-repo`, a `[warning]` about files:
- `post_create_dirty` (`[{repo, path, files}]`) lists what `git status --porcelain` shows in a new worktree besides the files flutree owns. Typical cause: an SDK manager or tool wrote an untracked file; add it to `.gitignore`. `sdk_setup[].warnings` lists tracked files the SDK manager changed to another version (left untouched); `sdk_setup[].restored_files` lists the ones flutree put back with `git checkout`.

Worktree shows `broken` or `missing`:
- Run `flutree status <workspace>` to see which worktree and why, and `flutree doctor` for the whole picture. `flutree doctor --fix` removes registry entries whose folder is gone and prunes stale git worktree entries; it never deletes folders or branches. It also repairs flutree MCP entries of AI clients that point to a missing or version-pinned binary (backup of each file, same as `flutree mcp install --repair`).

Registry/persistence issues:
- Error category: `persistence`
- Fix: inspect `~/Documents/worktrees/.worktrees_registry.json` and correct invalid shape/duplicates.
## add-repo

Options:
- `--scope PATH`: execution directory scope used to discover Flutter repositories (default: current directory).
  - if omitted, `add-repo` uses persisted `scope.root` when configured.
- `--repo TEXT`: repository selector to attach (repeatable): a name, package name, or a path to a Flutter repository, even outside `--scope`, or `<repo>:<subpath>` for a package of a repository that has no `pubspec.yaml` at its root. The first package of such a repository creates its single worktree (one branch, one base: `--package-base hub=main`); later ones join that same worktree, with no new branch. A bare repository name for it is an input error that lists the candidates; a package that is already attached is an input error. The result adds `added_packages` (`hub:pkg_a`); `added_repos` lists only the new worktrees. When omitted in interactive TTY mode, `add-repo` opens the multiselect wizard, where every package of such a repository is its own row.
- `--package-branch-source TEXT`: per-repository target branch override in `<selector>=<branch>` format (repeatable).
- `--package-base TEXT`: per-repository base branch override in `<selector>=<branch>` format (repeatable).
- `--sync-policy TEXT`: sync behavior before creation: `auto` (interactive confirm, non-interactive false), `always`, `never`. When it syncs, `sync.update_local_base` decides whether the local base branch is fast-forwarded too.
- `--reuse-existing-branch`: allow non-interactive branch reuse when target branch already exists.
- `--copy-root-file TEXT`: extra root-level file/pattern copied into each attached worktree (repeatable).
- `--non-interactive`: disable interactive wizard/prompts and enforce deterministic execution.
- `--no-relink`: on a linked workspace, do not re-run `link-remote` for the new repositories.

Linked workspaces: when `link-remote` wrote managed blocks into the `pubspec.yaml` files of the workspace, `add-repo` re-runs `link-remote` (with `--on-unpushed continue`, never asking, with the matching profile's `link_remote` defaults) so the blocks cover the new repositories. The branch of a new repository is not on origin yet, so the report warns that CI cannot resolve it until it is pushed. The report is `link_refresh` in `--json`: `{applied, repos[{repo, status, entries[{package, url, ref, path?, repo, reason}]}], warnings[], error?}` (absent for a workspace that is not linked). If the refresh fails (for example origin cannot be reached) the add is kept, `link_refresh.error` says why and the exit code is `1`. `--no-relink` (MCP `relink: false`) leaves the blocks as they are and warns that `link-remote` must run again. A workspace that is not linked behaves exactly as before.

Interactive flow (TTY + no `--repo` + no `--non-interactive`):
- Step 1: repository multiselect (`↑/↓` or `j/k`, `space` to toggle).
- Step 2: per-selected-repo source/base branch inputs.
- Step 3: final review + explicit apply/cancel gate before any mutation.

Examples:

```bash
flutree add-repo feature-login --scope ~/code --repo core-pkg
flutree add-repo feature-login --scope ~/code --repo core-pkg --package-branch-source core-pkg=feature/core --package-base core-pkg=main --sync-policy always --non-interactive --yes --reuse-existing-branch
flutree add-repo feature-login --scope ~/code --repo core-pkg --sync-policy never --non-interactive --yes
```

## remove-repo

Takes one package repository out of an existing workspace: removes its worktree, deletes its registry entry, drops it from the `pubspec_overrides.yaml` of the root and of the remaining packages and from the `.code-workspace` file, and, when the workspace is linked, re-runs `link-remote` so the managed blocks stop naming it. **The branch is kept**: the output (and `branch_command` / `branch_repo` in `--json`) says how to delete it (`git branch -d <branch>`, run in the repository).

Options:
- `--repo TEXT` (required): the package repository, by folder name, package name or path. A repository whose packages live in subfolders is removed whole (`--repo hub`); one of its packages (`--repo hub:pkg_a`) is an input error (exit `2`) with a hint, in this version.
- `--dry-run`: report the plan (`path`, `branch`, `packages`, `at_risk`, `requires_force`) and change nothing.
- `--yes`: confirm without asking. In a terminal without `--yes` it asks; without a terminal and without `--yes` it exits `2` and changes nothing.
- `--force`: remove although the worktree has uncommitted files (lost with the folder) or commits on no origin ref (they stay on the kept branch); `at_risk` in the result lists what is lost. Without it such a worktree is refused (precondition error, exit `1`, `error.details.at_risk[{name, repo_root, branch, dirty_files[], dirty_count, unpushed_commits, unpushed[]}]` with `--json`). A managed block `link-remote` wrote is flutree's change and does not count.
- `--no-relink`: on a linked workspace, leave the managed blocks as they are (the report warns that `link-remote` must run again).

Behavior:
- The root is refused (exit `2`; the hint says `flutree complete <workspace>`).
- A warning (never blocking) names each package, root included, whose `pubspec.yaml` still declares a removed package.
- Only path overrides that point into the removed worktree leave the override files; entries you wrote stay. A package override file left empty is deleted, and so is the root one when the last package leaves and it holds no entry (`override_path` is then absent); a root file that carries your own entries stays.
- On a linked workspace `link_refresh` (`{applied, repos[{repo, status, entries[]}], warnings[], error?}`) reports the refresh. When no package is left the root block is taken out instead (the root `pubspec.yaml` is byte-identical again).
- If a step after the worktree removal fails (registry, overrides, link), the result has `partial: true` and `errors[{step, message}]` and the exit code is `1`; the worktree is already removed.
- `--json` prints `flutree.remove_repo/v1`: `{schema, workspace_name, repo, name, path, branch, packages[], dry_run, removed, partial, requires_force?, at_risk[], branch_kept, branch_command, branch_repo, override_path?, package_overrides[], link_refresh?, warnings[], errors[], container_path, agent_dir, agent_dir_reason}`.

```bash
flutree remove-repo feature-login --repo core --dry-run
flutree remove-repo feature-login --repo core --yes
flutree remove-repo feature-login --repo core --yes --force --json
```

## config

Supported keys:
- `scope.root`: default discovery root for `create` and `add-repo`.
- `workspace.generate`: `true`/`false` (default `true`); whether `create` writes the VSCode `.code-workspace` when neither `--workspace` nor `--no-workspace` is passed.
- `sdk.manager`: `auto`/`fvm`/`puro`/`none` (default `auto`); Flutter SDK manager run in every new worktree.
- `cleanup.stale_days`: positive whole number (default `60`); age after which `list` flags a workspace as stale and `prune` offers it (`prune --stale-days 0` treats everything as stale for one run).
- `create.base_source`: `local` (default) / `origin`; where `create` starts each worktree: the local `<base>` (the plan warns when it is behind `origin/<base>`) or `refs/remotes/origin/<base>` from local refs, without moving the source repositories.
- `sync.update_local_base`: `ask` (default) / `always` / `never`; after a sync with origin (`create` with sync, `add-repo --sync-policy always`, MCP `sync_with_remote`), fast-forward the local base branch when it is safe: no local commits outside `origin/<base>` and a clean checkout if it is checked out (`git merge --ff-only` there, else `git fetch origin <base>:<base>`). Never rebases, resets or forces. `ask` prompts in a terminal and is skipped (with a note) without one. The outcome is shown per repo and in `local_base_updates` (`--json`); a failure never fails the create.

- `profile.source`: file path or `https://` URL read by `flutree profile sync` (the `FLUTREE_PROFILE_SOURCE` environment variable wins); never fetched automatically.

`flutree config show [--project ROOT] [--origin] [--json]` prints every effective value; with `--project` the project section and the matching team profile take part and `--origin` adds the source of each value (`flag`, `project`, `profile:<name>`, `global`, `default`; `project` and `global` are the "user" layer).

Examples:

```bash
flutree config set scope.root ~/code
flutree config get scope.root
flutree config show --project ~/code/my-app --origin
flutree config set workspace.generate false
flutree config set sdk.manager fvm
flutree config set sync.update_local_base always
```

Persistence file:
- `~/Documents/worktrees/.flutree_config.json`

The file stores the keys above; inspect individual values with `flutree config get <key>`.

## clean

Cleans the current managed worktree (the one containing the current directory).

Options:
- `--force`: also remove `pubspec.lock`.

## mcp

AI agent integration over the Model Context Protocol. See the README section "Set up flutree for your AI agent (MCP)" and [mcp.md](mcp.md).

- `flutree mcp serve`: start the stdio MCP server (clients launch it; do not pass `--json`).
- `flutree mcp install [--client NAMES] [--scope user|project] [--dry-run] [--force]`: write the flutree entry into detected AI clients.
- `flutree mcp install --repair [--dry-run] [--json]`: rewrite existing flutree entries whose command is missing or version-pinned (`Cellar/<version>`, `scoop/apps/flutree/<version>`) to the stable path by editing only that value in place (key order, indentation, line endings and comments stay byte for byte); diff per file, backup `<file>.flutree-bak-<timestamp>` of each changed file. A config that cannot be read (for example malformed JSON) is reported as an error (`reason: unreadable`, exit code 1) and never rewritten. Run it after upgrading flutree. `--repair` applies without asking: it needs neither a terminal nor `--yes` because passing it is the explicit order (preview with `--dry-run`), and it always reports each changed file and its backup (`config_path` and `backup` per fix in `--json`). `flutree mcp doctor --fix` and `flutree doctor --fix` apply the same repair but show a plan and ask for confirmation; without a terminal they require `--yes`. `--force` has no effect on a repair and is deprecated with `--repair` (and on `flutree mcp doctor`): it only prints a warning on stderr; just drop it.
- `flutree mcp uninstall [--client NAMES] [--scope user|project] [--dry-run]`: remove only the flutree entry.
- `flutree mcp doctor [--scope user|project]`: diagnose binary, client entries and a live handshake; exits `1` on `[ERR]`. also reports the handshake version and the installed binary version (`running_version`, `installed_version`, `server_outdated` with `--json`); `--fix` repairs in place and keeps comments; `--force` is deprecated, has no effect and only prints a warning on stderr.

## completion

`flutree completion <bash|zsh|fish|powershell>` prints a shell completion script.
