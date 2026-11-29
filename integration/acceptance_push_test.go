//go:build !windows

// Not built on Windows: it reuses the link scenario, which asserts POSIX paths.

package integration_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// accPshReady is the ready_to_push block of status --json and workspace_status.
type accPshReady struct {
	Repos []struct {
		Repo            string `json:"repo"`
		Branch          string `json:"branch"`
		UnpushedCommits int    `json:"unpushed_commits"`
		OnOrigin        any    `json:"on_origin"`
		NewBranch       bool   `json:"new_branch"`
	} `json:"repos"`
	TotalUnpushed   int      `json:"total_unpushed"`
	MissingOnOrigin []string `json:"missing_on_origin"`
}

func accPshStatus(t *testing.T, s *linkScenario, extra ...string) accPshReady {
	t.Helper()
	res := s.run(t, append([]string{"status", s.name, "--json"}, extra...)...)
	res.requireCode(t, 0)
	var doc struct {
		Ready *accPshReady `json:"ready_to_push"`
	}
	decodeJSONInto(t, res.stdout, &doc)
	if doc.Ready == nil {
		t.Fatalf("status --json has no ready_to_push block:\n%s", res.stdout)
	}
	return *doc.Ready
}

func (r accPshReady) repo(t *testing.T, name string) (unpushed int, onOrigin any, newBranch bool) {
	t.Helper()
	for _, x := range r.Repos {
		if x.Repo == name {
			return x.UnpushedCommits, x.OnOrigin, x.NewBranch
		}
	}
	t.Fatalf("ready_to_push has no repo %q: %+v", name, r.Repos)
	return 0, nil, false
}

func accPshCommit(t *testing.T, dir, file string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, file), file+"\n")
	runGit(t, dir, "add", file)
	runGit(t, dir, "commit", "-m", "add "+file)
}

// ------------------------------------------------------------------ STA-06

// STA-06 (decision D7): status reports what is ready to push from local refs
// only (fetch-free); --remote / MCP remote=true asks origin with ls-remote.
func TestACC_STA06_StatusReportsUnpushedCommitsAndBranchesMissingOnOrigin(t *testing.T) {
	s := newLinkScenario(t)

	// Nothing pushed yet: every workspace branch is missing on origin.
	ready := accPshStatus(t, s)
	if len(ready.Repos) != len(s.repos) || len(ready.MissingOnOrigin) != len(s.repos) {
		t.Fatalf("a fresh workspace has every branch missing on origin: %+v", ready)
	}
	for _, repo := range s.repos {
		unpushed, onOrigin, newBranch := ready.repo(t, repo)
		if onOrigin != false || !newBranch || unpushed != 0 {
			t.Errorf("%s: on_origin=%v new_branch=%v unpushed=%d, want false/true/0", repo, onOrigin, newBranch, unpushed)
		}
	}

	s.pushAll(t)
	accPshCommit(t, s.wt["root-app"], "a.txt")
	accPshCommit(t, s.wt["root-app"], "b.txt")
	accPshCommit(t, s.wt["pkg-a"], "c.txt")
	ready = accPshStatus(t, s)
	if ready.TotalUnpushed != 3 || len(ready.MissingOnOrigin) != 0 {
		t.Fatalf("total_unpushed=%d missing=%v, want 3 and none: %+v", ready.TotalUnpushed, ready.MissingOnOrigin, ready)
	}
	if n, onOrigin, newBranch := ready.repo(t, "root-app"); n != 2 || onOrigin != true || newBranch {
		t.Errorf("root-app: unpushed=%d on_origin=%v new_branch=%v, want 2/true/false", n, onOrigin, newBranch)
	}
	if n, _, _ := ready.repo(t, "pkg-a"); n != 1 {
		t.Errorf("pkg-a unpushed = %d, want 1", n)
	}
	for _, x := range ready.Repos {
		if x.Branch != s.branch {
			t.Errorf("%s: branch = %q, want the real branch %q", x.Repo, x.Branch, s.branch)
		}
	}

	// The human text shows a short summary.
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Ready to push") || !strings.Contains(text.stdout, "3 unpushed commit") {
		t.Errorf("status text must summarize what is ready to push:\n%s", text.stdout)
	}
}

func TestACC_STA06_StatusStaysFetchFreeAndRemoteAsksOrigin(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)

	// The branch disappears from origin behind flutree's back: the local
	// remote-tracking ref is stale, and a fetch-free status must not notice.
	runGit(t, s.origin["pkg-a"], "branch", "-D", s.branch)
	before := runGit(t, s.wt["pkg-a"], "for-each-ref", "refs/remotes/origin")
	local := accPshStatus(t, s)
	if _, onOrigin, _ := local.repo(t, "pkg-a"); onOrigin != true {
		t.Errorf("without --remote the answer comes from local refs, got on_origin=%v", onOrigin)
	}
	if after := runGit(t, s.wt["pkg-a"], "for-each-ref", "refs/remotes/origin"); after != before {
		t.Errorf("status must not fetch or touch refs:\n%s\n%s", before, after)
	}

	remote := accPshStatus(t, s, "--remote")
	if _, onOrigin, newBranch := remote.repo(t, "pkg-a"); onOrigin != false || !newBranch {
		t.Errorf("--remote asks origin: on_origin=%v new_branch=%v, want false/true", onOrigin, newBranch)
	}
	if len(remote.MissingOnOrigin) != 1 || remote.MissingOnOrigin[0] != "pkg-a" {
		t.Errorf("missing_on_origin = %v, want [pkg-a]", remote.MissingOnOrigin)
	}

	// MCP: remote=true is the same opt-in.
	via := toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name, "remote": true})
	raw, _ := json.Marshal(via["ready_to_push"])
	var mcpReady accPshReady
	decodeJSONInto(t, string(raw), &mcpReady)
	if len(mcpReady.MissingOnOrigin) != 1 || mcpReady.MissingOnOrigin[0] != "pkg-a" {
		t.Errorf("workspace_status remote=true: missing_on_origin = %v", mcpReady.MissingOnOrigin)
	}
	localMCP := toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name})
	if localMCP["ready_to_push"] == nil {
		t.Errorf("workspace_status must report ready_to_push without remote")
	}
}

func TestACC_STA06_RemoteWithAnUnreachableOriginIsATypedError(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	// Fetch-free status keeps working: it never talks to origin.
	accPshStatus(t, s)

	res := s.run(t, "status", s.name, "--json", "--remote")
	if res.code == 0 || !strings.Contains(res.stderr, "fetch failed") || !strings.Contains(res.stderr, `"category": "git"`) {
		t.Fatalf("--remote with an unreachable origin must be a typed fetch error, got code %d\n%s", res.code, res.stderr)
	}
	if category := toolErrorCategory(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name, "remote": true}); category != "git" {
		t.Errorf("workspace_status remote=true with an unreachable origin: category %s, want git", category)
	}
}
