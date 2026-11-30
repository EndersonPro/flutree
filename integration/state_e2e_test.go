//go:build !windows

// Not built on Windows: drives MCP through cli_contract_test.go helpers (PTY, sh scripts).

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// These tests pin S1-S4 of the trustworthy-state release: every surface that
// reports the state of a workspace validates it, ahead/behind prefers
// origin/<base>, and a failed fetch is an error instead of "branch not found".

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stateWorkspace(t *testing.T) e2eWorkspace {
	t.Helper()
	return createWorkspace(t, "feature-state", []string{"core-pkg"}, "")
}

func pkgSourceRepo(ws e2eWorkspace) string { return filepath.Join(ws.scope, "core-pkg") }

// surfaceWant is the status every surface must report for the workspace.
type surfaceWant struct {
	ws, wsReason     string
	root, rootReason string
	pkg, pkgReason   string
}

func decodeRows(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		t.Fatalf("not a JSON array of rows: %v\n%s", err, raw)
	}
	return rows
}

func rowNamed(t *testing.T, rows []map[string]any, name string) map[string]any {
	t.Helper()
	for _, r := range rows {
		if r["name"] == name {
			return r
		}
	}
	t.Fatalf("no row named %q in %v", name, rows)
	return nil
}

func requireStatus(t *testing.T, surface string, got map[string]any, status, reason string) {
	t.Helper()
	if got["status"] != status {
		t.Errorf("%s: status = %v, want %q (%v)", surface, got["status"], status, got)
	}
	gotReason, _ := got["reason"].(string)
	if gotReason != reason {
		t.Errorf("%s: reason = %q, want %q (%v)", surface, gotReason, reason, got)
	}
}

func requireWorkspaceDoc(t *testing.T, surface string, doc map[string]any, want surfaceWant) {
	t.Helper()
	requireStatus(t, surface, doc, want.ws, want.wsReason)
	requireStatus(t, surface+" root", asMap(t, doc["root"]), want.root, want.rootReason)
	pkgs := asSlice(t, doc["packages"])
	if len(pkgs) != 1 {
		t.Fatalf("%s: want one package, got %v", surface, pkgs)
	}
	requireStatus(t, surface+" package", asMap(t, pkgs[0]), want.pkg, want.pkgReason)
}

// requireSurfaces checks every surface that reports workspace state: list
// (human and --json), list --global --json, status (human and --json) and the
// MCP list_worktrees, workspace_status and flutree://workspace/{name}.
func requireSurfaces(t *testing.T, ws e2eWorkspace, want surfaceWant) {
	t.Helper()
	env := testEnv(ws.home)
	cwd := t.TempDir()
	registryBefore, _ := os.ReadFile(registryPath(ws.home))

	cell := want.ws
	if want.wsReason != "" {
		cell += " (" + want.wsReason + ")"
	}
	human := runE2E(t, cwd, env, "list", "--global")
	human.requireCode(t, 0)
	var humanLine string
	for _, line := range strings.Split(ansiRE.ReplaceAllString(human.stdout, ""), "\n") {
		if strings.Contains(line, ws.name) {
			humanLine = line
		}
	}
	if !strings.Contains(humanLine, cell) {
		t.Errorf("list: row for %s must show %q, got %q", ws.name, cell, humanLine)
	}

	for _, args := range [][]string{{"list", "--json"}, {"list", "--global", "--json"}} {
		res := runE2E(t, cwd, env, args...)
		res.requireCode(t, 0)
		requireStatus(t, strings.Join(args, " "), rowNamed(t, decodeRows(t, res.stdout), ws.name), want.ws, want.wsReason)
	}

	res := runE2E(t, cwd, env, "status", ws.name, "--json")
	res.requireCode(t, 0)
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("status --json is not an object: %v\n%s", err, res.stdout)
	}
	requireWorkspaceDoc(t, "status --json", doc, want)

	text := runE2E(t, cwd, env, "status", ws.name)
	text.requireCode(t, 0)
	if out := ansiRE.ReplaceAllString(text.stdout, ""); !strings.Contains(out, cell) {
		t.Errorf("status: output must show %q, got:\n%s", cell, out)
	}

	listRes := callMCPTool(t, cwd, env, "list_worktrees", map[string]any{"global_scope": true})
	if listRes.IsError {
		t.Fatalf("list_worktrees failed: %s", listRes.text(t))
	}
	requireStatus(t, "MCP list_worktrees", rowNamed(t, decodeRows(t, listRes.text(t)), ws.name), want.ws, want.wsReason)
	requireWorkspaceDoc(t, "MCP workspace_status", toolJSON(t, cwd, env, "workspace_status", map[string]any{"name": ws.name}), want)
	var viaResource map[string]any
	if err := json.Unmarshal([]byte(readMCPResource(t, cwd, env, "flutree://workspace/"+ws.name)), &viaResource); err != nil {
		t.Fatal(err)
	}
	requireWorkspaceDoc(t, "MCP resource", viaResource, want)

	// Reporting state is read-only: the registry is never rewritten.
	if registryAfter, _ := os.ReadFile(registryPath(ws.home)); string(registryAfter) != string(registryBefore) {
		t.Errorf("reading state must not modify the registry:\nbefore: %s\nafter:  %s", registryBefore, registryAfter)
	}
}

func TestStateHealthyWorkspaceIsActiveEverywhere(t *testing.T) {
	ws := stateWorkspace(t)
	requireSurfaces(t, ws, surfaceWant{ws: "active", root: "active", pkg: "active"})
}

func TestStateBrokenWhenTheSourceClonesAreDeleted(t *testing.T) {
	ws := stateWorkspace(t)
	if err := os.RemoveAll(ws.rootRepo); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(pkgSourceRepo(ws)); err != nil {
		t.Fatal(err)
	}
	requireSurfaces(t, ws, surfaceWant{
		ws: "broken", wsReason: "source_repo_missing",
		root: "broken", rootReason: "source_repo_missing",
		pkg: "broken", pkgReason: "source_repo_missing",
	})
}

func TestStateWorkspaceTakesTheWorstWorktreeStatus(t *testing.T) {
	ws := stateWorkspace(t)
	if err := os.RemoveAll(pkgSourceRepo(ws)); err != nil {
		t.Fatal(err)
	}
	requireSurfaces(t, ws, surfaceWant{
		ws: "broken", wsReason: "source_repo_missing",
		root: "active",
		pkg:  "broken", pkgReason: "source_repo_missing",
	})
}

func TestStateMissingWhenAWorktreeFolderIsGone(t *testing.T) {
	ws := stateWorkspace(t)
	// git still lists the removed folder (prunable); it used to count as active.
	if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
		t.Fatal(err)
	}
	requireSurfaces(t, ws, surfaceWant{ws: "missing", root: "active", pkg: "missing"})

	if err := os.RemoveAll(ws.rootWT); err != nil {
		t.Fatal(err)
	}
	requireSurfaces(t, ws, surfaceWant{ws: "missing", root: "missing", pkg: "missing"})
}

func TestStateBrokenWhenTheGitdirIsMissing(t *testing.T) {
	ws := stateWorkspace(t)
	// A corrupt .git file: rev-parse --git-dir fails although the source repo is fine.
	if err := os.WriteFile(filepath.Join(ws.rootWT, ".git"), []byte("not a gitfile\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requireSurfaces(t, ws, surfaceWant{
		ws: "broken", wsReason: "gitdir_missing",
		root: "broken", rootReason: "gitdir_missing",
		pkg: "active",
	})
}

func TestStateBrokenWhenTheWorktreeWasPrunedAfterMovingIt(t *testing.T) {
	ws := stateWorkspace(t)
	pkg := ws.pkgWTs["core-pkg"]
	parked := filepath.Join(t.TempDir(), "parked")
	if err := os.Rename(pkg, parked); err != nil {
		t.Fatal(err)
	}
	runGit(t, pkgSourceRepo(ws), "worktree", "prune")
	if err := os.Rename(parked, pkg); err != nil {
		t.Fatal(err)
	}
	// The folder is back but git dropped its administrative files.
	requireSurfaces(t, ws, surfaceWant{
		ws: "broken", wsReason: "gitdir_missing",
		root: "active",
		pkg:  "broken", pkgReason: "gitdir_missing",
	})
}

func TestStateBrokenWhenTheWorktreeIsNotRegisteredInTheSource(t *testing.T) {
	ws := stateWorkspace(t)
	pkg := ws.pkgWTs["core-pkg"]
	moved := filepath.Join(t.TempDir(), "elsewhere", "core-pkg")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(pkg, moved); err != nil {
		t.Fatal(err)
	}
	// The registry follows the folder, git's list still has the old path.
	version, records := readRegistryRecords(t, ws.home)
	recordByName(t, records, ws.name+"__pkg__core-pkg")["path"] = moved
	raw, err := json.Marshal(map[string]any{"version": version, "records": records})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registryPath(ws.home), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	requireSurfaces(t, ws, surfaceWant{
		ws: "broken", wsReason: "not_registered_in_source",
		root: "active",
		pkg:  "broken", pkgReason: "not_registered_in_source",
	})
}

// pushUpstreamCommits clones origin of repo elsewhere, adds n commits to main
// and pushes them, as a teammate would.
func pushUpstreamCommits(t *testing.T, repo string, n int) {
	t.Helper()
	origin := strings.TrimSpace(runGit(t, repo, "remote", "get-url", "origin"))
	clone := filepath.Join(t.TempDir(), "teammate")
	runGit(t, filepath.Dir(clone), "clone", "-q", "-b", "main", origin, clone)
	runGit(t, clone, "config", "user.email", "mate@example.com")
	runGit(t, clone, "config", "user.name", "Teammate")
	for i := 0; i < n; i++ {
		writeFile(t, filepath.Join(clone, "upstream", string(rune('a'+i))+".txt"), "x\n")
		runGit(t, clone, "add", "-A")
		runGit(t, clone, "commit", "-q", "-m", "upstream work")
	}
	runGit(t, clone, "push", "-q", "origin", "main")
}

func TestStateAheadBehindIsMeasuredAgainstOriginWhenTheLocalBaseIsStale(t *testing.T) {
	ws := stateWorkspace(t)
	pushUpstreamCommits(t, ws.rootRepo, 3)
	runGit(t, ws.rootRepo, "fetch", "-q", "origin") // local main stays 3 behind origin/main

	root := asMap(t, toolJSON(t, t.TempDir(), testEnv(ws.home), "workspace_status", map[string]any{"name": ws.name})["root"])
	if intField(t, root, "ahead") != 0 || intField(t, root, "behind") != 3 {
		t.Errorf("ahead/behind must be measured against origin/main (0/3): %v", root)
	}
	if root["compared_to"] != "origin/main" || intField(t, root, "local_base_behind") != 3 {
		t.Errorf("compared_to/local_base_behind: %v", root)
	}
	const warning = "local main is 3 commits behind origin/main; ahead/behind is measured against origin/main"
	if root["base_warning"] != warning {
		t.Errorf("base_warning = %v, want %q", root["base_warning"], warning)
	}

	// The same data through the CLI, human and JSON.
	res := runE2E(t, t.TempDir(), testEnv(ws.home), "status", ws.name, "--json")
	res.requireCode(t, 0)
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if got := asMap(t, doc["root"]); got["base_warning"] != warning || intField(t, got, "behind") != 3 {
		t.Errorf("status --json root: %v", got)
	}
	text := runE2E(t, t.TempDir(), testEnv(ws.home), "status", ws.name)
	text.requireCode(t, 0)
	if !strings.Contains(ansiRE.ReplaceAllString(text.stdout, ""), warning) {
		t.Errorf("status must print the warning, got:\n%s", text.stdout)
	}
}

func TestStateAheadBehindFallsBackToTheLocalBaseWithoutAnOriginRef(t *testing.T) {
	ws := stateWorkspace(t)
	runGit(t, ws.rootRepo, "remote", "remove", "origin") // drops refs/remotes/origin/*
	writeFile(t, filepath.Join(ws.rootRepo, "local.txt"), "x\n")
	runGit(t, ws.rootRepo, "add", "-A")
	runGit(t, ws.rootRepo, "commit", "-q", "-m", "base moved locally")

	root := asMap(t, toolJSON(t, t.TempDir(), testEnv(ws.home), "workspace_status", map[string]any{"name": ws.name})["root"])
	if intField(t, root, "ahead") != 0 || intField(t, root, "behind") != 1 || root["compared_to"] != "main" {
		t.Errorf("without origin/main the local base is used (0/1 vs main): %v", root)
	}
	if _, has := root["local_base_behind"]; has {
		t.Errorf("local_base_behind needs origin/<base>: %v", root)
	}
	if _, has := root["base_warning"]; has {
		t.Errorf("base_warning needs origin/<base>: %v", root)
	}
}

// ── S4: fetch failures are errors, a missing branch is not ──────────────────

// addRepoFixture is a workspace plus one more repository to attach with
// sync-policy always, which fetches before creating.
func addRepoFixture(t *testing.T) e2eWorkspace {
	t.Helper()
	ws := createWorkspace(t, "feature-sync", nil, "")
	initRepoWithPackageName(t, filepath.Join(ws.scope, "extra-pkg"), "extra_pkg")
	return ws
}

func addExtra(t *testing.T, ws e2eWorkspace) e2eResult {
	t.Helper()
	return runE2E(t, ws.rootRepo, testEnv(ws.home), "add-repo", ws.name,
		"--scope", ws.scope, "--repo", "extra-pkg", "--sync-policy", "always", "--non-interactive", "--yes")
}

func TestStateFetchFailureIsATypedErrorNamingTheRepoAndTheRemote(t *testing.T) {
	ws := addRepoFixture(t)
	missingOrigin := filepath.Join(t.TempDir(), "gone.git")
	runGit(t, filepath.Join(ws.scope, "extra-pkg"), "remote", "set-url", "origin", missingOrigin)

	res := addExtra(t, ws)
	res.requireCode(t, 1)
	for _, want := range []string{"[git]", "Failed to sync repository 'extra-pkg' with remote 'origin': fetch failed.", "Hint:", missingOrigin, "git said:"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr must contain %q:\n%s", want, res.stderr)
		}
	}
	if exists(filepath.Join(filepath.Dir(filepath.Dir(ws.rootWT)), "packages", "extra-pkg")) {
		t.Error("a failed fetch must not create the worktree from a stale ref")
	}

	jsonRes := runE2E(t, ws.rootRepo, testEnv(ws.home), "add-repo", ws.name, "--scope", ws.scope,
		"--repo", "extra-pkg", "--sync-policy", "always", "--non-interactive", "--yes", "--json")
	jsonRes.requireCode(t, 1)
	// The category stays "git" as before; the message names the fetch failure.
	if !strings.Contains(jsonRes.stderr, `"category": "git"`) || !strings.Contains(jsonRes.stderr, "fetch failed") {
		t.Errorf("--json error must keep the git category and say the fetch failed:\n%s", jsonRes.stderr)
	}
}

func TestStateMissingRemoteBranchIsNotAFetchError(t *testing.T) {
	ws := addRepoFixture(t)
	// origin is reachable and has main but not feature/feature-sync.
	res := addExtra(t, ws)
	res.requireCode(t, 0)
	pkg := filepath.Join(filepath.Dir(filepath.Dir(ws.rootWT)), "packages", "extra-pkg")
	if !exists(pkg) {
		t.Fatalf("worktree must be created from origin/main when the branch is absent on origin:\n%s", res.stderr)
	}
	if branch := strings.TrimSpace(runGit(t, pkg, "branch", "--show-current")); branch != "feature/feature-sync" {
		t.Errorf("branch = %q", branch)
	}
}

func TestStateMissingOriginRemoteKeepsTheCurrentSyncError(t *testing.T) {
	ws := addRepoFixture(t)
	runGit(t, filepath.Join(ws.scope, "extra-pkg"), "remote", "remove", "origin")
	res := addExtra(t, ws)
	res.requireCode(t, 1)
	// No origin is not a network error: the previous base-sync failure stands.
	if !strings.Contains(res.stderr, "Failed to sync") || strings.Contains(res.stderr, "fetch failed") {
		t.Errorf("a missing origin keeps the git-category sync error, got:\n%s", res.stderr)
	}
}

func TestStateCreateWithSyncSurfacesAnUnreachableOrigin(t *testing.T) {
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	repo := filepath.Join(scope, "root-app")
	initRepo(t, repo)
	missingOrigin := filepath.Join(t.TempDir(), "gone.git")
	runGit(t, repo, "remote", "set-url", "origin", missingOrigin)

	res := runCLI(t, buildCLI(t), repo, testEnv(home), "APPLY\nY\n",
		"create", "feature-login", "--branch", "feature/login", "--scope", scope, "--root-repo", "root-app")
	if res.code != 1 {
		t.Fatalf("create with sync against an unreachable origin must fail with 1, got %d\n%s%s", res.code, res.stdout, res.stderr)
	}
	for _, want := range []string{"[git]", "Failed to sync repository 'root-app' with remote 'origin': fetch failed.", missingOrigin} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("output must contain %q:\n%s", want, res.stderr)
		}
	}
	if exists(filepath.Join(home, "Documents", "worktrees", "feature-login", "root", "root-app")) {
		t.Error("nothing may be created from a stale ref")
	}
}

func TestStateMCPSyncWithRemoteDistinguishesFetchFailureFromMissingBranch(t *testing.T) {
	newArgs := func(scope, repo string) map[string]any {
		return map[string]any{
			"name": "feature-sync-mcp", "root_repo": repo, "scope": scope, "base_branch": "main",
			"sync_with_remote": true,
		}
	}

	// Unreachable origin: a precondition tool error naming repo and remote.
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	repo := filepath.Join(scope, "root-app")
	initRepo(t, repo)
	runGit(t, repo, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	res := callMCPTool(t, repo, testEnv(home), "create_worktree", newArgs(scope, repo))
	if !res.IsError {
		t.Fatalf("an unreachable origin must be a tool error, got %s", res.text(t))
	}
	var payload struct{ Category, Message, Hint string }
	if err := json.Unmarshal([]byte(res.text(t)), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Category != "git" || !strings.Contains(payload.Message, "fetch failed") || !strings.Contains(payload.Message, "'root-app'") || !strings.Contains(payload.Message, "'origin'") || !strings.Contains(payload.Hint, "git said:") {
		t.Errorf("payload = %+v", payload)
	}

	// Reachable origin that lacks the new branch: created from origin/main.
	home2 := t.TempDir()
	scope2 := filepath.Join(t.TempDir(), "workspace")
	repo2 := filepath.Join(scope2, "root-app")
	initRepo(t, repo2)
	ok := callMCPTool(t, repo2, testEnv(home2), "create_worktree", newArgs(scope2, repo2))
	if ok.IsError {
		t.Fatalf("a branch missing on a reachable origin must not fail: %s", ok.text(t))
	}
}

// ── regression: healthy-case output of the touched commands is unchanged ───

func TestStateRegressionHealthyListOutputKeepsItsFieldsAndValues(t *testing.T) {
	ws := stateWorkspace(t)
	res := runE2E(t, t.TempDir(), testEnv(ws.home), "list", "--global", "--json")
	res.requireCode(t, 0)
	row := rowNamed(t, decodeRows(t, res.stdout), ws.name)
	want := map[string]any{
		"name": ws.name, "branch": "feature/feature-state", "path": ws.rootWT,
		"repo_root": ws.rootRepo, "status": "active", "package_count": float64(1),
	}
	for key, value := range want {
		if row[key] != value {
			t.Errorf("list --json %s = %v, want %v", key, row[key], value)
		}
	}
	if _, has := row["reason"]; has {
		t.Errorf("a healthy row has no reason: %v", row)
	}
	// Every previous field keeps its value (checked above); the only new
	// fields are the additive size/age ones from the cleanup flow.
	additive := map[string]bool{"size_bytes": true, "age_days": true, "stale": true}
	for key := range row {
		if _, ok := want[key]; !ok && !additive[key] {
			t.Errorf("list --json row has an unexpected field %q: %v", key, row)
		}
	}
	human := runE2E(t, t.TempDir(), testEnv(ws.home), "list", "--global")
	human.requireCode(t, 0)
	if out := ansiRE.ReplaceAllString(human.stdout, ""); !strings.Contains(out, "active") || !strings.Contains(out, "feature-state (+1 packages)") {
		t.Errorf("list human output changed:\n%s", out)
	}
}

func TestStateRegressionCreateAndAddRepoOutputKeepTheirFields(t *testing.T) {
	ws := createWorkspace(t, "feature-keep", nil, "")
	initRepoWithPackageName(t, filepath.Join(ws.scope, "extra-pkg"), "extra_pkg")

	add := runE2E(t, ws.rootRepo, testEnv(ws.home), "add-repo", ws.name, "--scope", ws.scope, "--repo", "extra-pkg", "--non-interactive", "--yes", "--json")
	add.requireCode(t, 0)
	var added map[string]any
	if err := json.Unmarshal([]byte(add.stdout), &added); err != nil {
		t.Fatalf("add-repo --json: %v\n%s", err, add.stdout)
	}
	for _, key := range []string{"workspace_name", "added_repos", "override_path", "selected_branch"} {
		if _, ok := added[key]; !ok {
			t.Errorf("add-repo --json lost %q: %v", key, added)
		}
	}

	scope := filepath.Join(t.TempDir(), "workspace")
	repo := filepath.Join(scope, "root-app")
	initRepo(t, repo)
	create := runE2E(t, repo, testEnv(t.TempDir()), "create", "feature-created", "--scope", scope, "--root-repo", "root-app",
		"--no-package", "--yes", "--non-interactive", "--json")
	create.requireCode(t, 0)
	var created map[string]any
	if err := json.Unmarshal([]byte(create.stdout), &created); err != nil {
		t.Fatalf("create --json: %v\n%s", err, create.stdout)
	}
	for _, key := range []string{"record", "next_step", "selected_packages", "workspace_path"} {
		if _, ok := created[key]; !ok {
			t.Errorf("create --json lost %q: %v", key, created)
		}
	}
	record := asMap(t, created["record"])
	if record["status"] != "active" || record["branch"] != "feature/feature-created" {
		t.Errorf("create record = %v", record)
	}
}

func TestStateRegressionWorkspaceStatusKeepsItsHealthyFields(t *testing.T) {
	ws := stateWorkspace(t)
	status := toolJSON(t, t.TempDir(), testEnv(ws.home), "workspace_status", map[string]any{"name": ws.name})
	for _, key := range []string{"name", "branch", "status", "container_path", "workspace_file", "root", "packages", "pubspec_overrides"} {
		if _, ok := status[key]; !ok {
			t.Errorf("workspace_status lost %q: %v", key, status)
		}
	}
	if status["status"] != "active" {
		t.Errorf("a healthy workspace stays active: %v", status["status"])
	}
	if _, has := status["reason"]; has {
		t.Errorf("a healthy workspace has no reason: %v", status)
	}
	root := asMap(t, status["root"])
	for key, want := range map[string]any{
		"name": ws.name, "role": "root", "path": ws.rootWT, "repo_root": ws.rootRepo, "branch": "feature/feature-state",
		"exists": true, "dirty": false, "status": "active", "base_branch": "main",
		"ahead": float64(0), "behind": float64(0),
	} {
		if root[key] != want {
			t.Errorf("root.%s = %v, want %v", key, root[key], want)
		}
	}
	if _, has := root["base_warning"]; has {
		t.Errorf("an up-to-date base has no warning: %v", root)
	}
}

// A credentialed origin URL must never be printed: the fetch error redacts the
// userinfo from the URL and from git's own output.
func TestStateFetchErrorRedactsRemoteCredentials(t *testing.T) {
	ws := addRepoFixture(t)
	extra := filepath.Join(ws.scope, "extra-pkg")
	runGit(t, extra, "remote", "set-url", "origin", "https://flutree-user:SECRET-TOKEN-123@127.0.0.1:1/org/extra.git")
	env := append(testEnv(ws.home), "GIT_TERMINAL_PROMPT=0")

	for _, args := range [][]string{
		{"add-repo", ws.name, "--scope", ws.scope, "--repo", "extra-pkg", "--sync-policy", "always", "--non-interactive", "--yes"},
		{"add-repo", ws.name, "--scope", ws.scope, "--repo", "extra-pkg", "--sync-policy", "always", "--non-interactive", "--yes", "--json"},
	} {
		res := runE2E(t, ws.rootRepo, env, args...)
		res.requireCode(t, 1)
		out := res.stdout + res.stderr
		if strings.Contains(out, "SECRET-TOKEN-123") || strings.Contains(out, "flutree-user:") {
			t.Fatalf("credentials leaked in %v output:\n%s", args, out)
		}
		if !strings.Contains(out, "fetch failed") {
			t.Fatalf("expected the fetch failure to be reported, got:\n%s", out)
		}
	}
}
