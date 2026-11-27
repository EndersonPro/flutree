//go:build !windows

// Not built on Windows: uses symlinks and cli_contract_test.go helpers (PTY, sh scripts).

package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// brewLayout simulates a Homebrew install: the real binary lives in a versioned
// Cellar directory and bin/flutree is a symlink to it, with bin/ on PATH.
type brewLayout struct {
	home   string
	bin    string // <root>/bin
	cellar string // versioned binary path
	shim   string // <root>/bin/flutree (symlink)
	env    []string
}

func newBrewLayout(t *testing.T) brewLayout {
	t.Helper()
	root := realPath(t, t.TempDir())
	home := realPath(t, t.TempDir())
	cellarDir := filepath.Join(root, "Cellar", "flutree", "9.9.9", "bin")
	mustMkdir(t, cellarDir)
	mustMkdir(t, filepath.Join(root, "bin"))
	data, err := os.ReadFile(buildCLI(t))
	if err != nil {
		t.Fatal(err)
	}
	cellar := filepath.Join(cellarDir, "flutree")
	if err := os.WriteFile(cellar, data, 0o755); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(root, "bin", "flutree")
	if err := os.Symlink(cellar, shim); err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, filepath.Join(home, ".cursor"))
	return brewLayout{
		home: home, bin: filepath.Join(root, "bin"), cellar: cellar, shim: shim,
		env: testEnvWithPath(home, filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH")),
	}
}

func (b brewLayout) run(t *testing.T, args ...string) e2eResult {
	t.Helper()
	return runE2EWith(t, b.shim, b.home, b.env, args...)
}

func (b brewLayout) cursorFile() string { return filepath.Join(b.home, ".cursor", "mcp.json") }

func cursorCommand(t *testing.T, file string) string {
	t.Helper()
	cfg := readJSON(t, file)
	servers, _ := cfg["mcpServers"].(map[string]any)
	e, _ := servers["flutree"].(map[string]any)
	cmd, _ := e["command"].(string)
	return cmd
}

func TestStablePathInstallWritesShimNotCellar(t *testing.T) {
	b := newBrewLayout(t)
	res := b.run(t, "mcp", "install", "--client", "cursor")
	res.requireCode(t, 0)
	got := cursorCommand(t, b.cursorFile())
	if got != b.shim {
		t.Fatalf("command = %q, want stable shim %q (not the Cellar path %q)", got, b.shim, b.cellar)
	}
}

func TestStablePathInstallDryRunShowsAvoidedPath(t *testing.T) {
	b := newBrewLayout(t)
	res := b.run(t, "mcp", "install", "--client", "cursor", "--dry-run")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, b.shim) {
		t.Fatalf("dry run should show the stable path %q:\n%s", b.shim, res.stdout)
	}
	if !strings.Contains(res.stdout, "avoided versioned path "+b.cellar) {
		t.Fatalf("dry run should name the avoided versioned path %q:\n%s", b.cellar, res.stdout)
	}
	if exists(b.cursorFile()) {
		t.Fatal("dry run must not write the config")
	}
}

func seedVersionedCursor(t *testing.T, b brewLayout, command string) {
	t.Helper()
	mustWrite(t, b.cursorFile(), `{"mcpServers":{"other":{"command":"/usr/bin/other","args":["x"]},"flutree":{"type":"stdio","command":"`+command+`","args":["mcp","serve"]}},"theme":"dark"}`)
}

func TestStablePathDoctorWarnsOnVersionedEntry(t *testing.T) {
	b := newBrewLayout(t)
	seedVersionedCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "doctor", "--client", "cursor")
	if !strings.Contains(res.stdout, "[WARN] cursor: entry points to a versioned path "+b.cellar+"; it breaks on upgrade (run 'flutree mcp doctor --fix' or 'flutree mcp install --force')") {
		t.Fatalf("missing versioned warning:\n%s\nstderr:\n%s", res.stdout, res.stderr)
	}
	js := b.run(t, "mcp", "doctor", "--client", "cursor", "--json")
	if !strings.Contains(js.stdout, `"versioned": true`) {
		t.Fatalf("--json should carry versioned=true:\n%s", js.stdout)
	}
}

func TestStablePathDoctorFixRewritesCommandOnly(t *testing.T) {
	b := newBrewLayout(t)
	seedVersionedCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--yes")
	res.requireCode(t, 0)
	cfg := readJSON(t, b.cursorFile())
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
	servers := cfg["mcpServers"].(map[string]any)
	other, ok := servers["other"].(map[string]any)
	if !ok || other["command"] != "/usr/bin/other" {
		t.Fatalf("other server must be untouched: %v", servers)
	}
	if cfg["theme"] != "dark" {
		t.Fatalf("unrelated keys must be preserved: %v", cfg)
	}
	if strings.Contains(res.stdout, "[WARN] cursor: entry points to a versioned path") {
		t.Fatalf("no versioned warning expected after the fix:\n%s", res.stdout)
	}
}

func TestStablePathDoctorFixRefusesWithoutYesNonInteractive(t *testing.T) {
	b := newBrewLayout(t)
	seedVersionedCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--non-interactive")
	if res.code != 2 {
		t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", res.code, res.stdout, res.stderr)
	}
	if got := cursorCommand(t, b.cursorFile()); got != b.cellar {
		t.Fatalf("config must be unchanged, command = %q", got)
	}
}

func TestStablePathDoctorFixRepairsDeletedVersionedPath(t *testing.T) {
	b := newBrewLayout(t)
	gone := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(b.cellar))), "2.0.0", "bin", "flutree")
	seedVersionedCursor(t, b, gone)
	res := b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--yes")
	res.requireCode(t, 0)
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
}

func TestStablePathDoctorFixRefusesCommentedJSONCWithoutForce(t *testing.T) {
	b := newBrewLayout(t)
	vscode := filepath.Join(appDir(b.home, "Code"), "User", "mcp.json")
	mustWrite(t, vscode, "{\n  // my servers\n  \"servers\": {\"flutree\": {\"type\":\"stdio\",\"command\":\""+b.cellar+"\",\"args\":[\"mcp\",\"serve\"]}}\n}\n")
	res := b.run(t, "mcp", "doctor", "--client", "vscode", "--fix", "--yes")
	if res.code == 0 {
		t.Fatalf("commented JSONC must be refused without --force:\n%s", res.stdout)
	}
	data, _ := os.ReadFile(vscode)
	if !strings.Contains(string(data), "// my servers") {
		t.Fatalf("file must be untouched:\n%s", data)
	}
	forced := b.run(t, "mcp", "doctor", "--client", "vscode", "--fix", "--yes", "--force")
	forced.requireCode(t, 0)
	data, _ = os.ReadFile(vscode)
	if !strings.Contains(string(data), b.shim) {
		t.Fatalf("--force should rewrite to the stable path:\n%s", data)
	}
}

// runE2EWith runs bin (not the shared build) so tests can exercise a binary
// reached through a symlink.
func runE2EWith(t *testing.T, bin, cwd string, env []string, args ...string) e2eResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %s %v: %v", bin, args, err)
		}
		code = exitErr.ExitCode()
	}
	return e2eResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// assertJSONEntryKept checks that only the command of entry changed: every
// other field equals want, and args stays ["mcp","serve"] where present.
func assertFieldsKept(t *testing.T, entry map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		got, _ := json.Marshal(entry[k])
		exp, _ := json.Marshal(v)
		if string(got) != string(exp) {
			t.Fatalf("field %q = %s, want %s (entry: %v)", k, got, exp, entry)
		}
	}
}

func TestStablePathDoctorFixPreservesExtraFieldsCursor(t *testing.T) {
	b := newBrewLayout(t)
	mustWrite(t, b.cursorFile(), `{"mcpServers":{"other":{"command":"/usr/bin/other","env":{"A":"1"}},"flutree":{"type":"stdio","command":"`+b.cellar+`","args":["mcp","serve"],"env":{"TOKEN":"abc"},"cwd":"/work","timeout":30,"disabled":false}}}`)
	b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--yes").requireCode(t, 0)
	servers := readJSON(t, b.cursorFile())["mcpServers"].(map[string]any)
	e := servers["flutree"].(map[string]any)
	if e["command"] != b.shim {
		t.Fatalf("command = %v, want %q", e["command"], b.shim)
	}
	assertFieldsKept(t, e, map[string]any{
		"type": "stdio", "args": []any{"mcp", "serve"}, "env": map[string]any{"TOKEN": "abc"},
		"cwd": "/work", "timeout": float64(30), "disabled": false,
	})
	assertFieldsKept(t, servers["other"].(map[string]any), map[string]any{
		"command": "/usr/bin/other", "env": map[string]any{"A": "1"},
	})
}

func TestStablePathDoctorFixPreservesExtraFieldsOpenCode(t *testing.T) {
	cases := map[string]string{
		"v2":     `{"mcp":{"servers":{"other":{"type":"local","command":["/usr/bin/other"]},"flutree":{"type":"local","command":["CMD","mcp","serve"],"environment":{"TOKEN":"abc"},"timeout":5000}}}}`,
		"legacy": `{"mcp":{"other":{"type":"local","command":["/usr/bin/other"],"enabled":true},"flutree":{"type":"local","command":["CMD","mcp","serve"],"enabled":true,"environment":{"TOKEN":"abc"},"timeout":5000}}}`,
	}
	for name, tmpl := range cases {
		t.Run(name, func(t *testing.T) {
			b := newBrewLayout(t)
			file := filepath.Join(b.home, ".config", "opencode", "opencode.json")
			mustWrite(t, file, strings.ReplaceAll(tmpl, "CMD", b.cellar))
			b.run(t, "mcp", "doctor", "--client", "opencode", "--fix", "--yes").requireCode(t, 0)
			mcp := readJSON(t, file)["mcp"].(map[string]any)
			holder := mcp
			if name == "v2" {
				holder = mcp["servers"].(map[string]any)
			}
			e := holder["flutree"].(map[string]any)
			assertFieldsKept(t, e, map[string]any{
				"type": "local", "command": []any{b.shim, "mcp", "serve"},
				"environment": map[string]any{"TOKEN": "abc"}, "timeout": float64(5000),
			})
			assertFieldsKept(t, holder["other"].(map[string]any), map[string]any{
				"type": "local", "command": []any{"/usr/bin/other"},
			})
		})
	}
}

func TestStablePathDoctorFixPreservesExtraFieldsCodex(t *testing.T) {
	b := newBrewLayout(t)
	file := filepath.Join(b.home, ".codex", "config.toml")
	mustWrite(t, file, "model = \"gpt\"\n\n[mcp_servers.other]\ncommand = \"/usr/bin/other\"\n\n[mcp_servers.flutree]\ncommand = \""+b.cellar+"\"\nargs = [\"mcp\", \"serve\"]\nstartup_timeout_sec = 20\n\n[mcp_servers.flutree.env]\nTOKEN = \"abc\"\n")
	b.run(t, "mcp", "doctor", "--client", "codex", "--fix", "--yes").requireCode(t, 0)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := toml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	servers := cfg["mcp_servers"].(map[string]any)
	e := servers["flutree"].(map[string]any)
	assertFieldsKept(t, e, map[string]any{
		"command": b.shim, "args": []any{"mcp", "serve"}, "startup_timeout_sec": float64(20),
		"env": map[string]any{"TOKEN": "abc"},
	})
	assertFieldsKept(t, servers["other"].(map[string]any), map[string]any{"command": "/usr/bin/other"})
	if cfg["model"] != "gpt" {
		t.Fatalf("unrelated keys must be preserved: %v", cfg)
	}
}
