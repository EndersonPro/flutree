package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeProfileSource struct {
	data map[string][]byte
	err  error
}

func (f fakeProfileSource) Read(source string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.data[source], nil
}

const acmeProfileYAML = `schema: flutree.profile/v1
name: acme
match:
  origin: github.com/acme/app
packages: [core, ui]
base_branch: develop
package_base:
  core: develop
hub: acme_hub
branch_template: feature/{name}
sdk:
  manager: fvm
sync:
  update_local_base: never
copy_root_files: [.env.local]
link_remote:
  via_hub: true
  on_unpushed: continue
  on_conflict: keep
cleanup:
  stale_days: 30
`

func profileStore(profiles map[string]domain.Profile) *fakeConfigPort {
	return &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1, Profiles: profiles}}
}

func TestParseProfileFileAcceptsYAMLAndJSON(t *testing.T) {
	name, p, err := ParseProfileFile([]byte(acmeProfileYAML))
	if err != nil || name != "acme" {
		t.Fatalf("yaml: %q %v", name, err)
	}
	if p.Hub != "acme_hub" || p.StaleDays() != 30 || p.SDKManager() != domain.SDKManagerFVM || p.LinkRemote == nil || p.LinkRemote.ViaHub == nil || !*p.LinkRemote.ViaHub {
		t.Fatalf("yaml profile = %+v", p)
	}
	json := "{\n\t\"schema\": \"flutree.profile/v1\",\n\t\"name\": \"acme\",\n\t\"match\": {\"origin\": \"https://GitHub.com/acme/app.git\"},\n\t\"base_branch\": \"develop\"\n}"
	name, p, err = ParseProfileFile([]byte(json))
	if err != nil || name != "acme" || p.Match.Origin != "github.com/acme/app" || p.BaseBranch != "develop" {
		t.Fatalf("json: %q %+v %v", name, p, err)
	}
}

func TestParseProfileFileRejectsInvalidInput(t *testing.T) {
	cases := map[string]string{
		"unknown key":      "schema: flutree.profile/v1\nname: a\nmatch: {origin: github.com/a/b}\nsurprise: 1\n",
		"unknown nested":   "schema: flutree.profile/v1\nname: a\nmatch: {origin: github.com/a/b}\nsdk: {mgr: fvm}\n",
		"wrong type":       "schema: flutree.profile/v1\nname: a\nmatch: {origin: github.com/a/b}\npackages: core\n",
		"wrong schema":     "schema: flutree.profile/v2\nname: a\nmatch: {origin: github.com/a/b}\n",
		"missing schema":   "name: a\nmatch: {origin: github.com/a/b}\n",
		"bad name":         "schema: flutree.profile/v1\nname: ../x\nmatch: {origin: github.com/a/b}\n",
		"no match":         "schema: flutree.profile/v1\nname: a\n",
		"bad enum":         "schema: flutree.profile/v1\nname: a\nmatch: {origin: github.com/a/b}\nsdk: {manager: asdf}\n",
		"empty":            "",
		"two documents":    "schema: flutree.profile/v1\nname: a\nmatch: {origin: github.com/a/b}\n---\nname: b\n",
		"json unknown key": `{"schema":"flutree.profile/v1","name":"a","match":{"origin":"github.com/a/b"},"x":1}`,
	}
	for label, body := range cases {
		_, _, err := ParseProfileFile([]byte(body))
		if err == nil {
			t.Errorf("%s: expected an error", label)
			continue
		}
		var app *domain.AppError
		if !errors.As(err, &app) || app.Category != domain.CategoryInput {
			t.Errorf("%s: want an input error, got %#v", label, err)
		}
	}
}

func TestExportThenImportRoundTrips(t *testing.T) {
	store := profileStore(nil)
	svc := NewProfileService(store, nil, fakeProfileSource{data: map[string][]byte{"in": []byte(acmeProfileYAML)}})
	change, err := svc.PlanImport("in")
	if err != nil || !change.New || !change.Changed {
		t.Fatalf("plan: %+v %v", change, err)
	}
	if _, err := svc.ApplyImport(change); err != nil {
		t.Fatal(err)
	}
	persist(store)

	file, body, err := svc.Export("acme")
	if err != nil || file.Schema != domain.ProfileSchema {
		t.Fatalf("export: %+v %v", file, err)
	}
	if !strings.Contains(string(body), "schema: flutree.profile/v1") {
		t.Fatalf("export has no schema: %s", body)
	}
	name, p, err := ParseProfileFile(body)
	if err != nil || name != "acme" {
		t.Fatalf("re-import: %q %v", name, err)
	}
	if d := domain.DiffProfiles(&file.Profile, p); len(d) != 0 {
		t.Fatalf("round trip changed %+v", d)
	}
}

func TestExportToFileWritesTheDocumentAndFailsForUnknownProfile(t *testing.T) {
	store := profileStore(map[string]domain.Profile{"acme": {Match: domain.ProfileMatch{Origin: "github.com/acme/app"}, BaseBranch: "develop"}})
	svc := NewProfileService(store, nil, nil)
	out := filepath.Join(t.TempDir(), "nested", "acme.yaml")
	abs, err := svc.ExportToFile("acme", out)
	if err != nil || abs != out {
		t.Fatalf("%q %v", abs, err)
	}
	raw, _ := os.ReadFile(out)
	if !strings.Contains(string(raw), "name: acme") {
		t.Fatalf("file = %s", raw)
	}
	if _, err := svc.ExportToFile("ghost", out); err == nil {
		t.Fatal("unknown profile must fail")
	}
}

func TestPlanImportShowsTheDiffAndNeverWrites(t *testing.T) {
	current := domain.Profile{Match: domain.ProfileMatch{Origin: "github.com/acme/app"}, BaseBranch: "main"}
	store := profileStore(map[string]domain.Profile{"acme": current})
	svc := NewProfileService(store, nil, fakeProfileSource{data: map[string][]byte{"in": []byte(acmeProfileYAML)}})
	change, err := svc.PlanImport("in")
	if err != nil {
		t.Fatal(err)
	}
	if change.New || !change.Changed || change.Applied {
		t.Fatalf("change = %+v", change)
	}
	found := false
	for _, d := range change.Diff {
		if d.Key == "base_branch" && d.Old == "main" && d.New == "develop" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diff misses base_branch main -> develop: %+v", change.Diff)
	}
	if store.savedDoc.Profiles != nil {
		t.Fatal("planning must not write")
	}
}

func TestSyncFailureLeavesTheLocalProfileUnchanged(t *testing.T) {
	current := domain.Profile{Match: domain.ProfileMatch{Origin: "github.com/acme/app"}, BaseBranch: "main"}
	store := profileStore(map[string]domain.Profile{"acme": current})
	fetchErr := domain.NewError(domain.CategoryPrecondition, 3, "Failed to fetch the profile.", "", domain.ErrFetchFailed)
	svc := NewProfileService(store, nil, fakeProfileSource{err: fetchErr}).WithEnv(func() string { return "https://example.com/p.yaml" })
	_, err := svc.PlanSync()
	if !errors.Is(err, domain.ErrFetchFailed) {
		t.Fatalf("want the typed fetch error, got %v", err)
	}
	if store.savedDoc.Profiles != nil || store.loadDoc.Profiles["acme"].BaseBranch != "main" {
		t.Fatal("the local profile must stay as it was")
	}
}

func TestSyncSourcePrefersTheEnvironmentOverTheConfigKey(t *testing.T) {
	store := profileStore(nil)
	store.loadDoc.ProfileSettings = &domain.UserProfileConfig{Source: "/from/config.yaml"}
	svc := NewProfileService(store, nil, nil)
	if src, by, err := svc.WithEnv(func() string { return "" }).Source(); err != nil || src != "/from/config.yaml" || by != "profile.source" {
		t.Fatalf("config: %q %q %v", src, by, err)
	}
	if src, by, _ := svc.WithEnv(func() string { return "https://x/p.yaml" }).Source(); src != "https://x/p.yaml" || by != ProfileSourceEnv {
		t.Fatalf("env: %q %q", src, by)
	}
	empty := NewProfileService(profileStore(nil), nil, nil).WithEnv(func() string { return "" })
	if _, err := empty.PlanSync(); err == nil || !strings.Contains(err.Error(), "No profile source") {
		t.Fatalf("no source must be an input error, got %v", err)
	}
}

func TestRemoveDeletesOnlyTheNamedProfile(t *testing.T) {
	a := domain.Profile{Match: domain.ProfileMatch{Origin: "github.com/a/a"}}
	b := domain.Profile{Match: domain.ProfileMatch{Origin: "github.com/b/b"}}
	store := profileStore(map[string]domain.Profile{"a": a, "b": b})
	svc := NewProfileService(store, nil, nil)
	if err := svc.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.savedDoc.Profiles["a"]; ok || len(store.savedDoc.Profiles) != 1 {
		t.Fatalf("profiles = %+v", store.savedDoc.Profiles)
	}
	if err := svc.Remove("ghost"); err == nil {
		t.Fatal("unknown profile must fail")
	}
}

func TestMatchProfileByOriginThenByPackageName(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "pubspec.yaml"), []byte("name: app_pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	byOrigin := domain.Profile{Match: domain.ProfileMatch{Origin: "github.com/acme/app"}}
	byPackage := domain.Profile{Match: domain.ProfileMatch{Package: "app_pkg"}}
	store := profileStore(map[string]domain.Profile{"origin-one": byOrigin, "pkg-one": byPackage})

	svc := NewProfileService(store, func(string) (string, error) { return "git@GitHub.com:acme/app.git", nil }, nil)
	got, err := svc.MatchProfile(repo)
	if err != nil || got == nil || got.Name != "origin-one" {
		t.Fatalf("origin match: %+v %v", got, err)
	}

	// No origin match: the package-name profile applies.
	svc = NewProfileService(store, func(string) (string, error) { return "https://github.com/other/thing.git", nil }, nil)
	got, err = svc.MatchProfile(repo)
	if err != nil || got == nil || got.Name != "pkg-one" {
		t.Fatalf("package match: %+v %v", got, err)
	}

	// A profile pinned to another origin never matches by package name.
	pinned := profileStore(map[string]domain.Profile{"p": {Match: domain.ProfileMatch{Origin: "github.com/acme/app", Package: "app_pkg"}}})
	svc = NewProfileService(pinned, func(string) (string, error) { return "https://github.com/other/thing.git", nil }, nil)
	if got, _ := svc.MatchProfile(repo); got != nil {
		t.Fatalf("an origin-pinned profile must not match another origin: %+v", got)
	}

	// No profiles, no match, and no origin error is fatal.
	svc = NewProfileService(profileStore(nil), func(string) (string, error) { return "", errors.New("no origin") }, nil)
	if got, err := svc.MatchProfile(repo); got != nil || err != nil {
		t.Fatalf("no profiles: %+v %v", got, err)
	}
}

func TestMatchProfileReportsAnInvalidStoredProfile(t *testing.T) {
	store := profileStore(map[string]domain.Profile{"bad": {Match: domain.ProfileMatch{Origin: "github.com/acme/app"}, SDK: &domain.ProfileSDK{Manager: "asdf"}}})
	svc := NewProfileService(store, func(string) (string, error) { return "https://github.com/acme/app", nil }, nil)
	if _, err := svc.MatchProfile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "sdk.manager") {
		t.Fatalf("got %v", err)
	}
}

func TestSetProfileSourceKeyValidatesAndRefusesHTTP(t *testing.T) {
	store := &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1}}
	svc := NewConfigService(store)
	if _, err := svc.Set("profile.source", "http://example.com/p.yaml"); err == nil {
		t.Fatal("http must be refused")
	}
	if got, err := svc.Set("profile.source", "https://example.com/p.yaml"); err != nil || got != "https://example.com/p.yaml" {
		t.Fatalf("%q %v", got, err)
	}
	persist(store)
	if v, src, err := svc.GetWithSource("profile.source"); err != nil || v != "https://example.com/p.yaml" || src != domain.ConfigSourceGlobal {
		t.Fatalf("%q %q %v", v, src, err)
	}
}
