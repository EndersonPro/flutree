//go:build !windows

package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Regression probes of the independent verifier of the acceptance decisions
// (odd/tasks/acceptance-catalog.md, L20) and the corrections they led to.
// Helpers are prefixed accReg; the scenarios come from the other acceptance
// files.

// accRegUnlinkJSON runs unlink-remote --json and decodes the document.
func accRegUnlinkJSON(t *testing.T, s *linkScenario, args ...string) (e2eResult, map[string]any) {
	t.Helper()
	res := s.run(t, append([]string{"unlink-remote", s.name, "--json"}, args...)...)
	var doc map[string]any
	if res.code == 0 {
		decodeJSONInto(t, res.stdout, &doc)
	}
	return res, doc
}

func accRegWarnings(doc map[string]any) string {
	var all []string
	if list, ok := doc["warnings"].([]any); ok {
		for _, w := range list {
			all = append(all, w.(string))
		}
	}
	return strings.Join(all, "\n")
}

// UNL-04: --pin <package>=<tag-or-ref>: a branch that exists on origin is
// accepted, like a tag.
func TestACC_UNL04_PinAcceptsABranchThatExistsOnOrigin(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	res, doc := accRegUnlinkJSON(t, s, "--pin", "pkg_a="+s.branch)
	res.requireCode(t, 0)
	if doc["remote_checked"] != true {
		t.Errorf("a branch pin is checked on origin: %v", doc["remote_checked"])
	}
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "ref: "+s.branch) {
		t.Errorf("the branch pin was written:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}
	pins, _ := doc["pins"].([]any)
	if len(pins) != 1 {
		t.Fatalf("one pin is reported: %v", doc["pins"])
	}
	if pin := pins[0].(map[string]any); pin["package"] != "pkg_a" || pin["kind"] != "branch" || pin["checked"] != true {
		t.Errorf("pin = %v", pin)
	}
}

// A full commit sha cannot be asked from origin with ls-remote: it is accepted
// with a warning, and reported per pin as not checked.
func TestACC_UNL04_PinAcceptsAShaWithAWarningThatItWasNotChecked(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	sha := strings.TrimSpace(runGit(t, s.wt["pkg-a"], "rev-parse", "HEAD"))
	res, doc := accRegUnlinkJSON(t, s, "--pin", "pkg_a="+sha)
	res.requireCode(t, 0)
	if !strings.Contains(s.read(t, "root-app", "pubspec.yaml"), "ref: "+sha) {
		t.Errorf("the sha pin was written:\n%s", s.read(t, "root-app", "pubspec.yaml"))
	}
	if w := accRegWarnings(doc); !strings.Contains(w, sha) || !strings.Contains(w, "not checked") {
		t.Errorf("a sha pin warns that it was not checked: %q", w)
	}
	pins, _ := doc["pins"].([]any)
	if len(pins) != 1 {
		t.Fatalf("one pin is reported: %v", doc["pins"])
	}
	if pin := pins[0].(map[string]any); pin["kind"] != "sha" || pin["checked"] != false {
		t.Errorf("pin = %v", pin)
	}
}

// A ref that is neither a tag nor a branch of origin is refused writing
// nothing, and the message says "ref" (not "tag").
func TestACC_UNL04_PinRefusesARefOriginDoesNotHave(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	before := accLifeSnapshot(t, s)
	res := s.run(t, "unlink-remote", s.name, "--pin", "pkg_a=no-such-ref")
	if res.code == 0 {
		t.Fatalf("a ref origin does not have must fail:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "Ref 'no-such-ref'") || strings.Contains(res.stderr, "Tag 'no-such-ref'") {
		t.Errorf("the message says ref, not tag:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "missing ref", before, accLifeSnapshot(t, s))
}

// remote_checked is true only when origin was asked: without --pin nothing was
// checked, so it is false and there is no warning (offline keeps its warning
// only when there is something to pin).
func TestACC_UNL04_RemoteCheckedIsFalseWhenNothingWasChecked(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	res, doc := accRegUnlinkJSON(t, s)
	res.requireCode(t, 0)
	if doc["remote_checked"] != false {
		t.Errorf("no --pin: nothing was checked, remote_checked = %v", doc["remote_checked"])
	}
	if w := accRegWarnings(doc); w != "" {
		t.Errorf("nothing to warn about without a pin: %q", w)
	}
	if _, has := doc["pins"]; has {
		t.Errorf("no pins, no pins field: %v", doc["pins"])
	}

	s2 := newAccLinkScenario(t)
	s2.pushAll(t)
	accUnlTag(t, s2, "pkg-a", "v1.0.0")
	s2.link(t)
	res, doc = accRegUnlinkJSON(t, s2, "--pin", "pkg_a=v1.0.0")
	res.requireCode(t, 0)
	if doc["remote_checked"] != true {
		t.Errorf("a checked tag pin: remote_checked = %v", doc["remote_checked"])
	}
}

// accRegEditSums rewrites every "# flutree:sum" line of the pubspec of repo.
func accRegEditSums(t *testing.T, s *linkScenario, repo, replacement string) {
	t.Helper()
	path := filepath.Join(s.wt[repo], "pubspec.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	edited := false
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if strings.Contains(line, "# flutree:sum") {
			indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
			line = indent + replacement + "\n"
			edited = true
		}
		out = append(out, line)
	}
	if !edited {
		t.Fatalf("%s has no sum line:\n%s", repo, b)
	}
	writeFile(t, path, strings.Join(out, ""))
}

// UNL-03: when the checksum lines themselves were edited, the refusal says so
// instead of listing every line of the block as changed; a real edit next to
// it is still listed. Nothing is touched, and --force removes the block.
func TestACC_UNL03_TamperedChecksumLineIsReportedAsSuch(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	accRegEditSums(t, s, "root-app", "# flutree:sum zzzzzzzz not-a-hash")
	before := accLifeSnapshot(t, s)

	res := s.run(t, "unlink-remote", s.name)
	if res.code == 0 {
		t.Fatalf("a block with edited checksum lines must stop unlink-remote:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "checksum lines were edited") || !strings.Contains(res.stderr, "--force") {
		t.Errorf("the refusal says the checksum lines were edited:\n%s", res.stderr)
	}
	if strings.Contains(res.stderr, "changed or added") {
		t.Errorf("no block line was edited, none may be listed:\n%s", res.stderr)
	}
	accLifeRequireSameSnapshot(t, "tampered sums", before, accLifeSnapshot(t, s))

	s.run(t, "unlink-remote", s.name, "--force").requireCode(t, 0)
	if got := s.read(t, "root-app", "pubspec.yaml"); strings.Contains(got, "flutree:") {
		t.Errorf("--force removes the block:\n%s", got)
	}

	// One hash garbled in place plus a real edit: the checksum edit is
	// reported, and so is the edited line, and only that one.
	g := newAccLinkScenario(t)
	g.pushAll(t)
	g.link(t)
	path := filepath.Join(g.wt["root-app"], "pubspec.yaml")
	raw, _ := os.ReadFile(path)
	sumAt := strings.Index(string(raw), "# flutree:sum ") + len("# flutree:sum ")
	writeFile(t, path, string(raw[:sumAt])+"zzzzzzzz"+string(raw[sumAt+8:]))
	accUnlEdit(t, g, "root-app", "ref: "+g.branch, "ref: hacked-by-hand")
	res = g.run(t, "unlink-remote", g.name)
	if res.code == 0 {
		t.Fatal("must refuse")
	}
	if !strings.Contains(res.stderr, "checksum lines were edited") || !strings.Contains(res.stderr, "ref: hacked-by-hand") {
		t.Errorf("both the checksum edit and the real edit are reported:\n%s", res.stderr)
	}
	if n := strings.Count(res.stderr, "changed or added"); n != 1 {
		t.Errorf("exactly the one edited line is listed, got %d:\n%s", n, res.stderr)
	}
}
