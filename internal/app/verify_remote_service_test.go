package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestTailOutputKeepsTheLastLines(t *testing.T) {
	lines := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		lines = append(lines, "line")
	}
	lines[99] = "last"
	tail, truncated := tailOutput(strings.Join(lines, "\n"))
	if !truncated || strings.Count(tail, "\n")+1 != verifyTailLines || !strings.HasSuffix(tail, "last") {
		t.Fatalf("tail truncated=%v lines=%d", truncated, strings.Count(tail, "\n")+1)
	}
	if short, truncated := tailOutput("a\nb\n"); truncated || short != "a\nb" {
		t.Fatalf("short output = %q truncated=%v", short, truncated)
	}
}

func TestClassifyVerifyFailure(t *testing.T) {
	cases := map[string]string{
		"fatal: Authentication failed for 'x'":          domain.VerifyKindCredentials,
		"git@host: Permission denied (publickey).":      domain.VerifyKindCredentials,
		"fatal: Could not resolve host: github.com":     domain.VerifyKindNetwork,
		"Because root depends on missing_pkg, failure.": "",
	}
	for output, want := range cases {
		if got := classifyVerifyFailure(output); got != want {
			t.Errorf("%q = %q, want %q", output, got, want)
		}
	}
}

func TestProjectSelectorResolvesRelativePathsFromTheRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "code", "app")
	if got, want := projectSelector(root, "../core"), filepath.Join(filepath.Dir(root), "core"); got != want {
		t.Errorf("= %q, want %q", got, want)
	}
	if got := projectSelector(root, "core"); got != "core" {
		t.Errorf("a bare name stays a name, got %q", got)
	}
}
