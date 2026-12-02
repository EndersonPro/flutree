//go:build !windows

// Not built on Windows: it reuses the hub fixtures, which assert POSIX paths.

package integration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// I2: the hub in the delivery and release plan. The fixture is F-HUB with the
// hub NOT a workspace member (hubScenario): root_app -> hub_pkg (git, path
// hubsub) -> pkg_b; pkg_a also depends on the hub. Tags in these tests are
// created by the test setup in scratch repositories, never by flutree.

// hrCommit commits a file in the worktree of repo so the ticket branch has work.
func hrCommit(t *testing.T, s *hubScenario, repo string) {
	t.Helper()
	writeFile(t, filepath.Join(s.wt[repo], "feature.txt"), "work of "+repo+"\n")
	runGit(t, s.wt[repo], "add", "-A")
	runGit(t, s.wt[repo], "commit", "-m", "work")
}

// hrMergeAndTag simulates "merge the package PR, then tag it": the ticket
// branch is fast-forwarded into main on origin and the tag is pushed.
func hrMergeAndTag(t *testing.T, s *hubScenario, repo, tag string) {
	t.Helper()
	runGit(t, s.wt[repo], "push", "origin", "HEAD:main")
	runGit(t, s.wt[repo], "tag", tag)
	runGit(t, s.wt[repo], "push", "origin", tag)
}

// hrReleaseHub simulates "update the hub to the merged refs, merge it and tag
// it": pkg_b at bRef and pkg_a at aRef, tagged tag on the hub origin.
func hrReleaseHub(t *testing.T, s *hubScenario, tag, bRef, aRef string) {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "hub-clone")
	runGit(t, filepath.Dir(clone), "clone", "-b", "main", s.hubOrigin, clone)
	runGit(t, clone, "config", "user.email", "flutree@example.com")
	runGit(t, clone, "config", "user.name", "Flutree Tests")
	dep := func(name, repo, ref string) string {
		return "  " + name + ":\n    git:\n      url: " + s.origin[repo] + "\n      ref: " + ref + "\n"
	}
	writeFile(t, filepath.Join(clone, "hubsub", "pubspec.yaml"),
		"name: hub_pkg\n"+linkSDK+"\ndependencies:\n"+dep("pkg_b", "pkg-b", bRef)+dep("pkg_a", "pkg-a", aRef))
	runGit(t, clone, "add", "-A")
	runGit(t, clone, "commit", "-m", "release")
	runGit(t, clone, "push", "origin", "main")
	runGit(t, clone, "tag", tag)
	runGit(t, clone, "push", "origin", tag)
}

// hrScenario is a linked hub workspace whose packages carry work, with pkg_b
// merged and tagged v1.0.0 and the hub released as hub-v1 (it takes pkg_b at
// v1.0.0 and pkg_a at the old main).
func hrScenario(t *testing.T) *hubScenario {
	t.Helper()
	s := newHubScenario(t, hubOptions{seedCache: true})
	hrCommit(t, s, "pkg-a")
	hrCommit(t, s, "pkg-b")
	s.pushAll(t)
	s.link(t)
	hrMergeAndTag(t, s, "pkg-b", "v1.0.0")
	hrReleaseHub(t, s, "hub-v1", "v1.0.0", "main")
	return s
}

func hrPlan(t *testing.T, steps []domain.ReleaseStep, ws string) {
	t.Helper()
	if len(steps) != 5 {
		t.Fatalf("the release plan has 5 steps, got %d: %+v", len(steps), steps)
	}
	for i, st := range steps {
		if st.Step != i+1 || st.Description == "" {
			t.Errorf("step %d = %+v", i+1, st)
		}
		if (st.Command == nil) != st.Manual {
			t.Errorf("step %d: a step without a command is manual, one with a command is not: %+v", st.Step, st)
		}
	}
	for _, i := range []int{0, 1, 2, 4} {
		if !steps[i].Manual {
			t.Errorf("step %d is manual: %+v", i+1, steps[i])
		}
	}
	if steps[3].Manual || steps[3].Command == nil ||
		!strings.Contains(*steps[3].Command, "unlink-remote "+ws+" --pin-dependency hub_pkg=<tag> --drop-covered") {
		t.Errorf("step 4 is done by unlink-remote --pin-dependency ... --drop-covered: %+v", steps[3])
	}
	for i, want := range []string{"Merge the pull requests of the packages", "Tag the packages", "hub", "Pin the hub tag in the root", "Merge the root"} {
		if !strings.Contains(steps[i].Description, want) {
			t.Errorf("step %d lacks %q: %q", i+1, want, steps[i].Description)
		}
	}
}

// LNK-30: the delivery section prints the full release order even when the hub
// is not a workspace member.
func TestACC_LNK30_LinkRemotePrintsTheReleaseOrderWithTheHubStepWhenTheHubIsNotAMember(t *testing.T) {
	s := newHubScenario(t, hubOptions{seedCache: true})
	s.pushAll(t)

	res := s.link(t, "--dry-run")
	hrPlan(t, res.ReleasePlan, s.name)

	text := s.run(t, "link-remote", s.name, "--dry-run")
	text.requireCode(t, 0)
	for _, want := range []string{"Release order", "1. ", "5. ", "(manual)", "flutree unlink-remote ticket-9 --pin-dependency hub_pkg=<tag> --drop-covered"} {
		if !strings.Contains(text.stdout, want) {
			t.Errorf("link-remote text lacks %q:\n%s", want, text.stdout)
		}
	}
}

// Regression: without a hub nothing changes (no release_plan, no release text).
func TestACC_LNK30_WithoutAHubTheDeliveryIsUnchanged(t *testing.T) {
	s := newLinkScenarioWithoutHub(t)
	res := s.run(t, "link-remote", s.name, "--dry-run", "--json", "--offline")
	res.requireCode(t, 0)
	if strings.Contains(res.stdout, "release_plan") {
		t.Errorf("no hub, no release_plan:\n%s", res.stdout)
	}
	text := s.run(t, "link-remote", s.name, "--dry-run", "--offline")
	text.requireCode(t, 0)
	if strings.Contains(text.stdout, "Release order") {
		t.Errorf("no hub, no release order:\n%s", text.stdout)
	}
	if !strings.Contains(text.stdout, "Delivery:") {
		t.Errorf("the delivery notes stay:\n%s", text.stdout)
	}
}

// newLinkScenarioWithoutHub is F-DIRECT: the root depends directly on one
// package, and nobody aggregates anything.
func newLinkScenarioWithoutHub(t *testing.T) *linkScenario {
	t.Helper()
	s := &linkScenario{
		home: t.TempDir(), scope: filepath.Join(t.TempDir(), "workspace"), name: "ticket-3",
		origin: map[string]string{}, wt: map[string]string{}, branch: "feature/ticket-3",
		repos: []string{"root-app", "pkg-a"},
	}
	s.env = testEnv(s.home)
	for repo, pkg := range map[string]string{"root-app": "root_app", "pkg-a": "pkg_a"} {
		initRepoWithPackageName(t, filepath.Join(s.scope, repo), pkg)
		s.origin[repo] = strings.TrimSpace(runGit(t, filepath.Join(s.scope, repo), "remote", "get-url", "origin"))
	}
	s.root = filepath.Join(s.scope, "root-app")
	writeFile(t, filepath.Join(s.scope, "root-app", "pubspec.yaml"), "name: root_app\n"+linkSDK+"\ndependencies:\n  pkg_a:\n    git:\n      url: "+s.origin["pkg-a"]+"\n      ref: main\n")
	writeFile(t, filepath.Join(s.scope, "pkg-a", "pubspec.yaml"), "name: pkg_a\n"+linkSDK)
	for _, repo := range s.repos {
		runGit(t, filepath.Join(s.scope, repo), "add", "-A")
		runGit(t, filepath.Join(s.scope, repo), "commit", "-m", "pubspec")
		runGit(t, filepath.Join(s.scope, repo), "push", "origin", "main")
	}
	runE2E(t, s.root, s.env, "create", s.name, "--scope", s.scope, "--root-repo", "root-app", "--yes", "--non-interactive",
		"--package", "pkg-a", "--package-base", "pkg-a=main").requireCode(t, 0)
	base := filepath.Join(s.home, "Documents", "worktrees", s.name)
	s.wt["root-app"] = filepath.Join(base, "root", "root-app")
	s.wt["pkg-a"] = filepath.Join(base, "packages", "pkg-a")
	return s
}

// PSH-05: push --dry-run prints the release order too (text and JSON), and a
// workspace without a hub prints none.
func TestACC_PSH05_PushDryRunShowsTheReleaseOrderWhenTheRootReachesPackagesThroughAHub(t *testing.T) {
	s := newHubScenario(t, hubOptions{})
	hrCommit(t, s, "pkg-a")
	hrCommit(t, s, "pkg-b")

	res := s.run(t, "push", s.name, "--dry-run", "--json")
	res.requireCode(t, 0)
	var out domain.PushResult
	decodeJSONInto(t, res.stdout, &out)
	hrPlan(t, out.ReleasePlan, s.name)
	text := s.run(t, "push", s.name, "--dry-run")
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Release order") || !strings.Contains(text.stdout, "--pin-dependency hub_pkg=<tag>") {
		t.Errorf("push text lacks the release order:\n%s", text.stdout)
	}

	plain := newLinkScenarioWithoutHub(t)
	hrCommitLink(t, plain)
	none := plain.run(t, "push", plain.name, "--dry-run", "--json")
	none.requireCode(t, 0)
	if strings.Contains(none.stdout, "release_plan") {
		t.Errorf("no hub, no release_plan:\n%s", none.stdout)
	}
}

func hrCommitLink(t *testing.T, s *linkScenario) {
	t.Helper()
	writeFile(t, filepath.Join(s.wt["pkg-a"], "feature.txt"), "work\n")
	runGit(t, s.wt["pkg-a"], "add", "-A")
	runGit(t, s.wt["pkg-a"], "commit", "-m", "work")
}

// STA-12: status shows the release order (the hub is found from the pub cache
// without asking origin, or from origin with --remote).
func TestACC_STA12_StatusShowsTheReleaseOrderWhenTheRootReachesPackagesThroughAHub(t *testing.T) {
	s := newHubScenario(t, hubOptions{seedCache: true})
	res := s.run(t, "status", s.name, "--json")
	res.requireCode(t, 0)
	var out domain.WorkspaceStatus
	decodeJSONInto(t, res.stdout, &out)
	hrPlan(t, out.ReleasePlan, s.name)
	text := s.run(t, "status", s.name)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Release order") {
		t.Errorf("status text lacks the release order:\n%s", text.stdout)
	}

	plain := newLinkScenarioWithoutHub(t)
	none := plain.run(t, "status", plain.name, "--json")
	none.requireCode(t, 0)
	if strings.Contains(none.stdout, "release_plan") {
		t.Errorf("no hub, no release_plan:\n%s", none.stdout)
	}
}

// With the hub as a member (<repo>:<subpath>) the push order is packages, then
// the hub, then the root, and the hub's own block links the packages.
func TestACC_PSH05_HubAsMemberIsPushedAfterThePackagesAndBeforeTheRoot(t *testing.T) {
	home := t.TempDir()
	scope := filepath.Join(t.TempDir(), "workspace")
	env := testEnv(home)
	origin := map[string]string{}
	for repo, pkg := range map[string]string{"root-app": "root_app", "pkg-a": "pkg_a", "pkg-b": "pkg_b"} {
		initRepoWithPackageName(t, filepath.Join(scope, repo), pkg)
		origin[repo] = strings.TrimSpace(runGit(t, filepath.Join(scope, repo), "remote", "get-url", "origin"))
	}
	dep := func(name, repo string) string {
		return "  " + name + ":\n    git:\n      url: " + origin[repo] + "\n      ref: main\n"
	}
	hubDir := filepath.Join(scope, "hub")
	origin["hub"] = initHubRepo(t, hubDir, map[string]string{
		"hub_pkg/pubspec.yaml": "name: hub_pkg\n" + linkSDK + "\ndependencies:\n" + dep("pkg_a", "pkg-a") + dep("pkg_b", "pkg-b"),
	})
	hubDep := "  hub_pkg:\n    git:\n      url: " + origin["hub"] + "\n      ref: main\n      path: hub_pkg\n"
	writeFile(t, filepath.Join(scope, "root-app", "pubspec.yaml"), "name: root_app\n"+linkSDK+"\ndependencies:\n"+hubDep)
	writeFile(t, filepath.Join(scope, "pkg-a", "pubspec.yaml"), "name: pkg_a\n"+linkSDK)
	writeFile(t, filepath.Join(scope, "pkg-b", "pubspec.yaml"), "name: pkg_b\n"+linkSDK)
	for _, repo := range []string{"root-app", "pkg-a", "pkg-b"} {
		dir := filepath.Join(scope, repo)
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "commit", "-m", "pubspec")
		runGit(t, dir, "push", "origin", "main")
	}
	root := filepath.Join(scope, "root-app")
	runE2E(t, root, env, "create", "ticket-7", "--scope", scope, "--root-repo", "root-app", "--yes", "--non-interactive",
		"--package", "pkg-a", "--package", "pkg-b", "--package", "hub:hub_pkg",
		"--package-base", "pkg-a=main", "--package-base", "pkg-b=main", "--package-base", "hub=main").requireCode(t, 0)
	base := filepath.Join(home, "Documents", "worktrees", "ticket-7")
	for _, dir := range []string{"packages/pkg-a", "packages/pkg-b", "packages/hub", "root/root-app"} {
		writeFile(t, filepath.Join(base, dir, "feature.txt"), "work\n")
		runGit(t, filepath.Join(base, dir), "add", "-A")
		runGit(t, filepath.Join(base, dir), "commit", "-m", "work")
	}

	res := runE2E(t, root, env, "push", "ticket-7", "--dry-run", "--json", "--offline")
	res.requireCode(t, 0)
	var out domain.PushResult
	decodeJSONInto(t, res.stdout, &out)
	var order []string
	pos := map[string]int{}
	for i, st := range out.Plan {
		order = append(order, st.Repo)
		pos[st.Repo] = i
	}
	if len(order) != 4 || pos["pkg-a"] > pos["hub"] || pos["pkg-b"] > pos["hub"] || pos["hub"] > pos["root-app"] || pos["root-app"] != 3 {
		t.Errorf("the push order is packages, then the hub, then the root: %v", order)
	}
	if out.OrderSource != "link_graph" {
		t.Errorf("the order comes from the link graph, got %q", out.OrderSource)
	}
	hrPlan(t, out.ReleasePlan, "ticket-7")

	link := runE2E(t, root, env, "link-remote", "ticket-7", "--dry-run", "--json", "--offline")
	link.requireCode(t, 0)
	var linked domain.LinkRemoteResult
	decodeJSONInto(t, link.stdout, &linked)
	for _, pkg := range []string{"pkg_a", "pkg_b"} {
		if !hasEntry(linked, "hub", pkg) {
			t.Errorf("the hub's own managed block links %s: %+v", pkg, linked.Repos)
		}
	}
	hrPlan(t, linked.ReleasePlan, "ticket-7")
}

func hrRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// UNL-09: --pin-dependency edits only the ref line of the dependency: every
// other byte of the root pubspec.yaml (the managed block included) is the same,
// the diff is shown and the plain unlink afterwards restores the original file
// but for that one line.
func TestACC_UNL09_PinDependencyRoundTripKeepsEveryByteOutsideTheEditedLine(t *testing.T) {
	s := hrScenario(t)
	rootFile := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	before := hrRead(t, rootFile)

	res := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--json")
	res.requireCode(t, 0)
	var out domain.UnlinkRemoteResult
	decodeJSONInto(t, res.stdout, &out)
	if out.Unlinked || len(out.PinnedDependencies) != 1 {
		t.Fatalf("it pins and does not unlink: %+v", out)
	}
	pin := out.PinnedDependencies[0]
	if pin.Package != "hub_pkg" || pin.FromRef != "main" || pin.ToRef != "hub-v1" || !pin.Checked ||
		!strings.Contains(pin.Diff, "-      ref: main") || !strings.Contains(pin.Diff, "+      ref: hub-v1") {
		t.Errorf("pinned_dependencies = %+v", pin)
	}

	after := hrRead(t, rootFile)
	want := strings.Replace(before, "path: hubsub\n", "path: hubsub\n", 1)
	want = strings.Replace(want, "      ref: main\n      path: hubsub", "      ref: hub-v1\n      path: hubsub", 1)
	if after != want || after == before {
		t.Errorf("only the ref line of hub_pkg changes\n--- before\n%s\n--- after\n%s", before, after)
	}
	if strings.Contains(strings.ReplaceAll(after, "hub-v1", ""), "version:") != strings.Contains(before, "version:") {
		t.Error("version: is never touched")
	}

	// A plain unlink afterwards gives the original file back, but for the pin.
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	got := hrRead(t, rootFile)
	if got != strings.Replace(s.pubspec["root-app"], "      ref: main\n      path: hubsub", "      ref: hub-v1\n      path: hubsub", 1) {
		t.Errorf("unlink restores every byte outside the edited line:\n%s", got)
	}
	s.run(t, "check-unlinked", s.wt["root-app"]).requireCode(t, 0)
}

// UNL-10: a ref origin does not have is refused and nothing is written; the
// tag is never created; --offline skips the check with a warning.
func TestACC_UNL10_PinDependencyRefusesATagThatIsMissingOnOrigin(t *testing.T) {
	s := hrScenario(t)
	rootFile := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	before := hrRead(t, rootFile)

	res := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v9", "--json")
	if res.code != 2 {
		t.Fatalf("a missing tag is an input error (exit 2), got %d\n%s\n%s", res.code, res.stdout, res.stderr)
	}
	if !strings.Contains(res.stdout+res.stderr, "does not exist on origin") {
		t.Errorf("the refusal says the ref is not on origin:\n%s\n%s", res.stdout, res.stderr)
	}
	if hrRead(t, rootFile) != before {
		t.Error("nothing is written when the ref is refused")
	}
	if tags := runGit(t, s.wt["pkg-b"], "ls-remote", "--tags", s.hubOrigin); strings.Contains(tags, "hub-v9") {
		t.Error("flutree never creates the tag")
	}

	offline := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v9", "--offline", "--json")
	offline.requireCode(t, 0)
	var out domain.UnlinkRemoteResult
	decodeJSONInto(t, offline.stdout, &out)
	if len(out.PinnedDependencies) != 1 || out.PinnedDependencies[0].Checked || out.RemoteChecked {
		t.Errorf("--offline pins without asking origin: %+v", out)
	}
	if !strings.Contains(strings.Join(out.Warnings, "\n"), "Offline") {
		t.Errorf("--offline warns: %+v", out.Warnings)
	}
}

// The typed network error: the dependency's origin cannot be asked.
func TestACC_UNL10_PinDependencyOriginThatCannotBeAskedIsATypedError(t *testing.T) {
	s := hrScenario(t)
	rootFile := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	text := hrRead(t, rootFile)
	broken := strings.ReplaceAll(text, "url: "+s.hubOrigin, "url: "+filepath.Join(t.TempDir(), "gone.git"))
	writeFile(t, rootFile, broken)

	res := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--json")
	res.requireCode(t, 1)
	if !strings.Contains(res.stdout+res.stderr, "could not check ref 'hub-v1' of hub_pkg on origin") {
		t.Errorf("typed network error expected:\n%s\n%s", res.stdout, res.stderr)
	}
	if hrRead(t, rootFile) != broken {
		t.Error("nothing is written")
	}
}

// UNL-08, UNL-11: after pinning, the report says which managed overrides the
// pinned hub covers (pkg_b: the hub takes it at a tag that contains the ticket
// branch; pkg_a: the hub takes it at the old main), and --drop-covered removes
// exactly the covered ones: the rest of the block stays.
func TestACC_UNL11_DropCoveredRemovesOnlyTheCoveredEntries(t *testing.T) {
	s := hrScenario(t)
	rootFile := filepath.Join(s.wt["root-app"], "pubspec.yaml")

	report := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--json")
	report.requireCode(t, 0)
	var out domain.UnlinkRemoteResult
	decodeJSONInto(t, report.stdout, &out)
	status := map[string]string{}
	for _, c := range out.Covered {
		status[c.Package] = c.Status
		if c.Reason == "" {
			t.Errorf("every covered entry says why: %+v", c)
		}
	}
	if status["pkg_b"] != domain.CoverageCovered || status["pkg_a"] != domain.CoverageNotCovered || len(out.Dropped) != 0 {
		t.Errorf("covered = %+v dropped = %v", out.Covered, out.Dropped)
	}
	if !strings.Contains(hrRead(t, rootFile), "url: "+s.origin["pkg-b"]+"\n      ref: "+s.branch) {
		t.Error("without --drop-covered the block keeps every entry")
	}

	s2 := hrScenario(t)
	rootFile = filepath.Join(s2.wt["root-app"], "pubspec.yaml")
	res := s2.run(t, "unlink-remote", s2.name, "--pin-dependency", "hub_pkg=hub-v1", "--drop-covered", "--json")
	res.requireCode(t, 0)
	var dropped domain.UnlinkRemoteResult
	decodeJSONInto(t, res.stdout, &dropped)
	if len(dropped.Dropped) != 1 || dropped.Dropped[0] != "pkg_b" {
		t.Fatalf("only pkg_b is covered: %+v", dropped)
	}
	got := hrRead(t, rootFile)
	if strings.Contains(got, "pkg_b:") && strings.Contains(got, "url: "+s2.origin["pkg-b"]+"\n      ref: "+s2.branch) {
		t.Errorf("the covered entry is gone:\n%s", got)
	}
	if !strings.Contains(got, "pkg_a:\n    git:\n      url: "+s2.origin["pkg-a"]+"\n      ref: "+s2.branch) {
		t.Errorf("the entry that is not covered stays in the block:\n%s", got)
	}
	if !strings.Contains(got, "# flutree:managed-begin "+s2.name) || !strings.Contains(got, "      ref: hub-v1\n      path: hubsub") {
		t.Errorf("the block stays and the hub is pinned:\n%s", got)
	}
	if edits := s2.run(t, "check-unlinked", s2.wt["root-app"]); edits.code != 1 {
		t.Errorf("a block is left, so check-unlinked still fails, got %d", edits.code)
	}
	// What is left unlinks normally.
	s2.run(t, "unlink-remote", s2.name).requireCode(t, 0)
	s2.run(t, "check-unlinked", s2.wt["root-app"]).requireCode(t, 0)

	// --drop-covered without --pin-dependency is an input error.
	s2.run(t, "unlink-remote", s2.name, "--drop-covered").requireCode(t, 2)
	// --offline cannot read the hub: everything is unverified and nothing is dropped.
	s3 := hrScenario(t)
	off := s3.run(t, "unlink-remote", s3.name, "--pin-dependency", "hub_pkg=hub-v1", "--drop-covered", "--offline", "--json")
	off.requireCode(t, 0)
	var unverified domain.UnlinkRemoteResult
	decodeJSONInto(t, off.stdout, &unverified)
	for _, c := range unverified.Covered {
		if c.Status != domain.CoverageUnverified {
			t.Errorf("offline nothing can be proven: %+v", c)
		}
	}
	if len(unverified.Dropped) != 0 {
		t.Errorf("unverified entries are never dropped: %v", unverified.Dropped)
	}
}

// E2E-03: the journey on F-HUB, hub tag and pin step included: link, push,
// merge and tag the package, release the hub, pin it in the root dropping what
// it covers, unlink the rest, check-unlinked passes.
func TestACC_E2E03_HubJourneyPinsTheHubTagAndLeavesTheRootUnlinked(t *testing.T) {
	s := hrScenario(t)
	linkRes := s.run(t, "link-remote", s.name, "--dry-run", "--json", "--offline")
	linkRes.requireCode(t, 0)

	s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--drop-covered").requireCode(t, 0)
	s.run(t, "unlink-remote", s.name).requireCode(t, 0)
	for repo := range s.wt {
		s.run(t, "check-unlinked", s.wt[repo]).requireCode(t, 0)
	}
	root := hrRead(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"))
	if !strings.Contains(root, "ref: hub-v1") || strings.Contains(root, "flutree:") {
		t.Errorf("the root pins the hub tag and holds no block:\n%s", root)
	}
	for _, repo := range []string{"pkg-a", "pkg-b"} {
		if got := hrRead(t, filepath.Join(s.wt[repo], "pubspec.yaml")); got != s.pubspec[repo] {
			t.Errorf("%s is byte-identical after the journey:\n%s", repo, got)
		}
	}
}

// Regression: unlink-remote without the new flags behaves as before.
func TestACC_UNL09_UnlinkWithoutPinDependencyKeepsItsJSON(t *testing.T) {
	s := hrScenario(t)
	res := s.run(t, "unlink-remote", s.name, "--json")
	res.requireCode(t, 0)
	for _, key := range []string{"pinned_dependencies", "covered", "dropped"} {
		if strings.Contains(res.stdout, key) {
			t.Errorf("%s only appears with --pin-dependency:\n%s", key, res.stdout)
		}
	}
	if got := hrRead(t, filepath.Join(s.wt["root-app"], "pubspec.yaml")); got != s.pubspec["root-app"] {
		t.Errorf("plain unlink is byte-identical:\n%s", got)
	}
}

// MCP: unlink_remote takes pin_dependency and drop_covered, and workspace_status
// returns the release plan.
func TestACC_UNL11_McpPinDependencyAndDropCovered(t *testing.T) {
	s := hrScenario(t)
	c := startMCPClient(t, s.root, s.env, false, nil)

	isErr, status := c.callTool("workspace_status", map[string]any{"name": s.name})
	if isErr || status["release_plan"] == nil {
		t.Fatalf("workspace_status carries release_plan with a hub: %v", status)
	}
	isErr, _ = c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true, "pin_dependency": map[string]any{"hub_pkg": "hub-v9"}})
	if !isErr {
		t.Fatal("a tag missing on origin must fail through MCP")
	}
	// J4: without confirm, needs_user_input carries the exact diff and checked state.
	_, pending := c.callTool("unlink_remote", map[string]any{"name": s.name, "pin_dependency": map[string]any{"hub_pkg": "hub-v1"}})
	pins, _ := pending["pinned_dependencies"].([]any)
	if len(pins) != 1 {
		t.Fatalf("needs_user_input lacks pinned_dependencies: %v", pending)
	}
	if pin, _ := pins[0].(map[string]any); pin["checked"] != true || !strings.Contains(fmt.Sprint(pin["diff"]), "+      ref: hub-v1") {
		t.Errorf("pending pin = %v", pin)
	}
	isErr, out := c.callTool("unlink_remote", map[string]any{"name": s.name, "confirm": true, "drop_covered": true, "pin_dependency": map[string]any{"hub_pkg": "hub-v1"}})
	if isErr {
		t.Fatalf("pin_dependency failed: %v", out)
	}
	dropped, _ := out["dropped"].([]any)
	if len(dropped) != 1 || dropped[0] != "pkg_b" || out["pinned_dependencies"] == nil || out["covered"] == nil {
		t.Errorf("pinned_dependencies/covered/dropped = %v", out)
	}
}

// UNL-09: a flow-style git mapping ({url: ..., ref: main, path: hubsub}) is
// pinned without losing the keys after ref: only the ref value changes.
func TestACC_UNL09_PinDependencyKeepsTheRestOfAFlowStyleGitMapping(t *testing.T) {
	s := hrScenario(t)
	rootFile := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	block := "  hub_pkg:\n    git:\n      url: " + s.hubOrigin + "\n      ref: main\n      path: hubsub\n"
	flow := "  hub_pkg:\n    git: {url: " + s.hubOrigin + ", ref: main, path: hubsub}  # pinned by hand\n"
	original := hrRead(t, rootFile)
	if !strings.Contains(original, block) {
		t.Fatalf("fixture changed, no block-style hub_pkg in:\n%s", original)
	}
	before := strings.Replace(original, block, flow, 1)
	writeFile(t, rootFile, before)

	res := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--json")
	res.requireCode(t, 0)
	want := strings.Replace(before, "ref: main, path: hubsub}", "ref: hub-v1, path: hubsub}", 1)
	if got := hrRead(t, rootFile); got != want {
		t.Errorf("only the ref value changes\n--- want\n%s\n--- got\n%s", want, got)
	}
}

// J4: the plan-only form of --pin-dependency (--non-interactive without --yes)
// lists only what it does, never unlinking, with the exact one-line diff and
// the checked state, in text and JSON; nothing is written.
func TestACC_UNL09_PinDependencyPlanShowsTheDiffAndNeverUnlinking(t *testing.T) {
	s := hrScenario(t)
	rootFile := filepath.Join(s.wt["root-app"], "pubspec.yaml")
	before := hrRead(t, rootFile)

	text := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--non-interactive")
	text.requireCode(t, 4)
	out := text.stdout + text.stderr
	for _, banned := range []string{"do not unlink", "unlinking", "remove the flutree managed block"} {
		if strings.Contains(out, banned) {
			t.Errorf("the plan mentions %q:\n%s", banned, out)
		}
	}
	for _, want := range []string{"edit the ref of hub_pkg in the root pubspec.yaml: main -> hub-v1", "report which managed overrides of the root the pinned ref covers", "diff of hub_pkg (checked on origin)", "-      ref: main", "+      ref: hub-v1"} {
		if !strings.Contains(out, want) {
			t.Errorf("the plan lacks %q:\n%s", want, out)
		}
	}

	js := s.run(t, "unlink-remote", s.name, "--pin-dependency", "hub_pkg=hub-v1", "--drop-covered", "--non-interactive", "--json")
	js.requireCode(t, 4)
	var plan struct {
		Actions            []string                              `json:"actions"`
		PinnedDependencies []domain.UnlinkRemotePinnedDependency `json:"pinned_dependencies"`
	}
	decodeJSONInto(t, js.stdout, &plan)
	if len(plan.PinnedDependencies) != 1 || !plan.PinnedDependencies[0].Checked || !strings.Contains(plan.PinnedDependencies[0].Diff, "+      ref: hub-v1") {
		t.Errorf("pinned_dependencies = %+v", plan.PinnedDependencies)
	}
	if !strings.Contains(strings.Join(plan.Actions, "\n"), "remove exactly the covered overrides from the managed block (--drop-covered)") {
		t.Errorf("actions = %v", plan.Actions)
	}
	if hrRead(t, rootFile) != before {
		t.Error("a plan writes nothing")
	}
}
