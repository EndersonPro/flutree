package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestProjectLoaderReadsTheSectionOfTheLocalConfig(t *testing.T) {
	root := t.TempDir()
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	err := repo.Save(domain.UserConfigDocument{Version: 1, Projects: map[string]domain.UserProjectConfig{
		domain.CanonicalProjectRoot(root): {
			Packages: []string{"core", "../ui"}, BaseBranch: "develop",
			PackageBase: map[string]string{"core": "main"}, SDKManager: domain.SDKManagerFVM,
			UpdateLocalBase: "always", BranchTemplate: "task/{name}", CopyRootFiles: []string{".env.local"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := NewProjectLoader(repo).LoadProjectConfig(root)
	if err != nil || cfg == nil {
		t.Fatalf("LoadProjectConfig = %v, %v", cfg, err)
	}
	if cfg.Path != repo.Path || cfg.BaseBranch != "develop" || len(cfg.Packages) != 2 ||
		cfg.PackageBase["core"] != "main" || cfg.SDKManager != domain.SDKManagerFVM ||
		cfg.UpdateLocalBase != "always" || cfg.BranchTemplate != "task/{name}" || len(cfg.CopyRootFiles) != 1 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestProjectLoaderResolvesSymlinkedRoots(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	_ = repo.Save(domain.UserConfigDocument{Version: 1, Projects: map[string]domain.UserProjectConfig{
		domain.CanonicalProjectRoot(real): {BaseBranch: "develop"},
	}})
	cfg, err := NewProjectLoader(repo).LoadProjectConfig(link)
	if err != nil || cfg == nil || cfg.BaseBranch != "develop" {
		t.Fatalf("a symlinked root must find the same section: %v, %v", cfg, err)
	}
}

func TestProjectLoaderWithoutASectionReturnsNil(t *testing.T) {
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	cfg, err := NewProjectLoader(repo).LoadProjectConfig(t.TempDir())
	if err != nil || cfg != nil {
		t.Fatalf("got %v, %v; want nil, nil", cfg, err)
	}
}

func TestProjectLoaderIgnoresFlutreeYAMLInTheRepo(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".flutree.yaml"), []byte("base_branch: develop\nsdk:\n  manager: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	cfg, err := NewProjectLoader(repo).LoadProjectConfig(root)
	if err != nil || cfg != nil {
		t.Fatalf("a repo .flutree.yaml must be ignored: %v, %v", cfg, err)
	}
}

func TestProjectLoaderRejectsHandEditedInvalidValues(t *testing.T) {
	cases := map[string]domain.UserProjectConfig{
		"sdk.manager":            {SDKManager: "bogus"},
		"sync.update_local_base": {UpdateLocalBase: "sometimes"},
		"branch_template":        {BranchTemplate: "fixed-branch"},
		"package_base":           {PackageBase: map[string]string{"core": " "}},
	}
	for key, section := range cases {
		t.Run(key, func(t *testing.T) {
			root := t.TempDir()
			repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
			_ = repo.Save(domain.UserConfigDocument{Version: 1, Projects: map[string]domain.UserProjectConfig{domain.CanonicalProjectRoot(root): section}})
			_, err := NewProjectLoader(repo).LoadProjectConfig(root)
			if err == nil || !strings.Contains(err.Error(), "'"+key+"'") {
				t.Fatalf("expected an error naming %q, got %v", key, err)
			}
		})
	}
}

func TestDocumentWithoutProjectsIsWrittenUnchanged(t *testing.T) {
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	if err := repo.Save(domain.UserConfigDocument{Version: 1}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(repo.Path)
	if strings.Contains(string(b), "projects") {
		t.Fatalf("projects must be omitted when unset:\n%s", b)
	}
}

type stubMatcher struct {
	profile *domain.AppliedProfile
	err     error
}

func (s stubMatcher) MatchProfile(string) (*domain.AppliedProfile, error) { return s.profile, s.err }

func TestProjectLoaderAttachesTheMatchingProfileBelowTheUserSection(t *testing.T) {
	root := t.TempDir()
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	_ = repo.Save(domain.UserConfigDocument{Version: 1, Projects: map[string]domain.UserProjectConfig{
		domain.CanonicalProjectRoot(root): {BaseBranch: "release"},
	}})
	applied := &domain.AppliedProfile{Name: "acme", Profile: domain.Profile{BaseBranch: "develop", BranchTemplate: "team/{name}"}}

	cfg, err := NewProjectLoader(repo).WithProfiles(stubMatcher{profile: applied}).LoadProjectConfig(root)
	if err != nil || cfg == nil || cfg.Profile == nil {
		t.Fatalf("got %v, %v", cfg, err)
	}
	if v, src := cfg.EffBaseBranch(); v != "release" || src != domain.ConfigSourceProject {
		t.Errorf("the user section wins: %q (%s)", v, src)
	}
	if v, src := cfg.EffBranchTemplate(); v != "team/{name}" || src != "profile:acme" {
		t.Errorf("the profile fills the rest: %q (%s)", v, src)
	}
}

func TestProjectLoaderWithOnlyAProfileStillReturnsAConfig(t *testing.T) {
	repo := &Repository{Path: filepath.Join(t.TempDir(), ".flutree_config.json")}
	applied := &domain.AppliedProfile{Name: "acme", Profile: domain.Profile{BaseBranch: "develop"}}
	cfg, err := NewProjectLoader(repo).WithProfiles(stubMatcher{profile: applied}).LoadProjectConfig(t.TempDir())
	if err != nil || cfg == nil || cfg.Path != repo.Path || cfg.ProfileName() != "acme" {
		t.Fatalf("got %+v, %v", cfg, err)
	}
	// No profile and no section: still nil, nil (the previous behavior).
	cfg, err = NewProjectLoader(repo).WithProfiles(stubMatcher{}).LoadProjectConfig(t.TempDir())
	if err != nil || cfg != nil {
		t.Fatalf("got %v, %v; want nil, nil", cfg, err)
	}
}
