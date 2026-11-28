package domain

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// ProjectConfig is the per-project section of the user's local flutree config
// that applies to one root repository. Every field is optional; an unset field
// (empty string, nil slice or map) means "the project does not decide this".
// Nothing is ever read from or written inside the repository itself.
//
// When a team profile (see Profile) matches the root repository it is carried
// in Profile and sits between the section and the global config:
// section > profile > global config > defaults. The Eff* methods return the
// effective value of one key with the layer that decided it.
type ProjectConfig struct {
	// Path is the local config file that holds the section (or the profile).
	Path string
	// UserProjectConfig is the user's own section; empty when only a profile applies.
	UserProjectConfig
	// Profile is the matching team profile (nil without one).
	Profile *AppliedProfile
}

// layered picks the user's value, else the profile's, else nothing, and says which.
func (p *ProjectConfig) layered(user, fromProfile string) (string, ConfigSource) {
	if user != "" {
		return user, ConfigSourceProject
	}
	if p != nil && p.Profile != nil && fromProfile != "" {
		return fromProfile, ProfileSource(p.Profile.Name)
	}
	return "", ConfigSourceDefault
}

func (p *ProjectConfig) layeredList(user, fromProfile []string) ([]string, ConfigSource) {
	if len(user) > 0 {
		return user, ConfigSourceProject
	}
	if p != nil && p.Profile != nil && len(fromProfile) > 0 {
		return fromProfile, ProfileSource(p.Profile.Name)
	}
	return nil, ConfigSourceDefault
}

func (p *ProjectConfig) profileOr(f func(*AppliedProfile) string) string {
	if p == nil || p.Profile == nil {
		return ""
	}
	return f(p.Profile)
}

// EffBaseBranch is the root base branch decided by the section or the profile.
func (p *ProjectConfig) EffBaseBranch() (string, ConfigSource) {
	if p == nil {
		return "", ConfigSourceDefault
	}
	return p.layered(p.BaseBranch, p.profileOr(func(a *AppliedProfile) string { return a.BaseBranch }))
}

// EffBranchTemplate is the branch template decided by the section or the profile.
func (p *ProjectConfig) EffBranchTemplate() (string, ConfigSource) {
	if p == nil {
		return "", ConfigSourceDefault
	}
	return p.layered(p.BranchTemplate, p.profileOr(func(a *AppliedProfile) string { return a.BranchTemplate }))
}

// EffSDKManager is the sdk.manager decided by the section or the profile.
func (p *ProjectConfig) EffSDKManager() (SDKManager, ConfigSource) {
	if p == nil {
		return "", ConfigSourceDefault
	}
	v, src := p.layered(string(p.SDKManager), p.profileOr(func(a *AppliedProfile) string { return string(a.SDKManager()) }))
	return SDKManager(v), src
}

// EffUpdateLocalBase is the sync.update_local_base decided by the section or the profile.
func (p *ProjectConfig) EffUpdateLocalBase() (string, ConfigSource) {
	if p == nil {
		return "", ConfigSourceDefault
	}
	return p.layered(p.UpdateLocalBase, p.profileOr(func(a *AppliedProfile) string { return a.UpdateLocalBase() }))
}

// EffPackages is the default package selection decided by the section or the profile.
func (p *ProjectConfig) EffPackages() ([]string, ConfigSource) {
	if p == nil {
		return nil, ConfigSourceDefault
	}
	var fromProfile []string
	if p.Profile != nil {
		fromProfile = p.Profile.Packages
	}
	return p.layeredList(p.Packages, fromProfile)
}

// EffCopyRootFiles is the copy_root_files list decided by the section or the profile.
func (p *ProjectConfig) EffCopyRootFiles() ([]string, ConfigSource) {
	if p == nil {
		return nil, ConfigSourceDefault
	}
	var fromProfile []string
	if p.Profile != nil {
		fromProfile = p.Profile.CopyRootFiles
	}
	return p.layeredList(p.CopyRootFiles, fromProfile)
}

// ProfilePackageBase is the package base map of the profile (nil without one).
func (p *ProjectConfig) ProfilePackageBase() map[string]string {
	if p == nil || p.Profile == nil {
		return nil
	}
	return p.Profile.PackageBase
}

// ProfileName is the name of the applied profile ("" without one).
func (p *ProjectConfig) ProfileName() string {
	if p == nil || p.Profile == nil {
		return ""
	}
	return p.Profile.Name
}

// CanonicalProjectRoot returns the key under which a root repository's
// per-project section is stored: an absolute, cleaned path with symlinks
// resolved when the path exists.
func CanonicalProjectRoot(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return p
}

var branchPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// ValidateBranchTemplate requires the {name} placeholder (otherwise every
// workspace would get the same branch) and rejects any other placeholder.
func ValidateBranchTemplate(tmpl string) error {
	if strings.TrimSpace(tmpl) == "" {
		return errors.New("The template cannot be empty.")
	}
	hasName := false
	for _, ph := range branchPlaceholder.FindAllString(tmpl, -1) {
		if ph != "{name}" {
			return fmt.Errorf("Unknown placeholder %s. Supported: {name}.", ph)
		}
		hasName = true
	}
	if !hasName {
		return errors.New("The template must contain {name}, for example feature/{name}.")
	}
	return nil
}

// Validate checks the values of a section read from the config file (which may
// have been edited by hand). The error names the project and the key.
func (p UserProjectConfig) Validate(root string) error {
	invalid := func(key, hint string) error {
		return NewError(CategoryInput, 2, fmt.Sprintf("Invalid value for '%s' in the project config of %s.", key, root), hint, nil)
	}
	switch p.SDKManager {
	case "", SDKManagerAuto, SDKManagerFVM, SDKManagerPuro, SDKManagerNone:
	default:
		return invalid("sdk.manager", "Use auto, fvm, puro or none.")
	}
	switch p.UpdateLocalBase {
	case "", LocalBasePolicyAsk, LocalBasePolicyAll, LocalBasePolicyNone:
	default:
		return invalid("sync.update_local_base", "Use ask, always or never.")
	}
	if p.BranchTemplate != "" {
		if err := ValidateBranchTemplate(p.BranchTemplate); err != nil {
			return invalid("branch_template", err.Error())
		}
	}
	for selector, branch := range p.PackageBase {
		if strings.TrimSpace(selector) == "" || strings.TrimSpace(branch) == "" {
			return invalid("package_base", "Expected non-empty <selector>: <branch> pairs.")
		}
	}
	return nil
}

// IsEmpty reports whether the section decides nothing.
func (p UserProjectConfig) IsEmpty() bool {
	return len(p.Packages) == 0 && p.BaseBranch == "" && len(p.PackageBase) == 0 &&
		p.SDKManager == "" && p.UpdateLocalBase == "" && p.BranchTemplate == "" && len(p.CopyRootFiles) == 0
}

// ConfigSource says which layer decided a configuration value.
type ConfigSource string

const (
	// ConfigSourceFlag is an explicit CLI flag or MCP argument.
	ConfigSourceFlag ConfigSource = "flag"
	// ConfigSourceProject is the per-project section of the local flutree config
	// (`flutree config set --project <root> ...`).
	ConfigSourceProject ConfigSource = "project"
	// ConfigSourceGlobal is the global config (`flutree config set`).
	ConfigSourceGlobal ConfigSource = "global"
	// ConfigSourceDefault is the built-in default.
	ConfigSourceDefault ConfigSource = "default"
)

// ConfigSources maps a setting (packages, base_branch, package_base.<name>,
// branch, copy_root_files, sdk.manager, sync.update_local_base) to the layer
// that decided it.
type ConfigSources map[string]ConfigSource

// Setting names used as ConfigSources keys.
const (
	SettingPackages        = "packages"
	SettingBaseBranch      = "base_branch"
	SettingPackageBase     = "package_base"
	SettingBranch          = "branch"
	SettingCopyRootFiles   = "copy_root_files"
	SettingSDKManager      = "sdk.manager"
	SettingUpdateLocalBase = "sync.update_local_base"
)

// ConfigEntry is one setting with the layer that decided it.
type ConfigEntry struct {
	Key    string       `json:"key"`
	Value  string       `json:"value"`
	Source ConfigSource `json:"source"`
}

// ProfileValueOf reads one string value of the matching profile ("" without one).
func (p *ProjectConfig) ProfileValueOf(f func(*AppliedProfile) string) string {
	return p.profileOr(f)
}
