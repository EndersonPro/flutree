# gaps-2-4

Objective: close the gaps a hands-on run of flutree 2.4.0 found (I1–I8). Branch: `feat/gaps-2-4` (from `feat/new-groups` 0712264).
Delivery strategy: ask-on-risk (no push, PR or release; user decides). Test runner: `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh`.

## Specs

Every spec quotes the user's request verbatim; the full text is L1 (`odd/tasks/gaps-2-4.request.md`, verbatim copy). Read the whole request before working on any spec.

- S0 — Intro, hard constraints, "## Evidence (2.4.0, real run)" I1–I8, "## Acceptance" and "## Out of scope", verbatim in L1. Hard constraints: "flutree never adds, requires or reads committed files in the product repositories, except the opt-in `link-remote` managed block;" "flutree never commits, merges, force-pushes, or creates, moves or deletes tags."
- S1 — "## I1. `--from-existing` with branches that differ only by case (blocker)", items 1–5, verbatim in L1.
- S2 — "## I2. Aggregator (hub) in the delivery and release plan", items 1–5, verbatim in L1.
- S3 — "## I3. One consistent set of options for non-interactive use", items 1–5, verbatim in L1.
- S4 — "## I4. Branch names that follow team conventions", items 1–4, verbatim in L1.
- S5 — "## I5. Honest remote state in `status`", items 1–4, verbatim in L1.
- S6 — "## I6. MCP server and binary version drift", items 1–4, verbatim in L1.
- S7 — "## I7. Same package overrides whether or not the workspace was ever linked", items 1–3, verbatim in L1.
- S8 — "## I8. A CI guard with no dependency", items 1–5, verbatim in L1.

Assumptions (parent decisions, revisable by the user):
- A1 (S3): the "plan only, nothing done" exit code is `4` (0 success, 1 failure, 2 input, 3 sync skipped are taken). JSON envelope `category: "plan_only"`, `code: 4`.
- A2 (S7): the recommended rule is adopted: a package worktree's `pubspec_overrides.yaml` always carries path overrides to every sibling workspace package in its resolved graph, from `create` on.
- A3: the acceptance catalog named "flutree-acceptance-scenarios.md" is `odd/tasks/acceptance-catalog.catalog.md` (case list) with coverage in `docs/acceptance.md`.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S1 | delegated (writer trigger a: parallel, worktree) | done | 23997a3, a6eaa81 (merge 1b in feat/gaps-2-4) |
| T2 | S2 | delegated (parallel, worktree) | done | d917810, bd2bf72 |
| T5 | S5 | delegated (parallel, worktree) | done | 30e317d |
| T6 | S6 | delegated (parallel, worktree) | done | e4bf7d0 |
| T8 | S8 | delegated (parallel, worktree) | done | b9f1f3a |
| T3 | S3 | delegated (wave 2, worktree) | done | f657c14, 83674f1, f273e86 |
| T4 | S4 | delegated (wave 2, worktree) | done | d882477 |
| T7 | S7 | delegated (wave 2, worktree) | done | ea447cc, d750263 |
| T9 | S0 | inline (parent): merges, conflict resolution, catalog, summary, set_config description | done | merge commits + follow-ups on feat/gaps-2-4 |

## Log

- L1 (2026-11-30): user request, verbatim in `odd/tasks/gaps-2-4.request.md`.
- L2: wave 1 = T1, T2, T5, T6, T8 in parallel worktrees under `~/Proyectos/flutree-worktrees/`, parent merges into `feat/gaps-2-4`; wave 2 = T3, T4, T7 (shared surfaces with wave 1).
- L3: wave 1 merged; doc-only conflicts (MIGRATION, acceptance, status help, workspace_status description) resolved by keeping both sides. `go test ./...` exit 0.
- L4: wave 2 merged. Follow-ups: `--yes` added to three new add-repo calls (plan-only exit 4 from T3), `set_config` MCP description updated for `{ticket}`/`{desc}`/`branch_pattern`, Deprecated subsection placed after new entries, acceptance summary recounted (covered 137, partial 32, untested 32, needs decision 4, total 205; it was already stale), new cases added to `acceptance-catalog.catalog.md`.
- L5: verification on merged HEAD (Linux): `go build`, `go vet`, `gofmt -l` clean; `go test ./...` exit 0; `LC_ALL=C go test -count=1 ./...` exit 0; `./scripts/e2e.sh` exit 0. Manual repro of evidence I1 (local `feature/ABC-1/x`, remote `Feature/ABC-1/x`, same commit): resolves with `resolution: same_commit`, upstream `origin/Feature/ABC-1/x`; checked out elsewhere names the worktree. `unlink-remote --non-interactive` exits 4 (plan only); `create --dry-run` exits 0.
- L6: open points for the user: (a) T3 makes `add-repo --non-interactive` and `link-remote --non-interactive` without `--yes` plan-only (exit 4) as S3 requires; previously they applied; `create`/`complete` non-interactive without `--yes` move from exit 2 to 4. (b) pwsh parity and case-insensitive-volume tests only ran on Linux here (pwsh skipped); macOS/Windows CI must confirm. (c) `mcp doctor` cannot see a long-running older server (its handshake starts a fresh process); the per-call `server_outdated` check covers that case. (d) T5/T6/T8 writers report tests written alongside code, no observed RED. (e) CHANGELOG.md untouched (release-please generates it); deprecations live in MIGRATION (none). Engram mirror pending: no memory tools in this session.
- L7: PR #68 opened against main after merging origin/main (2.4.0 release; our MIGRATION entries moved back under "Next release"). Fixes from CI and the Codex review: 6b8bcd7 (integration suite builds on Windows), b9ca867 (`--reuse-worktree` removed: every reuse split the registry; a branch held by another worktree is refused naming its workspace), 8dbc375 (`branch_pattern` checked against the real spelling with `--from-existing`), 9ef2065 (`--pin-dependency` keeps flow-style git mappings; re-parse before writing), f17f66e (MCP-06 swap on Windows), e4404dc + b34956e (case-insensitive repos: plan-time refusal of a local branch colliding by case, hint offers only workable spellings), f6a3cb8 (pattern test clear of origin's `Feature/` folder). All checks green on f6a3cb8 (Linux, macOS, Windows, lint).
