package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func newProjectStore() (*ConfigService, *fakeConfigPort) {
	store := &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1}}
	return NewConfigService(store), store
}

// persist feeds the saved document back as the next Load, like a real file.
func persist(store *fakeConfigPort) { store.loadDoc = store.savedDoc }

func TestSetProjectStoresEveryKeyUnderTheCanonicalRoot(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	for _, kv := range [][2]string{
		{"packages", "core, ui"}, {"base_branch", "develop"}, {"package_base.core", "main"},
		{"sdk.manager", "FVM"}, {"sync.update_local_base", "Never"},
		{"branch_template", "task/{name}"}, {"copy_root_files", ".env.local,extra.txt"},
	} {
		if _, err := svc.SetProject(root, kv[0], kv[1]); err != nil {
			t.Fatalf("set %s: %v", kv[0], err)
		}
		persist(store)
	}
	got := store.savedDoc.Projects[domain.CanonicalProjectRoot(root)]
	want := domain.UserProjectConfig{
		Packages: []string{"core", "ui"}, BaseBranch: "develop", PackageBase: map[string]string{"core": "main"},
		SDKManager: domain.SDKManagerFVM, UpdateLocalBase: "never", BranchTemplate: "task/{name}",
		CopyRootFiles: []string{".env.local", "extra.txt"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("section = %+v, want %+v", got, want)
	}
}

func TestSetProjectValidatesAndKeepsExistingValuesOnError(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	if _, err := svc.SetProject(root, "base_branch", "develop"); err != nil {
		t.Fatal(err)
	}
	persist(store)
	cases := []struct{ key, value, mention string }{
		{"sdk.manager", "bogus", "sdk.manager"},
		{"sync.update_local_base", "sometimes", "sync.update_local_base"},
		{"branch_template", "fixed", "branch_template"},
		{"branch_template", "feature/{user}/{name}", "branch_template"},
		{"packages", "core,,ui", "packages"},
		{"base_branch", "  ", "base_branch"},
		{"package_base", "main", "package_base"},
		{"package_base.core", "", "package_base.core"},
		{"scope.root", "/tmp", "scope.root"},
		{"nonsense", "x", "nonsense"},
	}
	for _, tc := range cases {
		store.saved = false
		_, err := svc.SetProject(root, tc.key, tc.value)
		if err == nil || !strings.Contains(err.Error(), tc.mention) {
			t.Errorf("set %s=%q: error %v must mention %q", tc.key, tc.value, err, tc.mention)
		}
		if store.saved {
			t.Errorf("set %s=%q must not save on error", tc.key, tc.value)
		}
	}
}

func TestSetProjectRequiresAnExistingDirectory(t *testing.T) {
	svc, store := newProjectStore()
	if _, err := svc.SetProject(t.TempDir()+"/missing", "base_branch", "develop"); err == nil {
		t.Fatal("a missing root must be an error")
	}
	if store.saved {
		t.Fatal("nothing must be saved")
	}
}

func TestUnsetProjectRemovesKeysThenTheEmptySection(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	for _, kv := range [][2]string{{"base_branch", "develop"}, {"package_base.core", "main"}, {"package_base.ui", "main"}} {
		if _, err := svc.SetProject(root, kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
		persist(store)
	}
	canon := domain.CanonicalProjectRoot(root)

	if err := svc.UnsetProject(root, "package_base.core"); err != nil {
		t.Fatal(err)
	}
	persist(store)
	if got := store.savedDoc.Projects[canon].PackageBase; !reflect.DeepEqual(got, map[string]string{"ui": "main"}) {
		t.Fatalf("package_base = %v", got)
	}
	if err := svc.UnsetProject(root, "package_base"); err != nil {
		t.Fatal(err)
	}
	persist(store)
	if err := svc.UnsetProject(root, "base_branch"); err != nil {
		t.Fatal(err)
	}
	if store.savedDoc.Projects != nil {
		t.Fatalf("an empty section must disappear, got %v", store.savedDoc.Projects)
	}
	persist(store)
	if err := svc.UnsetProject(root, "base_branch"); err != nil {
		t.Fatalf("unsetting something absent must succeed: %v", err)
	}
	if err := svc.UnsetProject(root, "nonsense"); err == nil {
		t.Fatal("an unknown key must be an error")
	}
}

func TestUnsetProjectWithoutKeyRemovesTheWholeSection(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	_, _ = svc.SetProject(root, "base_branch", "develop")
	persist(store)
	_, _ = svc.SetProject(root, "sdk.manager", "none")
	persist(store)
	if err := svc.UnsetProject(root, ""); err != nil {
		t.Fatal(err)
	}
	if store.savedDoc.Projects != nil {
		t.Fatalf("section must be gone: %v", store.savedDoc.Projects)
	}
}

func TestProjectSettingsListsOnlyWhatIsSet(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	for _, kv := range [][2]string{{"packages", "a,b"}, {"package_base.b", "x"}, {"package_base.a", "y"}, {"branch_template", "t/{name}"}} {
		_, _ = svc.SetProject(root, kv[0], kv[1])
		persist(store)
	}
	entries, err := svc.ProjectSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Key+"="+e.Value+"("+string(e.Source)+")")
	}
	want := []string{"branch_template=t/{name}(project)", "package_base.a=y(project)", "package_base.b=x(project)", "packages=a,b(project)"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	other, _ := svc.ProjectSettings(t.TempDir())
	if len(other) != 0 {
		t.Fatalf("another root must have no settings: %v", other)
	}
}

func TestResolverGetReadsProjectKeysAndPackageBaseSelector(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	_, _ = svc.SetProject(root, "package_base.core", "main")
	persist(store)
	_, _ = svc.SetProject(root, "sdk.manager", "none")
	persist(store)
	loader := stubProjectLoader{doc: store.loadDoc}
	resolver := NewConfigResolver(loader, svc)

	for key, want := range map[string]string{"package_base.core": "main", "package_base": "core=main", "sdk.manager": "none"} {
		v, src, err := resolver.Get(key, root)
		if err != nil || v != want || src != domain.ConfigSourceProject {
			t.Errorf("Get(%s) = %q, %s, %v; want %q, project", key, v, src, err, want)
		}
	}
	if v, src, _ := resolver.Get("package_base.ui", root); v != "" || src != domain.ConfigSourceDefault {
		t.Errorf("unset selector = %q, %s", v, src)
	}
	if v, src, _ := resolver.Get("sdk.manager", t.TempDir()); v != "auto" || src != domain.ConfigSourceDefault {
		t.Errorf("another root must fall back to the global layer: %q, %s", v, src)
	}
}

type stubProjectLoader struct{ doc domain.UserConfigDocument }

func (l stubProjectLoader) LoadProjectConfig(root string) (*domain.ProjectConfig, error) {
	section, ok := l.doc.Projects[domain.CanonicalProjectRoot(root)]
	if !ok {
		return nil, nil
	}
	return &domain.ProjectConfig{Path: "/cfg.json", UserProjectConfig: section}, nil
}

func TestResolveCreatePrecedenceFlagsOverProjectOverGlobal(t *testing.T) {
	root := t.TempDir()
	svc, store := newProjectStore()
	for _, kv := range [][2]string{{"base_branch", "develop"}, {"branch_template", "task/{name}"}, {"sdk.manager", "none"}} {
		_, _ = svc.SetProject(root, kv[0], kv[1])
		persist(store)
	}
	resolver := NewConfigResolver(stubProjectLoader{doc: store.loadDoc}, svc)
	repo := domain.DiscoveredFlutterRepo{RepoRoot: root}

	got, err := resolver.ResolveCreate(repo, domain.CreateInput{Name: "My Task"})
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseBranch != "develop" || !strings.HasPrefix(got.Branch, "task/") || got.SDKManager != domain.SDKManagerNone {
		t.Fatalf("project values must apply: %+v", got)
	}
	if got.Sources["branch"] != domain.ConfigSourceProject || got.Sources["sync.update_local_base"] != domain.ConfigSourceDefault {
		t.Fatalf("sources = %v", got.Sources)
	}
	flagged, _ := resolver.ResolveCreate(repo, domain.CreateInput{Name: "x", Branch: "mine/x", BaseBranch: "main"})
	if flagged.Branch != "mine/x" || flagged.BaseBranch != "main" || flagged.Sources["branch"] != domain.ConfigSourceFlag {
		t.Fatalf("flags must win: %+v", flagged)
	}
}
