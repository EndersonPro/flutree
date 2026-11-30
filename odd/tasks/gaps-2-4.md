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
| T1 | S1 | delegated (writer trigger a: parallel units, worktree `gaps24/i1`) | pending | |
| T2 | S2 | delegated (parallel, worktree `gaps24/i2`) | pending | |
| T5 | S5 | delegated (parallel, worktree `gaps24/i5`) | pending | |
| T6 | S6 | delegated (parallel, worktree `gaps24/i6`) | pending | |
| T8 | S8 | delegated (parallel, worktree `gaps24/i8`) | pending | |
| T3 | S3 | wave 2 (touches every command; after wave 1 merges) | pending | |
| T4 | S4 | wave 2 (overlaps create with T1) | pending | |
| T7 | S7 | wave 2 (overlaps overrides with T2) | pending | |
| T9 | S0 | parent: merge waves, catalog cases, full suite on Linux | pending | |

## Log

- L1 (2026-11-30): user request, verbatim in `odd/tasks/gaps-2-4.request.md`.
- L2: wave 1 = T1, T2, T5, T6, T8 in parallel worktrees under `~/Proyectos/flutree-worktrees/`, parent merges into `feat/gaps-2-4`; wave 2 = T3, T4, T7 (shared surfaces with wave 1).
