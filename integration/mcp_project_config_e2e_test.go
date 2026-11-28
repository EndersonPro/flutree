//go:build !windows

// Not built on Windows: uses sh fake toolchain scripts.

package integration_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2EMCPSetAndGetConfigWithProject(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)

	set := toolJSON(t, ps.root, env, "set_config", map[string]any{"project": ps.root, "key": "packages", "value": "core-pkg, util-pkg"})
	if set["value"] != "core-pkg,util-pkg" || set["key"] != "packages" || set["project"] != ps.canonicalRoot(t) {
		t.Errorf("set_config with project = %v", set)
	}
	section, _ := ps.persistedProjects(t)[ps.canonicalRoot(t)].(map[string]any)
	if pkgs, _ := section["packages"].([]any); len(pkgs) != 2 {
		t.Errorf("persisted project section = %v, want packages [core-pkg util-pkg]", section)
	}

	// The CLI sees what MCP stored, and the other way round.
	cli := runE2E(t, ps.root, env, "config", "get", "--project", ps.root, "packages", "--json")
	cli.requireCode(t, 0)
	if got := decodeObject(t, cli.stdout); got["value"] != "core-pkg,util-pkg" || got["source"] != "project" {
		t.Errorf("CLI get = %v", got)
	}
	ps.set(t, "branch_template", "task/{name}")
	got := toolJSON(t, ps.root, env, "get_config", map[string]any{"project": ps.root, "key": "branch_template"})
	if got["value"] != "task/{name}" || got["source"] != "project" || got["key"] != "branch_template" {
		t.Errorf("get_config with project = %v", got)
	}

	// A key the project does not set falls back to the global layer and says so.
	fallback := toolJSON(t, ps.root, env, "get_config", map[string]any{"project": ps.root, "key": "sdk.manager"})
	if fallback["value"] != "auto" || fallback["source"] != "default" {
		t.Errorf("get_config sdk.manager with project = %v, want auto/default", fallback)
	}
}

func TestE2EMCPSetConfigWithProjectValidatesLikeTheCLI(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)

	for _, bad := range []map[string]any{
		{"key": "sdk.manager", "value": "bogus"},
		{"key": "sync.update_local_base", "value": "sometimes"},
		{"key": "branch_template", "value": "no-placeholder"},
		{"key": "packages", "value": "a,,b"},
		{"key": "base_branch", "value": "  "},
		{"key": "package_base", "value": "develop"},
		{"key": "nope", "value": "x"},
	} {
		args := map[string]any{"project": ps.root}
		for k, v := range bad {
			args[k] = v
		}
		if got := toolErrorCategory(t, ps.root, env, "set_config", args); got != "input" {
			t.Errorf("set_config %v: category = %q, want input", bad, got)
		}
		cli := runE2E(t, ps.root, env, "config", "set", "--project", ps.root, bad["key"].(string), bad["value"].(string))
		cli.requireCode(t, 2)
	}
	if got := toolErrorCategory(t, ps.root, env, "set_config", map[string]any{"project": filepath.Join(ps.scope, "missing"), "key": "base_branch", "value": "main"}); got != "input" {
		t.Errorf("missing project dir: category = %q, want input", got)
	}
	if got := toolErrorCategory(t, ps.root, env, "set_config", map[string]any{"project": "  ", "key": "base_branch", "value": "main"}); got != "input" {
		t.Errorf("blank project: category = %q, want input", got)
	}
	if projects := ps.persistedProjects(t); len(projects) != 0 {
		t.Errorf("rejected values must not create a project section: %v", projects)
	}
}

func TestE2EMCPConfigWithoutProjectIsUnchanged(t *testing.T) {
	ps := newProjectScope(t)
	env := testEnv(ps.home)
	ps.set(t, "sdk.manager", "none")

	got := toolJSON(t, ps.root, env, "get_config", map[string]any{"key": "sdk.manager"})
	if len(got) != 1 || got["sdk.manager"] != "auto" {
		t.Errorf("get_config without project = %v, want only {sdk.manager: auto} (the project section must not leak)", got)
	}
	set := toolJSON(t, ps.root, env, "set_config", map[string]any{"key": "sdk.manager", "value": "fvm"})
	if len(set) != 1 || set["sdk.manager"] != "fvm" {
		t.Errorf("set_config without project = %v, want {sdk.manager: fvm}", set)
	}
	if got := toolErrorCategory(t, ps.root, env, "set_config", map[string]any{"key": "packages", "value": "x"}); got != "input" {
		t.Errorf("project-only key without project: category = %q, want input", got)
	}
}

func TestE2EMCPUnsetAndListConfig(t *testing.T) {
	ps := newProjectScope(t, kv{"base_branch", "develop"}, kv{"package_base.core-pkg", "develop"}, kv{"branch_template", "task/{name}"})
	env := testEnv(ps.home)

	list := toolJSON(t, ps.root, env, "list_config", map[string]any{"project": ps.root})
	if list["project"] != ps.canonicalRoot(t) {
		t.Errorf("list_config project = %v", list["project"])
	}
	keys := []string{}
	for _, e := range asSlice(t, list["settings"]) {
		entry := asMap(t, e)
		keys = append(keys, entry["key"].(string)+"="+entry["value"].(string)+"/"+entry["source"].(string))
	}
	if strings.Join(keys, " ") != "base_branch=develop/project branch_template=task/{name}/project package_base.core-pkg=develop/project" {
		t.Errorf("list_config project settings = %v", keys)
	}

	global := toolJSON(t, ps.root, env, "list_config", map[string]any{})
	if roots := asSlice(t, global["projects"]); len(roots) != 1 || roots[0] != ps.canonicalRoot(t) {
		t.Errorf("list_config projects = %v", global["projects"])
	}
	if len(asSlice(t, global["settings"])) < 5 {
		t.Errorf("list_config without project must list the global settings: %v", global["settings"])
	}

	un := toolJSON(t, ps.root, env, "unset_config", map[string]any{"project": ps.root, "key": "branch_template"})
	if un["key"] != "branch_template" || un["project"] != ps.canonicalRoot(t) {
		t.Errorf("unset_config = %v", un)
	}
	cli := runE2E(t, ps.root, env, "config", "list", "--project", ps.root, "--json")
	cli.requireCode(t, 0)
	if strings.Contains(cli.stdout, "branch_template") {
		t.Errorf("branch_template still set after unset_config: %s", cli.stdout)
	}
	// Removing something that is not set succeeds; an unknown key is an input error.
	toolJSON(t, ps.root, env, "unset_config", map[string]any{"project": ps.root, "key": "branch_template"})
	if got := toolErrorCategory(t, ps.root, env, "unset_config", map[string]any{"project": ps.root, "key": "bogus"}); got != "input" {
		t.Errorf("unset_config bogus key: category = %q, want input", got)
	}
	if got := toolErrorCategory(t, ps.root, env, "unset_config", map[string]any{"key": "base_branch"}); got != "input" {
		t.Errorf("unset_config without project: category = %q, want input", got)
	}

	// Without key the whole section goes away.
	toolJSON(t, ps.root, env, "unset_config", map[string]any{"project": ps.root})
	if projects := ps.persistedProjects(t); len(projects) != 0 {
		t.Errorf("section must be removed, projects = %v", projects)
	}
	var empty struct {
		Settings []any `json:"settings"`
	}
	raw, _ := json.Marshal(toolJSON(t, ps.root, env, "list_config", map[string]any{"project": ps.root}))
	_ = json.Unmarshal(raw, &empty)
	if len(empty.Settings) != 0 {
		t.Errorf("list_config after removing the section = %s", raw)
	}
}
