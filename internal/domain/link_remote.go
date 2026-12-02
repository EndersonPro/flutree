package domain

import "strings"

// Schemas of the link-remote family of JSON documents.
const (
	LinkRemoteSchema    = "flutree.link_remote/v1"
	UnlinkRemoteSchema  = "flutree.unlink_remote/v1"
	CheckUnlinkedSchema = "flutree.check_unlinked/v1"
)

// Markers that fence the text flutree manages inside a pubspec.yaml. Everything
// between them (markers included) is flutree's; everything outside is the
// user's and is never touched.
const (
	ManagedBlockBegin = "# flutree:managed-begin"
	ManagedBlockEnd   = "# flutree:managed-end"
	// ManagedBlockWas prefixes, inside a block, a line of a manual override
	// that link-remote took over; unlink-remote gives those lines back.
	ManagedBlockWas = "# flutree:was "
	// ManagedBlockSum prefixes the checksum lines of a block: one short hash per
	// other line of the block, so unlink-remote can tell whether the block still
	// holds exactly what flutree wrote. Blocks written before it existed have
	// none and are never checked.
	ManagedBlockSum = "# flutree:sum"
)

// Conflict policies for a manual override of a package that link-remote also
// wants to write.
const (
	ConflictTakeOver = "take-over"
	ConflictKeep     = "keep"
	ConflictAbort    = "abort"
)

// Policies for a workspace branch that is not on origin yet.
const (
	UnpushedContinue = "continue"
	UnpushedAbort    = "abort"
)

// Modes of --package-overrides: which sibling packages a package repository
// gets a git override for. The root is decided by the root rule, not by them.
const (
	// PackageOverridesGraph links the siblings in the package's resolved graph
	// (the default).
	PackageOverridesGraph = "graph"
	// PackageOverridesAll links every sibling workspace package.
	PackageOverridesAll = "all"
	// PackageOverridesNone links only the root.
	PackageOverridesNone = "none"
)

// Reasons an override is written (LinkRemoteEntry.Reason).
const (
	// LinkReasonDirect: the package's own pubspec.yaml declares the sibling.
	LinkReasonDirect = "direct"
	// LinkReasonLockfile: the sibling is in the package's pubspec.lock.
	LinkReasonLockfile = "lockfile"
	// LinkReasonHub: the sibling is reached through another package (a hub or
	// any other dependency whose pubspec.yaml names it).
	LinkReasonHub = "hub"
	// LinkReasonAll: the sibling is linked because of the "all" rule (the root
	// rule, or --package-overrides all), not because a graph reaches it.
	LinkReasonAll = "all"
)

// Root rules reported in LinkRemoteResult.RootRule.
const (
	// RootRuleAll: the root overrides every workspace package (the default).
	RootRuleAll = "all"
	// RootRuleGraph: the root overrides only what its dependency graph reaches
	// (--root-only-graph).
	RootRuleGraph = "graph"
	// RootRuleHub: --via-hub decides what the root overrides.
	RootRuleHub = "hub"
)

// LinkRemoteInput selects the workspace to link and how to settle the decisions
// link-remote can ask for. An empty policy means "ask" (interactive CLI) or
// "fail with the decision needed" (everything else).
type LinkRemoteInput struct {
	Name       string
	OnConflict string
	OnUnpushed string
	// ViaHub links the hub (an aggregator package) instead of every package
	// reached through it. Hub names it; empty means "detect it".
	ViaHub bool
	Hub    string
	// DryRun computes and reports everything without writing a file.
	DryRun bool
	// ViaHubSet marks ViaHub as given by the caller (a flag or an MCP argument),
	// even when false, so the matching profile's via_hub default does not apply.
	ViaHubSet bool
	// NonInteractive forbids prompts: an undecided choice becomes an error.
	NonInteractive bool
	// RootOnlyGraph makes the root override only the packages its dependency
	// graph reaches instead of every workspace package. RootOnlyGraphSet marks it
	// as given by the caller, even when false, so the profile default does not apply.
	RootOnlyGraph    bool
	RootOnlyGraphSet bool
	// PackageOverrides is graph (default), all or none; see the PackageOverrides*
	// constants. Empty means "the profile's value, else graph".
	PackageOverrides string
	// Offline plans without asking origin which branches exist.
	Offline bool
}

// LinkRemoteEntry is one git override written into a pubspec.yaml.
type LinkRemoteEntry struct {
	Package string `json:"package"`
	URL     string `json:"url"`
	Ref     string `json:"ref"`
	Path    string `json:"path,omitempty"`
	// Repo is the workspace repository the package lives in.
	Repo string `json:"repo"`
	// TookOver is true when it replaced a manual entry (kept in the block).
	TookOver bool `json:"took_over,omitempty"`
	// Reason says why the sibling is linked: direct, lockfile, hub or all.
	Reason string `json:"reason,omitempty"`
}

// LinkRemoteRepo is the outcome for one repository of the workspace.
type LinkRemoteRepo struct {
	Repo    string `json:"repo"`
	Role    string `json:"role"`
	Package string `json:"package"`
	// Pubspec is the absolute path of the pubspec.yaml that holds the block.
	Pubspec string `json:"pubspec"`
	Branch  string `json:"branch"`
	// Base is the branch named in the "remove before merging into <base>" note.
	Base string `json:"base,omitempty"`
	// Status is linked, unchanged (the block was already identical),
	// unlinked (an earlier block was removed and nothing is linked any more,
	// for example keep after a take-over) or planned (dry run).
	Status  string            `json:"status"`
	Entries []LinkRemoteEntry `json:"entries"`
	// Kept lists packages whose manual entry was kept (no managed entry).
	Kept []string `json:"kept,omitempty"`
}

// LinkRemoteConflict is a manual override outside the managed block for a
// package link-remote wants to write.
type LinkRemoteConflict struct {
	Repo    string `json:"repo"`
	Package string `json:"package"`
	Pubspec string `json:"pubspec"`
	// Existing is the manual entry as written in the file.
	Existing string `json:"existing"`
	// Resolution is the policy applied (take-over, keep) once decided.
	Resolution string `json:"resolution,omitempty"`
}

// LinkRemoteBranch is a workspace branch and whether origin has it.
type LinkRemoteBranch struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	URL    string `json:"url"`
	// OnOrigin is false for an unpushed branch.
	OnOrigin bool `json:"on_origin"`
}

// LinkRemotePushStep is one step of the recommended push order: leaves first,
// dependents next, the root last.
type LinkRemotePushStep struct {
	Order  int    `json:"order"`
	Repo   string `json:"repo"`
	Role   string `json:"role"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
}

// LinkRemoteResult is the report of `flutree link-remote`.
type LinkRemoteResult struct {
	Schema    string `json:"schema"`
	Workspace string `json:"workspace"`
	// Applied is false for a dry run and when nothing needed to be linked.
	Applied bool `json:"applied"`
	DryRun  bool `json:"dry_run"`
	// Hub is the aggregator package linked instead of its dependencies
	// (--via-hub), when one was used.
	Hub       string               `json:"hub,omitempty"`
	Repos     []LinkRemoteRepo     `json:"repos"`
	Conflicts []LinkRemoteConflict `json:"conflicts"`
	Branches  []LinkRemoteBranch   `json:"branches"`
	// Unpushed lists the repo names whose branch is not on origin.
	Unpushed  []string             `json:"unpushed"`
	PushOrder []LinkRemotePushStep `json:"push_order"`
	// TrackedLockfiles lists repositories that track pubspec.lock; it must be
	// refreshed against the remote refs (pub get in a clean checkout of the pushed branch; verify-remote never changes it).
	TrackedLockfiles []string `json:"tracked_lockfiles"`
	// Overrides lists the pubspec_overrides.yaml files regenerated.
	Overrides []string `json:"overrides"`
	Warnings  []string `json:"warnings,omitempty"`
	// Profile names the team profile whose link_remote defaults and hub were
	// applied ("" and omitted without one).
	Profile string `json:"profile,omitempty"`
	// ProfileDefaults lists the options the profile supplied because the caller
	// gave none: any of via_hub, hub, on_conflict and on_unpushed (value as
	// text). A client uses it to know which decisions are already made.
	ProfileDefaults map[string]string `json:"profile_defaults,omitempty"`
	// RootRule is all (the root overrides every workspace package), graph
	// (--root-only-graph) or hub (--via-hub).
	RootRule string `json:"root_rule"`
	// PackageOverrides is the mode applied to the package repositories: graph,
	// all or none.
	PackageOverrides string `json:"package_overrides"`
	// RemoteChecked is false when origin was not asked (--offline): then
	// branches is empty and unpushed branches cannot be reported.
	RemoteChecked bool `json:"remote_checked"`
	// Cycles lists groups of repositories that override each other: all of a
	// group must be pushed before the CI of any of them can pass.
	Cycles [][]string `json:"cycles"`
	// Delivery lists what the plan means for package CI and for merging.
	Delivery []string `json:"delivery"`
	// ReleasePlan is the full release order, present only when the root
	// reaches workspace packages through a hub (a member or not).
	ReleasePlan []ReleaseStep `json:"release_plan,omitempty"`
}

// UnlinkRemoteInput selects the workspace to unlink. Pin maps a package name
// to the tag or ref its managed override is replaced with, outside the block.
type UnlinkRemoteInput struct {
	Name string
	Pin  map[string]string
	// Force removes a managed block even when its content differs from what
	// link-remote wrote (edited by hand); the edits are lost.
	Force bool
	// Offline skips the check that every pinned tag exists on its origin.
	Offline bool
	// PinDependency maps a regular git dependency of the root pubspec.yaml to
	// the ref its `ref:` is edited to. It does not unlink: the managed block
	// stays (minus the entries DropCovered removes).
	PinDependency map[string]string
	// DropCovered removes, from the root's managed block, the overrides the
	// pinned dependencies cover.
	DropCovered bool
	// NonInteractive forbids prompts (the diff confirmation and the offer to
	// drop covered overrides).
	NonInteractive bool
	// DryRun computes the --pin-dependency diff, its checked state and the
	// coverage, asks nothing and writes nothing (the plan-only mode).
	DryRun bool
}

// UnlinkRemoteFile is one pubspec.yaml unlink-remote handled.
type UnlinkRemoteFile struct {
	Repo    string `json:"repo"`
	Pubspec string `json:"pubspec"`
	// Status is unlinked (block removed) or unchanged (no block).
	Status string `json:"status"`
	// Pinned lists packages replaced by a pin outside the block.
	Pinned []string `json:"pinned,omitempty"`
	// Restored lists manual entries given back after a take-over.
	Restored []string `json:"restored,omitempty"`
}

// UnlinkRemoteResult is the report of `flutree unlink-remote`.
type UnlinkRemoteResult struct {
	Schema    string             `json:"schema"`
	Workspace string             `json:"workspace"`
	Unlinked  bool               `json:"unlinked"`
	Files     []UnlinkRemoteFile `json:"files"`
	Overrides []string           `json:"overrides"`
	Warnings  []string           `json:"warnings,omitempty"`
	// RemoteChecked is true only when origin was asked about at least one pin
	// (a tag or a branch). It is false without --pin, with --offline, and when
	// every pin is a commit sha (which ls-remote cannot look up).
	RemoteChecked bool `json:"remote_checked"`
	// Pins reports each applied pin: its package, ref, kind (tag, branch, sha
	// or ref when it was not looked up) and whether origin was asked. Omitted
	// without pins.
	Pins []UnlinkRemotePin `json:"pins,omitempty"`
	// PinnedDependencies, Covered and Dropped report --pin-dependency; they are
	// omitted without it.
	PinnedDependencies []UnlinkRemotePinnedDependency `json:"pinned_dependencies,omitempty"`
	Covered            []UnlinkRemoteCovered          `json:"covered,omitempty"`
	Dropped            []string                       `json:"dropped,omitempty"`
}

// UnlinkRemotePin is one pin applied by `unlink-remote --pin`.
type UnlinkRemotePin struct {
	Package string `json:"package"`
	Ref     string `json:"ref"`
	// Kind is tag or branch (found on origin), sha (a full commit id, never
	// asked from origin) or ref (--offline: not looked up).
	Kind    string `json:"kind"`
	Checked bool   `json:"checked"`
}

// StaleOverride is a managed-block override whose ref no longer matches the
// branch checked out in the repository it points to (the branch was renamed or
// switched after link-remote ran). Re-running link-remote refreshes it.
type StaleOverride struct {
	File    string `json:"file"`
	Package string `json:"package"`
	Ref     string `json:"ref"`
	Branch  string `json:"branch"`
}

// LinkedFile is a pubspec.yaml that holds a flutree managed block.
type LinkedFile struct {
	File string `json:"file"`
	// Workspace is the workspace named by the block's begin marker.
	Workspace string `json:"workspace"`
	// Line is the 1-based line of the begin marker.
	Line int `json:"line"`
}

// CheckUnlinkedResult is the report of `flutree check-unlinked`.
type CheckUnlinkedResult struct {
	Schema  string       `json:"schema"`
	Path    string       `json:"path"`
	OK      bool         `json:"ok"`
	Checked int          `json:"checked"`
	Linked  []LinkedFile `json:"linked"`
}

// ManagedBlockContract is the version of the managed block marker contract: the
// exact begin and end lines above. Changing either line, or how a begin marker
// is recognised, is a breaking change and bumps this version.
const ManagedBlockContract = "v1"

// CISnippetSchema is the schema of `check-unlinked --print-ci-snippet --json`
// and of the check_unlinked MCP result when ci_snippet is given.
const CISnippetSchema = "flutree.ci_snippet/v1"

// CI snippet kinds accepted by `check-unlinked --print-ci-snippet`.
const (
	CISnippetSh            = "sh"
	CISnippetPwsh          = "pwsh"
	CISnippetGitHubActions = "github-actions"
)

// CISnippetKinds lists the accepted kinds in documentation order.
var CISnippetKinds = []string{CISnippetSh, CISnippetPwsh, CISnippetGitHubActions}

// ciSnippetSh is the dependency-free guard for POSIX shell. It finds exactly
// what `flutree check-unlinked` finds in tracked files: a line that, once
// trimmed, is the begin marker alone or followed by a space, in a pubspec.yaml
// outside .dart_tool, build, node_modules, .symlinks and .pub-cache. It is safe
// under `set -e`.
const ciSnippetSh = `root=$(git rev-parse --show-toplevel) || exit 1
rc=0
git -C "$root" grep -n -E '^[[:space:]]*# flutree:managed-begin([[:space:]]*$| )' -- ':(glob)**/pubspec.yaml' ':(exclude,glob)**/.dart_tool/**' ':(exclude,glob)**/build/**' ':(exclude,glob)**/node_modules/**' ':(exclude,glob)**/.symlinks/**' ':(exclude,glob)**/.pub-cache/**' || rc=$?
if [ "$rc" -eq 0 ]; then
  echo "error: the pubspec.yaml lines above hold a flutree link-remote block; run 'flutree unlink-remote <workspace>' before merging" >&2
  exit 1
fi
[ "$rc" -eq 1 ] || exit "$rc"
`

// ciSnippetPwsh is the same guard for PowerShell (Windows PowerShell 5.1 and
// PowerShell 7).
const ciSnippetPwsh = `$root = git rev-parse --show-toplevel
if ($LASTEXITCODE -ne 0) { exit 1 }
git -C $root grep -n -E '^[[:space:]]*# flutree:managed-begin([[:space:]]*$| )' -- ':(glob)**/pubspec.yaml' ':(exclude,glob)**/.dart_tool/**' ':(exclude,glob)**/build/**' ':(exclude,glob)**/node_modules/**' ':(exclude,glob)**/.symlinks/**' ':(exclude,glob)**/.pub-cache/**'
$rc = $LASTEXITCODE
if ($rc -eq 0) {
  [Console]::Error.WriteLine("error: the pubspec.yaml lines above hold a flutree link-remote block; run 'flutree unlink-remote <workspace>' before merging")
  exit 1
}
if ($rc -ne 1) { exit $rc }
`

// CISnippet returns the CI guard snippet of the given kind. It is the single
// source of the text the README and docs/usage.md embed.
func CISnippet(kind string) (string, error) {
	switch kind {
	case CISnippetSh:
		return ciSnippetSh, nil
	case CISnippetPwsh:
		return ciSnippetPwsh, nil
	case CISnippetGitHubActions:
		var b strings.Builder
		b.WriteString("- name: No flutree link-remote block in pubspec.yaml\n  shell: bash\n  run: |\n")
		for _, line := range strings.Split(strings.TrimRight(ciSnippetSh, "\n"), "\n") {
			b.WriteString("    " + line + "\n")
		}
		return b.String(), nil
	}
	return "", NewError(CategoryInput, 2, "Unknown CI snippet '"+kind+"'.",
		"Use one of: "+strings.Join(CISnippetKinds, ", ")+".", nil)
}

// CISnippetResult is the JSON form of a CI snippet.
type CISnippetResult struct {
	Schema  string `json:"schema"`
	Kind    string `json:"kind"`
	Snippet string `json:"snippet"`
}
