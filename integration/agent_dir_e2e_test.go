//go:build !windows

// Not built on Windows: uses sh fake toolchain scripts.

package integration_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// The agent opens from the container folder when the workspace has packages
// (it holds the root and the package worktrees) and from the root worktree
// when it is root-only.
func TestCreateJSONReportsContainerAndAgentDir(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	container := filepath.Join(ps.home, "Documents", "worktrees", "with-pkgs")

	res := ps.create(t, env, "with-pkgs", "--package", "core-pkg", "--package-base", "core-pkg=main", "--base-branch", "main")
	res.requireCode(t, 0)
	doc := decodeObject(t, res.stdout)
	if doc["container_path"] != container {
		t.Errorf("container_path = %v, want %s", doc["container_path"], container)
	}
	if doc["agent_dir"] != container {
		t.Errorf("agent_dir = %v, want the container %s (workspace with packages)", doc["agent_dir"], container)
	}
	if reason, _ := doc["agent_dir_reason"].(string); reason == "" {
		t.Errorf("agent_dir_reason must explain the choice: %v", doc)
	}
	if doc["next_step"] != "cd "+filepath.Join(container, "root", "root-app") {
		t.Errorf("next_step must stay unchanged, got %v", doc["next_step"])
	}
	if !exists(filepath.Join(container, "root", "root-app")) || !exists(filepath.Join(container, "packages", "core-pkg")) || !exists(filepath.Join(container, "with-pkgs.code-workspace")) {
		t.Error("layout assumed by agent_dir changed: container must hold root/, packages/ and the .code-workspace file")
	}

	rootOnly := ps.create(t, env, "root-only", "--base-branch", "main")
	rootOnly.requireCode(t, 0)
	doc = decodeObject(t, rootOnly.stdout)
	rootWT := filepath.Join(ps.home, "Documents", "worktrees", "root-only", "root", "root-app")
	if doc["agent_dir"] != rootWT {
		t.Errorf("agent_dir = %v, want the root worktree %s (root-only workspace)", doc["agent_dir"], rootWT)
	}
	if doc["container_path"] != filepath.Join(ps.home, "Documents", "worktrees", "root-only") {
		t.Errorf("container_path = %v", doc["container_path"])
	}
}

func TestCreateHumanOutputTellsWhereToOpenTheAgent(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	container := filepath.Join(ps.home, "Documents", "worktrees", "human-out")

	res := runE2E(t, ps.root, env, "create", "human-out", "--scope", ps.scope, "--root-repo", "root-app",
		"--package", "core-pkg", "--package-base", "core-pkg=main", "--base-branch", "main", "--yes", "--non-interactive")
	res.requireCode(t, 0)
	out := res.stdout
	if !strings.Contains(out, "Open your agent from") || !strings.Contains(out, container) {
		t.Errorf("human output must say where to open the agent (%s):\n%s", container, out)
	}
	if !strings.Contains(out, "Location") {
		t.Errorf("human output must show the workspace location:\n%s", out)
	}
	for _, kept := range []string{"Name", "Branch", "Path", "Packages", "Workspace", "Next"} {
		if !strings.Contains(out, kept) {
			t.Errorf("existing line %q disappeared:\n%s", kept, out)
		}
	}
}

func TestMCPCreateWorkspaceReportsAgentDir(t *testing.T) {
	ws := planFixture(t)
	env := testEnv(ws.home)
	container := filepath.Join(ws.home, "Documents", "worktrees", "mcp-agent")

	args := planArgs(ws, "mcp-agent")
	plan := toolJSON(t, ws.rootRepo, env, "plan_create", args)
	if plan["agent_dir"] != container {
		t.Errorf("plan_create agent_dir = %v, want %s", plan["agent_dir"], container)
	}
	args["confirm"] = true
	created := toolJSON(t, ws.rootRepo, env, "create_workspace", args)
	result := asMap(t, created["result"])
	if result["agent_dir"] != container || result["container_path"] != container {
		t.Errorf("create_workspace result agent_dir/container_path = %v / %v, want %s", result["agent_dir"], result["container_path"], container)
	}
	if reason, _ := result["agent_dir_reason"].(string); reason == "" {
		t.Errorf("agent_dir_reason missing: %v", result)
	}
	if next, _ := result["next_step"].(string); next != "cd "+filepath.Join(container, "root", "root-app") {
		t.Errorf("next_step must stay unchanged, got %q", next)
	}

	rootOnly := planArgs(ws, "mcp-root-only")
	delete(rootOnly, "packages")
	delete(rootOnly, "package_base")
	rootOnly["confirm"] = true
	res := asMap(t, toolJSON(t, ws.rootRepo, env, "create_workspace", rootOnly)["result"])
	want := filepath.Join(ws.home, "Documents", "worktrees", "mcp-root-only", "root", "root-app")
	if res["agent_dir"] != want {
		t.Errorf("root-only agent_dir = %v, want %s", res["agent_dir"], want)
	}
}

// add-repo turns a root-only workspace into one with packages, so the agent
// must now open from the container.
func TestAddRepoReportsAgentDir(t *testing.T) {
	ws := createWorkspace(t, "feature-addagent", nil, "")
	initRepoWithPackageName(t, filepath.Join(ws.scope, "extra-pkg"), "extra_pkg")
	container := filepath.Join(ws.home, "Documents", "worktrees", "feature-addagent")

	add := runE2E(t, ws.rootRepo, testEnv(ws.home), "add-repo", ws.name, "--scope", ws.scope, "--repo", "extra-pkg", "--package-base", "extra-pkg=main", "--non-interactive", "--yes", "--json")
	add.requireCode(t, 0)
	doc := decodeObject(t, add.stdout)
	if doc["container_path"] != container || doc["agent_dir"] != container {
		t.Errorf("add-repo container_path/agent_dir = %v / %v, want %s", doc["container_path"], doc["agent_dir"], container)
	}
	if reason, _ := doc["agent_dir_reason"].(string); reason == "" {
		t.Errorf("agent_dir_reason missing: %v", doc)
	}
}
