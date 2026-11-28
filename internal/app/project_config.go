package app

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// ProjectConfigPort reads the per-project section of the user's local config
// for a root repository. It returns (nil, nil) when the root has no section.
type ProjectConfigPort interface {
	LoadProjectConfig(repoRoot string) (*domain.ProjectConfig, error)
}

const settingBranchTemplate = "branch_template"

// GlobalConfigReader is the global config (`flutree config`) as the resolver
// sees it: a value plus whether it was set or is the built-in default.
type GlobalConfigReader interface {
	GetWithSource(key string) (string, domain.ConfigSource, error)
}

// ConfigResolver is the single place where configuration precedence is
// decided:
//
//	explicit flag / MCP argument > project section of the local config > global config > built-in default
//
// A flag counts as explicit when its value is not empty; callers must leave a
// value empty (not fill in a default) when the user did not give it.
type ConfigResolver struct {
	project ProjectConfigPort
	global  GlobalConfigReader
}

// NewConfigResolver builds the resolver. Either layer may be nil.
func NewConfigResolver(project ProjectConfigPort, global GlobalConfigReader) *ConfigResolver {
	return &ConfigResolver{project: project, global: global}
}

// Load reads the project section of repoRoot (nil when there is none).
func (r *ConfigResolver) Load(repoRoot string) (*domain.ProjectConfig, error) {
	if r == nil || r.project == nil || strings.TrimSpace(repoRoot) == "" {
		return nil, nil
	}
	return r.project.LoadProjectConfig(repoRoot)
}

// ResolvedSettings is the outcome of the resolution for one operation.
type ResolvedSettings struct {
	// Project is the section that took part (nil without one).
	Project *domain.ProjectConfig

	// Branch is the root branch input: the flag, else the rendered template,
	// else "" (the caller then uses its default feature/<name>).
	Branch string
	// BaseBranch is the root base branch: the flag, else the project, else "".
	BaseBranch string
	// PackageSelectors are the default packages from the project; they apply only
	// when the caller has no explicit selection. Relative paths are resolved
	// from the root repository.
	PackageSelectors []string
	// PackageBase holds the project's package bases (keys resolved like selectors);
	// an explicit per-package base always wins over it.
	PackageBase map[string]string
	// RootFiles are the copy_root_files patterns to use: the flags, else the project section.
	RootFiles []string
	// SDKManager and UpdateLocalBase are set only when the project decided them;
	// otherwise the global config applies as before.
	SDKManager      domain.SDKManager
	UpdateLocalBase string

	// Sources says which layer decided each value. Nil without a project section.
	Sources domain.ConfigSources
}

// ConfigFile returns the local config file holding the project section ("" without one).
func (s ResolvedSettings) ConfigFile() string {
	if s.Project == nil {
		return ""
	}
	return s.Project.Path
}

// ResolveCreate applies the precedence to the values of a create. input holds
// only what the user gave explicitly.
func (r *ConfigResolver) ResolveCreate(root domain.DiscoveredFlutterRepo, input domain.CreateInput) (ResolvedSettings, error) {
	pc, err := r.Load(root.RepoRoot)
	if err != nil {
		return ResolvedSettings{}, err
	}
	out := ResolvedSettings{Project: pc}
	if pc == nil {
		out.Branch = strings.TrimSpace(input.Branch)
		out.BaseBranch = strings.TrimSpace(input.BaseBranch)
		out.RootFiles = input.RootFiles
		return out, nil
	}
	sources := domain.ConfigSources{}
	out.Sources = sources

	// branch: flag > branch_template > default feature/<name>.
	switch {
	case strings.TrimSpace(input.Branch) != "":
		out.Branch, sources[domain.SettingBranch] = strings.TrimSpace(input.Branch), domain.ConfigSourceFlag
	case pc.BranchTemplate != "":
		out.Branch = strings.ReplaceAll(pc.BranchTemplate, "{name}", normalizeWorktreeName(input.Name))
		sources[domain.SettingBranch] = domain.ConfigSourceProject
	default:
		sources[domain.SettingBranch] = domain.ConfigSourceDefault
	}

	// base_branch: flag > project > default main.
	switch {
	case strings.TrimSpace(input.BaseBranch) != "":
		out.BaseBranch, sources[domain.SettingBaseBranch] = strings.TrimSpace(input.BaseBranch), domain.ConfigSourceFlag
	case pc.BaseBranch != "":
		out.BaseBranch, sources[domain.SettingBaseBranch] = pc.BaseBranch, domain.ConfigSourceProject
	default:
		sources[domain.SettingBaseBranch] = domain.ConfigSourceDefault
	}

	// packages: --no-package / flags > project > nothing chosen yet.
	switch {
	case input.NoPackage || len(input.PackageSelectors) > 0:
		sources[domain.SettingPackages] = domain.ConfigSourceFlag
	case len(pc.Packages) > 0:
		for _, sel := range pc.Packages {
			out.PackageSelectors = append(out.PackageSelectors, projectSelector(root.RepoRoot, sel))
		}
		sources[domain.SettingPackages] = domain.ConfigSourceProject
	default:
		sources[domain.SettingPackages] = domain.ConfigSourceDefault
	}

	out.PackageBase = projectPackageBase(root.RepoRoot, pc)
	r.fillShared(&out, pc, input.RootFiles)
	return out, nil
}

// ResolveAddRepo applies the precedence to the values of an add-repo: the keys
// that apply there are package_base, copy_root_files, sdk.manager and
// sync.update_local_base.
func (r *ConfigResolver) ResolveAddRepo(rootRepoRoot string, input domain.AddRepoInput) (ResolvedSettings, error) {
	pc, err := r.Load(rootRepoRoot)
	if err != nil {
		return ResolvedSettings{}, err
	}
	out := ResolvedSettings{Project: pc}
	if pc == nil {
		out.RootFiles = input.RootFiles
		return out, nil
	}
	out.Sources = domain.ConfigSources{}
	out.PackageBase = projectPackageBase(rootRepoRoot, pc)
	r.fillShared(&out, pc, input.RootFiles)
	return out, nil
}

// fillShared resolves the keys create and add-repo share.
func (r *ConfigResolver) fillShared(out *ResolvedSettings, pc *domain.ProjectConfig, flagRootFiles []string) {
	sources := out.Sources
	switch {
	case len(flagRootFiles) > 0:
		out.RootFiles, sources[domain.SettingCopyRootFiles] = flagRootFiles, domain.ConfigSourceFlag
	case len(pc.CopyRootFiles) > 0:
		out.RootFiles, sources[domain.SettingCopyRootFiles] = pc.CopyRootFiles, domain.ConfigSourceProject
	default:
		sources[domain.SettingCopyRootFiles] = domain.ConfigSourceDefault
	}

	// Only a value the project decided is carried on: otherwise the services keep
	// reading the global config at apply time, exactly as without a section.
	sdkValue, sdkSource := r.layered(sdkManagerKey, string(pc.SDKManager))
	sources[domain.SettingSDKManager] = sdkSource
	if sdkSource == domain.ConfigSourceProject {
		out.SDKManager = domain.SDKManager(sdkValue)
	}
	syncValue, syncSource := r.layered(updateLocalBaseKey, pc.UpdateLocalBase)
	sources[domain.SettingUpdateLocalBase] = syncSource
	if syncSource == domain.ConfigSourceProject {
		out.UpdateLocalBase = syncValue
	}
}

// markPackageBaseSource records, for one package, which layer decided its base
// branch: an explicit value (flag) or the project section.
func markPackageBaseSource(sources domain.ConfigSources, repo domain.DiscoveredFlutterRepo, explicit, fromFile map[string]string) {
	if sources == nil {
		return
	}
	key := domain.SettingPackageBase + "." + repo.Name
	if _, ok := lookupPackageBase(explicit, repo); ok {
		sources[key] = domain.ConfigSourceFlag
	} else if _, ok := lookupPackageBase(fromFile, repo); ok {
		sources[key] = domain.ConfigSourceProject
	}
}

// layered returns the project value when set, else the global layer's value
// and source (global or default).
func (r *ConfigResolver) layered(key, projectValue string) (string, domain.ConfigSource) {
	if projectValue != "" {
		return projectValue, domain.ConfigSourceProject
	}
	if r != nil && r.global != nil {
		if v, src, err := r.global.GetWithSource(key); err == nil {
			return v, src
		}
	}
	return "", domain.ConfigSourceDefault
}

// projectPackageBase returns the project's package bases with path-like keys made
// absolute (relative to the root repository).
func projectPackageBase(rootRepoRoot string, pc *domain.ProjectConfig) map[string]string {
	if len(pc.PackageBase) == 0 {
		return nil
	}
	out := make(map[string]string, len(pc.PackageBase))
	for key, branch := range pc.PackageBase {
		out[projectSelector(rootRepoRoot, key)] = branch
	}
	return out
}

// projectSelector resolves a selector stored in a project section: a relative path
// (./x, ../x, a/b) is relative to the root repository, "~" expands to the home
// directory and names stay as they are.
func projectSelector(rootRepoRoot, selector string) string {
	sel := strings.TrimSpace(selector)
	if !looksLikePath(sel) || strings.HasPrefix(sel, "~") || filepath.IsAbs(sel) {
		return sel
	}
	return filepath.Clean(filepath.Join(rootRepoRoot, sel))
}

// lookupPackageBase finds repo's base branch in a selector-keyed map.
func lookupPackageBase(bases map[string]string, repo domain.DiscoveredFlutterRepo) (string, bool) {
	for _, key := range []string{repo.Name, repo.PackageName, repo.RepoRoot} {
		if key == "" {
			continue
		}
		if v, ok := bases[key]; ok && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	for key, v := range bases {
		if looksLikePath(key) && filepath.Clean(key) == filepath.Clean(repo.RepoRoot) && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	return "", false
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Get returns the effective value of key, with its source. Without a project
// root it is the global config; with one the project section is consulted first.
// Project-only keys (packages, base_branch, package_base[.<selector>],
// branch_template, copy_root_files) need a project root.
func (r *ConfigResolver) Get(key, projectRoot string) (string, domain.ConfigSource, error) {
	k := strings.TrimSpace(key)
	var pc *domain.ProjectConfig
	if strings.TrimSpace(projectRoot) != "" {
		var err error
		if pc, err = r.Load(projectRoot); err != nil {
			return "", "", err
		}
	}
	if pc != nil {
		switch k {
		case sdkManagerKey:
			if pc.SDKManager != "" {
				return string(pc.SDKManager), domain.ConfigSourceProject, nil
			}
		case updateLocalBaseKey:
			if pc.UpdateLocalBase != "" {
				return pc.UpdateLocalBase, domain.ConfigSourceProject, nil
			}
		}
	}
	if sel, ok := strings.CutPrefix(k, settingPackageBasePrefix); ok && sel != "" {
		if pc != nil {
			return projectOnly(pc, pc.PackageBase[sel])
		}
		return "", domain.ConfigSourceDefault, nil
	}
	switch k {
	case domain.SettingPackages:
		return projectOnly(pc, strings.Join(pcPackages(pc), ","))
	case domain.SettingBaseBranch:
		return projectOnly(pc, pcBase(pc))
	case settingBranchTemplate:
		return projectOnly(pc, pcTemplate(pc))
	case domain.SettingCopyRootFiles:
		return projectOnly(pc, strings.Join(pcCopy(pc), ","))
	case domain.SettingPackageBase:
		parts := []string{}
		if pc != nil {
			for _, key := range sortedKeys(pc.PackageBase) {
				parts = append(parts, key+"="+pc.PackageBase[key])
			}
		}
		return projectOnly(pc, strings.Join(parts, ","))
	}
	if r == nil || r.global == nil {
		return "", "", unsupportedKeyError(key)
	}
	return r.global.GetWithSource(k)
}

func projectOnly(pc *domain.ProjectConfig, value string) (string, domain.ConfigSource, error) {
	if pc != nil && value != "" {
		return value, domain.ConfigSourceProject, nil
	}
	return "", domain.ConfigSourceDefault, nil
}

func pcPackages(pc *domain.ProjectConfig) []string {
	if pc == nil {
		return nil
	}
	return pc.Packages
}

func pcBase(pc *domain.ProjectConfig) string {
	if pc == nil {
		return ""
	}
	return pc.BaseBranch
}

func pcTemplate(pc *domain.ProjectConfig) string {
	if pc == nil {
		return ""
	}
	return pc.BranchTemplate
}

func pcCopy(pc *domain.ProjectConfig) []string {
	if pc == nil {
		return nil
	}
	return pc.CopyRootFiles
}
