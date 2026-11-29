//go:build !windows

// Not built on Windows: uses the POSIX link-remote fixtures, symlinks and sh scripts.

package integration_test

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// Acceptance catalog (odd/tasks/acceptance-catalog.catalog.md), sections 10-19:
// link-remote, unlink-remote, complete, doctor, prune and MCP parity. Test names
// carry the catalog ID. Scratch, HOME and PUB_CACHE live in t.TempDir() and git
// never prompts.

// accLifeHarden gives a scenario an isolated pub cache and forbids git prompts.
func accLifeHarden(t *testing.T, env []string) []string {
	t.Helper()
	return append(env, "GIT_TERMINAL_PROMPT=0", "PUB_CACHE="+t.TempDir())
}

func newAccLinkScenario(t *testing.T) *linkScenario {
	t.Helper()
	s := newLinkScenario(t)
	s.env = accLifeHarden(t, s.env)
	return s
}

// accLifeSnapshot reads every file of every worktree of the scenario (the .git
// entries excluded) plus every HEAD, so a test can prove that nothing was written.
func accLifeSnapshot(t *testing.T, s *linkScenario) map[string]string {
	t.Helper()
	out := map[string]string{}
	for repo, dir := range s.wt {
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
			rel, _ := filepath.Rel(dir, path)
			out[repo+"/"+rel] = string(b)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		out[repo+"@HEAD"] = strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
		out[repo+"@status"] = runGit(t, dir, "status", "--porcelain")
	}
	return out
}

func accLifeRequireSameSnapshot(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	var keys []string
	for k := range before {
		keys = append(keys, k)
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if before[k] != after[k] {
			t.Errorf("%s: %s changed\n--- before\n%s\n--- after\n%s", label, k, before[k], after[k])
		}
	}
}

// accLifeBlock returns the managed block of a pubspec (markers included).
func accLifeBlock(t *testing.T, pubspec string) string {
	t.Helper()
	begin := strings.Index(pubspec, domain.ManagedBlockBegin)
	end := strings.Index(pubspec, domain.ManagedBlockEnd)
	if begin < 0 || end < begin {
		t.Fatalf("no managed block in:\n%s", pubspec)
	}
	return pubspec[begin : end+len(domain.ManagedBlockEnd)]
}

// ── LNK-10 ───────────────────────────────────────────────────────────────────

// F-SUBDIR: the git override of a package that lives in a subfolder of its
// repository carries `path: <subpath>`, in the JSON entry and in the file.
func TestACC_LNK10_SubfolderPackageOverrideCarriesThePath(t *testing.T) {
	s := newSubpathScenario(t, false)
	env := accLifeHarden(t, s.env)
	s.create(t).requireCode(t, 0)
	for _, wt := range []string{s.rootWT(), s.hubWT(), s.soloWT()} {
		runGit(t, wt, "push", "-u", "origin", "HEAD")
	}

	res := runE2E(t, s.root, env, "link-remote", s.name, "--json")
	res.requireCode(t, 0)
	var out domain.LinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)

	rootPubspec := readFileT(t, filepath.Join(s.rootWT(), "pubspec.yaml"))
	block := accLifeBlock(t, rootPubspec)
	for _, pkg := range []string{"pkg_a", "pkg_b"} {
		e := entryOf(t, out, "root-app", pkg)
		if e.Path != pkg || e.URL != s.hubOrigin || e.Ref != s.branch {
			t.Errorf("JSON entry for %s = %+v, want path %q url %q ref %q", pkg, e, pkg, s.hubOrigin, s.branch)
		}
		want := "  " + pkg + ":\n    git:\n      url: " + s.hubOrigin + "\n      ref: " + s.branch + "\n      path: " + pkg + "\n"
		if !strings.Contains(block, want) {
			t.Errorf("the block lacks the override with path: %s\nwant:\n%s\nblock:\n%s", pkg, want, block)
		}
	}
	// A package at the root of its repository has no path.
	solo := entryOf(t, out, "root-app", "solo_pkg")
	if solo.Path != "" || strings.Contains(block, "solo_pkg:\n    git:\n      url: "+s.soloOrigin+"\n      ref: "+s.branch+"\n      path:") {
		t.Errorf("a package at its repository root has no path: %+v\n%s", solo, block)
	}
}

// ── LNK-13 ───────────────────────────────────────────────────────────────────

// accLifeClosedPortURL is an origin URL nothing listens on.
func accLifeClosedPortURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("cannot open a local port: " + err.Error())
	}
	addr := l.Addr().String()
	_ = l.Close()
	return "http://" + addr + "/pkg-a.git"
}

// F-NET: when origin cannot be asked, link-remote stops before planning, names
// the reason, and writes nothing in any repository, even with --on-unpushed continue.
func TestACC_LNK13_UnreachableOriginStopsBeforePlanningAndWritesNothing(t *testing.T) {
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	t.Cleanup(forbidden.Close)

	cases := []struct {
		name string
		url  func(t *testing.T) string
		kind string // the typed reason
	}{
		{"closed port", accLifeClosedPortURL, "network: origin is unreachable"},
		{"HTTP 403 stub", func(*testing.T) string { return forbidden.URL + "/pkg-a.git" }, "credentials: origin refused access"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newAccLinkScenario(t)
			s.pushAll(t)
			runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", tc.url(t))
			before := accLifeSnapshot(t, s)

			for _, args := range [][]string{
				{"link-remote", s.name, "--on-unpushed", "continue", "--json"},
				{"link-remote", s.name, "--on-unpushed", "continue", "--on-conflict", "take-over"},
				{"link-remote", s.name, "--on-unpushed", "continue", "--dry-run", "--json"},
			} {
				res := s.run(t, args...)
				if res.code == 0 {
					t.Fatalf("%v: an origin that cannot be asked must stop the command\n%s", args, res.stdout)
				}
				if want := "could not check branches on origin: " + tc.kind + " (pkg-a)"; !strings.Contains(res.stderr, want) || !strings.Contains(res.stderr, "[git]") && !strings.Contains(res.stderr, `"category": "git"`) {
					t.Errorf("%v: the typed reason must be %q with category git, got\n%s", args, want, res.stderr)
				}
				if strings.Contains(res.stderr, "not found") {
					t.Errorf("%v: an unreachable origin must never read as 'not found':\n%s", args, res.stderr)
				}
				if res.stdout != "" {
					t.Errorf("%v: nothing is planned or printed on stdout:\n%s", args, res.stdout)
				}
			}
			accLifeRequireSameSnapshot(t, "after the failed link-remote runs", before, accLifeSnapshot(t, s))
		})
	}
}

// ── LNK-15 ───────────────────────────────────────────────────────────────────

// accLifeManualRoot is the root pubspec of F-MANUAL: hand-written git overrides
// with comments, for packages that are workspace members, between other entries.
func accLifeManualRoot(s *linkScenario) string {
	return s.pubspec["root-app"] +
		"\n# Hand-written overrides: do not lose the comments.\n" +
		"dependency_overrides:\n" +
		"  # my local pin of pkg_a (keep!)\n" +
		"  pkg_a:\n" +
		"    git:\n" +
		"      url: " + s.origin["pkg-a"] + "\n" +
		"      ref: my-manual-ref\n" +
		"\n" +
		"  # and the hub, from a fork\n" +
		"  pkg_hub:\n" +
		"    path: ../manual/pkg_hub # trailing comment\n"
}

func TestACC_LNK15_ManualOverridesAbortKeepAndTakeOver(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	manual := accLifeManualRoot(s)
	rootPubspec := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	writeFile(t, rootPubspec, manual)
	reset := func() { writeFile(t, rootPubspec, manual) }
	before := accLifeSnapshot(t, s)

	conflictsOf := func(r domain.LinkRemoteResult) map[string]domain.LinkRemoteConflict {
		out := map[string]domain.LinkRemoteConflict{}
		for _, c := range r.Conflicts {
			out[c.Package] = c
		}
		return out
	}

	t.Run("abort writes nothing in any repository", func(t *testing.T) {
		defer reset()
		for _, tc := range []struct {
			args []string
			want []string
		}{
			{[]string{"link-remote", s.name, "--on-conflict", "abort"}, []string{"Aborted", "conflict", "root-app/pkg_a", "root-app/pkg_hub", "Nothing was changed"}},
			// No flag and no terminal: the safe default is the same abort, and it names the flag.
			{[]string{"link-remote", s.name}, []string{"conflict", "--on-conflict", "root-app/pkg_a", "root-app/pkg_hub"}},
		} {
			res := s.run(t, tc.args...)
			if res.code == 0 {
				t.Fatalf("%v: an aborted link must exit non-zero\n%s", tc.args, res.stdout)
			}
			for _, want := range tc.want {
				if !strings.Contains(res.stderr, want) {
					t.Errorf("%v: stderr must contain %q:\n%s", tc.args, want, res.stderr)
				}
			}
			accLifeRequireSameSnapshot(t, strings.Join(tc.args, " "), before, accLifeSnapshot(t, s))
		}
	})

	t.Run("keep leaves the manual entries alone and reports them", func(t *testing.T) {
		defer reset()
		kept := s.link(t, "--on-conflict", "keep")
		conflicts := conflictsOf(kept)
		for _, pkg := range []string{"pkg_a", "pkg_hub"} {
			c, ok := conflicts[pkg]
			if !ok || c.Repo != "root-app" || c.Resolution != domain.ConflictKeep || c.Existing == "" {
				t.Errorf("conflict for %s must be reported as kept: %+v", pkg, kept.Conflicts)
			}
			if hasEntry(kept, "root-app", pkg) {
				t.Errorf("a kept manual entry gets no managed entry (%s): %+v", pkg, kept.Repos)
			}
		}
		root, _ := repoResult(kept, "root-app")
		if strings.Join(root.Kept, ",") != "pkg_a,pkg_hub" && strings.Join(root.Kept, ",") != "pkg_hub,pkg_a" {
			t.Errorf("repos[].kept must list both packages: %+v", root.Kept)
		}
		got := s.read(t, "root-app", "pubspec.yaml")
		manualEntries := manual[strings.Index(manual, "  # my local pin"):]
		if !strings.Contains(got, manualEntries) {
			t.Errorf("the manual entries, comments and blank line stay byte for byte:\n%s", got)
		}
		if block := accLifeBlock(t, got); strings.Contains(block, "pkg_a:") || strings.Contains(block, "pkg_hub:") {
			t.Errorf("the block holds no entry for a kept package:\n%s", block)
		}
		if !hasEntry(kept, "root-app", "mono") {
			t.Errorf("the other packages are still linked: %+v", kept.Repos)
		}
		s.run(t, "unlink-remote", s.name).requireCode(t, 0)
		if got := s.read(t, "root-app", "pubspec.yaml"); got != manual {
			t.Errorf("unlink must give the manual file back byte for byte:\n%s", got)
		}
	})

	t.Run("take-over moves the manual entries into the block and unlink gives them back", func(t *testing.T) {
		defer reset()
		took := s.link(t, "--on-conflict", "take-over")
		for _, pkg := range []string{"pkg_a", "pkg_hub"} {
			if e := entryOf(t, took, "root-app", pkg); !e.TookOver || e.Ref != s.branch {
				t.Errorf("entry %s = %+v", pkg, e)
			}
			if c := conflictsOf(took)[pkg]; c.Resolution != domain.ConflictTakeOver {
				t.Errorf("conflict for %s must be resolved take-over: %+v", pkg, took.Conflicts)
			}
		}
		got := s.read(t, "root-app", "pubspec.yaml")
		if strings.Count(got, domain.ManagedBlockBegin) != 1 || strings.Count(got, domain.ManagedBlockEnd) != 1 {
			t.Errorf("exactly one managed block per file:\n%s", got)
		}
		if strings.Contains(got, "\n  pkg_a:\n    git:\n      url: "+s.origin["pkg-a"]+"\n      ref: my-manual-ref") ||
			strings.Contains(got, "\n  pkg_hub:\n    path: ../manual/pkg_hub") {
			t.Errorf("the manual entries must leave the section (only the block may hold them):\n%s", got)
		}
		if !strings.Contains(got, domain.ManagedBlockWas) || !strings.Contains(got, "ref: my-manual-ref") {
			t.Errorf("the manual entries are kept inside the block as %q lines:\n%s", domain.ManagedBlockWas, got)
		}
		un := s.run(t, "unlink-remote", s.name, "--json")
		un.requireCode(t, 0)
		var out domain.UnlinkRemoteResult
		decodeJSONInto(t, un.stdout, &out)
		restored := 0
		for _, f := range out.Files {
			restored += len(f.Restored)
		}
		if restored != 2 {
			t.Errorf("unlink reports the two restored manual entries: %+v", out.Files)
		}
		if got := s.read(t, "root-app", "pubspec.yaml"); got != manual {
			t.Errorf("unlink must give the manual entries back byte for byte, comments included:\n%s", got)
		}
	})
}

// ── LNK-17 ───────────────────────────────────────────────────────────────────

func accLifeCRLF(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

func TestACC_LNK17_SurgicalYAMLKeepsEveryByteOutsideTheBlock(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	rootPubspec := filepath.Join(s.wt["root-app"], "pubspec.yaml")

	dep := "dependencies:\n  # the hub brings everything else\n  pkg_hub:\n    git:\n      url: " + s.origin["pkg-hub"] + "\n      ref: main\n"
	messy := "# Header comment\n\n\nversion: 1.0.0 # inline\n" + dep + "\n\n# dev tools\ndev_dependencies:\n  lints: ^3.0.0\n\n" +
		"name: root_app\n" + linkSDK + "\n# last comment\n"
	withSection := "name: root_app\n" + linkSDK + "\n" + dep + "\n# my overrides\ndependency_overrides:\n  # unrelated override\n  collection: 1.18.0\n\n  # another\n  meta: 1.9.0\n\nflutter:\n  uses-material-design: true\n"
	noTrailing := strings.TrimSuffix("name: root_app\n"+linkSDK+"\n"+dep, "\n")

	variants := []struct {
		name    string
		content string
	}{
		{"comments, blank lines and key order", messy},
		{"an existing dependency_overrides with comments and other keys after it", withSection},
		{"CRLF line endings", accLifeCRLF(messy)},
		{"CRLF with an existing dependency_overrides", accLifeCRLF(withSection)},
		{"missing trailing newline", noTrailing},
		{"CRLF and missing trailing newline", strings.TrimSuffix(accLifeCRLF("name: root_app\n"+linkSDK+"\n"+dep), "\r\n")},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			writeFile(t, rootPubspec, v.content)
			otherBefore := map[string]string{}
			for _, repo := range []string{"pkg-hub", "pkg-a", "mono"} {
				otherBefore[repo] = s.read(t, repo, "pubspec.yaml")
			}

			first := s.link(t)
			if !first.Applied {
				t.Fatalf("link must apply: %+v", first)
			}
			linked := s.read(t, "root-app", "pubspec.yaml")
			if strings.Count(linked, domain.ManagedBlockBegin) != 1 {
				t.Fatalf("exactly one managed block:\n%q", linked)
			}
			// Everything the user wrote is still there, in the same order.
			rest := linked
			for _, line := range strings.SplitAfter(v.content, "\n") {
				if line == "" {
					continue
				}
				idx := strings.Index(rest, line)
				if idx < 0 {
					t.Fatalf("line %q of the original is gone or moved:\n%q", line, linked)
				}
				rest = rest[idx+len(line):]
			}
			// The file keeps its line-ending style, block included.
			if strings.Contains(v.content, "\r\n") {
				if strings.Contains(strings.ReplaceAll(linked, "\r\n", ""), "\n") {
					t.Errorf("a CRLF file must stay CRLF, block included:\n%q", linked)
				}
			} else if strings.Contains(linked, "\r") {
				t.Errorf("an LF file must stay LF:\n%q", linked)
			}

			// Link twice: the second run changes nothing.
			second := s.link(t)
			for _, r := range second.Repos {
				if r.Status != "unchanged" {
					t.Errorf("second link of %s = %s, want unchanged", r.Repo, r.Status)
				}
			}
			if got := s.read(t, "root-app", "pubspec.yaml"); got != linked {
				t.Errorf("relinking must not change the file:\n%q\n%q", linked, got)
			}

			// Unlink gives back every byte, in every repository.
			s.run(t, "unlink-remote", s.name).requireCode(t, 0)
			if got := s.read(t, "root-app", "pubspec.yaml"); got != v.content {
				t.Errorf("unlink must restore the root pubspec byte for byte\n--- want\n%q\n--- got\n%q", v.content, got)
			}
			for repo, want := range otherBefore {
				if got := s.read(t, repo, "pubspec.yaml"); got != want {
					t.Errorf("unlink must restore %s byte for byte\n--- want\n%q\n--- got\n%q", repo, want, got)
				}
			}
		})
	}
}

// ── LNK-24 ───────────────────────────────────────────────────────────────────

func TestACC_LNK24_DryRunJSONWritesNothingAndReportsThePlan(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	before := accLifeSnapshot(t, s)

	res := s.run(t, "link-remote", s.name, "--dry-run", "--json")
	res.requireCode(t, 0)
	var plan domain.LinkRemoteResult
	decodeJSONInto(t, res.stdout, &plan)

	if plan.Schema != "flutree.link_remote/v1" || !plan.DryRun || plan.Applied || plan.Workspace != s.name {
		t.Fatalf("header = schema %q dry_run %v applied %v workspace %q", plan.Schema, plan.DryRun, plan.Applied, plan.Workspace)
	}
	// Origin is asked about every package branch (the root is never overridden).
	if !plan.RemoteChecked || len(plan.Branches) != len(s.repos)-1 || len(plan.Unpushed) != 0 {
		t.Errorf("origin was asked about every package: remote_checked=%v branches=%+v unpushed=%v", plan.RemoteChecked, plan.Branches, plan.Unpushed)
	}
	for _, b := range plan.Branches {
		if !b.OnOrigin || b.Branch != s.branch || b.URL != s.origin[b.Repo] {
			t.Errorf("branch report = %+v", b)
		}
	}
	// Repos and overrides, each with its reason.
	var rootRepo, hubRepo domain.LinkRemoteRepo
	for _, r := range plan.Repos {
		if r.Status != "planned" {
			t.Errorf("a dry run reports %s as planned, got %q", r.Repo, r.Status)
		}
		switch r.Repo {
		case "root-app":
			rootRepo = r
		case "pkg-hub":
			hubRepo = r
		}
	}
	if len(rootRepo.Entries) != 4 || len(hubRepo.Entries) != 2 {
		t.Fatalf("root links every workspace package (and what the hub brings), the hub its siblings: root %+v hub %+v", rootRepo.Entries, hubRepo.Entries)
	}
	for _, e := range append(append([]domain.LinkRemoteEntry{}, rootRepo.Entries...), hubRepo.Entries...) {
		if e.Reason == "" || e.URL == "" || e.Ref != s.branch || e.Repo == "" {
			t.Errorf("every override has url, ref, repo and a reason: %+v", e)
		}
	}
	for _, want := range []struct{ repo, pkg, reason string }{
		{"root-app", "pkg_hub", domain.LinkReasonDirect}, // the root declares it
		{"root-app", "pkg_a", domain.LinkReasonHub},      // reached through the hub
		{"root-app", "inner", domain.LinkReasonHub},
		{"root-app", "mono", domain.LinkReasonAll}, // reached by nobody: linked by the root rule
		{"pkg-hub", "pkg_a", domain.LinkReasonDirect},
		{"pkg-hub", "inner", domain.LinkReasonDirect},
	} {
		if e := entryOf(t, plan, want.repo, want.pkg); e.Reason != want.reason {
			t.Errorf("%s/%s: reason = %q, want %q", want.repo, want.pkg, e.Reason, want.reason)
		}
	}
	// Push order: leaves first, the root last, a dependent after what it overrides.
	pos := map[string]int{}
	for i, step := range plan.PushOrder {
		pos[step.Repo] = i
		if step.Order != i+1 || step.Branch != s.branch || step.Path == "" {
			t.Errorf("push step %d = %+v", i, step)
		}
	}
	if len(plan.PushOrder) != len(s.repos) || pos["root-app"] != len(s.repos)-1 || pos["pkg-a"] > pos["pkg-hub"] || pos["mono"] > pos["pkg-hub"] {
		t.Errorf("push_order must list the leaves first and the root last: %+v", plan.PushOrder)
	}
	if plan.RootRule != domain.RootRuleAll || plan.PackageOverrides != domain.PackageOverridesGraph {
		t.Errorf("rules = root %q packages %q", plan.RootRule, plan.PackageOverrides)
	}
	accLifeRequireSameSnapshot(t, "dry run", before, accLifeSnapshot(t, s))
	s.run(t, "check-unlinked", s.wt["root-app"]).requireCode(t, 0)
}

// ── UNL-04 (existing pin behavior only) ──────────────────────────────────────

// --pin pkg=tag replaces the managed override by one at the tag, outside the
// block. The tag is not looked up on origin (that check is not part of 2.3.0).
func TestACC_UNL04_PinWritesTheTagOverrideOutsideTheBlock(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	accUnlTag(t, s, "pkg-a", "v1.2.3")
	s.link(t)

	res := s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=v1.2.3", "--json")
	res.requireCode(t, 0)
	var out domain.UnlinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)
	if out.Schema != "flutree.unlink_remote/v1" || !out.Unlinked {
		t.Fatalf("result = %+v", out)
	}
	pinned := map[string][]string{}
	for _, f := range out.Files {
		pinned[f.Repo] = f.Pinned
	}
	if len(pinned["root-app"]) != 1 || pinned["root-app"][0] != "pkg_a" || len(pinned["pkg-hub"]) != 1 || pinned["pkg-hub"][0] != "pkg_a" {
		t.Errorf("pkg_a is pinned in the root and in the hub: %+v", out.Files)
	}
	for _, repo := range []string{"root-app", "pkg-hub"} {
		got := s.read(t, repo, "pubspec.yaml")
		if strings.Contains(got, "flutree:") {
			t.Errorf("%s: no managed block may remain, the pin lives outside it:\n%s", repo, got)
		}
		want := "  pkg_a:\n    git:\n      url: " + s.origin["pkg-a"] + "\n      ref: v1.2.3\n"
		if !strings.Contains(got, want) {
			t.Errorf("%s: the tag override is missing\nwant:\n%s\ngot:\n%s", repo, want, got)
		}
		if strings.Contains(got, "ref: "+s.branch) {
			t.Errorf("%s: everything that was not pinned is unlinked:\n%s", repo, got)
		}
		if !strings.Contains(got, "dependency_overrides:") {
			t.Errorf("%s: the pin needs a dependency_overrides section:\n%s", repo, got)
		}
	}
	s.run(t, "check-unlinked", s.wt["root-app"]).requireCode(t, 0)
	for _, repo := range []string{"pkg-a", "mono"} { // no entries there: untouched
		if got := s.read(t, repo, "pubspec.yaml"); got != s.pubspec[repo] {
			t.Errorf("%s must be byte-identical to before the link:\n%s", repo, got)
		}
	}
	if got := s.read(t, "root-app", "pubspec_overrides.yaml"); !strings.Contains(got, "pkg_a:\n    path: ../../packages/pkg-a") {
		t.Errorf("a pinned package still resolves to its worktree locally:\n%s", got)
	}
}

// ── CMP-03 ───────────────────────────────────────────────────────────────────

// complete refuses a worktree with uncommitted changes unless --force selects it,
// and removes nothing at all when it refuses. Unpushed commits are never lost: the
// branches stay (documented), so they do not block. `status` shows what a removal
// would lose before the user decides.
func TestACC_CMP03_CompleteRefusesDirtyWorktreesUnlessForcedAndKeepsUnpushedWork(t *testing.T) {
	ws := createWorkspace(t, "feature-cmp3", []string{"core-pkg"}, "")
	env := accLifeHarden(t, testEnv(ws.home))
	pkgWT := ws.pkgWTs["core-pkg"]

	// Unpushed work in the root, uncommitted work in the package.
	writeFile(t, filepath.Join(ws.rootWT, "feature.txt"), "work\n")
	runGit(t, ws.rootWT, "add", "-A")
	runGit(t, ws.rootWT, "commit", "-m", "unpushed work")
	writeFile(t, filepath.Join(pkgWT, "wip.txt"), "wip\n")

	// The report before deciding: which worktree is dirty, how far ahead the branch is.
	st := runE2E(t, t.TempDir(), env, "status", ws.name, "--json")
	st.requireCode(t, 0)
	var status domain.WorkspaceStatus
	decodeJSONInto(t, st.stdout, &status)
	if status.Root.Dirty || status.Root.Ahead == nil || *status.Root.Ahead != 1 {
		t.Errorf("root: dirty=%v ahead=%v, want a clean worktree one commit ahead", status.Root.Dirty, status.Root.Ahead)
	}
	if len(status.Packages) != 1 || !status.Packages[0].Dirty {
		t.Fatalf("status must show the dirty package: %+v", status.Packages)
	}

	// Refused: exit non-zero, the message names the worktree and the way out, nothing removed.
	for _, args := range [][]string{
		{"complete", ws.name, "--yes", "--non-interactive"},
		{"complete", ws.name, "--yes", "--non-interactive", "--json"},
	} {
		res := runE2E(t, t.TempDir(), env, args...)
		if res.code == 0 {
			t.Fatalf("%v: a dirty worktree must not be completed without --force\n%s", args, res.stdout)
		}
		if !strings.Contains(res.stderr, "uncommitted changes") || !strings.Contains(res.stderr, "--force") || !strings.Contains(res.stderr, ws.name) {
			t.Errorf("%v: the refusal names the worktree, the reason and --force:\n%s", args, res.stderr)
		}
		if !exists(ws.rootWT) || !exists(pkgWT) || !exists(filepath.Join(pkgWT, "wip.txt")) {
			t.Fatalf("%v: nothing may be removed when the completion is refused", args)
		}
		if rows := listManaged(t, ws.home); len(rows) != 1 || rows[0].Status != "active" {
			t.Fatalf("%v: the registry entry must stay active: %+v", args, rows)
		}
	}

	// Once the work is saved, the unpushed commit does not block, and it survives
	// on the branch, which complete keeps.
	if err := os.Remove(filepath.Join(pkgWT, "wip.txt")); err != nil {
		t.Fatal(err)
	}
	done := runE2E(t, t.TempDir(), env, "complete", ws.name, "--yes", "--non-interactive", "--json")
	done.requireCode(t, 0)
	if exists(ws.rootWT) || exists(pkgWT) {
		t.Error("a clean workspace is removed")
	}
	if subject := strings.TrimSpace(runGit(t, ws.rootRepo, "log", "-1", "--format=%s", "feature/"+ws.name)); subject != "unpushed work" {
		t.Errorf("the unpushed commit must survive on the kept branch, got %q", subject)
	}
}

func TestACC_CMP03_ForceSelectsADirtyWorktreeForRemoval(t *testing.T) {
	ws := createWorkspace(t, "feature-cmp3f", nil, "")
	env := accLifeHarden(t, testEnv(ws.home))
	writeFile(t, filepath.Join(ws.rootWT, "wip.txt"), "wip\n")

	runE2E(t, t.TempDir(), env, "complete", ws.name, "--yes", "--non-interactive").requireCode(t, 1)
	if !exists(filepath.Join(ws.rootWT, "wip.txt")) {
		t.Fatal("refused: the work must still be there")
	}
	runE2E(t, t.TempDir(), env, "complete", ws.name, "--yes", "--non-interactive", "--force").requireCode(t, 0)
	if exists(ws.rootWT) {
		t.Error("--force removes the dirty worktree")
	}
}

// ── DOC-04 ───────────────────────────────────────────────────────────────────

// A worktree recorded without a base gets an inferred one, and doctor marks it
// base_inferred: true (with base_branch and base_source) in --json and in the
// text. A recorded base is never marked.
func TestACC_DOC04_DoctorMarksInferredBases(t *testing.T) {
	home := t.TempDir()
	nobase := newPruneWS(t, home, "nobase")
	nobase.merge(t) // merged into origin/main: doctor reports it, with its base
	removeRecordedBase(t, home, "nobase")
	recorded := newPruneWS(t, home, "recorded")
	recorded.merge(t)

	res, doc := runFlutreeDoctor(t, e2eWorkspace{home: home})
	if res.code != 0 {
		t.Fatalf("merged branches are warnings, not errors: exit %d\n%s", res.code, res.stdout)
	}
	items := doctorItems(t, doc, "merged_branches")
	inferred := findItem(items, "warn", "nobase")
	if inferred == nil {
		t.Fatalf("doctor must check the worktree whose base is inferred instead of skipping it: %v", items)
	}
	if inferred["base_inferred"] != true || inferred["base_branch"] != "main" || inferred["base_source"] != "closest" {
		t.Errorf("inferred item = %v, want base_inferred=true base_branch=main base_source=closest", inferred)
	}
	if msg, _ := inferred["message"].(string); !strings.Contains(msg, "inferred") || !strings.Contains(msg, "closest of develop, main and master") {
		t.Errorf("the message says the base is inferred and how: %q", msg)
	}
	rec := findItem(items, "warn", "recorded")
	if rec == nil {
		t.Fatalf("doctor must report the recorded workspace too: %v", items)
	}
	if rec["base_inferred"] == true || rec["base_branch"] != "main" {
		t.Errorf("a recorded base is not inferred: %v", rec)
	}

	text := runE2E(t, t.TempDir(), testEnv(home), "doctor")
	if !strings.Contains(text.stdout, "inferred") {
		t.Errorf("the text report must mark the inferred base:\n%s", text.stdout)
	}
	// Doctor never acts on it.
	if !exists(nobase.wt) || !exists(recorded.wt) {
		t.Error("doctor is read-only")
	}
}

// ── PRN-08 ───────────────────────────────────────────────────────────────────

// F-SYMLINK: HOME behind a symlink. The registry stores the symlinked paths and
// git the resolved ones: they match once symlinks are resolved, prune forgets the
// metadata of a vanished worktree through them, and a failure of git to drop one
// entry is reported for that entry only, without hiding the others.
func TestACC_PRN08_SymlinkedRootMatchesGitPathsAndReportsMetadataFailuresPerEntry(t *testing.T) {
	home := symlinkedHome(t)
	gone := newPruneWS(t, home, "gone")
	locked := lockedGoneWorkspace(t, home, "locked")
	live := newPruneWS(t, home, "live")

	// The registry path goes through the symlink; git prints the resolved path.
	registry, err := os.ReadFile(registryPath(home))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(registry), gone.wt) || !strings.HasPrefix(gone.wt, home) {
		t.Fatalf("setup: the registry must hold the symlinked path %q", gone.wt)
	}
	realGone, err := filepath.EvalSymlinks(filepath.Dir(gone.wt))
	if err != nil {
		t.Fatal(err)
	}
	realGone = filepath.Join(realGone, filepath.Base(gone.wt))
	if realGone == gone.wt {
		t.Fatalf("setup: the registry path must differ textually from the real path")
	}
	listing := runGit(t, gone.repo, "worktree", "list", "--porcelain")
	if !strings.Contains(listing, "worktree "+realGone+"\n") || strings.Contains(listing, "worktree "+gone.wt+"\n") {
		t.Fatalf("setup: git lists the resolved path %q, not the symlinked one:\n%s", realGone, listing)
	}
	if err := os.RemoveAll(gone.wt); err != nil {
		t.Fatal(err)
	}
	if !gitListsWorktree(t, gone.repo, gone.wt) {
		t.Fatal("setup: git must still list the worktree whose folder was deleted by hand")
	}

	res, doc := pruneJSON(t, home, "--yes")
	if res.code == 0 {
		t.Fatalf("one entry failed: the exit code must be non-zero\n%s", res.stdout)
	}
	// The entry git could drop is removed, and git no longer lists the path.
	if got := removedStatus(t, doc, "gone"); got != "removed" {
		t.Fatalf("gone: status = %q, want removed: %v", got, doc["removed"])
	}
	if gitListsWorktree(t, gone.repo, gone.wt) || strings.Contains(runGit(t, gone.repo, "worktree", "list", "--porcelain"), realGone) {
		t.Error("prune reported success but git still lists the worktree")
	}
	// The entry git refused to drop is reported on its own, with the way out, and kept.
	if got := removedStatus(t, doc, "locked"); got != "failed" {
		t.Fatalf("locked: status = %q, want failed: %v", got, doc["removed"])
	}
	gm := failedMetadata(t, doc, "locked")
	if gm["path"] == "" || gm["message"] == "" {
		t.Errorf("the failed metadata names the path and the reason: %v", gm)
	}
	fix := asSlice(t, gm["manual_fix"])
	if len(fix) < 2 || fix[len(fix)-1] != "flutree prune --yes" {
		t.Errorf("manual_fix must end with the retry: %v", fix)
	}
	if !locked.registered(t) || gone.registered(t) {
		t.Errorf("the failed entry stays registered for a retry, the removed one is forgotten (locked=%v gone=%v)", locked.registered(t), gone.registered(t))
	}
	if !gitListsWorktree(t, locked.repo, locked.wt) {
		t.Error("the locked worktree's metadata is untouched")
	}
	// A healthy workspace behind the same symlink is never touched.
	if !live.registered(t) || !exists(live.wt) {
		t.Error("the live workspace must be left alone")
	}
}

// ── MCP-01 ───────────────────────────────────────────────────────────────────

// accLifeWorld captures the disk and git state a tool could change: every file
// under the roots (the .git entries aside) plus, for each repository, its local
// branches (name and commit) and its worktree list.
func accLifeWorld(t *testing.T, roots, repos []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
			out["file:"+path] = string(b)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, repo := range repos {
		out["branches:"+repo] = runGit(t, repo, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads")
		out["worktrees:"+repo] = runGit(t, repo, "worktree", "list", "--porcelain")
	}
	return out
}

func accLifeRequireSameWorld(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	accLifeRequireSameSnapshot(t, label, before, after)
}

// accLifeWarmUp makes one read-only call so that whatever the server creates on
// first use (its default config file) is not mistaken for a side effect.
func accLifeWarmUp(c *mcpClient) {
	c.request("tools/call", map[string]any{"name": "list_worktrees", "arguments": map[string]any{"global_scope": true}})
}

// accMCPCase is one mutating tool, its fixture and the call that must not change anything.
type accMCPCase struct {
	cwd   string
	env   []string
	args  map[string]any
	roots []string // folders whose files must stay identical
	repos []string // repositories whose branches and worktrees must stay identical
	// after runs extra checks once the call returned (for example "no tool ran").
	after func(t *testing.T)
}

// accMutatingTools is the MCP-01 table: every tool that is not read-only. A tool
// with a confirmation gate has a fixture; a tool without one is listed with the
// documented reason. A new mutating tool must be added here, deliberately.
var accMutatingTools = map[string]struct {
	gated  bool
	reason string // for tools that act directly: why that is the documented contract
	setup  func(t *testing.T) accMCPCase
}{
	"complete_worktree": {gated: true, setup: func(t *testing.T) accMCPCase {
		ws := createWorkspace(t, "feature-acc-complete", []string{"core-pkg"}, "")
		return accMCPCase{cwd: t.TempDir(), env: accLifeHarden(t, testEnv(ws.home)), args: map[string]any{"name": ws.name},
			roots: []string{ws.home, ws.scope}, repos: []string{ws.rootRepo, filepath.Join(ws.scope, "core-pkg")}}
	}},
	"create_workspace": {gated: true, setup: func(t *testing.T) accMCPCase {
		ws := planFixture(t)
		return accMCPCase{cwd: ws.rootRepo, env: accLifeHarden(t, testEnv(ws.home)), args: planArgs(ws, "feature-acc-create"),
			roots: []string{ws.home, ws.scope}, repos: []string{ws.rootRepo, filepath.Join(ws.scope, "core-pkg")}}
	}},
	"doctor": {gated: true, setup: func(t *testing.T) accMCPCase {
		ws := createWorkspace(t, "feature-acc-doctor", nil, "")
		if err := os.RemoveAll(ws.rootWT); err != nil { // something for --fix to repair
			t.Fatal(err)
		}
		return accMCPCase{cwd: t.TempDir(), env: accLifeHarden(t, testEnv(ws.home)), args: map[string]any{"fix": true},
			roots: []string{ws.home, ws.scope}, repos: []string{ws.rootRepo}}
	}},
	"prune": {gated: true, setup: func(t *testing.T) accMCPCase {
		ws := createWorkspace(t, "feature-acc-prune", []string{"core-pkg"}, "")
		return accMCPCase{cwd: t.TempDir(), env: accLifeHarden(t, testEnv(ws.home)), args: map[string]any{"apply": true, "all": true},
			roots: []string{ws.home, ws.scope}, repos: []string{ws.rootRepo, filepath.Join(ws.scope, "core-pkg")}}
	}},
	"pubget": {gated: true, setup: func(t *testing.T) accMCPCase {
		ws := createWorkspace(t, "feature-acc-pubget", []string{"core-pkg"}, "")
		tc := newFakeToolchain(t, 0)
		return accMCPCase{cwd: t.TempDir(), env: accLifeHarden(t, tc.env(ws.home)), args: map[string]any{"name": ws.name, "force": true},
			roots: []string{ws.home, ws.scope}, repos: []string{ws.rootRepo},
			after: func(t *testing.T) {
				if calls := tc.calls(t); len(calls) != 0 {
					t.Errorf("pub get must not run without confirmation: %v", calls)
				}
			}}
	}},
	"sync_workspace": {gated: true, setup: func(t *testing.T) accMCPCase {
		ws := createWorkspace(t, "feature-acc-sync", []string{"core-pkg"}, "")
		accSynAdvanceOrigin(t, ws, "core-pkg", "upstream.txt", "new\n")
		return accMCPCase{cwd: t.TempDir(), env: accLifeHarden(t, testEnv(ws.home)), args: map[string]any{"name": ws.name},
			roots: []string{ws.home, ws.scope}, repos: []string{ws.rootRepo, filepath.Join(ws.scope, "core-pkg")}}
	}},
	"link_remote": {gated: true, setup: func(t *testing.T) accMCPCase {
		s := newAccLinkScenario(t)
		s.pushAll(t)
		return accMCPCase{cwd: s.root, env: s.env, args: map[string]any{"name": s.name},
			roots: []string{s.home, s.scope}, repos: []string{s.root}}
	}},
	"unlink_remote": {gated: true, setup: func(t *testing.T) accMCPCase {
		s := newAccLinkScenario(t)
		s.pushAll(t)
		s.link(t)
		return accMCPCase{cwd: s.root, env: s.env, args: map[string]any{"name": s.name},
			roots: []string{s.home, s.scope}, repos: []string{s.root}}
	}},
	"import_profile": {gated: true, setup: func(t *testing.T) accMCPCase {
		ps := newProjectScope(t)
		file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
		return accMCPCase{cwd: t.TempDir(), env: accLifeHarden(t, testEnv(ps.home)), args: map[string]any{"source": file},
			roots: []string{ps.home}}
	}},
	"sync_profile": {gated: true, setup: func(t *testing.T) accMCPCase {
		ps := newProjectScope(t)
		file := writeProfileFile(t, originOf(t, ps.root), "base_branch: develop\n")
		env := accLifeHarden(t, testEnv(ps.home))
		runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
		writeFile(t, file, profileYAML(originOf(t, ps.root), "base_branch: main\n")) // the source moved on
		return accMCPCase{cwd: t.TempDir(), env: append(env, "FLUTREE_PROFILE_SOURCE="+file), args: map[string]any{},
			roots: []string{ps.home}}
	}},
	"remove_profile": {gated: true, setup: func(t *testing.T) accMCPCase {
		ps := newProjectScope(t)
		file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
		env := accLifeHarden(t, testEnv(ps.home))
		runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
		return accMCPCase{cwd: t.TempDir(), env: env, args: map[string]any{"name": "acme"}, roots: []string{ps.home}}
	}},
	"export_profile": {gated: true, setup: func(t *testing.T) accMCPCase {
		ps := newProjectScope(t)
		file := writeProfileFile(t, originOf(t, ps.root), acmeBody)
		env := accLifeHarden(t, testEnv(ps.home))
		runE2E(t, t.TempDir(), env, "profile", "import", file, "--yes").requireCode(t, 0)
		outDir := t.TempDir()
		out := filepath.Join(outDir, "acme.yaml")
		return accMCPCase{cwd: t.TempDir(), env: env, args: map[string]any{"name": "acme", "out": out}, roots: []string{ps.home, outDir},
			after: func(t *testing.T) {
				if exists(out) {
					t.Error("the file must not be written without confirmation")
				}
			}}
	}},

	// Direct by documented design: no confirmation step in the contract.
	"create_worktree": {reason: "legacy one-shot creation: its description says it plans and creates with no confirmation step and points to plan_create + create_workspace"},
	"add_repo":        {reason: "additive: attaches worktrees to an existing workspace the user named; its description says it changes the filesystem and git branches"},
	"clean_worktree":  {reason: "runs flutter/dart clean in the worktree of the server's working directory; no workspace argument"},
	"set_config":      {reason: "configuration is changed only when the user asks (description); it has no destructive effect"},
	"unset_config":    {reason: "configuration is changed only when the user asks (description); removing something unset succeeds"},
}

// accToolList returns name -> (readOnlyHint, has a confirm argument) from tools/list.
func accToolList(t *testing.T, c *mcpClient) map[string]struct{ readOnly, hasConfirm bool } {
	t.Helper()
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			Annotations struct {
				ReadOnlyHint *bool `json:"readOnlyHint"`
			} `json:"annotations"`
			InputSchema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(c.request("tools/list", map[string]any{}), &list); err != nil {
		t.Fatal(err)
	}
	out := map[string]struct{ readOnly, hasConfirm bool }{}
	for _, tool := range list.Tools {
		_, hasConfirm := tool.InputSchema.Properties["confirm"]
		out[tool.Name] = struct{ readOnly, hasConfirm bool }{tool.Annotations.ReadOnlyHint != nil && *tool.Annotations.ReadOnlyHint, hasConfirm}
	}
	return out
}

// Every tool that can change something is in the table, and every confirmation-
// gated one returns the plan or needs_user_input, changing nothing on disk or in
// git, until the user (or confirm=true) agrees.
func TestACC_MCP01_EveryMutatingToolNeedsConfirmationAndChangesNothingWithoutIt(t *testing.T) {
	probe := startMCPClient(t, t.TempDir(), accLifeHarden(t, testEnv(t.TempDir())), false, nil)
	tools := accToolList(t, probe)
	if len(tools) == 0 {
		t.Fatal("tools/list is empty")
	}
	for name, tool := range tools {
		if tool.readOnly {
			if _, listed := accMutatingTools[name]; listed {
				t.Errorf("%s is read-only: remove it from the MCP-01 table", name)
			}
			continue
		}
		entry, listed := accMutatingTools[name]
		if !listed {
			t.Errorf("new mutating tool %q: add it to accMutatingTools with a confirmation fixture, or with the documented reason it acts directly", name)
			continue
		}
		if entry.gated && !tool.hasConfirm {
			t.Errorf("%s is in the table as confirmation-gated but has no confirm argument", name)
		}
		if !entry.gated && tool.hasConfirm {
			t.Errorf("%s now has a confirm argument: give it a fixture in the table", name)
		}
		if !entry.gated && entry.reason == "" {
			t.Errorf("%s acts directly: the table must say why", name)
		}
	}
	for name := range accMutatingTools {
		if _, ok := tools[name]; !ok {
			t.Errorf("the table lists %q, which tools/list does not offer", name)
		}
	}

	for name, entry := range accMutatingTools {
		if !entry.gated {
			continue
		}
		t.Run(name, func(t *testing.T) {
			tc := entry.setup(t)

			t.Run("client without elicitation", func(t *testing.T) {
				c := startMCPClient(t, tc.cwd, tc.env, false, nil) // any elicitation request fails the test
				accLifeWarmUp(c)
				before := accLifeWorld(t, tc.roots, tc.repos)
				isErr, out := c.callTool(name, tc.args)
				if isErr {
					t.Fatalf("a pending confirmation is a normal result, not an error: %v", out)
				}
				if out["needs_user_input"] != true || len(asSlice(t, out["questions"])) == 0 {
					t.Errorf("without confirm=true the tool must return needs_user_input with questions: %v", out)
				}
				if instruction, _ := out["instruction"].(string); !strings.Contains(instruction, "confirm=true") && !strings.Contains(instruction, "answers") {
					t.Errorf("the instruction tells the agent to ask the user and call again: %q", instruction)
				}
				accLifeRequireSameWorld(t, name+" without confirm", before, accLifeWorld(t, tc.roots, tc.repos))
				if tc.after != nil {
					tc.after(t)
				}
			})

			t.Run("client that can elicit and the user declines", func(t *testing.T) {
				c := startMCPClient(t, tc.cwd, tc.env, true, confirmScript(declineAnswer))
				accLifeWarmUp(c)
				before := accLifeWorld(t, tc.roots, tc.repos)
				isErr, out := c.callTool(name, tc.args)
				if isErr || out["user_declined"] != true {
					t.Errorf("a declined confirmation is a normal result with user_declined=true: err=%v %v", isErr, out)
				}
				if len(c.asked) != 1 {
					t.Errorf("the user is asked exactly once, got %d", len(c.asked))
				}
				accLifeRequireSameWorld(t, name+" declined", before, accLifeWorld(t, tc.roots, tc.repos))
				if tc.after != nil {
					tc.after(t)
				}
			})
		})
	}
}

// ── MCP-02 ───────────────────────────────────────────────────────────────────

// sync.update_local_base=ask: a client that can elicit is asked whether to
// fast-forward the local base branch; yes moves it, no (or a client that cannot
// ask) leaves it where it is and says so. Never rebases, resets or forces.
func TestACC_MCP02_UpdateLocalBaseAskUsesElicitation(t *testing.T) {
	addRepoArgs := func(b baseRepo) map[string]any {
		return map[string]any{
			"workspace_name": b.ws.name, "repos": []string{"core-pkg"}, "scope": b.ws.scope,
			"package_base":          map[string]string{"core-pkg": "develop"},
			"package_branch_source": map[string]string{"core-pkg": "feature/sync"},
			"sync_policy":           "always",
		}
	}
	update := func(t *testing.T, out map[string]any) map[string]any {
		t.Helper()
		ups := asSlice(t, out["local_base_updates"])
		if len(ups) != 1 {
			t.Fatalf("local_base_updates = %v", out["local_base_updates"])
		}
		u := asMap(t, ups[0])
		if u["repo"] != "core-pkg" || u["base"] != "develop" {
			t.Errorf("update = %v", u)
		}
		return u
	}

	t.Run("the user accepts", func(t *testing.T) {
		b := newBaseRepo(t, false, false)
		before := sha(t, b.repo, "develop")
		c := startMCPClient(t, b.ws.rootRepo, accLifeHarden(t, testEnv(b.ws.home)), true, confirmScript(accept(map[string]any{"confirm": true})))
		isErr, out := c.callTool("add_repo", addRepoArgs(b))
		if isErr {
			t.Fatalf("add_repo failed: %v", out)
		}
		if len(c.asked) != 1 || !strings.Contains(c.asked[0].Message, "develop") {
			t.Fatalf("the user is asked once, naming the branch: %+v", c.asked)
		}
		if got := sha(t, b.repo, "develop"); got != b.originDevelop(t) || got == before {
			t.Errorf("local develop must be fast-forwarded to origin/develop (before %s, after %s, origin %s)", before, got, b.originDevelop(t))
		}
		if u := update(t, out); u["status"] != "updated" || intField(t, u, "commits") != 2 {
			t.Errorf("update = %v, want updated with 2 commits", u)
		}
		if got := strings.TrimSpace(runGit(t, b.repo, "branch", "--show-current")); got != "main" {
			t.Errorf("the source checkout must not change, on %q", got)
		}
	})

	for _, tc := range []struct {
		name   string
		elicit bool
		script elicitScript
	}{
		{"the user declines", true, confirmScript(declineAnswer)},
		{"the user cancels", true, confirmScript(cancelAnswer)},
		{"the client cannot elicit", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBaseRepo(t, false, false)
			before := sha(t, b.repo, "develop")
			c := startMCPClient(t, b.ws.rootRepo, accLifeHarden(t, testEnv(b.ws.home)), tc.elicit, tc.script)
			isErr, out := c.callTool("add_repo", addRepoArgs(b))
			if isErr {
				t.Fatalf("a skipped update does not fail the tool: %v", out)
			}
			if got := sha(t, b.repo, "develop"); got != before {
				t.Errorf("local develop must not move: %s -> %s", before, got)
			}
			if wantAsked := map[bool]int{true: 1, false: 0}[tc.elicit]; len(c.asked) != wantAsked {
				t.Errorf("asked %d times, want %d", len(c.asked), wantAsked)
			}
			u := update(t, out)
			if u["status"] != "skipped" || u["reason"] == "" || u["reason"] == nil {
				t.Errorf("a skipped update says why: %v", u)
			}
			if !exists(filepath.Join(b.ws.home, "Documents", "worktrees", b.ws.name, "packages", "core-pkg")) {
				t.Error("the package worktree is still added: only the base update is skipped")
			}
		})
	}
}

// link_remote decision points. A client that cannot elicit gets every missing
// decision as a question with its options (status decision_required) and nothing
// is written; the answers plus confirm=true apply. A client that can elicit is
// asked the yes/no and a "no" writes nothing.
func TestACC_MCP02_LinkRemoteDecisionsAreAskedAndNothingIsWrittenUntilAnswered(t *testing.T) {
	s := newAccLinkScenario(t)
	s.push(t, "root-app", "pkg-hub", "mono") // pkg-a is not on origin: a decision
	manual := accLifeManualRoot(s)           // manual overrides: another decision
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), manual)
	before := accLifeSnapshot(t, s)

	questions := func(t *testing.T, out map[string]any) map[string][]string {
		t.Helper()
		got := map[string][]string{}
		for _, q := range asSlice(t, out["questions"]) {
			m := asMap(t, q)
			if m["type"] != "string" || m["prompt"] == "" {
				t.Errorf("question = %v", m)
			}
			var options []string
			for _, o := range asSlice(t, m["options"]) {
				options = append(options, o.(string))
			}
			got[m["field"].(string)] = options
		}
		return got
	}

	c := startMCPClient(t, s.root, s.env, false, nil) // an elicitation request would fail the test
	// Both decisions missing, even with confirm=true: the agent must ask the user.
	_, out := c.callTool("link_remote", map[string]any{"name": s.name, "confirm": true})
	if out["needs_user_input"] != true || out["status"] != "decision_required" || out["applied"] != false {
		t.Fatalf("missing decisions = %v", out)
	}
	q := questions(t, out)
	if strings.Join(q["on_conflict"], ",") != "take-over,keep,abort" || strings.Join(q["on_unpushed"], ",") != "continue,abort" || len(q) != 2 {
		t.Errorf("questions = %v, want on_conflict (take-over, keep, abort) and on_unpushed (continue, abort)", q)
	}
	plan := asMap(t, out["plan"])
	if len(asSlice(t, plan["conflicts"])) != 2 || len(asSlice(t, plan["unpushed"])) != 1 || asSlice(t, plan["unpushed"])[0] != "pkg-a" {
		t.Errorf("the pending result carries the plan to show the user: conflicts=%v unpushed=%v", plan["conflicts"], plan["unpushed"])
	}
	accLifeRequireSameSnapshot(t, "decision_required", before, accLifeSnapshot(t, s))

	// One answered: only the other is asked.
	_, out = c.callTool("link_remote", map[string]any{"name": s.name, "confirm": true, "on_conflict": "keep"})
	if q := questions(t, out); out["status"] != "decision_required" || len(q) != 1 || q["on_unpushed"] == nil {
		t.Errorf("only on_unpushed is still open: %v", out)
	}
	accLifeRequireSameSnapshot(t, "one decision missing", before, accLifeSnapshot(t, s))

	// Everything answered but not approved: the yes/no is still pending.
	answers := map[string]any{"name": s.name, "on_conflict": "keep", "on_unpushed": "continue"}
	_, out = c.callTool("link_remote", answers)
	if out["status"] != "confirmation_required" || out["needs_user_input"] != true || out["applied"] != false {
		t.Errorf("answers without confirm = %v", out)
	}
	accLifeRequireSameSnapshot(t, "answers without confirm", before, accLifeSnapshot(t, s))

	// A client that can elicit is asked the yes/no, and a no writes nothing.
	ec := startMCPClient(t, s.root, s.env, true, confirmScript(declineAnswer))
	_, out = ec.callTool("link_remote", answers)
	if out["user_declined"] != true || len(ec.asked) != 1 {
		t.Errorf("declined link_remote = %v (asked %d)", out, len(ec.asked))
	}
	accLifeRequireSameSnapshot(t, "declined", before, accLifeSnapshot(t, s))

	// Answers and approval apply it.
	answers["confirm"] = true
	_, out = c.callTool("link_remote", answers)
	if out["applied"] != true {
		t.Fatalf("answered and confirmed link_remote = %v", out)
	}
	got := s.read(t, "root-app", "pubspec.yaml")
	if !strings.Contains(got, manual[strings.Index(manual, "  # my local pin"):]) || !strings.Contains(got, domain.ManagedBlockBegin) {
		t.Errorf("keep leaves the manual entries and links the rest:\n%s", got)
	}
}

// No detection source: when a package's graph cannot be detected (no pubspec.lock,
// nothing cached) the tool stops with a precondition error that names the way out
// and writes nothing; the answer (package_overrides) then lets it proceed.
func TestACC_MCP02_LinkRemoteNoDetectionSourceStopsAndAsksForPackageOverrides(t *testing.T) {
	s := newHubScenario(t, hubOptions{}) // no lockfile, empty pub cache
	s.env = accLifeHarden(t, s.env)
	s.pushAll(t)
	before := accLifeSnapshot(t, s.linkScenario)

	for _, args := range []map[string]any{
		{"name": s.name, "dry_run": true},
		{"name": s.name, "confirm": true},
	} {
		res := callMCPTool(t, s.root, s.env, "link_remote", args)
		if !res.IsError {
			t.Fatalf("%v: an undetectable graph must stop the tool, got %s", args, res.text(t))
		}
		var payload struct{ Category, Message, Hint string }
		decodeJSONInto(t, res.text(t), &payload)
		text := payload.Message + " " + payload.Hint
		if payload.Category != "precondition" {
			t.Errorf("%v: category = %q, want precondition", args, payload.Category)
		}
		for _, want := range []string{"pkg_a", "hub_pkg", "pubspec.lock", "package_overrides"} {
			if !strings.Contains(text, want) {
				t.Errorf("%v: the error must mention %q: %s", args, want, text)
			}
		}
		// The MCP caller sets a tool argument, not a CLI flag.
		if strings.Contains(text, "--package-overrides") {
			t.Errorf("%v: the MCP error must not name the CLI flag: %s", args, text)
		}
		if !strings.Contains(text, "all") || !strings.Contains(text, "none") {
			t.Errorf("%v: the error must list the accepted values all and none: %s", args, text)
		}
		accLifeRequireSameSnapshot(t, "undetectable graph", before, accLifeSnapshot(t, s.linkScenario))
	}

	out := toolJSON(t, s.root, s.env, "link_remote", map[string]any{"name": s.name, "package_overrides": "none", "confirm": true})
	if out["applied"] != true || out["package_overrides"] != "none" {
		t.Fatalf("the answer lets the tool proceed: %v", out)
	}
}

// ── CMP-02, CMP-03, CMP-06: complete --delete-merged-branches ────────────────

// accCmpPushedWork commits two files on the workspace branch and pushes the
// branch, like a pull request branch that is later squash-merged.
func accCmpPushedWork(t *testing.T, w pruneWS) {
	t.Helper()
	w.commitWork(t)
	writeFile(t, filepath.Join(w.wt, "second.txt"), "second\n")
	runGit(t, w.wt, "add", "-A")
	runGit(t, w.wt, "commit", "-q", "-m", "second commit")
	runGit(t, w.wt, "push", "-q", "origin", w.branch)
}

// accCmpErrorDetails decodes the JSON error flutree prints on stderr.
func accCmpErrorDetails(t *testing.T, stderr string) map[string]any {
	t.Helper()
	var doc struct {
		Error struct {
			Message string         `json:"message"`
			Hint    string         `json:"hint"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &doc); err != nil {
		t.Fatalf("the refusal is not one JSON document: %v\n%s", err, stderr)
	}
	return doc.Error.Details
}

// CMP-02: a branch git branch -d accepts is deleted with -d; a squash- or
// rebase-merged one only when the merge detector proves its content is in
// origin/<base>, and merge_method says which evidence was used.
func TestACC_CMP02_SquashMergedBranchIsDeletedOnlyWhenTheDetectorProvesIt(t *testing.T) {
	home := t.TempDir()

	ff := newPruneWS(t, home, "cmp2-ff")
	ff.merge(t)
	squashed := newPruneWS(t, home, "cmp2-squash")
	accCmpPushedWork(t, squashed)
	squashed.squashMerge(t)
	partial := newPruneWS(t, home, "cmp2-partial")
	accCmpPushedWork(t, partial)
	partial.squashMerge(t)
	writeFile(t, filepath.Join(partial.wt, "after.txt"), "after the squash\n")
	runGit(t, partial.wt, "add", "-A")
	runGit(t, partial.wt, "commit", "-q", "-m", "after the squash")
	runGit(t, partial.wt, "push", "-q", "origin", partial.branch)

	out := completeJSON(t, home, ff.name, "--delete-merged-branches")
	b := branchOutcome(t, out, ff.branch)
	if ff.branchExists(t) || b == nil || b["status"] != "deleted" || b["merge_method"] != "ancestor" {
		t.Errorf("a fast-forward merge is deleted with -d and reports ancestor: branch exists=%v outcome=%v", ff.branchExists(t), b)
	}

	out = completeJSON(t, home, squashed.name, "--delete-merged-branches")
	b = branchOutcome(t, out, squashed.branch)
	if squashed.branchExists(t) || b == nil || b["status"] != "deleted" || b["merge_method"] != "squash" {
		t.Errorf("a squash-merged branch proven by the detector is deleted and reports squash: branch exists=%v outcome=%v", squashed.branchExists(t), b)
	}
	if out["removed_branch"] != true {
		t.Errorf("removed_branch must be true: %v", out["removed_branch"])
	}

	out = completeJSON(t, home, partial.name, "--delete-merged-branches")
	b = branchOutcome(t, out, partial.branch)
	if !partial.branchExists(t) || b == nil || b["status"] != "kept" || !strings.Contains(b["reason"].(string), "not merged") {
		t.Errorf("work that is not in the base is never force-deleted: branch exists=%v outcome=%v", partial.branchExists(t), b)
	}
}

// CMP-03: the refusal lists, per repository, the dirty files and the unpushed
// commits (text and JSON). Unpushed commits never block; with
// --delete-merged-branches an unpushed branch is kept and says so.
func TestACC_CMP03_RefusalListsDirtyFilesAndUnpushedCommitsPerRepository(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "cmp3-list")
	w.commitWork(t)
	writeFile(t, filepath.Join(w.wt, "scratch.txt"), "wip\n")

	text := runE2E(t, t.TempDir(), testEnv(home), "complete", w.name, "--yes", "--non-interactive")
	if text.code == 0 {
		t.Fatal("a dirty worktree must be refused")
	}
	for _, want := range []string{"scratch.txt", "feature work", "unpushed"} {
		if !strings.Contains(text.stderr, want) {
			t.Errorf("the text refusal must list %q:\n%s", want, text.stderr)
		}
	}

	res := runE2E(t, t.TempDir(), testEnv(home), "complete", w.name, "--yes", "--non-interactive", "--json")
	if res.code == 0 {
		t.Fatal("a dirty worktree must be refused")
	}
	details := accCmpErrorDetails(t, res.stderr)
	list := asSlice(t, details["at_risk"])
	if len(list) != 1 {
		t.Fatalf("details.at_risk must have one entry per repository: %v", details)
	}
	entry := asMap(t, list[0])
	files := asSlice(t, entry["dirty_files"])
	commits := asSlice(t, entry["unpushed"])
	if len(files) != 1 || files[0] != "scratch.txt" || entry["unpushed_commits"] != float64(1) ||
		len(commits) != 1 || asMap(t, commits[0])["subject"] != "feature work" || entry["repo_root"] != w.repo || entry["branch"] != w.branch {
		t.Errorf("the entry must carry the repository, branch, dirty files and unpushed commits: %v", entry)
	}
	if !exists(w.wt) {
		t.Fatal("nothing is removed when the completion is refused")
	}
}

func TestACC_CMP03_UnpushedBranchWarnsButIsNeverDeleted(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "cmp3-keep")
	w.commitWork(t) // never pushed: only the squash commit reached origin/main
	w.squashMerge(t)

	out := completeJSON(t, home, w.name, "--delete-merged-branches")
	b := branchOutcome(t, out, w.branch)
	if !w.branchExists(t) || b == nil || b["status"] != "kept" || b["unpushed_commits"] != float64(1) ||
		!strings.Contains(b["reason"].(string), "unpushed") {
		t.Errorf("an unpushed branch is kept and the outcome says why: branch exists=%v outcome=%v", w.branchExists(t), b)
	}
	risk := asSlice(t, out["at_risk"])
	if len(risk) != 1 || asMap(t, risk[0])["unpushed_commits"] != float64(1) {
		t.Errorf("the result reports the unpushed commits (they warn, they do not block): %v", out["at_risk"])
	}
	if exists(w.wt) {
		t.Error("unpushed commits must not block the completion")
	}
}

// CMP-06: without a recorded base the base is inferred like prune does; a tie
// keeps the branch and reports every candidate; a recorded base is unchanged.
func TestACC_CMP06_CompleteInfersTheBaseOnlyWithoutARecordedBase(t *testing.T) {
	home := t.TempDir()
	inferred := newPruneWS(t, home, "cmp6-infer")
	inferred.merge(t)
	removeRecordedBase(t, home, inferred.name)
	recorded := newPruneWS(t, home, "cmp6-rec")
	recorded.merge(t)

	out := completeJSON(t, home, inferred.name, "--delete-merged-branches")
	b := branchOutcome(t, out, inferred.branch)
	if inferred.branchExists(t) || b == nil || b["status"] != "deleted" || b["base_branch"] != "main" ||
		b["base_inferred"] != true || b["base_source"] != "closest" {
		t.Errorf("a record without base is checked against the inferred base: branch exists=%v outcome=%v", inferred.branchExists(t), b)
	}
	out = completeJSON(t, home, recorded.name, "--delete-merged-branches")
	b = branchOutcome(t, out, recorded.branch)
	if recorded.branchExists(t) || b == nil || b["status"] != "deleted" || b["base_inferred"] == true || b["base_branch"] != nil {
		t.Errorf("a recorded base behaves as before and is not marked inferred: outcome=%v", b)
	}
}

func TestACC_CMP06_TieBetweenBasesKeepsTheBranchAndReportsTheCandidates(t *testing.T) {
	home := t.TempDir()
	w := tiedWorkspace(t, home, "cmp6-tie")
	runGit(t, w.wt, "push", "-q", "origin", w.branch)

	out := completeJSON(t, home, w.name, "--delete-merged-branches")
	b := branchOutcome(t, out, w.branch)
	if !w.branchExists(t) || b == nil || b["status"] != "kept" || b["base_ambiguous"] != true || !strings.Contains(b["reason"].(string), "ambiguous") {
		t.Fatalf("a tie keeps the branch: branch exists=%v outcome=%v", w.branchExists(t), b)
	}
	if got := len(asSlice(t, b["base_candidates"])); got != 2 {
		t.Errorf("every tied base is reported, got %d: %v", got, b["base_candidates"])
	}
}

// complete has no --base: its tie message says how to resolve the base there,
// and following that advice makes the next run decide.
func TestACC_CMP06_TieMessageOfCompleteNamesAWayThatExists(t *testing.T) {
	home := t.TempDir()
	w := tiedWorkspace(t, home, "cmp6-hint")
	runGit(t, w.wt, "push", "-q", "origin", w.branch)

	out := completeJSON(t, home, w.name, "--delete-merged-branches")
	b := branchOutcome(t, out, w.branch)
	reason, _ := b["reason"].(string)
	if strings.Contains(reason, "--base") || !strings.Contains(reason, "config set --project") || !strings.Contains(reason, "base_branch") {
		t.Fatalf("complete has no --base; the reason must name a way that exists: %q", reason)
	}
	if res := runE2E(t, t.TempDir(), testEnv(home), "complete", w.name, "--base", "main"); res.code == 0 {
		t.Fatal("complete must not accept --base (the hint must not suggest it)")
	}

	// The advice works: with the base recorded the same tie is decided.
	w2 := tiedWorkspace(t, home, "cmp6-hint2")
	runGit(t, w2.wt, "push", "-q", "origin", w2.branch)
	runE2E(t, t.TempDir(), testEnv(home), "config", "set", "base_branch", "main", "--project", w2.repo).requireCode(t, 0)
	out = completeJSON(t, home, w2.name, "--delete-merged-branches")
	if b := branchOutcome(t, out, w2.branch); w2.branchExists(t) || b == nil || b["status"] != "deleted" {
		t.Errorf("a configured base_branch resolves the tie: exists=%v outcome=%v", w2.branchExists(t), b)
	}
}

// complete without --delete-merged-branches keeps every branch and adds no
// field to a clean completion.
func TestACC_CMP02_CompleteWithoutTheFlagIsUnchanged(t *testing.T) {
	home := t.TempDir()
	w := newPruneWS(t, home, "cmp2-plain")
	accCmpPushedWork(t, w)
	w.squashMerge(t)

	out := completeJSON(t, home, w.name)
	if !w.branchExists(t) {
		t.Error("the branch must be kept without the flag")
	}
	for _, field := range []string{"branches", "at_risk"} {
		if _, has := out[field]; has {
			t.Errorf("a plain, clean complete must not gain %q: %v", field, out)
		}
	}
	if out["removed_branch"] != false {
		t.Errorf("removed_branch = %v", out["removed_branch"])
	}
}

// ── UNL-03 / UNL-04 (decisions L7, L8) ───────────────────────────────────────

// accUnlEdit rewrites the first occurrence of old with new in the pubspec.yaml
// of a repository of the scenario.
func accUnlEdit(t *testing.T, s *linkScenario, repo, old, replacement string) {
	t.Helper()
	path := filepath.Join(s.wt[repo], "pubspec.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		t.Fatalf("%s lacks %q:\n%s", repo, old, b)
	}
	writeFile(t, path, strings.Replace(string(b), old, replacement, 1))
}

// accUnlTag creates tag in the worktree of repo and pushes it to its origin.
func accUnlTag(t *testing.T, s *linkScenario, repo, tag string) {
	t.Helper()
	runGit(t, s.wt[repo], "tag", tag)
	runGit(t, s.wt[repo], "push", "origin", tag)
}

// An unedited block unlinks exactly as before the decision: every file returns
// to its pre-link bytes (also with CRLF) and no --force is needed.
func TestACC_UNL03_UneditedBlockUnlinksByteIdentically(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	res := s.run(t, "unlink-remote", s.name, "--json")
	res.requireCode(t, 0)
	s.requirePubspecsUnchanged(t, "unedited block")

	// CRLF files: the block is written with CRLF and goes away byte for byte.
	crlf := newAccLinkScenario(t)
	crlf.pushAll(t)
	root := filepath.Join(crlf.wt["root-app"], "pubspec.yaml")
	writeFile(t, root, accLifeCRLF(crlf.pubspec["root-app"]))
	crlf.link(t)
	crlf.run(t, "unlink-remote", crlf.name).requireCode(t, 0)
	if got := crlf.read(t, "root-app", "pubspec.yaml"); got != accLifeCRLF(crlf.pubspec["root-app"]) {
		t.Errorf("a CRLF file must come back byte-identical:\n%q", got)
	}
}

// Edits inside a block are detected: unlink-remote lists the changed lines per
// file, exits non-zero and touches nothing in any repository. --force (and the
// MCP argument force) removes the block anyway. A block written before the
// check existed (no checksum) still unlinks as it always did.
func TestACC_UNL03_EditedBlockIsRefusedUnlessForced(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	accUnlEdit(t, s, "root-app", "ref: "+s.branch, "ref: hacked-by-hand")
	accUnlEdit(t, s, "pkg-hub", "# Temporary: remove before merging into main", "# Temporary: remove before merging into main\n  # my own note")
	before := accLifeSnapshot(t, s)

	res := s.run(t, "unlink-remote", s.name)
	if res.code == 0 {
		t.Fatalf("an edited block must stop unlink-remote:\n%s", res.stdout)
	}
	for _, want := range []string{"root-app", "pkg-hub", "ref: hacked-by-hand", "# my own note", "--force"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("the refusal must list the changed lines and the way out; lacks %q:\n%s", want, res.stderr)
		}
	}
	if strings.Contains(res.stderr, "pkg-a") && strings.Contains(res.stderr, "pkg-a/pubspec.yaml") {
		t.Errorf("a repository without edits is not listed:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "refused unlink", before, accLifeSnapshot(t, s))

	// The MCP tool refuses the same way, and force=true removes everything.
	c := startMCPClient(t, s.root, s.env, false, nil)
	isErr, out := c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true})
	if !isErr {
		t.Fatalf("MCP unlink_remote must refuse an edited block: %v", out)
	}
	accLifeRequireSameSnapshot(t, "refused MCP unlink", before, accLifeSnapshot(t, s))

	_, out = c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true, "force": true})
	if out["unlinked"] != true {
		t.Fatalf("force=true removes the block anyway: %v", out)
	}
	for _, repo := range []string{"root-app", "pkg-hub"} {
		if got := s.read(t, repo, "pubspec.yaml"); strings.Contains(got, "flutree:") {
			t.Errorf("%s: no block may remain after --force:\n%s", repo, got)
		}
	}
	s.run(t, "check-unlinked", s.wt["root-app"]).requireCode(t, 0)
}

func TestACC_UNL03_ForceFlagRemovesAnEditedBlockAndOldBlocksStillUnlink(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	accUnlEdit(t, s, "root-app", "ref: "+s.branch, "ref: hacked-by-hand")
	s.run(t, "unlink-remote", s.name, "--force").requireCode(t, 0)
	if got := s.read(t, "root-app", "pubspec.yaml"); got != s.pubspec["root-app"] {
		t.Errorf("--force removes the block and gives the file back:\n%s", got)
	}

	// An old block has no checksum line: it is not checked and unlinks as before.
	old := newAccLinkScenario(t)
	old.pushAll(t)
	old.link(t)
	for _, repo := range old.repos {
		path := filepath.Join(old.wt[repo], "pubspec.yaml")
		b, _ := os.ReadFile(path)
		var kept []string
		for _, line := range strings.SplitAfter(string(b), "\n") {
			if !strings.Contains(line, "# flutree:sum") {
				kept = append(kept, line)
			}
		}
		writeFile(t, path, strings.Join(kept, ""))
	}
	accUnlEdit(t, old, "root-app", "ref: "+old.branch, "ref: whatever")
	old.run(t, "unlink-remote", old.name).requireCode(t, 0)
	old.requirePubspecsUnchanged(t, "old block")
}

// A pinned tag is looked up on the origin of the package (git ls-remote): a
// missing tag fails and writes nothing; an unreachable origin is a typed error
// and writes nothing; --offline (MCP offline) skips the check with a warning
// and remote_checked=false; the default reports remote_checked=true.
func TestACC_UNL04_PinChecksTheTagOnOrigin(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	before := accLifeSnapshot(t, s)

	res := s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=v9.9.9", "--json")
	if res.code == 0 {
		t.Fatalf("a tag that origin does not have must fail:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "v9.9.9") || !strings.Contains(res.stderr, "pkg_a") || !strings.Contains(res.stderr, "origin") {
		t.Errorf("the error names the package, the tag and origin:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "missing tag", before, accLifeSnapshot(t, s))

	accUnlTag(t, s, "pkg-a", "v1.2.3")
	before = accLifeSnapshot(t, s)
	res = s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=v1.2.3", "--json")
	res.requireCode(t, 0)
	var doc map[string]any
	decodeJSONInto(t, res.stdout, &doc)
	if doc["remote_checked"] != true {
		t.Errorf("remote_checked = %v, want true", doc["remote_checked"])
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "ref: v1.2.3") {
		t.Errorf("the pin was written:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}
	_ = before
}

func TestACC_UNL04_UnreachableOriginIsATypedErrorAndOfflineSkipsTheCheck(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	runGit(t, s.wt["pkg-a"], "remote", "set-url", "origin", accLifeClosedPortURL(t))
	before := accLifeSnapshot(t, s)

	res := s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=v1.2.3")
	if res.code == 0 {
		t.Fatalf("an origin that cannot be asked must stop the pin:\n%s", res.stdout)
	}
	for _, want := range []string{"could not check", "on origin: network: origin is unreachable", "pkg-a"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("the typed error lacks %q:\n%s", want, res.stderr)
		}
	}
	if strings.Contains(res.stderr, "not found") {
		t.Errorf("an unreachable origin must never read as a missing tag:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "unreachable origin", before, accLifeSnapshot(t, s))

	c := startMCPClient(t, s.root, s.env, false, nil)
	isErr, _ := c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true, "pin": map[string]any{"pkg_a": "v1.2.3"}})
	if !isErr {
		t.Fatal("MCP unlink_remote must fail when origin cannot be asked")
	}
	accLifeRequireSameSnapshot(t, "unreachable origin (MCP)", before, accLifeSnapshot(t, s))

	res = s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=v1.2.3", "--offline", "--json")
	res.requireCode(t, 0)
	var doc struct {
		RemoteChecked *bool    `json:"remote_checked"`
		Warnings      []string `json:"warnings"`
	}
	decodeJSONInto(t, res.stdout, &doc)
	if doc.RemoteChecked == nil || *doc.RemoteChecked {
		t.Errorf("--offline reports remote_checked=false: %s", res.stdout)
	}
	if len(doc.Warnings) == 0 || !strings.Contains(strings.Join(doc.Warnings, " "), "not checked") {
		t.Errorf("--offline warns that the tag was not checked: %v", doc.Warnings)
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "ref: v1.2.3") {
		t.Errorf("the pin was written:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}
}

func TestACC_UNL04_McpPinChecksTheTagAndOfflineSkipsIt(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	before := accLifeSnapshot(t, s)
	c := startMCPClient(t, s.root, s.env, false, nil)
	isErr, _ := c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true, "pin": map[string]any{"pkg_a": "v9.9.9"}})
	if !isErr {
		t.Fatal("a tag missing on origin must fail through MCP")
	}
	accLifeRequireSameSnapshot(t, "missing tag (MCP)", before, accLifeSnapshot(t, s))
	isErr, out := c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true, "offline": true, "pin": map[string]any{"pkg_a": "v9.9.9"}})
	if isErr || out["remote_checked"] != false {
		t.Fatalf("offline=true skips the check: %v", out)
	}
}
