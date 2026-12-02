# gaps-2-5-1

Objective: close the gaps a real 2.5.1 run on macOS found (K1–K4). Branch: `fix/gaps-2-5-1` (from `main`, v2.5.1).
Delivery strategy: ask-on-risk (no push, PR or release; user decides). Test runner: `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh`.

## Specs

Every spec quotes the user's request verbatim; the full text is L1 (`odd/tasks/gaps-2-5-1.request.md`, verbatim copy).

- S0 — Intro, rules and "## Evidence (2.5.1, real run on macOS, case-insensitive APFS)", verbatim in L1. "do not push or publish."
- S1 — "## K1. Case collisions in ref path components", verbatim in L1.
- S2 — "## K2. `status` with an unborn or broken `HEAD`", verbatim in L1.
- S3 — "## K3. Base branch recorded as `remotes/origin/<base>` ...", verbatim in L1.
- S4 — "## K4. Creating from a stale local base breaks the build without notice", verbatim in L1.

Assumptions (parent decisions, revisable by the user):
- B1 (S1): "case-insensitive repository" = `core.ignorecase=true`, which the tests set on any volume; the post-create rollback is also pinned with a forced unborn HEAD so it runs on case-sensitive Linux CI.
- B2 (S4): config key `create.base_source` is a global key (like `sync.update_local_base`), set with `flutree config set`.
- B3 (S1): the refusal suggests `--ticket <existing>` and `--branch <respelled>`; `--branch-for` only exists with `--from-existing`, so it is not suggested for a plain create.
- B4 (S4): the CLI had no `--sync-with-remote` flag (only the interactive question and MCP `sync_with_remote`); it is added so the suggested fix exists. `plan_create` accepts `sync_with_remote` too.
- B5 (S1): a failed post-create HEAD check rolls back the whole create (every worktree and only the branches this run created), like any other create failure.
- B6 (S4): `create` with `create.base_source=origin` refuses at plan time (exit 2) a repository without `refs/remotes/origin/<base>` in its local refs.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S3 | inline | done (RED: base `remotes/origin/develop`) | 2123478 |
| T2 | S1 | inline | done (RED: plan exit 0; rollback test nil error) | f7638d8 |
| T3 | S2 | inline | done (RED: status text without broken) | 8369ee4 |
| T4 | S4 | inline | done (RED: no warning, key unsupported) | 657b4c2 |
| T5 | S0 | inline: docs, MCP, catalog, MIGRATION | done | see git log |

## Log

- L1 (2026-12-02): user request, verbatim in `odd/tasks/gaps-2-5-1.request.md`.
- L2: K3 root cause reproduced: with `refs/heads/origin/develop`, `git symbolic-ref --short refs/remotes/origin/HEAD` prints `remotes/origin/develop`; `OriginDefaultBranch` only trims `origin/`.
- L3: Evidence. `go vet`, `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh` (exit 0) and `flutree mcp doctor` (handshake OK) green. `TestGapsK1ForcedCollisionNeverLeavesAnUnbornHead` skips on case-sensitive volumes (runs on the macOS CI). Differential check against v2.5.1 (plan, create, status, doctor, sync on a plain fixture): only the additive `head_ok`/`head_ref` fields differ. Engram mirror pending (memory tools unavailable). Not pushed.
