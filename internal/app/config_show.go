package app

import (
	"sort"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

var globalShowKeys = []string{scopeRootKey, workspaceGenerateKey, sdkManagerKey, staleDaysKey, updateLocalBaseKey, createBaseSourceKey, profileSourceKey}

// Show returns every effective value with its source. Without root only the
// global keys appear; with a root the project section and the matching team
// profile take part, with the precedence section > profile > global > default.
// Keys nobody decided (and that have no built-in default) are left out.
func (p *ProjectConfigService) Show(root string) (domain.ConfigShowResult, error) {
	canon := ""
	if strings.TrimSpace(root) != "" {
		canon = domain.CanonicalProjectRoot(root)
	}
	out := domain.ConfigShowResult{Schema: domain.ConfigShowSchema, Project: canon, Settings: []domain.ConfigEntry{}}
	add := func(key, value string, source domain.ConfigSource) {
		if value == "" && source == domain.ConfigSourceDefault && !isGlobalShowKey(key) {
			return
		}
		out.Settings = append(out.Settings, domain.ConfigEntry{Key: key, Value: value, Source: source})
	}
	for _, key := range globalShowKeys {
		value, source, err := p.resolver.Get(key, canon)
		if err != nil {
			return domain.ConfigShowResult{}, err
		}
		add(key, value, source)
	}
	if canon == "" {
		return out, nil
	}
	pc, err := p.resolver.Load(canon)
	if err != nil {
		return domain.ConfigShowResult{}, err
	}
	out.Profile = pc.ProfileName()
	for _, key := range []string{domain.SettingPackages, domain.SettingBaseBranch, settingBranchTemplate, settingBranchPattern, domain.SettingCopyRootFiles} {
		value, source, err := p.resolver.Get(key, canon)
		if err != nil {
			return domain.ConfigShowResult{}, err
		}
		add(key, value, source)
	}
	// package_base: one entry per selector; the user's section wins over the profile.
	bases := map[string]domain.ConfigEntry{}
	if pc != nil {
		for sel, branch := range pc.ProfilePackageBase() {
			bases[sel] = domain.ConfigEntry{Key: settingPackageBasePrefix + sel, Value: branch, Source: domain.ProfileSource(pc.ProfileName())}
		}
		for sel, branch := range pc.PackageBase {
			bases[sel] = domain.ConfigEntry{Key: settingPackageBasePrefix + sel, Value: branch, Source: domain.ConfigSourceProject}
		}
	}
	for _, sel := range sortedEntryKeys(bases) {
		out.Settings = append(out.Settings, bases[sel])
	}
	// Profile-only keys: nothing else can decide them.
	if pc != nil && pc.Profile != nil {
		src := domain.ProfileSource(pc.ProfileName())
		add("hub", pc.Profile.Hub, src)
		if lr := pc.Profile.LinkRemote; lr != nil {
			if lr.ViaHub != nil {
				add("link_remote.via_hub", strconv.FormatBool(*lr.ViaHub), src)
			}
			add("link_remote.on_unpushed", lr.OnUnpushed, src)
			add("link_remote.on_conflict", lr.OnConflict, src)
			add("link_remote.package_overrides", lr.PackageOverrides, src)
			if lr.RootOnlyGraph != nil {
				add("link_remote.root_only_graph", strconv.FormatBool(*lr.RootOnlyGraph), src)
			}
		}
	}
	sort.SliceStable(out.Settings, func(i, j int) bool { return out.Settings[i].Key < out.Settings[j].Key })
	return out, nil
}

func isGlobalShowKey(key string) bool {
	for _, k := range globalShowKeys {
		if k == key {
			return true
		}
	}
	return false
}

func sortedEntryKeys(m map[string]domain.ConfigEntry) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
