package integration_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// buildWithVersion builds pkg into dir/name with main.version set to version.
func buildWithVersion(t *testing.T, pkg, out, version string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", out, pkg)
	cmd.Dir = projectRoot(t)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, b)
	}
}

// liveMCP is one running `mcp serve` the test keeps talking to.
type liveMCP struct {
	t      *testing.T
	stdin  io.WriteCloser
	lines  chan string
	nextID int
}

func startLiveMCP(t *testing.T, binary string, env []string) *liveMCP {
	t.Helper()
	cmd := exec.Command(binary, "mcp", "serve")
	cmd.Dir = t.TempDir()
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	m := &liveMCP{t: t, stdin: stdin, lines: lines, nextID: 1}
	m.request("initialize", map[string]any{
		"protocolVersion": "2024-11-05", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "e2e", "version": "0.0.1"},
	})
	return m
}

func (m *liveMCP) request(method string, params any) json.RawMessage {
	m.t.Helper()
	id := m.nextID
	m.nextID++
	body, _ := json.Marshal(params)
	if _, err := fmt.Fprintf(m.stdin, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+"\n", id, method, body); err != nil {
		m.t.Fatal(err)
	}
	deadline := time.After(20 * time.Second)
	for {
		select {
		case line, ok := <-m.lines:
			if !ok {
				m.t.Fatalf("server closed before answering %s", method)
			}
			var frame struct {
				ID     float64         `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if json.Unmarshal([]byte(line), &frame) == nil && int(frame.ID) == id {
				return frame.Result
			}
		case <-deadline:
			m.t.Fatalf("no answer to %s", method)
		}
	}
}

type liveToolResult struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent map[string]any `json:"structuredContent"`
	IsError           bool           `json:"isError"`
}

func (m *liveMCP) callTool(name string, args map[string]any) liveToolResult {
	m.t.Helper()
	raw := m.request("tools/call", map[string]any{"name": name, "arguments": args})
	var res liveToolResult
	if err := json.Unmarshal(raw, &res); err != nil {
		m.t.Fatalf("bad tool result: %v\n%s", err, raw)
	}
	return res
}

func (r liveToolResult) allText() string {
	var b strings.Builder
	for _, c := range r.Content {
		b.WriteString(c.Text + "\n")
	}
	return b.String()
}

// replaceBinary swaps the file at path for the one at src without writing into
// the running image (works for a running executable on Linux, macOS and Windows).
func replaceBinary(t *testing.T, path, src string) {
	t.Helper()
	// Each swap moves the current file aside under a new name: on Windows the
	// first aside copy is the running server's image and cannot be replaced.
	aside, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".old-*")
	if err != nil {
		t.Fatal(err)
	}
	aside.Close()
	if err := os.Remove(aside.Name()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, aside.Name()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func driftEnv(t *testing.T, ttl string) []string {
	return append(testEnv(t.TempDir()), "FLUTREE_MCP_VERSION_CHECK_TTL="+ttl)
}

// TestACC_MCP06_UpgradeUnderARunningServerWarnsOnTheNextToolCall upgrades the
// binary a client launched while its server keeps running: the next tool call
// carries server_outdated, and the call itself still works.
func TestACC_MCP06_UpgradeUnderARunningServerWarnsOnTheNextToolCall(t *testing.T) {
	dir := realPath(t, t.TempDir())
	bin := filepath.Join(dir, flutreeBinaryName())
	buildWithVersion(t, "./cmd/flutree", bin, "1.0.0")
	fake := filepath.Join(realPath(t, t.TempDir()), flutreeBinaryName())
	buildWithVersion(t, "./integration/testdata/fakeversion", fake, "1.1.0")

	srv := startLiveMCP(t, bin, driftEnv(t, "0s"))

	before := srv.callTool("get_version", nil)
	if before.IsError || !strings.Contains(before.allText(), "1.0.0") {
		t.Fatalf("get_version before upgrade: %s", before.allText())
	}
	if _, ok := before.StructuredContent["server_outdated"]; ok || strings.Contains(before.allText(), "server_outdated") {
		t.Fatalf("no warning expected while versions match: %s", before.allText())
	}

	replaceBinary(t, bin, fake)

	after := srv.callTool("get_version", nil)
	if after.IsError || !strings.Contains(after.allText(), "1.0.0") {
		t.Fatalf("the tool call itself must keep working: %s", after.allText())
	}
	warn, _ := after.StructuredContent["server_outdated"].(map[string]any)
	if warn["running"] != "1.0.0" || warn["installed"] != "1.1.0" || warn["hint"] != "restart the MCP client to load the new tools" {
		t.Fatalf("server_outdated = %v, want running 1.0.0, installed 1.1.0 and the restart hint", after.StructuredContent)
	}
	if !strings.Contains(after.allText(), "server_outdated") || !strings.Contains(after.allText(), "restart the MCP client") {
		t.Fatalf("a visible text line must carry the warning: %s", after.allText())
	}
	// The JSON the tool returns carries the field too.
	var obj map[string]any
	if err := json.Unmarshal([]byte(after.Content[0].Text), &obj); err != nil || obj["server_outdated"] == nil {
		t.Fatalf("first text block should be the JSON result with server_outdated: %v %s", err, after.Content[0].Text)
	}

	// Another tool gets it too, and an error result is not turned into a failure.
	list := srv.callTool("list_config", nil)
	if _, ok := list.StructuredContent["server_outdated"]; !ok {
		t.Fatalf("every tool result carries the warning: %s", list.allText())
	}
}

func TestACC_MCP06_OlderOrUnreadableBinaryNeverWarns(t *testing.T) {
	dir := realPath(t, t.TempDir())
	bin := filepath.Join(dir, flutreeBinaryName())
	buildWithVersion(t, "./cmd/flutree", bin, "2.0.0")
	older := filepath.Join(realPath(t, t.TempDir()), flutreeBinaryName())
	buildWithVersion(t, "./integration/testdata/fakeversion", older, "1.0.0")
	dev := filepath.Join(realPath(t, t.TempDir()), flutreeBinaryName())
	buildWithVersion(t, "./integration/testdata/fakeversion", dev, "dev")

	srv := startLiveMCP(t, bin, driftEnv(t, "0s"))
	replaceBinary(t, bin, older)
	if res := srv.callTool("get_version", nil); res.IsError || strings.Contains(res.allText(), "server_outdated") {
		t.Fatalf("an older binary must not warn: %s", res.allText())
	}
	replaceBinary(t, bin, dev)
	if res := srv.callTool("get_version", nil); res.IsError || strings.Contains(res.allText(), "server_outdated") {
		t.Fatalf("an unparsable version must not warn: %s", res.allText())
	}
	if err := os.Remove(bin); err == nil {
		if res := srv.callTool("get_version", nil); res.IsError || strings.Contains(res.allText(), "server_outdated") {
			t.Fatalf("a missing binary must not warn or fail the call: %s", res.allText())
		}
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
}

// TestMCPDoctorReportsRunningAndInstalledVersions is the regression test for
// `mcp doctor`: both versions are reported, text and JSON, and equal versions
// raise no warning.
func TestMCPDoctorReportsRunningAndInstalledVersions(t *testing.T) {
	bin := buildCLI(t)
	home := t.TempDir()
	env := testEnv(home)
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	installed := strings.TrimSpace(string(out))

	cmd := exec.Command(bin, "mcp", "doctor", "--json")
	cmd.Env = env
	raw, _ := cmd.Output()
	var rep struct {
		RunningVersion   string         `json:"running_version"`
		InstalledVersion string         `json:"installed_version"`
		ServerOutdated   map[string]any `json:"server_outdated"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, raw)
	}
	if rep.RunningVersion != installed || rep.InstalledVersion != installed || rep.ServerOutdated != nil {
		t.Fatalf("doctor versions = %+v, want both %q and no server_outdated\n%s", rep, installed, raw)
	}
	cmd = exec.Command(bin, "mcp", "doctor")
	cmd.Env = env
	text, _ := cmd.Output()
	if !strings.Contains(string(text), "versions: running server "+installed+", installed binary "+installed) {
		t.Fatalf("doctor text lacks the versions line:\n%s", text)
	}
}
