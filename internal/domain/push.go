package domain

import "encoding/json"

// OnOrigin is the tri-state "is this branch on origin": a JSON true or false
// when it is known, the string "unknown" when it cannot be told from the refs
// that were looked at (no origin remote, or no remote-tracking ref at all).
type OnOrigin int

const (
	OnOriginUnknown OnOrigin = iota
	OnOriginYes
	OnOriginNo
)

func (o OnOrigin) MarshalJSON() ([]byte, error) {
	switch o {
	case OnOriginYes:
		return []byte("true"), nil
	case OnOriginNo:
		return []byte("false"), nil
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
}

// ReadyToPush summarizes what a workspace still has to push. It is computed
// from local refs only (status never fetches); with RemoteChecked, on_origin
// was answered by origin itself (git ls-remote).
type ReadyToPush struct {
	Repos           []ReadyToPushRepo `json:"repos"`
	TotalUnpushed   int               `json:"total_unpushed"`
	MissingOnOrigin []string          `json:"missing_on_origin"`
	RemoteChecked   bool              `json:"remote_checked"`
}
