//go:build !windows

// Not built on Windows: uses symlinks, sh scripts and POSIX path strings.

package integration_test

// Acceptance cases of catalog sections 1-8 (installation, config, discovery,
// create, status). Test names carry the catalog ID, e.g. TestACC_INS01_...

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// accSetupEnv is testEnv with git prompts disabled and a private pub cache.
func accSetupEnv(home string) []string {
	return append(testEnv(home), "GIT_TERMINAL_PROMPT=0", "PUB_CACHE="+filepath.Join(home, ".pub-cache"))
}

// ------------------------------------------------------------------ INS-01

// accSetupScoopLayout simulates a Scoop install on a unix filesystem: the real
// binary lives in scoop/apps/flutree/<version>/, scoop/shims/flutree is the
// stable shim on PATH and scoop/apps/flutree/current is the stable alias.
type accSetupScoopLayout struct {
	home    string
	shims   string
	current string // scoop/apps/flutree/current (symlink to the version dir)
	app     string // scoop/apps/flutree/9.9.9/flutree
	shim    string // scoop/shims/flutree (symlink to app)
	alias   string // scoop/apps/flutree/current/flutree
}

func newAccSetupScoopLayout(t *testing.T) accSetupScoopLayout {
	t.Helper()
	root := realPath(t, t.TempDir())
	home := realPath(t, t.TempDir())
	versionDir := filepath.Join(root, "scoop", "apps", "flutree", "9.9.9")
	mustMkdir(t, versionDir)
	mustMkdir(t, filepath.Join(root, "scoop", "shims"))
	data, err := os.ReadFile(buildCLI(t))
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(versionDir, "flutree")
	if err := os.WriteFile(app, data, 0o755); err != nil {
		t.Fatal(err)
	}
	l := accSetupScoopLayout{home: home, shims: filepath.Join(root, "scoop", "shims"), app: app}
	l.shim = filepath.Join(l.shims, "flutree")
	if err := os.Symlink(app, l.shim); err != nil {
		t.Fatal(err)
	}
	l.current = filepath.Join(root, "scoop", "apps", "flutree", "current")
	if err := os.Symlink(versionDir, l.current); err != nil {
		t.Fatal(err)
	}
	l.alias = filepath.Join(l.current, "flutree")
	mustMkdir(t, filepath.Join(home, ".cursor"))
	return l
}

func (l accSetupScoopLayout) cursorFile() string { return filepath.Join(l.home, ".cursor", "mcp.json") }

// run executes bin (reached through its path) with pathDir first on PATH.
func (l accSetupScoopLayout) run(t *testing.T, bin, pathDir string, args ...string) e2eResult {
	t.Helper()
	env := testEnvWithPath(l.home, pathDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return runE2EWith(t, bin, l.home, env, args...)
}

func TestACC_INS01_ScoopLayoutWritesTheShimNeverTheVersionDirectory(t *testing.T) {
	t.Run("shim on PATH", func(t *testing.T) {
		l := newAccSetupScoopLayout(t)
		res := l.run(t, l.shim, l.shims, "mcp", "install", "--client", "cursor")
		res.requireCode(t, 0)
		got := cursorCommand(t, l.cursorFile())
		if got != l.shim {
			t.Fatalf("command = %q, want the scoop shim %q", got, l.shim)
		}
		if strings.Contains(got, filepath.Join("apps", "flutree", "9.9.9")) {
			t.Fatalf("the versioned scoop directory must never be written: %q", got)
		}
	})

	t.Run("current alias on PATH", func(t *testing.T) {
		l := newAccSetupScoopLayout(t)
		res := l.run(t, l.alias, l.current, "mcp", "install", "--client", "cursor")
		res.requireCode(t, 0)
		got := cursorCommand(t, l.cursorFile())
		if got != l.alias {
			t.Fatalf("command = %q, want the stable alias %q", got, l.alias)
		}
		if strings.Contains(got, "9.9.9") {
			t.Fatalf("the versioned scoop directory must never be written: %q", got)
		}
	})

	t.Run("dry run names the avoided path and writes nothing", func(t *testing.T) {
		l := newAccSetupScoopLayout(t)
		res := l.run(t, l.shim, l.shims, "mcp", "install", "--client", "cursor", "--dry-run")
		res.requireCode(t, 0)
		if !strings.Contains(res.stdout, l.shim) || !strings.Contains(res.stdout, "avoided versioned path "+l.app) {
			t.Fatalf("dry run must show the shim and the avoided versioned path:\n%s", res.stdout)
		}
		if exists(l.cursorFile()) {
			t.Fatal("dry run must not write the config")
		}
	})

	t.Run("repair rewrites a stale versioned entry to the shim", func(t *testing.T) {
		l := newAccSetupScoopLayout(t)
		gone := filepath.Join(filepath.Dir(filepath.Dir(l.app)), "9.8.0", "flutree") // deleted by an upgrade
		mustWrite(t, l.cursorFile(), `{"mcpServers":{"flutree":{"type":"stdio","command":"`+gone+`","args":["mcp","serve"]}}}`)
		res := l.run(t, l.shim, l.shims, "mcp", "install", "--repair", "--client", "cursor")
		res.requireCode(t, 0)
		if got := cursorCommand(t, l.cursorFile()); got != l.shim {
			t.Fatalf("command = %q, want %q", got, l.shim)
		}
	})
}

// ------------------------------------------------------------------ INS-03

type accSetupClient struct {
	name string
	file func(home string) string
	// seed builds a config whose flutree entry points at command. It holds
	// another server, unrelated keys, custom key order and indentation, and
	// comments where the format has them.
	seed func(command string) string
}

func accSetupClients() []accSetupClient {
	return []accSetupClient{
		{"claude-code", func(h string) string { return filepath.Join(h, ".claude.json") }, func(c string) string {
			return "{\n    \"numStartups\": 12,\n    \"mcpServers\": {\n        \"zeta\": {\"command\": \"/usr/bin/zeta\", \"args\": [\"--x\"]},\n" +
				"        \"flutree\": {\n            \"type\": \"stdio\",\n            \"command\": \"" + c + "\",\n            \"args\": [\"mcp\", \"serve\"]\n        },\n" +
				"        \"alpha\": {\"command\": \"/usr/bin/alpha\"}\n    },\n    \"theme\": \"dark\"\n}\n"
		}},
		{"codex", func(h string) string { return filepath.Join(h, ".codex", "config.toml") }, func(c string) string {
			return "# my codex settings\nmodel = \"gpt\"   # keep this one\n\n[mcp_servers.zeta]\ncommand = \"/usr/bin/zeta\" # first\n\n" +
				"# flutree below\n[mcp_servers.flutree]\ncommand = \"" + c + "\"   # versioned\nargs = [\"mcp\", \"serve\"]\nstartup_timeout_sec = 20\n\n" +
				"[mcp_servers.flutree.env]\nTOKEN = \"abc\"\n\n[mcp_servers.alpha]\ncommand = \"/usr/bin/alpha\"\n"
		}},
		{"cursor", func(h string) string { return filepath.Join(h, ".cursor", "mcp.json") }, func(c string) string {
			return "{\n\t\"mcpServers\": {\n\t\t\"zeta\": {\"command\": \"/usr/bin/zeta\"},\n\t\t\"flutree\": {\n\t\t\t\"type\": \"stdio\",\n\t\t\t\"command\": \"" + c + "\",\n\t\t\t\"args\": [\"mcp\", \"serve\"]\n\t\t},\n" +
				"\t\t\"alpha\": {\"command\": \"/usr/bin/alpha\"}\n\t},\n\t\"theme\": \"dark\"\n}\n"
		}},
		{"vscode", func(h string) string { return filepath.Join(appDir(h, "Code"), "User", "mcp.json") }, func(c string) string {
			return "{\n  // my servers\n  \"servers\": {\n    \"zeta\": { \"command\": \"/usr/bin/zeta\" }, // first\n    /* flutree entry */\n" +
				"    \"flutree\": {\n      \"type\": \"stdio\",\n      \"command\": \"" + c + "\",\n      \"args\": [\"mcp\", \"serve\"],\n    },\n    \"alpha\": { \"command\": \"/usr/bin/alpha\" },\n  },\n  \"inputs\": [],\n}\n"
		}},
		{"gemini", func(h string) string { return filepath.Join(h, ".gemini", "settings.json") }, func(c string) string {
			return "{\n  \"theme\": \"Default\",\n  \"mcpServers\": {\n    \"zeta\": {\"command\": \"/usr/bin/zeta\"},\n    \"flutree\": {\n      \"command\": \"" + c + "\",\n      \"args\": [\"mcp\", \"serve\"]\n    },\n    \"alpha\": {\"command\": \"/usr/bin/alpha\"}\n  },\n  \"selectedAuthType\": \"oauth\"\n}\n"
		}},
		{"opencode", func(h string) string { return filepath.Join(h, ".config", "opencode", "opencode.json") }, func(c string) string {
			return "{\n  // opencode settings\n  \"theme\": \"opencode\",\n  \"mcp\": {\n    \"servers\": {\n      \"zeta\": {\"type\": \"local\", \"command\": [\"/usr/bin/zeta\"]},\n" +
				"      \"flutree\": {\n        \"type\": \"local\",\n        \"command\": [\"" + c + "\", \"mcp\", \"serve\"],\n        \"environment\": {\"TOKEN\": \"abc\"}\n      },\n" +
				"      \"alpha\": {\"type\": \"local\", \"command\": [\"/usr/bin/alpha\"]}\n    }\n  }\n}\n"
		}},
	}
}

func TestACC_INS03_RepairKeepsEveryByteOutsideTheFlutreeEntry(t *testing.T) {
	variants := map[string]func(string) string{
		"lf-trailing-newline": func(s string) string { return s },
		"crlf-no-trailing-newline": func(s string) string {
			return strings.TrimSuffix(strings.ReplaceAll(s, "\n", "\r\n"), "\r\n")
		},
	}
	for _, client := range accSetupClients() {
		for variant, transform := range variants {
			t.Run(client.name+"/"+variant, func(t *testing.T) {
				b := newBrewLayout(t)
				file := client.file(b.home)
				seed := transform(client.seed(b.cellar))
				if strings.Count(seed, b.cellar) != 1 {
					t.Fatalf("fixture must hold the versioned path exactly once:\n%s", seed)
				}
				mustWrite(t, file, seed)

				res := b.run(t, "mcp", "install", "--repair", "--client", client.name)
				res.requireCode(t, 0)

				want := strings.Replace(seed, b.cellar, b.shim, 1)
				got, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != want {
					t.Fatalf("only the command of the flutree entry may change.\nwant %q\ngot  %q", want, got)
				}
				backups := backupsOf(t, file)
				if len(backups) != 1 {
					t.Fatalf("expected one backup of the changed file, got %v", backups)
				}
				if data, _ := os.ReadFile(backups[0]); string(data) != seed {
					t.Fatalf("the backup must hold the original bytes:\n%q", data)
				}
				if !strings.Contains(res.stdout, backups[0]) {
					t.Fatalf("the backup path must be reported:\n%s", res.stdout)
				}
				// Re-running changes nothing and creates no second backup.
				again := b.run(t, "mcp", "install", "--repair", "--client", client.name)
				again.requireCode(t, 0)
				if data, _ := os.ReadFile(file); string(data) != want {
					t.Fatalf("a second repair must not change the file:\n%q", data)
				}
				if len(backupsOf(t, file)) != 1 {
					t.Fatalf("a no-op repair must not back up again: %v", backupsOf(t, file))
				}
			})
		}
	}
}

// ------------------------------------------------------------------ CFG-01

func TestACC_CFG01_ConfigShowOriginOnAFreshHomeReportsEveryKeyAsDefault(t *testing.T) {
	home := t.TempDir()
	env := accSetupEnv(home)
	res := runE2E(t, t.TempDir(), env, "config", "show", "--origin")
	res.requireCode(t, 0)
	lines := strings.Split(strings.TrimSpace(res.stdout), "\n")
	want := map[string]bool{
		"scope.root= (default)":                true,
		"workspace.generate=true (default)":    true,
		"sdk.manager=auto (default)":           true,
		"cleanup.stale_days=60 (default)":      true,
		"sync.update_local_base=ask (default)": true,
		"create.base_source=local (default)":   true,
		"profile.source= (default)":            true,
	}
	if len(lines) != len(want) {
		t.Fatalf("expected %d keys, got %d:\n%s", len(want), len(lines), res.stdout)
	}
	for _, line := range lines {
		if !want[line] {
			t.Errorf("unexpected line %q in:\n%s", line, res.stdout)
		}
	}
	if res.stderr != "" {
		t.Errorf("stderr must be empty: %q", res.stderr)
	}

	js := runE2E(t, t.TempDir(), env, "config", "show", "--json")
	js.requireCode(t, 0)
	var doc struct {
		Schema   string                                `json:"schema"`
		Settings []struct{ Key, Value, Source string } `json:"settings"`
	}
	decodeJSONInto(t, js.stdout, &doc)
	if doc.Schema != "flutree.config_show/v1" || len(doc.Settings) != len(want) {
		t.Fatalf("json = %s", js.stdout)
	}
	for _, s := range doc.Settings {
		if s.Source != "default" {
			t.Errorf("%s source = %q, want default", s.Key, s.Source)
		}
	}
	// A project without a section or profile also reports defaults only.
	ps := newProjectScope(t)
	proj := runE2E(t, t.TempDir(), accSetupEnv(ps.home), "config", "show", "--project", ps.root, "--origin")
	proj.requireCode(t, 0)
	for _, line := range strings.Split(strings.TrimSpace(proj.stdout), "\n") {
		if !strings.HasSuffix(line, " (default)") {
			t.Errorf("a project with no section must report defaults only: %q", line)
		}
	}
	// Reading twice gives the same answer (the first read may create the empty config scaffold).
	again := runE2E(t, t.TempDir(), env, "config", "show", "--origin")
	again.requireCode(t, 0)
	if again.stdout != res.stdout {
		t.Errorf("a second show must print the same:\n%s\n--- was\n%s", again.stdout, res.stdout)
	}
}

// ------------------------------------------------------------------ CFG-02

func TestACC_CFG02_PrecedenceFlagThenUserThenProfileThenDefault(t *testing.T) {
	ps := newProjectScope(t)
	for _, repo := range []string{"root-app", "core-pkg", "util-pkg"} {
		runGit(t, filepath.Join(ps.scope, repo), "branch", "release")
	}
	env := accSetupEnv(ps.home)
	create := func(name string, extra ...string) (record map[string]any, sources map[string]any) {
		t.Helper()
		res := ps.create(t, env, name, append([]string{"--no-package"}, extra...)...)
		res.requireCode(t, 0)
		doc := decodeObject(t, res.stdout)
		return recordOf(t, doc), sourcesOf(t, doc)
	}
	check := func(label string, record, sources map[string]any, base, source string) {
		t.Helper()
		if record["base_branch"] != base || sources["base_branch"] != source {
			t.Errorf("%s: base_branch = %v (%v), want %s (%s)", label, record["base_branch"], sources["base_branch"], base, source)
		}
	}

	// default: a project section that does not decide base_branch.
	ps.set(t, "branch_template", "t/{name}")
	record, sources := create("ws-default")
	check("default", record, sources, "main", "default")

	// profile only.
	file := writeProfileFile(t, originOf(t, ps.root), "base_branch: release\nsdk:\n  manager: none\n")
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
	record, sources = create("ws-profile")
	check("profile", record, sources, "release", "profile:acme")

	// user (project section) beats the profile.
	ps.set(t, "base_branch", "develop")
	record, sources = create("ws-user")
	check("user", record, sources, "develop", "project")

	// flag beats both.
	record, sources = create("ws-flag", "--base-branch", "main")
	check("flag", record, sources, "main", "flag")

	// The same chain for a key that also has a global value: global < profile < user.
	show := func() string {
		t.Helper()
		res := runE2E(t, t.TempDir(), env, "config", "get", "sdk.manager", "--project", ps.root)
		res.requireCode(t, 0)
		return strings.TrimSpace(res.stdout)
	}
	runE2E(t, t.TempDir(), env, "profile", "remove", "acme", "--yes").requireCode(t, 0)
	if got := show(); got != "auto (default)" {
		t.Errorf("sdk.manager with no layer = %q", got)
	}
	runE2E(t, t.TempDir(), env, "config", "set", "sdk.manager", "puro").requireCode(t, 0)
	if got := show(); got != "puro (global)" {
		t.Errorf("sdk.manager global = %q", got)
	}
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
	if got := show(); got != "none (profile:acme)" {
		t.Errorf("sdk.manager profile over global = %q", got)
	}
	ps.set(t, "sdk.manager", "fvm")
	if got := show(); got != "fvm (project)" {
		t.Errorf("sdk.manager user over profile = %q", got)
	}
	out := runE2E(t, t.TempDir(), env, "config", "show", "--project", ps.root, "--origin")
	out.requireCode(t, 0)
	if !strings.Contains(out.stdout, "sdk.manager=fvm (project)\n") || !strings.Contains(out.stdout, "base_branch=develop (project)\n") {
		t.Errorf("config show --origin must print each deciding source:\n%s", out.stdout)
	}
}

// ------------------------------------------------------------------ DSC-02

func TestACC_DSC02_SubdirRepositoryListsEveryPackageAsRepoColonSubpath(t *testing.T) {
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	// F-SUBDIR: one repository, pkg_a/ and pkg_b/, no root pubspec.yaml.
	mono := filepath.Join(scope, "mono")
	initHubRepo(t, mono, map[string]string{
		"pkg_a/pubspec.yaml": "name: pkg_a\n" + subSDK,
		"pkg_b/pubspec.yaml": "name: pkg_b\n" + subSDK,
		"build/pubspec.yaml": "name: generated\n" + subSDK, // generated trees are never packages
	})
	// An ordinary repository next to it keeps its previous row.
	initRepoWithPackageName(t, filepath.Join(scope, "app"), "app_pkg")
	env := accSetupEnv(home)

	found := toolJSON(t, scope, env, "discover_repos", map[string]any{"scope": scope})
	type row struct{ name, pkg, sub, selector, root string }
	var rows []row
	for _, item := range asSlice(t, found["repos"]) {
		m := asMap(t, item)
		rows = append(rows, row{m["name"].(string), m["package_name"].(string), strOr(m["subpath"]), strOr(m["selector"]), m["repo_root"].(string)})
	}
	if len(rows) != 3 {
		t.Fatalf("expected app plus the two packages of mono, got %+v", rows)
	}
	seen := map[string]row{}
	for _, r := range rows {
		seen[r.pkg] = r
	}
	for _, pkg := range []string{"pkg_a", "pkg_b"} {
		r, ok := seen[pkg]
		if !ok || r.selector != "mono:"+pkg || r.sub != pkg || r.name != "mono" || r.root != mono {
			t.Errorf("package %s row = %+v, want selector mono:%s subpath %s repo_root %s", pkg, r, pkg, pkg, mono)
		}
	}
	if _, ok := seen["generated"]; ok {
		t.Error("a package under build/ must not be listed")
	}
	if r := seen["app_pkg"]; r.sub != "" || r.selector != "" && r.selector != "app" {
		t.Errorf("an ordinary repository keeps its plain row: %+v", r)
	}
}

func strOr(v any) string {
	s, _ := v.(string)
	return s
}

// ------------------------------------------------------------------ CRT-02

func TestACC_CRT02_SingleRepoCreateMakesWorktreeBranchRegistryAndWorkspaceFileButNoOverrides(t *testing.T) {
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	repo := filepath.Join(scope, "root-app")
	initRepoWithPackageName(t, repo, "root_app")
	env := accSetupEnv(home)
	sourceHead := sha(t, repo, "HEAD")

	res := runE2E(t, repo, env, "create", "single-ticket", "--scope", scope, "--root-repo", "root-app", "--no-package", "--yes", "--non-interactive", "--json")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	record := recordOf(t, doc)

	container := filepath.Join(home, "Documents", "worktrees", "single-ticket")
	wt := filepath.Join(container, "root", "root-app")
	if record["branch"] != "feature/single-ticket" || record["path"] != wt || record["name"] != "single-ticket" || record["status"] != "active" || record["repo_root"] != repo {
		t.Fatalf("record = %v", record)
	}
	// worktree + branch
	if got := strings.TrimSpace(runGit(t, wt, "branch", "--show-current")); got != "feature/single-ticket" {
		t.Errorf("worktree branch = %q", got)
	}
	if got := sha(t, wt, "HEAD"); got != sourceHead {
		t.Errorf("worktree must start from the base: %s vs %s", got, sourceHead)
	}
	if list := runGit(t, repo, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+wt) {
		t.Errorf("git worktree list must include %s:\n%s", wt, list)
	}
	// registry entry
	regBytes, err := os.ReadFile(filepath.Join(home, "Documents", "worktrees", ".worktrees_registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reg struct {
		Records []map[string]any `json:"records"`
	}
	decodeJSONInto(t, string(regBytes), &reg)
	if len(reg.Records) != 1 || reg.Records[0]["name"] != "single-ticket" || reg.Records[0]["branch"] != "feature/single-ticket" || reg.Records[0]["path"] != wt {
		t.Errorf("registry = %s", regBytes)
	}
	// .code-workspace
	wsFile := filepath.Join(container, "single-ticket.code-workspace")
	if doc["workspace_path"] != wsFile {
		t.Errorf("workspace_path = %v, want %s", doc["workspace_path"], wsFile)
	}
	raw, err := os.ReadFile(wsFile)
	if err != nil {
		t.Fatalf("the .code-workspace file must exist: %v", err)
	}
	var ws struct {
		Folders []struct{ Path string } `json:"folders"`
	}
	decodeJSONInto(t, string(raw), &ws)
	if len(ws.Folders) != 1 || ws.Folders[0].Path != "root/root-app" {
		t.Errorf("workspace folders = %+v", ws.Folders)
	}
	// no pubspec_overrides.yaml anywhere in the workspace, and nothing to commit.
	if exists(filepath.Join(wt, "pubspec_overrides.yaml")) {
		t.Error("a root-only workspace must not get pubspec_overrides.yaml")
	}
	var found []string
	_ = filepath.WalkDir(container, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "pubspec_overrides.yaml" {
			found = append(found, p)
		}
		return nil
	})
	if len(found) != 0 {
		t.Errorf("pubspec_overrides.yaml found: %v", found)
	}
	if status := gitStatusPorcelain(t, wt); status != "" {
		t.Errorf("the new worktree must be clean:\n%s", status)
	}
	if status := gitStatusPorcelain(t, repo); status != "" {
		t.Errorf("the source repository must stay clean:\n%s", status)
	}
}

// ------------------------------------------------------------------ CRT-04

// newAccSetupHub builds F-HUB: root depends only on HUB (a git dependency with
// path: hub_pkg, in a repository that is not a workspace member); HUB depends
// on A and B; A depends on HUB; B is a leaf. Every repository has a local
// bare origin.
type accSetupHub struct {
	home, scope string
	root        string
	env         []string
	wt          map[string]string
}

func newAccSetupHub(t *testing.T) accSetupHub {
	t.Helper()
	h := accSetupHub{home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace"), wt: map[string]string{}}
	h.env = accSetupEnv(h.home)
	origin := map[string]string{}
	for repo, name := range map[string]string{"root-app": "root_app", "pkg-a": "pkg_a", "pkg-b": "pkg_b"} {
		initRepoWithPackageName(t, filepath.Join(h.scope, repo), name)
		origin[repo] = strings.TrimSpace(runGit(t, filepath.Join(h.scope, repo), "remote", "get-url", "origin"))
	}
	h.root = filepath.Join(h.scope, "root-app")
	gitDep := func(name, url, path string) string {
		s := "  " + name + ":\n    git:\n      url: " + url + "\n      ref: main\n"
		if path != "" {
			s += "      path: " + path + "\n"
		}
		return s
	}
	// The hub lives outside the scope: it is a dependency, not a member.
	hubDir := filepath.Join(t.TempDir(), "hub-repo")
	initHubRepo(t, hubDir, map[string]string{
		"hub_pkg/pubspec.yaml": "name: hub_pkg\n" + linkSDK + "\ndependencies:\n" + gitDep("pkg_a", origin["pkg-a"], "") + gitDep("pkg_b", origin["pkg-b"], ""),
	})
	hubOrigin := strings.TrimSpace(runGit(t, hubDir, "remote", "get-url", "origin"))
	hubDep := gitDep("hub_pkg", hubOrigin, "hub_pkg")
	writeFile(t, filepath.Join(h.scope, "root-app", "pubspec.yaml"), "name: root_app\n"+linkSDK+"\ndependencies:\n"+hubDep)
	writeFile(t, filepath.Join(h.scope, "pkg-a", "pubspec.yaml"), "name: pkg_a\n"+linkSDK+"\ndependencies:\n"+hubDep)
	writeFile(t, filepath.Join(h.scope, "pkg-a", "lib", "pkg_a.dart"), "String aSource() => 'a-source';\n")
	writeFile(t, filepath.Join(h.scope, "pkg-b", "pubspec.yaml"), "name: pkg_b\n"+linkSDK)
	writeFile(t, filepath.Join(h.scope, "pkg-b", "lib", "pkg_b.dart"), "String bSource() => 'b-source';\n")
	for _, repo := range []string{"root-app", "pkg-a", "pkg-b"} {
		dir := filepath.Join(h.scope, repo)
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "commit", "-m", "pubspec")
		runGit(t, dir, "push", "origin", "main")
	}
	return h
}

func TestACC_CRT04_HubWorkspaceRootResolvesPackagesFromTheWorktreesThoughReachedViaTheHub(t *testing.T) {
	h := newAccSetupHub(t)
	runE2E(t, h.root, h.env, "create", "hub-ticket", "--scope", h.scope, "--root-repo", "root-app",
		"--package", "pkg-a", "--package-base", "pkg-a=main", "--package", "pkg-b", "--package-base", "pkg-b=main",
		"--yes", "--non-interactive").requireCode(t, 0)
	base := filepath.Join(h.home, "Documents", "worktrees", "hub-ticket")
	rootWT := filepath.Join(base, "root", "root-app")
	aWT := filepath.Join(base, "packages", "pkg-a")
	bWT := filepath.Join(base, "packages", "pkg-b")

	// Generated overrides: both packages by path, the hub is not overridden.
	got := readOverrides(t, rootWT)
	for pkg, wt := range map[string]string{"pkg_a": aWT, "pkg_b": bWT} {
		if target := overridePathTarget(t, rootWT, got[pkg]); target != wt {
			t.Errorf("root override for %s resolves to %s, want the worktree %s", pkg, target, wt)
		}
	}
	if _, ok := got["hub_pkg"]; ok {
		t.Errorf("the hub is not a workspace member and must not be overridden: %v", got)
	}
	if !isGitIgnored(t, rootWT, "pubspec_overrides.yaml") || gitStatusPorcelain(t, rootWT) != "" {
		t.Error("pubspec_overrides.yaml must stay out of git and the root worktree clean")
	}

	dart, err := exec.LookPath("dart")
	if err != nil {
		t.Skip("dart is not on PATH: only the generated pubspec_overrides.yaml was asserted")
	}
	writeFile(t, filepath.Join(aWT, "lib", "pkg_a.dart"), "String aSource() => 'a-worktree';\n")
	writeFile(t, filepath.Join(bWT, "lib", "pkg_b.dart"), "String bSource() => 'b-worktree';\n")
	writeFile(t, filepath.Join(rootWT, "bin", "main.dart"), "import 'package:pkg_a/pkg_a.dart';\nimport 'package:pkg_b/pkg_b.dart';\n\nvoid main() => print('${aSource()} ${bSource()}');\n")
	runDart(t, dart, rootWT, h.env, "pub", "get")
	var cfg struct {
		Packages []struct{ Name, RootURI string } `json:"packages"`
	}
	cfgBytes, err := os.ReadFile(filepath.Join(rootWT, ".dart_tool", "package_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		t.Fatal(err)
	}
	resolved := map[string]string{}
	for _, p := range cfg.Packages {
		root := strings.TrimPrefix(p.RootURI, "file://")
		if !filepath.IsAbs(root) {
			root = filepath.Join(rootWT, ".dart_tool", filepath.FromSlash(root))
		}
		resolved[p.Name] = realPath(t, filepath.Clean(root))
	}
	if resolved["pkg_a"] != realPath(t, aWT) || resolved["pkg_b"] != realPath(t, bWT) {
		t.Fatalf("package_config.json must resolve pkg_a and pkg_b from the worktrees: %v", resolved)
	}
	if out := runDart(t, dart, rootWT, h.env, "run", "bin/main.dart"); !strings.Contains(out, "a-worktree b-worktree") {
		t.Fatalf("root did not compile against the worktrees; dart run output:\n%s", out)
	}
}

// ------------------------------------------------------------------ CRT-07

// accSetupSyncRepo is a root-app whose origin/main is two commits ahead of the
// local main, which stays checked out in the source repository.
type accSetupSyncRepo struct {
	home, scope, repo, remote string
	env                       []string
}

func newAccSetupSyncRepo(t *testing.T) accSetupSyncRepo {
	t.Helper()
	s := accSetupSyncRepo{home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace")}
	s.repo = filepath.Join(s.scope, "root-app")
	initRepoWithPackageName(t, s.repo, "root_app")
	s.env = accSetupEnv(s.home)
	s.remote = strings.TrimSpace(runGit(t, s.repo, "remote", "get-url", "origin"))
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "--branch", "main", s.remote, clone)
	runGit(t, clone, "config", "user.email", "flutree@example.com")
	runGit(t, clone, "config", "user.name", "Flutree Tests")
	for _, name := range []string{"upstream-1.txt", "upstream-2.txt"} {
		writeFile(t, filepath.Join(clone, name), "upstream\n")
		runGit(t, clone, "add", ".")
		runGit(t, clone, "commit", "-m", name)
	}
	runGit(t, clone, "push", "origin", "main")
	return s
}

// createSynced runs `create` with the remote sync accepted (the prompts are
// answered through stdin: the plan, then "update local branches from origin").
func (s accSetupSyncRepo) createSynced(t *testing.T, name string) (e2eResult, map[string]any) {
	t.Helper()
	cmd := exec.Command(buildCLI(t), "create", name, "--scope", s.scope, "--root-repo", "root-app", "--no-package", "--json")
	cmd.Dir = s.repo
	cmd.Env = s.env
	cmd.Stdin = strings.NewReader("APPLY\ny\n")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	res := e2eResult{stdout: stdout.String(), stderr: stderr.String()}
	if err := cmd.Run(); err != nil {
		res.code = 1
		t.Fatalf("create: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	res.stdout, res.stderr = stdout.String(), stderr.String()
	raw := res.stdout
	if i := strings.Index(raw, "{\n"); i >= 0 {
		raw = raw[i:]
	}
	return res, decodeObject(t, raw)
}

func (s accSetupSyncRepo) setPolicy(t *testing.T, value string) {
	t.Helper()
	runE2E(t, t.TempDir(), s.env, "config", "set", "sync.update_local_base", value).requireCode(t, 0)
}

func (s accSetupSyncRepo) worktreeHead(name string) string {
	return filepath.Join(s.home, "Documents", "worktrees", name, "root", "root-app")
}

func localBaseUpdateOf(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	updates := asSlice(t, doc["local_base_updates"])
	if len(updates) != 1 {
		t.Fatalf("local_base_updates = %v", doc["local_base_updates"])
	}
	return asMap(t, updates[0])
}

// accSetupRefLog lists the reflog subjects of a branch.
func accSetupRefLog(t *testing.T, repo, branch string) string {
	t.Helper()
	return runGit(t, repo, "reflog", "show", "--format=%gs", "refs/heads/"+branch)
}

func accSetupRequireNoRewrite(t *testing.T, repo, branch string) {
	t.Helper()
	for _, subject := range strings.Split(accSetupRefLog(t, repo, branch), "\n") {
		for _, banned := range []string{"reset", "rebase", "forced", "force"} {
			if strings.Contains(strings.ToLower(subject), banned) {
				t.Errorf("the reflog of %s shows a rewrite (%q): flutree must never rebase, reset or force", branch, subject)
			}
		}
	}
}

func TestACC_CRT07_SyncBranchesFromOriginBaseAndFastForwardsTheLocalBaseWhenSafe(t *testing.T) {
	s := newAccSetupSyncRepo(t)
	s.setPolicy(t, "always")
	originTip := sha(t, s.remote, "refs/heads/main")
	before := sha(t, s.repo, "main")
	if before == originTip {
		t.Fatal("fixture: local main must be behind origin/main")
	}

	res, doc := s.createSynced(t, "sync-ff")
	if res.stderr != "" && strings.Contains(res.stderr, "[error]") {
		t.Fatalf("stderr:\n%s", res.stderr)
	}
	wt := s.worktreeHead("sync-ff")
	// The new branch starts from origin/main, not from the stale local main.
	if got := sha(t, wt, "HEAD"); got != originTip {
		t.Errorf("worktree HEAD = %s, want origin/main %s", got, originTip)
	}
	if got := sha(t, s.repo, "feature/sync-ff"); got != originTip {
		t.Errorf("branch tip = %s, want origin/main %s", got, originTip)
	}
	// Safe to move: the clean checkout of main is fast-forwarded.
	if got := sha(t, s.repo, "main"); got != originTip {
		t.Errorf("local main = %s, want fast-forwarded to %s", got, originTip)
	}
	update := localBaseUpdateOf(t, doc)
	if update["status"] != "updated" || update["base"] != "main" || update["repo"] != "root-app" || update["commits"] != float64(2) {
		t.Errorf("local_base_updates = %v", update)
	}
	accSetupRequireNoRewrite(t, s.repo, "main")
	if !strings.Contains(accSetupRefLog(t, s.repo, "main"), "merge") {
		t.Errorf("a fast-forward is a merge --ff-only in the reflog:\n%s", accSetupRefLog(t, s.repo, "main"))
	}
	// The source repository gained only the new branch and the worktree entry.
	if status := gitStatusPorcelain(t, s.repo); status != "" {
		t.Errorf("source checkout must stay clean:\n%s", status)
	}
}

func TestACC_CRT07_LocalBaseIsSkippedWithAReasonAndNeverRewritten(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, s accSetupSyncRepo)
		reason  string
		dirty   bool
	}{
		{"local commits outside origin (diverged)", func(t *testing.T, s accSetupSyncRepo) {
			writeFile(t, filepath.Join(s.repo, "local.txt"), "local\n")
			runGit(t, s.repo, "add", "local.txt")
			runGit(t, s.repo, "commit", "-m", "local only")
		}, "diverged", false},
		{"dirty checkout", func(t *testing.T, s accSetupSyncRepo) {
			writeFile(t, filepath.Join(s.repo, "README.md"), "edited by the user\n")
		}, "dirty", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newAccSetupSyncRepo(t)
			s.setPolicy(t, "always")
			tc.prepare(t, s)
			localBefore := sha(t, s.repo, "main")
			originTip := sha(t, s.remote, "refs/heads/main")
			reflogBefore := accSetupRefLog(t, s.repo, "main")
			configBefore, _ := os.ReadFile(filepath.Join(s.repo, ".git", "config"))

			res, doc := s.createSynced(t, "sync-skip")
			_ = res
			update := localBaseUpdateOf(t, doc)
			if update["status"] != "skipped" || !strings.Contains(update["reason"].(string), tc.reason) {
				t.Errorf("local_base_updates = %v, want skipped with %q", update, tc.reason)
			}
			if got := sha(t, s.repo, "main"); got != localBefore {
				t.Errorf("local main moved: %s -> %s (never rebase, reset or force)", localBefore, got)
			}
			if got := accSetupRefLog(t, s.repo, "main"); got != reflogBefore {
				t.Errorf("the reflog of main must not change:\n%s\n--- was\n%s", got, reflogBefore)
			}
			accSetupRequireNoRewrite(t, s.repo, "main")
			// The workspace still branches from the fetched origin/main.
			if got := sha(t, s.worktreeHead("sync-skip"), "HEAD"); got != originTip {
				t.Errorf("worktree HEAD = %s, want origin/main %s", got, originTip)
			}
			if tc.dirty {
				if b, _ := os.ReadFile(filepath.Join(s.repo, "README.md")); string(b) != "edited by the user\n" {
					t.Errorf("the user's edit must survive, got %q", b)
				}
			} else if !exists(filepath.Join(s.repo, "local.txt")) {
				t.Error("the local commit must still be in the checkout")
			}
			// INV-02: no config changes in the source repository.
			if configAfter, _ := os.ReadFile(filepath.Join(s.repo, ".git", "config")); string(configAfter) != string(configBefore) {
				t.Errorf("the source repository config must not change:\n%s", configAfter)
			}
		})
	}
}

// ------------------------------------------------------------------ CRT-13

func TestACC_CRT13_EnvAndCopyRootFilesAreCopiedAndTheirValuesNeverPrinted(t *testing.T) {
	const (
		secretEnv   = "S3CR3T-ENV-VALUE-91f2"
		secretLocal = "S3CR3T-LOCAL-VALUE-77a1"
		secretExtra = "S3CR3T-EXTRA-VALUE-c0de"
		secretPkg   = "S3CR3T-PKG-VALUE-beef"
	)
	secrets := []string{secretEnv, secretLocal, secretExtra, secretPkg}
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	root := filepath.Join(scope, "root-app")
	pkg := filepath.Join(scope, "core-pkg")
	initRepoWithPackageName(t, root, "root_app")
	initRepoWithPackageName(t, pkg, "core")
	files := map[string]string{
		filepath.Join(root, ".env"):                 "API_KEY=" + secretEnv + "\n",
		filepath.Join(root, ".env.local"):           "API_KEY=" + secretLocal + "\n",
		filepath.Join(root, "firebase.secret.json"): `{"key":"` + secretExtra + `"}` + "\n",
		filepath.Join(root, "notes.txt"):            "not matched by any pattern\n",
		filepath.Join(pkg, ".env"):                  "PKG_KEY=" + secretPkg + "\n",
	}
	for p, content := range files {
		writeFile(t, p, content)
	}
	env := accSetupEnv(home)

	copied := func(t *testing.T, base string) {
		t.Helper()
		rootWT := filepath.Join(base, "root", "root-app")
		pkgWT := filepath.Join(base, "packages", "core-pkg")
		for src, dst := range map[string]string{
			filepath.Join(root, ".env"):                 filepath.Join(rootWT, ".env"),
			filepath.Join(root, ".env.local"):           filepath.Join(rootWT, ".env.local"),
			filepath.Join(root, "firebase.secret.json"): filepath.Join(rootWT, "firebase.secret.json"),
			filepath.Join(pkg, ".env"):                  filepath.Join(pkgWT, ".env"),
		} {
			got, err := os.ReadFile(dst)
			if err != nil {
				t.Errorf("%s must be copied: %v", dst, err)
				continue
			}
			if string(got) != files[src] {
				t.Errorf("%s content = %q, want %q", dst, got, files[src])
			}
		}
		if exists(filepath.Join(rootWT, "notes.txt")) {
			t.Error("a file that matches no pattern must not be copied")
		}
	}
	noSecrets := func(t *testing.T, label string, outputs ...string) {
		t.Helper()
		for _, out := range outputs {
			for _, secret := range secrets {
				if strings.Contains(out, secret) {
					t.Errorf("%s leaks the secret %q:\n%s", label, secret, out)
				}
			}
		}
	}

	// Human run, with the plan.
	args := []string{"create", "env-human", "--scope", scope, "--root-repo", "root-app", "--package", "core-pkg", "--package-base", "core-pkg=main",
		"--copy-root-file", "firebase.secret.json", "--yes", "--non-interactive"}
	human := runE2E(t, root, env, args...)
	human.requireCode(t, 0)
	noSecrets(t, "create output", human.stdout, human.stderr)
	copied(t, filepath.Join(home, "Documents", "worktrees", "env-human"))

	// JSON run.
	js := runE2E(t, root, env, append([]string{"create", "env-json"}, append(args[2:], "--json")...)...)
	js.requireCode(t, 0)
	noSecrets(t, "create --json output", js.stdout, js.stderr)
	copied(t, filepath.Join(home, "Documents", "worktrees", "env-json"))

	// Every other command that reports on the workspace.
	for _, cmd := range [][]string{{"status", "env-json", "--json"}, {"status", "env-json"}, {"list", "--global"}, {"doctor", "--json"}} {
		res := runE2E(t, root, env, cmd...)
		noSecrets(t, strings.Join(cmd, " "), res.stdout, res.stderr)
	}
	// MCP: the plan and the creation never echo file contents.
	mcpArgs := map[string]any{
		"name": "env-mcp", "root_repo": "root-app", "scope": scope, "base_branch": "main",
		"packages": []string{"core-pkg"}, "package_base": map[string]any{"core-pkg": "main"}, "copy_root_files": []string{"firebase.secret.json"},
	}
	planned := callMCPTool(t, root, env, "plan_create", mcpArgs)
	if planned.IsError {
		t.Fatalf("plan_create: %s", planned.text(t))
	}
	noSecrets(t, "plan_create", planned.text(t))
	created := callMCPTool(t, root, env, "create_workspace", withConfirm(mcpArgs))
	if created.IsError {
		t.Fatalf("create_workspace: %s", created.text(t))
	}
	noSecrets(t, "create_workspace", created.text(t))
	copied(t, filepath.Join(home, "Documents", "worktrees", "env-mcp"))
}

// ------------------------------------------------------------------ STA-05

func TestACC_STA05_StatusListsEveryLinkedRepository(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	s.link(t)

	res := s.run(t, "status", s.name, "--json")
	res.requireCode(t, 0)
	var doc struct {
		Linked      bool     `json:"linked"`
		LinkedFiles []string `json:"linked_files"`
	}
	decodeJSONInto(t, res.stdout, &doc)
	if !doc.Linked {
		t.Fatalf("status must report the workspace as linked: %s", res.stdout)
	}
	want := map[string]bool{}
	for _, repo := range s.repos {
		if s.read(t, repo, "pubspec.yaml") != s.pubspec[repo] {
			want[filepath.Join(s.wt[repo], "pubspec.yaml")] = true
		}
	}
	got := map[string]bool{}
	for _, f := range doc.LinkedFiles {
		got[f] = true
	}
	for f := range want {
		if !got[f] {
			t.Errorf("linked_files lacks %s (every repository holding a block must be listed): %v", f, doc.LinkedFiles)
		}
	}
	if len(got) != len(want) {
		t.Errorf("linked_files = %v, want exactly %v", doc.LinkedFiles, want)
	}
}

// STA-05 (decision L10): status and doctor compare the ref of every managed
// override with the real current branch of the repository it points to. A
// mismatch is reported as stale (text, JSON and MCP) with a hint to re-run
// link-remote; both stay read-only.
func TestACC_STA05_StatusAndDoctorMarkAStaleBlockOverride(t *testing.T) {
	s := newLinkScenario(t)
	s.env = append(s.env, "GIT_TERMINAL_PROMPT=0", "PUB_CACHE="+t.TempDir())
	s.pushAll(t)
	s.link(t)

	type stale struct {
		File    string `json:"file"`
		Package string `json:"package"`
		Ref     string `json:"ref"`
		Branch  string `json:"branch"`
	}
	statusDoc := func() (res e2eResult, doc struct {
		Stale []stale `json:"stale_overrides"`
	}) {
		res = s.run(t, "status", s.name, "--json")
		res.requireCode(t, 0)
		decodeJSONInto(t, res.stdout, &doc)
		return res, doc
	}

	// A fresh link is not stale, and the field is present (empty) in JSON.
	res, doc := statusDoc()
	if len(doc.Stale) != 0 || !strings.Contains(res.stdout, `"stale_overrides": []`) {
		t.Fatalf("a fresh link has no stale override: %s", res.stdout)
	}
	if text := s.run(t, "status", s.name); strings.Contains(text.stdout, "tale override") {
		t.Errorf("a fresh link prints no stale line:\n%s", text.stdout)
	}

	// pkg-a moves to another branch: the overrides that point at it are stale.
	runGit(t, s.wt["pkg-a"], "checkout", "-b", "feature/renamed")
	before := map[string]string{}
	for repo := range s.wt {
		before[repo] = s.read(t, repo, "pubspec.yaml")
	}
	_, doc = statusDoc()
	files := map[string]bool{}
	for _, st := range doc.Stale {
		if st.Package != "pkg_a" || st.Ref != s.branch || st.Branch != "feature/renamed" {
			t.Errorf("unexpected stale entry %+v", st)
		}
		files[st.File] = true
	}
	for _, repo := range []string{"root-app", "pkg-hub"} {
		if !files[filepath.Join(s.wt[repo], "pubspec.yaml")] {
			t.Errorf("%s holds a stale pkg_a override: %+v", repo, doc.Stale)
		}
	}
	if len(doc.Stale) != 2 {
		t.Errorf("only the two pkg_a overrides are stale: %+v", doc.Stale)
	}
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	for _, want := range []string{"tale override", "pkg_a", "feature/renamed", "flutree link-remote " + s.name} {
		if !strings.Contains(text.stdout, want) {
			t.Errorf("status text lacks %q:\n%s", want, text.stdout)
		}
	}

	// doctor: a warn item per stale override, JSON carries the same fields.
	dr := s.run(t, "doctor", "--json")
	var report struct {
		Checks []struct {
			ID    string `json:"id"`
			Items []struct {
				Status  string  `json:"status"`
				Message string  `json:"message"`
				Stale   []stale `json:"stale_overrides"`
			} `json:"items"`
		} `json:"checks"`
	}
	decodeJSONInto(t, dr.stdout, &report)
	found := 0
	for _, c := range report.Checks {
		for _, item := range c.Items {
			if c.ID == "linked_overrides" && len(item.Stale) == 1 {
				found++
				if item.Status != "warn" || !strings.Contains(item.Message, "link-remote") || item.Stale[0].Branch != "feature/renamed" {
					t.Errorf("doctor item = %+v", item)
				}
			}
		}
	}
	if found != 2 {
		t.Errorf("doctor lists the two stale overrides, got %d:\n%s", found, dr.stdout)
	}
	if out := s.run(t, "doctor").stdout; !strings.Contains(out, "stale override") {
		t.Errorf("doctor text mentions the stale override:\n%s", out)
	}

	// MCP: workspace_status and doctor carry the same data.
	st := toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name})
	if len(asSlice(t, st["stale_overrides"])) != 2 {
		t.Errorf("workspace_status stale_overrides = %v", st["stale_overrides"])
	}
	if !strings.Contains(callMCPTool(t, s.root, s.env, "doctor", map[string]any{}).text(t), "stale_overrides") {
		t.Errorf("MCP doctor lacks stale_overrides")
	}

	// Read-only: nothing changed.
	for repo, want := range before {
		if got := s.read(t, repo, "pubspec.yaml"); got != want {
			t.Errorf("%s changed:\n%s", repo, got)
		}
	}

	// Re-running link-remote is the documented way out.
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	s.link(t, "--on-unpushed", "continue")
	if _, doc = statusDoc(); len(doc.Stale) != 0 {
		t.Errorf("after re-linking nothing is stale: %+v", doc.Stale)
	}
}
