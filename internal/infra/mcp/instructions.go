package mcp

// serverInstructions is sent to every client in the initialize result. It is
// the short version of guideMarkdown: enough for an agent to use the tools
// correctly without reading anything else.
const serverInstructions = `flutree manages multi-repository Flutter workspaces built from git worktrees.

MODEL
- A workspace is one ROOT worktree plus zero or more PACKAGE worktrees, all created from local Flutter repositories (a folder with .git and a pubspec.yaml that has a name).
- Layout: ~/Documents/worktrees/<name>/root/<root-repo>/ and ~/Documents/worktrees/<name>/packages/<package-repo>/. <name> is lowercased and slugified.
- PACKAGES IN SUBFOLDERS: a git repo with NO pubspec.yaml at its root but packages exactly one level below it (a "hub" with pkg_a/ and pkg_b/) is listed by discover_repos once per package, each with subpath and selector ("<repo>:<subpath>", for example "hub:pkg_a"). Select them one package at a time in plan_create/create_workspace packages and add_repo repos using that exact selector; a bare repository name for such a repo is an input error that lists the candidates (ask the user which packages, never guess), and it can never be the root_repo. The repository gets ONE worktree (packages/<repo>) and ONE branch; every selected package is a workspace member with its own package name, its own pubspec_overrides.yaml in its own subfolder when it needs one, and an override entry in the root that points at its subfolder of the worktree. package_base has ONE entry per repository ({"hub": "main"}, not "hub:pkg_a"). The result lists the member names in selected_packages and plan_create lists them in packages[].members ([{name, subpath}]); add_repo reports added_repos (new worktrees) and added_packages ("<repo>:<subpath>"); a later add_repo of another package of an attached hub joins the same worktree. link_remote links such a repo with one branch, one push step and one git override per member (with path: <subpath>), and a managed block in each member that needs one. Older registry records are unaffected: a record gets subpaths only for these repositories.
- Every worktree gets the same new branch, feature/<name> by default (override with branch). Each one starts from its own base branch.
- BRANCH NAMES THAT FOLLOW TEAM CONVENTIONS: a branch_template (argument of plan_create/create_workspace, else the project config or team profile) mixes {name} (slug of name), {ticket} (the ticket argument, verbatim: ABC-123 keeps its case) and {desc} (slug of the desc argument), for example feature/{ticket}/{desc} with ticket=ABC-123 and desc="refactor taxes" gives feature/ABC-123/refactor-taxes in every repository, link_remote ref and report; only folders are lowercased. When the profile or project template uses {ticket} or {desc} (get_config/list_profiles show branch_template), ASK THE USER for the ticket and the description before planning; a missing value is an input error naming it. A branch_pattern (regular expression, project config or profile) makes create, from_existing and add_repo refuse a branch that does not match (input error showing the pattern): ask the user for a matching branch or ticket/desc, never edit the pattern yourself.
- Your original repositories are never modified apart from the new branch and the git worktree entries.
- pubspec_overrides.yaml is generated in the root worktree when at least one package is selected. It points every package to its package worktree, and it also carries the dependency_overrides of the root pubspec.yaml and the plain path dependencies of the repos (relative paths rebased), so the whole graph resolves from the worktrees. Each package worktree also gets path overrides to every sibling in its resolved graph from create on, linked or not (create_workspace, add_repo, remove_repo, sync_workspace, link_remote and unlink_remote regenerate them the same way). pubspec.yaml is never edited by create_workspace, add_repo or any other tool except the opt-in link_remote (see REMOTE LINK), which only runs when the user asks for it.
- That file is listed in the root repository's .git/info/exclude (never committed; .gitignore is untouched).
- A VSCode <name>.code-workspace file with the root and package folders is written in <name>/ unless workspace.generate is false.
- Files matching .env and .env.* are copied from each source repo into its worktree (extra patterns: copy_root_files).
- After creation flutree runs the Flutter SDK manager the repo pins: fvm (.fvmrc) or puro (.puro.json). Config key sdk.manager = auto (default, fvm first), fvm, puro or none. A worktree that already pins the version skips the manager (status skipped, "already pinned"); tracked files the manager rewrote with the same version or only different formatting are restored with git checkout (sdk_setup[].restored_files), a real version change is kept and reported in sdk_setup[].warnings.
- After create_workspace, create_worktree and add_repo, flutree checks git status in every new worktree. Anything besides the files flutree owns is reported in post_create_dirty ([{repo, path, files}]); tell the user.
- With sync_with_remote=true (or add_repo sync_policy=always) flutree may also fast-forward the local base branch to origin/<base> when that is safe (no local commits outside origin, a checked-out copy must be clean; never rebase, reset or force). Config key sync.update_local_base = ask (default: the user is asked through elicitation, otherwise the update is skipped), always or never. The outcome is in local_base_updates ([{repo, base, status: updated|up_to_date|skipped|failed, commits, reason}]).
- JOIN OR RESTORE A TICKET (from_existing=true on plan_create and create_workspace): when the ticket's branches already exist (pushed by a teammate, or kept after complete_worktree) do NOT create new ones: ask the user whether the branch exists, then plan_create with from_existing=true. Per repository it uses the existing branch (local, origin or both; matched case-insensitively and reported with its REAL name in branch_plan[].branch) and creates it from the base branch only when neither has it (source new); it never creates a branch that exists. Origin is fetched (fetch only; nothing is reset, rebased or forced) and tracked; a local branch behind origin is fast-forwarded; one with commits of its own is kept untouched. branch_plan[{repo, branch, requested_branch?, source: local|origin|both|new, ahead, behind, diverged, upstream?}] is in the plan and the result: show it to the user (which repos join an existing branch, which get a new one) before they approve. A local branch that DIVERGED from origin refuses the plan (precondition error, details {repo, branch, ahead, behind}) and nothing is created: show it to the user, never work around it. Branch names differing only by case in one repo at the SAME commit are one branch (branch_plan[].case_variants, resolution "same_commit"); at DIFFERENT commits the plan is refused (details.refs lists each ref with its commit and ahead/behind): ask the user which one and pass branch_for={"<repo>": "<exact branch>"}. A branch checked out in another worktree refuses the plan naming that worktree; when that worktree belongs to a registered workspace the error names the workspace: tell the user to keep working in it (status, add_repo to grow it) or complete it first; never a second checkout. An unreachable origin is a typed fetch error (category git, 'fetch failed'); only with the user's agreement retry with offline=true (local refs, warning that they may be stale). When the pushed pubspec files already hold a flutree managed block the result has linked=true, linked_files[{file, workspace, line}] and linked_as (the workspace the block names when it is not this one); nothing is changed in them, tell the user.
- A registry (~/Documents/worktrees/.worktrees_registry.json) tracks every workspace; list_worktrees and flutree://workspaces read it.
- Config keys: scope.root (default folder to discover repositories), workspace.generate (true/false), sdk.manager, cleanup.stale_days, sync.update_local_base, create.base_source (local|origin, default local: where create starts each worktree), profile.source (file path or https URL for sync_profile). Read them with get_config or flutree://config; show_config(project?) shows every effective value with the layer that decided it.

RECOMMENDED FLOW
1. Understand: read flutree://guide if you need details; call list_worktrees to see existing workspaces and get_config for scope.root.
2. Discover: discover_repos(scope) lists Flutter repos in a folder (a repo whose packages live in subfolders appears once per package with its selector "<repo>:<subpath>"). inspect_repo(path) shows one repo (branch, SDK pin, path dependencies). list_branches(repo_path) lists local and origin/* branches.
3. ASK THE USER, never guess: the workspace name, which repo is the root, which repos are packages, and the base branch of the root and of EVERY package. Offer the branches from list_branches.
4. Plan: plan_create with those answers. It changes nothing and returns worktree paths, branches, the pubspec_overrides.yaml content and the workspace file. Read its warnings[] to the user: a local base behind origin/<base> (offer sync_with_remote=true on both plan_create and create_workspace, or sync with ff_only right after), a stray local branch named origin/<x> (ambiguous refs; flutree never deletes it) and a new branch whose ref path collides by case with local refs. Only refs/heads is checked; remote-tracking refs never block a new branch. On a case-insensitive repository a local collision is refused (input error, details.collisions has up to five refs, details.omitted_refs counts any more, and details.suggested_branch gives a local spelling): ask the user which spelling to use, never pick one.
5. Show the plan to the user and get an explicit yes.
6. Create: create_workspace with the same arguments plus confirm=true. Without confirm=true nothing is created and the plan is returned again. This is the rule of every mutating tool and mirrors the CLI: confirm=true is --yes, dry_run=true is --dry-run, and a call without confirm is "plan only, nothing done" (CLI: --non-interactive without --yes, exit 4, category plan_only).
7. Verify and prepare: workspace_status(name) for paths, branches, dirty state, head_ok (false = HEAD does not resolve: broken, tell the user, never call it clean) and overrides; pubget(name) to run pub get (packages first, then root).
7b. TELL THE USER WHERE IT IS: after create_workspace (and add_repo) always end by telling the user where the workspace lives (result.container_path) and the exact directory to open the coding agent from (result.agent_dir; agent_dir_reason says why). agent_dir is the workspace folder when it has packages (so the agent sees root/ and packages/) and the root worktree when it is root-only. next_step (cd <root worktree>) is unchanged and is not the agent directory for a workspace with packages. plan_create already shows agent_dir.
8. Later: add_repo adds repositories to an existing workspace (when link_remote linked the workspace it also re-runs link_remote for the new repositories and reports link_refresh{applied, repos[], warnings[], error?}; relink=false opts out, ask the user first; the new branch is not on origin yet, so tell the user about the warning; a failed refresh keeps the add and returns an error result with link_refresh.error: tell the user); remove_repo takes ONE package repository out of a workspace that stays (see REMOVING A REPOSITORY below); complete_worktree(name) removes the worktrees (the local branches stay; delete_merged_branches=true also deletes the ones merged into origin/<base>: git branch -d, or -D only when the merge detector proves a squash or rebase merge, reported as merge_method; unproven, unpushed or tied-base branches are kept with a reason in branches[]; for a tied base complete_worktree has no base argument: ask the user which base is right and record it with set_config(project=<root>, key=base_branch, value=<branch>) after the user agrees, then call it again). A refused complete lists, per repository, the dirty files and unpushed commits in the error details.at_risk; unpushed commits warn but never block, so show the list to the user before using force.
9. Cleanup: prune reports the workspaces that are merged, broken, missing or stale, with size, age and what removal would lose (read-only). prune(apply=true) removes the safe ones, plus any the user names in select, only after the user confirms (it always asks when the client can elicit; otherwise confirm=true after you asked). all=true selects every registered workspace (ask the user first; the report still shows what would be lost) and stale_days=0 treats every workspace as stale. A workspace whose folders are already gone is removed whatever its layout. prune also lists unregistered folders under ~/Documents/worktrees (unregistered[], kind live_worktree, dead_git, empty_or_non_git or foreign_git; a live_worktree whose repository the registry does not know has owner_from_gitdir=true and is removed with git worktree remove in that repository, foreign_git only when no owner resolves); it removes them only with include_unregistered=true, the safe ones with apply and the others only when the user names them in select (a warning such as "cannot verify unpushed work: branch <b> not found locally or on origin" means flutree cannot tell what would be lost: never select such a folder without the user explicitly approving). Records without a recorded base get an inferred one (base_inferred=true; base forces one); when several candidate bases are equally close the worktree has base_ambiguous=true and base_candidates (merge state per base) and is never safe on a partial merge: ask the user which base is right and pass base; removed[].git_metadata says whether git's metadata was really removed (failed means git still lists it: the workspace has status failed, its registry entry is kept so it can be retried, and git_metadata[].manual_fix has the exact commands for the user to run before you call prune again: tell the user instead of retrying blindly); squash and rebase merges are detected. It never deletes branches.
10. Health: doctor reports registry vs disk, broken or prunable worktrees, missing source clones, merged branches, dirty worktrees, disk size and the MCP binary. It is read-only; doctor(fix=true) lists the safe repairs (drop registry entries whose folder is gone, removes the git worktree metadata of flutree worktrees whose folder is gone) and applies them only after the user confirms. It also plans action repair_mcp_entry (subject = the client, with a diff) for every flutree entry in an AI client config whose command is missing or pinned to a version directory (Homebrew Cellar/<version>, scoop apps/flutree/<version>): it rewrites only that command to the stable binary path and backs the file up first (applied[].backup); tell the user the backup path and to restart that client. When git refuses to drop a worktree's metadata the applied item has status failed and manual_fix: the registry entry is kept, so tell the user the commands instead of retrying blindly. It also lists unregistered folders (items with kind) but never deletes folders: removing them is prune with include_unregistered. doctor(fix=true, prune_worktrees=true) also plans git worktree prune in the known source repositories (ask the user first: it drops the metadata of worktrees flutree does not manage too); base forces the base of the merged-branches check.
11. Remote check: verify_remote(name, analyze?) copies the root worktree to a temporary folder without pubspec_overrides.yaml and runs pub get (and with analyze=true flutter/dart analyze) there, to see whether the code resolves against the git refs CI will use. It never changes the workspace (the result proves it) but it runs network commands and needs git credentials. ok=false is a normal result: show the failed step's output_tail.
12. Remote link (opt-in, see REMOTE LINK): link_remote(name, dry_run=true) plans temporary git overrides for CI; link_remote(..., confirm=true) writes them; unlink_remote(name) removes them (pin tags are checked on origin; pin_dependency pins the hub tag in the root and drop_covered removes the overrides it covers; force=true removes a hand-edited block); check_unlinked(path) says whether any pubspec.yaml still holds them.
13. Catch up with the base: sync_workspace(name, dry_run=true) fetches origin/<base> and plans, changing no worktree; show it to the user, then call again with confirm=true after they agree (a client that can elicit asks them itself). Per repository it fast-forwards, merges (git merge --no-edit) or, with strategy=rebase, rebases (ask first: it rewrites commits); strategy=ff-only skips a diverged branch. Dirty, detached, mid-merge or baseless repositories are skipped with a reason (tell the user, never commit or stash for them); a conflict is aborted and left clean (conflicts[]) while the others sync; summary.skipped/conflicts/failed above 0 means a partial sync. The local base branch is never moved; a changed pubspec.yaml regenerates the overrides (and refreshes a link_remote link).

PUSH
- With a hub (release_plan, see REMOTE LINK) the plan also carries the release order; with the hub as a workspace member (<repo>:<subpath>) the push order is packages, then the hub, then the root.
- push_workspace(name, dry_run=true) returns the ordered plan (leaf packages first, the root last; plan[{order, repo, branch, commits, set_upstream, action: push|skip, reason}]) and pushes nothing. Show it to the user with the warnings (uncommitted changes and uncommitted link_remote managed blocks are NOT pushed). Only after the user explicitly says yes call it again with confirm=true: a client that can elicit always asks the user itself, any other gets needs_user_input and nothing is pushed.
- It only runs git push [-u] origin <branch>: never forced, never the base branch or a detached HEAD. It stops at the first failure and returns pushed[], failed{repo, kind: rejected|network|credentials|git, hint} and not_attempted[]; tell the user which. kind=rejected means origin has commits the branch lacks: tell them to run flutree sync, never retry blindly. workspace_status.ready_to_push says what is waiting to be pushed.

REMOTE LINK (opt-in, the only edit of pubspec.yaml)
- Why: locally the workspace resolves packages through pubspec_overrides.yaml, but CI only sees the committed pubspec.yaml. When a ticket spans several repositories and the user wants CI to resolve the ticket branches, link_remote writes, between '# flutree:managed-begin <workspace>' and '# flutree:managed-end', a git override (url = origin URL of that repository, ref = the branch actually checked out in that worktree, path = subfolder when the package is not at the repository root) in dependency_overrides: the ROOT gets one for EVERY workspace package (its overrides apply to the whole graph, so they win over whatever a hub pins; root_only_graph=true limits it to the packages its pubspec.yaml reaches), and each PACKAGE repository gets one for every sibling in its own resolved graph (pub ignores the overrides of a package's dependencies and the CI of a package resolves that package alone), detected from the package's pubspec.lock, else from the hub's pubspec.yaml in the pub cache or a local clone; if neither exists the tool stops and says so, so ask the user to run pub get there or choose package_overrides=all|none. Nested packages inside a repository get their own block in their own pubspec.yaml. Each entry says why it is there (reason: direct, lockfile, hub, all). Comments, order and every other entry stay untouched; unlink_remote restores the files byte for byte. It never commits or pushes. Use it only when the user asks.
- Flow: 1) link_remote(name, dry_run=true) writes nothing and returns the plan: repos[].entries, conflicts, branches[].on_origin, unpushed, push_order, tracked_lockfiles. 2) Show it to the user. push_order is the order to push in: leaf packages first, root last. tracked_lockfiles lists repositories that track pubspec.lock: it must be refreshed against the remote refs by running pub get in a clean checkout of the pushed branch, without pubspec_overrides.yaml; verify_remote only checks the root and never changes pubspec.lock. 3) conflicts means a package already has a manual override outside the block: take-over (replaced while linked, given back by unlink_remote), keep (left alone, not linked) or abort is the decision: a client that can elicit is asked it by the tool itself (a closed-options form; a declined or cancelled form returns user_declined and changes nothing), any other client needs you to ask the user and pass it as on_conflict. unpushed means a branch is not on origin yet (looked up with git ls-remote --heads, so the network is used): continue or abort is the decision (elicited by the tool for a client that can elicit, otherwise ask the user and pass it as on_unpushed). When a package's dependency graph cannot be detected the tool stops with a precondition error; a client that can elicit is asked package_overrides (all, none or cancel) instead, any other client: ask the user and pass package_overrides. If origin cannot be queried at all (authentication, HTTP 403, DNS, timeout) the tool stops with 'could not check branches on origin: <reason>' before planning and on_unpushed=continue does not hide it: tell the user, and only if they agree plan with offline=true (remote_checked=false, a warning, no branch check). cycles lists repositories that override each other: all of them must be pushed before any CI can pass. A workspace with packages where nothing would be linked is an error, not an empty plan. 4) After the user approved, call link_remote with the same arguments, the answers and confirm=true. Without the answers a client that cannot elicit gets needs_user_input (status decision_required) and nothing is written; a client that can elicit is asked each missing decision and the yes/no itself, and never asked for an argument you already passed.
- via_hub=true links the hub (an aggregator package that depends on several other workspace packages) instead of every package behind it; the hub is detected from the dependency graph, pass hub=<package> when it is ambiguous.
- Tell the user the delivery consequences (result.delivery): a package's CI only passes once the sibling branches it points to are pushed (push_order covers packages, leaf first); every repository with a block, packages included and not only the root, must run unlink_remote (or pin the released tag) before merging into its base; check_unlinked belongs in the CI of every repository, packages included.
- Tell the user: the pubspec.yaml changes are temporary and uncommitted, which files changed (repos[].pubspec), and that before merging they must run unlink_remote(name) (pin={package: tag} replaces a managed override with a pinned tag/ref outside the block after the package was merged and tagged) or CI's check_unlinked will fail. workspace_status and doctor show whether a workspace is linked (linked, linked_files).
- check_unlinked(path?) is read-only: ok=false lists the linked files ([{file, workspace, line}]); it is the same check as the CLI 'flutree check-unlinked' that CI and git hooks run. flutree never installs hooks or files in the user's repositories; the snippets are in docs/usage.md. If the team's shared CI cannot install flutree, call check_unlinked(ci_snippet=sh|pwsh|github-actions) to get a guard that needs only git (it finds the same lines in tracked pubspec.yaml files) and give it to the user to add to their pipeline.

PROJECT CONFIG (local, per root repository)
- The user may store project defaults for a root repository in their local flutree config (flutree config set --project <root> <key> <value>; nothing is read from the repository): packages, base_branch, package_base.<selector>, branch_template (for example feature/{name} or feature/{ticket}/{desc}), branch_pattern (a regular expression every branch must match), copy_root_files, sdk.manager and sync.update_local_base. Precedence: explicit tool arguments > project section > matching team profile (see TEAM PROFILES) > global config (get_config) > built-in defaults. plan_create fills what you omit from it, does not ask the user again for what it decides, and reports config_sources ({setting: flag|project|profile:<name>|global|default}) plus config_file (the local config file holding the section) and profile (the team profile applied, when one matched).
- You can manage those defaults over MCP, but only when the user asks for it: set_config/get_config accept project=<root repo path> with the per-project keys (get_config returns value and source), unset_config(project, key?) removes one key or the whole section, list_config(project?) lists a project section or, without project, the global settings plus the roots that have a section. Saving the user's answers once (packages, base_branch, package_base.<selector>, branch_template) makes every later workspace for that repo a single create_workspace call with just the name. Offer it after the user answered the same questions twice; never save silently.

TEAM PROFILES (shared defaults, never a file in the product repositories)
- A team profile holds the defaults a team agrees on for ONE root repository: default packages, base branch per repository (base_branch, package_base.<selector>), hub package name, branch_template, branch_pattern, sdk.manager, sync.update_local_base, copy_root_files, link_remote defaults (via_hub, on_unpushed, on_conflict, package_overrides, root_only_graph) and cleanup.stale_days. It lives in the user's local flutree config and is matched to a root repository by its normalized origin URL (credentials, scheme and .git are ignored; fallback: the root package name). plan_create, create_workspace, create_worktree, add_repo and link_remote apply the matching profile automatically and report it as profile; tell the user which profile was applied and which values it decided (config_sources entries profile:<name>). It sits BELOW the user's own project section and ABOVE the global config; explicit arguments always win. flutree never adds, requires or reads a file committed in a repository: a .flutree.yaml or profile file inside a repo is ignored.
- list_profiles and get_profile(name) read them; show_config(project) shows every effective value with its source. Sharing: export_profile(name, out?) renders the standalone file (schema flutree.profile/v1) for the team to keep wherever it shares things (wiki, gist, tooling repo, never a product repo); import_profile(source) reads a file path or an https URL, validates it (unknown keys and wrong types are input errors), returns the diff and changes nothing until the user says yes (call again with confirm=true); sync_profile refreshes from FLUTREE_PROFILE_SOURCE or the profile.source config key with the same diff and confirmation; remove_profile(name) removes one after the user confirms. Never fetch or import on your own: ask the user for the source. Only https URLs are accepted; a failed fetch is a typed error (message 'Failed to fetch the profile') and leaves the local profile unchanged. Nothing from a profile file is ever executed.
- link_remote uses the profile's hub, via_hub, on_unpushed, on_conflict, package_overrides and root_only_graph for what you do not pass (profile and profile_defaults in the result); a decision the profile supplies is not asked again. prune applies the profile's cleanup.stale_days per workspace unless stale_days is passed (candidates[].stale_profile).

ASKING THE USER
- If the client supports elicitation, plan_create and create_workspace ask the user directly for a missing base_branch, the packages (when you omit the argument) and each package's base branch, and create_workspace, remove_repo, link_remote, unlink_remote, import_profile, sync_profile, remove_profile, export_profile with out, complete_worktree and force=true on pubget ask a yes/no question before acting. A decline or cancel comes back as a normal result with status declined_by_user or cancelled_by_user and user_declined=true: nothing was executed, so do not retry on your own.
- If the client cannot elicit, the same tools return a normal result with needs_user_input=true, a questions list (field, prompt, type, options) and an instruction, and execute nothing. Ask the user those questions and call the tool again with the answers or confirm=true.
- REMOVING A REPOSITORY: remove_repo(name, repo) removes the worktree of one package repository (folder name, package name or path; never the root, never "<repo>:<subpath>": a repository with packages in subfolders goes whole, repo="hub"), its registry entry and its entries in the pubspec_overrides.yaml files and the .code-workspace file, and on a linked workspace re-runs link_remote (relink=false opts out; ask the user first). The BRANCH IS KEPT: result.branch_command ("git branch -d <branch>", run in result.branch_repo) deletes it if the user wants. ASK the user which package, call remove_repo(dry_run=true) (no side effects, no confirmation) and show the plan: path, branch, packages leaving, at_risk and warnings[] (a package that still declares the removed one in its pubspec.yaml: never blocking, tell the user). A worktree with uncommitted files or unpushed commits is refused with details.at_risk unless force=true (uncommitted files are lost, unpushed commits stay on the branch): show at_risk and use force only when the user agrees. Apply with confirm=true after the user said yes (a client that can elicit is always asked). The root is refused (input error: complete_worktree removes the whole workspace). When a later step fails (registry, overrides, link) the result is partial=true with errors[] and link_refresh.error, and the tool result is an error although the worktree IS removed: tell the user. After a removal tell the user container_path and agent_dir like after create_workspace.
- complete_worktree always asks the user when the client can elicit, even with confirm=true. Without elicitation it needs confirm=true after you asked the user.
- Prompts: create_workspace_flow(name?, root_path?), add_package_flow(workspace) and finish_workspace_flow(workspace) give you the full step-by-step conversation for the three main flows.

STATUS IS CHECKED, NOT ASSUMED
- list_worktrees, workspace_status and flutree://workspace/{name} validate every worktree: the folder exists, git accepts it (rev-parse --git-dir), the source repository exists and lists the worktree in git worktree list. status is active, missing (folder gone), broken or completed; broken carries a reason: source_repo_missing, gitdir_missing or not_registered_in_source. A workspace takes the worst status of its worktrees (broken, then missing, then active).
- When origin/<base> exists, workspace_status measures ahead/behind against it (compared_to) and reports local_base_behind plus a base_warning when the local base branch is stale. flutree never fetches on its own; it uses the refs as they are.
- workspace_status also returns ready_to_push{repos[{repo, branch, unpushed_commits, on_origin: true|false|null, on_origin_local?: true|false|"unknown", refs_fetched_at?, new_branch}], total_unpushed, missing_on_origin[]} from local refs only (never fetches; on_origin is "unknown" only when the repository has no origin ref at all; missing_on_origin lists only new branches with commits of their own). Tell the user what is ready to push; the answer comes from local refs and may be stale (remote_source=local_refs, local_refs_fetched_at: say "based on local refs from <time>, may be stale"); with remote=true origin is asked with ls-remote (network). An origin that cannot be queried never fails the call: that repository has on_origin=null, remote_checked=false and remote_error{kind,message,hint}; tell the user "origin not checked: <reason>", never that the branch is not on origin, and ask whether to fix access. When remote_checked is false (the default local-refs mode) on_origin is null and the local answer is on_origin_local (with refs_fetched_at): say "not seen on origin (local refs from <time>, may be stale)", never "branch not on origin"; only remote=true answers on_origin true/false.
- Fetching from a remote that cannot be reached (network, auth, unknown host) is an error with category git whose message says "fetch failed", never "the branch does not exist". A branch that is absent on a reachable remote is reported as not found.

RULES
- Paths in results are absolute. Repo selectors accept a repo folder name, a package name or a path (absolute, ~ or relative to the server's cwd); a path may be outside scope. A package of a repo that has no pubspec.yaml at its root is selected as "<repo>:<subpath>" (the repo part is a name or a path).
- complete_worktree is destructive: it removes every worktree of the workspace and refuses dirty ones unless force=true. Check workspace_status first and ask the user before using force; it needs confirm=true (after you asked the user) when the client cannot elicit.
- create_worktree is the older one-shot create (no confirmation step); prefer plan_create + create_workspace.
- clean_worktree runs flutter/dart clean in the managed worktree the server was started in (no workspace name; rarely needed: use it only when the user asks to clean the build output of the worktree you run in).
- get_version returns the version of the flutree binary this server runs: use it when the user asks which flutree is installed or to report a problem.
- server_outdated: when the flutree binary on disk is newer than this running server (an upgrade happened while the client kept the server open), every tool result carries server_outdated {running, installed, hint} and a text line starting with WARNING server_outdated. This server still exposes the OLD tools and arguments: tell the user to restart the MCP client (or reload its MCP servers) to load the new ones. Never try to restart or kill the client yourself. No field means no drift.
- Errors are tool results with isError=true and a JSON body {category, message, hint, code}. Follow the hint; categories are input, precondition, git, persistence and unexpected.
`

// guideMarkdown is served as flutree://guide. It repeats the instructions with
// the detail and examples that would be too long for the initialize result.
const guideMarkdown = `# flutree guide for agents

flutree creates **workspaces**: a set of git worktrees from several local Flutter
repositories that share one feature branch and resolve each other through a
generated ` + "`pubspec_overrides.yaml`" + `.

## Concepts

| Term | Meaning |
| --- | --- |
| Root repo | The app you work on. Its worktree lives in ` + "`root/<repo>`" + `. |
| Package repos | Other Flutter repos the root depends on. Worktrees in ` + "`packages/<repo>`" + `. |
| Workspace | Root + packages, registered under one name. |
| Base branch | The branch/commit-ish a worktree branch starts from. Each repo has its own. |

Destination: ` + "`~/Documents/worktrees/<name>/`" + ` (the name is lowercased and slugified).

` + "```" + `
~/Documents/worktrees/feature-login/
  root/app/                 <- root worktree, branch feature/feature-login
    pubspec_overrides.yaml  <- generated, git-excluded
  packages/core/            <- package worktree, same branch name
  packages/ui/
  feature-login.code-workspace
` + "```" + `

The branch defaults to ` + "`feature/<name>`" + ` and is the same in every worktree. The
original repositories only gain that branch and the worktree entries.

## pubspec_overrides.yaml

Created in the root worktree when at least one package is selected (a root-only
workspace has none). A ` + "`pubspec_overrides.yaml`" + ` **replaces** the
` + "`dependency_overrides`" + ` of ` + "`pubspec.yaml`" + `, so flutree carries these into it, lowest
precedence first:

1. plain ` + "`path:`" + ` dependencies between the selected repos, remapped to worktrees;
2. the ` + "`dependency_overrides`" + ` already in the root ` + "`pubspec.yaml`" + ` (version, ` + "`path`" + `,
   ` + "`git`" + `, ` + "`hosted`" + `); relative paths that leave the repo are rebased to still resolve;
3. entries already in the worktree's ` + "`pubspec_overrides.yaml`" + `;
4. the selected package worktrees (they win on conflict).

` + "`pubspec.yaml`" + ` is not modified by flutree's workspace tools; only the opt-in
` + "`link_remote`" + ` edits it (see "Remote link" below). The override file is listed in the root
repository's ` + "`.git/info/exclude`" + ` so it is never committed; ` + "`.gitignore`" + ` is untouched.

Each selected package worktree gets its own ` + "`pubspec_overrides.yaml`" + ` too, because
` + "`pubget`" + ` resolves inside every package and pub only reads the overrides of the package it
resolves. It points the selected packages that package depends on (directly or through other
selected packages, whatever the dependency spec: path, git, hosted or version) at their
worktrees, and carries the package's own ` + "`dependency_overrides`" + ` with the same rules as
the root. A package that needs nothing gets no file, and a package that uses Dart pub workspaces
(` + "`resolution: workspace`" + `) is skipped with a note. The rule does not depend on link_remote: a package's file always carries path overrides to every sibling in its resolved graph from create on, and create_workspace, add_repo, remove_repo, sync_workspace, link_remote and unlink_remote all regenerate it with the same function (same workspace state, same bytes; linking and unlinking leave it as it was). plan_create lists these files under
` + "`package_overrides`" + `; workspace_status reports whether each exists. They are git-excluded
in their own repository and ` + "`add_repo`" + ` regenerates them all.

Paths are relative to the worktree that holds the file. Example (` + "`core`" + ` and ` + "`ui`" + ` selected):

` + "```yaml" + `
dependency_overrides:
  core:
    path: ../../packages/core
  ui:
    path: ../../packages/ui
` + "```" + `

## Remote link (opt-in): link_remote, unlink_remote, check_unlinked

Locally the workspace resolves packages through ` + "`pubspec_overrides.yaml`" + `; CI only sees the
committed ` + "`pubspec.yaml`" + `. When the user wants CI to resolve the ticket branches of every
repository, ` + "`link_remote`" + ` writes temporary git overrides into the ` + "`pubspec.yaml`" + ` of each repository
of the workspace. **It is the only tool that edits ` + "`pubspec.yaml`" + `**, so use it only when the user asks.

` + "```yaml" + `
dependency_overrides:
  # flutree:managed-begin feature-login
  # Temporary: remove before merging into develop
  core:
    git:
      url: git@github.com:team/core.git   # origin URL of that package's repository
      ref: Feature/ABC-1/login              # the branch checked out in that worktree
      path: packages/core                   # only when the package is in a subfolder
  # flutree:managed-end
` + "```" + `

The ROOT gets an entry for EVERY workspace package (its overrides apply to the whole graph, so they win
over whatever a hub pins; ` + "`root_only_graph: true`" + ` limits it to what its pubspec.yaml reaches). Each PACKAGE
repository gets an entry for every sibling in its own resolved graph (pub ignores the overrides of a
package's dependencies, and a package's CI resolves that package alone), detected from its
` + "`pubspec.lock`" + `, else from the hub's pubspec.yaml in the pub cache or a local clone; when neither exists the tool stops
(run pub get there, or ask the user for ` + "`package_overrides: all|none`" + `). A sibling of the same repository that a package declares by git URL also gets an entry to the ticket branch (relative path: siblings are left alone); package_overrides all never links the root app. A package inside a repository gets its own
block in its own pubspec.yaml. Each entry says why: ` + "`reason`" + ` is ` + "`direct`" + `, ` + "`lockfile`" + `, ` + "`hub`" + ` or ` + "`all`" + `. Comments, order and every
other entry stay untouched and ` + "`unlink_remote`" + ` restores the file byte for byte. flutree never
commits or pushes; ` + "`pubspec_overrides.yaml`" + ` is regenerated so a local ` + "`pub get`" + ` still resolves to the
worktrees.

1. ` + "`link_remote {name, dry_run: true}`" + ` writes nothing and returns the plan: ` + "`repos[].entries`" + `,
   ` + "`conflicts`" + `, ` + "`branches[].on_origin`" + `, ` + "`unpushed`" + `, ` + "`push_order`" + ` (leaf packages first, root last) and
   ` + "`tracked_lockfiles`" + ` (they must be refreshed against the remote refs with ` + "`pub get`" + ` in a clean checkout of the pushed branch, without ` + "`pubspec_overrides.yaml`" + `; ` + "`verify_remote`" + ` only checks the root and never changes ` + "`pubspec.lock`" + `).
2. Show the plan. **The user decides** (a client that can elicit is asked by the tool itself; otherwise ask the user and pass the answers) when it lists ` + "`conflicts`" + ` (a manual override of the same package:
   ` + "`take-over`" + `, ` + "`keep`" + ` or ` + "`abort`" + `, passed as ` + "`on_conflict`" + `) or ` + "`unpushed`" + ` branches (` + "`continue`" + ` or
   ` + "`abort`" + `, passed as ` + "`on_unpushed`" + `; a package graph that cannot be detected is ` + "`package_overrides`" + ` ` + "`all`" + ` or ` + "`none`" + `; branches are looked up with ` + "`git ls-remote --heads`" + `). If origin
   cannot be queried the tool stops with ` + "`could not check branches on origin: <reason>`" + ` before planning (` + "`on_unpushed: continue`" + `
   does not hide it); only with the user's agreement plan with ` + "`offline: true`" + ` (` + "`remote_checked: false`" + `, a warning).
   ` + "`cycles`" + ` lists repositories that override each other: push all of them before any CI can pass.
   ` + "`delivery`" + ` carries the consequences to tell the user: a package's CI passes only once the sibling branches it
   points to are pushed (` + "`push_order`" + ` covers packages, leaf first); every repository with a block, packages
   included, runs ` + "`unlink_remote`" + ` (or pins the released tag) before merging into its base; ` + "`check_unlinked`" + `
   belongs in every repository's CI.
3. After an explicit yes: ` + "`link_remote`" + ` with the same arguments, the answers and ` + "`confirm: true`" + `.
   Without the answers it returns ` + "`needs_user_input`" + ` and changes nothing.
4. Before merging: ` + "`unlink_remote {name}`" + ` (asks the user too). ` + "`pin: {\"core\": \"v1.4.0\"}`" + ` replaces a managed
   override with a pinned tag, branch or full commit sha outside the block, for a package that was merged and tagged; the
   ref is looked up on the package's origin first (git ls-remote over tags and branches): a ref origin has as neither
   is an input error, an unreachable origin is "could not check ref ... on origin: <reason>", and both write nothing
   (tell the user; a sha cannot be looked up: it is accepted with a warning and ` + "`pins[].checked: false`" + `;
   ` + "`offline: true`" + ` skips the check with a warning and ` + "`remote_checked: false`" + `, only if the user agrees;
   ` + "`remote_checked`" + ` is also false when nothing was pinned). HUB RELEASE: when ` + "`link_remote`" + `, ` + "`push_workspace`" + `
   or ` + "`workspace_status`" + ` return ` + "`release_plan[{step, description, command, manual}]`" + ` the root reaches workspace
   packages through a hub (a member, or a git dependency of the root that is not one): tell the user the five steps
   (merge the package PRs; tag the packages if the team does so; update the hub on a ticket branch to the merged or
   tagged refs, then merge and tag it; pin the hub tag in the root; merge the root) and which are manual. Step 4 is
   ` + "`unlink_remote {name, pin_dependency: {\"hub_pkg\": \"<tag>\"}}`" + `: it edits only the ` + "`ref:`" + ` line of that git
   dependency of the root (the diff is in ` + "`pinned_dependencies[].diff`" + `: show it), checks the ref on the origin of
   the dependency (missing: input error, nothing written; unreachable: typed git error; ` + "`offline: true`" + ` skips),
   never creates the tag and does NOT unlink. It also returns ` + "`covered[{package, status: covered|unverified|not_covered, reason}]`" + `:
   which managed overrides of the root the pinned hub covers (unverified = could not be proven: say so, never treat it
   as covered). Ask the user, then ` + "`drop_covered: true`" + ` removes exactly the covered entries and keeps the rest (` + "`dropped[]`" + `);
   finish with a plain ` + "`unlink_remote {name}`" + ` for what is left. ` + "`pin`" + ` and ` + "`pin_dependency`" + ` cannot be combined. If somebody edited a managed block by
   hand the tool fails with a precondition error that lists the changed lines per file and changes nothing: show them
   to the user, and only if they accept losing those edits call again with ` + "`force: true`" + `.
5. ` + "`check_unlinked {path?}`" + ` is read-only and tells whether any ` + "`pubspec.yaml`" + ` still holds a block (the same
   check as ` + "`flutree check-unlinked`" + `, for CI and git hooks; flutree never installs hooks or files in the
   repositories). ` + "`check_unlinked {ci_snippet: sh|pwsh|github-actions}`" + ` returns instead a copy-paste CI guard
   that needs no flutree binary (only git, tracked files), for pipelines that cannot install flutree: show it to the user.
   ` + "`workspace_status`" + ` shows ` + "`linked`" + ` and ` + "`linked_files`" + `,
   and ` + "`stale_overrides`" + ` (` + "`[{file, package, ref, branch}]`" + `): block overrides whose ref no longer matches the branch
   checked out in the repository they point to; ` + "`doctor`" + ` reports them too. Tell the user to re-run ` + "`link_remote`" + `.

` + "`via_hub: true`" + ` links an aggregator package (the hub) instead of every package behind it; pass ` + "`hub`" + ` when
the graph has several candidates. ` + "`root_only_graph`" + `, ` + "`package_overrides`" + ` (` + "`graph`" + ` default, ` + "`all`" + `, ` + "`none`" + `) and ` + "`offline`" + `
are described above; ask the user before using them.

## Join or restore an existing ticket (from_existing)

` + "`plan_create`" + ` and ` + "`create_workspace`" + ` take ` + "`from_existing=true`" + ` when the ticket's branches already
exist: pushed by a teammate, or kept after ` + "`complete_worktree`" + ` (which never deletes them). Ask the
user whether the branch exists; do not guess. Per repository flutree uses the branch that exists
(local, origin or both, matched case-insensitively and reported with its real name) and creates
it from the base branch only when neither has it. It never creates a branch that exists, never
resets, rebases or forces: origin is only fetched, a local branch behind origin is fast-forwarded,
a local branch with commits of its own is kept, and the upstream is set to origin/<branch>.

The plan and the created result carry ` + "`branch_plan`" + `:

` + "```json" + `
{"branch_plan": [
  {"repo": "app", "branch": "Feature/ABC-1/x", "requested_branch": "feature/abc-1/x", "source": "origin", "ahead": 0, "behind": 0, "diverged": false, "upstream": "origin/Feature/ABC-1/x"},
  {"repo": "core", "branch": "feature/abc-1/x", "source": "new", "ahead": 0, "behind": 0, "diverged": false}
]}
` + "```" + `

Show it to the user before they approve. A diverged local branch refuses the plan (precondition,
details ` + "`{repo, branch, ahead, behind}`" + `) before anything is created. Names that differ only by case in
one repository (local and/or origin) at the SAME commit are one branch (the local one is reused, it tracks the remote's
real spelling; branch_plan[].case_variants lists them and resolution is "same_commit"). At DIFFERENT commits the plan is
refused (precondition, details.refs[{ref, commit, against[{other, ahead, behind}]}]): show the refs to the user, ask which
one, then pass branch_for={"<repo>": "<exact branch>"} (branch still applies to the other repositories). On a case-insensitive file system (macOS, Windows) only the local spelling can work: the hint offers just that one, and an origin spelling that collides by case with a local branch is refused at plan time (nothing created). A branch already
checked out in another worktree refuses the plan with an error that names it (details {repo, branch, worktree, registered,
workspace}): show it to the user; for a REGISTERED workspace worktree the error names that workspace: suggest working
in it (get_status, add_repo to grow it) or completing it first, or another branch. A second checkout of a branch is never made. An unreachable origin is a typed fetch error ("fetch failed"); only with
the user's agreement use ` + "`offline=true`" + ` (local refs; the result warns they may be stale). When a pushed
pubspec already holds a flutree managed block the result has ` + "`linked`" + `, ` + "`linked_files`" + ` and, for another
workspace name, ` + "`linked_as`" + `; nothing is changed in those files.

## Other generated state

- ` + "`<name>.code-workspace`" + `: VSCode workspace with the root and package folders. Controlled by ` + "`workspace.generate`" + ` (default true).
- ` + "`.env`" + ` and ` + "`.env.*`" + ` of each source repo are copied into its worktree (` + "`copy_root_files`" + ` adds patterns).
- SDK setup: if a repo pins fvm (` + "`.fvmrc`" + `) or puro (` + "`.puro.json`" + `), flutree runs
  ` + "`fvm use <version>`" + ` or ` + "`puro use <env>`" + ` in its worktree. ` + "`sdk.manager`" + ` is ` + "`auto`" + ` (fvm
  first), ` + "`fvm`" + `, ` + "`puro`" + ` or ` + "`none`" + `. Failures are reported in ` + "`sdk_setup`" + ` and never undo the workspace.
- Registry: ` + "`~/Documents/worktrees/.worktrees_registry.json`" + `. Package worktrees are
  stored as ` + "`<name>__pkg__<repo>`" + ` records but are folded into their workspace by the tools.

## Push (` + "`push_workspace`" + `)

When the user wants the workspace branches on origin (` + "`workspace_status.ready_to_push`" + ` says what is waiting),
call ` + "`push_workspace {name, dry_run: true}`" + ` first: it pushes nothing and returns the plan in dependency order
(leaf packages first, the root last): ` + "`plan[{order, repo, branch, commits, set_upstream, action: push|skip, reason}]`" + `
and ` + "`warnings`" + ` (uncommitted changes and uncommitted ` + "`link_remote`" + ` blocks are not pushed). Show it, and only after
the user says yes call it again with ` + "`confirm: true`" + ` (a client that can elicit always asks the user itself). It only runs
` + "`git push [-u] origin <branch>`" + `: never forced, never the base branch or a detached HEAD, and it stops at the first
failure, returning ` + "`pushed[]`" + `, ` + "`failed{repo, kind, hint}`" + ` and ` + "`not_attempted[]`" + `. ` + "`kind: rejected`" + ` means origin has
commits the branch lacks: tell the user to run ` + "`flutree sync`" + `.

## Project config (local, per root repository)

The user may store project defaults for a root repository in their local flutree config (` + "`flutree config set --project <root> <key> <value>`" + `; nothing is read from the repository): ` + "`packages`" + `, ` + "`base_branch`" + `,
` + "`package_base.<selector>`" + `, ` + "`branch_template`" + ` (for example ` + "`feature/{name}`" + ` or ` + "`feature/{ticket}/{desc}`" + `), ` + "`branch_pattern`" + ` (a regular expression every branch must match), ` + "`copy_root_files`" + `, ` + "`sdk.manager`" + `
and ` + "`sync.update_local_base`" + `. Precedence: explicit arguments > project section > matching team profile
(see "Team profiles") > global config (the table below) > built-in defaults. ` + "`plan_create`" + ` and ` + "`create_workspace`" + ` fill what you omit
from it and report ` + "`config_file`" + ` and ` + "`config_sources`" + ` (` + "`flag`" + `, ` + "`project`" + `, ` + "`global`" + ` or
` + "`default`" + ` per setting). ` + "`verify_remote`" + ` checks a workspace against its remote refs.

Over MCP, and only when the user asks: ` + "`set_config`" + ` / ` + "`get_config`" + ` take ` + "`project`" + ` (the root repository path) for these keys (` + "`get_config`" + ` returns ` + "`value`" + ` and ` + "`source`" + `), ` + "`unset_config`" + ` removes a key or the whole section and ` + "`list_config`" + ` lists them. Without ` + "`project`" + ` they act on the global config as before.

## Team profiles (shared defaults, no files in the product repositories)

A **team profile** holds the defaults a team agrees on for one root repository: ` + "`packages`" + `,
` + "`base_branch`" + `, ` + "`package_base.<selector>`" + `, ` + "`hub`" + ` (the hub package name for link_remote), ` + "`branch_template`" + `, ` + "`branch_pattern`" + `,
` + "`sdk.manager`" + `, ` + "`sync.update_local_base`" + `, ` + "`copy_root_files`" + `, ` + "`link_remote`" + ` defaults (` + "`via_hub`" + `,
` + "`on_unpushed`" + `, ` + "`on_conflict`" + `, ` + "`package_overrides`" + `, ` + "`root_only_graph`" + `) and ` + "`cleanup.stale_days`" + `. It lives in the user's local flutree config
and is matched to a root repository by its normalized origin URL (credentials, scheme and ` + "`.git`" + `
ignored; fallback: the root package name). ` + "`plan_create`" + `, ` + "`create_workspace`" + `, ` + "`add_repo`" + ` and ` + "`link_remote`" + `
apply the matching one automatically and report ` + "`profile`" + `; tell the user which one was applied.
Precedence: explicit arguments > the user's own project section > matching profile > global config >
defaults; ` + "`config_sources`" + ` and ` + "`show_config`" + ` name the layer of each value (` + "`flag`" + `, ` + "`project`" + `,
` + "`profile:<name>`" + `, ` + "`global`" + `, ` + "`default`" + `). flutree never adds, requires or reads a file committed in a
repository (a ` + "`.flutree.yaml`" + ` in a repo is ignored).

- ` + "`list_profiles`" + `, ` + "`get_profile {name}`" + `, ` + "`show_config {project?}`" + ` are read-only.
- ` + "`export_profile {name, out?}`" + ` renders the standalone file (` + "`schema: flutree.profile/v1`" + `); the team keeps it in
  a wiki, gist or tooling repo, never in a product repository.
- ` + "`import_profile {source}`" + ` (a file path or an https URL) validates the file (unknown keys and wrong types
  are input errors), returns ` + "`status: confirmation_required`" + ` with ` + "`change.diff`" + ` and writes nothing. Show the
  diff and, after an explicit yes, call again with ` + "`confirm: true`" + ` (` + "`dry_run: true`" + ` only returns the diff).
  ` + "`sync_profile`" + ` does the same for ` + "`FLUTREE_PROFILE_SOURCE`" + ` or the ` + "`profile.source`" + ` config key.
  ` + "`remove_profile {name}`" + ` removes one after the user confirms.
- Never fetch or import on your own: ask the user for the source. Only https URLs are accepted (never http),
  redirects to non-https are refused, the download is limited to 1 MiB, and a failed fetch is a typed error
  (` + "`Failed to fetch the profile`" + `) that leaves the local profile unchanged. Nothing from the file is executed.

## Where the workspace is

The result of ` + "`create_workspace`" + ` (and ` + "`add_repo`" + `) has ` + "`container_path`" + ` (the workspace folder with ` + "`root/`" + `, ` + "`packages/`" + ` and the ` + "`.code-workspace`" + ` file), ` + "`agent_dir`" + ` and ` + "`agent_dir_reason`" + `. ` + "`agent_dir`" + ` is the directory to open a coding agent from: the container when the workspace has packages, the root worktree when it is root-only. Always tell the user both after creating. ` + "`next_step`" + ` stays ` + "`cd <root worktree>`" + `.

## Configuration

| Key | Meaning |
| --- | --- |
| ` + "`scope.root`" + ` | Default folder searched for Flutter repos (empty = unset). |
| ` + "`workspace.generate`" + ` | Write the ` + "`.code-workspace`" + ` file (default ` + "`true`" + `). |
| ` + "`sdk.manager`" + ` | ` + "`auto`" + ` (default), ` + "`fvm`" + `, ` + "`puro`" + `, ` + "`none`" + `. |
| ` + "`sync.update_local_base`" + ` | After a sync with origin, fast-forward the local base branch when safe: ` + "`ask`" + ` (default), ` + "`always`" + `, ` + "`never`" + `. |
| ` + "`profile.source`" + ` | File path or https URL that ` + "`sync_profile`" + ` refreshes the team profile from (the ` + "`FLUTREE_PROFILE_SOURCE`" + ` variable wins). Empty = unset. |

## Recommended flow

1. ` + "`get_config`" + ` / ` + "`list_worktrees`" + ` to see defaults and existing workspaces.
2. ` + "`discover_repos`" + ` (scope) then ` + "`inspect_repo`" + ` and ` + "`list_branches`" + ` for candidates.
3. **Ask the user**: name, root repo, packages, base branch of the root and of each package.
4. ` + "`plan_create`" + ` (no side effects). Show the plan. New branches are checked against local refs
   under refs/heads (loose or packed), never against remote-tracking refs. If the local collision
   is refused on a case-insensitive volume, ask the user whether to use the spelling from
   details.suggested_branch. The diagnostics show up to five local refs and count any others
   in details.omitted_refs.
5. After an explicit yes: ` + "`create_workspace`" + ` with ` + "`confirm: true`" + `. Then tell the user where the workspace is (` + "`container_path`" + `) and the directory to open the agent from (` + "`agent_dir`" + `).
6. ` + "`workspace_status`" + ` and ` + "`pubget`" + `. ` + "`verify_remote`" + ` checks (read-only, but it uses the network) that the workspace resolves without the local overrides, as CI will. ` + "`doctor`" + ` checks the overall health (read-only unless ` + "`fix: true`" + ` and the user confirms).
7. ` + "`add_repo`" + ` to attach more repositories later.
8. ` + "`remove_repo`" + ` (` + "`dry_run`" + ` first, then ` + "`confirm: true`" + ` after the user agreed) takes one package repository out of the workspace; its branch stays.
9. ` + "`complete_worktree`" + ` when the work is merged: removes the worktrees, keeps the local branches.
10. Cleanup of many workspaces: ` + "`prune`" + ` (read-only) shows candidates, unregistered folders and what each removal would lose. Show it to the user; remove with ` + "`apply: true`" + ` only after they choose (` + "`all: true`" + ` for every workspace, ` + "`select`" + ` for named ones, ` + "`include_unregistered: true`" + ` for leftover folders, including live worktrees of repositories the registry does not know: unregistered[].owner_from_gitdir). If a worktree has ` + "`base_ambiguous: true`" + ` (several equally close bases, see base_candidates) ask the user which base is right and pass ` + "`base`" + `; check removed[].git_metadata after removing: for status failed give the user its manual_fix commands. ` + "`doctor`" + ` only repairs bookkeeping (registry entries and git metadata) and never deletes folders.
11. Catching up with the base: ` + "`sync_workspace`" + ` (` + "`dry_run: true`" + ` first, then ` + "`confirm: true`" + ` after the user agrees) fast-forwards, merges or rebases every repository of a workspace onto ` + "`origin/<base>`" + `. Skipped repositories (uncommitted changes, detached HEAD, merge in progress) and conflicts (aborted, left clean) are reported per repository in ` + "`repos[]`" + `: tell the user and never commit or stash for them. The local base branch is never moved.

Example:

` + "```json" + `
// discover_repos
{"scope": "/Users/me/code"}
// plan_create (after asking the user)
{"name": "feature-login", "root_repo": "app", "packages": ["core", "ui"],
 "base_branch": "develop", "package_base": {"core": "main", "ui": "develop"},
 "scope": "/Users/me/code"}
// create_workspace: same arguments plus
{"confirm": true}
` + "```" + `

## Selectors

` + "`root_repo`" + ` and ` + "`packages`" + ` entries are a repo folder name, a package name, or a path
(absolute, ` + "`~/x`" + ` or relative to the server's working directory). A path to a
Flutter repo outside ` + "`scope`" + ` is accepted, so repositories may live in unrelated
folders. ` + "`package_base`" + ` keys are the repo folder names (or repo paths).

### Packages in subfolders (` + "`<repo>:<subpath>`" + `)

A git repo with **no** ` + "`pubspec.yaml`" + ` at its root but packages exactly one level
below it (a hub with ` + "`pkg_a/`" + ` and ` + "`pkg_b/`" + `) cannot be selected by name alone:
` + "`discover_repos`" + ` lists it once per package with ` + "`subpath`" + ` and ` + "`selector`" + `
(` + "`hub:pkg_a`" + `), and ` + "`inspect_repo`" + ` on its path answers ` + "`is_flutter: false`" + ` with
` + "`packages: [{name, subpath}]`" + `. Pass those selectors one by one:

` + "```json" + `
// plan_create / create_workspace
{"name": "feature-login", "root_repo": "app", "packages": ["hub:pkg_a", "hub:pkg_b", "core"],
 "base_branch": "develop", "package_base": {"hub": "main", "core": "main"}, "scope": "/Users/me/code"}
// add_repo
{"workspace_name": "feature-login", "repos": ["hub:pkg_a"], "package_base": {"hub": "main"}, "scope": "/Users/me/code"}
` + "```" + `

- The bare repository (` + "`\"hub\"`" + `) is an ` + "`input`" + ` error that lists the candidates: ask the
  user which packages, never guess. A root repository needs its own ` + "`pubspec.yaml`" + `.
- The repository gets **one** worktree (` + "`packages/hub`" + `) and **one** branch. Each selected
  package is a workspace member with its own name. ` + "`plan_create`" + ` lists them in
  ` + "`packages[].members`" + ` and the result in ` + "`selected_packages`" + `.
- ` + "`package_base`" + ` has one entry per repository (` + "`hub`" + `), never per package.
- The root's ` + "`pubspec_overrides.yaml`" + ` points every member at its own subfolder
  (` + "`pkg_a: path: ../../packages/hub/pkg_a`" + `); a member that needs overrides gets its own
  file next to its own ` + "`pubspec.yaml`" + ` (git-excluded as ` + "`/pkg_a/pubspec_overrides.yaml`" + `).
- ` + "`add_repo`" + ` with another package of an attached hub joins the same worktree: no new
  branch, ` + "`added_repos`" + ` stays empty and ` + "`added_packages`" + ` lists ` + "`hub:pkg_b`" + `.
- ` + "`pubget`" + ` runs in each member's folder, and ` + "`workspace_status`" + ` lists the members of
  the repository under ` + "`members`" + ` with each member's overrides.
- ` + "`link_remote`" + ` treats the repository as one member: one branch, one push step, and one
  git override per package with ` + "`path: <subpath>`" + `. A member that needs overrides of its own
  gets its own managed block in its own ` + "`pubspec.yaml`" + `; ` + "`unlink_remote`" + ` removes them all.
- Older workspaces are unaffected: the registry record of such a repository (and only
  of it) gains an optional ` + "`subpaths`" + ` list.

## Errors

Failures are tool results with ` + "`isError: true`" + ` and a JSON body
` + "`{category, message, hint, code}`" + `. Categories: ` + "`input`" + ` (fix the arguments),
` + "`precondition`" + ` (state is not ready, for example the workspace already exists),
` + "`git`" + `, ` + "`persistence`" + `, ` + "`unexpected`" + `. Always read the hint.

## Safety

- ` + "`complete_worktree`" + ` removes every worktree of a workspace. It refuses worktrees with
  uncommitted changes unless ` + "`force: true`" + `; check ` + "`workspace_status`" + ` and ask first.
- ` + "`remove_repo`" + ` deletes the worktree folder of one package repository (the branch stays). It refuses
  uncommitted changes and unpushed commits unless ` + "`force: true`" + `; use ` + "`dry_run: true`" + ` first, show
  ` + "`at_risk`" + ` and ask before using force or ` + "`confirm: true`" + `.
- ` + "`create_workspace`" + ` and ` + "`plan_create`" + ` never touch the original repositories except
  for adding the feature branch when applied.

## Other tools

- ` + "`create_worktree`" + ` is the legacy one-shot create (no plan and no confirmation step): prefer
  ` + "`plan_create`" + ` then ` + "`create_workspace`" + `.
- ` + "`clean_worktree`" + ` runs flutter/dart clean in the managed worktree the server was started in
  (it takes no workspace name; rarely needed, use it only when the user asks for it).
- ` + "`get_version`" + ` returns the version of the flutree binary the server runs: use it when the user asks
  which flutree is installed or when reporting a problem.
- ` + "`server_outdated`" + ` in a tool result ({running, installed, hint} plus a text line starting with
  WARNING) means the flutree binary on disk is newer than this running server (checked on every call,
  cached about 60 seconds). The server still exposes the old tools and arguments: tell the user to
  restart the MCP client to load the new ones. Never restart or kill the client yourself.
`
