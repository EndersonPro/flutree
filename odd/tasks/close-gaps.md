# close-gaps

Objective: close the remaining gaps of flutree 2.2.0 (G1–G6). Branch: `feat/close-gaps`.
Delivery strategy: ask-on-risk (no push, PR or release; user decides). Test runner: `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh`.

## Specs

Every spec quotes the user's request verbatim (full text in L1).

- S0 — Context and evidence (L1, "Evidence from a real cleanup on 2.2.0"). Work in priority order; each block its own reviewable commit set "with tests, CLI help, MCP tool descriptions and `instructions`, README and CHANGELOG/MIGRATION updates. Do not push, open PRs or publish releases. Additive changes first. Any change to an existing flag, command, JSON field or MCP contract follows the documented deprecation policy (at least one minor version with a warning)."
- S1 — G1. Remote-linked overrides, items 1–9 and their tests, verbatim in L1 under "## G1".
- S2 — G2. Make cleanup complete and consistent, items 1–5, verbatim in L1 under "## G2".
- S3 — G3. Merge detection without a recorded base, verbatim in L1 under "## G3".
- S4 — G4. Shareable team profiles, with zero files in the product repositories, items 1–5, verbatim in L1 under "## G4". Decision (L3): two layers. The origin-keyed, shareable profile is the team layer; the shipped per-path `projects` section stays as the local user override. Precedence: CLI flags > `projects` (user) > matching profile > global config > built-in defaults.
- S5 — G5. MCP configuration repair, items 1–3, verbatim in L1 under "## G5". Evidence: `mcp doctor --fix` (internal/infra/mcpinstall/fix.go PlanFix/ApplyFix) already rewrites versioned/broken entries; missing are `mcp install --repair`, a `doctor --fix` action, per-file diff, backups and `--dry-run`.
- S6 — G6. Documentation and release discipline, items 1–3, verbatim in L1 under "## G6".
- S7 — Acceptance (all blocks) and Out of scope, verbatim in L1.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S1 | delegated writer, isolated worktree (parallel with T2, T3) | done (RED not observed: tests written after code, reported by the writer) | 2640110, e710f30, 3e834ab |
| T2 | S2, S3 | delegated writer, isolated worktree (parallel with T1, T3) | done (RED observed against base copy) | ff26da4, cbf6540 |
| T3 | S5 | delegated writer, isolated worktree (first run died on an API error; relaunched from feat/close-gaps) | done (RED observed, 8 tests) | 0c5e51e, 4652815 |
| T4 | S4 | delegated writer, isolated worktree (context backstop) | done (RED not observed: tests after code, reported by the writer; a precedence mutation made 6 tests fail) | 18515b3, 328bb44, 595d00d, 08230ae |
| T5 | S6, S7 (end-to-end docs, team adoption page, release notes, seam check) | inline, after T1–T4 | pending | |

Route evidence: T1, T2 and T3 are independent units of behavior, each several files and well over 100 lines, launched together (Writer trigger a). They share cmd/flutree/doctor.go, internal/infra/mcp/server.go, README.md and CHANGELOG-adjacent docs, so each runs in its own worktree and the parent merges and resolves seams.

## Log

- L1 (2026-11-28, user, verbatim): see the block below.

```text
# Prompt: close the remaining gaps in flutree 2.2.0

You are working in the flutree repository (Go). Version 2.2.0 already ships trustworthy workspace status (`active` / `missing` / `broken`), `doctor`, `prune`, `complete --delete-merged-branches`, `verify-remote`, SDK side-effect protection, typed network errors and CI on Linux, macOS and Windows. This prompt covers what is still missing or partial. It is written to be project-agnostic: assume any team with one Flutter/Dart application repository (the ROOT) and several separately versioned package repositories, which may reach each other directly or through an aggregator package (a "hub" that re-exports or pins the others).

Work in priority order. Deliver each block as its own reviewable commit set on a feature branch, with tests, CLI help, MCP tool descriptions and `instructions`, README and CHANGELOG/MIGRATION updates. Do not push, open PRs or publish releases. Additive changes first. Any change to an existing flag, command, JSON field or MCP contract follows the documented deprecation policy (at least one minor version with a warning).

## Evidence from a real cleanup on 2.2.0

- `prune --select <all names> --yes` removed 26 of 27 workspaces. It failed on a legacy entry whose folder no longer existed: "Cannot determine worktree container for root completion. (Expected root worktree path in '<container>/root/<repository>'.)". `doctor --fix --yes` then removed that same entry. The two commands disagree on how to handle missing legacy entries.
- To remove everything, every workspace name had to be passed to `--select`. `--stale-days 0` is rejected, and there is no `--all`.
- Five folders under the workspaces root were not in the registry (manual worktrees, a legacy layout, an empty folder). `prune` did not list them. `doctor` reports orphan worktrees only as WARN, and `--fix` never offers to remove them.
- Two orphan package checkouts had their git metadata pruned already. Their branch existed neither locally nor on origin, so no tool could tell whether unpushed commits would be lost. Nothing warned about it.
- `doctor` skipped the merge check for 45 of 48 worktrees because they had no recorded base branch.
- `doctor` reports 6 MCP client configs pointing at deleted `Cellar/<version>` binary paths as ERR. Neither `doctor --fix` nor `mcp install` repairs them.

## G1. Remote-linked overrides (highest value, not implemented)

Problem: while a ticket spans several repositories, developers resolve packages locally through path overrides, but CI resolves the committed `pubspec.yaml`, which still points to the default branch, a tag or the hub. Teams work around this by hand: on the ticket branch they add temporary git overrides in `dependency_overrides` that point every touched package (and the packages that depend on each other) to the ticket branch of the sibling repositories, then remove them before merging.

Implement, as an explicit opt-in that changes the current "pubspec.yaml is never edited" principle (document that change):

1. `flutree link-remote <workspace>` (CLI and MCP tool with confirmation). For every repository in the workspace (root and packages), write into its `pubspec.yaml` `dependency_overrides` a git override for every OTHER workspace package it depends on, directly or transitively (through the hub or through other git/path dependencies): `git: {url: <origin URL of that package's repo>, ref: <that repo's actual workspace branch>, path: <subfolder when the package is not at the repo root>}`.
2. Read the real branch name from each worktree. Never assume the same spelling or case in every repo (one repo can be on `Feature/ABC-1/x` while the others are on `feature/abc-1/x`).
3. Write only inside a marked managed block, for example `# flutree:managed-begin <workspace>` … `# flutree:managed-end`, with a note "Temporary: remove before merging into <base>". Edit YAML surgically: preserve comments, ordering, blank lines and every entry outside the block. If an entry for the same package already exists outside the block, do not duplicate it: report the conflict and ask (take over, keep the manual one, or abort).
4. Keep local precedence. `pubspec_overrides.yaml` replaces the whole `dependency_overrides` section, so regenerate it to carry every committed override (including the new git ones) with the workspace packages swapped to their path versions. A local `pub get` must keep resolving to the worktrees.
5. Before writing, check that each referenced branch exists on origin (`git ls-remote --heads`, typed network error on failure). For unpushed branches, warn and offer to continue or abort. Print the recommended push order: leaf packages first, packages that depend on them next, root last.
6. If a repository tracks `pubspec.lock`, report that it must be refreshed against the remote refs (`verify-remote` can do it). Never commit.
7. `flutree unlink-remote <workspace>` removes exactly the managed blocks and regenerates `pubspec_overrides.yaml`. If nothing else changed, the files end up byte-identical to the pre-link content. `--pin <package>=<ref>` replaces a managed override with a pinned tag/ref outside the block, for the "merge the package, tag it, pin it" step.
8. `status` and `doctor` show whether a workspace is linked. Add `flutree check-unlinked [path]`, which exits non-zero when any `pubspec.yaml` contains a flutree managed block, for pre-push hooks and CI on PRs that target protected branches. Document a copy-paste snippet for a shared CI template and a user-level global hook (`core.hooksPath`); flutree never installs hooks or files inside the product repos.
9. Optional hub support: when packages are reached through an aggregator package, offer `--via-hub`, which links the hub too (override the hub to its ticket branch and link the packages inside the hub's `pubspec.yaml`) instead of overriding every transitive package in the root. Detect the hub from the matching profile (G4) or from the dependency graph.

Tests (e2e with local bare "origin" repos in `mktemp -d`, no network): link/unlink round-trip byte-identical; comments preserved; different branch case per repo; transitive dependency through a hub with `path:` inside a git dependency; package-to-package overrides written in the packages too; local `pub get` still resolves to paths after linking; unpushed branch warning; `check-unlinked` exit codes; conflict with a manual entry.

## G2. Make cleanup complete and consistent

1. `prune --all` selects every registered workspace (still showing what would be lost, still requiring `--yes` or interactive confirmation). Accept `--stale-days 0` as "everything is stale", or document why it is rejected and point to `--all`.
2. `prune` and `complete` handle legacy or missing entries the same way `doctor --fix` does: when the folder is gone, remove the registry entry and the git worktree metadata in the source repos, without requiring the `<container>/root/<repo>` layout. One shared removal routine for all three commands.
3. Unregistered content under the workspaces root: `doctor` and `prune` list folders that are not in the registry, classified as (a) a live git worktree of a known source repo, (b) a checkout with dead git metadata, (c) an empty or non-git folder. `prune --include-unregistered` can remove them under the same safety rules: show uncommitted files, refuse unpushed commits unless selected, stay inside the workspaces root, never follow symlinks. Live worktrees are removed through `git worktree remove` in their owning repo.
4. Unverifiable loss: when a checkout's git metadata is gone and its branch exists neither in the source repo nor on origin, say so explicitly: "cannot verify unpushed work: branch <b> not found locally or on origin". Require explicit selection.
5. `doctor --fix` gains an option to `git worktree prune` the source repos it knows, and to remove orphan registry/metadata pairs. Removing folders stays exclusive to `prune`.

## G3. Merge detection without a recorded base

For registry entries without `base_branch`, infer the base instead of skipping it: the configured default base for that repo, then the upstream's default branch (`origin/HEAD`), then the closest of `develop`, `main`, `master` by merge-base distance. Mark inferred bases as such in text and JSON (`base_inferred: true`). Add `--base <branch>` to `prune` and `doctor` to force it. Also detect squash merges and branches deleted on origin after merge (for example: the branch's tree is contained in the base, or the branch was gone on origin and the PR is merged when a forge CLI is available). That last case is optional and must degrade gracefully.

## G4. Shareable team profiles, with zero files in the product repositories

Hard constraint: flutree must never add, require or read any file committed in the consumer's repositories (no `.flutree.yaml`, no hooks, no README changes there). Keep 2.2.0's behavior of ignoring repo-level config files. Team settings are shared outside the repos.

1. Named profiles in the user config (`~/Documents/worktrees/.flutree_config.json` or the configured location). A profile is keyed by the root repository's normalized origin URL (fallback: package name) and holds: default packages, base branch per repo, hub package name, branch template, `sdk.manager`, `sync.update_local_base`, `copy_root_files`, `link_remote` defaults (G1), `cleanup.stale_days`. `create` and `link-remote` pick the profile automatically when the root's origin matches, and print which profile was applied.
2. Sharing without the repos:
   - `flutree profile export <name> [--out file]` writes a standalone, versioned (`schema: flutree.profile/v1`) YAML/JSON file;
   - `flutree profile import <file|https-url>` validates it, shows a diff against the current profile and asks before applying;
   - the team keeps that file wherever it already shares things (wiki, gist, internal dotfiles or tooling repo), never in the product repos.
3. Optional `FLUTREE_PROFILE_SOURCE` (env var or user config key) pointing to a file or URL, so `flutree profile sync` refreshes the local copy on demand. Never fetch automatically, never execute anything from it, and treat a fetch failure as a typed error without changing the local profile.
4. Precedence: CLI flags > local user overrides > matching profile > built-in defaults. `flutree config show --origin` prints every value with its source (`flag`, `user`, `profile:<name>`, `default`).
5. Everything flutree writes stays git-excluded through `.git/info/exclude` (never `.gitignore`), as today. Add a test that creating, linking and completing a workspace leaves `git status --porcelain` empty in every repo except for G1's explicit, opt-in managed block.

## G5. MCP configuration repair

1. `flutree mcp install --repair` (and a `doctor --fix` action) rewrites every detected MCP client entry for flutree that points to a non-existing or version-pinned path (`Cellar/<version>`, `scoop/apps/flutree/<version>`, and so on) to the stable path on PATH. It shows a diff per file, backs up each file it changes, keeps every other key and server untouched, and supports `--dry-run`.
2. `mcp install` must never write a versioned path. It resolves the stable symlink (Homebrew `bin`, scoop shims, `go install` path).
3. Optional: a Homebrew `post_install` note or `flutree update` hook that runs the repair check after upgrades.

## G6. Documentation and release discipline

1. README "Multi-repo ticket end to end": create, develop with path overrides, `link-remote`, push in order, `verify-remote`, merge packages, tag, `unlink-remote --pin`, merge root, `complete --delete-merged-branches`, `prune`.
2. A short "Adopting flutree in a team" page: sharing a profile (G4), running `check-unlinked` from the team's existing CI templates or a local global git hook (never files in the product repos), cleanup policy, how to pin a flutree version.
3. Slow the release cadence for breaking changes. Batch them into planned majors, keep the deprecation window, and add a "Deprecated" section to every release note.

## Acceptance (all blocks)

- RED test first wherever a deterministic test is possible. Scratch repos, HOME and caches live in `mktemp -d` outside the worktree.
- Every existing command keeps its previous behavior and JSON fields unless a spec here changes it. Add one regression test per touched command.
- Run the full suite on Linux, macOS and Windows in CI.
- Update CLI help, MCP descriptions and instructions, README, CHANGELOG and MIGRATION.

## Out of scope

Publishing, pushing, tap/manifest changes, and changes to any consumer project's repositories.
```

- L2 (2026-11-28, parent): exploration. G5 is partly shipped: `mcp doctor --fix` rewrites versioned/broken entries (internal/infra/mcpinstall/fix.go). CHANGELOG is generated by release-please (CONTRIBUTING.md "Versioning and deprecation": "Do not edit the CHANGELOG by hand"), so CHANGELOG updates come from Conventional Commits; MIGRATION.md is edited by hand. G4 overlaps the shipped per-project config; asked the user. T1–T3 launched as parallel writers in isolated worktrees. Engram mirror pending: Engram tools unavailable in this session.
- L3 (2026-11-28, user, answer to the G4 question): "Two layers (Recommended)".
- L4 (2026-11-28, parent): T1 and T2 merged into feat/close-gaps (conflicts in docs/mcp.md, docs/usage.md, internal/infra/git/git_test.go resolved keeping both sides); `go build`, `go vet`, `go test -count=1 ./...` pass after the merge. T3 fast-forwarded. Writer open points to settle at close: `foreign_git` as a 4th unregistered class (listed, never removed); `mcp install` still writes a versioned path with a warning when no stable path exists (kept: changing it breaks pinned behavior); no Homebrew post_install hook (docs note instead, release config out of scope); take-over entries restore at block position on unlink.
- L5 (2026-11-28, parent): T4 fast-forwarded (30 MCP tools). T5 docs: README "Multi-repo ticket end to end", docs/team-adoption.md, CONTRIBUTING "Release cadence for breaking changes", MIGRATION "Deprecated". Independent verifier (whole document, baseline 03e157f): S2, S3, S4, S6 pass; S1 blocker (take-over round trip not byte-identical with a leading comment); S5 gap (`mcp install --repair` said "Nothing to repair" on an unreadable JSONC config); S7 advisory (doctor now WARNs unregistered folders, expected from G2.3). One correction batch: 418396f (taken-over entries wrapped in place by their own markers; RED observed, 5 cases) and e369fbb (unreadable configs reported with `reason: unreadable`, exit 1, never rewritten; RED observed). Final checks: go vet, go test -count=1 ./..., LC_ALL=C go test -count=1 ./..., ./scripts/e2e.sh all pass on Linux. Pending: CI on macOS and Windows (needs a push, user decision); native review consent asked; Engram mirror pending (tools unavailable).
- L6 (2026-11-28): user granted native review ("Review this change"); START stopped with `lens_context_budget_exceeded` (12,700 lines, no authority created). Next: review smaller candidates (per block) only if the user wants it.
- L7 (2026-11-28): user granted per-block reviews. Final slice (08230ae..HEAD, docs + both fixes) reviewed by 3 lenses and approved, authority burned (lineage review-10f06168538241ec). G1, G2+G3+G5 and G4 slices stopped with `lens_context_budget_exceeded` (3.7k-4.5k lines), no authority created.
