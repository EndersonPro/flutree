package domain

// ProfileEntry is one stored profile.
type ProfileEntry struct {
	Name string `json:"name"`
	Profile
}

// ProfileListResult is the flutree.profile_list/v1 document.
type ProfileListResult struct {
	Schema   string         `json:"schema"`
	Profiles []ProfileEntry `json:"profiles"`
}

// NewProfileListResult wraps entries in the versioned list document.
func NewProfileListResult(entries []ProfileEntry) ProfileListResult {
	if entries == nil {
		entries = []ProfileEntry{}
	}
	return ProfileListResult{Schema: ProfileListSchema, Profiles: entries}
}

// ProfileShowResult is the flutree.profile_show/v1 document.
type ProfileShowResult struct {
	Schema  string  `json:"schema"`
	Name    string  `json:"name"`
	Profile Profile `json:"profile"`
}

// NewProfileShowResult wraps one profile in the versioned show document.
func NewProfileShowResult(name string, p Profile) ProfileShowResult {
	return ProfileShowResult{Schema: ProfileShowSchema, Name: name, Profile: p}
}

// ProfileExportSchema versions the export result document.
const ProfileExportSchema = "flutree.profile_export/v1"

// ProfileExportResult is the flutree.profile_export/v1 document: the exported
// file content and, when it was written to disk, where.
type ProfileExportResult struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	// Path is the absolute path of the written file ("" when nothing was written).
	Path string `json:"path,omitempty"`
	// Content is the standalone YAML document (schema flutree.profile/v1).
	Content string `json:"content"`
}

// ProfileChange is the plan of an import or sync: what would change, shown to
// the user before anything is written.
type ProfileChange struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	// Source is the file or URL the profile was read from (credentials redacted).
	Source string `json:"source"`
	// New is true when no profile of that name exists yet.
	New bool `json:"new"`
	// Changed is false when the incoming profile equals the stored one.
	Changed bool `json:"changed"`
	// Applied is true once the change was written.
	Applied bool              `json:"applied"`
	Diff    []ProfileDiffLine `json:"diff"`
	Match   ProfileMatch      `json:"match"`
	// Incoming is the validated profile an apply would store (not serialized).
	Incoming Profile `json:"-"`
}

// ConfigShowResult is the flutree.config_show/v1 document: every effective
// value with the layer that decided it.
type ConfigShowResult struct {
	Schema string `json:"schema"`
	// Project is the canonical root repository the values were resolved for
	// ("" for the global view).
	Project string `json:"project,omitempty"`
	// Profile names the team profile that matched Project ("" without one).
	Profile string `json:"profile,omitempty"`
	// Settings are sorted by key. Source is one of project (the user's own
	// section, `config set --project`), profile:<name>, global (`config set`)
	// or default; flag never appears here because no flag is involved.
	Settings []ConfigEntry `json:"settings"`
}
