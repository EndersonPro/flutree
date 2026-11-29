# gaps-2-3

Objective: close the gaps found in flutree 2.3.0 (H1–H5). Branch: `feat/gaps-2-3`.
Delivery strategy: ask-on-risk (no push, PR or release; user decides). Test runner: `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh`.

## Specs

Every spec quotes the user's request verbatim (full text in L1).

- S0 — Context, evidence and the hard constraint (L1, intro and "## Evidence"): "flutree never adds, requires or reads committed files in the product repositories, except the opt-in `link-remote` managed block." Each block "its own reviewable commit set on a feature branch, with tests, CLI help, MCP tool descriptions and `instructions`, README and CHANGELOG/MIGRATION updates. Do not push, open PRs or publish releases."
- S1 — H1. `link-remote` must work when the root reaches packages through a hub (blocker), items 1–6, verbatim in L1 under "## H1".
- S2 — H2. Repositories whose package lives in a subfolder, items 1–4, verbatim in L1 under "## H2".
- S3 — H3. Network failures must stop `link-remote`, verbatim in L1 under "## H3".
- S4 — H4. Cleanup gaps, items 1–3, verbatim in L1 under "## H4".
- S5 — H5. Polish, items 1–3, verbatim in L1 under "## H5".
- S6 — Acceptance and Out of scope, verbatim in L1.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S1, S3, S5 item 2 (all `link-remote`) | delegated writer, worktree ../flutree-worktrees/t1-link-remote (parallel with T2, T3) | done (RED observed: 15 e2e tests failed on the old code; unit tests written first) | 5a9266b, c6cee92, 295a3fd, ba253e2 |
| T2 | S4 | delegated writer, worktree ../flutree-worktrees/t2-cleanup (parallel with T1, T3) | done (RED observed for orphan, false report, symlink with strict fake git, ties; ClosestBases adapter test after code) | 3cfef91 (merged) |
| T3 | S5 items 1 and 3 | delegated writer, worktree ../flutree-worktrees/t3-polish (parallel with T1, T2) | done (RED observed for mcpinstall unit tests; release check RED was compile-only; e2e tests written after code) | 2e37985, fadc197 |
| T4 | S2 | delegated writer, worktree ../flutree-worktrees/t4-subpath (after T1) | done (RED observed for 7 e2e tests; unit tests after code) | 46a15f0, ef15d61, 47fd39f (merged) |
| T6 | L7 (deprecate `--force` on repair) | delegated writer, worktree ../flutree-worktrees/t6-force-deprecation (parallel with T4; user asked to delegate all implementation) | done (RED observed: 2 warning tests failed before; 2 regression guards passed before and after) | bca0e70 (merged) |
| T7 | S1 H1.2, S2 H2.3, S4 H4.3, S5 H5.3 (verifier corrections, one batch) | delegated writer, worktree ../flutree-worktrees/t7-corrections | done (RED observed for all five items) | c54590e, 709cf41, 41c8edb, 29862a4, 9f0ffa6 (merged) |
| T9 | S4 H4.2, L12 (prune `failed` + manual fix) | delegated writer, main checkout | done (RED observed for prune unit and e2e; doctor unit test after code) | 965a643 |
| T5 | S6 seam check (full suite, e2e, docs consistency) + independent verifier (Risk items 1, 3, 5) | inline seam check; delegated verifier | done | | |

Route evidence: the user asked to delegate all implementation (L2). T1, T2 and T3 are independent units of behavior, each several files and well over 100 lines, launched together (Writer trigger a). They share README.md, docs/MIGRATION.md and `internal/infra/mcp/instructions.go`, so each runs in its own worktree under `../flutree-worktrees/` and the parent merges and resolves seams. T4 touches link-remote member handling, so it waits for T1.

## Log

- L1 (2026-11-28, user, verbatim): see the block below.

```text
# Prompt: gaps found in flutree 2.3.0 (target: next release)

You are working in the flutree repository (Go). Version 2.3.0 shipped `link-remote` / `unlink-remote` / `check-unlinked`, team profiles outside the product repos, `prune --all`, unregistered-folder classification, inferred bases and `mcp install --repair`. This prompt covers only what a review of 2.3.0 and a real end-to-end run found. It is project-agnostic: assume one Flutter/Dart application repository (the ROOT) and several separately versioned package repositories, which the root may reach directly or through an aggregator package (a "hub") that is itself a git dependency, often living in a subfolder of its repository.

Work in priority order. Deliver each block as its own reviewable commit set on a feature branch, with tests, CLI help, MCP tool descriptions and `instructions`, README and CHANGELOG/MIGRATION updates. Do not push, open PRs or publish releases. Keep the hard constraint from 2.3.0: flutree never adds, requires or reads committed files in the product repositories, except the opt-in `link-remote` managed block.

## Evidence

- Real workspace: root app + 2 package repos. The root depends on the packages only through a hub (`git` dependency with `path: <subfolder>`), and the hub is not a workspace member. `link-remote --dry-run --json` returned `repos: []`, `overrides: []`, a push order with only the root, and exit code 0.
- `add-repo` and `create` rejected the hub repository: "A repository is considered Flutter when it has pubspec.yaml at repo root." Its package lives in `<repo>/<subfolder>/pubspec.yaml`.
- The machine had no access to the git host (HTTP 403 from an IP allow list). `verify-remote` reported the failure clearly. `link-remote` gave no sign that it could not check anything.
- With an empty registry, `doctor` lists 3 live worktrees left under the workspaces root as `orphan, foreign_git; flutree never removes it`. `prune --include-unregistered` cannot remove them either, because "known" source repos are taken only from the registry.
- In a scratch run, `prune --yes` reported "registry entry and git metadata removed" for a legacy entry, but `git worktree list` still showed it as `prunable`. The registry path (`/tmp/...`) did not match the path git stores (`/private/tmp/...`), and the removal result was ignored.
- Base inference picked `develop` over `main` on equal distance, so a squash merge into `main` was not detected without `--base`.
- `mcp install --repair` keeps every key but reorders and reindents the JSON files it rewrites.
- After `--on-conflict take-over`, two `managed-begin` blocks could end up in one file. Nested packages inside a package repo did not get their own block.
- The v2.3.0 release notes have no `### Deprecated` section, and `docs/MIGRATION.md` still says "Next release (unreleased)".

## H1. `link-remote` must work when the root reaches packages through a hub (blocker)

1. Root rule. The hub does not need to be linked: `dependency_overrides` in the root apply to the whole graph, so a direct override in the root wins over whatever the hub pins. By default, the ROOT gets a git override for EVERY workspace package, because a package is in the workspace precisely because the root consumes it. Add `--root-only-graph` (or a profile setting) to fall back to the strict graph rule for teams that want it.
2. Package rule (the root override does NOT cover package CI). Pub only applies the `dependency_overrides` of the package being resolved and ignores the ones declared by its dependencies. The root's overrides make the app build, but each package repository's own CI resolves only that package's `pubspec.yaml`. When package A needs a change in sibling B from the same ticket, A needs its own git override to B's ticket branch, even if A reaches B only through the hub. This is the same blind spot as the root: packages usually depend on the hub too, so a rule based only on direct declarations misses them. A package gets an override for every sibling workspace package that is in its resolved graph. Detect that graph in this order:
   1. the package's `pubspec.lock` (tracked, or the local one left by `pub get` in the worktree), whose `packages` section lists transitive dependencies;
   2. the hub's `pubspec.yaml` from the pub cache at the locked `resolved-ref`, or from a local clone with the same origin URL;
   3. if neither is available, stop and ask (or follow `--package-overrides`), and never assume "no dependency".
3. `--package-overrides graph|all|none` (also a profile setting). `graph` is the default and uses the detection above. `all` gives every package an override for every sibling; it is safe because an override for a package outside the graph has no effect, but it adds lines. `none` links only the root, for teams whose package CI does not need sibling changes. Report per package which siblings were linked and why (`direct`, `lockfile`, `hub`, `all`), in text and JSON.
4. Package CI and delivery consequences. Print them with the plan and document them in the README end-to-end guide:
   - a package's CI only passes once the sibling branches it points to are pushed, so the push order covers packages too (leaf first);
   - mutual dependencies between two packages are reported as a cycle; both must be pushed before either CI can pass;
   - every package with a managed block must run `unlink-remote` (or `--pin` to the released tag) before merging into its base, not only the root;
   - the `check-unlinked` snippet is meant for every repository's CI, packages included.
5. No silent empty plans. When the workspace has packages and nothing would be linked, exit non-zero with an explanation (for example "the root does not declare <pkg>; it is probably reached through <dep>; the root rule was disabled").
6. Tests. Topology: root → hub (git dependency with `path:`, not a member) → packages A and B, where A also reaches B only through the hub. Check that:
   - the root gets one override per workspace package;
   - A gets an override for B detected from its lockfile, and separately from the hub's cached pubspec when there is no lockfile;
   - with neither source, the plan stops instead of skipping A;
   - `--package-overrides all|none` behave as specified, and a cycle between A and B is reported;
   - the push order lists B before A before the root;
   - the round trip stays byte-identical in every repository;
   - the exit code is non-zero for an empty plan.

## H2. Repositories whose package lives in a subfolder

1. `create` and `add-repo` accept `--repo <repo>:<subpath>`, and also detect packages one level below the repo root when there is no root `pubspec.yaml`, listing them for selection.
2. The worktree is created for the whole repository. Each selected sub-package is a member with its own name, and its git overrides carry `path: <subpath>`.
3. `pubspec_overrides.yaml` generation and `link-remote` handle several members from the same repository: one branch, one push, several packages.
4. Tests: a hub repository with `pkg_a/` and `pkg_b/`, used by the root and linked with `path:`.

## H3. Network failures must stop `link-remote`

When `git ls-remote` fails (authentication, HTTP 403, DNS, timeout), `link-remote` reports "could not check branches on origin: <typed reason>" and stops before planning, as `verify-remote` already does. `--on-unpushed continue` must not hide a network failure. Add `--offline` to plan without the remote check, with a clear warning in text and JSON (`remote_checked: false`).

## H4. Cleanup gaps

1. Orphan worktrees under the workspaces root. When a folder is a live worktree whose `.git` file points to a repository flutree does not know from the registry, resolve the owning repository from the `gitdir` path in that file. Offer removal through `git worktree remove` in that repository, with the usual safety rules (show uncommitted files, refuse unpushed commits unless selected). Keep `foreign_git` only for checkouts whose owner really cannot be resolved.
2. Honest removal results. Compare paths after resolving symlinks (`filepath.EvalSymlinks` on both sides). Never report "git metadata removed" when `RemoveMetadata` failed: propagate the error per entry and show it in text and JSON.
3. Base inference on ties. When several candidate bases are at the same distance, check each one for merged or squash-merged state, report every candidate, and mark the result `base_ambiguous: true` instead of picking one silently.

## H5. Polish

1. `mcp install --repair` edits only the flutree entry and keeps the original key order and indentation of the file (surgical JSON/TOML edit, as `link-remote` already does for YAML).
2. `--on-conflict take-over` merges into a single managed block per file. Nested packages inside a package repository get their own managed block in their own `pubspec.yaml`.
3. Release discipline: every release note has a `### Deprecated` section (even "None"), and `docs/MIGRATION.md` moves "Next release" content under the released version at release time. Add a release check that fails if MIGRATION still says "unreleased" for a tagged version.

## Acceptance

- RED test first wherever a deterministic test is possible. Scratch repos, bare "origin" repos, HOME and caches live in `mktemp -d` outside the worktree. Include a test whose temp path goes through a symlink (as `/tmp` does on macOS).
- Every existing command keeps its previous behavior and JSON fields unless a spec here changes it. Add one regression test per touched command.
- The full suite runs on Linux, macOS and Windows in CI.
- Update CLI help, MCP descriptions and instructions, README, CHANGELOG and MIGRATION.

## Out of scope

Publishing, pushing, tap/manifest changes, and changes to any consumer project's repositories.
```

- L2 (2026-11-28, user, verbatim): "Recuerda delegar toda la implementación."
- L3 (2026-11-28, parent): repo `VERSION` reads 2.2.0 and the last tag is v2.2.0; the "2.3.0" features are merged on main (PR #64) but not yet released. MIGRATION keeps "Next release (unreleased)" until release-please cuts the tag; H5.3's check targets tagged versions only. CHANGELOG.md is generated by release-please from commits, so writers do not hand-edit it; MIGRATION carries the hand-written notes. Engram tools are unavailable in this session: mirror `odd/gaps-2-3/tasks` pending.
- L4 (2026-11-28, parent): T3 returned. Repair now patches only the `command` value in place (JSON/JSONC/TOML); comment-bearing configs are no longer refused without `--force`, `--force` is accepted and has no effect on repair. Accepted two edits outside the declared surface: `integration/mcp_stable_path_e2e_test.go` (asserted the old refusal) and `docs/usage.md` (describes `--repair`). Open product question for the user: deprecate `--force` on `--repair`/`--fix`? Left as is. Risk: item 5 (release workflows gain a step) and item 1 (rewrites users' MCP config files); independent verifier runs at feature end. Spot check: `go test ./internal/infra/mcpinstall/` ok. Merged fast-forward into feat/gaps-2-3.
- L5 (2026-11-28, parent): T2 returned as one commit (~580 lines; doc, domain and MCP files shared by the three items). Orphans keep `kind: live_worktree` with additive `owner_from_gitdir: true`; removals report `git_metadata[{name,path,status,message}]`; ties report `base_ambiguous`/`base_candidates` and a merge into only some tied bases is never removed by `--yes`. Caveat: the real-git symlink e2e passes on Linux even without the fix; RED came from a strict fake git. Open product question: when metadata removal fails, prune still reports `removed` for the registry entry (writer's choice) vs `failed` and keep the entry for retry. Merged into feat/gaps-2-3, resolved one docs/mcp.md conflict with T3 (kept both changes). Spot check after merge: build ok, unit tests ok, integration Prune|Doctor|MCPInstall|Release|ToolsList ok. Risk: item 1 (removes worktree metadata and registry entries); covered by the feature-end verifier.
- L6 (2026-11-28, parent): T1 returned and merged into feat/gaps-2-3 without conflicts. Writer notes accepted: the origin check runs after the local graph read but before any conflict/unpushed prompt or write (no plan is printed or written on failure); an unrelated git dependency with no lockfile or readable hub stops `graph` mode, with `--package-overrides all|none` as the way out (per H1.2.3 "never assume no dependency"); new text sections are rendered in cmd/flutree/link_remote.go because internal/ui was outside the surface. After merge: `go build`, `go vet`, `go test ./...`, `LC_ALL=C go test ./...` and `./scripts/e2e.sh` (integration 75.8s) all pass on the parent checkout. Risk: item 3 (changes link-remote's default root rule, a behavior others consume; requested and documented in MIGRATION).
- L7 (2026-11-28, user, verbatim): "Sí y si" — answering (1) "¿marcamos `--force` como deprecated en `--repair`/`--fix`?" and (2) "¿`prune` debe informar `removed` como ahora, o `failed` y conservar la entrada del registro?". (1) is yes → T6. (2) is a two-way choice and "sí" maps to neither option; asked the user to pick one.
- L8 (2026-11-28, parent): T6 merged. `mcp doctor --force` uses MarkDeprecated; `mcp install --repair --force` warns on stderr; `mcp install --force` alone unchanged; internal `force` plumbing removed. Spot check after merge: integration MCPDoctor|MCPInstall|Release|StablePath ok.
- L9 (2026-11-28, parent): T4 merged without conflicts. Registry gains optional `subpaths` (omitempty; old records load). Writer decisions: `create --repo` added as alias of `--package`; a root with a subpath is rejected; link-remote skips same-repo siblings (shared branch) — gap: a package that declares its same-repo sibling by git URL gets no override; `list` `package_count` still counts repositories; `--package-base hub:pkg_a=main` maps to `hub=main`. Seam check on feat/gaps-2-3 after merging T1–T4, T6: `go build`, `go vet`, `go test ./...`, `LC_ALL=C go test ./...` all ok; `./scripts/e2e.sh` ok (79.0s). Branch diff vs 08ecdd5: 78 files, +6422/−409.
- L10 (2026-11-28, parent): independent verifier (read-only, HEAD a1a9a78 vs 08ecdd5): no blockers; all S#/H items pass except H1.2 and H2.3 partial (same-repo sibling declared by git URL gets no override; pkg_a CI would resolve pkg_b from main) and H5.3 partial (release check runs only after release-please tags, so a missing `### Deprecated` or leftover "unreleased" fails goreleaser after the tag exists). Non-blocking: `--package-overrides all` overrides the root app in packages and reports a false cycle; `unmerged_commits` becomes -1 on `base_ambiguous` (unrequested JSON value change); `list` package_count 0 for hub workspaces. Differential check: list, status, prune --dry-run, verify-remote, check-unlinked, unlink-remote, config show, version identical; link-remote only adds JSON keys. One correction batch → T7. Scratch /tmp/tmp.YYv3AdaZX5 removed by parent.
- L11 (2026-11-28, parent): T7 merged: same-repo git-URL siblings get a ticket-branch override; `all` never links the root app and reports no false cycle; ambiguous bases keep the real `unmerged_commits` (safety via `base_ambiguous`; `unregistered.go` updated outside surface, accepted, it consumed the sentinel); release check also runs in the release-please PR via a pending VERSION; `list` counts package repos from the whole registry plus additive `member_count`. Follow-up writer added `fetch-depth: 0` to the tests, tests-macos and tests-windows checkouts (9f0ffa6) so PR CI sees tags; in a clone with no `v*` tags the pending check still passes silently. Final seam check on feat/gaps-2-3: build, vet, `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh` (80.2s) all ok. Recheck of the verifier's partial items is the T7 RED tests, now green in the suite. Windows/macOS runs happen only in CI (not pushed). Pending: user decision on prune `removed` vs `failed` when metadata removal fails. Worktrees removed; branches gaps/* kept.
- L12 (2026-11-28, user, verbatim): "failed y una solución manual" — when git metadata removal fails, prune reports `failed`, keeps the registry entry for retry, and gives the manual fix. → T9.
- L13 (2026-11-28, parent): T9 committed (965a643). prune keeps the entry (and its root entry) on metadata failure, status `failed`, exit 1, `manual_fix`: `git -C <repo> worktree remove --force --force <path>`, `git -C <repo> worktree prune`, `flutree prune --yes` (verified with real git 2.56.1 on a locked worktree, plus a HOME path with a space). doctor --fix: failed metadata fix carries `manual_fix` and skips the paired registry removal. complete unchanged (best-effort). Accepted `internal/domain/types.go` (additive `manual_fix` on DoctorFixResult) outside the surface. Writer ran the full five-command verification green; parent spot check: integration Prune|Doctor ok. Feature complete on feat/gaps-2-3; push/PR is the user's decision.
