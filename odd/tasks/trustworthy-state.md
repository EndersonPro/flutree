Objective: release 2.2.0 — flutree never reports a state it did not check, distinguishes network errors from missing branches, and MCP clients survive binary upgrades.
Branch: `feat/trustworthy-state` (from main @ 2.1.0) · Delivery: one PR per release block; do not push or publish without the user · Runner: `./scripts/e2e.sh` + `go test ./...` (also under `LC_ALL=C`).

## Specs (quoted from the user's prompt, block 1 of the agreed plan)

- S1 — "`list` and `status` validate every worktree (folder exists, `git rev-parse --git-dir` succeeds, the source repo exists, the worktree is registered in the source repo's `git worktree list`). Each worktree and workspace gets a status: `active`, `missing`, `broken` (with a reason such as `source_repo_missing` or `gitdir_missing`) or `completed`. Never report `active` without checking." `status` is a NEW CLI command (today only the MCP tool `workspace_status` exists); MCP `workspace_status` / `list_worktrees` / `flutree://workspace/{name}` report the same statuses. Adding the `broken` value and a `reason` field is additive.
- S2 — "`status` computes ahead/behind against `origin/<base>` when it exists, and also reports how far the local `<base>` is behind `origin/<base>`, with a warning such as \"local develop is 270 commits behind origin/develop; ahead/behind is measured against origin/develop\"."
- S3 — "New `flutree doctor` (CLI and MCP tool, read-only by default): registry vs disk, broken/orphan worktrees in each source repo (`git worktree list --porcelain`, prunable entries), workspaces whose source clone no longer exists, merged branches, dirty worktrees, disk size per workspace, MCP binary path health. Output human text and stable `--json`. `doctor --fix` only performs safe actions (prune registry entries whose folder is gone, `git worktree prune`) after showing them and asking for confirmation." The existing `flutree mcp doctor` stays; `flutree doctor` reuses it for the MCP check.
- S4 — "Network errors are errors. `RemoteBranchExists` and any fetch must distinguish \"branch not found\" from \"fetch failed\" (auth, network, unknown host) and surface the second as a typed error, not as `false`." Evidence: internal/infra/git/git.go:89 `return false, nil // fetch failure = treat as not existing`.
- S5 — "`flutree mcp install` and `doctor` always write and check a stable binary path (`/opt/homebrew/bin/flutree`, `/usr/local/bin/flutree`, or the resolved symlink on PATH), never a `Cellar/<version>` path. `doctor` detects a versioned path in existing MCP client configs and offers to fix it." Evidence: internal/infra/mcpinstall/exec.go:16 resolves symlinks (EvalSymlinks) into Cellar.
- Constraints from the prompt: "Ask before any breaking change to an existing flag, command, JSON field or MCP tool contract. Prefer additive changes plus deprecation warnings." Every touched command gets a regression test; CLI help, MCP descriptions/instructions, README and CHANGELOG updated. No push, PR or release.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S1–S4 | delegated writer A (parallel; app/git/registry/mcp tools/cmd status+doctor) | done | c84ff52 |
| T2 | S5 | delegated writer B (parallel; mcpinstall + cmd mcp_install/mcp_doctor) + follow-up writer (SetCommand) | done | 70f1e5f |

## Log

- L1 (2026-11-27, user): pasted the "make flutree production-ready for a multi-repo Flutter team" prompt (S1–S6), asked for an opinion; parent verified claims (RemoteBranchExists and EvalSymlinks confirmed; no `create --sync-with-remote` flag and no `status` CLI command exist; "registry reports all active" needs reproduction) and proposed release blocks. User: "Empieza directamente".
- L2 Reproduction (writer A, base binary): with source clones deleted, `list`/`list --json`/MCP `list_worktrees` said `missing` while every folder existed, and `workspace_status`/`flutree://workspace/{name}` said `active`; with a package folder deleted, `list` said `active` (git still listed it as prunable). The raw registry always says `active` and is left as a store.
- L3 T2 (70f1e5f): stable path resolution (PATH entry unresolved → unresolved executable → known shims), `mcp doctor` versioned-path warning and `--fix`. Parent found `--fix` replaced the whole entry (lost env/cwd/timeout); follow-up writer added `Client.SetCommand` (only the command changes), RED→GREEN for Cursor, OpenCode v2/legacy, Codex.
- L4 T1 (c84ff52): RED 30 tests on a base copy → GREEN; writer edited outside its surface (cmd/flutree/mcp.go Doctor wiring; tools-list contract tests 15→16; one ahead/behind test now pushes the base). Parent reverted an unrequested JSON change: fetch-failure category went git→precondition; restored `git`/exit 1 and distinguished cases by message. Suite green in both locales, Windows build ok, e2e gate ok.
