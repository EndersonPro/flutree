# Prompt: gaps found in flutree 2.5.0 (target: next patch release)

You are working in the flutree repository (Go). Version 2.5.0 closed every block of the 2.4.0 review (I1 to I8). A hands-on run on scratch repositories and on a real multi-repository workspace found the small gaps below. Same rules as before: project-agnostic, RED test first, no files in product repositories except the opt-in managed block, and flutree never commits, merges, force-pushes or touches tags. Do not push or publish.

## Evidence (2.5.0, real run)

- **J1.** `create --dry-run` still prompts. `create t --root-repo app --package pkg --dry-run </dev/null` asks "Base branch for package 'pkg' [develop]:" and fails with "[input] Prompt aborted by user." With `--json` it prompts too.
- **J2.** The root base branch defaults to the literal `main` (`--base-branch` default "main"), even when the repository has no `main` and `origin/HEAD` points at `develop`. The plan shows `main`, and the apply fails late with `fatal: invalid reference: main`. Package bases are detected correctly (`[develop]`), so the root and packages behave differently.
- **J3.** `status`, with remote refs from a local fallback, still prints "branch not on origin: <repos>; based on local refs from <time>, may be stale". In JSON it reports `on_origin: false` with `remote_checked: false`.
- **J4.** The `unlink-remote --pin-dependency` plan shows both "remove the flutree managed block from the pubspec.yaml of every repository … and regenerate" and "do not unlink (--pin-dependency)". In plan-only mode it does not show the diff for the dependency line.
- **J5.** The `link-remote` delivery notes still say "Add 'flutree check-unlinked' to the CI of every repository". They do not mention the guard that needs no binary (`check-unlinked --print-ci-snippet`).

## J1. `--dry-run` never prompts

`--dry-run` implies `--non-interactive` for every question.
- When a value is missing, use the detected default and mark it as `(detected)` in the plan.
- If no default can be detected, exit 2 with a typed input error that names the missing flag.
- Test: `--dry-run` with stdin closed, in text and JSON mode, with no `--package-base`.

## J2. Detect the root base branch

When `--base-branch` is not given, the root base resolves the same way as package bases, in this order:
1. config or profile;
2. `origin/HEAD`;
3. the local default branch;
4. otherwise, an input error at plan time that lists the existing branches.

The plan shows where the base came from. A base that does not exist is refused at plan time, never at `git worktree add`. Keep the explicit flag working.

Test: a fixture with only `develop` creates a workspace without passing `--base-branch`.

## J3. Status wording when origin was not checked

- If `remote_checked` is false, the text says "not seen on origin (local refs from <time>, may be stale)". It never says "branch not on origin".
- JSON: `on_origin: null`, plus `on_origin_local: false` with `refs_fetched_at`.
- When origin was really checked, keep the current wording and values.
- Catalog: STA-06.

## J4. `--pin-dependency` plan text and diff

- The plan lists only what will happen: edit the ref, report coverage, and optionally drop the covered overrides.
- Plan-only mode (`--non-interactive` without `--yes`, and `--json`) includes the exact one-line diff and the `checked` state.
- Test: the plan text never mentions unlinking when `--pin-dependency` is given.

## J5. Delivery notes point to the guard that needs no binary

The CI line in the delivery notes mentions both options: `flutree check-unlinked`, or the guard from `flutree check-unlinked --print-ci-snippet sh|pwsh|github-actions`, which needs no binary.

## Not verified in this run

- The Go test suite: Go is not installed on the review machine.
- Online flows (`push`, `verify-remote`, origin checks, `--pin-dependency` coverage against origin): the origin host blocks this network (HTTP 403, needs VPN).
