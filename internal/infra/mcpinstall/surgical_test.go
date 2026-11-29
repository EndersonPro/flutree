package mcpinstall_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
)

const (
	oldCmd = "/opt/homebrew/Cellar/flutree/1.0.0/bin/flutree"
	newCmd = "/opt/homebrew/bin/flutree"
)

func setCommandOf(t *testing.T, m mcpinstall.Merger, newCommand string) {
	t.Helper()
	c, ok := m.(mcpinstall.Client)
	if !ok {
		t.Fatalf("%s: not a Client", m.Name())
	}
	out, err := c.SetCommand(newCommand)
	if err != nil || out != mcpinstall.OutcomeConfigured {
		t.Fatalf("SetCommand = %v, %v", out, err)
	}
}

func writeAt(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readAt(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// requireOnlyCommandChanged checks that got equals original with exactly the
// old command bytes swapped for the new ones.
func requireOnlyCommandChanged(t *testing.T, original, got string) {
	t.Helper()
	if strings.Count(original, oldCmd) != 1 {
		t.Fatalf("fixture must hold the old command once:\n%s", original)
	}
	want := strings.Replace(original, oldCmd, newCmd, 1)
	if got != want {
		t.Fatalf("only the command may change.\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestSetCommand_JSONKeepsKeyOrderAndIndentation(t *testing.T) {
	cases := map[string]string{
		"two spaces":  "{\n  \"zeta\": 1,\n  \"mcpServers\": {\n    \"flutree\": {\n      \"args\": [\"mcp\", \"serve\"],\n      \"command\": \"" + oldCmd + "\",\n      \"type\": \"stdio\"\n    },\n    \"alpha\": {\"command\": \"a\"}\n  },\n  \"alpha\": [1,   2],\n  \"unicode\": \"caf\\u00e9 <&>\"\n}\n",
		"four spaces": "{\n    \"mcpServers\": {\n        \"zz\": {\"command\": \"z\"},\n        \"flutree\": {\n            \"command\": \"" + oldCmd + "\",\n            \"args\": [\"mcp\", \"serve\"]\n        }\n    },\n    \"a\": true\n}\n",
		"tabs":        "{\n\t\"mcpServers\": {\n\t\t\"flutree\": {\n\t\t\t\"command\": \"" + oldCmd + "\"\n\t\t}\n\t},\n\t\"b\": null\n}",
		"crlf":        "{\r\n  \"mcpServers\": {\r\n    \"flutree\": {\r\n      \"command\": \"" + oldCmd + "\"\r\n    }\r\n  }\r\n}\r\n",
		"compact":     "{\"b\":1,\"mcpServers\":{\"x\":{},\"flutree\":{\"command\":\"" + oldCmd + "\",\"args\":[\"mcp\",\"serve\"]}},\"a\":2}",
	}
	for name, original := range cases {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			p := writeCursor(t, home, original)
			setCommandOf(t, mcpinstall.NewCursorMerger(home), newCmd)
			requireOnlyCommandChanged(t, original, readAt(t, p))
		})
	}
}

func TestSetCommand_JSONIgnoresLookalikesInOtherServers(t *testing.T) {
	home := t.TempDir()
	original := "{\n  \"mcpServers\": {\n    \"other\": {\"command\": \"" + oldCmd + "\", \"note\": \"flutree\"},\n    \"flutree\": {\"command\": \"" + oldCmd + "\"}\n  }\n}\n"
	p := writeCursor(t, home, original)
	setCommandOf(t, mcpinstall.NewCursorMerger(home), newCmd)
	want := strings.Replace(original, "\"flutree\": {\"command\": \""+oldCmd, "\"flutree\": {\"command\": \""+newCmd, 1)
	if got := readAt(t, p); got != want {
		t.Fatalf("want:\n%s\ngot:\n%s", want, got)
	}
}

func TestSetCommand_JSONCKeepsCommentsAndTrailingCommas(t *testing.T) {
	cwd := t.TempDir()
	original := "{\n  // my servers\n  \"servers\": {\n    /* flutree */\n    \"flutree\": {\n      \"command\": \"" + oldCmd + "\", // keep\n      \"args\": [\"mcp\", \"serve\"],\n    },\n  },\n}\n"
	m := mcpinstall.NewVSCodeMerger(t.TempDir())
	scoped, _ := m.WithScope(mcpinstall.ScopeProject, cwd)
	pp := scoped.ConfigPath()
	writeAt(t, pp, original)
	out, err := scoped.SetCommand(newCmd)
	if err != nil || out != mcpinstall.OutcomeConfigured {
		t.Fatalf("SetCommand = %v, %v", out, err)
	}
	requireOnlyCommandChanged(t, original, readAt(t, pp))
}

func TestSetCommand_ClaudeKeepsOriginalBytes(t *testing.T) {
	home := t.TempDir()
	original := "{\n    \"numStartups\": 7,\n    \"mcpServers\": {\n        \"flutree\": {\n            \"type\": \"stdio\",\n            \"command\": \"" + oldCmd + "\",\n            \"args\": [\"mcp\", \"serve\"]\n        }\n    },\n    \"aaa\": {}\n}\n"
	p := filepath.Join(home, ".claude.json")
	writeAt(t, p, original)
	setCommandOf(t, mcpinstall.NewClaudeMerger(home), newCmd)
	requireOnlyCommandChanged(t, original, readAt(t, p))
}

func TestSetCommand_OpenCodeKeepsOriginalBytes(t *testing.T) {
	layouts := map[string]string{
		"mcp.<name>":    "{\n\t\"theme\": \"x\",\n\t\"mcp\": {\n\t\t\"flutree\": {\n\t\t\t\"enabled\": true,\n\t\t\t\"command\": [\"" + oldCmd + "\", \"mcp\", \"serve\"],\n\t\t\t\"type\": \"local\"\n\t\t}\n\t},\n\t\"a\": 1\n}\n",
		"mcp.servers.x": "{\n    \"mcp\": {\n        \"servers\": {\n            \"flutree\": {\"type\": \"local\", \"command\": [\"" + oldCmd + "\", \"mcp\", \"serve\"]}\n        }\n    }\n}\n",
		"with comment":  "{\n  // keep me\n  \"mcp\": {\n    \"flutree\": {\"command\": [\"" + oldCmd + "\", \"mcp\", \"serve\"], \"type\": \"local\"}\n  }\n}\n",
	}
	for name, original := range layouts {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			p := filepath.Join(home, ".config", "opencode", "opencode.json")
			writeAt(t, p, original)
			setCommandOf(t, mcpinstall.NewOpenCodeMerger(home), newCmd)
			requireOnlyCommandChanged(t, original, readAt(t, p))
		})
	}
}

func TestSetCommand_CodexKeepsOriginalBytes(t *testing.T) {
	cases := map[string]string{
		"table":                         "# my codex config\nmodel = \"gpt-5\"\n\n[mcp_servers.other]\ncommand = \"/bin/other\"\nargs = [\"x\"]\n\n[mcp_servers.flutree]\n# the flutree server\nargs = [\"mcp\", \"serve\"]\ncommand = \"" + oldCmd + "\"  # pinned\nenv = { A = \"1\" }\n\n[projects.\"/tmp/x\"]\ntrust_level = \"trusted\"\n",
		"crlf":                          "model = \"gpt-5\"\r\n\r\n[mcp_servers.flutree]\r\ncommand = \"" + oldCmd + "\"\r\nargs = [\"mcp\", \"serve\"]\r\n",
		"quoted key and literal string": "[mcp_servers.\"flutree\"]\ncommand = '" + oldCmd + "'\nargs = [\"mcp\", \"serve\"]\n",
	}
	for name, original := range cases {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			p := filepath.Join(home, ".codex", "config.toml")
			writeAt(t, p, original)
			setCommandOf(t, mcpinstall.NewCodexMerger(home), newCmd)
			requireOnlyCommandChanged(t, original, readAt(t, p))
		})
	}
}

func TestApplyFix_CommentedConfigKeepsItsComments(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	stable := executableStub(t)
	tp := filepath.Join(cwd, ".codex", "config.toml")
	writeAt(t, tp, "# keep this\n[mcp_servers.flutree]\ncommand = \"/gone/flutree\"\n")
	inst := mcpinstall.NewInstaller([]mcpinstall.Merger{mcpinstall.NewCodexMerger(home)}, mcpinstall.ExecResolver("/x"))
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := mcpinstall.Options{Scope: mcpinstall.ScopeProject, Cwd: cwd}
	plan, _ := inst.PlanFix(opts, stable)
	if len(plan) != 1 {
		t.Fatalf("expected a plan: %+v", plan)
	}
	res := inst.ApplyFix(opts, plan)
	if res[0].Status != mcpinstall.OutcomeConfigured {
		t.Fatalf("a commented config is edited in place: %+v", res)
	}
	got := readAt(t, tp)
	if !strings.HasPrefix(got, "# keep this\n[mcp_servers.flutree]\ncommand = ") {
		t.Fatalf("comment must survive:\n%s", got)
	}
	// The path is a TOML basic string: backslashes are escaped on Windows, so
	// compare the decoded value, not the raw text.
	requireTOMLCommand(t, got, stable)
}

func TestSetCommand_CodexWritesBackslashPathsAsValidTOML(t *testing.T) {
	winCmd := `C:\Users\me\AppData\Local\flutree\flutree.exe`
	original := "# keep this\n[mcp_servers.flutree]\ncommand = \"" + oldCmd + "\"\nargs = [\"mcp\", \"serve\"]\n"
	home := t.TempDir()
	p := filepath.Join(home, ".codex", "config.toml")
	writeAt(t, p, original)
	setCommandOf(t, mcpinstall.NewCodexMerger(home), winCmd)
	got := readAt(t, p)
	if !strings.HasPrefix(got, "# keep this\n") {
		t.Fatalf("comment must survive:\n%s", got)
	}
	requireTOMLCommand(t, got, winCmd)
}

// requireTOMLCommand parses doc as TOML and checks the flutree server command.
func requireTOMLCommand(t *testing.T, doc, want string) {
	t.Helper()
	var parsed struct {
		Servers map[string]struct {
			Command string `toml:"command"`
		} `toml:"mcp_servers"`
	}
	if err := toml.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("config is not valid TOML: %v\n%s", err, doc)
	}
	if got := parsed.Servers["flutree"].Command; got != want {
		t.Fatalf("command = %q, want %q\n%s", got, want, doc)
	}
}
