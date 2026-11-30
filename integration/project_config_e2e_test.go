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
// `develop` branch next to `main`. Per-project defaults live in the user's
// local config (HOME), set with `config set --project`; nothing is stored in
// the repository.
type projectScope struct {
	home  string
	scope string
	root  string
}

// kv is one `config set --project` key/value pair.
type kv [2]string

func newProjectScope(t *testing.T, settings ...kv) projectScope {
	t.Helper()
	ps := projectScope{home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace")}
	ps.root = filepath.Join(ps.scope, "root-app")
	for _, repo := range []string{"root-app", "core-pkg", "util-pkg"} {
		dir := filepath.Join(ps.scope, repo)
		initRepoWithPackageName(t, dir, strings.ReplaceAll(repo, "-", "_"))
		runGit(t, dir, "branch", "develop")
	}
	for _, setting := range settings {
		ps.set(t, setting[0], setting[1])
	}
	return ps
}

// set runs `config set --project <root> key value` and requires success.
func (ps projectScope) set(t *testing.T, key, value string) {
	t.Helper()
	runE2E(t, t.TempDir(), testEnv(ps.home), "config", "set", "--project", ps.root, key, value).requireCode(t, 0)
}

func (ps projectScope) configFile() string {
	return filepath.Join(ps.home, "Documents", "worktrees", ".flutree_config.json")
}

// canonicalRoot is the key the root is stored under in the config file.
func (ps projectScope) canonicalRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(ps.root)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(root)
}

// persistedProjects decodes the "projects" object of the local config file
// (nil when the file has none).
func (ps projectScope) persistedProjects(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(ps.configFile())
	if err != nil {
		t.Fatal(err)
	}
	projects, _ := decodeObject(t, string(raw))["projects"].(map[string]any)
	return projects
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

var fullProjectSettings = []kv{
	{"packages", "core-pkg"},
	{"base_branch", "develop"},
	{"package_base.core-pkg", "develop"},
	{"sdk.manager", "none"},
	{"sync.update_local_base", "never"},
	{"branch_template", "task/{name}"},
	{"copy_root_files", "extra.txt"},
}

func TestProjectConfigDefaultsComeFromTheLocalConfig(t *testing.T) {
	ps := newProjectScope(t, fullProjectSettings...)
	writeFile(t, filepath.Join(ps.root, "extra.txt"), "copied by copy_root_files\n")
	env := testEnv(ps.home)

	// No --package, --package-base, --branch, --base-branch or --copy-root-file:
	// everything comes from the project section of the local config.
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
		t.Errorf("a valid project config must not warn: %q", res.stderr)
	}
}

func TestProjectConfigFlagsOverrideTheProjectSection(t *testing.T) {
	ps := newProjectScope(t, fullProjectSettings...)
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
		t.Errorf("selected_packages = %v, want [util_pkg] (--package replaces the project's packages)", doc["selected_packages"])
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
	// Keys without a flag still come from the project section.
	if sources["sdk.manager"] != "project" {
		t.Errorf("config_sources[sdk.manager] = %v, want project", sources["sdk.manager"])
	}
}

func TestProjectConfigOverridesTheGlobalConfig(t *testing.T) {
	run := func(t *testing.T, settings ...kv) ([]string, map[string]any) {
		t.Helper()
		ps := newProjectScope(t, settings...)
		writeFile(t, filepath.Join(ps.root, ".fvmrc"), `{"flutter":"3.19.0"}`+"\n")
		tc := newFakeToolchain(t, 0)
		env := tc.env(ps.home)
		runE2E(t, ps.root, env, "config", "set", "sdk.manager", "fvm").requireCode(t, 0)
		res := ps.create(t, env, "ws-global", "--no-package")
		res.requireCode(t, 0)
		return sdkCalls(t, tc), decodeObject(t, res.stdout)
	}

	t.Run("no section: the global sdk.manager=fvm runs fvm and the output is unchanged", func(t *testing.T) {
		calls, doc := run(t)
		if len(calls) != 1 || !strings.HasPrefix(calls[0], "fvm use") {
			t.Fatalf("fvm calls = %v, want one `fvm use` (global config)", calls)
		}
		if _, present := doc["config_sources"]; present {
			t.Errorf("without a project section the JSON must not have config_sources: %v", doc)
		}
	})
	t.Run("project sdk.manager=none beats global fvm", func(t *testing.T) {
		calls, doc := run(t, kv{"sdk.manager", "none"})
		if len(calls) != 0 {
			t.Fatalf("the project's sdk.manager=none must override the global fvm; calls = %v", calls)
		}
		if sourcesOf(t, doc)["sdk.manager"] != "project" {
			t.Errorf("sdk.manager source = %v, want project", sourcesOf(t, doc)["sdk.manager"])
		}
	})
	t.Run("a section without sdk.manager leaves the global value in charge", func(t *testing.T) {
		calls, doc := run(t, kv{"base_branch", "main"})
		if len(calls) != 1 {
			t.Fatalf("the global sdk.manager=fvm must apply; calls = %v", calls)
		}
		if sourcesOf(t, doc)["sdk.manager"] != "global" {
			t.Errorf("sdk.manager source = %v, want global", sourcesOf(t, doc)["sdk.manager"])
		}
	})
	t.Run("another root's section does not apply", func(t *testing.T) {
		ps := newProjectScope(t)
		other := t.TempDir()
		runE2E(t, ps.root, testEnv(ps.home), "config", "set", "--project", other, "branch_template", "other/{name}").requireCode(t, 0)
		res := ps.create(t, testEnv(ps.home), "ws-other", "--no-package")
		res.requireCode(t, 0)
		if recordOf(t, decodeObject(t, res.stdout))["branch"] != "feature/ws-other" {
			t.Errorf("a section of another root leaked: %s", res.stdout)
		}
	})
}

func TestProjectConfigSetRejectsInvalidValuesWithoutWritingThem(t *testing.T) {
	cases := []struct{ name, key, value string }{
		{"sdk.manager", "sdk.manager", "bogus"},
		{"sync.update_local_base", "sync.update_local_base", "sometimes"},
		{"branch_template without {name}", "branch_template", "fixed-branch"},
		{"branch_template unknown placeholder", "branch_template", "feature/{user}/{name}"},
		{"packages with an empty item", "packages", "core-pkg,,util-pkg"},
		{"base_branch empty", "base_branch", " "},
		{"package_base without selector", "package_base", "main"},
		{"unknown key", "colour", "blue"},
		{"global-only key", "scope.root", "/tmp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := newProjectScope(t)
			res := runE2E(t, ps.root, testEnv(ps.home), "config", "set", "--project", ps.root, tc.key, tc.value)
			res.requireCode(t, 2)
			if !strings.Contains(res.stderr, strings.SplitN(tc.key, ".", 2)[0]) {
				t.Errorf("the error must name the key %q:\n%s", tc.key, res.stderr)
			}
			if projects := ps.persistedProjects(t); projects != nil {
				t.Errorf("an invalid value must not be persisted: %v", projects)
			}
		})
	}
	t.Run("missing project root", func(t *testing.T) {
		ps := newProjectScope(t)
		runE2E(t, ps.root, testEnv(ps.home), "config", "set", "--project", filepath.Join(ps.scope, "nope"), "base_branch", "develop").requireCode(t, 2)
	})
}

func TestProjectConfigHandEditedInvalidValueFailsCreateBeforeAnythingIsCreated(t *testing.T) {
	ps := newProjectScope(t, kv{"base_branch", "develop"})
	raw, err := os.ReadFile(ps.configFile())
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), `"base_branch": "develop"`, `"base_branch": "develop", "sdk_manager": "bogus"`, 1)
	if edited == string(raw) {
		t.Fatalf("test setup: base_branch not found in\n%s", raw)
	}
	writeFile(t, ps.configFile(), edited)

	res := ps.create(t, testEnv(ps.home), "ws-bad", "--no-package")
	res.requireCode(t, 2)
	if !strings.Contains(res.stderr, "sdk.manager") {
		t.Errorf("the error must name the key:\n%s", res.stderr)
	}
	if exists(filepath.Join(ps.home, "Documents", "worktrees", "ws-bad")) {
		t.Error("an invalid project config must fail before anything is created")
	}
}

func TestProjectConfigRepoFlutreeYAMLIsIgnored(t *testing.T) {
	ps := newProjectScope(t)
	writeFile(t, filepath.Join(ps.root, ".flutree.yaml"), "base_branch: develop\nbranch_template: yaml/{name}\npackages: [core-pkg]\nsdk:\n  manager: none\n")
	env := testEnv(ps.home)

	res := ps.create(t, env, "ws-yaml", "--no-package")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	record := recordOf(t, doc)
	if record["branch"] != "feature/ws-yaml" || record["base_branch"] != "main" {
		t.Errorf("a repo .flutree.yaml must be ignored: branch=%v base_branch=%v", record["branch"], record["base_branch"])
	}
	if _, present := doc["config_sources"]; present {
		t.Errorf("a repo .flutree.yaml must not produce config_sources: %v", doc)
	}
	get := runE2E(t, t.TempDir(), env, "config", "get", "base_branch", "--project", ps.root)
	get.requireCode(t, 0)
	if strings.TrimSpace(get.stdout) != "(default)" {
		t.Errorf("config get must not see the repo file: %q", get.stdout)
	}
	list := runE2E(t, t.TempDir(), env, "config", "list", "--project", ps.root, "--json")
	list.requireCode(t, 0)
	if settings := asSlice(t, decodeObject(t, list.stdout)["settings"]); len(settings) != 0 {
		t.Errorf("config list must not see the repo file: %v", settings)
	}
}

func TestProjectConfigNothingIsWrittenInsideTheRepo(t *testing.T) {
	ps := newProjectScope(t)
	before := runGit(t, ps.root, "status", "--porcelain", "--ignored")
	for _, setting := range fullProjectSettings {
		ps.set(t, setting[0], setting[1])
	}
	runE2E(t, ps.root, testEnv(ps.home), "config", "unset", "--project", ps.root, "branch_template").requireCode(t, 0)
	if after := runGit(t, ps.root, "status", "--porcelain", "--ignored"); after != before {
		t.Errorf("the repo must stay untouched:\nbefore: %q\nafter:  %q", before, after)
	}
	if exists(filepath.Join(ps.root, ".flutree")) {
		t.Error("no flutree file may appear in the repo")
	}
}

func TestProjectConfigSetPersistsUnderTheCanonicalRoot(t *testing.T) {
	ps := newProjectScope(t)
	res := runE2E(t, ps.root, testEnv(ps.home), "config", "set", "--project", ps.root+string(filepath.Separator)+".", "packages", "core-pkg, util-pkg", "--json")
	res.requireCode(t, 0)
	out := decodeObject(t, res.stdout)
	if out["key"] != "packages" || out["value"] != "core-pkg,util-pkg" || out["project"] != ps.canonicalRoot(t) {
		t.Errorf("json = %v", out)
	}
	ps.set(t, "package_base.core-pkg", "develop")
	section, ok := ps.persistedProjects(t)[ps.canonicalRoot(t)].(map[string]any)
	if !ok {
		t.Fatalf("no section under %s in %v", ps.canonicalRoot(t), ps.persistedProjects(t))
	}
	if pkgs := asSlice(t, section["packages"]); len(pkgs) != 2 || pkgs[0] != "core-pkg" || pkgs[1] != "util-pkg" {
		t.Errorf("persisted packages = %v", section["packages"])
	}
	if base := asMap(t, section["package_base"]); base["core-pkg"] != "develop" {
		t.Errorf("persisted package_base = %v", section["package_base"])
	}
}

func TestProjectConfigUnsetAndList(t *testing.T) {
	ps := newProjectScope(t, fullProjectSettings...)
	env := testEnv(ps.home)
	cwd := t.TempDir()

	list := runE2E(t, cwd, env, "config", "list", "--project", ps.root, "--json")
	list.requireCode(t, 0)
	doc := decodeObject(t, list.stdout)
	if doc["project"] != ps.canonicalRoot(t) {
		t.Errorf("project = %v", doc["project"])
	}
	got := map[string]string{}
	for _, e := range asSlice(t, doc["settings"]) {
		entry := asMap(t, e)
		if entry["source"] != "project" {
			t.Errorf("entry %v must come from the project", entry)
		}
		got[entry["key"].(string)] = entry["value"].(string)
	}
	want := map[string]string{
		"packages": "core-pkg", "base_branch": "develop", "package_base.core-pkg": "develop", "sdk.manager": "none",
		"sync.update_local_base": "never", "branch_template": "task/{name}", "copy_root_files": "extra.txt",
	}
	if len(got) != len(want) {
		t.Errorf("settings = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("settings[%s] = %q, want %q", k, got[k], v)
		}
	}
	text := runE2E(t, cwd, env, "config", "list", "--project", ps.root)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "branch_template=task/{name}\n") || !strings.Contains(text.stdout, "package_base.core-pkg=develop\n") {
		t.Errorf("text list = %q", text.stdout)
	}

	// Unset one key, then a package_base entry.
	runE2E(t, cwd, env, "config", "unset", "--project", ps.root, "branch_template").requireCode(t, 0)
	runE2E(t, cwd, env, "config", "unset", "--project", ps.root, "package_base.core-pkg").requireCode(t, 0)
	section := asMap(t, ps.persistedProjects(t)[ps.canonicalRoot(t)])
	if _, present := section["branch_template"]; present {
		t.Errorf("branch_template must be removed: %v", section)
	}
	if _, present := section["package_base"]; present {
		t.Errorf("an emptied package_base must be removed: %v", section)
	}
	if section["base_branch"] != "develop" {
		t.Errorf("other keys must stay: %v", section)
	}
	// The effective value falls back to the next layer.
	get := runE2E(t, cwd, env, "config", "get", "branch_template", "--project", ps.root)
	get.requireCode(t, 0)
	if strings.TrimSpace(get.stdout) != "(default)" {
		t.Errorf("get after unset = %q", get.stdout)
	}

	// Unsetting an absent key succeeds; an unknown key is an error.
	runE2E(t, cwd, env, "config", "unset", "--project", ps.root, "branch_template").requireCode(t, 0)
	runE2E(t, cwd, env, "config", "unset", "--project", ps.root, "colour").requireCode(t, 2)
	runE2E(t, cwd, env, "config", "unset", "branch_template").requireCode(t, 2) // needs --project

	// No key removes the whole section; the document drops "projects".
	other := t.TempDir()
	runE2E(t, cwd, env, "config", "set", "--project", other, "base_branch", "main").requireCode(t, 0)
	runE2E(t, cwd, env, "config", "unset", "--project", ps.root).requireCode(t, 0)
	projects := ps.persistedProjects(t)
	if _, present := projects[ps.canonicalRoot(t)]; present || len(projects) != 1 {
		t.Errorf("only the other root's section must remain: %v", projects)
	}
	empty := runE2E(t, cwd, env, "config", "list", "--project", ps.root, "--json")
	empty.requireCode(t, 0)
	if settings := asSlice(t, decodeObject(t, empty.stdout)["settings"]); len(settings) != 0 {
		t.Errorf("settings after unset = %v", settings)
	}
	runE2E(t, cwd, env, "config", "unset", "--project", other).requireCode(t, 0)
	if projects := ps.persistedProjects(t); projects != nil {
		t.Errorf("projects must be omitted once empty: %v", projects)
	}
}

func TestProjectConfigListWithoutProjectShowsGlobalKeysAndProjectRoots(t *testing.T) {
	ps := newProjectScope(t, kv{"base_branch", "develop"})
	env := testEnv(ps.home)
	runE2E(t, ps.root, env, "config", "set", "sdk.manager", "puro").requireCode(t, 0)

	res := runE2E(t, ps.root, env, "config", "list", "--json")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	sources := map[string]string{}
	for _, e := range asSlice(t, doc["settings"]) {
		entry := asMap(t, e)
		sources[entry["key"].(string)] = entry["value"].(string) + "/" + entry["source"].(string)
	}
	if sources["sdk.manager"] != "puro/global" || sources["cleanup.stale_days"] != "60/default" {
		t.Errorf("settings = %v", sources)
	}
	if roots := asSlice(t, doc["projects"]); len(roots) != 1 || roots[0] != ps.canonicalRoot(t) {
		t.Errorf("projects = %v", doc["projects"])
	}
}

func TestConfigWithoutProjectKeepsItsPreviousBehavior(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	cwd := t.TempDir()

	set := runE2E(t, cwd, env, "config", "set", "sdk.manager", "fvm")
	set.requireCode(t, 0)
	if set.stdout != "fvm\n" || set.stderr != "" {
		t.Errorf("config set output changed: %q / %q", set.stdout, set.stderr)
	}
	get := runE2E(t, cwd, env, "config", "get", "sdk.manager")
	get.requireCode(t, 0)
	if get.stdout != "fvm\n" {
		t.Errorf("config get output changed: %q", get.stdout)
	}
	js := runE2E(t, cwd, env, "config", "get", "sdk.manager", "--json")
	js.requireCode(t, 0)
	if doc := decodeObject(t, js.stdout); len(doc) != 2 || doc["key"] != "sdk.manager" || doc["value"] != "fvm" {
		t.Errorf("config get --json changed: %v", doc)
	}
	runE2E(t, cwd, env, "config", "set", "sdk.manager", "bogus").requireCode(t, 2)
	// Project-only keys stay unsupported without --project.
	runE2E(t, cwd, env, "config", "set", "packages", "core-pkg").requireCode(t, 2)
	runE2E(t, cwd, env, "config", "get", "base_branch").requireCode(t, 2)
	// No project section is written without --project.
	if projects := ps.persistedProjects(t); projects != nil {
		t.Errorf("config without --project must not create a project section: %v", projects)
	}
	raw, _ := os.ReadFile(ps.configFile())
	if strings.Contains(string(raw), "projects") {
		t.Errorf("the document must be unchanged in shape:\n%s", raw)
	}
}

func TestProjectConfigAbsentMeansUnchangedBehavior(t *testing.T) {
	ps := newProjectScope(t)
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
			t.Errorf("%s must not appear without a project section: %v", key, doc)
		}
	}
	if res.stderr != "" {
		t.Errorf("stderr must stay empty: %q", res.stderr)
	}

	// The dry-plan text has no config line either.
	text := runE2E(t, ps.root, env, "create", "ws-plain-2", "--scope", ps.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive")
	text.requireCode(t, 0)
	if strings.Contains(text.stdout, "Config decided") {
		t.Errorf("the human output must not mention the project config:\n%s", text.stdout)
	}
}

func TestProjectConfigHumanPlanNamesTheDecidingSources(t *testing.T) {
	ps := newProjectScope(t, kv{"branch_template", "task/{name}"})
	res := runE2E(t, ps.root, testEnv(ps.home), "create", "ws-human", "--scope", ps.scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "Config decided by") || !strings.Contains(res.stdout, "project config: branch") {
		t.Errorf("the dry plan must say which layer decided the branch:\n%s", res.stdout)
	}
}

func TestProjectConfigMCPPlanCreateUsesTheProjectSection(t *testing.T) {
	ps := newProjectScope(t, fullProjectSettings...)
	env := testEnv(ps.home)

	// Only the name, the root and the scope: the rest comes from the project section.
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
	if file, _ := plan["config_file"].(string); file != ps.configFile() {
		t.Errorf("config_file = %v", plan["config_file"])
	}
	if exists(filepath.Join(ps.home, "Documents", "worktrees", "ws-mcp")) {
		t.Error("plan_create must not create anything")
	}

	// Explicit arguments win over the project section.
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

func TestProjectConfigMCPPlanCreateWithoutSectionKeepsRequiringInputs(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)

	if got := toolErrorCategory(t, ps.root, env, "plan_create", map[string]any{"name": "ws-x", "root_repo": "root-app", "scope": ps.scope}); got != "input" {
		t.Errorf("a missing base_branch without a section must stay an input error, got %q", got)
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
			t.Errorf("%s must not appear without a project section", key)
		}
	}
}

func TestProjectConfigMCPProjectPackageWithoutBaseIsStillAnInputError(t *testing.T) {
	ps := newProjectScope(t, kv{"packages", "core-pkg"}, kv{"base_branch", "main"})
	got := toolErrorCategory(t, ps.root, testEnv(ps.home), "plan_create", map[string]any{"name": "ws-x", "root_repo": "root-app", "scope": ps.scope})
	if got != "input" {
		t.Errorf("a project package without a package_base must ask for one (input error), got %q", got)
	}
}

func TestProjectConfigAddRepoUsesTheProjectSection(t *testing.T) {
	ps := newProjectScope(t, kv{"package_base.core-pkg", "develop"})
	env := testEnv(ps.home)
	ps.create(t, env, "ws-add", "--no-package").requireCode(t, 0)

	res := runE2E(t, ps.root, env, "add-repo", "ws-add", "--scope", ps.scope, "--repo", "core-pkg", "--non-interactive", "--yes", "--json")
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
		t.Errorf("the attached package must start from develop (package_base of the project section):\n%s", registry)
	}
}

func TestProjectConfigAddRepoWithoutSectionKeepsTheMainDefault(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	ps.create(t, env, "ws-add", "--no-package").requireCode(t, 0)
	res := runE2E(t, ps.root, env, "add-repo", "ws-add", "--scope", ps.scope, "--repo", "core-pkg", "--non-interactive", "--yes", "--json")
	res.requireCode(t, 0)
	if _, present := decodeObject(t, res.stdout)["config_sources"]; present {
		t.Errorf("without a section add-repo --json must not have config_sources")
	}
	registry, err := os.ReadFile(filepath.Join(ps.home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(registry), `"base_branch": "develop"`) || !strings.Contains(string(registry), `ws-add__pkg__core-pkg`) {
		t.Errorf("without a section the package base stays main:\n%s", registry)
	}
}

func TestProjectConfigGetShowsTheEffectiveValueAndItsSource(t *testing.T) {
	ps := newProjectScope(t, kv{"sdk.manager", "puro"}, kv{"base_branch", "develop"})
	env := testEnv(ps.home)

	res := runE2E(t, t.TempDir(), env, "config", "get", "sdk.manager", "--project", ps.root)
	res.requireCode(t, 0)
	if strings.TrimSpace(res.stdout) != "puro (project)" {
		t.Errorf("config get with the project section = %q, want 'puro (project)'", res.stdout)
	}
	js := runE2E(t, t.TempDir(), env, "config", "get", "base_branch", "--project", ps.root, "--json")
	js.requireCode(t, 0)
	if doc := decodeObject(t, js.stdout); doc["value"] != "develop" || doc["source"] != "project" {
		t.Errorf("json = %v", doc)
	}

	// A key the project section does not set falls back to the global config, then the default.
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

// A package may be passed to the MCP create tools by absolute path while the
// project stores its package_base under a project-relative key, a folder name or
// an absolute path: every spelling names the same repository.
func TestProjectConfigMCPPackageBaseMatchesEverySelectorForm(t *testing.T) {
	for label, key := range map[string]string{
		"project-relative": "../core-pkg",
		"folder name":      "core-pkg",
		"absolute":         "", // filled in per scope
	} {
		t.Run(label, func(t *testing.T) {
			ps := newProjectScope(t)
			abs := filepath.Join(ps.scope, "core-pkg")
			if key == "" {
				key = abs
			}
			ps.set(t, "base_branch", "main")
			ps.set(t, "package_base."+key, "develop")
			env := testEnv(ps.home)
			plan := toolJSON(t, ps.root, env, "plan_create", map[string]any{
				"name": "ws-" + strings.ReplaceAll(label, " ", "-"), "root_repo": ps.root, "packages": []string{abs},
			})
			pkgs := asSlice(t, plan["packages"])
			if len(pkgs) != 1 || asMap(t, pkgs[0])["base_branch"] != "develop" {
				t.Errorf("packages = %v, want core-pkg from develop", plan["packages"])
			}
		})
	}
}

// An explicit empty copy_root_files overrides the project's list; omitting the
// argument keeps using the project value.
func TestProjectConfigMCPEmptyCopyRootFilesOverridesTheProject(t *testing.T) {
	ps := newProjectScope(t, kv{"base_branch", "main"}, kv{"copy_root_files", "extra.txt"})
	env := testEnv(ps.home)
	omitted := toolJSON(t, ps.root, env, "plan_create", map[string]any{"name": "ws-keep", "root_repo": "root-app", "scope": ps.scope})
	if got := asSlice(t, omitted["copy_root_files"]); !containsAny(got, "extra.txt") {
		t.Errorf("omitted copy_root_files must keep the project value, got %v", got)
	}
	empty := toolJSON(t, ps.root, env, "plan_create", map[string]any{"name": "ws-empty", "root_repo": "root-app", "scope": ps.scope, "copy_root_files": []string{}})
	if got := asSlice(t, empty["copy_root_files"]); containsAny(got, "extra.txt") {
		t.Errorf("an explicit empty copy_root_files must drop the project value, got %v", got)
	}
	if asMap(t, empty["config_sources"])["copy_root_files"] != "flag" {
		t.Errorf("config_sources = %v, want flag for copy_root_files", empty["config_sources"])
	}
}
