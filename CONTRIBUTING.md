# Contributing to flutree

Thank you for your interest in contributing to `flutree`! All contributions are welcome. Please read the following guidelines to get started.

## Table of Contents
- [Development Setup](#development-setup)
- [Project Structure](#project-structure)
- [Testing](#testing)
- [Pull Requests](#pull-requests)
- [Versioning and deprecation](#versioning-and-deprecation)
- [Style Guides](#style-guides)
- [Community](#community)

## Development Setup

### Prerequisites
- Go `>=1.25` (see `go.mod`)
- Git available in `PATH`
- Access to a Flutter project for testing (optional)

### Getting Started
1. Fork the repository
2. Clone your fork: `git clone https://github.com/YOUR_USERNAME/flutree.git`
3. Navigate to the project directory: `cd flutree`
4. Install dependencies: `go mod download`
5. Build the project: `go build -o flutree ./cmd/flutree`
6. Enable the versioned Git hooks: `git config core.hooksPath .githooks`

## Project Structure

```
cmd/flutree/          # CLI entry point
internal/
  app/               # Application services and business logic
  domain/            # Domain models and interfaces
  infra/             # Infrastructure implementations (git, registry, etc.)
  runtime/           # Runtime utilities
  ui/                # User interface components (using Bubble Tea)
docs/                # Documentation
integration/         # End-to-end CLI tests (build and run the real binary)
scripts/             # Build and release scripts
```

## Testing

### Running Tests
```bash
# End-to-end CLI suite (the pre-push gate)
./scripts/e2e.sh

# Everything, including the remaining unit tests
go test ./...
```

### Pre-push hook
`.githooks/pre-push` runs `scripts/e2e.sh` on every `git push` and aborts the push when it fails.
Enable it once per clone with `git config core.hooksPath .githooks`. Skip it only in an emergency with `git push --no-verify`.

### Writing Tests
- **End-to-end first.** New behavior is covered by tests in `integration/` that build the `flutree` binary and run it the way a user does, asserting stdout, stderr, exit code and the files or Git state it leaves behind.
- Write a unit test only when an end-to-end test cannot reach the behavior (for example, a race, a rare error branch, or a pure parsing helper).
- Use the helpers in `integration/e2e_helpers_test.go`: `runE2E` (separate stdout/stderr), `createWorkspace` (real `flutree create`), and `newFakeToolchain` (stub `flutter`/`dart` that record each call).
- **Acceptance catalog.** Tests that cover a case of the acceptance catalog are named `TestACC_<ID>_<Behavior>` (for example `TestACC_LNK17_...`) and live in `integration/acceptance_*_test.go`; run them with `go test ./integration -run TestACC_`. Update the ID's row in [docs/acceptance.md](docs/acceptance.md) in the same change.
- Keep every test hermetic: point `HOME` at `t.TempDir()` and never touch real repositories or user config.

### Operating systems
CI runs `go test ./...` on Linux (`tests`, the required check), macOS (`tests-macos`) and Windows (`tests-windows`); none of them is allowed to fail (add `tests-macos` and `tests-windows` to the required checks in branch protection to make them block merging).
- Integration files that use `sh` fake scripts, a PTY or symlinks start with `//go:build !windows` and a one-line comment saying why. Prefer portable helpers (`portable_helpers_test.go`) for new tests that only need git and the CLI.
- Build paths with `filepath`, use `os.PathListSeparator` for `PATH`, and resolve temp paths with `realPath` before comparing them (macOS temp dirs are symlinks).
- A test that cannot run on Windows is skipped with `t.Skip("<specific reason>")` guarded by `runtime.GOOS == "windows"` (for example POSIX permission bits or `chmod 000`). Prefer a portable test over a skip, and fix product bugs instead of skipping them.
- Tests that run git through the CLI pin `core.autocrlf=false` (`noAutoCRLFEnv` in `integration/portable_helpers_test.go`); the CLI runs with a temporary `HOME`, and Git for Windows would otherwise default to CRLF checkouts.
- Atomic file replacement goes through `internal/infra/fsutil.ReplaceFile`, which retries on Windows sharing violations.
- `tests` must stay a single job named exactly `tests`: branch protection requires that name. Add OS coverage as separate jobs, never as a matrix on `tests`.

## Pull Requests

### Before Submitting
- Ensure all tests pass (`./scripts/e2e.sh` runs automatically on push)
- Update documentation as needed
- Add tests for new features
- Follow the style guides below

### PR Process
1. Create a feature branch: `git checkout -b feature/amazing-feature`
2. Make your changes
3. Add tests if applicable
4. Run the full test suite
5. Update documentation
6. Commit your changes using conventional commits
7. Push to your fork
8. Open a pull request to the `main` branch

### PR Description Template
When creating your pull request, please include:
- A clear description of the changes
- The problem being solved (if applicable)
- How you tested the changes
- Any breaking changes (if applicable)

## Versioning and deprecation

flutree follows semantic versioning; release-please computes the version from Conventional Commits and generates `CHANGELOG.md`. Do not edit the CHANGELOG by hand.

- **Breaking changes** need a `BREAKING CHANGE:` footer in the commit and an entry in `docs/MIGRATION.md` that says what changed, who is affected and what to do.
- **Flags** are deprecated for at least one minor version before removal. Use Cobra's `MarkDeprecated` (or a hidden alias) so the old form keeps working and prints a warning.
- **JSON fields and MCP tool arguments** are only added. Never rename or remove one without a deprecation cycle; consumers must be able to ignore unknown fields.
- The same applies to commands, exit codes and documented error messages.

### Release cadence for breaking changes

- Batch breaking changes into planned major versions instead of shipping them one by one. Announce the planned major in an issue and in `docs/MIGRATION.md` before it ships.
- A deprecation lands in a minor release first, with a warning, and the old form keeps working for at least one minor version before the major removes it.
- Every release note has a `### Deprecated` section listing what was deprecated in that release and what replaces it, or `None`. The release-please PR generates the rest of the CHANGELOG entry; the maintainer adds the `### Deprecated` section to that entry in the release PR before merging it.

### Release notes check

`integration/release_discipline_test.go` (part of `go test ./...`, offline, any OS) enforces the two rules above for every version after v2.2.0 (the cutoff; older entries are history and are never rewritten):

- every `## X.Y.Z` section of `docs/MIGRATION.md` and every `CHANGELOG.md` release entry has a `### Deprecated` section (even `None`), and so does the "Next release (unreleased)" section;
- a version whose tag exists (the `VERSION` file's tag, or a `vX.Y.Z` tag at `HEAD`) has a `## X.Y.Z` section in `docs/MIGRATION.md`, and while `HEAD` is at that tag no "Next release (unreleased)" heading remains.

The release jobs (`release-please.yml` and `release.yml`) run the check with `HEAD` at the tag before goreleaser publishes anything.

The check also runs in PR CI, before the tag exists. When `VERSION` (or `.release-please-manifest.json` when there is no `VERSION`) is greater than the latest `vX.Y.Z` tag and than the v2.2.0 cutoff, which is what the release-please PR looks like, `go test ./...` requires: a `## X.Y.Z` section in `docs/MIGRATION.md` with `### Deprecated`; no "Next release (unreleased)" heading that still carries content; and a `CHANGELOG.md` entry for X.Y.Z with `### Deprecated`. **The release-please PR therefore fails its tests until the maintainer adds `### Deprecated` to the CHANGELOG entry and moves the "Next release (unreleased)" content under `## X.Y.Z` in `docs/MIGRATION.md`** (steps below); push those edits to the release PR branch and the check goes green. When `VERSION` equals the latest tag (normal development) nothing is pending and the rules above apply as before. The check needs the tags, so the job that runs `go test ./...` must check out with `fetch-depth: 0`; without tags it cannot tell a release PR from normal development and skips the pending rule.

Maintainer step at release time, in the release-please PR: (1) add `### Deprecated` to the new CHANGELOG entry; (2) in `docs/MIGRATION.md`, rename "Next release (unreleased)" to `## X.Y.Z` (the version being released), keeping its `### Deprecated` and items; (3) merge. Start a new "Next release (unreleased)" section (with `### Deprecated`) when the next change needs a migration note.

## Style Guides

### Go Style
- Follow [Effective Go](https://golang.org/doc/effective_go.html) guidelines
- Use `gofmt` to format your code
- Write clear, idiomatic Go code
- Document exported functions, types, and packages

### Git Style
- Use [Conventional Commits](https://www.conventionalcommits.org/)
- Keep commits focused and atomic
- Write clear, imperative commit messages

#### Commit Message Format
```
<type>[optional scope]: <description>

[optional body]

[optional footer(s)]
```

Common types:
- `feat`: A new feature
- `fix`: A bug fix
- `docs`: Documentation only changes
- `style`: Changes that do not affect the meaning of the code
- `refactor`: A code change that neither fixes a bug nor adds a feature
- `test`: Adding missing tests or correcting existing tests
- `chore`: Other changes that don't modify src or test files

### Documentation Style
- Use Markdown for documentation
- Keep examples up-to-date
- Explain the "why" not just the "what"

## Community

### Need Help?
- Open an issue for bugs or feature requests
- For questions, create an issue with the "question" label
- Be respectful and constructive in all interactions

### Reporting Issues
When reporting issues, please include:
- Steps to reproduce the problem
- Expected behavior
- Actual behavior
- Environment details (OS, Go version, etc.)
- Any relevant screenshots or logs

## Code of Conduct

This project adheres to the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating, you are expected to uphold this code.

## Questions?

If you have any questions about contributing, feel free to open an issue with the "question" label.