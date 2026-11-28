package app

import (
	"reflect"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeProjectPort struct{ pc *domain.ProjectConfig }

func (f fakeProjectPort) LoadProjectConfig(string) (*domain.ProjectConfig, error) { return f.pc, nil }

func acmeApplied() *domain.AppliedProfile {
	yes := true
	return &domain.AppliedProfile{Name: "acme", Profile: domain.Profile{
		Match:          domain.ProfileMatch{Origin: "github.com/acme/app"},
		Packages:       []string{"core"},
		BaseBranch:     "develop",
		PackageBase:    map[string]string{"core": "develop"},
		Hub:            "acme_hub",
		BranchTemplate: "feature/{name}",
		SDK:            &domain.ProfileSDK{Manager: domain.SDKManagerFVM},
		Sync:           &domain.ProfileSync{UpdateLocalBase: domain.LocalBasePolicyNone},
		CopyRootFiles:  []string{".env.team"},
		LinkRemote:     &domain.ProfileLinkRemote{ViaHub: &yes},
		Cleanup:        &domain.ProfileCleanup{StaleDays: 14},
	}}
}

func TestResolveCreateUsesTheProfileWhenNothingAboveDecides(t *testing.T) {
	r := NewConfigResolver(fakeProjectPort{&domain.ProjectConfig{Path: "/cfg.json", Profile: acmeApplied()}}, nil)
	got, err := r.ResolveCreate(domain.DiscoveredFlutterRepo{RepoRoot: "/code/app"}, domain.CreateInput{Name: "login"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Profile != "acme" || got.Branch != "feature/login" || got.BaseBranch != "develop" ||
		!reflect.DeepEqual(got.PackageSelectors, []string{"core"}) || !reflect.DeepEqual(got.RootFiles, []string{".env.team"}) ||
		got.SDKManager != domain.SDKManagerFVM || got.UpdateLocalBase != domain.LocalBasePolicyNone {
		t.Fatalf("resolved = %+v", got)
	}
	want := domain.ConfigSources{
		domain.SettingBranch: "profile:acme", domain.SettingBaseBranch: "profile:acme", domain.SettingPackages: "profile:acme",
		domain.SettingCopyRootFiles: "profile:acme", domain.SettingSDKManager: "profile:acme", domain.SettingUpdateLocalBase: "profile:acme",
	}
	if !reflect.DeepEqual(got.Sources, want) {
		t.Fatalf("sources = %v, want %v", got.Sources, want)
	}
	if got.ConfigFile() != "/cfg.json" || got.ProfilePackageBase["core"] != "develop" {
		t.Fatalf("config file %q, profile bases %v", got.ConfigFile(), got.ProfilePackageBase)
	}
}

func TestResolveCreatePrecedenceFlagsThenUserSectionThenProfile(t *testing.T) {
	pc := &domain.ProjectConfig{
		Path:              "/cfg.json",
		UserProjectConfig: domain.UserProjectConfig{BaseBranch: "release", SDKManager: domain.SDKManagerPuro},
		Profile:           acmeApplied(),
	}
	r := NewConfigResolver(fakeProjectPort{pc}, nil)
	got, err := r.ResolveCreate(domain.DiscoveredFlutterRepo{RepoRoot: "/code/app"}, domain.CreateInput{Name: "login", Branch: "my/branch"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "my/branch" || got.Sources[domain.SettingBranch] != domain.ConfigSourceFlag {
		t.Errorf("a flag wins: %q (%s)", got.Branch, got.Sources[domain.SettingBranch])
	}
	if got.BaseBranch != "release" || got.Sources[domain.SettingBaseBranch] != domain.ConfigSourceProject {
		t.Errorf("the user section beats the profile: %q (%s)", got.BaseBranch, got.Sources[domain.SettingBaseBranch])
	}
	if got.SDKManager != domain.SDKManagerPuro || got.Sources[domain.SettingSDKManager] != domain.ConfigSourceProject {
		t.Errorf("sdk: %q (%s)", got.SDKManager, got.Sources[domain.SettingSDKManager])
	}
	if got.Sources[domain.SettingPackages] != "profile:acme" {
		t.Errorf("packages still come from the profile: %s", got.Sources[domain.SettingPackages])
	}
}

func TestResolveCreateWithoutProfileOrSectionIsUnchanged(t *testing.T) {
	r := NewConfigResolver(fakeProjectPort{nil}, nil)
	got, err := r.ResolveCreate(domain.DiscoveredFlutterRepo{RepoRoot: "/code/app"}, domain.CreateInput{Name: "login", BaseBranch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Profile != "" || got.Project != nil || got.Sources != nil || got.BaseBranch != "main" || got.Branch != "" {
		t.Fatalf("resolved = %+v", got)
	}
}

func TestResolverGetReportsTheProfileLayer(t *testing.T) {
	pc := &domain.ProjectConfig{UserProjectConfig: domain.UserProjectConfig{BaseBranch: "release"}, Profile: acmeApplied()}
	r := NewConfigResolver(fakeProjectPort{pc}, nil)
	for key, want := range map[string]struct {
		value  string
		source domain.ConfigSource
	}{
		"base_branch":            {"release", domain.ConfigSourceProject},
		"branch_template":        {"feature/{name}", "profile:acme"},
		"sdk.manager":            {"fvm", "profile:acme"},
		"sync.update_local_base": {"never", "profile:acme"},
		"cleanup.stale_days":     {"14", "profile:acme"},
		"package_base.core":      {"develop", "profile:acme"},
		"package_base":           {"core=develop", "profile:acme"},
		"copy_root_files":        {".env.team", "profile:acme"},
	} {
		value, source, err := r.Get(key, "/code/app")
		if err != nil || value != want.value || source != want.source {
			t.Errorf("%s = %q (%s), %v; want %q (%s)", key, value, source, err, want.value, want.source)
		}
	}
}

func TestConfigShowListsEverySettingWithItsSource(t *testing.T) {
	store := &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1}}
	svc := NewConfigService(store)
	pc := &domain.ProjectConfig{
		UserProjectConfig: domain.UserProjectConfig{BaseBranch: "release", PackageBase: map[string]string{"ui": "main"}},
		Profile:           acmeApplied(),
	}
	res, err := NewProjectConfigService(svc, NewConfigResolver(fakeProjectPort{pc}, svc)).Show(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if res.Schema != "flutree.config_show/v1" || res.Profile != "acme" {
		t.Fatalf("result = %+v", res)
	}
	got := map[string]domain.ConfigEntry{}
	for _, e := range res.Settings {
		got[e.Key] = e
	}
	for key, source := range map[string]domain.ConfigSource{
		"base_branch": "project", "branch_template": "profile:acme", "sdk.manager": "profile:acme",
		"package_base.core": "profile:acme", "package_base.ui": "project", "hub": "profile:acme",
		"link_remote.via_hub": "profile:acme", "workspace.generate": "default", "cleanup.stale_days": "profile:acme",
	} {
		if e, ok := got[key]; !ok || e.Source != source {
			t.Errorf("%s: %+v (want source %s)", key, e, source)
		}
	}
	// Sorted by key.
	for i := 1; i < len(res.Settings); i++ {
		if res.Settings[i-1].Key > res.Settings[i].Key {
			t.Fatalf("not sorted: %s > %s", res.Settings[i-1].Key, res.Settings[i].Key)
		}
	}
}

func TestConfigShowWithoutProjectListsOnlyGlobalKeys(t *testing.T) {
	store := &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1}}
	svc := NewConfigService(store)
	res, err := NewProjectConfigService(svc, NewConfigResolver(fakeProjectPort{nil}, svc)).Show("")
	if err != nil {
		t.Fatal(err)
	}
	if res.Project != "" || res.Profile != "" || len(res.Settings) != len(globalShowKeys) {
		t.Fatalf("result = %+v", res)
	}
	for _, e := range res.Settings {
		if e.Source != domain.ConfigSourceDefault && e.Source != domain.ConfigSourceGlobal {
			t.Errorf("%s has source %s", e.Key, e.Source)
		}
	}
}
