package app

import (
	"sort"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// ProjectConfigPort reads the per-project section of the user's local config
// for a root repository. It returns (nil, nil) when the root has no section.
type ProjectConfigPort interface {
	LoadProjectConfig(repoRoot string) (*domain.ProjectConfig, error)
}

const (
	settingBranchTemplate = "branch_template"
	settingBranchPattern  = "branch_pattern"
)

// GlobalConfigReader is the global config (`flutree config`) as the resolver
// sees it: a value plus whether it was set or is the built-in default.
type GlobalConfigReader interface {
	GetWithSource(key string) (string, domain.ConfigSource, error)
}

// ConfigResolver is the single place where configuration precedence is
// decided:
//
//	explicit flag / MCP argument > project section of the local config > matching team profile > global config > built-in default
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
	// Project is the section and/or team profile that took part (nil without either).
	Project *domain.ProjectConfig
	// Profile is the name of the team profile that matched the root repository ("" without one).
	Profile string

	// Branch is the root branch input: the flag, else the rendered template,
	// else "" (the caller then uses its default feature/<name>).
	Branch string
	// BranchPattern is the regular expression every branch must match ("" for
	// none) and BranchPatternSource the layer that decided it.
	BranchPattern       string
	BranchPatternSource domain.ConfigSource
	// BaseBranch is the root base branch: the flag, else the project, else "".
	BaseBranch string
	// PackageSelectors are the default packages from the project; they apply only
	// when the caller has no explicit selection. Relative paths are resolved
	// from the root repository.
	PackageSelectors []string
	// PackageBase holds the project's package bases (keys resolved like selectors);
	// an explicit per-package base always wins over it.
	PackageBase map[string]string
	// ProfilePackageBase holds the matching profile's package bases; they rank
	// below PackageBase (the user's own section) for the same package.
	ProfilePackageBase map[string]string
	// RootFiles are the copy_root_files patterns to use: the flags, else the project section.
	RootFiles []string
	// SDKManager and UpdateLocalBase are set only when the project section or the profile decided them;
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
	out := ResolvedSettings{Project: pc, Profile: pc.ProfileName()}
	values := domain.BranchTemplateValues{Name: input.Name, Ticket: input.Ticket, Desc: input.Desc}
	if pc == nil {
		out.Branch = strings.TrimSpace(input.Branch)
		if out.Branch == "" && strings.TrimSpace(input.BranchTemplate) != "" {
			if out.Branch, err = domain.ExpandBranchTemplate(strings.TrimSpace(input.BranchTemplate), values); err != nil {
				return ResolvedSettings{}, err
			}
		}
		out.BaseBranch = strings.TrimSpace(input.BaseBranch)
		out.RootFiles = input.RootFiles
		return out, nil
	}
	sources := domain.ConfigSources{}
	out.Sources = sources

	// branch: flag > --branch-template > branch_template (section, then profile) > default feature/<name>.
	tmpl, tmplSource := pc.EffBranchTemplate()
	if flagTmpl := strings.TrimSpace(input.BranchTemplate); flagTmpl != "" {
		tmpl, tmplSource = flagTmpl, domain.ConfigSourceFlag
	}
	switch {
	case strings.TrimSpace(input.Branch) != "":
		out.Branch, sources[domain.SettingBranch] = strings.TrimSpace(input.Branch), domain.ConfigSourceFlag
	case tmpl != "":
		if out.Branch, err = domain.ExpandBranchTemplate(tmpl, values); err != nil {
			return ResolvedSettings{}, err
		}
		sources[domain.SettingBranch] = tmplSource
	default:
		sources[domain.SettingBranch] = domain.ConfigSourceDefault
	}
	out.BranchPattern, out.BranchPatternSource = pc.EffBranchPattern()

	// base_branch: flag > section > profile > default main.
	base, baseSource := pc.EffBaseBranch()
	switch {
	case strings.TrimSpace(input.BaseBranch) != "":
		out.BaseBranch, sources[domain.SettingBaseBranch] = strings.TrimSpace(input.BaseBranch), domain.ConfigSourceFlag
	case base != "":
		out.BaseBranch, sources[domain.SettingBaseBranch] = base, baseSource
	default:
		sources[domain.SettingBaseBranch] = domain.ConfigSourceDefault
	}

	// packages: --no-package / flags > section > profile > nothing chosen yet.
	packages, packagesSource := pc.EffPackages()
	switch {
	case input.NoPackage || len(input.PackageSelectors) > 0:
		sources[domain.SettingPackages] = domain.ConfigSourceFlag
	case len(packages) > 0:
		for _, sel := range packages {
			out.PackageSelectors = append(out.PackageSelectors, projectSelector(root.RepoRoot, sel))
		}
		sources[domain.SettingPackages] = packagesSource
	default:
		sources[domain.SettingPackages] = domain.ConfigSourceDefault
	}

	out.PackageBase = projectPackageBase(root.RepoRoot, pc)
	out.ProfilePackageBase = pc.ResolvedProfilePackageBase(root.RepoRoot)
	r.fillShared(&out, pc, input.RootFiles, input.RootFilesGiven)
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
	out := ResolvedSettings{Project: pc, Profile: pc.ProfileName()}
	if pc == nil {
		out.RootFiles = input.RootFiles
		return out, nil
	}
	out.Sources = domain.ConfigSources{}
	out.BranchPattern, out.BranchPatternSource = pc.EffBranchPattern()
	out.PackageBase = projectPackageBase(rootRepoRoot, pc)
	out.ProfilePackageBase = pc.ResolvedProfilePackageBase(rootRepoRoot)
	r.fillShared(&out, pc, input.RootFiles, input.RootFilesGiven)
	return out, nil
}

// fillShared resolves the keys create and add-repo share.
func (r *ConfigResolver) fillShared(out *ResolvedSettings, pc *domain.ProjectConfig, flagRootFiles []string, flagGiven bool) {
	sources := out.Sources
	files, filesSource := pc.EffCopyRootFiles()
	switch {
	case flagGiven || len(flagRootFiles) > 0:
		out.RootFiles, sources[domain.SettingCopyRootFiles] = flagRootFiles, domain.ConfigSourceFlag
	case len(files) > 0:
		out.RootFiles, sources[domain.SettingCopyRootFiles] = files, filesSource
	default:
		sources[domain.SettingCopyRootFiles] = domain.ConfigSourceDefault
	}

	// Only a value the project section or the profile decided is carried on:
	// otherwise the services keep reading the global config at apply time,
	// exactly as without a section.
	sdkValue, sdkSource := r.layered(sdkManagerKey, pc, string(pc.SDKManager), profileValue(pc, func(a *domain.AppliedProfile) string { return string(a.SDKManager()) }))
	sources[domain.SettingSDKManager] = sdkSource
	if decidedAbove(sdkSource) {
		out.SDKManager = domain.SDKManager(sdkValue)
	}
	syncValue, syncSource := r.layered(updateLocalBaseKey, pc, pc.UpdateLocalBase, profileValue(pc, func(a *domain.AppliedProfile) string { return a.UpdateLocalBase() }))
	sources[domain.SettingUpdateLocalBase] = syncSource
	if decidedAbove(syncSource) {
		out.UpdateLocalBase = syncValue
	}
}

// profileValue reads one value of the matching profile ("" without one).
func profileValue(pc *domain.ProjectConfig, f func(*domain.AppliedProfile) string) string {
	return pc.ProfileValueOf(f)
}

// decidedAbove reports whether a layer above the global config decided a value.
func decidedAbove(source domain.ConfigSource) bool {
	return source != domain.ConfigSourceGlobal && source != domain.ConfigSourceDefault && source != ""
}

// markPackageBaseSource records, for one package, which layer decided its base
// branch: an explicit value (flag) or the project section.
func markPackageBaseSource(sources domain.ConfigSources, repo domain.DiscoveredFlutterRepo, explicit, fromFile map[string]string, fromProfile ...profileBases) {
	if sources == nil {
		return
	}
	key := domain.SettingPackageBase + "." + repo.Name
	if _, ok := lookupPackageBase(explicit, repo); ok {
		sources[key] = domain.ConfigSourceFlag
	} else if _, ok := lookupPackageBase(fromFile, repo); ok {
		sources[key] = domain.ConfigSourceProject
	} else if len(fromProfile) > 0 {
		if _, ok := lookupPackageBase(fromProfile[0].bases, repo); ok {
			sources[key] = domain.ProfileSource(fromProfile[0].name)
		}
	}
}

// profileBases is the package base map of the matching profile with its name.
type profileBases struct {
	name  string
	bases map[string]string
}

// layered returns the project section's value when set, else the matching
// profile's, else the global layer's value and source (global or default).
func (r *ConfigResolver) layered(key string, pc *domain.ProjectConfig, projectValue, profileVal string) (string, domain.ConfigSource) {
	if projectValue != "" {
		return projectValue, domain.ConfigSourceProject
	}
	if profileVal != "" {
		return profileVal, domain.ProfileSource(pc.ProfileName())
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
	return pc.ResolvedPackageBase(rootRepoRoot)
}

// projectSelector resolves a selector stored in a project section; see
// domain.ProjectSelector.
func projectSelector(rootRepoRoot, selector string) string {
	return domain.ProjectSelector(rootRepoRoot, selector)
}

// lookupPackageBase finds repo's base branch in a selector-keyed map.
func lookupPackageBase(bases map[string]string, repo domain.DiscoveredFlutterRepo) (string, bool) {
	return domain.LookupPackageBase(bases, repo)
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
// root it is the global config; with one the project section is consulted
// first, then the matching team profile (source profile:<name>), then the
// global config. Project-only keys (packages, base_branch,
// package_base[.<selector>], branch_template, branch_pattern, copy_root_files) need a project
// root.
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
			if v, src := pc.EffSDKManager(); v != "" {
				return string(v), src, nil
			}
		case updateLocalBaseKey:
			if v, src := pc.EffUpdateLocalBase(); v != "" {
				return v, src, nil
			}
		case staleDaysKey:
			if d := pc.Profile.StaleDaysOf(); d > 0 {
				return strconv.Itoa(d), domain.ProfileSource(pc.ProfileName()), nil
			}
		}
	}
	if sel, ok := strings.CutPrefix(k, settingPackageBasePrefix); ok && sel != "" {
		if pc != nil {
			if v := pc.PackageBase[sel]; v != "" {
				return v, domain.ConfigSourceProject, nil
			}
			if v := pc.ProfilePackageBase()[sel]; v != "" {
				return v, domain.ProfileSource(pc.ProfileName()), nil
			}
		}
		return "", domain.ConfigSourceDefault, nil
	}
	switch k {
	case domain.SettingPackages:
		v, src := pc.EffPackages()
		return layerOnly(strings.Join(v, ","), src)
	case domain.SettingBaseBranch:
		v, src := pc.EffBaseBranch()
		return layerOnly(v, src)
	case settingBranchTemplate:
		v, src := pc.EffBranchTemplate()
		return layerOnly(v, src)
	case settingBranchPattern:
		v, src := pc.EffBranchPattern()
		return layerOnly(v, src)
	case domain.SettingCopyRootFiles:
		v, src := pc.EffCopyRootFiles()
		return layerOnly(strings.Join(v, ","), src)
	case domain.SettingPackageBase:
		if pc == nil {
			return "", domain.ConfigSourceDefault, nil
		}
		merged := map[string]string{}
		for key, v := range pc.ProfilePackageBase() {
			merged[key] = v
		}
		src := domain.ConfigSourceDefault
		if len(merged) > 0 {
			src = domain.ProfileSource(pc.ProfileName())
		}
		if len(pc.PackageBase) > 0 {
			src = domain.ConfigSourceProject
			for key, v := range pc.PackageBase {
				merged[key] = v
			}
		}
		parts := []string{}
		for _, key := range sortedKeys(merged) {
			parts = append(parts, key+"="+merged[key])
		}
		return layerOnly(strings.Join(parts, ","), src)
	}
	if r == nil || r.global == nil {
		return "", "", unsupportedKeyError(key)
	}
	return r.global.GetWithSource(k)
}

// layerOnly returns value with the layer that decided it, or the default
// source when nothing was set.
func layerOnly(value string, source domain.ConfigSource) (string, domain.ConfigSource, error) {
	if value == "" {
		return "", domain.ConfigSourceDefault, nil
	}
	return value, source, nil
}
