package domain

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// ProfileSchema is the version tag of an exported or imported profile file.
const ProfileSchema = "flutree.profile/v1"

// Schemas of the profile JSON documents printed by the CLI and returned by the MCP tools.
const (
	ProfileListSchema   = "flutree.profile_list/v1"
	ProfileShowSchema   = "flutree.profile_show/v1"
	ProfileChangeSchema = "flutree.profile_change/v1"
	ConfigShowSchema    = "flutree.config_show/v1"
)

// ConfigSourceProfilePrefix prefixes the source of a value a team profile decided:
// "profile:<name>".
const ConfigSourceProfilePrefix = "profile:"

// ProfileSource is the ConfigSource of a value decided by the named profile.
func ProfileSource(name string) ConfigSource {
	return ConfigSource(ConfigSourceProfilePrefix + name)
}

// ProfileMatch says which root repository a profile applies to. Origin is the
// normalized origin URL (see NormalizeOriginURL); Package is the fallback used
// when no profile matches by origin (the root's pubspec package name).
type ProfileMatch struct {
	Origin  string `json:"origin,omitempty" yaml:"origin,omitempty"`
	Package string `json:"package,omitempty" yaml:"package,omitempty"`
}

// ProfileLinkRemote holds the link-remote defaults of a profile. A flag or an
// MCP argument always wins over them.
type ProfileLinkRemote struct {
	ViaHub     *bool  `json:"via_hub,omitempty" yaml:"via_hub,omitempty"`
	OnUnpushed string `json:"on_unpushed,omitempty" yaml:"on_unpushed,omitempty"`
	OnConflict string `json:"on_conflict,omitempty" yaml:"on_conflict,omitempty"`
	// PackageOverrides is graph, all or none (link-remote --package-overrides).
	PackageOverrides string `json:"package_overrides,omitempty" yaml:"package_overrides,omitempty"`
	// RootOnlyGraph makes the root override only what its graph reaches
	// (link-remote --root-only-graph) instead of every workspace package.
	RootOnlyGraph *bool `json:"root_only_graph,omitempty" yaml:"root_only_graph,omitempty"`
}

// ProfileSDK is the sdk section of a profile.
type ProfileSDK struct {
	Manager SDKManager `json:"manager,omitempty" yaml:"manager,omitempty"`
}

// ProfileSync is the sync section of a profile.
type ProfileSync struct {
	UpdateLocalBase string `json:"update_local_base,omitempty" yaml:"update_local_base,omitempty"`
}

// ProfileCleanup is the cleanup section of a profile.
type ProfileCleanup struct {
	StaleDays int `json:"stale_days,omitempty" yaml:"stale_days,omitempty"`
}

// Profile is a team profile: shared defaults for one root repository, kept in
// the user's local config (never in a repository) and exchanged as a
// standalone file. Every field is optional.
type Profile struct {
	Match          ProfileMatch       `json:"match" yaml:"match"`
	Packages       []string           `json:"packages,omitempty" yaml:"packages,omitempty"`
	BaseBranch     string             `json:"base_branch,omitempty" yaml:"base_branch,omitempty"`
	PackageBase    map[string]string  `json:"package_base,omitempty" yaml:"package_base,omitempty"`
	Hub            string             `json:"hub,omitempty" yaml:"hub,omitempty"`
	BranchTemplate string             `json:"branch_template,omitempty" yaml:"branch_template,omitempty"`
	BranchPattern  string             `json:"branch_pattern,omitempty" yaml:"branch_pattern,omitempty"`
	SDK            *ProfileSDK        `json:"sdk,omitempty" yaml:"sdk,omitempty"`
	Sync           *ProfileSync       `json:"sync,omitempty" yaml:"sync,omitempty"`
	CopyRootFiles  []string           `json:"copy_root_files,omitempty" yaml:"copy_root_files,omitempty"`
	LinkRemote     *ProfileLinkRemote `json:"link_remote,omitempty" yaml:"link_remote,omitempty"`
	Cleanup        *ProfileCleanup    `json:"cleanup,omitempty" yaml:"cleanup,omitempty"`
}

// ProfileFile is the standalone file a profile is exported to and imported
// from: the schema tag, the profile name and the profile itself.
type ProfileFile struct {
	Schema  string `json:"schema" yaml:"schema"`
	Name    string `json:"name" yaml:"name"`
	Profile `yaml:",inline"`
}

// AppliedProfile is a profile that matched a root repository.
type AppliedProfile struct {
	Name string
	// ConfigFile is the local config file that holds the profile.
	ConfigFile string
	Profile
}

// SDKManager returns the profile's sdk.manager ("" when unset).
func (p Profile) SDKManager() SDKManager {
	if p.SDK == nil {
		return ""
	}
	return p.SDK.Manager
}

// UpdateLocalBase returns the profile's sync.update_local_base ("" when unset).
func (p Profile) UpdateLocalBase() string {
	if p.Sync == nil {
		return ""
	}
	return p.Sync.UpdateLocalBase
}

// StaleDays returns the profile's cleanup.stale_days (0 when unset).
func (p Profile) StaleDays() int {
	if p.Cleanup == nil {
		return 0
	}
	return p.Cleanup.StaleDays
}

var profileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidateProfileName rejects a name that is not a short, filename-safe word.
func ValidateProfileName(name string) error {
	if !profileNamePattern.MatchString(name) {
		return NewError(CategoryInput, 2, fmt.Sprintf("Invalid profile name '%s'.", name),
			"Use 1-64 letters, digits, '.', '_' or '-', starting with a letter or digit.", nil)
	}
	return nil
}

// Validate checks every value of the profile; the error names the profile and
// the key. It never reads the network or the disk.
func (p Profile) Validate(name string) error {
	invalid := func(key, hint string) error {
		return NewError(CategoryInput, 2, fmt.Sprintf("Invalid value for '%s' in profile '%s'.", key, name), hint, nil)
	}
	if strings.TrimSpace(p.Match.Origin) == "" && strings.TrimSpace(p.Match.Package) == "" {
		return invalid("match", "Set match.origin (the normalized origin URL of the root repository) or match.package (the root package name).")
	}
	if p.Match.Origin != "" && NormalizeOriginURL(p.Match.Origin) != p.Match.Origin {
		return invalid("match.origin", "Expected a normalized origin such as github.com/acme/app (no scheme, credentials or .git); flutree profile import normalizes it for you.")
	}
	for key, list := range map[string][]string{"packages": p.Packages, "copy_root_files": p.CopyRootFiles} {
		for _, item := range list {
			if strings.TrimSpace(item) == "" {
				return invalid(key, "Expected a list of non-empty values.")
			}
		}
	}
	if p.BaseBranch != "" && strings.TrimSpace(p.BaseBranch) == "" {
		return invalid("base_branch", "Expected a branch name.")
	}
	for selector, branch := range p.PackageBase {
		if strings.TrimSpace(selector) == "" || strings.TrimSpace(branch) == "" {
			return invalid("package_base", "Expected non-empty <selector>: <branch> pairs.")
		}
	}
	if p.BranchTemplate != "" {
		if err := ValidateBranchTemplate(p.BranchTemplate); err != nil {
			return invalid("branch_template", err.Error())
		}
	}
	if p.BranchPattern != "" {
		if err := ValidateBranchPattern(p.BranchPattern); err != nil {
			return invalid("branch_pattern", err.Error())
		}
	}
	switch p.SDKManager() {
	case "", SDKManagerAuto, SDKManagerFVM, SDKManagerPuro, SDKManagerNone:
	default:
		return invalid("sdk.manager", "Use auto, fvm, puro or none.")
	}
	switch p.UpdateLocalBase() {
	case "", LocalBasePolicyAsk, LocalBasePolicyAll, LocalBasePolicyNone:
	default:
		return invalid("sync.update_local_base", "Use ask, always or never.")
	}
	if p.Cleanup != nil && p.Cleanup.StaleDays < 0 {
		return invalid("cleanup.stale_days", "Use a positive whole number of days.")
	}
	if lr := p.LinkRemote; lr != nil {
		switch lr.OnConflict {
		case "", ConflictTakeOver, ConflictKeep, ConflictAbort:
		default:
			return invalid("link_remote.on_conflict", "Use take-over, keep or abort.")
		}
		switch lr.OnUnpushed {
		case "", UnpushedContinue, UnpushedAbort:
		default:
			return invalid("link_remote.on_unpushed", "Use continue or abort.")
		}
		switch lr.PackageOverrides {
		case "", PackageOverridesGraph, PackageOverridesAll, PackageOverridesNone:
		default:
			return invalid("link_remote.package_overrides", "Use graph, all or none.")
		}
	}
	return nil
}

// Normalize returns the profile with its match origin normalized and blank
// strings trimmed, so two spellings of one origin compare equal.
func (p Profile) Normalize() Profile {
	p.Match.Origin = NormalizeOriginURL(p.Match.Origin)
	p.Match.Package = strings.TrimSpace(p.Match.Package)
	p.BaseBranch = strings.TrimSpace(p.BaseBranch)
	p.Hub = strings.TrimSpace(p.Hub)
	p.BranchTemplate = strings.TrimSpace(p.BranchTemplate)
	p.BranchPattern = strings.TrimSpace(p.BranchPattern)
	return p
}

var scpLikeURL = regexp.MustCompile(`^(?:[^@/\s]+@)?([^:/\s]+):(.+)$`)

// NormalizeOriginURL reduces an origin URL to the form host/owner/repo used to
// match a profile: credentials, scheme, port and a trailing ".git" or "/" are
// dropped and the host is lower-cased (the path keeps its case). Every common
// spelling of one repository (https, ssh://, git@host:path) gives one result.
// A local path (or file:// URL) keeps its path. It returns "" for blank input.
func NormalizeOriginURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var host, path string
	switch {
	case strings.Contains(s, "://"):
		u, err := url.Parse(s)
		if err != nil {
			return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git"))
		}
		host, path = strings.ToLower(u.Hostname()), u.Path
	case strings.HasPrefix(s, "/") || strings.HasPrefix(s, "."), len(s) > 1 && s[1] == ':':
		path = s
	default:
		if m := scpLikeURL.FindStringSubmatch(s); m != nil {
			host, path = strings.ToLower(m[1]), m[2]
		} else {
			path = s
		}
	}
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	if host == "" {
		return strings.ReplaceAll(path, "\\", "/")
	}
	return host + "/" + strings.TrimLeft(path, "/")
}

// ProfileDiffLine is one changed key of a profile import.
type ProfileDiffLine struct {
	Key string `json:"key"`
	// Old and New are the rendered values; "" means "not set".
	Old string `json:"old"`
	New string `json:"new"`
}

// Flatten renders every set field as key -> value, with the same keys as the
// export file (package_base.<selector> has one entry per selector). It is the
// base of the diff shown before an import.
func (p Profile) Flatten() map[string]string {
	out := map[string]string{}
	set := func(key, value string) {
		if value != "" {
			out[key] = value
		}
	}
	set("match.origin", p.Match.Origin)
	set("match.package", p.Match.Package)
	set("packages", strings.Join(p.Packages, ","))
	set("base_branch", p.BaseBranch)
	for sel, branch := range p.PackageBase {
		set("package_base."+sel, branch)
	}
	set("hub", p.Hub)
	set("branch_template", p.BranchTemplate)
	set("branch_pattern", p.BranchPattern)
	set("sdk.manager", string(p.SDKManager()))
	set("sync.update_local_base", p.UpdateLocalBase())
	set("copy_root_files", strings.Join(p.CopyRootFiles, ","))
	if lr := p.LinkRemote; lr != nil {
		if lr.ViaHub != nil {
			set("link_remote.via_hub", fmt.Sprint(*lr.ViaHub))
		}
		set("link_remote.on_unpushed", lr.OnUnpushed)
		set("link_remote.on_conflict", lr.OnConflict)
		set("link_remote.package_overrides", lr.PackageOverrides)
		if lr.RootOnlyGraph != nil {
			set("link_remote.root_only_graph", fmt.Sprint(*lr.RootOnlyGraph))
		}
	}
	if d := p.StaleDays(); d > 0 {
		set("cleanup.stale_days", fmt.Sprint(d))
	}
	return out
}

// DiffProfiles lists the keys that differ between current (nil: no profile yet)
// and incoming, sorted by key.
func DiffProfiles(current *Profile, incoming Profile) []ProfileDiffLine {
	var oldFlat map[string]string
	if current != nil {
		oldFlat = current.Flatten()
	}
	newFlat := incoming.Flatten()
	keys := map[string]bool{}
	for k := range oldFlat {
		keys[k] = true
	}
	for k := range newFlat {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	out := []ProfileDiffLine{}
	for _, k := range sorted {
		if oldFlat[k] != newFlat[k] {
			out = append(out, ProfileDiffLine{Key: k, Old: oldFlat[k], New: newFlat[k]})
		}
	}
	return out
}

// StaleDaysOf returns the cleanup.stale_days of the applied profile (0 when
// there is none or it does not set one). It is nil-safe.
func (a *AppliedProfile) StaleDaysOf() int {
	if a == nil {
		return 0
	}
	return a.Profile.StaleDays()
}
