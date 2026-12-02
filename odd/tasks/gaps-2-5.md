# gaps-2-5

Objective: close the gaps a hands-on run of flutree 2.5.0 found (J1–J5). Branch: `fix/gaps-2-5` (from `main` c288163, v2.5.0).
Delivery strategy: ask-on-risk (no push, PR or release; user decides). Test runner: `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh`.

## Specs

Every spec quotes the user's request verbatim; the full text is L1 (`odd/tasks/gaps-2-5.request.md`, verbatim copy).

- S0 — Intro and "## Evidence (2.5.0, real run)" J1–J5, verbatim in L1. "Do not push or publish."
- S1 — "## J1. `--dry-run` never prompts", verbatim in L1.
- S2 — "## J2. Detect the root base branch", verbatim in L1.
- S3 — "## J3. Status wording when origin was not checked", verbatim in L1.
- S4 — "## J4. `--pin-dependency` plan text and diff", verbatim in L1.
- S5 — "## J5. Delivery notes point to the guard that needs no binary", verbatim in L1.

Assumptions (parent decisions, revisable by the user):
- A1 (S2): "the local default branch" = the checked-out branch when it is `main`, `master` or `develop`, else the only one of those that exists locally; otherwise nothing is detected.
- A2 (S1/S2): MCP `plan_create`/`create_workspace` keep requiring `base_branch` and `package_base` (agents must ask, AGENTS.md rule 3); they gain `base_source`.
- A3 (S3): `on_origin` is `null` for every repository with `remote_checked: false` (also when the local refs said true); the local answer is `on_origin_local`. Breaking for JSON readers: documented in docs/MIGRATION.md, authorized by the request.
- A4 (S4): `--json` without `--non-interactive` still applies (unchanged contract); "plan-only mode ... and `--json`" read as the plan-only document in JSON. MCP `unlink_remote` carries the same diff in its confirmation.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S1, S2 | inline | done (RED observed: prompt / `main` default / late `fatal`) | see L3 |
| T2 | S3 | inline | done | see L3 |
| T3 | S4 | inline | done (old plan text had "do not unlink") | see L3 |
| T4 | S5 | inline | done (RED observed via stash) | see L3 |
| T5 | S0 | inline: docs, MCP descriptions, catalog, MIGRATION | done | see L3 |

## Log

- L1 (2026-12-01): user request, verbatim in `odd/tasks/gaps-2-5.request.md`.
- L2: Evidence. New tests: `integration/acceptance_gaps25_create_test.go` (J1, J2), `TestACC_STA06_NotSeenOnOriginWhenOriginWasNotChecked` (J3), `TestACC_UNL09_PinDependencyPlanShowsTheDiffAndNeverUnlinking` + MCP assertion in `TestACC_UNL11_McpPinDependencyAndDropCovered` (J4), delivery assertion in `TestLinkRemotePushOrderCoversPackagesLeafFirst` (J5). Updated tests that pinned the old defaults: `TestBuildDryPlanFailsWhenPackageBaseBranchIsMissing`, `TestRepoPathMissingPackageBaseFailsBeforeAnySideEffect` (now pass the missing base explicitly), STA-06/STA-09 local-mode `on_origin` reads (now `on_origin_local`). `go vet`, `go test ./...` green except `TestReleaseDisciplineOfThisRepository`, which fails only while HEAD sits on tag v2.5.0 with a "Next release (unreleased)" heading (clears once committed).
- L3: committed on `fix/gaps-2-5` (see git log). Not pushed.
