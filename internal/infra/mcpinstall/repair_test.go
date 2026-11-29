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
	home, cwd := t.TempDir(), t.TempDir()
	stable := executableStub(t)
	// An inline-table entry with a comment cannot be edited in place and a
	// rewrite would drop the comment: refused before any backup survives.
	cfg := filepath.Join(cwd, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "# mine\n[mcp_servers]\nflutree = { command = \"/gone/flutree\", args = [\"mcp\", \"serve\"] }\n"
	if err := os.WriteFile(cfg, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	inst := mcpinstall.NewInstaller([]mcpinstall.Merger{mcpinstall.NewCodexMerger(home)}, mcpinstall.ExecResolver("/x"))
	opts := mcpinstall.Options{Scope: mcpinstall.ScopeProject, Cwd: cwd}
	plan, _ := inst.PlanFix(opts, stable)
	if len(plan) != 1 {
		t.Fatalf("expected a plan: %+v", plan)
	}
	res := inst.ApplyFix(opts, plan, false)
	if res[0].Status != mcpinstall.OutcomeError || res[0].Backup != "" {
		t.Fatalf("a config that cannot be edited in place should be refused without backup: %+v", res)
	}
	if got, _ := os.ReadFile(cfg); string(got) != original {
		t.Fatalf("refused config must be untouched:\n%s", got)
	}
	if m, _ := filepath.Glob(cfg + mcpinstall.BackupInfix + "*"); len(m) != 0 {
		t.Fatalf("no backup expected, got %v", m)
	}
}
