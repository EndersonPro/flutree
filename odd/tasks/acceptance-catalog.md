# acceptance-catalog

Objective: automate the acceptance cases tagged `[2.3.0]` and `[H1]`–`[H5]` that are partial or untested today. Branch: `test/acceptance-catalog` (from `feat/gaps-2-3`).
Delivery strategy: ask-on-risk (no push/PR unless the user asks). Test runner: `go test ./...`, `LC_ALL=C go test ./...`, `./scripts/e2e.sh`.

## Specs

- S1 — Catalog: `odd/tasks/acceptance-catalog.catalog.md` (condensed copy of the user's "flutree acceptance scenarios" catalog, same IDs and Given/When/Then). Only cases tagged `[2.3.0]` or `[H*]` are in scope.
- S2 — Scope (parent mapping, L2): cases mapped PARTIAL, IMPLEMENTED-UNTESTED or "not verified":
  INS-01 (scoop layout), INS-03 (every client: Claude, Codex TOML, Cursor, VS Code, Gemini, OpenCode), CFG-01, CFG-02 (full flag > user > profile > default), DSC-02, CRT-02 (no pubspec_overrides.yaml), CRT-04 (F-HUB create, pub get), CRT-07 (branches from origin/<base>; never rebase/reset/force), CRT-13 (.env and copy_root_files copied, values never in output), STA-05 (stale block), LNK-10, LNK-13 (with --on-unpushed continue writes nothing), LNK-15 (abort writes nothing; keep reported), LNK-17 (CRLF, missing trailing newline, comments, blank lines), LNK-24 (dry-run writes nothing; JSON lists repos, overrides, reasons, push order), UNL-04 (existing pin behavior only), CMP-03 (report shows what would be lost), DOC-04 (base_inferred: true), PRN-08 (symlinked temp root, real git), MCP-01 (table over every mutating tool), MCP-02 (link_remote conflicts, unpushed, no detection source).
- S3 — Out of scope until the user decides (L2 conflicts): CMP-02 squash with -d, CMP-06 for complete, UNL-03, UNL-04 tag check on origin, INS-05, PRN-09 wording; every `[NEW]` and untagged case.
- S4 — Test names carry the catalog ID (e.g. `TestACC_LNK17_...`), per the catalog's definition of done. Existing tests are not renamed; `docs/acceptance.md` maps every catalog ID to its test(s) and status.
- S5 — A test that exposes a divergence from documented 2.3.0/H behavior is a bug: fix it with the test (RED observed). If the expected behavior is ambiguous, do not commit the test; report it.

## Tasks

| ID | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S2 sections 1–8 (INS, CFG, DSC, CRT, STA) | delegated writer, worktree ../flutree-worktrees/acc-setup (parallel with T2) | done (no bugs found; STA-05 stale half not committed) | 205fcda |
| T2 | S2 sections 10–19 (LNK, UNL, CMP, DOC, PRN, MCP) | delegated writer, worktree ../flutree-worktrees/acc-lifecycle (parallel with T1) | done (no bugs found; MCP-02 elicitation half and CMP-03 unpushed/what-would-be-lost not committed) | a9855ad |
| T3 | S4 docs/acceptance.md index + L4 small agent-surface fixes | delegated writer, parent checkout | done (RED observed for both fixes) | 4e1511f, 498b9ff, 242bf62, 3fa7288 |

Route evidence: L2 "Recuerda delegar toda la implementación." (gaps-2-3 L2) still applies. T1 and T2 have disjoint new test files and disjoint product code areas (create/config/mcpinstall vs link-remote/prune/doctor/mcp tools).

## Log

- L1 (2026-11-28, user, verbatim): "Haz push y después revisamos estos criterios de aceptación" + the catalog (condensed in the catalog file). Then, to the proposal "automatizar primero los casos 2.3.0 y H que faltan o están a medias ... Después cerramos las cinco contradicciones y especificamos los [NEW]. ¿Te parece ese orden?": "Si".
- L2 (2026-11-28, parent): two read-only explorers mapped the catalog against feat/gaps-2-3 (a51…, sections 1–10 and 11–21). Scope in S2 is their PARTIAL/UNTESTED/n.v. list for tagged cases. Engram unavailable: mirror pending.
- L3 (2026-11-28, parent): T1 merged (ff). All cases covered except STA-05 stale block: no such feature exists or is documented (catalog vs docs disagree) → user decision. Notes: CFG-02 follows the documented order flag > project > profile > global > default; CRT-07 'local ahead only' untested; `config show` writes an empty `.flutree_config.json` scaffold on a fresh HOME (possible INV-05 note). Spot check: `go test ./integration/ -run TestACC_` ok.
- L4 (2026-11-28, parent): T2 merged. Not committed (catalog vs docs disagree → user decision): MCP-02 link_remote decisions use `decision_required` instead of elicitation (documented at docs/mcp.md:202); CMP-03 `complete` refuses only dirty worktrees and does not list what would be lost (docs say branches are kept). Small divergences found, fixed in T3: doctor JSON items lack `base_source` although docs/usage.md implies it; the MCP no-detection-source error names the CLI flag `--package-overrides` instead of the tool argument `package_overrides`. Spot check after merge: `go test ./integration/ -run TestACC_` ok. Worktrees removed.
- L5 (2026-11-28, parent): T3 done: doctor items carry `base_source`; MCP link_remote errors name tool arguments (`package_overrides`, `on_conflict`, ...); follow-up 3fa7288 adds `base_source` to unregistered prune entries. docs/acceptance.md maps 181 catalog IDs (+5 platform rows): 71 covered, 40 partial, 43 untested, 27 needs decision (covered for pre-existing tests is name-based). Final suite on test/acceptance-catalog: build, vet, `go test ./...`, `LC_ALL=C go test ./...` ok; e2e ok (writer, 91.9s). Next: decisions one at a time, starting with CMP-02.
