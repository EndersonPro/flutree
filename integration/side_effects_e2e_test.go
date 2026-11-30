//go:build !windows

// Not built on Windows: uses sh fake toolchain scripts and a PTY.

package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// These tests pin block 2 / T2: SDK setup leaves no tracked file modified (S5),
// the post-create check reports a dirty new worktree (S6) and a sync can
// fast-forward the local base branch (S7). Every test owns its HOME; origins
// are local bare repos and the SDK managers are fakes.

// writeFakeManager replaces the fake tool in tc with a script that logs the
// call (like newFakeToolchain) and then runs body inside the worktree.
func writeFakeManager(t *testing.T, tc fakeToolchain, tool, body string) {
	t.Helper()
	script := fmt.Sprintf("#!/bin/sh\necho \"%s $* @ $(pwd -P)\" >> %q\n%s\n", tool, tc.log, body)
	if err := os.WriteFile(filepath.Join(tc.binDir, tool), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func porcelain(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, dir, "status", "--porcelain"))
}

func sha(t *testing.T, dir, ref string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, dir, "rev-parse", ref))
}

type sdkResultJSON struct {
	Repo          string   `json:"repo"`
	Manager       string   `json:"manager"`
	Version       string   `json:"version"`
	Status        string   `json:"status"`
	Message       string   `json:"message"`
	RestoredFiles []string `json:"restored_files"`
	Warnings      []string `json:"warnings"`
}

type dirtyJSON struct {
	Repo  string   `json:"repo"`
	Path  string   `json:"path"`
	Files []string `json:"files"`
}

type localBaseJSON struct {
	Repo    string `json:"repo"`
	Base    string `json:"base"`
	Status  string `json:"status"`
	Commits int    `json:"commits"`
	Reason  string `json:"reason"`
}

type sideEffectsOutput struct {
	SDKSetup         []sdkResultJSON `json:"sdk_setup"`
	PostCreateDirty  []dirtyJSON     `json:"post_create_dirty"`
	LocalBaseUpdates []localBaseJSON `json:"local_base_updates"`
}

func decodeSideEffects(t *testing.T, res e2eResult) sideEffectsOutput {
	t.Helper()
	var out sideEffectsOutput
	if err := json.Unmarshal([]byte(res.stdout), &out); err != nil {
		t.Fatalf("stdout is not a single JSON document: %v\n%s", err, res.stdout)
	}
	return out
}

func jsonKeys(t *testing.T, raw string) []string {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, raw)
	}
	keys := make([]string, 0, len(doc))
	for k := range doc {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---------------------------------------------------------------- S5: SDK pins

func TestSideEffectsFvmRewriteOfSameVersionIsRestored(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`}, nil, nil)
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "fvm", "printf '{\\n    \"flutter\": \"3.24.0\"\\n}\\n' > .fvmrc")

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	rootWT, _ := sdkWorktrees(t, home)
	if got := porcelain(t, rootWT); got != "" {
		t.Fatalf("git status of the root worktree must be clean after create, got:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(rootWT, ".fvmrc")); string(b) != `{"flutter": "3.24.0"}` {
		t.Fatalf(".fvmrc must be back to the committed content, got %q", b)
	}
	out := decodeSideEffects(t, res)
	if len(out.SDKSetup) != 1 || out.SDKSetup[0].Status != "configured" ||
		len(out.SDKSetup[0].RestoredFiles) != 1 || out.SDKSetup[0].RestoredFiles[0] != ".fvmrc" || len(out.SDKSetup[0].Warnings) != 0 {
		t.Fatalf("sdk_setup must report .fvmrc as restored: %+v", out.SDKSetup)
	}
	if len(out.PostCreateDirty) != 0 {
		t.Fatalf("a restored file is not dirty: %+v", out.PostCreateDirty)
	}
}

func TestSideEffectsRestoredFileIsShownInHumanOutput(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`}, nil, nil)
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "fvm", "printf '{\\n    \"flutter\": \"3.24.0\"\\n}\\n' > .fvmrc")

	res := createWithPackage(t, home, scope, tc.env(home))
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "restored") || !strings.Contains(res.stdout, ".fvmrc") {
		t.Fatalf("human output must say .fvmrc was restored:\n%s", res.stdout)
	}
}

func TestSideEffectsRealVersionChangeIsKeptAndWarned(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`}, nil, nil)
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "fvm", "printf '{\"flutter\": \"3.99.0\"}' > .fvmrc")

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	rootWT, _ := sdkWorktrees(t, home)
	if b, _ := os.ReadFile(filepath.Join(rootWT, ".fvmrc")); string(b) != `{"flutter": "3.99.0"}` {
		t.Fatalf("a real version change must be left untouched, got %q", b)
	}
	out := decodeSideEffects(t, res)
	if len(out.SDKSetup) != 1 || len(out.SDKSetup[0].RestoredFiles) != 0 || len(out.SDKSetup[0].Warnings) != 1 ||
		!strings.Contains(out.SDKSetup[0].Warnings[0], ".fvmrc") {
		t.Fatalf("sdk_setup must warn about .fvmrc: %+v", out.SDKSetup)
	}

	home2 := t.TempDir()
	human := createWithPackage(t, home2, sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`}, nil, nil), tc.env(home2))
	human.requireCode(t, 0)
	if !strings.Contains(human.stderr, "[warning]") || !strings.Contains(human.stderr, ".fvmrc") {
		t.Fatalf("stderr must carry a warning about .fvmrc:\n%s", human.stderr)
	}
}

func TestSideEffectsManagerEditsOfOtherTrackedFilesAreRestored(t *testing.T) {
	// puro may touch .vscode/settings.json: the rule covers any tracked file.
	home := t.TempDir()
	scope := sdkScope(t, map[string]string{".vscode/settings.json": "{\"a\": 1}\n"}, nil, map[string]string{".puro.json": `{"env": "stable"}`})
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "puro", "printf '{\\n  \"a\": 1\\n}\\n' > .vscode/settings.json")

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	rootWT, _ := sdkWorktrees(t, home)
	if got := porcelain(t, rootWT); got != "" {
		t.Fatalf("worktree must be clean, got:\n%s", got)
	}
	out := decodeSideEffects(t, res)
	if len(out.SDKSetup) != 1 || len(out.SDKSetup[0].RestoredFiles) != 1 || out.SDKSetup[0].RestoredFiles[0] != ".vscode/settings.json" {
		t.Fatalf("sdk_setup must report .vscode/settings.json as restored: %+v", out.SDKSetup)
	}
}

func TestSideEffectsAlreadyPinnedSkipsTheManager(t *testing.T) {
	home := t.TempDir()
	// The repo commits the pin and the manager's local link, as if it had run.
	scope := sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`, ".fvm/flutter_sdk": "link"}, nil, nil)
	tc := newFakeToolchain(t, 0)

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	if got := sdkCalls(t, tc); len(got) != 0 {
		t.Fatalf("the manager must not run when the worktree already pins the version, got %q", got)
	}
	out := decodeSideEffects(t, res)
	if len(out.SDKSetup) != 1 || out.SDKSetup[0].Status != "skipped" || !strings.Contains(out.SDKSetup[0].Message, "already pinned") {
		t.Fatalf("sdk_setup must say skipped: already pinned: %+v", out.SDKSetup)
	}

	home2 := t.TempDir()
	human := createWithPackage(t, home2, sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`, ".fvm/flutter_sdk": "link"}, nil, nil), tc.env(home2))
	human.requireCode(t, 0)
	if !strings.Contains(human.stdout, "already pinned") {
		t.Fatalf("human output must say already pinned:\n%s", human.stdout)
	}
}

func TestSideEffectsPinWithoutLocalLinkStillRunsTheManager(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`}, nil, nil)
	tc := newFakeToolchain(t, 0)

	createWithPackage(t, home, scope, tc.env(home)).requireCode(t, 0)

	if got := sdkCalls(t, tc); len(got) != 1 {
		t.Fatalf("a pin without the manager's local link must run the manager, got %q", got)
	}
}

func TestSideEffectsSDKStepWithoutPinsIsUnchanged(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, nil, nil, nil)
	tc := newFakeToolchain(t, 0)

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	if got := sdkCalls(t, tc); len(got) != 0 {
		t.Fatalf("no pins, no manager call; got %q", got)
	}
	for _, key := range jsonKeys(t, res.stdout) {
		switch key {
		case "record", "next_step", "selected_packages", "workspace_path", "package_overrides", "container_path", "agent_dir", "agent_dir_reason":
		default:
			t.Fatalf("create without pins must keep its previous output fields, found %q in %s", key, res.stdout)
		}
	}
}

// ------------------------------------------------------- S6: post-create check

func TestSideEffectsPostCreateDirtyReportsUnignoredFiles(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, nil, nil, map[string]string{".puro.json": `{"env": "stable"}`})
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "puro", "echo state > .puro_state")

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	rootWT, _ := sdkWorktrees(t, home)
	out := decodeSideEffects(t, res)
	if len(out.PostCreateDirty) != 1 || out.PostCreateDirty[0].Repo != "root-app" ||
		realPath(t, out.PostCreateDirty[0].Path) != rootWT ||
		len(out.PostCreateDirty[0].Files) != 1 || out.PostCreateDirty[0].Files[0] != ".puro_state" {
		t.Fatalf("post_create_dirty = %+v, want root-app with .puro_state", out.PostCreateDirty)
	}
	home2 := t.TempDir()
	human := createWithPackage(t, home2, sdkScope(t, nil, nil, map[string]string{".puro.json": `{"env": "stable"}`}), tc.env(home2))
	human.requireCode(t, 0)
	if !strings.Contains(human.stderr, "[warning]") || !strings.Contains(human.stderr, ".puro_state") {
		t.Fatalf("stderr must carry the warning:\n%s", human.stderr)
	}
	// The user's files are reported, never removed.
	if !exists(filepath.Join(rootWT, ".puro_state")) {
		t.Fatalf("the check must not delete anything")
	}
}

func TestSideEffectsPostCreateDirtyIsEmptyWhenClean(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, nil, nil, nil)
	tc := newFakeToolchain(t, 0)

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	if out := decodeSideEffects(t, res); len(out.PostCreateDirty) != 0 {
		t.Fatalf("a clean create has nothing to report: %+v", out.PostCreateDirty)
	}
	if strings.Contains(res.stderr, "not clean") {
		t.Fatalf("no warning expected:\n%s", res.stderr)
	}
}

func TestSideEffectsPostCreateIgnoresFilesFlutreeOwns(t *testing.T) {
	// A workspace with a package gets pubspec_overrides.yaml (excluded through
	// info/exclude) and a copied .env: neither is a finding.
	home := t.TempDir()
	scope := sdkScope(t, nil, nil, map[string]string{".env": "A=1\n"})
	tc := newFakeToolchain(t, 0)

	res := createWithPackage(t, home, scope, tc.env(home), "--json")
	res.requireCode(t, 0)

	rootWT, _ := sdkWorktrees(t, home)
	if !exists(filepath.Join(rootWT, "pubspec_overrides.yaml")) || !exists(filepath.Join(rootWT, ".env")) {
		t.Fatalf("setup: expected pubspec_overrides.yaml and .env in %s", rootWT)
	}
	if out := decodeSideEffects(t, res); len(out.PostCreateDirty) != 0 {
		t.Fatalf("files flutree owns must not be reported: %+v", out.PostCreateDirty)
	}
}

func TestSideEffectsAddRepoReportsDirtyNewWorktree(t *testing.T) {
	ws := createWorkspace(t, "feature-sdk", nil, "")
	pkg := filepath.Join(ws.scope, "core-pkg")
	initRepoWithPackageName(t, pkg, "core")
	runGit(t, pkg, "commit", "--allow-empty", "-m", "noop")
	runGit(t, pkg, "push", "origin", "main")
	writeFile(t, filepath.Join(pkg, ".puro.json"), `{"env": "stable"}`)
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "puro", "echo state > .puro_state")

	res := runE2E(t, ws.rootRepo, tc.env(ws.home), "add-repo", ws.name, "--scope", ws.scope, "--repo", "core-pkg",
		"--package-base", "core-pkg=main", "--non-interactive", "--yes", "--json")
	res.requireCode(t, 0)

	out := decodeSideEffects(t, res)
	if len(out.PostCreateDirty) != 1 || out.PostCreateDirty[0].Repo != "core-pkg" || out.PostCreateDirty[0].Files[0] != ".puro_state" {
		t.Fatalf("add-repo must report the dirty new worktree: %+v\nstderr:\n%s", out.PostCreateDirty, res.stderr)
	}
}

func TestSideEffectsAddRepoWarnsOnStderrForDirtyNewWorktree(t *testing.T) {
	ws := createWorkspace(t, "feature-sdk", nil, "")
	pkg := filepath.Join(ws.scope, "core-pkg")
	initRepoWithPackageName(t, pkg, "core")
	writeFile(t, filepath.Join(pkg, ".puro.json"), `{"env": "stable"}`)
	tc := newFakeToolchain(t, 0)
	writeFakeManager(t, tc, "puro", "echo state > .puro_state")

	res := runE2E(t, ws.rootRepo, tc.env(ws.home), "add-repo", ws.name, "--scope", ws.scope, "--repo", "core-pkg",
		"--package-base", "core-pkg=main", "--non-interactive", "--yes")
	res.requireCode(t, 0)
	if !strings.Contains(res.stderr, "[warning]") || !strings.Contains(res.stderr, ".puro_state") {
		t.Fatalf("add-repo must warn on stderr:\n%s", res.stderr)
	}
}

// ----------------------------------------------------- S7: update the local base

// baseRepo is the package repo core-pkg, with a develop branch that origin is
// ahead of. checkedOut keeps develop checked out in the source repo.
type baseRepo struct {
	ws          e2eWorkspace
	repo        string
	remote      string
	checkedOut  bool
	localCommit bool
}

func newBaseRepo(t *testing.T, checkedOut, diverged bool) baseRepo {
	t.Helper()
	ws := createWorkspace(t, "feature-sdk", nil, "")
	repo := filepath.Join(ws.scope, "core-pkg")
	initRepoWithPackageName(t, repo, "core")
	runGit(t, repo, "checkout", "-b", "develop")
	runGit(t, repo, "push", "-u", "origin", "develop")
	if diverged {
		writeFile(t, filepath.Join(repo, "local.txt"), "local\n")
		runGit(t, repo, "add", "local.txt")
		runGit(t, repo, "commit", "-m", "local only")
	}
	remote := strings.TrimSpace(runGit(t, repo, "remote", "get-url", "origin"))
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "--branch", "develop", remote, clone)
	runGit(t, clone, "config", "user.email", "flutree@example.com")
	runGit(t, clone, "config", "user.name", "Flutree Tests")
	for i := 1; i <= 2; i++ {
		writeFile(t, filepath.Join(clone, fmt.Sprintf("upstream-%d.txt", i)), "upstream\n")
		runGit(t, clone, "add", ".")
		runGit(t, clone, "commit", "-m", fmt.Sprintf("upstream %d", i))
	}
	runGit(t, clone, "push", "origin", "develop")
	if !checkedOut {
		runGit(t, repo, "checkout", "main")
	}
	return baseRepo{ws: ws, repo: repo, remote: remote, checkedOut: checkedOut}
}

func (b baseRepo) addRepo(t *testing.T, extra ...string) e2eResult {
	t.Helper()
	args := append([]string{"add-repo", b.ws.name, "--scope", b.ws.scope, "--repo", "core-pkg",
		"--package-base", "core-pkg=develop", "--package-branch-source", "core-pkg=feature/sync",
		"--sync-policy", "always", "--non-interactive", "--yes", "--json"}, extra...)
	return runE2E(t, b.ws.rootRepo, testEnv(b.ws.home), args...)
}

func (b baseRepo) setPolicy(t *testing.T, value string) {
	t.Helper()
	runE2E(t, b.ws.rootRepo, testEnv(b.ws.home), "config", "set", "sync.update_local_base", value).requireCode(t, 0)
}

func (b baseRepo) originDevelop(t *testing.T) string {
	return sha(t, b.remote, "refs/heads/develop")
}

func TestSideEffectsUpdateLocalBaseNotCheckedOut(t *testing.T) {
	b := newBaseRepo(t, false, false)
	b.setPolicy(t, "always")
	before := sha(t, b.repo, "develop")

	res := b.addRepo(t)
	res.requireCode(t, 0)

	if got := sha(t, b.repo, "develop"); got != b.originDevelop(t) || got == before {
		t.Fatalf("local develop must be fast-forwarded to origin/develop (before %s, after %s, origin %s)", before, got, b.originDevelop(t))
	}
	out := decodeSideEffects(t, res)
	if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "updated" || out.LocalBaseUpdates[0].Commits != 2 ||
		out.LocalBaseUpdates[0].Base != "develop" || out.LocalBaseUpdates[0].Repo != "core-pkg" {
		t.Fatalf("local_base_updates = %+v, want core-pkg develop updated 2", out.LocalBaseUpdates)
	}
	if got := runGit(t, b.repo, "branch", "--show-current"); strings.TrimSpace(got) != "main" {
		t.Fatalf("the source checkout must not change, on %q", got)
	}
}

func TestSideEffectsUpdateLocalBaseCheckedOutClean(t *testing.T) {
	b := newBaseRepo(t, true, false)
	b.setPolicy(t, "always")

	res := b.addRepo(t)
	res.requireCode(t, 0)

	if got := sha(t, b.repo, "HEAD"); got != b.originDevelop(t) {
		t.Fatalf("the clean checkout of develop must be fast-forwarded: HEAD %s, origin %s", got, b.originDevelop(t))
	}
	if !exists(filepath.Join(b.repo, "upstream-2.txt")) {
		t.Fatalf("the working tree must follow the fast-forward")
	}
	out := decodeSideEffects(t, res)
	if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "updated" || out.LocalBaseUpdates[0].Commits != 2 {
		t.Fatalf("local_base_updates = %+v", out.LocalBaseUpdates)
	}
}

func TestSideEffectsUpdateLocalBaseDivergedIsSkipped(t *testing.T) {
	for _, checkedOut := range []bool{false, true} {
		t.Run(fmt.Sprintf("checkedOut=%v", checkedOut), func(t *testing.T) {
			b := newBaseRepo(t, checkedOut, true)
			b.setPolicy(t, "always")
			before := sha(t, b.repo, "develop")

			res := b.addRepo(t)
			res.requireCode(t, 0)

			if got := sha(t, b.repo, "develop"); got != before {
				t.Fatalf("a diverged local develop must not move: %s -> %s", before, got)
			}
			out := decodeSideEffects(t, res)
			if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "skipped" || !strings.Contains(out.LocalBaseUpdates[0].Reason, "diverged") {
				t.Fatalf("local_base_updates = %+v, want skipped: diverged", out.LocalBaseUpdates)
			}
		})
	}
}

func TestSideEffectsUpdateLocalBaseDirtyCheckoutIsSkipped(t *testing.T) {
	b := newBaseRepo(t, true, false)
	b.setPolicy(t, "always")
	writeFile(t, filepath.Join(b.repo, "README.md"), "edited by the user\n")
	before := sha(t, b.repo, "develop")

	res := b.addRepo(t)
	res.requireCode(t, 0)

	if got := sha(t, b.repo, "develop"); got != before {
		t.Fatalf("a dirty checkout must not move: %s -> %s", before, got)
	}
	if b, _ := os.ReadFile(filepath.Join(b.repo, "README.md")); string(b) != "edited by the user\n" {
		t.Fatalf("the user's edit must survive, got %q", b)
	}
	out := decodeSideEffects(t, res)
	if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "skipped" || !strings.Contains(out.LocalBaseUpdates[0].Reason, "dirty") {
		t.Fatalf("local_base_updates = %+v, want skipped: dirty checkout", out.LocalBaseUpdates)
	}
}

func TestSideEffectsUpdateLocalBaseNeverIsSkipped(t *testing.T) {
	b := newBaseRepo(t, false, false)
	b.setPolicy(t, "never")
	before := sha(t, b.repo, "develop")

	res := b.addRepo(t)
	res.requireCode(t, 0)

	if got := sha(t, b.repo, "develop"); got != before {
		t.Fatalf("never must not move develop: %s -> %s", before, got)
	}
	out := decodeSideEffects(t, res)
	if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "skipped" || !strings.Contains(out.LocalBaseUpdates[0].Reason, "never") {
		t.Fatalf("local_base_updates = %+v, want skipped: never", out.LocalBaseUpdates)
	}
}

func TestSideEffectsUpdateLocalBaseAskWithoutTerminalIsSkippedWithANote(t *testing.T) {
	b := newBaseRepo(t, false, false)
	before := sha(t, b.repo, "develop")
	if got := runE2E(t, b.ws.rootRepo, testEnv(b.ws.home), "config", "get", "sync.update_local_base"); strings.TrimSpace(got.stdout) != "ask" {
		t.Fatalf("default sync.update_local_base = %q, want ask", got.stdout)
	}

	res := b.addRepo(t)
	res.requireCode(t, 0)

	if got := sha(t, b.repo, "develop"); got != before {
		t.Fatalf("ask without a terminal must not move develop: %s -> %s", before, got)
	}
	out := decodeSideEffects(t, res)
	if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "skipped" || !strings.Contains(out.LocalBaseUpdates[0].Reason, "non-interactive") {
		t.Fatalf("local_base_updates = %+v, want skipped: non-interactive", out.LocalBaseUpdates)
	}
}

func TestSideEffectsUpdateLocalBaseIsShownInHumanOutput(t *testing.T) {
	b := newBaseRepo(t, false, false)
	b.setPolicy(t, "always")
	args := []string{"add-repo", b.ws.name, "--scope", b.ws.scope, "--repo", "core-pkg",
		"--package-base", "core-pkg=develop", "--package-branch-source", "core-pkg=feature/sync",
		"--sync-policy", "always", "--non-interactive", "--yes"}

	res := runE2E(t, b.ws.rootRepo, testEnv(b.ws.home), args...)
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "updated 2 commits") {
		t.Fatalf("human output must say updated 2 commits:\n%s", res.stdout)
	}
}

func TestSideEffectsConfigUpdateLocalBaseValidation(t *testing.T) {
	home := t.TempDir()
	set := runE2E(t, home, testEnv(home), "config", "set", "sync.update_local_base", "Always")
	set.requireCode(t, 0)
	if strings.TrimSpace(set.stdout) == "" || !strings.Contains(set.stdout, "always") {
		t.Fatalf("stored value must be normalized to always: %q", set.stdout)
	}
	bad := runE2E(t, home, testEnv(home), "config", "set", "sync.update_local_base", "sometimes")
	bad.requireCode(t, 2)
	if !strings.Contains(bad.stderr, "[input] Invalid value for sync.update_local_base.") {
		t.Fatalf("unexpected stderr: %s", bad.stderr)
	}
}

func TestSideEffectsCreateWithSyncUpdatesLocalBaseWhenAllowed(t *testing.T) {
	// `create` offers the sync interactively: answer the prompts through stdin.
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	repo := filepath.Join(scope, "root-app")
	initRepoWithPackageName(t, repo, "root_app")
	runGit(t, repo, "checkout", "-b", "develop")
	runGit(t, repo, "push", "-u", "origin", "develop")
	remote := strings.TrimSpace(runGit(t, repo, "remote", "get-url", "origin"))
	clone := filepath.Join(t.TempDir(), "clone")
	runGit(t, filepath.Dir(clone), "clone", "--branch", "develop", remote, clone)
	runGit(t, clone, "config", "user.email", "flutree@example.com")
	runGit(t, clone, "config", "user.name", "Flutree Tests")
	writeFile(t, filepath.Join(clone, "upstream.txt"), "upstream\n")
	runGit(t, clone, "add", ".")
	runGit(t, clone, "commit", "-m", "upstream")
	runGit(t, clone, "push", "origin", "develop")
	runGit(t, repo, "checkout", "main")
	runE2E(t, home, testEnv(home), "config", "set", "sync.update_local_base", "always").requireCode(t, 0)

	cmd := exec.Command(buildCLI(t), "create", "feature-sync", "--scope", scope, "--root-repo", "root-app",
		"--no-package", "--base-branch", "develop", "--json")
	cmd.Dir = repo
	cmd.Env = testEnv(home)
	cmd.Stdin = strings.NewReader("APPLY\ny\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("create: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}

	if got, want := sha(t, repo, "develop"), sha(t, remote, "refs/heads/develop"); got != want {
		t.Fatalf("create with sync must fast-forward local develop: %s, origin %s", got, want)
	}
	var out sideEffectsOutput
	raw := stdout.String()
	if i := strings.Index(raw, "{\n"); i >= 0 {
		raw = raw[i:]
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("no JSON result: %v\n%s", err, stdout.String())
	}
	if len(out.LocalBaseUpdates) != 1 || out.LocalBaseUpdates[0].Status != "updated" || out.LocalBaseUpdates[0].Commits != 1 {
		t.Fatalf("local_base_updates = %+v", out.LocalBaseUpdates)
	}
}

// ----------------------------------------------------------------- regressions

func TestSideEffectsAddRepoWithoutSyncKeepsItsOutputFields(t *testing.T) {
	ws := createWorkspace(t, "feature-sdk", nil, "")
	pkg := filepath.Join(ws.scope, "core-pkg")
	initRepoWithPackageName(t, pkg, "core")
	tc := newFakeToolchain(t, 0)

	res := runE2E(t, ws.rootRepo, tc.env(ws.home), "add-repo", ws.name, "--scope", ws.scope, "--repo", "core-pkg",
		"--package-base", "core-pkg=main", "--sync-policy", "never", "--non-interactive", "--yes", "--json")
	res.requireCode(t, 0)

	for _, key := range jsonKeys(t, res.stdout) {
		switch key {
		case "workspace_name", "added_repos", "override_path", "selected_branch", "package_overrides", "container_path", "agent_dir", "agent_dir_reason":
		default:
			t.Fatalf("add-repo without sync or pins must keep its previous fields, found %q in %s", key, res.stdout)
		}
	}
}

func TestSideEffectsCreateWithoutSyncDoesNotTouchLocalBranches(t *testing.T) {
	b := newBaseRepo(t, false, false)
	b.setPolicy(t, "always")
	before := sha(t, b.repo, "develop")

	res := runE2E(t, b.ws.rootRepo, testEnv(b.ws.home), "add-repo", b.ws.name, "--scope", b.ws.scope, "--repo", "core-pkg",
		"--package-base", "core-pkg=develop", "--package-branch-source", "core-pkg=feature/nosync",
		"--sync-policy", "never", "--non-interactive", "--yes", "--json")
	res.requireCode(t, 0)

	if got := sha(t, b.repo, "develop"); got != before {
		t.Fatalf("without a sync no local branch may move: %s -> %s", before, got)
	}
	if out := decodeSideEffects(t, res); len(out.LocalBaseUpdates) != 0 {
		t.Fatalf("no sync, no local_base_updates: %+v", out.LocalBaseUpdates)
	}
}

// A manager link that points to a deleted SDK is not "already pinned": the
// manager must run to repair it.
func TestSideEffectsDanglingSDKLinkStillRunsTheManager(t *testing.T) {
	home := t.TempDir()
	scope := sdkScope(t, map[string]string{".fvmrc": `{"flutter": "3.24.0"}`}, nil, nil)
	root := filepath.Join(scope, "root-app")
	if err := os.MkdirAll(filepath.Join(root, ".fvm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "deleted-sdk"), filepath.Join(root, ".fvm", "flutter_sdk")); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", ".fvm/flutter_sdk")
	runGit(t, root, "commit", "-m", "dangling sdk link")
	runGit(t, root, "push", "origin", "main")
	tc := newFakeToolchain(t, 0)

	createWithPackage(t, home, scope, tc.env(home)).requireCode(t, 0)

	if got := sdkCalls(t, tc); len(got) != 1 {
		t.Fatalf("a dangling manager link must not count as pinned; the manager must run, got %q", got)
	}
}
