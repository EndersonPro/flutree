package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// fakeProjectConfigRunner adds the per-project operations to fakeConfigRunner.
type fakeProjectConfigRunner struct {
	fakeConfigRunner
	getValue  string
	getSource domain.ConfigSource
	setValue  string
	err       error
	entries   []domain.ConfigEntry
	roots     []string

	calls []string
}

func (f *fakeProjectConfigRunner) GetProject(key, root string) (string, domain.ConfigSource, error) {
	f.calls = append(f.calls, "get:"+root+":"+key)
	return f.getValue, f.getSource, f.err
}

func (f *fakeProjectConfigRunner) SetProject(root, key, value string) (string, error) {
	f.calls = append(f.calls, "set:"+root+":"+key+"="+value)
	return f.setValue, f.err
}

func (f *fakeProjectConfigRunner) UnsetProject(root, key string) error {
	f.calls = append(f.calls, "unset:"+root+":"+key)
	return f.err
}

func (f *fakeProjectConfigRunner) ProjectSettings(root string) ([]domain.ConfigEntry, error) {
	f.calls = append(f.calls, "list:"+root)
	return f.entries, f.err
}

func (f *fakeProjectConfigRunner) ProjectRoots() ([]string, error) { return f.roots, f.err }

func (f *fakeProjectConfigRunner) GlobalSettings() ([]domain.ConfigEntry, error) {
	return f.entries, f.err
}

func callTool(t *testing.T, h toolHandler, args map[string]any) (map[string]any, bool) {
	t.Helper()
	res, err := h(context.Background(), makeRequest(args))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var out map[string]any
	if jsonErr := json.Unmarshal([]byte(extractTextContent(t, res.Content)), &out); jsonErr != nil {
		t.Fatalf("result not a JSON object: %v", jsonErr)
	}
	return out, res.IsError
}

func TestGetConfigWithProjectReturnsValueAndSource(t *testing.T) {
	f := &fakeProjectConfigRunner{getValue: "task/{name}", getSource: domain.ConfigSourceProject}
	out, isErr := callTool(t, makeGetConfigHandler(MCPServices{Config: f}), map[string]any{"project": codeApp, "key": "branch_template"})
	if isErr || out["value"] != "task/{name}" || out["source"] != "project" || out["key"] != "branch_template" || out["project"] != codeApp {
		t.Errorf("get_config with project = %v (error=%v)", out, isErr)
	}
	if len(f.calls) != 1 || f.calls[0] != "get:"+codeApp+":branch_template" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestSetConfigWithProjectStoresThroughTheProjectService(t *testing.T) {
	f := &fakeProjectConfigRunner{setValue: "core,ui"}
	out, isErr := callTool(t, makeSetConfigHandler(MCPServices{Config: f}), map[string]any{"project": codeApp, "key": "packages", "value": "core, ui"})
	if isErr || out["value"] != "core,ui" || out["key"] != "packages" || out["project"] != codeApp {
		t.Errorf("set_config with project = %v (error=%v)", out, isErr)
	}
	if len(f.calls) != 1 || f.calls[0] != "set:"+codeApp+":packages=core, ui" {
		t.Errorf("calls = %v", f.calls)
	}
	if f.fakeConfigRunner.setVal != "" {
		t.Error("the global Set must not be used when project is given")
	}
}

func TestConfigWithProjectPropagatesValidationErrors(t *testing.T) {
	f := &fakeProjectConfigRunner{err: domain.NewError(domain.CategoryInput, 2, "Invalid value for sdk.manager.", "use auto|fvm|puro|none", nil)}
	for name, h := range map[string]toolHandler{
		"set_config":   makeSetConfigHandler(MCPServices{Config: f}),
		"get_config":   makeGetConfigHandler(MCPServices{Config: f}),
		"unset_config": makeUnsetConfigHandler(MCPServices{Config: f}),
	} {
		out, isErr := callTool(t, h, map[string]any{"project": codeApp, "key": "sdk.manager", "value": "bogus"})
		if !isErr || out["category"] != "input" {
			t.Errorf("%s: want input error, got %v (error=%v)", name, out, isErr)
		}
	}
}

func TestConfigWithBlankProjectIsAnInputError(t *testing.T) {
	f := &fakeProjectConfigRunner{}
	for name, h := range map[string]toolHandler{
		"set_config": makeSetConfigHandler(MCPServices{Config: f}),
		"get_config": makeGetConfigHandler(MCPServices{Config: f}),
	} {
		out, isErr := callTool(t, h, map[string]any{"project": "  ", "key": "base_branch", "value": "main"})
		if !isErr || out["category"] != "input" {
			t.Errorf("%s: want input error for a blank project, got %v", name, out)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("nothing may be called with a blank project: %v", f.calls)
	}
}

func TestConfigWithoutProjectKeepsUsingTheGlobalConfig(t *testing.T) {
	f := &fakeProjectConfigRunner{fakeConfigRunner: fakeConfigRunner{getVal: "/ws", setVal: "/new"}}
	got, _ := callTool(t, makeGetConfigHandler(MCPServices{Config: f}), map[string]any{"key": "scope.root"})
	if len(got) != 1 || got["scope.root"] != "/ws" {
		t.Errorf("get_config = %v, want only {scope.root: /ws}", got)
	}
	set, _ := callTool(t, makeSetConfigHandler(MCPServices{Config: f}), map[string]any{"key": "scope.root", "value": "/new"})
	if len(set) != 1 || set["scope.root"] != "/new" {
		t.Errorf("set_config = %v, want only {scope.root: /new}", set)
	}
	if len(f.calls) != 0 {
		t.Errorf("the project service must not be touched: %v", f.calls)
	}
}

func TestConfigWithProjectNeedsAProjectCapableService(t *testing.T) {
	out, isErr := callTool(t, makeSetConfigHandler(MCPServices{Config: &fakeConfigRunner{}}), map[string]any{"project": codeApp, "key": "base_branch", "value": "main"})
	if !isErr || out["category"] == "" {
		t.Errorf("want a structured error, got %v", out)
	}
}

func TestUnsetConfigRequiresProjectAndAllowsWholeSection(t *testing.T) {
	f := &fakeProjectConfigRunner{}
	h := makeUnsetConfigHandler(MCPServices{Config: f})
	if out, isErr := callTool(t, h, map[string]any{"key": "base_branch"}); !isErr || out["category"] != "input" {
		t.Errorf("unset without project must be an input error: %v", out)
	}
	out, isErr := callTool(t, h, map[string]any{"project": codeApp})
	if isErr || out["project"] != codeApp || out["key"] != "" {
		t.Errorf("unset whole section = %v", out)
	}
	if len(f.calls) != 1 || f.calls[0] != "unset:"+codeApp+":" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestListConfigProjectAndGlobal(t *testing.T) {
	f := &fakeProjectConfigRunner{
		entries: []domain.ConfigEntry{{Key: "base_branch", Value: "develop", Source: domain.ConfigSourceProject}},
		roots:   []string{codeApp},
	}
	h := makeListConfigHandler(MCPServices{Config: f})
	out, isErr := callTool(t, h, map[string]any{"project": codeApp})
	settings, _ := out["settings"].([]any)
	if isErr || out["project"] != codeApp || len(settings) != 1 {
		t.Errorf("list project = %v", out)
	}
	out, _ = callTool(t, h, map[string]any{})
	if roots, _ := out["projects"].([]any); len(roots) != 1 || out["settings"] == nil {
		t.Errorf("list global = %v", out)
	}
}

// codeApp is an absolute project path for the current OS: the tools normalize
// project paths with filepath.Abs, which adds the drive letter on Windows.
var codeApp = func() string {
	abs, err := filepath.Abs(filepath.FromSlash("/code/app"))
	if err != nil {
		panic(err)
	}
	return abs
}()
