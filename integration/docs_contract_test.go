package integration_test

import (
	"github.com/EndersonPro/flutree/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallDocsIncludeBrewAndGoLocalFlow(t *testing.T) {
	root := projectRoot(t)
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	usage, err := os.ReadFile(filepath.Join(root, "docs", "usage.md"))
	if err != nil {
		t.Fatal(err)
	}

	required := []string{
		"brew tap EndersonPro/flutree",
		"brew install EndersonPro/flutree/flutree",
		"go build -o ./flutree ./cmd/flutree",
		"go test ./...",
	}
	for _, token := range required {
		if !strings.Contains(string(readme), token) && !strings.Contains(string(usage), token) {
			t.Fatalf("expected token %q in README or usage docs", token)
		}
	}
}

func TestArchitectureDocReflectsGoLayout(t *testing.T) {
	root := projectRoot(t)
	content, err := os.ReadFile(filepath.Join(root, "docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	required := []string{
		"cmd/flutree",
		"internal/domain",
		"internal/infra",
		"internal/app",
	}
	for _, token := range required {
		if !strings.Contains(text, token) {
			t.Fatalf("architecture doc missing token %q", token)
		}
	}
}

// The CI snippets live once in Go (domain.CISnippet); the docs embed the same text.
func TestDocsEmbedTheCISnippetsAndMarkerContract(t *testing.T) {
	root := projectRoot(t)
	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(content), "\r\n", "\n")
	}
	usage, readme := read("docs/usage.md"), read("README.md")
	for _, kind := range domain.CISnippetKinds {
		snippet, err := domain.CISnippet(kind)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(usage, snippet) {
			t.Errorf("docs/usage.md must embed the %s snippet exactly", kind)
		}
	}
	sh, _ := domain.CISnippet(domain.CISnippetSh)
	if !strings.Contains(readme, sh) {
		t.Error("README.md must embed the sh snippet exactly")
	}
	for _, want := range []string{"Managed block marker contract v1", "# flutree:managed-begin <workspace>", "# flutree:managed-end", "breaking change"} {
		if !strings.Contains(usage, want) {
			t.Errorf("docs/usage.md lacks %q", want)
		}
	}
	if domain.ManagedBlockBegin != "# flutree:managed-begin" || domain.ManagedBlockEnd != "# flutree:managed-end" || domain.ManagedBlockContract != "v1" {
		t.Errorf("the marker contract v1 changed: %q %q %q (a breaking change: bump the version and document it)",
			domain.ManagedBlockBegin, domain.ManagedBlockEnd, domain.ManagedBlockContract)
	}
}
