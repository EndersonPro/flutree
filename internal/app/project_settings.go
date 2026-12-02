package app

import (
	"os"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// settingPackageBasePrefix prefixes the per-package base branch keys:
// package_base.<selector> (a package name or a path) holds one base branch.
const settingPackageBasePrefix = domain.SettingPackageBase + "."

const projectKeysHint = "Per-project keys: packages, base_branch, package_base.<selector>, sdk.manager, sync.update_local_base, branch_template, branch_pattern, copy_root_files."

// ConfigEntry is one setting with the layer that decided it.
type ConfigEntry = domain.ConfigEntry

// ProjectConfigService is the config service plus the resolver that reads a
// key with its deciding layer. It is what front ends that need both the
// global and the per-project operations (the MCP server) hold.
type ProjectConfigService struct {
	*ConfigService
	resolver *ConfigResolver
}

// NewProjectConfigService wraps service; resolver decides project-aware reads.
func NewProjectConfigService(service *ConfigService, resolver *ConfigResolver) *ProjectConfigService {
	return &ProjectConfigService{ConfigService: service, resolver: resolver}
}

// GetProject reads key for the project root with the layer that decided it,
// exactly like `config get --project`.
func (p *ProjectConfigService) GetProject(key, root string) (string, domain.ConfigSource, error) {
	return p.resolver.Get(key, domain.CanonicalProjectRoot(root))
}

func unsupportedProjectKeyError(key string) error {
	return domain.NewError(domain.CategoryInput, 2, "Unsupported per-project key '"+strings.TrimSpace(key)+"'.", projectKeysHint, nil)
}

// splitList parses a comma-separated list; empty items are an input error.
func splitList(key, value string) ([]string, error) {
	var out []string
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			return nil, domain.NewError(domain.CategoryInput, 2, "Invalid value for "+key+".", "Use a comma-separated list of non-empty values.", nil)
		}
		out = append(out, item)
	}
	return out, nil
}

func requireNonEmpty(key, value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for "+key+".", "Expected a non-empty value; use `config unset --project <root> "+key+"` to remove it.", nil)
	}
	return v, nil
}

// SetProject stores one per-project value in the local config and returns the
// normalized stored value (lists comma-joined). root must be an existing
// directory; it is stored as its canonical absolute path.
func (s *ConfigService) SetProject(root, key, value string) (string, error) {
	canon, err := existingProjectRoot(root)
	if err != nil {
		return "", err
	}
	k := strings.TrimSpace(key)
	var pc domain.UserProjectConfig
	doc, err := s.config.Load()
	if err != nil {
		return "", err
	}
	pc = doc.Projects[canon]
	pc.PackageBase = cloneStringMap(pc.PackageBase)

	var stored string
	switch {
	case k == domain.SettingPackages:
		list, err := splitList(k, value)
		if err != nil {
			return "", err
		}
		pc.Packages, stored = list, strings.Join(list, ",")
	case k == domain.SettingCopyRootFiles:
		list, err := splitList(k, value)
		if err != nil {
			return "", err
		}
		pc.CopyRootFiles, stored = list, strings.Join(list, ",")
	case k == domain.SettingBaseBranch:
		if stored, err = requireNonEmpty(k, value); err != nil {
			return "", err
		}
		pc.BaseBranch = stored
	case k == domain.SettingPackageBase:
		return "", domain.NewError(domain.CategoryInput, 2, "package_base needs a package selector.", "Use package_base.<selector>, for example: config set --project <root> package_base.core develop.", nil)
	case strings.HasPrefix(k, settingPackageBasePrefix):
		selector := strings.TrimSpace(strings.TrimPrefix(k, settingPackageBasePrefix))
		if selector == "" {
			return "", domain.NewError(domain.CategoryInput, 2, "package_base needs a package selector.", "Use package_base.<selector>.", nil)
		}
		if stored, err = requireNonEmpty(k, value); err != nil {
			return "", err
		}
		if pc.PackageBase == nil {
			pc.PackageBase = map[string]string{}
		}
		pc.PackageBase[selector] = stored
	case k == sdkManagerKey:
		manager, err := parseSDKManager(value)
		if err != nil {
			return "", err
		}
		pc.SDKManager, stored = manager, string(manager)
	case k == updateLocalBaseKey:
		if stored, err = parseLocalBasePolicy(value); err != nil {
			return "", err
		}
		pc.UpdateLocalBase = stored
	case k == settingBranchTemplate:
		stored = strings.TrimSpace(value)
		if err := domain.ValidateBranchTemplate(stored); err != nil {
			return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for branch_template.", err.Error(), nil)
		}
		pc.BranchTemplate = stored
	case k == settingBranchPattern:
		stored = strings.TrimSpace(value)
		if err := domain.ValidateBranchPattern(stored); err != nil {
			return "", domain.NewError(domain.CategoryInput, 2, "Invalid value for branch_pattern.", err.Error(), nil)
		}
		pc.BranchPattern = stored
	default:
		return "", unsupportedProjectKeyError(key)
	}

	if doc.Version == 0 {
		doc.Version = 1
	}
	if doc.Projects == nil {
		doc.Projects = map[string]domain.UserProjectConfig{}
	}
	doc.Projects[canon] = pc
	if err := s.config.Save(doc); err != nil {
		return "", err
	}
	return stored, nil
}

// UnsetProject removes one per-project key, or the whole section when key is
// empty. Removing something that is not set succeeds.
func (s *ConfigService) UnsetProject(root, key string) error {
	canon := domain.CanonicalProjectRoot(root)
	if canon == "" {
		return domain.NewError(domain.CategoryInput, 2, "Project root is required.", "Pass the root repository with --project <root>.", nil)
	}
	doc, err := s.config.Load()
	if err != nil {
		return err
	}
	pc, ok := doc.Projects[canon]
	if !ok {
		if k := strings.TrimSpace(key); k != "" && !isProjectKey(k) {
			return unsupportedProjectKeyError(key)
		}
		return nil
	}
	pc.PackageBase = cloneStringMap(pc.PackageBase)
	switch k := strings.TrimSpace(key); {
	case k == "":
		pc = domain.UserProjectConfig{}
	case k == domain.SettingPackages:
		pc.Packages = nil
	case k == domain.SettingCopyRootFiles:
		pc.CopyRootFiles = nil
	case k == domain.SettingBaseBranch:
		pc.BaseBranch = ""
	case k == domain.SettingPackageBase:
		pc.PackageBase = nil
	case strings.HasPrefix(k, settingPackageBasePrefix) && len(k) > len(settingPackageBasePrefix):
		delete(pc.PackageBase, strings.TrimSpace(strings.TrimPrefix(k, settingPackageBasePrefix)))
	case k == sdkManagerKey:
		pc.SDKManager = ""
	case k == updateLocalBaseKey:
		pc.UpdateLocalBase = ""
	case k == settingBranchTemplate:
		pc.BranchTemplate = ""
	case k == settingBranchPattern:
		pc.BranchPattern = ""
	default:
		return unsupportedProjectKeyError(key)
	}
	if pc.IsEmpty() {
		delete(doc.Projects, canon)
	} else {
		doc.Projects[canon] = pc
	}
	if len(doc.Projects) == 0 {
		doc.Projects = nil
	}
	return s.config.Save(doc)
}

func isProjectKey(k string) bool {
	switch k {
	case domain.SettingPackages, domain.SettingCopyRootFiles, domain.SettingBaseBranch, domain.SettingPackageBase,
		sdkManagerKey, updateLocalBaseKey, settingBranchTemplate, settingBranchPattern:
		return true
	}
	return strings.HasPrefix(k, settingPackageBasePrefix) && len(k) > len(settingPackageBasePrefix)
}

// ProjectSettings lists the keys the project section of root sets, sorted by
// key. Lists are comma-joined; package_base has one entry per selector.
func (s *ConfigService) ProjectSettings(root string) ([]ConfigEntry, error) {
	canon := domain.CanonicalProjectRoot(root)
	doc, err := s.config.Load()
	if err != nil {
		return nil, err
	}
	pc := doc.Projects[canon]
	out := []ConfigEntry{}
	add := func(key, value string) {
		if value != "" {
			out = append(out, ConfigEntry{Key: key, Value: value, Source: domain.ConfigSourceProject})
		}
	}
	add(domain.SettingPackages, strings.Join(pc.Packages, ","))
	add(domain.SettingBaseBranch, pc.BaseBranch)
	for _, sel := range sortedKeys(pc.PackageBase) {
		add(settingPackageBasePrefix+sel, pc.PackageBase[sel])
	}
	add(sdkManagerKey, string(pc.SDKManager))
	add(updateLocalBaseKey, pc.UpdateLocalBase)
	add(settingBranchTemplate, pc.BranchTemplate)
	add(settingBranchPattern, pc.BranchPattern)
	add(domain.SettingCopyRootFiles, strings.Join(pc.CopyRootFiles, ","))
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// ProjectRoots returns the roots that have a project section, sorted.
func (s *ConfigService) ProjectRoots() ([]string, error) {
	doc, err := s.config.Load()
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(doc.Projects))
	for root := range doc.Projects {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	return roots, nil
}

// GlobalSettings lists every global key with its effective value and source.
func (s *ConfigService) GlobalSettings() ([]ConfigEntry, error) {
	keys := []string{scopeRootKey, workspaceGenerateKey, sdkManagerKey, staleDaysKey, updateLocalBaseKey, createBaseSourceKey}
	out := make([]ConfigEntry, 0, len(keys))
	for _, key := range keys {
		value, source, err := s.GetWithSource(key)
		if err != nil {
			return nil, err
		}
		out = append(out, ConfigEntry{Key: key, Value: value, Source: source})
	}
	return out, nil
}

func existingProjectRoot(root string) (string, error) {
	canon := domain.CanonicalProjectRoot(root)
	if canon == "" {
		return "", domain.NewError(domain.CategoryInput, 2, "Project root is required.", "Pass the root repository with --project <root>.", nil)
	}
	info, err := os.Stat(canon)
	if err != nil || !info.IsDir() {
		return "", domain.NewError(domain.CategoryInput, 2, "Project root does not exist or is not a directory.", canon, err)
	}
	return canon, nil
}

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
