# Prompt: gaps found in flutree 2.4.0 (target: next release)

You are working in the flutree repository (Go). Version 2.4.0 closed almost every gap from the 2.3.0 review: link-remote through a hub, package overrides, subfolder packages, `--offline`, `--from-existing`, `sync`, `push`, `remove-repo`, honest cleanup and surgical MCP repair. This prompt covers only what a hands-on run of 2.4.0 on a real multi-repository project found, plus what that team's written conventions need. It is project-agnostic: assume one Flutter/Dart application repository (the ROOT) and several separately versioned package repositories that the root reaches through an aggregator package (a "hub") which is a git dependency, often living in a subfolder of its repository.

Work in priority order. Deliver each block as its own reviewable commit set on a feature branch, with tests, CLI help, MCP tool descriptions and `instructions`, README and CHANGELOG/MIGRATION updates. Do not push, open PRs or publish releases. Keep the hard constraints:

- flutree never adds, requires or reads committed files in the product repositories, except the opt-in `link-remote` managed block;
- flutree never commits, merges, force-pushes, or creates, moves or deletes tags.

Every block names the acceptance-catalog cases (`flutree-acceptance-scenarios.md`) it must turn green. Add the new cases listed here to that catalog.

## Evidence (2.4.0, real run)

- **I1.** In the root repository:
  - The local branch is `feature/ABC-1/x`, with no upstream configured.
  - The remote-tracking branch is `origin/Feature/ABC-1/x`, at the same commit.
  - `create --from-existing --offline --branch feature/ABC-1/x` and `--branch Feature/ABC-1/x` both fail, exit code 1, with: "Branch names differ only by case in '<repo>': Feature/ABC-1/x, feature/ABC-1/x. Hint: flutree will not guess which one is meant. Pass --branch with the exact spelling, or remove the extra branch."
  - Passing the exact spelling, as the hint says, fails the same way.
  - The local branch is also checked out in another worktree outside the registry, which is not mentioned.
- **I2.** The team's written release order is: module PRs first, then the hub PR, then the root PR, then the root pins the hub's tag.
  - When the hub is not a workspace member, `link-remote` and `push` plan only "packages, then root". They do not describe the hub step at all.
  - `unlink-remote --pin` handles overrides only. The root reaches the hub through a regular git dependency (`dependencies:`), so pinning the hub tag stays manual.
- **I3.** Options differ between commands:
  - `link-remote` accepts `--non-interactive`, but `unlink-remote` rejects it (`unknown flag`, exit code 2).
  - Neither command accepts `--yes`.
  - `create` has no `--dry-run`. The plan can only be shown by running `--non-interactive` without `--yes`, which exits 2 with "Final confirmation token required".
- **I4.** The team's branch convention is `feature/<TICKET-UPPERCASE>/<description>`, and the git host rejects other prefixes. flutree's default branch is `feature/<slugified-lowercase-name>`, so every create needs an explicit `--branch`.
- **I5.** With origin unreachable (HTTP 403), `status` printed "Ready to push: 3 unpushed commit(s); branch not on origin: <all three repos>". It never said that origin could not be checked.
- **I6.** After `brew upgrade`, `mcp doctor` reported the handshake as `flutree 2.4.0`. Yet the MCP server already running inside the client still exposed the 2.3.0 tool schemas (no `from_existing` or `offline` on `plan_create`) until the client was restarted. Nothing warned about it.
- **I7.** Before `link-remote`, each package's `pubspec_overrides.yaml` held only its own committed overrides. After `link-remote` and then `unlink-remote`, the package files also contained path overrides to sibling worktrees. Those files are git-excluded and harmless, but the state now depends on whether the workspace was ever linked.
- **I8.** The team's CI already runs a pipeline shared by every repository. Installing flutree on CI runners to run `check-unlinked` is not acceptable for them. They need a guard with no extra dependency.

## I1. `--from-existing` with branches that differ only by case (blocker)

1. When several refs in one repository differ only by case (local, remote-tracking, or both):
   - If they all point to the same commit, treat them as one branch. Reuse the local branch when it exists. Set its upstream to the remote-tracking ref, keeping the remote's real spelling, and report `case_variants: [..]` with `resolution: same_commit`.
   - If they point to different commits, refuse as today, and list each ref with its commit and ahead/behind counts against the others.
2. Make the hint actionable, and test that following it works:
   - `--branch-for <repo>=<exact ref>` (repeatable; also an MCP argument) picks the ref for one repository;
   - `--branch` keeps applying to every other repository.
3. If the branch to reuse is checked out in another worktree, inside or outside the registry, name that worktree. Then refuse, or offer `--reuse-worktree` for a registered one. Never create a second checkout of the same branch.
4. On case-insensitive file systems (macOS, Windows), test refs that collide on disk (`refs/heads/Feature/...` against packed `refs/heads/feature/...`).
5. Catalog: JON-01 to JON-04, CRT-11. New cases: same-commit variants resolve; different-commit variants refuse with details; `--branch-for` works; the "checked out elsewhere" error names the worktree.

## I2. Aggregator (hub) in the delivery and release plan

1. When the root reaches workspace packages through a hub, the delivery section of `link-remote`, `push --dry-run` and `status` prints the full release order, even when the hub is not a member:
   1. merge package PRs;
   2. tag the packages, if the team does so;
   3. update the hub on a ticket branch to the merged or tagged refs, then merge and tag it;
   4. pin the hub tag in the root and remove the root's overrides that the tag now covers;
   5. merge the root.

   Mark each step with the command that does it, or "manual".
2. When the hub is a member (`<repo>:<subpath>`), the push order is: packages, then hub, then root. The hub's own managed block links the packages, as with `--via-hub`.
3. `unlink-remote --pin-dependency <package>=<ref>` (opt-in, root only):
   - edits the `ref` of a regular git dependency in `dependencies:` surgically, the same way `link-remote` edits YAML;
   - shows the diff before writing;
   - checks that the ref exists on origin, with a typed network error;
   - never creates the tag.

   After pinning, it reports which managed overrides the pinned ref now covers, and offers to remove them, or removes them with `--drop-covered`. Coverage means the pinned hub's pubspec at that ref resolves the same package to a ref at or after the ticket's merge. When this cannot be proven, the report says "unverified".
4. Never touch `version:` in any pubspec, and never create or move tags.
5. Catalog: UNL-08, LNK-26, E2E-03. New cases:
   - the delivery plan includes the hub step when the hub is not a member;
   - `--pin-dependency` round trip, with byte-identical YAML outside the edited line;
   - a missing tag on origin is refused;
   - `--drop-covered` removes only the covered entries.

## I3. One consistent set of options for non-interactive use

1. Every command that can ask or write accepts the same two flags: `--non-interactive` (never prompt) and `--yes` (accept the shown plan). This covers `create`, `add-repo`, `remove-repo`, `link-remote`, `unlink-remote`, `sync`, `push`, `complete`, `prune` and `doctor --fix`.
   - Without `--yes` in non-interactive mode, the command prints the plan and exits with one documented code that means "plan only, nothing done". That code is different from the codes for errors and for bad input.
2. `create --dry-run` prints the plan (text, or JSON with `--json`) and exits 0. The current "non-interactive without `--yes`" path keeps working.
3. Keep the old forms working, and list any rename under `### Deprecated` with a warning for one minor version.
4. A table-driven test asserts the flag set and the plan-only exit code for every command above, with `--json` too.
5. Catalog: CRT-01, INV-04, MCP-01, and one new parity case per command.

## I4. Branch names that follow team conventions

1. `branch_template` (flag, profile and project config) supports placeholders that keep case: `{ticket}` (verbatim), `{name}` (slug of the workspace name) and `{desc}` (slug of a description argument). Example: `feature/{ticket}/{desc}`.
   - `create --ticket ABC-123 --desc "refactor taxes"` gives `feature/ABC-123/refactor-taxes`.
   - The workspace folder stays slugified and lowercase.
2. Optional profile key `branch_pattern` (a regular expression). `create`, `--from-existing` and `add-repo` refuse a branch that does not match, showing the pattern. The default is no pattern.
3. The case-sensitive branch name is used in every repository, in `link-remote` refs and in every report. Lowercase is applied only to folders.
4. Tests: template expansion, pattern refusal, and a mixed-case branch through `create`, `link-remote` and `push --dry-run`.

## I5. Honest remote state in `status`

1. When origin cannot be queried, `status` says "origin not checked: <typed reason>" per repository. It never reports "branch not on origin". JSON: `on_origin: null`, `remote_checked: false`, `remote_error: {...}`.
2. If remote-tracking refs are used as a fallback, say so: "based on local refs from <fetch time>, may be stale".
3. `status` never fails because of the network; it degrades.
4. Catalog: STA-06, new case "status with an unreachable origin".

## I6. MCP server and binary version drift

1. On every tool call, the MCP server compares its own version with the version of the binary its client config points to (`<path> --version`, cached for about 60 seconds). If the binary on disk is newer, every tool result carries `server_outdated: {running, installed, hint: "restart the MCP client to load the new tools"}`.
2. `mcp doctor` reports both versions, and flags a running server that is older than the installed binary when it can detect one (for example, through a handshake that returns the running version).
3. Never restart or kill client processes.
4. New catalog case: upgrade the binary while a server is running; the next tool call carries the warning.

## I7. Same package overrides whether or not the workspace was ever linked

1. Decide on one rule and document it. Recommended: a package worktree's `pubspec_overrides.yaml` always carries path overrides to every sibling workspace package in its resolved graph, from `create` on. That way local `pub get` in a package resolves its siblings from the worktrees, linked or not.
2. `create`, `add-repo`, `remove-repo`, `link-remote`, `unlink-remote` and `sync` all regenerate these files through the same function, so they give the same result for the same workspace state.
3. Test: after create, link and unlink, every `pubspec_overrides.yaml` is byte-identical to the one right after create, and also to a fresh create of the same workspace.

## I8. A CI guard with no dependency

1. Document a guard that needs no flutree binary, for shared CI pipelines: fail when any tracked `pubspec.yaml` contains the line `# flutree:managed-begin`. Give ready-to-copy versions for POSIX shell (`git grep -n`) and PowerShell. They must:
   - ignore `.dart_tool/`, `build/` and the pub cache;
   - print every file and line found;
   - exit non-zero when anything is found.
2. `check-unlinked --print-ci-snippet [sh|pwsh|github-actions]` prints the same snippets.
3. A test runs both the snippet and `check-unlinked` on the same fixtures. They must find the same files and lines and give the same pass/fail result, including nested packages and a `begin` marker without its `end`.
4. Make the marker format a documented, versioned contract. Changing it is a breaking change.
5. Catalog: CHK-01 to CHK-05, plus a new parity case.

## Acceptance

- RED test first wherever a deterministic test is possible. Scratch repos, bare "origin" repos, HOME and caches live in `mktemp -d` outside the worktree, with at least one test running on a case-insensitive volume on macOS and on Windows.
- Every existing command keeps its previous behavior and JSON fields unless a spec here changes it. Add one regression test per touched command.
- The full suite runs on Linux, macOS and Windows in CI. Every acceptance-catalog case named above is automated and green.
- Update CLI help, MCP descriptions and instructions, README, CHANGELOG (including `### Deprecated`) and MIGRATION.

## Out of scope

- Publishing, pushing, and tap or manifest changes.
- Any change to a consumer project's repositories, CI or branch rules. The team applies those itself:
  - a line in its agent guide allowing the temporary managed block;
  - the grep guard in its shared pipeline;
  - a shared profile with `branch_template`;
  - a host rule rejecting differently cased prefixes.
