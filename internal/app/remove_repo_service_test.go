package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func removeFixtureWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// removeFixture lays out <container>/root/app and two package worktrees:
// core (a package at its root) and hub (packages pkg_a and pkg_b in subfolders).
func removeFixture(t *testing.T) (root domain.RegistryRecord, packages []domain.RegistryRecord) {
	t.Helper()
	container := t.TempDir()
	root = domain.RegistryRecord{Name: "ws", Branch: "feature/ws", Path: filepath.Join(container, "root", "app"), RepoRoot: "/src/app"}
	removeFixtureWriteFile(t, filepath.Join(root.Path, "pubspec.yaml"), "name: app_pkg\ndependencies:\n  core_pkg:\n    path: ../../packages/core\n  pkg_a:\n    path: ../../packages/hub/pkg_a\n")
	core := domain.RegistryRecord{Name: "ws__pkg__core", Branch: "feature/ws", Path: filepath.Join(container, "packages", "core"), RepoRoot: "/src/core"}
	removeFixtureWriteFile(t, filepath.Join(core.Path, "pubspec.yaml"), "name: core_pkg\n")
	hub := domain.RegistryRecord{Name: "ws__pkg__hub", Branch: "feature/ws", Path: filepath.Join(container, "packages", "hub"), RepoRoot: "/src/hub", Subpaths: []string{"pkg_a", "pkg_b"}}
	removeFixtureWriteFile(t, filepath.Join(hub.Path, "pkg_a", "pubspec.yaml"), "name: pkg_a\ndev_dependencies:\n  core_pkg: any\n")
	removeFixtureWriteFile(t, filepath.Join(hub.Path, "pkg_b", "pubspec.yaml"), "name: pkg_b\n")
	return root, []domain.RegistryRecord{core, hub}
}

func TestResolveRemovalAcceptsFolderPackageNameRecordNameAndPath(t *testing.T) {
	root, packages := removeFixture(t)
	for _, selector := range []string{"core", "core_pkg", "ws__pkg__core", "/src/core", packages[0].Path} {
		got, err := resolveRemoval(root, packages, selector)
		if err != nil || got.Name != "ws__pkg__core" {
			t.Errorf("selector %q: %+v, %v", selector, got, err)
		}
	}
}

func TestResolveRemovalTakesAWholeMultiPackageRepositoryButNotOneOfItsPackages(t *testing.T) {
	root, packages := removeFixture(t)
	if got, err := resolveRemoval(root, packages, "hub"); err != nil || got.Name != "ws__pkg__hub" {
		t.Errorf("the whole repository is removable: %+v, %v", got, err)
	}
	for _, selector := range []string{"hub:pkg_a", "/src/hub:pkg_b", "pkg_b"} {
		_, err := resolveRemoval(root, packages, selector)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Code != 2 || appErr.Category != domain.CategoryInput || !strings.Contains(appErr.Hint, "--repo hub") {
			t.Errorf("selector %q must be refused with a hint to remove the whole repository: %v", selector, err)
		}
	}
}

func TestResolveRemovalRefusesTheRootAndUnknownSelectors(t *testing.T) {
	root, packages := removeFixture(t)
	for _, selector := range []string{"app", "app_pkg", "ws", "/src/app", root.Path} {
		_, err := resolveRemoval(root, packages, selector)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Code != 2 || !strings.Contains(appErr.Hint, "flutree complete ws") {
			t.Errorf("selector %q is the root: %v", selector, err)
		}
	}
	_, err := resolveRemoval(root, packages, "ghost")
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != 2 || !strings.Contains(appErr.Hint, "core") || !strings.Contains(appErr.Hint, "hub") {
		t.Errorf("an unknown selector lists the packages: %v", err)
	}
}

func TestDependentWarningsNameWhoStillDeclaresARemovedPackage(t *testing.T) {
	root, packages := removeFixture(t)
	// core leaves: the root, and pkg_a through dev_dependencies, still declare it.
	warnings := dependentWarnings(root, packages[1:], []string{"core_pkg"})
	if len(warnings) != 2 || !strings.Contains(warnings[0], "app_pkg") || !strings.Contains(warnings[1], "pkg_a") || !strings.Contains(warnings[1], "hub:pkg_a") {
		t.Errorf("warnings = %v", warnings)
	}
	if got := dependentWarnings(root, packages[:1], []string{"pkg_b"}); len(got) != 0 {
		t.Errorf("nothing declares pkg_b: %v", got)
	}
}

func TestRemovedPackageNamesListsEveryMemberOfAMultiPackageRepository(t *testing.T) {
	_, packages := removeFixture(t)
	if got := removedPackageNames(packages[0]); len(got) != 1 || got[0] != "core_pkg" {
		t.Errorf("core = %v", got)
	}
	if got := removedPackageNames(packages[1]); strings.Join(got, ",") != "pkg_a,pkg_b" {
		t.Errorf("hub = %v", got)
	}
}

func TestForgetRemovedOverridesDropsOnlyPathsIntoTheRemovedWorktree(t *testing.T) {
	root, packages := removeFixture(t)
	removed := packages[0]
	removeFixtureWriteFile(t, filepath.Join(root.Path, overrideFileName),
		"dependency_overrides:\n  core_pkg:\n    path: ../../packages/core\n  pkg_a:\n    path: ../../packages/hub/pkg_a\n  mine:\n    path: ../../elsewhere/mine\n")
	// hub/pkg_a only overrode core_pkg: its file must go, not stay stale.
	removeFixtureWriteFile(t, filepath.Join(packages[1].Path, "pkg_a", overrideFileName), "dependency_overrides:\n  core_pkg:\n    path: ../../core\n")
	removeFixtureWriteFile(t, filepath.Join(packages[1].Path, "pkg_b", overrideFileName), "dependency_overrides:\n  hand_written:\n    path: ../../core\n")

	if err := forgetRemovedOverrides(root, packages[1:], removed.Path); err != nil {
		t.Fatal(err)
	}
	rootFile, _ := os.ReadFile(filepath.Join(root.Path, overrideFileName))
	if text := string(rootFile); strings.Contains(text, "core_pkg") || !strings.Contains(text, "pkg_a:") || !strings.Contains(text, "mine:") {
		t.Errorf("root override file:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(packages[1].Path, "pkg_a", overrideFileName)); !os.IsNotExist(err) {
		t.Errorf("a package file left empty is deleted: %v", err)
	}
	// A path that happens to resolve into the removed worktree is generated by
	// flutree whoever named it: it goes too.
	if _, err := os.Stat(filepath.Join(packages[1].Path, "pkg_b", overrideFileName)); !os.IsNotExist(err) {
		t.Errorf("pkg_b's only entry pointed into the removed worktree: %v", err)
	}
}

func TestRemoveRepoRefusalCarriesAtRiskDetails(t *testing.T) {
	err := domain.RemoveRepoRefusal("core", []domain.WorktreeAtRisk{{Name: "ws__pkg__core", DirtyCount: 1, DirtyFiles: []string{"a.dart"}}})
	if err.Category != domain.CategoryPrecondition || err.Code != 3 {
		t.Errorf("err = %+v", err)
	}
	details, ok := err.Details.(map[string]any)
	if !ok || details["at_risk"] == nil {
		t.Errorf("details = %v", err.Details)
	}
}
