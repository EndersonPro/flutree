package mcpinstall_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
)

func cursorInstaller(home string) *mcpinstall.Installer {
	return mcpinstall.NewInstaller([]mcpinstall.Merger{mcpinstall.NewCursorMerger(home)}, mcpinstall.ExecResolver("/x"))
}

func writeCursor(t *testing.T, home, body string) string {
	t.Helper()
	p := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiagnose_FlagsVersionedCommand(t *testing.T) {
	home := t.TempDir()
	writeCursor(t, home, `{"mcpServers":{"flutree":{"command":"/opt/homebrew/Cellar/flutree/1.0.0/bin/flutree","args":["mcp","serve"]}}}`)
	checks, err := cursorInstaller(home).Diagnose(mcpinstall.Options{Scope: mcpinstall.ScopeUser})
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 || !checks[0].Versioned {
		t.Fatalf("expected Versioned, got %+v", checks)
	}
}

func TestPlanAndApplyFix(t *testing.T) {
	home := t.TempDir()
	stable := filepath.Join(t.TempDir(), "flutree")
	if err := os.WriteFile(stable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := writeCursor(t, home, `{"mcpServers":{"other":{"command":"o"},"flutree":{"command":"/opt/homebrew/Cellar/flutree/1.0.0/bin/flutree","args":["mcp","serve"]}}}`)
	inst := cursorInstaller(home)
	opts := mcpinstall.Options{Scope: mcpinstall.ScopeUser}
	plan, err := inst.PlanFix(opts, stable)
	if err != nil || len(plan) != 1 || plan[0].Reason != mcpinstall.FixVersioned {
		t.Fatalf("plan = %+v, err %v", plan, err)
	}
	res := inst.ApplyFix(opts, plan, false)
	if res[0].Status != mcpinstall.OutcomeConfigured {
		t.Fatalf("apply = %+v", res)
	}
	data, _ := os.ReadFile(p)
	// The path appears JSON-escaped in the file (backslashes on Windows).
	escaped, _ := json.Marshal(stable)
	if !strings.Contains(string(data), strings.Trim(string(escaped), `"`)) || !strings.Contains(string(data), `"other"`) {
		t.Fatalf("unexpected config:\n%s", data)
	}
	if again, _ := inst.PlanFix(opts, stable); len(again) != 0 {
		t.Fatalf("second plan should be empty: %+v", again)
	}
}

func TestPlanFix_SkipsWhenStableUnusable(t *testing.T) {
	home := t.TempDir()
	writeCursor(t, home, `{"mcpServers":{"flutree":{"command":"/gone/flutree","args":["mcp","serve"]}}}`)
	plan, _ := cursorInstaller(home).PlanFix(mcpinstall.Options{Scope: mcpinstall.ScopeUser}, "/also/gone/flutree")
	if len(plan) != 0 {
		t.Fatalf("a broken entry must not be repointed to a non-existent path: %+v", plan)
	}
}
