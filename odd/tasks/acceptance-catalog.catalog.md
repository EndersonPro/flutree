# flutree acceptance scenarios (user-provided catalog, verbatim IDs; condensed copy for the review)

Tags: [2.3.0] existing behavior (regression), [H1]..[H5] specified in gaps doc, [NEW] not specified yet.

Fixtures: F-SINGLE root only; F-DIRECT root depends directly on A and B (git deps); F-HUB root depends only on HUB (git dep with path: hub_pkg, not a member), HUB depends on A and B, A depends on HUB (reaches B only through it), B leaf; F-SUBDIR one repo with pkg_a/ pkg_b/ no root pubspec; F-CYCLE A and B reach each other through HUB; F-CASE root on Feature/ABC-1/x, packages on feature/abc-1/x; F-MANUAL root has hand-written git overrides with comments for workspace packages; F-NET failing origin URL (closed port or HTTP 403 stub); F-SDK fake fvm/puro on PATH rewriting .fvmrc; F-MCP client configs (Claude, Codex TOML, Cursor, VS Code, Gemini, OpenCode) with other servers, comments, custom key order/indentation, flutree entry pointing to deleted versioned path; F-SYMLINK temp root reached through a symlink.

Global invariants: INV-01 product repos git status clean except opt-in managed block; flutree files excluded via .git/info/exclude; .gitignore never touched. INV-02 source repos gain only new branches and worktree entries, no commits/config changes. INV-03 --json parses and keeps documented fields; exit 0 = success; blocked/failed/partial non-zero. INV-04 no destructive action without --yes / interactive confirm / MCP confirm=true or elicitation. INV-05 re-running a successful command changes nothing or fails clearly. INV-06 network failures are typed (auth, HTTP status, DNS, timeout), never "not found". INV-07 SIGINT leaves consistent state (rollback or resumable, never half-written files). INV-08 no stack traces; secrets from .env never in output/logs.

1 Installation and MCP
INS-01 [2.3.0] flutree via symlink to versioned dir; mcp install writes stable path, never Cellar/<version> or scoop/apps/<version>.
INS-02 [2.3.0] F-MCP; mcp install --repair rewrites only flutree entry, backup per changed file, other servers/keys keep values, exit 0.
INS-03 [H5] F-MCP; --repair keeps every byte outside the flutree entry (key order, indentation, comments, trailing newline).
INS-04 F-MCP; --repair --dry-run prints diff per file, writes nothing.
INS-05 [NEW] non-TTY, no confirmation flag; repair behavior explicit and documented: requires --yes or prints it applied. Never writes silently.
INS-06 healthy configs; repair writes nothing, no backup, exit 0.
INS-07 one malformed config; typed error for that file, untouched, others repaired, exit non-zero.
INS-08 client not installed; reported skipped.
INS-09 stale path; mcp doctor reports ENOENT per client, exits non-zero.
INS-10 MCP server lists every tool, get_version == flutree --version, instructions mention every tool.
INS-11 [NEW] after binary upgrade leaving configs stale, first flutree command warns and points to mcp install --repair.

2 Config and profiles
CFG-01 [2.3.0] config show --origin on fresh HOME: every key source default.
CFG-02 [2.3.0] same key as flag, user config, profile: precedence flag > user > profile > default, each shows source.
CFG-03 invalid value: error lists allowed values, non-zero, config unchanged.
CFG-04 profile export then import: schema flutree.profile/v1, round trip identical.
CFG-05 profile import, user declines diff: local profile unchanged.
CFG-06 unknown schema/version import: typed error, unchanged.
CFG-07 https import/sync fails (F-NET): typed error, unchanged.
CFG-08 no profile.source; profile sync error explains how to set it.
CFG-09 root origin SSH vs HTTPS normalize to same key; applied profile printed.
CFG-10 two profiles match same root: ask or ambiguity error, never silent pick.
CFG-11 profile values with shell metacharacters treated as literals, nothing executed.
CFG-12 [2.3.0] committed .flutree.yaml in product repo ignored; config show --origin never shows it.

3 Discovery
DSC-01 [2.3.0] discover_repos lists every repo with root pubspec.yaml with name.
DSC-02 [H2] F-SUBDIR: lists repo:pkg_a and repo:pkg_b.
DSC-03 non-git folders, .dart_tool, build, symlink loop skipped; no hang; within time bound.
DSC-04 inspect_repo reports branch, SDK pin, path deps, git deps, hub candidate.
DSC-05 unreachable origin: list_branches lists local branches with typed warning.
DSC-06 detached HEAD, no commits, bare repo: reported clearly, no crash.

4 Plan and create
CRT-01 [2.3.0] plan_create: fs and git snapshot identical before/after.
CRT-02 [2.3.0] F-SINGLE create: worktree, branch feature/<slug>, registry entry, .code-workspace, no pubspec_overrides.yaml.
CRT-03 [2.3.0] F-DIRECT create: pubspec_overrides.yaml path overrides, file excluded, pub get resolves A and B from worktrees.
CRT-04 [2.3.0] F-HUB create with A and B: root pub get resolves A and B from worktrees though reached via HUB.
CRT-05 [H2] F-SUBDIR create with both: one worktree, two members, overrides with correct subpath.
CRT-06 [2.3.0] different base per repo incl. a tag: each worktree starts from its base.
CRT-07 [2.3.0] --sync-with-remote: fetch and branch from origin/<base>; local base fast-forwarded when safe, else skipped with reason (local commits outside origin, dirty checkout). Never rebase/reset/force.
CRT-08 --sync-with-remote with F-NET on second repo: nothing created, typed error names the repo.
CRT-09 name with uppercase/spaces/unicode: deterministic slug shown; collision with existing workspace rejected.
CRT-10 branch exists locally: clear error, or reuse only with explicit flag; never reset.
CRT-11 branch checked out in another worktree: error names that worktree, nothing created.
CRT-12 failure on Nth repo: every worktree, branch, registry entry already created rolled back, non-zero.
CRT-13 [2.3.0] .env/.env.* and copy_root_files copied; values never in output.
CRT-14 [2.3.0] F-SDK: repo already pins version shows skipped; same-version rewrite restored (restored_files); different version kept and in warnings.
CRT-15 sdk.manager=none or missing binary: reason reported, workspace still created.
CRT-16 [2.3.0] unexpected file changed in new worktree listed in post_create_dirty.
CRT-17 [2.3.0] workspace.generate=false: no .code-workspace.
CRT-18 [2.3.0] root's own dependency_overrides and path deps carried into pubspec_overrides.yaml with relative paths rebased.
CRT-19 paths with spaces or unicode: every step works.
CRT-20 SIGINT during create: rollback like CRT-12.

5 Join or restore existing ticket [NEW]
JON-01 feature/x pushed in root and two packages; create from existing branches: each worktree tracks origin/feature/x, no new branch, upstream set.
JON-02 branch exists in only some repos: plan shows which track existing vs new, asks.
JON-03 local branch diverged from origin: refuse, show ahead/behind.
JON-04 F-CASE: case-insensitive match, real names used and reported.
JON-05 workspace removed but branches remain; recreated: no work lost.
JON-06 pushed branches already contain managed block: new workspace marked linked.

6 Add and remove repositories
ADD-01 [2.3.0] add-repo: worktree created; pubspec_overrides.yaml, .code-workspace, registry updated.
ADD-02 [NEW] linked workspace: add-repo updates managed blocks of root and affected packages (H1 rules), reports changes.
ADD-03 repo already in workspace: add-repo fails, changes nothing.
ADD-04 [H2] add-repo <repo>:<subpath> adds sub-package as member.
ADD-05 repo without root pubspec: error lists detected sub-packages.
RMV-01 [NEW] remove-repo: refuses dirty/unpushed unless selected; removes worktree; regenerates overrides and block entries; updates registry.
RMV-02 [NEW] remove-repo on root refused.

7 pub get and SDK
PUB-01 [2.3.0] pubget: every worktree resolves with pinned SDK, per-repo result; any failure non-zero and others still reported.
PUB-02 F-NET: typed error per repo.
PUB-03 pubspec.lock changes reported, nothing committed.

8 Status and list
STA-01 [2.3.0] list: status (active, missing, broken, completed), size, age, stale flag.
STA-02 [2.3.0] source repo deleted, gitdir missing, or worktree absent from git worktree list: broken with reason.
STA-03 [2.3.0] ahead/behind vs origin/<base>, warning when local base behind.
STA-04 [2.3.0] dirty files listed per repo.
STA-05 [2.3.0] each repo shows linked; stale block reported (ref no longer matches branch).
STA-06 [NEW] status includes "ready to push" summary: unpushed commits per repo, branches missing on origin.
STA-07 empty registry: JSON [] and exit 0.
STA-08 corrupt registry: typed error with recovery hint, registry never overwritten.

9 Sync base into workspace [NEW]
SYN-01 fetch and merge origin/<base> per repo (ff or merge, rebase only with explicit flag), per-repo report.
SYN-02 conflict in one repo: merge aborted and reported, others synced, non-zero.
SYN-03 dirty repo skipped with reason.
SYN-04 pubspec.yaml changed by merge: pubspec_overrides.yaml regenerated.

10 link-remote
LNK-01 [2.3.0] F-DIRECT: root block git {url, ref} per package, ref is real branch of each repo.
LNK-02 [H1] F-HUB: root gets one override per workspace package.
LNK-03 [H1] --root-only-graph: only packages root declares directly.
LNK-04 [H1] F-HUB lockfile in A: A gets override for B, reason lockfile.
LNK-05 [H1] F-HUB no lockfile in A: B detected from hub cached pubspec, reason hub.
LNK-06 [H1] neither source: plan stops with error naming A, non-zero.
LNK-07 [H1] --package-overrides all|none behave as specified, reason reported.
LNK-08 [H1] F-CYCLE: cycle reported and reflected in push order.
LNK-09 [H1] F-HUB: push order B, A, root.
LNK-10 [H2] subfolder package: git override carries path: <subpath>.
LNK-11 url exactly the package repo's origin URL; SSH and HTTPS preserved as configured.
LNK-12 [2.3.0] unpushed branches warn; --on-unpushed abort writes nothing non-zero; continue writes blocks.
LNK-13 [H3] F-NET: stops before planning, typed reason, writes nothing even with --on-unpushed continue.
LNK-14 [H3] --offline: blocks written, warning, remote_checked: false.
LNK-15 [2.3.0] F-MANUAL: take-over moves manual entry into block; keep leaves it and reports; abort writes nothing.
LNK-16 [H5] take-over: each file exactly one managed block.
LNK-17 [2.3.0] surgical YAML: comments, blank lines, order, CRLF, missing trailing newline preserved.
LNK-18 pubspec without dependency_overrides: link creates it, unlink removes it, byte-identical.
LNK-19 empty dependency_overrides: or only comments: round trip byte-identical.
LNK-20 link twice: second run no diff.
LNK-21 branch renamed after linking; link again updates block.
LNK-22 [2.3.0] pubspec_overrides.yaml carries committed git overrides with workspace packages as paths; local pub get resolves from worktrees.
LNK-23 [2.3.0] tracked pubspec.lock: reports needs refresh, nothing committed.
LNK-24 [2.3.0] --dry-run --json: nothing written; plan lists repos, overrides, reasons, push order.
LNK-25 [H1] plan links nothing: non-zero with explanation.
LNK-26 [2.3.0] --via-hub: HUB linked, packages linked inside HUB's pubspec.
LNK-27 [H5] package nested inside package repo gets own block.
LNK-28 each block's note names the real base of its repo.
LNK-29 [2.3.0] MCP link_remote without confirm returns plan only.

11 unlink-remote and pin
UNL-01 [2.3.0] unlink: every repo incl. packages byte-identical to pre-link.
UNL-02 edits outside block after linking: only block removed, edits kept.
UNL-03 edits inside block: warn and refuse unless forced.
UNL-04 [2.3.0] --pin pkg=tag: tag override outside block; tag checked on origin; network failure typed.
UNL-05 --pin unknown package: error.
UNL-06 workspace not linked: unlink no-op exit 0.
UNL-07 pubspec_overrides.yaml regenerated.
UNL-08 [NEW] hub release step: hub pinned to ticket tag; package overrides the tag now covers removed, remaining reported.

12 check-unlinked
CHK-01 [2.3.0] no block: exit 0.
CHK-02 [2.3.0] block: non-zero, files and lines listed.
CHK-03 nested pubspecs scanned; .dart_tool, build, pub cache ignored.
CHK-04 fresh HOME, no registry, no network (CI runner): works.
CHK-05 begin marker without end: non-zero, clear message.

13 verify-remote
VER-01 [2.3.0] resolution without local overrides; worktree byte-identical afterwards, also on failure and SIGINT.
VER-02 refs not pushed: fails, lists missing refs.
VER-03 [2.3.0] F-NET: typed error.
VER-04 analyze option: flutter analyze runs, errors reported.
VER-05 [NEW] package CI simulation: every linked package resolves with only its own pubspec (H1.2).

14 Coordinated push [NEW], optional
PSH-01 --dry-run prints push commands in order.
PSH-02 confirmed: leaf first, stop at first failure, report what was pushed.
PSH-03 never force-push.
PSH-04 repos with nothing to push skipped.

15 complete
CMP-01 [2.3.0] removes worktrees, registry entry, .code-workspace; branches stay.
CMP-02 [2.3.0] --delete-merged-branches: only merged (squash too), -d never -D; kept branches reported with reason.
CMP-03 [2.3.0] dirty/unpushed refused unless selected; report shows what would be lost.
CMP-04 linked workspace with unmerged branch: warn block still on branch.
CMP-05 [2.3.0] legacy entry or missing folder removed via same routine as doctor --fix.
CMP-06 [H4] tie between candidate bases: base_ambiguous: true, every candidate checked.
CMP-07 [NEW] --delete-remote-branches (opt-in, confirmed): merged branches deleted on origin too.

16 prune
PRN-01 [2.3.0] no flags: only shows candidates; nothing removed without --yes.
PRN-02 [2.3.0] --all, --select a,b, --stale-days N work; 0 follows documented rule.
PRN-03 [2.3.0] dirty/unmerged never removed unless selected.
PRN-04 [2.3.0] --include-unregistered classifies live worktree, dead metadata, empty folder.
PRN-05 [H4] orphan worktree with repo not in registry: owner from gitdir, removed with git worktree remove.
PRN-06 [2.3.0] unverifiable work: message says so, explicit selection required.
PRN-07 symlink to $HOME inside workspaces root: never followed, never leaves workspaces root.
PRN-08 [H4] F-SYMLINK: registry path and git path match after resolving symlinks; metadata failure reported per entry.
PRN-09 partial failure: error per entry, non-zero exit, the other entries removed, the failed entry kept with `manual_fix`.

17 doctor
DOC-01 [2.3.0] healthy: exit 0.
DOC-02 [2.3.0] detects broken, missing, orphan, prunable, merged, dirty, stale MCP path, inferred base with severity.
DOC-03 [2.3.0] --fix: only safe actions, shown first, need confirmation or --yes.
DOC-04 [2.3.0] inferred bases marked base_inferred: true.
DOC-05 --json schema stable.

18 Robustness
ROB-01 two concurrent invocations: registry lock makes second wait or fail clearly; never corrupted.
ROB-02 kill during registry write: previous version valid (atomic write).
ROB-03 git missing or older than minimum: clear error.
ROB-04 flutter/dart missing: commands not needing them work.
ROB-05 long Windows paths or CRLF files: every command works.
ROB-06 git output in another language (LANG=es_ES.UTF-8): parsing works.
ROB-07 source repo with failing post-checkout hook: failure reported.
ROB-08 origin asks for credentials: never hangs (GIT_TERMINAL_PROMPT=0), typed auth error.
ROB-09 10 repos: git ops in parallel within documented time bound.
ROB-10 [NEW] package already in another active workspace: create, add-repo, link-remote warn.

19 MCP parity
MCP-01 [2.3.0] mutating tool without confirm=true returns plan, changes nothing.
MCP-02 [2.3.0] every decision point uses elicitation: update_local_base=ask, override conflicts, unpushed branches, no detection source.
MCP-03 each tool returns same JSON as CLI --json.
MCP-04 errors typed, never stack traces.
MCP-05 each tool description and server instructions cover every option of the matching CLI command.

20 End-to-end journeys
E2E-01 single-repo ticket: create, commit, status, complete --delete-merged-branches, prune; no workspaces remain.
E2E-02 multi-repo on F-DIRECT: (1) create root with A and B, edit, pub get resolves to paths; (2) link-remote, push to bare origins in push order; (3) verify-remote passes; (4) package CI simulation: fresh clone of A without pubspec_overrides.yaml resolves; (5) merge A and B, tag; (6) unlink-remote --pin, merge root; (7) check-unlinked 0, complete, prune. INV-01 after every step.
E2E-03 same journey on F-HUB incl. hub tag and pin step (UNL-08).
E2E-04 second machine (fresh HOME) joins pushed ticket (JON-01) and finishes it.
E2E-05 abandoned ticket: unlink-remote without pin, complete, branch deletion.
E2E-06 while linked, add a package (ADD-02), remove another (RMV-01).
E2E-07 offline day: create without sync, link-remote --offline, later verify-remote online.
E2E-08 disaster: source clone deleted mid-ticket; doctor detects, prune cleans, ticket rebuilt from remote (JON-05).
E2E-09 flutree upgraded between create and complete; registry migrates, every command works.

21 Platform matrix and definition of done
Linux, macOS (F-SYMLINK), Windows (backslash paths, CRLF, scoop shim), min supported git and latest, go test -race. Done = every case automated or explicitly manual with reason; zero failures on three platforms; flaky = failure; each case lives in the test named by its ID.

Added by gaps-2-4 (2.4.0 hands-on run, odd/tasks/gaps-2-4.md); coverage in docs/acceptance.md.
JON-07 [NEW] F-CASE, refs differing only by case at the same commit: treated as one branch, local reused, upstream set to the remote's real spelling, case_variants + resolution same_commit reported.
JON-08 [NEW] case variants at different commits: refused, each ref listed with its commit and ahead/behind against the others.
JON-09 [NEW] --branch-for <repo>=<exact ref> picks the ref for one repo; --branch applies to the others; following the refusal hint works.
JON-10 [NEW] branch to reuse checked out in another worktree (inside or outside the registry): error names that worktree; --reuse-worktree for a registered one; never a second checkout.
CFG-13 [NEW] branch_template with {ticket} (verbatim), {name}, {desc} (slugs): create --ticket ABC-123 --desc "refactor taxes" gives feature/ABC-123/refactor-taxes; folder stays lowercase.
CFG-14 [NEW] branch_pattern (regexp) in profile/project config; profile round trip keeps it.
CRT-21..CRT-24 [NEW] template expansion and missing-value errors; branch_pattern refusal in create, --from-existing and add-repo; mixed-case branch kept verbatim through create, link-remote refs and push --dry-run.
STA-09 [NEW] status with an unreachable origin: "origin not checked: <typed reason>", on_origin null, remote_checked false, remote_error; never "branch not on origin"; exit 0; local-refs mode says "based on local refs from <time>, may be stale".
STA-12 [NEW] status prints the hub release order when the root reaches packages through a hub.
LNK-30 [NEW] delivery plan of link-remote includes the hub step when the hub is not a member (five steps, command or manual each).
PSH-05 [NEW] hub as member: push order packages, then hub, then root; push --dry-run shows the release order.
UNL-09 [NEW] unlink-remote --pin-dependency <package>=<ref> round trip: only the ref line changes, bytes outside it identical; diff shown; version: untouched; no tag created.
UNL-10 [NEW] --pin-dependency with a tag missing on origin: refused, nothing written; unreachable origin is a typed network error.
UNL-11 [NEW] --drop-covered removes only covered entries; unprovable coverage reported "unverified".
LNK-34 [NEW] after create, link-remote and unlink-remote every pubspec_overrides.yaml is byte-identical to after create and to a fresh create (F-HUB, F-DIRECT).
ADD-06 / RMV-06 / SYN-05 [NEW] add-repo, remove-repo and sync regenerate overrides through the same function: same bytes as a fresh create of the final selection.
CHK-06 [NEW] dependency-free CI guard (sh, pwsh) and check-unlinked find the same files and lines and give the same pass/fail (nested packages, ignored dirs, begin without end); check-unlinked --print-ci-snippet prints the same snippets.
MCP-06 [NEW] binary upgraded while an MCP server runs: the next tool call carries server_outdated{running, installed, hint}; mcp doctor reports both versions.
PAR-01..PAR-10 [NEW] create, add-repo, remove-repo, link-remote, unlink-remote, sync, push, complete, prune, doctor --fix: each accepts --non-interactive and --yes; --non-interactive without --yes prints the plan and exits 4 (plan_only), text and --json.

Added by gaps-2-5 (2.5.0 hands-on run, odd/tasks/gaps-2-5.md); coverage in docs/acceptance.md.
CRT-25 [NEW] create --dry-run never prompts (stdin closed, text and JSON, no --package-base): detected defaults marked "(detected)"; nothing detectable is exit 2 naming the missing flag.
CRT-26 [NEW] root base without --base-branch: config/profile, origin/HEAD, local default branch; a develop-only repository creates a workspace; a base that does not exist or none detected is refused at plan time listing the branches.
STA-13 [NEW] (STA-06 wording) origin not checked: "not seen on origin (local refs from <time>, may be stale)", never "branch not on origin"; JSON on_origin null, on_origin_local, refs_fetched_at; checked origin keeps the current wording and values.
UNL-12 [NEW] unlink-remote --pin-dependency plan-only: lists only edit ref, coverage, optional drop; never mentions unlinking; exact one-line diff and checked state in text, JSON and MCP needs_user_input.
LNK-35 [NEW] link-remote delivery notes name flutree check-unlinked and the guard from check-unlinked --print-ci-snippet sh|pwsh|github-actions that needs no binary.

Added by gaps-2-5-1 (2.5.1 real run on macOS, odd/tasks/gaps-2-5-1.md); coverage in docs/acceptance.md.
CRT-27 [NEW] ref path case collisions: every directory of the new branch compared case-insensitively with loose, packed, local and remote-tracking refs; exit 2 on core.ignorecase=true naming the refs and the existing spelling (--ticket, --branch), warning on a case-sensitive repository; after create, rev-parse --verify HEAD fails -> rollback, typed error.
CRT-28 [NEW] stray local branch origin/<base>: base recorded as <base>, full refs internally; create and doctor warn, never delete; recorded remotes/origin/<base> or origin/<base> normalized on read; create, sync, status and push --dry-run work.
CRT-29 [NEW] local <base> behind origin/<base> (local refs): plan warns per repository suggesting --sync-with-remote or flutree sync <ws> --ff-only; create.base_source=local|origin (default local), origin starts from refs/remotes/origin/<base> and never moves the source repositories.
STA-14 [NEW] status with an unborn HEAD: "broken: HEAD does not resolve (<ref>)", never clean, no ahead/behind, JSON head_ok false; doctor lists it with what to check.
DOC-06 [NEW] doctor git_refs check (only when it finds something): unborn HEAD [ERR], stray local origin/<x> branch [WARN].
