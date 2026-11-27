//go:build !windows

// Not built on Windows: uses sh fake toolchain scripts.

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projectScope is a scope with a root repo and two package repos, each with a
// `develop` branch next to `main`. The .flutree.yaml (when any) lives in the root
// repo's checkout, uncommitted like any file the user edits.
type projectScope struct {
	home  string
	scope string
	root  string
}

func newProjectScope(t *testing.T, flutreeYAML string) projectScope {
	t.Helper()
	ps := projectScope{home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace")}
	ps.root = filepath.Join(ps.scope, "root-app")
	for _, repo := range []string{"root-app", "core-pkg", "util-pkg"} {
		dir := filepath.Join(ps.scope, repo)
		initRepoWithPackageName(t, dir, strings.ReplaceAll(repo, "-", "_"))
		runGit(t, dir, "branch", "develop")
	}
	if flutreeYAML != "" {
		writeFile(t, filepath.Join(ps.root, ".flutree.yaml"), flutreeYAML)
	}
	return ps
}

// create runs a non-interactive `create --json` from the root repo.
func (ps projectScope) create(t *testing.T, env []string, name string, extra ...string) e2eResult {
	t.Helper()
	args := append([]string{"create", name, "--scope", ps.scope, "--root-repo", "root-app", "--yes", "--non-interactive", "--json"}, extra...)
	return runE2E(t, ps.root, env, args...)
}

func decodeObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, raw)
	}
	return out
}

func sourcesOf(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	sources, ok := doc["config_sources"].(map[string]any)
	if !ok {
		t.Fatalf("config_sources missing or not an object in %v", doc)
	}
	return sources
}

func recordOf(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	record, ok := doc["record"].(map[string]any)
	if !ok {
		t.Fatalf("record missing in %v", doc)
	}
	return record
}

const fullProjectYAML = `version: 1
packages: [core-pkg]
base_branch: develop
package_base:
  core-pkg: develop
sdk:
  manager: none
sync:
  update_local_base: never
branch_template: task/{name}
copy_root_files: [extra.txt]
link_remote:
  provider: github
`

func TestProjectConfigDefaultsComeFromTheFile(t *testing.T) {
	ps := newProjectScope(t, fullProjectYAML)
	writeFile(t, filepath.Join(ps.root, "extra.txt"), "copied by copy_root_files\n")
	env := testEnv(ps.home)

	// No --package, --package-base, --branch, --base-branch or --copy-root-file:
	// everything comes from .flutree.yaml.
	res := ps.create(t, env, "ws-file")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)

	record := recordOf(t, doc)
	if record["branch"] != "task/ws-file" {
		t.Errorf("branch = %v, want task/ws-file (branch_template)", record["branch"])
	}
	if record["base_branch"] != "develop" {
		t.Errorf("base_branch = %v, want develop (base_branch)", record["base_branch"])
	}
	if pkgs, _ := doc["selected_packages"].([]any); len(pkgs) != 1 || pkgs[0] != "core_pkg" {
		t.Errorf("selected_packages = %v, want [core_pkg] (packages)", doc["selected_packages"])
	}
	rootWT := filepath.Join(ps.home, "Documents", "worktrees", "ws-file", "root", "root-app")
	if b, err := os.ReadFile(filepath.Join(rootWT, "extra.txt")); err != nil || !strings.Contains(string(b), "copied by copy_root_files") {
		t.Errorf("extra.txt must be copied from copy_root_files: %v", err)
	}
	pkgBranch := strings.TrimSpace(runGit(t, filepath.Join(ps.home, "Documents", "worktrees", "ws-file", "packages", "core-pkg"), "rev-parse", "--abbrev-ref", "HEAD"))
	if pkgBranch != "task/ws-file" {
		t.Errorf("package branch = %q, want task/ws-file", pkgBranch)
	}

	sources := sourcesOf(t, doc)
	for _, key := range []string{"branch", "base_branch", "packages", "copy_root_files", "sdk.manager", "sync.update_local_base", "package_base.core-pkg"} {
		if sources[key] != "project" {
			t.Errorf("config_sources[%q] = %v, want project (all: %v)", key, sources[key], sources)
		}
	}
	if res.stderr != "" {
		t.Errorf("a valid file (with the reserved link_remote key) must not warn: %q", res.stderr)
	}
}

func TestProjectConfigFlagsOverrideTheFile(t *testing.T) {
	ps := newProjectScope(t, fullProjectYAML)
	writeFile(t, filepath.Join(ps.root, "extra.txt"), "from the file\n")
	writeFile(t, filepath.Join(ps.root, "flag.txt"), "from the flag\n")
	env := testEnv(ps.home)

	res := ps.create(t, env, "ws-flag", "--branch", "custom/x", "--base-branch", "main",
		"--package", "util-pkg", "--package-base", "util-pkg=main", "--copy-root-file", "flag.txt")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)

	record := recordOf(t, doc)
	if record["branch"] != "custom/x" || record["base_branch"] != "main" {
		t.Errorf("flags must win: branch=%v base_branch=%v", record["branch"], record["base_branch"])
	}
	if pkgs, _ := doc["selected_packages"].([]any); len(pkgs) != 1 || pkgs[0] != "util_pkg" {
		t.Errorf("selected_packages = %v, want [util_pkg] (--package replaces the file's packages)", doc["selected_packages"])
	}
	rootWT := filepath.Join(ps.home, "Documents", "worktrees", "ws-flag", "root", "root-app")
	if !exists(filepath.Join(rootWT, "flag.txt")) || exists(filepath.Join(rootWT, "extra.txt")) {
		t.Errorf("--copy-root-file must replace copy_root_files (flag.txt copied, extra.txt not)")
	}
	sources := sourcesOf(t, doc)
	for _, key := range []string{"branch", "base_branch", "packages", "copy_root_files", "package_base.util-pkg"} {
		if sources[key] != "flag" {
			t.Errorf("config_sources[%q] = %v, want flag", key, sources[key])
		}
	}
	// Keys without a flag still come from the file.
	if sources["sdk.manager"] != "project" {
		t.Errorf("config_sources[sdk.manager] = %v, want project", sources["sdk.manager"])
	}
}

func TestProjectConfigOverridesTheGlobalConfig(t *testing.T) {
	pins := map[string]string{".fvmrc": `{"flutter":"3.19.0"}` + "\n"}
	run := func(t *testing.T, yaml string) ([]string, map[string]any) {
		t.Helper()
		ps := newProjectScope(t, yaml)
		for name, content := range pins {
			writeFile(t, filepath.Join(ps.root, name), content)
		}
		tc := newFakeToolchain(t, 0)
		env := tc.env(ps.home)
		runE2E(t, ps.root, env, "config", "set", "sdk.manager", "fvm").requireCode(t, 0)
		res := ps.create(t, env, "ws-global", "--no-package")
		res.requireCode(t, 0)
		return sdkCalls(t, tc), decodeObject(t, res.stdout)
	}

	t.Run("no file: the global sdk.manager=fvm runs fvm and the output is unchanged", func(t *testing.T) {
		calls, doc := run(t, "")
		if len(calls) != 1 || !strings.HasPrefix(calls[0], "fvm use") {
			t.Fatalf("fvm calls = %v, want one `fvm use` (global config)", calls)
		}
		if _, present := doc["config_sources"]; present {
			t.Errorf("without a .flutree.yaml the JSON must not have config_sources: %v", doc)
		}
	})
	t.Run("file sdk.manager=none beats global fvm", func(t *testing.T) {
		calls, doc := run(t, "sdk:\n  manager: none\n")
		if len(calls) != 0 {
			t.Fatalf("the file's sdk.manager=none must override the global fvm; calls = %v", calls)
		}
		if sourcesOf(t, doc)["sdk.manager"] != "project" {
			t.Errorf("sdk.manager source = %v, want project", sourcesOf(t, doc)["sdk.manager"])
		}
	})
	t.Run("a file without sdk.manager leaves the global value in charge", func(t *testing.T) {
		calls, doc := run(t, "version: 1\n")
		if len(calls) != 1 {
			t.Fatalf("the global sdk.manager=fvm must apply; calls = %v", calls)
		}
		if sourcesOf(t, doc)["sdk.manager"] != "global" {
			t.Errorf("sdk.manager source = %v, want global", sourcesOf(t, doc)["sdk.manager"])
		}
	})
}

func TestProjectConfigInvalidValueIsAnInputErrorNamingFileAndKey(t *testing.T) {
	cases := []struct {
		name, yaml, key string
	}{
		{"sdk.manager", "sdk:\n  manager: bogus\n", "sdk.manager"},
		{"sync.update_local_base", "sync:\n  update_local_base: sometimes\n", "sync.update_local_base"},
		{"branch_template without {name}", "branch_template: fixed-branch\n", "branch_template"},
		{"branch_template unknown placeholder", "branch_template: feature/{user}/{name}\n", "branch_template"},
		{"packages not a list", "packages: core-pkg\n", "packages"},
		{"package_base not a mapping", "package_base: main\n", "package_base"},
		{"version", "version: 2\n", "version"},
		{"link_remote scalar", "link_remote: yes-please\n", "link_remote"},
		{"base_branch empty", "base_branch: \"\"\n", "base_branch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProjectScope(t, tc.yaml)
			res := ps.create(t, testEnv(ps.home), "ws-bad", "--no-package")
			res.requireCode(t, 2)
			if !strings.Contains(res.stderr, ".flutree.yaml") || !strings.Contains(res.stderr, tc.key) {
				t.Errorf("the error must name the file and the key %q:\n%s", tc.key, res.stderr)
			}
			if exists(filepath.Join(ps.home, "Documents", "worktrees", "ws-bad")) {
				t.Error("an invalid file must fail before anything is created")
			}
		})
	}
}

func TestProjectConfigMalformedYAMLIsAnInputError(t *testing.T) {
	ps := newProjectScope(t, "packages: [core-pkg\n")
	res := ps.create(t, testEnv(ps.home), "ws-bad", "--no-package")
	res.requireCode(t, 2)
	if !strings.Contains(res.stderr, ".flutree.yaml") {
		t.Errorf("the error must name the file:\n%s", res.stderr)
	}
}

func TestProjectConfigUnknownKeyWarnsButWorks(t *testing.T) {
	ps := newProjectScope(t, "colour: blue\nsdk:\n  manager: none\n  flavour: mint\n")
	res := ps.create(t, testEnv(ps.home), "ws-warn", "--no-package")
	res.requireCode(t, 0)
	if !strings.Contains(res.stderr, "[warning]") || !strings.Contains(res.stderr, "colour") || !strings.Contains(res.stderr, "sdk.flavour") {
		t.Errorf("unknown keys must warn on stderr (top level and nested):\n%s", res.stderr)
	}
	doc := decodeObject(t, res.stdout)
	warnings, _ := doc["config_warnings"].([]any)
	if len(warnings) != 2 {
		t.Errorf("config_warnings = %v, want the two unknown keys", doc["config_warnings"])
	}
}

func TestProjectConfigAbsentMeansUnchangedBehavior(t *testing.T) {
	ps := newProjectScope(t, "")
	env := testEnv(ps.home)
	res := ps.create(t, env, "ws-plain", "--no-package")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	record := recordOf(t, doc)
	if record["branch"] != "feature/ws-plain" || record["base_branch"] != "main" {
		t.Errorf("defaults changed: branch=%v base_branch=%v", record["branch"], record["base_branch"])
	}
	for _, key := range []string{"config_sources", "config_warnings"} {
		if _, present := doc[key]; present {
			t.Errorf("%s must not appear without a .flutree.yaml: %v", key, doc)
		}
	}
	if res.stderr != "" {
		t.Errorf("stderr must stay empty: %q", res.stderr)
	}

	// The dry-plan text has no config line either.
	text := runE2E(t, ps.root, env, "create", "ws-plain-2", "--scope", ps.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive")
	text.requireCode(t, 0)
	if strings.Contains(text.stdout, "Config decided") || strings.Contains(text.stdout, ".flutree.yaml") {
		t.Errorf("the human output must not mention the project config:\n%s", text.stdout)
	}
}

func TestProjectConfigHumanPlanNamesTheDecidingSources(t *testing.T) {
	ps := newProjectScope(t, "branch_template: task/{name}\n")
	res := runE2E(t, ps.root, testEnv(ps.home), "create", "ws-human", "--scope", ps.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "Config decided by") || !strings.Contains(res.stdout, ".flutree.yaml: branch") {
		t.Errorf("the dry plan must say which layer decided the branch:\n%s", res.stdout)
	}
}

func TestProjectConfigMCPPlanCreateUsesTheFile(t *testing.T) {
	ps := newProjectScope(t, fullProjectYAML)
	env := testEnv(ps.home)

	// Only the name, the root and the scope: the rest comes from the file.
	plan := toolJSON(t, ps.root, env, "plan_create", map[string]any{"name": "ws-mcp", "root_repo": "root-app", "scope": ps.scope})
	root := asMap(t, plan["root"])
	if root["branch"] != "task/ws-mcp" || root["base_branch"] != "develop" {
		t.Errorf("root = %v, want branch task/ws-mcp from develop", root)
	}
	pkgs := asSlice(t, plan["packages"])
	if len(pkgs) != 1 || asMap(t, pkgs[0])["repo_name"] != "core-pkg" || asMap(t, pkgs[0])["base_branch"] != "develop" {
		t.Errorf("packages = %v, want core-pkg from develop (packages + package_base)", plan["packages"])
	}
	if copyFiles := asSlice(t, plan["copy_root_files"]); !containsAny(copyFiles, "extra.txt") {
		t.Errorf("copy_root_files = %v, want extra.txt included", copyFiles)
	}
	sources := asMap(t, plan["config_sources"])
	if sources["branch"] != "project" || sources["packages"] != "project" || sources["base_branch"] != "project" {
		t.Errorf("config_sources = %v", sources)
	}
	if file, _ := plan["config_file"].(string); !strings.HasSuffix(file, ".flutree.yaml") {
		t.Errorf("config_file = %v", plan["config_file"])
	}
	if exists(filepath.Join(ps.home, "Documents", "worktrees", "ws-mcp")) {
		t.Error("plan_create must not create anything")
	}

	// Explicit arguments win over the file.
	explicit := toolJSON(t, ps.root, env, "plan_create", map[string]any{
		"name": "ws-mcp2", "root_repo": "root-app", "scope": ps.scope,
		"base_branch": "main", "branch": "mine/x", "packages": []string{}, "copy_root_files": []string{"other.txt"},
	})
	if r := asMap(t, explicit["root"]); r["branch"] != "mine/x" || r["base_branch"] != "main" {
		t.Errorf("explicit args must win: %v", r)
	}
	if got := asSlice(t, explicit["packages"]); len(got) != 0 {
		t.Errorf("an explicit empty packages list means root-only: %v", got)
	}
	explicitSources := asMap(t, explicit["config_sources"])
	if explicitSources["branch"] != "flag" || explicitSources["packages"] != "flag" || explicitSources["base_branch"] != "flag" {
		t.Errorf("config_sources = %v, want flag for the explicit values", explicitSources)
	}
}

func TestProjectConfigMCPPlanCreateWithoutFileKeepsRequiringInputs(t *testing.T) {
	ps := newProjectScope(t, "")
	env := testEnv(ps.home)

	if got := toolErrorCategory(t, ps.root, env, "plan_create", map[string]any{"name": "ws-x", "root_repo": "root-app", "scope": ps.scope}); got != "input" {
		t.Errorf("a missing base_branch without a file must stay an input error, got %q", got)
	}
	if got := toolErrorCategory(t, ps.root, env, "plan_create", map[string]any{
		"name": "ws-x", "root_repo": "root-app", "scope": ps.scope, "base_branch": "main", "packages": []string{"core-pkg"},
	}); got != "input" {
		t.Errorf("a package without a base branch must stay an input error, got %q", got)
	}

	plan := toolJSON(t, ps.root, env, "plan_create", map[string]any{"name": "ws-x", "root_repo": "root-app", "scope": ps.scope, "base_branch": "main"})
	if got := asSlice(t, plan["packages"]); len(got) != 0 {
		t.Errorf("omitted packages without a file means root-only: %v", got)
	}
	for _, key := range []string{"config_sources", "config_file"} {
		if _, present := plan[key]; present {
			t.Errorf("%s must not appear without a .flutree.yaml", key)
		}
	}
}

func TestProjectConfigMCPFilePackageWithoutBaseIsStillAnInputError(t *testing.T) {
	ps := newProjectScope(t, "packages: [core-pkg]\nbase_branch: main\n")
	got := toolErrorCategory(t, ps.root, testEnv(ps.home), "plan_create", map[string]any{"name": "ws-x", "root_repo": "root-app", "scope": ps.scope})
	if got != "input" {
		t.Errorf("a file package without a package_base must ask for one (input error), got %q", got)
	}
}

func TestProjectConfigAddRepoUsesTheFile(t *testing.T) {
	ps := newProjectScope(t, "package_base:\n  core-pkg: develop\n")
	env := testEnv(ps.home)
	ps.create(t, env, "ws-add", "--no-package").requireCode(t, 0)

	res := runE2E(t, ps.root, env, "add-repo", "ws-add", "--scope", ps.scope, "--repo", "core-pkg", "--non-interactive", "--json")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	if sourcesOf(t, doc)["package_base.core-pkg"] != "project" {
		t.Errorf("config_sources = %v, want package_base.core-pkg from the project", doc["config_sources"])
	}
	registry, err := os.ReadFile(filepath.Join(ps.home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(registry), `"base_branch": "develop"`) {
		t.Errorf("the attached package must start from develop (package_base of the file):\n%s", registry)
	}
}

func TestProjectConfigAddRepoWithoutFileKeepsTheMainDefault(t *testing.T) {
	ps := newProjectScope(t, "")
	env := testEnv(ps.home)
	ps.create(t, env, "ws-add", "--no-package").requireCode(t, 0)
	res := runE2E(t, ps.root, env, "add-repo", "ws-add", "--scope", ps.scope, "--repo", "core-pkg", "--non-interactive", "--json")
	res.requireCode(t, 0)
	if _, present := decodeObject(t, res.stdout)["config_sources"]; present {
		t.Errorf("without a file add-repo --json must not have config_sources")
	}
	registry, err := os.ReadFile(filepath.Join(ps.home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(registry), `"base_branch": "develop"`) || !strings.Contains(string(registry), `ws-add__pkg__core-pkg`) {
		t.Errorf("without a file the package base stays main:\n%s", registry)
	}
}

func TestProjectConfigGetShowsTheEffectiveValueAndItsSource(t *testing.T) {
	ps := newProjectScope(t, "sdk:\n  manager: puro\nbase_branch: develop\n")
	env := testEnv(ps.home)

	res := runE2E(t, t.TempDir(), env, "config", "get", "sdk.manager", "--project", ps.root)
	res.requireCode(t, 0)
	if strings.TrimSpace(res.stdout) != "puro (project)" {
		t.Errorf("config get with the file = %q, want 'puro (project)'", res.stdout)
	}
	js := runE2E(t, t.TempDir(), env, "config", "get", "base_branch", "--project", ps.root, "--json")
	js.requireCode(t, 0)
	if doc := decodeObject(t, js.stdout); doc["value"] != "develop" || doc["source"] != "project" {
		t.Errorf("json = %v", doc)
	}

	// A key the file does not set falls back to the global config, then the default.
	runE2E(t, t.TempDir(), env, "config", "set", "sync.update_local_base", "always").requireCode(t, 0)
	global := runE2E(t, t.TempDir(), env, "config", "get", "sync.update_local_base", "--project", ps.root)
	global.requireCode(t, 0)
	if strings.TrimSpace(global.stdout) != "always (global)" {
		t.Errorf("= %q, want 'always (global)'", global.stdout)
	}
	def := runE2E(t, t.TempDir(), env, "config", "get", "cleanup.stale_days", "--project", ps.root)
	def.requireCode(t, 0)
	if strings.TrimSpace(def.stdout) != "60 (default)" {
		t.Errorf("= %q, want '60 (default)'", def.stdout)
	}

	// Without --project the output is exactly what it was.
	plain := runE2E(t, t.TempDir(), env, "config", "get", "sdk.manager")
	plain.requireCode(t, 0)
	if strings.TrimSpace(plain.stdout) != "auto" {
		t.Errorf("config get without --project = %q, want auto", plain.stdout)
	}
}

func containsAny(values []any, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
