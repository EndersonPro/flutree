# Prompt: gaps found in flutree 2.5.1 (target: next patch release)

You are working in the flutree repository (Go). Same rules as the earlier prompts:
- project-agnostic;
- RED test first;
- no files in product repositories except the opt-in managed block;
- flutree never commits, merges, force-pushes or touches tags;
- do not push or publish.

## Evidence (2.5.1, real run on macOS, case-insensitive APFS)

- **K1.** The root repository already had the packed branches `feature/pow-0001/test` and `feature/pow-0001/test-01`, both lowercase.
  - `create --ticket POW-0001 --desc "demo multipaquete" --branch-template "feature/{ticket}/{desc}"` planned and created `feature/POW-0001/demo-multipaquete` with no warning.
  - In that repository, the ref ended up as `refs/heads/feature/pow-0001/demo-multipaquete` (lowercase directory) in `packed-refs`, while the worktree `HEAD` points to `refs/heads/feature/POW-0001/demo-multipaquete`.
  - Packed-ref lookup is case-sensitive, so `HEAD` is unborn. `git status` shows all 1073 tracked files as staged additions (`A`), and `git worktree list` shows `000000000`.
  - The 2.5.0 plan-time check ("refuse a branch spelling that collides by case") compares only full branch names. It misses a collision in a directory component of the ref path (`feature/pow-0001/` against `feature/POW-0001/`).
- **K2.** `status` reported that root as `clean` with `+0/-80 vs origin/develop`, although its `HEAD` does not resolve.

## K1. Case collisions in ref path components

1. At plan time, for every repository, compare each directory component of the new branch's ref path case-insensitively with the existing refs (loose, packed, local and remote-tracking).
   - Example: `feature/POW-0001/x` collides with any existing `feature/pow-0001/*`.
   - On a case-insensitive repository (`core.ignorecase=true`), refuse with exit 2. Name the colliding refs, and suggest the existing spelling of the component (for example `--ticket pow-0001`, or `--branch-for <repo>=feature/pow-0001/x`).
   - On a case-sensitive repository, only warn.
2. After creating each worktree, run `git -C <worktree> rev-parse --verify HEAD`. If it fails, roll back that repository: remove the worktree and delete only the ref flutree just created. Then report a typed error. Never leave an unborn `HEAD` behind.
3. Tests, on a case-insensitive volume:
   - an existing packed `feature/abc-1/old` plus a new `feature/ABC-1/new` is refused at plan time;
   - the same with a loose ref;
   - the post-create check catches a forced collision and rolls back.

## K2. `status` with an unborn or broken `HEAD`

When `rev-parse --verify HEAD` fails in a worktree:
- the state is `broken: HEAD does not resolve (<ref>)`, never `clean`;
- ahead and behind are not computed;
- JSON reports `head_ok: false`;
- `doctor` lists it and suggests what to check.

Catalog: STA-*, plus a new case "status with an unborn HEAD".

## K3. Base branch recorded as `remotes/origin/<base>` when a local branch is literally named `origin/<base>`

Evidence:
- One package repository has a stray local branch `refs/heads/origin/develop`, which makes `origin/develop` ambiguous.
- `create` recorded its base as `remotes/origin/develop` and reported it as "from origin/HEAD".
- `sync` then looked for `origin/remotes/origin/develop` and skipped the package with exit 3: "origin has no branch 'remotes/origin/develop'".

What to do:
1. Resolve and record the base as a branch name (`develop`). Always use full ref names internally (`refs/remotes/origin/<base>`, `refs/heads/<base>`), never short names that can be ambiguous.
2. `create` and `doctor` warn about a local branch named `origin/*`, because it makes refs ambiguous. They never delete it.
3. When reading an existing registry record, normalize a recorded base that starts with `remotes/origin/` or `origin/`.
4. Test: a fixture with `refs/heads/origin/develop` goes through create, sync, status and push --dry-run.

## K4. Creating from a stale local base breaks the build without notice

Evidence:
- Without `--sync-with-remote`, each worktree started from the local `develop`, which was 80, 75 and 8 commits behind `origin/develop` in the root, AuditActionLog and Sales.
- The root (local develop) and one package (AuditActionLog, local develop) came from different points in time.
- The root code then referenced a getter that only exists in the package's newer commits, and `flutter run` failed to compile.
- `flutree sync --ff-only` fixed it.

What to do:
1. When the local `<base>` is behind `origin/<base>` (from local refs, no fetch), `create` warns in the plan for every affected repository. The warning suggests `--sync-with-remote`, or `flutree sync <ws> --ff-only` right after creating.
2. Optional config key `create.base_source = local|origin` (default `local`, so nothing changes). With `origin`, each worktree starts from `refs/remotes/origin/<base>` and the source repositories are never moved.
