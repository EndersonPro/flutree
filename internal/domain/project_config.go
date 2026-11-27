package domain

// ProjectConfigFileName is the per-project configuration file, committed at the
// top level of the root repository.
const ProjectConfigFileName = ".flutree.yaml"

// ProjectConfig is the parsed content of .flutree.yaml. Every field is
// optional; an unset field (empty string, nil slice or map) means "the file
// does not decide this value".
type ProjectConfig struct {
	// Path is the absolute path of the file that was read.
	Path    string
	Version int
	// Packages is the default package selection (selectors: names, package
	// names or paths; relative paths resolve from the root repository).
	Packages []string
	// BaseBranch is the base branch of the root repository.
	BaseBranch string
	// PackageBase maps a package selector to its base branch.
	PackageBase map[string]string
	// SDKManager is sdk.manager.
	SDKManager SDKManager
	// UpdateLocalBase is sync.update_local_base (ask | always | never).
	UpdateLocalBase string
	// BranchTemplate names the new branch, for example "feature/{name}".
	BranchTemplate string
	// CopyRootFiles are the extra root file patterns to copy.
	CopyRootFiles []string
	// HasLinkRemote reports that the reserved link_remote key was present. It
	// is validated and otherwise ignored until it is implemented.
	HasLinkRemote bool
	// Warnings lists non-fatal findings, such as unknown keys.
	Warnings []string
}

// ConfigSource says which layer decided a configuration value.
type ConfigSource string

const (
	// ConfigSourceFlag is an explicit CLI flag or MCP argument.
	ConfigSourceFlag ConfigSource = "flag"
	// ConfigSourceProject is the project's .flutree.yaml.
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
