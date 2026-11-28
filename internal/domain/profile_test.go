package domain

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeOriginURLMakesEverySpellingEqual(t *testing.T) {
	want := "github.com/acme/app"
	for _, raw := range []string{
		"https://github.com/acme/app.git",
		"https://GitHub.com/acme/app",
		"https://user:ghp_secret@github.com/acme/app.git/",
		"http://github.com/acme/app",
		"git@github.com:acme/app.git",
		"git@GITHUB.com:acme/app",
		"ssh://git@github.com:22/acme/app.git",
		"ssh://git@github.com/acme/app",
		"  https://github.com/acme/app.git  ",
	} {
		if got := NormalizeOriginURL(raw); got != want {
			t.Errorf("NormalizeOriginURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeOriginURLKeepsPathCaseAndLocalPaths(t *testing.T) {
	cases := map[string]string{
		"https://github.com/Acme/App.git": "github.com/Acme/App",
		"/tmp/remotes/app.git":            "/tmp/remotes/app",
		"file:///tmp/remotes/app.git":     "/tmp/remotes/app",
		"":                                "",
		"   ":                             "",
	}
	for raw, want := range cases {
		if got := NormalizeOriginURL(raw); got != want {
			t.Errorf("NormalizeOriginURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeOriginURLNeverKeepsCredentials(t *testing.T) {
	got := NormalizeOriginURL("https://user:topsecret@example.com/o/r.git")
	if strings.Contains(got, "topsecret") || strings.Contains(got, "user") {
		t.Fatalf("credentials leaked into %q", got)
	}
}

func validProfile() Profile {
	return Profile{Match: ProfileMatch{Origin: "github.com/acme/app"}}
}

func TestProfileValidateRejectsEachInvalidValue(t *testing.T) {
	yes := true
	_ = yes
	cases := map[string]func(p *Profile){
		"match":                   func(p *Profile) { p.Match = ProfileMatch{} },
		"match.origin":            func(p *Profile) { p.Match.Origin = "https://github.com/acme/app.git" },
		"packages":                func(p *Profile) { p.Packages = []string{"core", " "} },
		"package_base":            func(p *Profile) { p.PackageBase = map[string]string{"core": ""} },
		"branch_template":         func(p *Profile) { p.BranchTemplate = "feature/x" },
		"sdk.manager":             func(p *Profile) { p.SDK = &ProfileSDK{Manager: "asdf"} },
		"sync.update_local_base":  func(p *Profile) { p.Sync = &ProfileSync{UpdateLocalBase: "sometimes"} },
		"cleanup.stale_days":      func(p *Profile) { p.Cleanup = &ProfileCleanup{StaleDays: -3} },
		"link_remote.on_conflict": func(p *Profile) { p.LinkRemote = &ProfileLinkRemote{OnConflict: "merge"} },
		"link_remote.on_unpushed": func(p *Profile) { p.LinkRemote = &ProfileLinkRemote{OnUnpushed: "later"} },
		"copy_root_files":         func(p *Profile) { p.CopyRootFiles = []string{""} },
	}
	for key, mutate := range cases {
		p := validProfile()
		mutate(&p)
		err := p.Validate("acme")
		if err == nil {
			t.Errorf("%s: expected an error", key)
			continue
		}
		if !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "acme") {
			t.Errorf("%s: error %q must name the key and the profile", key, err)
		}
	}
	if err := validProfile().Validate("acme"); err != nil {
		t.Fatalf("a minimal profile must be valid: %v", err)
	}
}

func TestValidateProfileName(t *testing.T) {
	for _, ok := range []string{"acme", "Acme-App_2.0", "a"} {
		if err := ValidateProfileName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", " ", "-x", "a b", "../x", "a/b", strings.Repeat("a", 65)} {
		if err := ValidateProfileName(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestDiffProfilesListsOnlyChangedKeysSorted(t *testing.T) {
	cur := validProfile()
	cur.BaseBranch = "main"
	cur.Packages = []string{"core"}
	cur.PackageBase = map[string]string{"core": "main"}
	next := validProfile()
	next.BaseBranch = "develop"
	next.Packages = []string{"core"}
	next.PackageBase = map[string]string{"core": "main", "ui": "develop"}
	next.Hub = "hub"

	got := DiffProfiles(&cur, next)
	want := []ProfileDiffLine{
		{Key: "base_branch", Old: "main", New: "develop"},
		{Key: "hub", Old: "", New: "hub"},
		{Key: "package_base.ui", Old: "", New: "develop"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diff = %+v, want %+v", got, want)
	}
	if d := DiffProfiles(&next, next); len(d) != 0 {
		t.Fatalf("identical profiles must not differ: %+v", d)
	}
	if d := DiffProfiles(nil, validProfile()); len(d) != 1 || d[0].Key != "match.origin" {
		t.Fatalf("a new profile lists every set key: %+v", d)
	}
}

func TestProjectConfigEffectiveValuesReportTheirLayer(t *testing.T) {
	pc := &ProjectConfig{
		UserProjectConfig: UserProjectConfig{BaseBranch: "release"},
		Profile: &AppliedProfile{Name: "acme", Profile: Profile{
			BaseBranch: "develop", BranchTemplate: "feature/{name}", Packages: []string{"core"},
			SDK: &ProfileSDK{Manager: SDKManagerFVM},
		}},
	}
	if v, src := pc.EffBaseBranch(); v != "release" || src != ConfigSourceProject {
		t.Errorf("base_branch = %q (%s): the user layer wins over the profile", v, src)
	}
	if v, src := pc.EffBranchTemplate(); v != "feature/{name}" || src != "profile:acme" {
		t.Errorf("branch_template = %q (%s)", v, src)
	}
	if v, src := pc.EffPackages(); !reflect.DeepEqual(v, []string{"core"}) || src != "profile:acme" {
		t.Errorf("packages = %v (%s)", v, src)
	}
	if v, src := pc.EffSDKManager(); v != SDKManagerFVM || src != "profile:acme" {
		t.Errorf("sdk.manager = %q (%s)", v, src)
	}
	if v, src := pc.EffUpdateLocalBase(); v != "" || src != ConfigSourceDefault {
		t.Errorf("sync.update_local_base = %q (%s): nobody decided it", v, src)
	}
	var none *ProjectConfig
	if v, src := none.EffBaseBranch(); v != "" || src != ConfigSourceDefault {
		t.Errorf("nil config = %q (%s)", v, src)
	}
}
