//go:build !windows

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// accStaRepo is one repository of ready_to_push with the remote-state fields.
type accStaRepo struct {
	Repo               string `json:"repo"`
	OnOrigin           any    `json:"on_origin"`
	OnOriginLocal      any    `json:"on_origin_local"`
	RefsFetchedAt      string `json:"refs_fetched_at"`
	NewBranch          bool   `json:"new_branch"`
	RemoteChecked      bool   `json:"remote_checked"`
	RemoteSource       string `json:"remote_source"`
	LocalRefsFetchedAt string `json:"local_refs_fetched_at"`
	RemoteError        *struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
	} `json:"remote_error"`
}

type accStaReady struct {
	Repos              []accStaRepo `json:"repos"`
	MissingOnOrigin    []string     `json:"missing_on_origin"`
	RemoteChecked      bool         `json:"remote_checked"`
	RemoteSource       string       `json:"remote_source"`
	LocalRefsFetchedAt string       `json:"local_refs_fetched_at"`
}

func accStaDecode(t *testing.T, raw string) accStaReady {
	t.Helper()
	var doc struct {
		Ready *accStaReady `json:"ready_to_push"`
	}
	decodeJSONInto(t, raw, &doc)
	if doc.Ready == nil {
		t.Fatalf("no ready_to_push block:\n%s", raw)
	}
	return *doc.Ready
}

func (r accStaReady) repo(t *testing.T, name string) accStaRepo {
	t.Helper()
	for _, x := range r.Repos {
		if x.Repo == name {
			return x
		}
	}
	t.Fatalf("ready_to_push has no repo %q: %+v", name, r.Repos)
	return accStaRepo{}
}

// STA-09: with an origin that cannot be queried, status degrades: it says the
// origin was not checked and why, never "branch not on origin", and exits 0.
func TestACC_STA09_StatusWithAnUnreachableOriginSaysOriginWasNotChecked(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	accPshCommit(t, s.wt["pkg-a"], "own.txt")
	// A closed port: connection refused, offline-fast and deterministic.
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", "http://127.0.0.1:1/x.git")

	res := s.run(t, "status", s.name, "--json", "--remote")
	res.requireCode(t, 0)
	ready := accStaDecode(t, res.stdout)
	bad := ready.repo(t, "pkg-a")
	if bad.OnOrigin != nil || bad.RemoteChecked || bad.RemoteError == nil || bad.NewBranch {
		t.Fatalf("pkg-a: on_origin=%v remote_checked=%v new_branch=%v remote_error=%+v, want null/false/false/set", bad.OnOrigin, bad.RemoteChecked, bad.NewBranch, bad.RemoteError)
	}
	if bad.RemoteError.Kind != "network" || bad.RemoteError.Message == "" {
		t.Errorf("remote_error = %+v, want kind network with a message", bad.RemoteError)
	}
	for _, name := range ready.MissingOnOrigin {
		if name == "pkg-a" {
			t.Errorf("an unchecked repository must not be listed in missing_on_origin: %v", ready.MissingOnOrigin)
		}
	}
	if ready.RemoteChecked {
		t.Errorf("remote_checked must be false when a repository could not be checked")
	}
	if ready.RemoteSource != "mixed" {
		t.Errorf("remote_source = %q, want mixed (other repositories answered from origin)", ready.RemoteSource)
	}
	for _, other := range []string{"root-app"} {
		if r := ready.repo(t, other); r.OnOrigin != true || !r.RemoteChecked || r.RemoteSource != "origin" {
			t.Errorf("%s still answers from origin: %+v", other, r)
		}
	}

	text := s.run(t, "status", s.name, "--remote")
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "origin not checked: pkg-a (network: origin is unreachable)") {
		t.Errorf("text must say origin was not checked and why:\n%s", text.stdout)
	}
	if strings.Contains(text.stdout, "branch not on origin") {
		t.Errorf("text must never report 'branch not on origin' for an unchecked origin:\n%s", text.stdout)
	}

	// MCP: the same degradation, not an error.
	via := toolJSON(t, s.root, s.env, "workspace_status", map[string]any{"name": s.name, "remote": true})
	raw, _ := json.Marshal(via)
	mcp := accStaDecode(t, string(raw))
	if r := mcp.repo(t, "pkg-a"); r.OnOrigin != nil || r.RemoteError == nil || r.RemoteChecked {
		t.Errorf("workspace_status remote=true must degrade the same way: %+v", r)
	}
}

// A path that is not a repository (credentials-free failure git does not
// classify as network) is still a typed, non-fatal remote_error.
func TestACC_STA09_AnOriginThatIsNotARepositoryIsTypedAndNeverFatal(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", filepath.Join(s.home, "gone.git"))

	res := s.run(t, "status", s.name, "--json", "--remote")
	res.requireCode(t, 0)
	bad := accStaDecode(t, res.stdout).repo(t, "pkg-a")
	if bad.OnOrigin != nil || bad.RemoteChecked || bad.RemoteError == nil || bad.RemoteError.Kind == "" || bad.RemoteError.Message == "" {
		t.Errorf("pkg-a must carry a typed remote_error: %+v", bad)
	}
}

// Without --remote the answer comes from local refs: existing values stay, and
// the output says so with the fetch time.
func TestACC_STA09_LocalRefsModeSaysItMayBeStale(t *testing.T) {
	s := newLinkScenario(t)
	s.pushAll(t)
	accPshCommit(t, s.wt["pkg-a"], "own.txt")

	res := s.run(t, "status", s.name, "--json")
	res.requireCode(t, 0)
	ready := accStaDecode(t, res.stdout)
	if ready.RemoteSource != "local_refs" || ready.RemoteChecked {
		t.Errorf("remote_source=%q remote_checked=%v, want local_refs/false", ready.RemoteSource, ready.RemoteChecked)
	}
	r := ready.repo(t, "pkg-a")
	// J3: origin was not checked, so on_origin is null and the local answer
	// is on_origin_local.
	if r.OnOrigin != nil || r.OnOriginLocal != true || r.RemoteSource != "local_refs" || r.RemoteError != nil {
		t.Errorf("local-refs mode: want on_origin null and on_origin_local true: %+v", r)
	}

	// Pin the fetch time: FETCH_HEAD mtime.
	fetchHead := filepath.Join(strings.TrimSpace(runGit(t, s.wt["pkg-a"], "rev-parse", "--path-format=absolute", "--git-common-dir")), "FETCH_HEAD")
	if err := os.WriteFile(fetchHead, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(fetchHead, when, when); err != nil {
		t.Fatal(err)
	}
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "based on local refs from") || !strings.Contains(text.stdout, "may be stale") {
		t.Errorf("text must say the answer is based on local refs:\n%s", text.stdout)
	}
	again := accStaDecode(t, s.run(t, "status", s.name, "--json").stdout)
	if got := again.repo(t, "pkg-a").LocalRefsFetchedAt; got != "2026-01-02T03:04:05Z" {
		t.Errorf("local_refs_fetched_at = %q, want the FETCH_HEAD mtime 2026-01-02T03:04:05Z", got)
	}
}

// J3 (STA-06): a branch the local refs do not show on origin is "not seen on
// origin (local refs from <time>, may be stale)", never "branch not on
// origin"; JSON on_origin is null with on_origin_local false and
// refs_fetched_at. When origin really answered, the wording and values stay.
func TestACC_STA06_NotSeenOnOriginWhenOriginWasNotChecked(t *testing.T) {
	s := newLinkScenario(t)
	accPshCommit(t, s.wt["pkg-a"], "own.txt")
	fetchHead := filepath.Join(strings.TrimSpace(runGit(t, s.wt["pkg-a"], "rev-parse", "--path-format=absolute", "--git-common-dir")), "FETCH_HEAD")
	if err := os.WriteFile(fetchHead, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(fetchHead, when, when); err != nil {
		t.Fatal(err)
	}

	res := s.run(t, "status", s.name, "--json")
	res.requireCode(t, 0)
	r := accStaDecode(t, res.stdout).repo(t, "pkg-a")
	if r.OnOrigin != nil || r.OnOriginLocal != false || r.RemoteChecked || r.RefsFetchedAt != "2026-01-02T03:04:05Z" {
		t.Fatalf("pkg-a: want on_origin null, on_origin_local false, refs_fetched_at set: %+v", r)
	}

	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if strings.Contains(text.stdout, "branch not on origin") {
		t.Errorf("unchecked origin must never say 'branch not on origin':\n%s", text.stdout)
	}
	if !strings.Contains(text.stdout, "not seen on origin: pkg-a") || !strings.Contains(text.stdout, "(local refs from 2026-01-02T03:04:05Z, may be stale)") {
		t.Errorf("text must say 'not seen on origin (local refs from <time>, may be stale)':\n%s", text.stdout)
	}

	checked := s.run(t, "status", s.name, "--json", "--remote")
	checked.requireCode(t, 0)
	c := accStaDecode(t, checked.stdout).repo(t, "pkg-a")
	if c.OnOrigin != false || !c.RemoteChecked || c.OnOriginLocal != nil {
		t.Errorf("checked origin keeps on_origin false: %+v", c)
	}
	if out := s.run(t, "status", s.name, "--remote").stdout; !strings.Contains(out, "branch not on origin: pkg-a") {
		t.Errorf("checked origin keeps the current wording:\n%s", out)
	}
}
