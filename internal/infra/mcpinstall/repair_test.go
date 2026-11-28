package mcpinstall_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
)

func executableStub(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "flutree")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResolveStable_LinuxbrewShim(t *testing.T) {
	cellar := "/home/linuxbrew/.linuxbrew/Cellar/flutree/2.1.0/bin/flutree"
	shim := "/home/linuxbrew/.linuxbrew/bin/flutree"
	r := fakeResolver(cellar, map[string]string{shim: cellar}, "", "linux", "/home/me")
	got, _ := r.Resolve()
	if got.Path != shim || got.Avoided != cellar || got.Warning != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestApplyFix_BacksUpAndReportsPath(t *testing.T) {
	home := t.TempDir()
	stable := executableStub(t)
	original := `{"mcpServers":{"flutree":{"command":"/opt/homebrew/Cellar/flutree/1.0.0/bin/flutree","args":["mcp","serve"]}},"keep":1}`
	p := writeCursor(t, home, original)
	inst := cursorInstaller(home)
	opts := mcpinstall.Options{Scope: mcpinstall.ScopeUser}
	plan, _ := inst.PlanFix(opts, stable)
	if len(plan) != 1 || !strings.Contains(plan[0].Diff, "-  command: /opt/homebrew/Cellar/flutree/1.0.0/bin/flutree") || !strings.Contains(plan[0].Diff, "+  command: "+stable) {
		t.Fatalf("plan must carry the diff: %+v", plan)
	}
	res := inst.ApplyFix(opts, plan, false)
	if !strings.HasPrefix(res[0].Backup, p+mcpinstall.BackupInfix) {
		t.Fatalf("backup path not reported: %+v", res[0])
	}
	if data, _ := os.ReadFile(res[0].Backup); string(data) != original {
		t.Fatalf("backup must hold the original:\n%s", data)
	}
}

func TestApplyFix_NoBackupWhenRefused(t *testing.T) {
	cwd := t.TempDir()
	stable := executableStub(t)
	// A commented JSONC config is refused before any backup is taken.
	cur := filepath.Join(cwd, ".vscode", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cur), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cur, []byte("{\n // c\n \"servers\":{\"flutree\":{\"command\":\"/gone/flutree\"}}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Detection looks for the VS Code user-data directory under home (APPDATA
	// on Windows, which the runner sets outside the test home).
	home := t.TempDir()
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	for _, d := range []string{filepath.Join(home, ".config", "Code"), filepath.Join(home, "Library", "Application Support", "Code"), filepath.Join(home, "AppData", "Roaming", "Code")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	inst := mcpinstall.NewInstaller([]mcpinstall.Merger{mcpinstall.NewVSCodeMerger(home)}, mcpinstall.ExecResolver("/x"))
	opts := mcpinstall.Options{Scope: mcpinstall.ScopeProject, Cwd: cwd}
	plan, _ := inst.PlanFix(opts, stable)
	if len(plan) != 1 {
		t.Fatalf("expected a plan: %+v", plan)
	}
	res := inst.ApplyFix(opts, plan, false)
	if res[0].Status != mcpinstall.OutcomeError || res[0].Backup != "" {
		t.Fatalf("commented config should be refused without backup: %+v", res)
	}
	if m, _ := filepath.Glob(cur + mcpinstall.BackupInfix + "*"); len(m) != 0 {
		t.Fatalf("no backup expected, got %v", m)
	}
}
