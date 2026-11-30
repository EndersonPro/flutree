package domain

// ReleaseStep is one step of the release order a hub adds to a workspace:
// merge the package PRs, tag them, update and tag the hub, pin the hub in the
// root and merge the root. The plan is printed by link-remote, push (dry run)
// and status, and appears as release_plan in their JSON only when the root
// reaches workspace packages through a hub.
type ReleaseStep struct {
	Step        int    `json:"step"`
	Description string `json:"description"`
	// Command is the flutree command that does the step; null when the step is
	// manual (flutree never merges, commits or tags).
	Command *string `json:"command"`
	Manual  bool    `json:"manual"`
}

// ReleaseCovered statuses (UnlinkRemoteCovered.Status).
const (
	// CoverageCovered: the pinned hub resolves the package to a ref that
	// contains the ticket branch.
	CoverageCovered = "covered"
	// CoverageUnverified: it could not be proven either way.
	CoverageUnverified = "unverified"
	// CoverageNotCovered: the pinned hub does not bring the ticket's work.
	CoverageNotCovered = "not_covered"
)

// UnlinkRemotePinnedDependency is one `unlink-remote --pin-dependency` change:
// the ref of a regular git dependency of the root pubspec.yaml.
type UnlinkRemotePinnedDependency struct {
	Package string `json:"package"`
	FromRef string `json:"from_ref"`
	ToRef   string `json:"to_ref"`
	// Diff shows the edited line before and after (unified style).
	Diff string `json:"diff"`
	// Checked is true when origin of the dependency was asked whether the ref
	// exists (false for --offline and for a full commit sha).
	Checked bool `json:"checked"`
}

// UnlinkRemoteCovered says whether a managed override of the root is made
// redundant by a pinned dependency.
type UnlinkRemoteCovered struct {
	Package string `json:"package"`
	// Status is covered, unverified or not_covered.
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// How a ref of a remote relates to the tip of a ticket branch
// (RemoteRefContains).
const (
	// ContainmentContained: the ref contains the tip (it is at or after the merge).
	ContainmentContained = "contained"
	// ContainmentOlder: the ref is behind the tip, so it cannot hold the work.
	ContainmentOlder = "older"
	// ContainmentDiverged: neither contains the other (for example after a
	// squash merge), which cannot be proven either way.
	ContainmentDiverged = "diverged"
)
