//go:build !windows

// Not built on Windows: uses the sh-based helpers of the other e2e files and
// SSL_CERT_FILE, which only Unix Go builds honor.

package integration_test

import (
	"crypto/tls"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// originOf returns the origin URL of a repository (a local bare repo).
func originOf(t *testing.T, repo string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, repo, "remote", "get-url", "origin"))
}

// profileYAML is a team profile file for the repository with the given origin.
func profileYAML(origin string, body string) string {
	return "schema: flutree.profile/v1\nname: acme\nmatch:\n  origin: " + origin + "\n" + body
}

func writeProfileFile(t *testing.T, origin, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "acme.flutree-profile.yaml")
	writeFile(t, path, profileYAML(origin, body))
	return path
}

func configJSON(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "Documents", "worktrees", ".flutree_config.json"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const acmeBody = "base_branch: develop\npackages: [core-pkg]\npackage_base:\n  core-pkg: develop\nbranch_template: team/{name}\nsdk:\n  manager: none\nsync:\n  update_local_base: never\ncopy_root_files: [extra.txt]\ncleanup:\n  stale_days: 14\n"

func TestProfileImportAsksAndRefusesWithoutAYesOrATerminal(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody)

	// No terminal and no --yes: refused, nothing written.
	res := runE2E(t, t.TempDir(), env, "profile", "import", file)
	res.requireCode(t, 2)
	if !strings.Contains(res.stdout, "+ base_branch = develop") {
		t.Errorf("the diff must be shown before refusing:\n%s", res.stdout)
	}
	if strings.Contains(configJSON(t, ps.home), `"profiles"`) {
		t.Fatal("a refused import must not write")
	}

	// --dry-run: shows the diff, writes nothing, exits 0.
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--dry-run").requireCode(t, 0)
	if strings.Contains(configJSON(t, ps.home), `"profiles"`) {
		t.Fatal("--dry-run must not write")
	}

	// --json without --yes is non-interactive too.
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--json").requireCode(t, 2)

	// --yes applies; a second import is a no-op.
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
	if !strings.Contains(configJSON(t, ps.home), `"profiles"`) {
		t.Fatal("--yes must store the profile")
	}
	again := runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes")
	again.requireCode(t, 0)
	if !strings.Contains(again.stdout, "Already up to date") {
		t.Errorf("re-import: %s", again.stdout)
	}
}

func TestProfileListShowExportRemove(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)

	list := runE2E(t, t.TempDir(), env, "profile", "list", "--json")
	list.requireCode(t, 0)
	doc := decodeObject(t, list.stdout)
	profiles := asSlice(t, doc["profiles"])
	if doc["schema"] != "flutree.profile_list/v1" || len(profiles) != 1 || asMap(t, profiles[0])["name"] != "acme" {
		t.Fatalf("list = %s", list.stdout)
	}

	show := runE2E(t, t.TempDir(), env, "profile", "show", "acme", "--json")
	show.requireCode(t, 0)
	prof := asMap(t, decodeObject(t, show.stdout)["profile"])
	if prof["base_branch"] != "develop" || prof["branch_template"] != "team/{name}" {
		t.Fatalf("show = %s", show.stdout)
	}
	runE2E(t, t.TempDir(), env, "profile", "show", "ghost").requireCode(t, 2)

	// export: stdout YAML and --out file, both versioned and re-importable.
	out := filepath.Join(t.TempDir(), "exported.yaml")
	exp := runE2E(t, t.TempDir(), env, "profile", "export", "acme", "--out", out)
	exp.requireCode(t, 0)
	raw, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(raw), "schema: flutree.profile/v1") {
		t.Fatalf("exported file: %v\n%s", err, raw)
	}
	stdout := runE2E(t, t.TempDir(), env, "profile", "export", "acme")
	stdout.requireCode(t, 0)
	if !strings.Contains(stdout.stdout, "name: acme") {
		t.Fatalf("export stdout = %s", stdout.stdout)
	}
	other := newProjectScope(t)
	runE2E(t, t.TempDir(), testEnv(other.home), "profile", "import", out, "--yes").requireCode(t, 0)

	// remove asks; --yes removes.
	runE2E(t, t.TempDir(), env, "profile", "remove", "acme").requireCode(t, 2)
	runE2E(t, t.TempDir(), env, "profile", "remove", "acme", "--yes").requireCode(t, 0)
	if strings.Contains(configJSON(t, ps.home), `"acme"`) {
		t.Fatal("the profile must be gone")
	}
}

func TestProfileImportRejectsInvalidFilesWithoutWriting(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	for label, body := range map[string]string{
		"unknown key":  profileYAML("github.com/a/b", "surprise: 1\n"),
		"wrong type":   profileYAML("github.com/a/b", "packages: core\n"),
		"bad value":    profileYAML("github.com/a/b", "sdk:\n  manager: asdf\n"),
		"wrong schema": "schema: flutree.profile/v9\nname: acme\nmatch:\n  origin: github.com/a/b\n",
	} {
		path := filepath.Join(t.TempDir(), "p.yaml")
		writeFile(t, path, body)
		runE2E(t, t.TempDir(), env, "profile", "import", path, "--yes").requireCode(t, 2)
		if strings.Contains(configJSON(t, ps.home), `"profiles"`) {
			t.Fatalf("%s: nothing may be written", label)
		}
	}
	// JSON files are accepted.
	jsonFile := filepath.Join(t.TempDir(), "p.json")
	writeFile(t, jsonFile, `{"schema":"flutree.profile/v1","name":"acme","match":{"origin":"github.com/a/b"},"base_branch":"develop"}`)
	runE2E(t, t.TempDir(), env, "profile", "import", jsonFile, "--yes").requireCode(t, 0)
}

// tlsProfileServer serves body over https and returns the env that makes the
// flutree binary trust its certificate (SSL_CERT_FILE; Linux).
func tlsProfileServer(t *testing.T, env []string, handler http.Handler) (string, []string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the binary only honors SSL_CERT_FILE on Linux")
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	certPath := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(certPath, pemBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	return srv.URL, append(append([]string{}, env...), "SSL_CERT_FILE="+certPath)
}

func TestProfileImportAndSyncOverHTTPS(t *testing.T) {
	ps := newProjectScope(t)
	body := profileYAML(originOf(t, ps.root), "base_branch: develop\n")
	var hits atomic.Int32
	url, env := tlsProfileServer(t, testEnv(ps.home), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(body))
	}))

	runE2E(t, t.TempDir(), env, "profile", "import", url+"/acme.yaml", "--yes").requireCode(t, 0)
	if !strings.Contains(configJSON(t, ps.home), `"base_branch": "develop"`) {
		t.Fatalf("config = %s", configJSON(t, ps.home))
	}

	// Nothing fetches automatically: other commands never touch the server.
	before := hits.Load()
	runE2E(t, t.TempDir(), env, "profile", "list").requireCode(t, 0)
	runE2E(t, t.TempDir(), env, "config", "show", "--project", ps.root).requireCode(t, 0)
	if hits.Load() != before {
		t.Fatal("flutree must never fetch a profile on its own")
	}

	// sync reads FLUTREE_PROFILE_SOURCE ...
	body = profileYAML(originOf(t, ps.root), "base_branch: release\n")
	syncEnv := append(append([]string{}, env...), "FLUTREE_PROFILE_SOURCE="+url+"/acme.yaml")
	runE2E(t, t.TempDir(), syncEnv, "profile", "sync", "--yes").requireCode(t, 0)
	if !strings.Contains(configJSON(t, ps.home), `"base_branch": "release"`) {
		t.Fatalf("sync must refresh the profile: %s", configJSON(t, ps.home))
	}
	// ... or the profile.source config key.
	body = profileYAML(originOf(t, ps.root), "base_branch: main\n")
	runE2E(t, t.TempDir(), env, "config", "set", "profile.source", url+"/acme.yaml").requireCode(t, 0)
	runE2E(t, t.TempDir(), env, "profile", "sync", "--yes").requireCode(t, 0)
	if !strings.Contains(configJSON(t, ps.home), `"base_branch": "main"`) {
		t.Fatalf("config key sync: %s", configJSON(t, ps.home))
	}
}

func TestProfileSyncFetchFailureIsTypedAndLeavesTheProfileUnchanged(t *testing.T) {
	ps := newProjectScope(t)
	file := writeProfileFile(t, originOf(t, ps.root), "base_branch: develop\n")
	runE2E(t, t.TempDir(), testEnv(ps.home), "profile", "import", file, "--yes").requireCode(t, 0)
	before := configJSON(t, ps.home)

	url, env := tlsProfileServer(t, testEnv(ps.home), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	env = append(env, "FLUTREE_PROFILE_SOURCE="+url+"/acme.yaml")
	res := runE2E(t, t.TempDir(), env, "profile", "sync", "--yes")
	if res.code == 0 || !strings.Contains(res.stderr, "Failed to fetch the profile") {
		t.Fatalf("code %d, stderr %q", res.code, res.stderr)
	}
	if configJSON(t, ps.home) != before {
		t.Fatal("a failed sync must leave the local profile unchanged")
	}

	// Unreachable server: also typed, also unchanged.
	closed := httptest.NewTLSServer(http.NotFoundHandler())
	dead := closed.URL
	closed.Close()
	res = runE2E(t, t.TempDir(), append(testEnv(ps.home), "FLUTREE_PROFILE_SOURCE="+dead+"/p.yaml"), "profile", "sync", "--yes")
	if res.code == 0 || !strings.Contains(res.stderr, "Failed to fetch the profile") {
		t.Fatalf("unreachable: code %d, stderr %q", res.code, res.stderr)
	}
	if configJSON(t, ps.home) != before {
		t.Fatal("an unreachable source must leave the local profile unchanged")
	}

	// No source configured: input error.
	runE2E(t, t.TempDir(), testEnv(ps.home), "profile", "sync", "--yes").requireCode(t, 2)
}

func TestProfileImportRefusesHTTPAndRedirectsToHTTP(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	var plainHits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plainHits.Add(1)
		_, _ = w.Write([]byte("x"))
	}))
	defer plain.Close()

	runE2E(t, t.TempDir(), env, "profile", "import", plain.URL+"/p.yaml", "--yes").requireCode(t, 2)
	runE2E(t, t.TempDir(), env, "config", "set", "profile.source", plain.URL+"/p.yaml").requireCode(t, 2)

	url, tlsEnv := tlsProfileServer(t, env, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/p.yaml", http.StatusFound)
	}))
	res := runE2E(t, t.TempDir(), tlsEnv, "profile", "import", url+"/p.yaml", "--yes")
	if res.code == 0 || plainHits.Load() != 0 {
		t.Fatalf("a redirect to http must fail without contacting it (code %d, hits %d)", res.code, plainHits.Load())
	}
}

func TestProfileImportRefusesAnOversizedFile(t *testing.T) {
	ps := newProjectScope(t)
	big := filepath.Join(t.TempDir(), "big.yaml")
	writeFile(t, big, "# "+strings.Repeat("x", 2<<20)+"\n")
	runE2E(t, t.TempDir(), testEnv(ps.home), "profile", "import", big, "--yes").requireCode(t, 2)
}

func TestCreateAppliesTheMatchingProfileAndReportsIt(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	writeFile(t, filepath.Join(ps.root, "extra.txt"), "team file\n")
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)

	res := ps.create(t, env, "ws-prof")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	if doc["profile"] != "acme" {
		t.Fatalf("create --json must name the applied profile: %s", res.stdout)
	}
	record := recordOf(t, doc)
	if record["branch"] != "team/ws-prof" || record["base_branch"] != "develop" {
		t.Errorf("record = %v", record)
	}
	if pkgs, _ := doc["selected_packages"].([]any); len(pkgs) != 1 || pkgs[0] != "core_pkg" {
		t.Errorf("selected_packages = %v", doc["selected_packages"])
	}
	sources := sourcesOf(t, doc)
	for _, key := range []string{"branch", "base_branch", "packages", "copy_root_files", "sdk.manager", "sync.update_local_base"} {
		if sources[key] != "profile:acme" {
			t.Errorf("source of %s = %v, want profile:acme (%v)", key, sources[key], sources)
		}
	}
	if sources["package_base.core-pkg"] != "profile:acme" {
		t.Errorf("package_base source = %v", sources["package_base.core-pkg"])
	}
	if !exists(filepath.Join(ps.home, "Documents", "worktrees", "ws-prof", "root", "root-app", "extra.txt")) {
		t.Error("copy_root_files from the profile must apply")
	}

	// The human plan names the profile too.
	human := runE2E(t, ps.root, env, "create", "ws-prof2", "--scope", ps.scope, "--root-repo", "root-app", "--yes", "--non-interactive")
	human.requireCode(t, 0)
	if !strings.Contains(human.stdout, "profile:acme") {
		t.Errorf("the dry plan must mention the applied profile:\n%s", human.stdout)
	}
}

func TestPrecedenceFlagsThenUserSectionThenProfile(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)

	// The user's own section beats the profile for the keys it sets.
	ps.set(t, "base_branch", "main")
	ps.set(t, "branch_template", "mine/{name}")
	res := ps.create(t, env, "ws-user")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	record := recordOf(t, doc)
	if record["branch"] != "mine/ws-user" || record["base_branch"] != "main" {
		t.Errorf("user section must win: %v", record)
	}
	sources := sourcesOf(t, doc)
	if sources["branch"] != "project" || sources["base_branch"] != "project" || sources["packages"] != "profile:acme" {
		t.Errorf("sources = %v", sources)
	}

	// A flag beats both.
	res = ps.create(t, env, "ws-flag", "--branch", "flag/branch", "--base-branch", "develop")
	res.requireCode(t, 0)
	doc = decodeObject(t, res.stdout)
	if recordOf(t, doc)["branch"] != "flag/branch" || sourcesOf(t, doc)["branch"] != "flag" {
		t.Errorf("flag must win: %s", res.stdout)
	}
}

func TestConfigShowOriginPrintsEverySourceLayer(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody+"hub: acme_hub\nlink_remote:\n  via_hub: true\n  on_unpushed: continue\n")
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
	ps.set(t, "base_branch", "main")
	runE2E(t, t.TempDir(), env, "config", "set", "workspace.generate", "false").requireCode(t, 0)

	res := runE2E(t, t.TempDir(), env, "config", "show", "--project", ps.root, "--origin")
	res.requireCode(t, 0)
	for _, want := range []string{
		"# profile applied: acme",
		"base_branch=main (project)",
		"branch_template=team/{name} (profile:acme)",
		"sdk.manager=none (profile:acme)",
		"cleanup.stale_days=14 (profile:acme)",
		"hub=acme_hub (profile:acme)",
		"link_remote.on_unpushed=continue (profile:acme)",
		"package_base.core-pkg=develop (profile:acme)",
		"workspace.generate=false (global)",
		"scope.root= (default)",
	} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("missing %q in:\n%s", want, res.stdout)
		}
	}
	plain := runE2E(t, t.TempDir(), env, "config", "show", "--project", ps.root)
	plain.requireCode(t, 0)
	if strings.Contains(plain.stdout, "(profile:acme)") || !strings.Contains(plain.stdout, "base_branch=main\n") {
		t.Errorf("without --origin no source is printed:\n%s", plain.stdout)
	}

	js := runE2E(t, t.TempDir(), env, "config", "show", "--project", ps.root, "--json")
	js.requireCode(t, 0)
	doc := decodeObject(t, js.stdout)
	if doc["schema"] != "flutree.config_show/v1" || doc["profile"] != "acme" {
		t.Fatalf("json = %s", js.stdout)
	}
	// `config get --project` reports the profile layer too.
	get := runE2E(t, t.TempDir(), env, "config", "get", "sdk.manager", "--project", ps.root)
	get.requireCode(t, 0)
	if strings.TrimSpace(get.stdout) != "none (profile:acme)" {
		t.Errorf("config get = %q", get.stdout)
	}
	// Without --project: global only.
	global := runE2E(t, t.TempDir(), env, "config", "show", "--origin")
	global.requireCode(t, 0)
	if strings.Contains(global.stdout, "profile:acme") {
		t.Errorf("the global view has no profile layer:\n%s", global.stdout)
	}
}

func TestProfilesAreKeyedByNormalizedOriginAndFallBackToThePackageName(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	// Another spelling of the same origin URL still matches.
	origin := originOf(t, ps.root)
	file := writeProfileFile(t, "file://"+origin, "base_branch: develop\n")
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
	res := ps.create(t, env, "ws-origin")
	res.requireCode(t, 0)
	if decodeObject(t, res.stdout)["profile"] != "acme" {
		t.Fatalf("the normalized origin must match: %s", res.stdout)
	}

	// A profile for another origin does not apply; the package name is the fallback.
	other := newProjectScope(t)
	otherEnv := testEnv(other.home)
	stranger := writeProfileFile(t, "github.com/someone/else", "base_branch: develop\n")
	runE2E(t, t.TempDir(), otherEnv, "profile", "import", stranger, "--yes").requireCode(t, 0)
	res = other.create(t, otherEnv, "ws-none")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	if _, has := doc["profile"]; has || recordOf(t, doc)["base_branch"] != "main" {
		t.Fatalf("a foreign profile must not apply: %s", res.stdout)
	}

	byPackage := filepath.Join(t.TempDir(), "pkg.yaml")
	writeFile(t, byPackage, "schema: flutree.profile/v1\nname: by-pkg\nmatch:\n  package: root_app\nbase_branch: develop\n")
	runE2E(t, t.TempDir(), otherEnv, "profile", "import", byPackage, "--yes").requireCode(t, 0)
	res = other.create(t, otherEnv, "ws-pkg")
	res.requireCode(t, 0)
	if decodeObject(t, res.stdout)["profile"] != "by-pkg" {
		t.Fatalf("the package-name fallback must match: %s", res.stdout)
	}
}

func TestPruneUsesTheProfileStaleDaysUnlessTheFlagIsGiven(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "old-clean")
	backdate(t, home, "old-clean", 30)
	env := testEnv(home)

	// Without a profile: 30 days is not stale (default 60). Regression.
	_, doc := pruneJSON(t, home)
	if pruneCandidate(t, doc, "old-clean") != nil {
		t.Fatal("no profile: 30 days old is not stale with the default 60")
	}

	file := writeProfileFile(t, originOf(t, w.repo), "cleanup:\n  stale_days: 14\n")
	runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
	_, doc = pruneJSON(t, home)
	c := pruneCandidate(t, doc, "old-clean")
	if c == nil || c["stale"] != true || c["stale_profile"] != "acme" {
		t.Fatalf("the profile stale_days (14) must make it stale: %v", doc)
	}
	// An explicit flag still wins over the profile.
	_, doc = pruneJSON(t, home, "--stale-days", "90")
	if pruneCandidate(t, doc, "old-clean") != nil {
		t.Fatal("--stale-days must override the profile")
	}
}

func TestLinkRemotePicksTheProfileHubAndDefaultsAndFlagsOverrideThem(t *testing.T) {
	s := newLinkScenario(t)
	// Two packages could be the hub for the graph heuristic alone only when it
	// is ambiguous; the profile names it, so no --hub flag is needed.
	file := writeProfileFile(t, originOf(t, s.root), "hub: pkg_hub\nlink_remote:\n  via_hub: true\n  on_unpushed: continue\n  on_conflict: keep\n")
	runE2E(t, t.TempDir(), s.env, "profile", "import", file, "--yes").requireCode(t, 0)

	// Nothing is pushed: without the profile default the non-interactive run would abort.
	res := s.link(t)
	if res.Profile != "acme" || res.Hub != "pkg_hub" {
		t.Fatalf("profile %q hub %q (want acme / pkg_hub)", res.Profile, res.Hub)
	}
	if !res.Applied {
		t.Fatalf("on_unpushed=continue from the profile must let the link through: %+v", res)
	}
	runE2E(t, s.root, s.env, "unlink-remote", s.name).requireCode(t, 0)
	s.requirePubspecsUnchanged(t, "after unlink")

	// Explicit flags beat the profile.
	abort := s.run(t, "link-remote", s.name, "--json", "--on-unpushed", "abort")
	if abort.code == 0 {
		t.Fatalf("--on-unpushed abort must override the profile: %s", abort.stdout)
	}
	noHub := s.link(t, "--via-hub=false", "--on-unpushed", "continue")
	if noHub.Hub != "" || noHub.Profile != "acme" {
		t.Fatalf("--via-hub=false must override the profile: hub %q profile %q", noHub.Hub, noHub.Profile)
	}
}

func TestLinkRemoteWithoutAProfileIsUnchanged(t *testing.T) {
	s := newLinkScenario(t)
	res := s.run(t, "link-remote", s.name, "--json", "--dry-run")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	if _, has := doc["profile"]; has {
		t.Fatalf("no profile: no profile field: %s", res.stdout)
	}
}

func TestRepoLevelFlutreeYamlAndProfileFilesAreIgnored(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	for _, name := range []string{".flutree.yaml", "flutree-profile.yaml", ".flutree-profile.yaml"} {
		writeFile(t, filepath.Join(ps.root, name), profileYAML(originOf(t, ps.root), "base_branch: develop\nbranch_template: repo/{name}\npackages: [core-pkg]\n"))
	}
	runGit(t, ps.root, "add", "-A")
	runGit(t, ps.root, "commit", "-m", "committed config that flutree must ignore")

	res := ps.create(t, env, "ws-ignored")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	record := recordOf(t, doc)
	if record["branch"] != "feature/ws-ignored" || record["base_branch"] != "main" {
		t.Errorf("a file in the repo must be ignored: %v", record)
	}
	if _, has := doc["profile"]; has {
		t.Errorf("no profile may be applied from the repo: %s", res.stdout)
	}
	if pkgs, _ := doc["selected_packages"].([]any); len(pkgs) != 0 {
		t.Errorf("packages must not come from a repo file: %v", pkgs)
	}
	for _, sub := range [][]string{{"profile", "list"}, {"config", "show", "--project", ps.root}} {
		out := runE2E(t, ps.root, env, sub...)
		out.requireCode(t, 0)
		if strings.Contains(out.stdout, "repo/{name}") {
			t.Errorf("%v read the repo file:\n%s", sub, out.stdout)
		}
	}
}

func TestProfileJSONDocumentsAreVersioned(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	file := writeProfileFile(t, originOf(t, ps.root), "base_branch: develop\n")
	imp := runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes", "--json")
	imp.requireCode(t, 0)
	doc := decodeObject(t, imp.stdout)
	if doc["schema"] != "flutree.profile_change/v1" || doc["applied"] != true || doc["new"] != true {
		t.Fatalf("import --json = %s", imp.stdout)
	}
	exp := runE2E(t, t.TempDir(), env, "profile", "export", "acme", "--json")
	exp.requireCode(t, 0)
	if d := decodeObject(t, exp.stdout); d["schema"] != "flutree.profile_export/v1" || !strings.Contains(d["content"].(string), "flutree.profile/v1") {
		t.Fatalf("export --json = %s", exp.stdout)
	}
}

func TestMCPProfileToolsEndToEnd(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	cwd := t.TempDir()
	file := writeProfileFile(t, originOf(t, ps.root), acmeBody)

	// import: the diff comes first, nothing is written until the user confirms.
	pending := toolJSON(t, cwd, env, "import_profile", map[string]any{"source": file})
	if pending["status"] != "confirmation_required" || pending["applied"] != false || pending["needs_user_input"] != true {
		t.Fatalf("import without confirm: %v", pending)
	}
	if diff := asSlice(t, asMap(t, pending["change"])["diff"]); len(diff) == 0 {
		t.Fatalf("the pending result must carry the diff: %v", pending)
	}
	if strings.Contains(configJSON(t, ps.home), `"profiles"`) {
		t.Fatal("nothing may be stored before the user confirms")
	}
	dry := toolJSON(t, cwd, env, "import_profile", map[string]any{"source": file, "dry_run": true})
	if dry["schema"] != "flutree.profile_change/v1" || strings.Contains(configJSON(t, ps.home), `"profiles"`) {
		t.Fatalf("dry_run: %v", dry)
	}
	done := toolJSON(t, cwd, env, "import_profile", map[string]any{"source": file, "confirm": true})
	if done["applied"] != true {
		t.Fatalf("confirmed import: %v", done)
	}

	list := toolJSON(t, cwd, env, "list_profiles", nil)
	if profiles := asSlice(t, list["profiles"]); list["schema"] != "flutree.profile_list/v1" || len(profiles) != 1 {
		t.Fatalf("list_profiles = %v", list)
	}
	get := toolJSON(t, cwd, env, "get_profile", map[string]any{"name": "acme"})
	if asMap(t, get["profile"])["base_branch"] != "develop" {
		t.Fatalf("get_profile = %v", get)
	}
	if got := toolErrorCategory(t, cwd, env, "get_profile", map[string]any{"name": "ghost"}); got != "input" {
		t.Errorf("unknown profile category = %s", got)
	}

	show := toolJSON(t, cwd, env, "show_config", map[string]any{"project": ps.root})
	if show["profile"] != "acme" || show["schema"] != "flutree.config_show/v1" {
		t.Fatalf("show_config = %v", show)
	}
	found := false
	for _, s := range asSlice(t, show["settings"]) {
		if e := asMap(t, s); e["key"] == "branch_template" && e["source"] == "profile:acme" {
			found = true
		}
	}
	if !found {
		t.Fatalf("show_config must report branch_template from profile:acme: %v", show)
	}

	// plan_create and create_workspace need no base_branch/packages: the profile decides.
	args := map[string]any{"name": "ws-mcp", "root_repo": ps.root, "scope": ps.scope}
	plan := toolJSON(t, cwd, env, "plan_create", args)
	if plan["profile"] != "acme" || asMap(t, plan["root"])["branch"] != "team/ws-mcp" || asMap(t, plan["root"])["base_branch"] != "develop" {
		t.Fatalf("plan_create = %v", plan)
	}
	if sources := asMap(t, plan["config_sources"]); sources["branch"] != "profile:acme" {
		t.Errorf("config_sources = %v", sources)
	}
	args["confirm"] = true
	created := toolJSON(t, cwd, env, "create_workspace", args)
	if created["created"] != true || asMap(t, created["result"])["profile"] != "acme" {
		t.Fatalf("create_workspace = %v", created)
	}

	// export: content without out; a file needs confirmation.
	exp := toolJSON(t, cwd, env, "export_profile", map[string]any{"name": "acme"})
	if !strings.Contains(exp["content"].(string), "schema: flutree.profile/v1") {
		t.Fatalf("export_profile = %v", exp)
	}
	out := filepath.Join(t.TempDir(), "acme.yaml")
	pend := toolJSON(t, cwd, env, "export_profile", map[string]any{"name": "acme", "out": out})
	if pend["status"] != "confirmation_required" || exists(out) {
		t.Fatalf("export with out must ask first: %v", pend)
	}
	toolJSON(t, cwd, env, "export_profile", map[string]any{"name": "acme", "out": out, "confirm": true})
	if !exists(out) {
		t.Fatal("the confirmed export must write the file")
	}

	// A bad file is an input error and writes nothing.
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	writeFile(t, bad, profileYAML("github.com/a/b", "surprise: 1\n"))
	if got := toolErrorCategory(t, cwd, env, "import_profile", map[string]any{"source": bad, "confirm": true}); got != "input" {
		t.Errorf("invalid file category = %s", got)
	}
	// http is refused.
	if got := toolErrorCategory(t, cwd, env, "import_profile", map[string]any{"source": "http://example.com/p.yaml", "confirm": true}); got != "input" {
		t.Errorf("http category = %s", got)
	}

	// remove asks first.
	rm := toolJSON(t, cwd, env, "remove_profile", map[string]any{"name": "acme"})
	if rm["status"] != "confirmation_required" || !strings.Contains(configJSON(t, ps.home), `"acme"`) {
		t.Fatalf("remove without confirm: %v", rm)
	}
	toolJSON(t, cwd, env, "remove_profile", map[string]any{"name": "acme", "confirm": true})
	if strings.Contains(configJSON(t, ps.home), `"acme": {`) {
		t.Fatal("the profile must be removed")
	}
}

func TestMCPSyncProfileFailureIsTypedAndLeavesTheProfileUnchanged(t *testing.T) {
	ps := newProjectScope(t)
	file := writeProfileFile(t, originOf(t, ps.root), "base_branch: develop\n")
	runE2E(t, t.TempDir(), testEnv(ps.home), "profile", "import", file, "--yes").requireCode(t, 0)
	before := configJSON(t, ps.home)

	// No source configured yet: an input error.
	cwd := t.TempDir()
	if got := toolErrorCategory(t, cwd, testEnv(ps.home), "sync_profile", nil); got != "input" {
		t.Errorf("no source category = %s", got)
	}

	url, env := tlsProfileServer(t, testEnv(ps.home), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	env = append(env, "FLUTREE_PROFILE_SOURCE="+url+"/acme.yaml")
	res := callMCPTool(t, cwd, env, "sync_profile", map[string]any{"confirm": true})
	if !res.IsError || !strings.Contains(res.text(t), "Failed to fetch the profile") {
		t.Fatalf("a failed sync must be a typed error: %s", res.text(t))
	}
	if configJSON(t, ps.home) != before {
		t.Fatal("a failed sync must leave the local profile unchanged")
	}
}

func TestMCPLinkRemoteReportsTheProfileAndDoesNotAskAgainForItsDefaults(t *testing.T) {
	s := newLinkScenario(t)
	file := writeProfileFile(t, originOf(t, s.root), "hub: pkg_hub\nlink_remote:\n  via_hub: true\n  on_unpushed: continue\n  on_conflict: keep\n")
	runE2E(t, t.TempDir(), s.env, "profile", "import", file, "--yes").requireCode(t, 0)
	cwd := t.TempDir()

	// Nothing is pushed: without the profile default the tool would ask continue/abort.
	plan := toolJSON(t, cwd, s.env, "link_remote", map[string]any{"name": s.name})
	if plan["status"] != "confirmation_required" {
		t.Fatalf("the profile's on_unpushed must not be asked again: %v", plan)
	}
	planDoc := asMap(t, plan["plan"])
	if planDoc["profile"] != "acme" || planDoc["hub"] != "pkg_hub" || asMap(t, planDoc["profile_defaults"])["on_unpushed"] != "continue" {
		t.Fatalf("plan = %v", planDoc)
	}
	linked := toolJSON(t, cwd, s.env, "link_remote", map[string]any{"name": s.name, "confirm": true})
	if linked["applied"] != true || linked["profile"] != "acme" {
		t.Fatalf("link_remote = %v", linked)
	}
}

// Regression: without a profile, the commands that learned about profiles behave and print as before.
func TestCreateAndConfigWithoutAProfileKeepTheirPreviousOutput(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)

	res := ps.create(t, env, "ws-plain", "--base-branch", "main", "--package", "core-pkg", "--package-base", "core-pkg=main")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	for _, key := range []string{"profile", "config_sources"} {
		if _, has := doc[key]; has {
			t.Errorf("create --json without a profile or project section must not have %q: %s", key, res.stdout)
		}
	}
	if recordOf(t, doc)["branch"] != "feature/ws-plain" {
		t.Errorf("record = %v", recordOf(t, doc))
	}

	// config set/get/list keep their output, and the file gains no profile keys.
	runE2E(t, t.TempDir(), env, "config", "set", "cleanup.stale_days", "30").requireCode(t, 0)
	if got := runE2E(t, t.TempDir(), env, "config", "get", "cleanup.stale_days"); strings.TrimSpace(got.stdout) != "30" {
		t.Errorf("config get = %q", got.stdout)
	}
	list := runE2E(t, t.TempDir(), env, "config", "list")
	list.requireCode(t, 0)
	if !strings.Contains(list.stdout, "cleanup.stale_days=30 (global)") || !strings.Contains(list.stdout, "sdk.manager=auto (default)") {
		t.Errorf("config list = %q", list.stdout)
	}
	cfg := configJSON(t, ps.home)
	if strings.Contains(cfg, `"profiles"`) || strings.Contains(cfg, `"profile"`) {
		t.Errorf("a config without profiles must not gain profile keys:\n%s", cfg)
	}
	// An unsupported key is still rejected, and the hint now lists profile.source.
	bad := runE2E(t, t.TempDir(), env, "config", "get", "nope")
	bad.requireCode(t, 2)
	if !strings.Contains(bad.stderr, "profile.source") {
		t.Errorf("the supported-keys hint must list profile.source: %s", bad.stderr)
	}
}
