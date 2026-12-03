//go:build !windows

package integration_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGapsL1OnlyLocalRefPathsCanBlockCreate(t *testing.T) {
	bin := buildCLI(t)
	home, scope, app := gapsCaseRepo(t, false, true)
	env := testEnv(home)
	runGit(t, app, "update-ref", "refs/remotes/origin/Feature/OLD-1/x", "HEAD")
	const branch = "feature/NEW-1/z"
	args := []string{"create", "l1", "--scope", scope, "--root-repo", "app", "--no-package", "--branch", branch, "--dry-run"}
	for _, jsonMode := range []bool{false, true} {
		flags := args
		if jsonMode {
			flags = append(flags, "--json")
		}
		res := runCLI(t, bin, scope, env, "", flags...)
		if out := res.stdout + res.stderr; res.code != 0 || !strings.Contains(out, branch) || strings.Contains(out, "collides by case") {
			t.Errorf("json=%v: exit %d, want a plan for %s:\n%s", jsonMode, res.code, branch, out)
		}
	}
	plan := toolJSON(t, app, env, "plan_create", map[string]any{
		"name": "l1", "scope": scope, "root_repo": "app", "base_branch": "develop", "branch": branch,
	})
	if got := asMap(t, plan["root"])["branch"]; got != branch {
		t.Errorf("MCP planned branch = %v, want %s", got, branch)
	}
	if ref := runGit(t, app, "for-each-ref", "refs/heads/"+branch); ref != "" {
		t.Errorf("dry-run created a branch: %s", ref)
	}
	if _, err := os.Stat(filepath.Join(home, "Documents", "worktrees", "l1")); !os.IsNotExist(err) {
		t.Errorf("dry-run created a workspace or stat failed: %v", err)
	}
}

func TestGapsL1CollisionReportIsBoundedWithManyMixedCaseRefs(t *testing.T) {
	bin := buildCLI(t)
	home, scope, app := gapsCaseRepo(t, false, true)
	env := testEnv(home)
	const refPairs = 250
	sha := strings.TrimSpace(runGit(t, app, "rev-parse", "HEAD"))
	var refs strings.Builder
	for i := range refPairs {
		fmt.Fprintf(&refs, "create refs/heads/feature/abc-1/entry-%03d %s\n", i, sha)
		fmt.Fprintf(&refs, "create refs/remotes/origin/Feature/ABC-1/LEGACY-%03d %s\n", i, sha)
	}
	update := exec.Command("git", "update-ref", "--stdin")
	update.Dir = app
	update.Stdin = strings.NewReader(refs.String())
	if output, err := update.CombinedOutput(); err != nil {
		t.Fatalf("create fixture refs: %v\n%s", err, output)
	}
	runGit(t, app, "pack-refs", "--all")
	const branch = "feature/ABC-1/new"
	const suggestion = "feature/abc-1/new"
	const maxOutput = 4096
	start := time.Now()
	res := runCLI(t, bin, scope, env, "", "create", "l1", "--scope", scope, "--root-repo", "app", "--no-package", "--branch", branch, "--dry-run")
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("plan took %v for %d fixture refs", elapsed, 2*refPairs)
	}
	out := res.stdout + res.stderr
	if res.code != 2 || len(out) > maxOutput || !strings.Contains(out, "--branch "+suggestion) ||
		strings.Contains(out, "origin/Feature") || !strings.Contains(out, "and 246 more") ||
		strings.Count(out, "feature/abc-1/entry-") != 5 {
		t.Errorf("CLI collision: exit %d, %d bytes; expected a capped, local-only refusal and hint:\n%.1024s", res.code, len(out), out)
	}

	rpc := callMCPTool(t, app, env, "plan_create", map[string]any{
		"name": "l1", "scope": scope, "root_repo": "app", "base_branch": "develop", "branch": branch,
	})
	var payload struct {
		Category string `json:"category"`
		Hint     string `json:"hint"`
		Details  struct {
			SuggestedBranch string `json:"suggested_branch"`
			OmittedRefs     int    `json:"omitted_refs"`
			Collisions      []struct {
				Refs []string `json:"refs"`
			} `json:"collisions"`
		} `json:"details"`
	}
	body := rpc.text(t)
	if !rpc.IsError || len(body) > maxOutput || strings.Contains(body, "origin/Feature") ||
		json.Unmarshal([]byte(body), &payload) != nil || payload.Category != "input" ||
		payload.Details.SuggestedBranch != suggestion || !strings.Contains(payload.Hint, suggestion) ||
		payload.Details.OmittedRefs != refPairs+1-5 || len(payload.Details.Collisions) != 1 ||
		len(payload.Details.Collisions[0].Refs) != 5 {
		t.Errorf("MCP collision: %d bytes; expected capped local details and hint:\n%.1024s", len(body), body)
	}
}
