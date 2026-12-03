# Adopting flutree in a team

flutree adds nothing to your product repositories: no config file, no hooks and no README changes. Everything a team shares lives outside them. This page covers the four things a team usually agrees on.

## 1. Share a profile

A team profile holds the defaults for one application (default packages, base branches, the hub package, the branch template, `sdk.manager`, `sync.update_local_base`, `copy_root_files`, `link-remote` defaults and `cleanup.stale_days`). flutree applies it automatically when the root repository's origin matches, and prints which profile it used.

One person writes the profile and exports it:

```bash
flutree profile export acme --out acme.flutree-profile.yaml
```

Keep that file where the team already shares things: a wiki page, a gist, or an internal dotfiles or tooling repository. Never put it in the product repositories; flutree ignores it there anyway.

Everyone else imports it once. flutree validates the file, shows a diff against their current profile and asks before applying:

```bash
flutree profile import https://example.com/acme.flutree-profile.yaml
```

To refresh it later on demand, point flutree at the source once and sync when the team announces a change. flutree never fetches on its own:

```bash
flutree config set profile.source https://example.com/acme.flutree-profile.yaml
flutree profile sync
```

A profile's `packages` and `package_base` also work for a repository whose packages live in subfolders: list its packages as `<repo>:<subpath>` (`hub:pkg_a`) and give the repository one base (`package_base.hub`).

Personal settings still win over the profile: `flutree config set --project <root> <key> <value>` overrides it for one root repository on your machine. `flutree config show --project <root> --origin` prints every value with the layer it came from. See [profile](../README.md#profile) for the file format.

Keep the team's branch template even if legacy tracking refs use a different case. For example, `origin/Feature/old/x` does not block a new `feature/new/y` branch. On case-insensitive volumes, only an existing local spelling under the same parent can require changing the new branch name.

## 2. Keep temporary links out of protected branches

`flutree link-remote` writes temporary git overrides into `pubspec.yaml` so CI can build a ticket that spans several repositories. Those blocks must not reach `main` or `develop`. `flutree check-unlinked` exits non-zero when any `pubspec.yaml` still holds one. The root gets a block, and so does every package repository that needs sibling branches for its own CI (and a package nested inside a repository gets its own), so put `check-unlinked` in the CI of every repository, packages included, and have each of them run `flutree unlink-remote` (or `--pin <package>=<tag>`, which checks that the tag exists on the package's origin) before merging into its base. `unlink-remote` refuses to drop a block somebody edited by hand (it lists the changed lines and changes nothing) unless `--force` is given; `status` and `doctor` flag overrides whose `ref` no longer matches the repository branch, so re-run `link-remote` then. A repository whose packages live in subfolders is one repository for all of this: one branch and one push, a block in each member that needs one, and `check-unlinked` / `unlink-remote` cover every member. A package's CI only passes once the sibling branches it points to are pushed; `link-remote` prints the push order (leaf packages first) and reports cycles. The team profile can fix `link_remote.package_overrides` (`graph`, `all` or `none`) and `link_remote.root_only_graph` for everyone.

Run it from the CI templates the team already shares, on pull requests that target a protected branch, or from a user-level global git hook on each developer's machine. Both snippets are in [docs/usage.md](usage.md#check-unlinked). Neither adds a file to the product repositories.

## 3. Agree on a cleanup policy

Worktrees pile up. A simple policy:

- Close each workspace when its ticket merges: `flutree complete <name> --yes --delete-merged-branches`.
- Once a week, look at what is left: `flutree prune --dry-run`, then `flutree prune --yes` removes the safe candidates (merged and clean, broken or missing). Anything dirty or with unpushed work needs `--select`.
- Set the age after which a workspace counts as stale in the profile (`cleanup.stale_days`) or per machine (`flutree config set cleanup.stale_days 30`).
- `flutree doctor` reports registry problems, unregistered folders and broken MCP client entries; `flutree doctor --fix` repairs the safe ones.

## 4. Pin a flutree version

Use the same flutree version across the team when a release changes behavior you rely on:

- Homebrew: `brew pin flutree` after installing the agreed version; `brew unpin flutree` to upgrade again.
- Scoop: `scoop hold flutree`; `scoop unhold flutree` to upgrade again.
- Release archives: download a fixed `v<version>` archive from the releases page and verify it against `checksums.txt` (see the README's installation section).

Read [MIGRATION.md](MIGRATION.md) before moving to a new minor or major version. Every release note lists what is deprecated, and deprecated flags keep working for at least one minor version.
