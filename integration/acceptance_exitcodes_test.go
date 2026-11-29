//go:build !windows

package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// EXIT: the documented process exit codes are the real ones. A precondition
// refusal exits 1 (only the `input` category exits 2) and carries
// category=precondition in the JSON error; only `sync` has a real exit 3.
func accExitCategory(t *testing.T, res e2eResult) (string, float64) {
	t.Helper()
	env := accRmvObject(t, res.stderr)
	e := accRmvMap(t, env["error"], "error")
	category, _ := e["category"].(string)
	code, _ := e["code"].(float64)
	return category, code
}

func TestACC_EXIT01_UnlinkRemoteOnAnEditedBlockExitsOneWithAPreconditionError(t *testing.T) {
	s := newAccLinkScenario(t)
	s.pushAll(t)
	s.link(t)
	accRegEditSums(t, s, "root-app", "# flutree:sum zzzzzzzz not-a-hash")

	res := s.run(t, "unlink-remote", s.name, "--json")
	res.requireCode(t, 1)
	if category, code := accExitCategory(t, res); category != "precondition" || code != 1 {
		t.Errorf("error category/code = %q/%v, want precondition/1:\n%s", category, code, res.stderr)
	}
}

func TestACC_EXIT01_RemoveRepoOnDirtyWorkExitsOneWithAPreconditionError(t *testing.T) {
	s := accRmvUnlinked(t)
	writeFile(t, filepath.Join(s.wt["pkg-a"], "scratch.txt"), "unsaved work\n")

	res := s.run(t, "remove-repo", s.name, "--repo", "pkg-a", "--yes", "--json")
	res.requireCode(t, 1)
	if category, code := accExitCategory(t, res); category != "precondition" || code != 1 {
		t.Errorf("error category/code = %q/%v, want precondition/1:\n%s", category, code, res.stderr)
	}
}

// The docs must say what the tests above observe: no refusal "exits 3".
func TestACC_EXIT01_DocsStateTheRealExitCodes(t *testing.T) {
	for _, doc := range []string{"README.md", "docs/usage.md", "docs/mcp.md", "docs/MIGRATION.md"} {
		b, err := os.ReadFile(filepath.Join(projectRoot(t), doc))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for _, line := range strings.Split(text, "\n") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "unlink-remote") && (strings.Contains(lower, "exits `3`") || strings.Contains(lower, "exit `3`")) {
				t.Errorf("%s says unlink-remote exits 3, but a precondition refusal exits 1: %s", doc, line)
			}
		}
	}
	readme, _ := os.ReadFile(filepath.Join(projectRoot(t), "README.md"))
	if !strings.Contains(string(readme), "only `sync`, when a repository was skipped") {
		t.Error("README must say that only sync exits 3")
	}
}
