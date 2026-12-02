package domain

import "encoding/json"

// OnOrigin is the "is this branch on origin" answer: a JSON true or false
// when it is known, the string "unknown" when it cannot be told from the refs
// that were looked at (no origin remote, or no remote-tracking ref at all), and
// null when origin was asked and could not be queried (not checked).
type OnOrigin int

const (
	OnOriginUnknown OnOrigin = iota
	OnOriginYes
	OnOriginNo
	// OnOriginNotChecked is JSON null: origin could not be queried, so
	// nothing is known about the branch there (see ReadyToPushRepo.RemoteError).
	OnOriginNotChecked
)

func (o OnOrigin) MarshalJSON() ([]byte, error) {
	switch o {
	case OnOriginYes:
		return []byte("true"), nil
	case OnOriginNo:
		return []byte("false"), nil
	case OnOriginNotChecked:
		return []byte("null"), nil
	default:
		return []byte(`"unknown"`), nil
	}
}

func (o *OnOrigin) UnmarshalJSON(data []byte) error {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch b := v.(type) {
	case nil:
		*o = OnOriginNotChecked
	case bool:
		if b {
			*o = OnOriginYes
		} else {
			*o = OnOriginNo
		}
	default:
		*o = OnOriginUnknown
	}
	return nil
}

// Sources of the on_origin answer of status (remote_source).
const (
	// RemoteSourceOrigin: origin itself answered (git ls-remote).
	RemoteSourceOrigin = "origin"
	// RemoteSourceLocalRefs: the answer comes from the local remote-tracking
	// refs, which may be stale (status never fetches).
	RemoteSourceLocalRefs = "local_refs"
	// RemoteSourceMixed (workspace level): origin answered for some
	// repositories and could not be queried for others.
	RemoteSourceMixed = "mixed"
)

// Kinds of RemoteError: the verify-remote kinds (network, credentials) plus
// these.
const (
	// RemoteErrorNoOrigin: the repository has no origin remote to ask.
	RemoteErrorNoOrigin = "no_origin"
	// RemoteErrorUnreachable: origin failed in a way git did not classify.
	RemoteErrorUnreachable = "unreachable"
)

// RemoteError says why origin could not be queried for a repository.
type RemoteError struct {
	// Kind is network, credentials, no_origin or unreachable.
	Kind string `json:"kind"`
	// Message is the short reason, e.g. "origin refused access".
	Message string `json:"message"`
	// Hint is what git said (URL credentials redacted), when it said anything.
	Hint string `json:"hint,omitempty"`
}

// ReadyToPushRepo is one repository of a workspace in the ready-to-push
// summary of status.
type ReadyToPushRepo struct {
	Repo   string `json:"repo"`
	Role   string `json:"role"`
	Branch string `json:"branch"`
	// UnpushedCommits counts the commits of Branch that no origin
	// remote-tracking ref contains (local refs only).
	UnpushedCommits int `json:"unpushed_commits"`
	// OnOrigin says whether Branch exists on origin: true or false, or
	// "unknown" when the local refs cannot tell.
	OnOrigin OnOrigin `json:"on_origin"`
	// NewBranch is true when Branch is not on origin yet, so the first push
	// creates it (and sets the upstream).
	NewBranch bool `json:"new_branch"`
	// RemoteChecked is true when origin itself answered on_origin (status
	// --remote). False in the default local-refs mode and when origin could
	// not be queried (RemoteError is then set and on_origin is null).
	RemoteChecked bool `json:"remote_checked"`
	// RemoteSource is origin or local_refs: where on_origin and the counts
	// come from.
	RemoteSource string `json:"remote_source"`
	// LocalRefsFetchedAt is when the local remote-tracking refs were last
	// updated (mtime of FETCH_HEAD, RFC 3339 UTC); absent when unknown or when
	// origin answered.
	LocalRefsFetchedAt string `json:"local_refs_fetched_at,omitempty"`
	// RemoteError is set when origin was asked and could not be queried.
	RemoteError *RemoteError `json:"remote_error,omitempty"`
	// OnOriginLocal is what the local remote-tracking refs say when origin
	// was not checked (remote_checked false; on_origin is then null): true,
	// false, or "unknown" when there is no origin ref at all. Absent when
	// origin answered.
	OnOriginLocal *OnOrigin `json:"on_origin_local,omitempty"`
	// RefsFetchedAt is local_refs_fetched_at under the name that goes with
	// on_origin_local; absent when unknown or when origin answered.
	RefsFetchedAt string `json:"refs_fetched_at,omitempty"`
}

// ReadyToPush summarizes what a workspace still has to push. It is computed
// from local refs only (status never fetches); with RemoteChecked, on_origin
// was answered by origin itself (git ls-remote).
type ReadyToPush struct {
	Repos           []ReadyToPushRepo `json:"repos"`
	TotalUnpushed   int               `json:"total_unpushed"`
	MissingOnOrigin []string          `json:"missing_on_origin"`
	// RemoteChecked is true when origin answered for every repository.
	RemoteChecked bool `json:"remote_checked"`
	// RemoteSource is origin, local_refs or mixed.
	RemoteSource string `json:"remote_source"`
	// LocalRefsFetchedAt is the oldest fetch time of the local refs used,
	// absent when any of them is unknown or no local refs were used.
	LocalRefsFetchedAt string `json:"local_refs_fetched_at,omitempty"`
}

// NotChecked lists the repositories whose origin could not be queried.
func (r ReadyToPush) NotChecked() []ReadyToPushRepo {
	var out []ReadyToPushRepo
	for _, repo := range r.Repos {
		if repo.RemoteError != nil {
			out = append(out, repo)
		}
	}
	return out
}

// UsesLocalRefs reports whether any repository answered from local refs.
func (r ReadyToPush) UsesLocalRefs() bool {
	for _, repo := range r.Repos {
		if repo.RemoteSource == RemoteSourceLocalRefs {
			return true
		}
	}
	return false
}

// PushSchema is the schema of the document `flutree push` prints.
const PushSchema = "flutree.push/v1"

// Push step actions and failure kinds.
const (
	PushActionPush = "push"
	PushActionSkip = "skip"

	// PushKindRejected is a non-fast-forward rejection: origin has commits the
	// branch lacks. The hint says to run `flutree sync`.
	PushKindRejected = "rejected"
	// PushKindNetwork and PushKindCredentials classify an origin that could not
	// be reached or refused access (same classifier as verify-remote).
	PushKindNetwork     = "network"
	PushKindCredentials = "credentials"
	// PushKindGit is any other failure of git push (a hook, a protected
	// branch, a missing origin remote).
	PushKindGit = "git"
)

// PushInput is the request of `flutree push`.
type PushInput struct {
	Name string
	// Apply pushes. Without it (or with DryRun) the service only plans.
	Apply  bool
	DryRun bool
	// Offline plans from local refs only: origin is not asked.
	Offline bool
}

// PushStep is one repository of the push plan, in push order.
type PushStep struct {
	Order  int    `json:"order"`
	Repo   string `json:"repo"`
	Role   string `json:"role"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
	// Commits counts the commits of Branch that no origin ref contains.
	Commits int `json:"commits"`
	// SetUpstream is true when the push uses -u (the branch does not track
	// origin/<branch> yet).
	SetUpstream bool `json:"set_upstream"`
	// NewBranch is true when origin does not have the branch yet.
	NewBranch bool `json:"new_branch"`
	// Action is push or skip; Reason says why for a skip, and what a push does.
	Action string `json:"action"`
	Reason string `json:"reason"`
}

// PushOutcome names a repository a push run pushed, or did not attempt.
type PushOutcome struct {
	Repo        string `json:"repo"`
	Branch      string `json:"branch"`
	Commits     int    `json:"commits"`
	SetUpstream bool   `json:"set_upstream"`
}

// PushFailure is the push that failed and stopped the run.
type PushFailure struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Kind is rejected, network, credentials or git.
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
	// Output is what git printed, with URL credentials redacted.
	Output string `json:"output,omitempty"`
}

// PushResult is the flutree.push/v1 document: the ordered plan and, once
// confirmed, what was pushed, what failed and what was not attempted.
type PushResult struct {
	Schema    string `json:"schema"`
	Workspace string `json:"workspace"`
	DryRun    bool   `json:"dry_run"`
	// Applied is true when the run pushed (confirmed, and something to push).
	Applied bool `json:"applied"`
	// OrderSource is link_graph (the dependency graph of link-remote) or
	// fallback (packages before the root: the graph could not be detected).
	OrderSource string        `json:"order_source"`
	Plan        []PushStep    `json:"plan"`
	Pushed      []PushOutcome `json:"pushed"`
	Failed      *PushFailure  `json:"failed"`
	// NotAttempted are the repositories after the failure, never pushed.
	NotAttempted []PushOutcome `json:"not_attempted"`
	Warnings     []string      `json:"warnings"`
	// ReleasePlan is the full release order, present only when the root
	// reaches workspace packages through a hub (a member or not).
	ReleasePlan []ReleaseStep `json:"release_plan,omitempty"`
}

// ToPush lists the steps whose action is push.
func (r PushResult) ToPush() []PushStep {
	var out []PushStep
	for _, s := range r.Plan {
		if s.Action == PushActionPush {
			out = append(out, s)
		}
	}
	return out
}
