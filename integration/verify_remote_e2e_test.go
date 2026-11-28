//go:build !windows

// Not built on Windows: uses sh fake toolchain scripts and POSIX signals.

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const verifyDartSDK = "environment:\n  sdk: ^3.0.0\n"

// verifyToolchain installs fake flutter/dart scripts that log one line per
// call: "<tool> <args> @ <cwd> overrides=<present|absent> git=<..> dart_tool=<..>
// build=<..>". body runs after the log line (use it to fail, print or sleep).
type verifyToolchain struct {
	binDir string
	log    string
}

func newVerifyToolchain(t *testing.T, body string) verifyToolchain {
	t.Helper()
	dir := t.TempDir()
	tc := verifyToolchain{binDir: filepath.Join(dir, "bin"), log: filepath.Join(dir, "calls.log")}
	if err := os.MkdirAll(tc.binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"flutter", "dart"} {
		script := fmt.Sprintf("#!/bin/sh\n"+
			"echo \"%s $* @ $(pwd -P) overrides=$([ -e pubspec_overrides.yaml ] && echo present || echo absent)"+
			" git=$([ -e .git ] && echo present || echo absent)"+
			" dart_tool=$([ -e .dart_tool ] && echo present || echo absent)"+
			" build=$([ -e build ] && echo present || echo absent)\" >> %q\n%s\n", tool, tc.log, body)
		if err := os.WriteFile(filepath.Join(tc.binDir, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tc
}

// env puts the toolchain first on PATH and gives the run its own TMPDIR, so
// the test can prove the temporary copy is gone.
func (tc verifyToolchain) env(home, tmpDir string) []string {
	return append(testEnv(home), "PATH="+tc.binDir+string(os.PathListSeparator)+os.Getenv("PATH"), "TMPDIR="+tmpDir)
}

func (tc verifyToolchain) calls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(tc.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// treeFingerprint hashes every file under dir (except .git) so a test can prove
// a worktree is byte-identical before and after.
func treeFingerprint(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		rel, _ := filepath.Rel(dir, path)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func requireSameTree(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Errorf("%s: file count changed %d -> %d", label, len(before), len(after))
	}
	for path, sum := range before {
		if after[path] != sum {
			t.Errorf("%s: %s changed", label, path)
		}
	}
}

func requireEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the temporary copy must be removed; %s still holds %v", dir, names)
	}
}

func stepByName(t *testing.T, doc map[string]any, name string) map[string]any {
	t.Helper()
	for _, s := range asSlice(t, doc["steps"]) {
		if step := asMap(t, s); step["name"] == name {
			return step
		}
	}
	t.Fatalf("no step %q in %v", name, doc["steps"])
	return nil
}

// verifyWorkspace creates a workspace with the given packages and some local
// build artifacts in the root worktree.
func verifyWorkspace(t *testing.T, name string, packages []string, pubspecBody string) e2eWorkspace {
	t.Helper()
	ws := createWorkspace(t, name, packages, pubspecBody)
	writeFile(t, filepath.Join(ws.rootWT, ".dart_tool", "package_config.json"), "{}\n")
	writeFile(t, filepath.Join(ws.rootWT, "build", "out.txt"), "artifact\n")
	return ws
}

func snapshotWorkspace(t *testing.T, ws e2eWorkspace) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{ws.rootWT: treeFingerprint(t, ws.rootWT)}
	for _, p := range ws.pkgWTs {
		out[p] = treeFingerprint(t, p)
	}
	return out
}

func requireWorkspaceUnchanged(t *testing.T, ws e2eWorkspace, before map[string]map[string]string) {
	t.Helper()
	for path, fp := range before {
		requireSameTree(t, path, fp, treeFingerprint(t, path))
	}
	if out := runGit(t, ws.rootWT, "status", "--porcelain"); strings.Contains(out, "pubspec") {
		t.Errorf("git status of the root worktree mentions pubspec files:\n%s", out)
	}
}

func TestVerifyRemoteRunsPubGetInATemporaryCopyAndLeavesTheWorkspaceUntouched(t *testing.T) {
	ws := verifyWorkspace(t, "ws-verify", []string{"core-pkg"}, "")
	if !exists(filepath.Join(ws.rootWT, "pubspec_overrides.yaml")) || !exists(filepath.Join(ws.pkgWTs["core-pkg"], "pubspec.yaml")) {
		t.Fatal("fixture: the root worktree must have its generated pubspec_overrides.yaml")
	}
	before := snapshotWorkspace(t, ws)
	statusBefore := runGit(t, ws.rootWT, "status", "--porcelain")

	tc := newVerifyToolchain(t, "")
	tmp := t.TempDir()
	res := runE2E(t, t.TempDir(), tc.env(ws.home, tmp), "verify-remote", ws.name, "--json")
	res.requireCode(t, 0)

	calls := tc.calls(t)
	if len(calls) != 1 {
		t.Fatalf("calls = %v, want exactly one `dart pub get`", calls)
	}
	call := calls[0]
	if !strings.HasPrefix(call, "dart pub get @ ") {
		t.Errorf("call = %q, want dart pub get", call)
	}
	cwd := strings.Fields(strings.SplitN(call, " @ ", 2)[1])[0]
	if realRoot := realPath(t, ws.rootWT); strings.HasPrefix(cwd, realRoot) || strings.HasPrefix(cwd, realPath(t, filepath.Dir(filepath.Dir(ws.rootWT)))) {
		t.Errorf("pub get ran inside the workspace (%s), it must run in a temporary copy", cwd)
	}
	if !strings.HasPrefix(cwd, realPath(t, tmp)) || filepath.Base(cwd) != "root-app" {
		t.Errorf("pub get cwd = %s, want <TMPDIR>/<temp>/root-app", cwd)
	}
	for _, want := range []string{"overrides=absent", "git=absent", "dart_tool=absent", "build=absent"} {
		if !strings.Contains(call, want) {
			t.Errorf("the copy must not carry local state; missing %q in %q", want, call)
		}
	}

	doc := decodeObject(t, res.stdout)
	if doc["schema"] != "flutree.verify_remote/v1" || doc["ok"] != true || doc["workspace"] != ws.name {
		t.Errorf("report = %v", doc)
	}
	if doc["temp_dir_removed"] != true || exists(doc["temp_dir"].(string)) {
		t.Errorf("the temp dir must be reported removed and be gone: %v", doc["temp_dir"])
	}
	wt := asMap(t, doc["worktree"])
	if wt["unchanged"] != true || len(asSlice(t, wt["checked"])) != 2 {
		t.Errorf("worktree = %v, want unchanged with root and package checked", wt)
	}
	if pubGet := stepByName(t, doc, "pub_get"); pubGet["status"] != "passed" || pubGet["command"] != "dart pub get" {
		t.Errorf("pub_get step = %v", pubGet)
	}
	if analyze := stepByName(t, doc, "analyze"); analyze["status"] != "skipped" {
		t.Errorf("analyze step = %v, want skipped without --analyze", analyze)
	}

	requireEmptyDir(t, tmp)
	requireWorkspaceUnchanged(t, ws, before)
	if got := runGit(t, ws.rootWT, "status", "--porcelain"); got != statusBefore {
		t.Errorf("git status --porcelain changed:\nbefore:\n%s\nafter:\n%s", statusBefore, got)
	}
}

func TestVerifyRemoteHumanOutputShowsStepsAndTheProof(t *testing.T) {
	ws := verifyWorkspace(t, "ws-human", nil, "")
	tc := newVerifyToolchain(t, "")
	res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name)
	res.requireCode(t, 0)
	for _, want := range []string{"[OK]   copy", "[OK]   pub_get: dart pub get", "[SKIP] analyze", "Workspace unchanged", "Temporary copy removed", "Result: the workspace resolves"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("output lacks %q:\n%s", want, res.stdout)
		}
	}
}

func TestVerifyRemoteFailingPubGetExitsOneAndStillRemovesTheCopy(t *testing.T) {
	ws := verifyWorkspace(t, "ws-fail", nil, "")
	before := snapshotWorkspace(t, ws)
	tc := newVerifyToolchain(t, "echo 'Because root_app depends on missing_pkg ...'\nexit 1")
	tmp := t.TempDir()
	res := runE2E(t, t.TempDir(), tc.env(ws.home, tmp), "verify-remote", ws.name, "--analyze", "--json")
	res.requireCode(t, 1)

	doc := decodeObject(t, res.stdout)
	if doc["ok"] != false {
		t.Errorf("ok = %v, want false", doc["ok"])
	}
	pubGet := stepByName(t, doc, "pub_get")
	if pubGet["status"] != "failed" || pubGet["exit_code"] != float64(1) || !strings.Contains(pubGet["output_tail"].(string), "missing_pkg") {
		t.Errorf("pub_get step = %v", pubGet)
	}
	if analyze := stepByName(t, doc, "analyze"); analyze["status"] != "skipped" {
		t.Errorf("analyze must be skipped after a failed pub get: %v", analyze)
	}
	if calls := tc.calls(t); len(calls) != 1 {
		t.Errorf("only pub get may run: %v", calls)
	}
	if doc["temp_dir_removed"] != true {
		t.Errorf("temp_dir_removed = %v", doc["temp_dir_removed"])
	}
	if !strings.Contains(res.stderr, "does not resolve") {
		t.Errorf("stderr must carry the error:\n%s", res.stderr)
	}
	requireEmptyDir(t, tmp)
	requireWorkspaceUnchanged(t, ws, before)
}

func TestVerifyRemoteAnalyzeRunsDartAndFlutterAnalyze(t *testing.T) {
	t.Run("dart", func(t *testing.T) {
		ws := verifyWorkspace(t, "ws-an-dart", nil, "")
		tc := newVerifyToolchain(t, "")
		res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--analyze", "--json")
		res.requireCode(t, 0)
		calls := tc.calls(t)
		if len(calls) != 2 || !strings.HasPrefix(calls[0], "dart pub get @ ") || !strings.HasPrefix(calls[1], "dart analyze @ ") {
			t.Fatalf("calls = %v, want dart pub get then dart analyze", calls)
		}
		if step := stepByName(t, decodeObject(t, res.stdout), "analyze"); step["status"] != "passed" || step["command"] != "dart analyze" {
			t.Errorf("analyze step = %v", step)
		}
	})
	t.Run("flutter", func(t *testing.T) {
		ws := verifyWorkspace(t, "ws-an-flutter", nil, "dependencies:\n  flutter:\n    sdk: flutter\n")
		tc := newVerifyToolchain(t, "")
		runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--analyze").requireCode(t, 0)
		calls := tc.calls(t)
		if len(calls) != 2 || !strings.HasPrefix(calls[0], "flutter pub get @ ") || !strings.HasPrefix(calls[1], "flutter analyze @ ") {
			t.Fatalf("calls = %v, want flutter pub get then flutter analyze", calls)
		}
	})
	t.Run("a failing analyze exits 1", func(t *testing.T) {
		ws := verifyWorkspace(t, "ws-an-fail", nil, "")
		tc := newVerifyToolchain(t, `case "$*" in analyze*) echo "error • undefined name"; exit 3;; esac`)
		res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--analyze", "--json")
		res.requireCode(t, 1)
		doc := decodeObject(t, res.stdout)
		if step := stepByName(t, doc, "analyze"); step["status"] != "failed" || step["exit_code"] != float64(3) {
			t.Errorf("analyze step = %v", step)
		}
		if step := stepByName(t, doc, "pub_get"); step["status"] != "passed" {
			t.Errorf("pub_get step = %v", step)
		}
	})
}

func TestVerifyRemoteReportsCredentialFailuresAndRedactsURLs(t *testing.T) {
	ws := verifyWorkspace(t, "ws-cred", nil, "")
	tc := newVerifyToolchain(t, "echo \"fatal: Authentication failed for 'https://user:s3cr3t@example.com/org/repo.git/'\" >&2\nexit 1")
	res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--json")
	res.requireCode(t, 1)
	if strings.Contains(res.stdout, "s3cr3t") || strings.Contains(res.stderr, "s3cr3t") {
		t.Fatalf("URL credentials leaked:\nstdout:\n%s\nstderr:\n%s", res.stdout, res.stderr)
	}
	step := stepByName(t, decodeObject(t, res.stdout), "pub_get")
	if step["kind"] != "credentials" || !strings.Contains(step["output_tail"].(string), "https://***@example.com") {
		t.Errorf("pub_get step = %v, want kind credentials and a redacted URL", step)
	}
}

func TestVerifyRemoteReportsNetworkFailures(t *testing.T) {
	ws := verifyWorkspace(t, "ws-net", nil, "")
	tc := newVerifyToolchain(t, "echo \"fatal: unable to access 'https://example.com/a.git/': Could not resolve host: example.com\" >&2\nexit 1")
	res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--json")
	res.requireCode(t, 1)
	if step := stepByName(t, decodeObject(t, res.stdout), "pub_get"); step["kind"] != "network" {
		t.Errorf("pub_get step = %v, want kind network", step)
	}
}

func TestVerifyRemoteBoundsTheOutputTail(t *testing.T) {
	ws := verifyWorkspace(t, "ws-tail", nil, "")
	tc := newVerifyToolchain(t, "i=0; while [ $i -lt 500 ]; do echo \"line $i\"; i=$((i+1)); done\nexit 1")
	res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--json")
	res.requireCode(t, 1)
	step := stepByName(t, decodeObject(t, res.stdout), "pub_get")
	tail := step["output_tail"].(string)
	if step["output_truncated"] != true || strings.Contains(tail, "line 0\n") || !strings.HasSuffix(tail, "line 499") || len(strings.Split(tail, "\n")) > 40 {
		t.Errorf("output_tail must be the bounded tail (<= 40 lines, ending at line 499): truncated=%v lines=%d", step["output_truncated"], len(strings.Split(tail, "\n")))
	}
}

func TestVerifyRemoteWarnsAboutPathDependenciesOutsideTheRepository(t *testing.T) {
	ws := verifyWorkspace(t, "ws-path", nil, "dependencies:\n  sibling_lib:\n    path: ../sibling-lib\n  inside_lib:\n    path: packages/inside\n")
	before := snapshotWorkspace(t, ws)
	tc := newVerifyToolchain(t, "")
	res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--json")
	res.requireCode(t, 0)
	warnings := asSlice(t, decodeObject(t, res.stdout)["warnings"])
	if len(warnings) != 1 || !strings.Contains(warnings[0].(string), "sibling_lib") || !strings.Contains(warnings[0].(string), "outside the repository") {
		t.Errorf("warnings = %v, want one about sibling_lib (inside_lib stays inside)", warnings)
	}
	requireWorkspaceUnchanged(t, ws, before)
}

func TestVerifyRemoteInterruptRemovesTheCopyAndLeavesTheWorkspaceUntouched(t *testing.T) {
	ws := verifyWorkspace(t, "ws-int", []string{"core-pkg"}, "")
	before := snapshotWorkspace(t, ws)
	tc := newVerifyToolchain(t, "exec sleep 60")
	tmp := t.TempDir()

	cmd := exec.Command(buildCLI(t), "verify-remote", ws.name, "--json")
	cmd.Dir = t.TempDir()
	cmd.Env = tc.env(ws.home, tmp)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for len(tc.calls(t)) == 0 {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("pub get never started\nstderr:\n%s", stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("verify-remote did not stop after SIGINT")
	}
	if code := cmd.ProcessState.ExitCode(); code != 1 {
		t.Errorf("exit code after SIGINT = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	doc := decodeObject(t, stdout.String())
	step := stepByName(t, doc, "pub_get")
	if step["status"] != "failed" || step["kind"] != "interrupted" || doc["temp_dir_removed"] != true {
		t.Errorf("pub_get step = %v, temp_dir_removed = %v", step, doc["temp_dir_removed"])
	}
	requireEmptyDir(t, tmp)
	requireWorkspaceUnchanged(t, ws, before)
}

func TestVerifyRemoteInputErrors(t *testing.T) {
	home := t.TempDir()
	tc := newVerifyToolchain(t, "")
	env := tc.env(home, t.TempDir())
	if res := runE2E(t, t.TempDir(), env, "verify-remote", "no-such-workspace"); res.code != 1 || !strings.Contains(res.stderr, "no-such-workspace") {
		t.Errorf("unknown workspace: code=%d stderr=%q, want exit 1 naming it", res.code, res.stderr)
	}
	if res := runE2E(t, t.TempDir(), env, "verify-remote"); res.code != 2 || !strings.Contains(res.stderr, "Missing workspace name") {
		t.Errorf("missing name: code=%d stderr=%q, want exit 2", res.code, res.stderr)
	}
	if calls := tc.calls(t); len(calls) != 0 {
		t.Errorf("no command may run: %v", calls)
	}
}

func TestVerifyRemoteMCPTool(t *testing.T) {
	ws := verifyWorkspace(t, "ws-mcp-verify", []string{"core-pkg"}, "")
	before := snapshotWorkspace(t, ws)
	tc := newVerifyToolchain(t, "")
	tmp := t.TempDir()
	env := tc.env(ws.home, tmp)

	doc := toolJSON(t, t.TempDir(), env, "verify_remote", map[string]any{"name": ws.name, "analyze": true})
	if doc["schema"] != "flutree.verify_remote/v1" || doc["ok"] != true || doc["analyze"] != true {
		t.Errorf("verify_remote = %v", doc)
	}
	if asMap(t, doc["worktree"])["unchanged"] != true || doc["temp_dir_removed"] != true {
		t.Errorf("verify_remote must prove the workspace is untouched: %v", doc)
	}
	if calls := tc.calls(t); len(calls) != 2 {
		t.Errorf("calls = %v, want pub get and analyze", calls)
	}
	requireEmptyDir(t, tmp)
	requireWorkspaceUnchanged(t, ws, before)

	// ok=false is a normal result, not a tool error.
	failing := newVerifyToolchain(t, "exit 1")
	bad := toolJSON(t, t.TempDir(), failing.env(ws.home, t.TempDir()), "verify_remote", map[string]any{"name": ws.name})
	if bad["ok"] != false {
		t.Errorf("a failing pub get must come back as ok=false: %v", bad)
	}
	if got := toolErrorCategory(t, t.TempDir(), env, "verify_remote", map[string]any{"name": "nope"}); got != "precondition" {
		t.Errorf("unknown workspace category = %q, want precondition", got)
	}

	// The tool is read-only for the workspace but says it uses the network.
	var listed struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(mcpRPC(t, t.TempDir(), env, "tools/list", map[string]any{}), &listed); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range listed.Tools {
		if tool.Name != "verify_remote" {
			continue
		}
		found = true
		if !strings.Contains(tool.Description, "NETWORK") || !strings.Contains(tool.Description, "READ-ONLY") {
			t.Errorf("description must state read-only and network use: %s", tool.Description)
		}
	}
	if !found {
		t.Error("verify_remote must be listed")
	}
}

// With real dart: the root depends on a package by git URL (a local bare repo,
// ref `ci`). In the workspace the package worktree overrides it, so the root
// sees the worktree's code; verify-remote must resolve from git instead.
func TestVerifyRemoteRealDartResolvesGitDependenciesFromTheRemoteRef(t *testing.T) {
	dart, err := exec.LookPath("dart")
	if err != nil {
		t.Skip("dart is not on PATH; real resolution test skipped")
	}
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	env := testEnv(home)

	pkgDir := filepath.Join(scope, "pkg-a")
	initRepoWithPackageName(t, pkgDir, "pkg_a")
	writeFile(t, filepath.Join(pkgDir, "pubspec.yaml"), "name: pkg_a\n"+verifyDartSDK)
	writeFile(t, filepath.Join(pkgDir, "lib", "pkg_a.dart"), "String aSource() => 'a-main';\n")
	commitAndPush(t, pkgDir, "main version")
	runGit(t, pkgDir, "checkout", "-b", "ci")
	writeFile(t, filepath.Join(pkgDir, "lib", "pkg_a.dart"), "String aSource() => 'a-from-git';\nString aOnlyInGit() => 'git';\n")
	runGit(t, pkgDir, "commit", "-am", "ci version")
	runGit(t, pkgDir, "push", "origin", "ci")
	runGit(t, pkgDir, "checkout", "main")
	bare := strings.TrimSpace(runGit(t, pkgDir, "remote", "get-url", "origin"))

	rootDir := filepath.Join(scope, "root-app")
	initRepoWithPackageName(t, rootDir, "root_app")
	writeFile(t, filepath.Join(rootDir, "pubspec.yaml"), "name: root_app\n"+verifyDartSDK+
		"dependencies:\n  pkg_a:\n    git:\n      url: file://"+bare+"\n      ref: ci\n")
	writeFile(t, filepath.Join(rootDir, "lib", "root.dart"), "import 'package:pkg_a/pkg_a.dart';\n\nString rootValue() => aOnlyInGit();\n")
	commitAndPush(t, rootDir, "root")

	runE2E(t, rootDir, env, "create", "ws-real", "--scope", scope, "--root-repo", "root-app",
		"--package", "pkg-a", "--package-base", "pkg-a=main", "--yes", "--non-interactive").requireCode(t, 0)
	rootWT := filepath.Join(home, "Documents", "worktrees", "ws-real", "root", "root-app")
	pkgWT := filepath.Join(home, "Documents", "worktrees", "ws-real", "packages", "pkg-a")
	if !exists(filepath.Join(rootWT, "pubspec_overrides.yaml")) {
		t.Fatal("fixture: the root worktree must override pkg_a with the package worktree")
	}

	// In the workspace the override wins: the root sees the worktree's main
	// version, which has no aOnlyInGit, so analysis of the root fails.
	runE2E(t, t.TempDir(), env, "pubget", "ws-real").requireCode(t, 0)
	analyze := exec.Command(dart, "analyze")
	analyze.Dir = rootWT
	analyze.Env = env
	if out, err := analyze.CombinedOutput(); err == nil {
		t.Fatalf("control: analyzing the root worktree with the override must fail (aOnlyInGit does not exist in the package worktree):\n%s", out)
	}

	before := map[string]map[string]string{rootWT: treeFingerprint(t, rootWT), pkgWT: treeFingerprint(t, pkgWT)}
	tmp := t.TempDir()
	res := runE2E(t, t.TempDir(), append(env, "TMPDIR="+tmp), "verify-remote", "ws-real", "--analyze", "--json")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	if doc["ok"] != true {
		t.Fatalf("verify-remote must resolve pkg_a from the git ref `ci`, not from the package worktree: %s", res.stdout)
	}
	if step := stepByName(t, doc, "analyze"); step["status"] != "passed" {
		t.Errorf("analyze step = %v, want passed (aOnlyInGit exists only on the git ref)", step)
	}
	requireEmptyDir(t, tmp)
	for path, fp := range before {
		requireSameTree(t, path, fp, treeFingerprint(t, path))
	}
}

// A committed pubspec.lock that was deleted locally is still part of a fresh CI
// checkout: the temporary copy gets the committed one, and the real worktree is
// left exactly as it was (the lockfile stays deleted).
func TestVerifyRemoteRestoresACommittedLockfileDeletedLocally(t *testing.T) {
	ws := verifyWorkspace(t, "ws-verify-lock", nil, "")
	lock := filepath.Join(ws.rootWT, "pubspec.lock")
	writeFile(t, lock, "# committed lock\n")
	runGit(t, ws.rootWT, "add", "pubspec.lock")
	runGit(t, ws.rootWT, "commit", "-m", "add lockfile")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	before := snapshotWorkspace(t, ws)
	statusBefore := runGit(t, ws.rootWT, "status", "--porcelain")

	seen := filepath.Join(t.TempDir(), "lock-seen.txt")
	tc := newVerifyToolchain(t, fmt.Sprintf("[ -e pubspec.lock ] && cat pubspec.lock > %q; true", seen))
	res := runE2E(t, t.TempDir(), tc.env(ws.home, t.TempDir()), "verify-remote", ws.name, "--json")
	res.requireCode(t, 0)

	got, err := os.ReadFile(seen)
	if err != nil || strings.TrimSpace(string(got)) != "# committed lock" {
		t.Errorf("pub get must see the committed pubspec.lock in the copy: %q, %v", got, err)
	}
	if exists(lock) {
		t.Error("the real worktree must not get the lockfile back")
	}
	for path, fp := range before {
		requireSameTree(t, path, fp, treeFingerprint(t, path))
	}
	if after := runGit(t, ws.rootWT, "status", "--porcelain"); after != statusBefore {
		t.Errorf("git status --porcelain changed:\nbefore:\n%s\nafter:\n%s", statusBefore, after)
	}
}
