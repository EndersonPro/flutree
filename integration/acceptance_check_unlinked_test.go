package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// ciFixture is a git repository whose pubspec.yaml files are all TRACKED, so
// the dependency-free CI guard (git grep) and check-unlinked see the same files.
type ciFixture struct {
	dir string
	env []string
}

func newCIFixture(t *testing.T, files map[string]string) ciFixture {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home") // fresh HOME: no registry, no config
	dir := filepath.Join(root, "repo")
	for _, d := range []string{home, dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := testEnv(home)
	for rel, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-f", "-A"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = dir, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return ciFixture{dir: dir, env: env}
}

const (
	ciBlock   = "name: x\n# flutree:managed-begin feature-login\ndependency_overrides:\n  a:\n    path: ../a\n# flutree:managed-end\n"
	ciNoEnd   = "name: x\n  # flutree:managed-begin ws-open\ndependency_overrides:\n"
	ciOnlyEnd = "name: x\n# flutree:managed-end\n"
)

// hit is one "file:line" a guard reports.
type hit struct {
	file string
	line string
}

func hitSet(hits []hit) string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.file+":"+h.line)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

var grepLine = regexp.MustCompile(`^(.+?):(\d+):`)

// guardHits parses `git grep -n` output ("file:line:text").
func guardHits(stdout string) []hit {
	var hits []hit
	for _, l := range strings.Split(stdout, "\n") {
		if m := grepLine.FindStringSubmatch(strings.TrimRight(l, "\r")); m != nil {
			hits = append(hits, hit{m[1], m[2]})
		}
	}
	return hits
}

func (f ciFixture) checkUnlinked(t *testing.T) (e2eResult, []hit) {
	t.Helper()
	res := runE2E(t, f.dir, f.env, "check-unlinked", "--json")
	var out domain.CheckUnlinkedResult
	decodeJSONInto(t, res.stdout, &out)
	hits := []hit{}
	for _, l := range out.Linked {
		hits = append(hits, hit{l.File, strconv.Itoa(l.Line)})
	}
	return res, hits
}

func runGuard(t *testing.T, f ciFixture, name string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = f.dir, f.env
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("%s %v: %v", name, args, err)
		}
		code = exitErr.ExitCode()
	}
	return code, stdout.String(), stderr.String()
}

func ciSnippetOf(t *testing.T, kind string) string {
	t.Helper()
	snippet, err := domain.CISnippet(kind)
	if err != nil {
		t.Fatal(err)
	}
	return snippet
}

func powershellBinary() string {
	for _, name := range []string{"pwsh", "powershell"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// parityCases are the CHK-06 fixtures: the guards and check-unlinked must agree.
var parityCases = []struct {
	name  string
	files map[string]string
}{
	{"clean", map[string]string{"pubspec.yaml": "name: x\n", "packages/a/pubspec.yaml": "name: a\n"}},
	{"root block", map[string]string{"pubspec.yaml": ciBlock}},
	{"nested package block", map[string]string{"pubspec.yaml": "name: x\n", "packages/inner/pubspec.yaml": ciBlock, "packages/ok/pubspec.yaml": "name: ok\n"}},
	{"generated folders ignored", map[string]string{
		"pubspec.yaml":                       "name: x\n",
		".dart_tool/pkg/pubspec.yaml":        ciBlock,
		"build/pkg/pubspec.yaml":             ciBlock,
		"app/build/pkg/pubspec.yaml":         ciBlock,
		".pub-cache/hosted/p/pubspec.yaml":   ciBlock,
		"node_modules/p/pubspec.yaml":        ciBlock,
		"packages/a/.dart_tool/pubspec.yaml": ciBlock,
	}},
	{"begin without end", map[string]string{"pubspec.yaml": "name: x\n", "packages/open/pubspec.yaml": ciNoEnd}},
	{"end without begin is clean", map[string]string{"pubspec.yaml": ciOnlyEnd}},
	{"crlf and trailing blanks", map[string]string{"pubspec.yaml": "name: x\r\n# flutree:managed-begin ws\r\n", "p/pubspec.yaml": "name: x\n# flutree:managed-begin   \n"}},
	{"similar text is not a marker", map[string]string{"pubspec.yaml": "name: x\n# flutree:managed-beginner\n# not flutree:managed-begin ws\n"}},
	{"other files are not pubspec.yaml", map[string]string{"pubspec.yaml": "name: x\n", "README.md": ciBlock, "pubspec.yaml.bak": ciBlock}},
}

// CHK-06: the dependency-free guards find exactly what check-unlinked finds.
func TestACC_CHK06_CIGuardsMatchCheckUnlinked(t *testing.T) {
	shPath, shErr := exec.LookPath("sh")
	pwshPath := powershellBinary()
	if shErr != nil && pwshPath == "" {
		t.Skip("neither sh nor pwsh available")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	for _, tc := range parityCases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCIFixture(t, tc.files)
			res, want := f.checkUnlinked(t)
			wantCode := 0
			if len(want) > 0 {
				wantCode = 1
			}
			if res.code != wantCode {
				t.Fatalf("check-unlinked exit = %d, want %d", res.code, wantCode)
			}
			if shErr == nil {
				code, stdout, stderr := runGuard(t, f, shPath, "-c", ciSnippetOf(t, "sh"))
				if (code != 0) != (wantCode != 0) || hitSet(guardHits(stdout)) != hitSet(want) {
					t.Errorf("sh guard: exit=%d hits=%v, check-unlinked exit=%d hits=%v\nstderr=%s", code, hitSet(guardHits(stdout)), res.code, hitSet(want), stderr)
				}
				if wantCode != 0 && (code != 1 || !strings.Contains(stderr, "unlink-remote")) {
					t.Errorf("sh guard must exit 1 with a clear message, got %d %q", code, stderr)
				}
				gh, _ := domain.CISnippet("github-actions")
				if !strings.Contains(gh, strings.Split(strings.TrimSpace(ciSnippetOf(t, "sh")), "\n")[1]) {
					t.Errorf("github-actions step must embed the sh guard:\n%s", gh)
				}
			}
			if pwshPath != "" {
				code, stdout, stderr := runGuard(t, f, pwshPath, "-NoProfile", "-NonInteractive", "-Command", ciSnippetOf(t, "pwsh"))
				if (code != 0) != (wantCode != 0) || hitSet(guardHits(stdout)) != hitSet(want) {
					t.Errorf("pwsh guard: exit=%d hits=%v, check-unlinked exit=%d hits=%v\nstderr=%s", code, hitSet(guardHits(stdout)), res.code, hitSet(want), stderr)
				}
			}
		})
	}
}

// CHK-03: nested pubspecs are scanned, generated folders and the pub cache are not.
func TestACC_CHK03_NestedPubspecsScannedGeneratedFoldersIgnored(t *testing.T) {
	f := newCIFixture(t, parityCases[3].files)
	res := runE2E(t, f.dir, f.env, "check-unlinked")
	res.requireCode(t, 0)
	nested := newCIFixture(t, parityCases[2].files)
	res = runE2E(t, nested.dir, nested.env, "check-unlinked")
	res.requireCode(t, 1)
	if !strings.Contains(res.stdout, "packages/inner/pubspec.yaml:2:") || strings.Contains(res.stdout, "packages/ok") {
		t.Errorf("only the nested block is listed with its line:\n%s", res.stdout)
	}
}

// CHK-04: a CI runner has a fresh HOME, no registry, no config and no network.
func TestACC_CHK04_WorksOnAFreshRunner(t *testing.T) {
	f := newCIFixture(t, parityCases[1].files)
	env := append(f.env, "GIT_CONFIG_NOSYSTEM=1", "HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1")
	res := runE2E(t, f.dir, env, "check-unlinked")
	res.requireCode(t, 1)
	if _, err := os.Stat(filepath.Join(filepath.Dir(f.dir), "home", ".flutree")); err == nil {
		t.Error("check-unlinked must not create a registry or config in HOME")
	}
}

// CHK-05: a begin marker without its end is reported (non-zero, clear message).
func TestACC_CHK05_BeginWithoutEndFails(t *testing.T) {
	f := newCIFixture(t, map[string]string{"pubspec.yaml": ciNoEnd})
	res := runE2E(t, f.dir, f.env, "check-unlinked")
	res.requireCode(t, 1)
	if !strings.Contains(res.stdout, "pubspec.yaml:2:") || !strings.Contains(res.stderr, "unlink-remote") {
		t.Errorf("message must name the file, line and the fix:\nstdout=%s\nstderr=%s", res.stdout, res.stderr)
	}
}

// I8.2: --print-ci-snippet prints exactly the documented text and writes nothing.
func TestACC_CHK06_PrintCISnippet(t *testing.T) {
	f := newCIFixture(t, parityCases[0].files)
	for _, kind := range domain.CISnippetKinds {
		res := runE2E(t, f.dir, f.env, "check-unlinked", "--print-ci-snippet", kind)
		res.requireCode(t, 0)
		if res.stdout != ciSnippetOf(t, kind) {
			t.Errorf("%s: output differs from the documented snippet", kind)
		}
	}
	runE2E(t, f.dir, f.env, "check-unlinked", "--print-ci-snippet", "bash").requireCode(t, 2)
	runE2E(t, f.dir, f.env, "check-unlinked", "--print-ci-snippet").requireCode(t, 2)
	status := exec.Command("git", "status", "--porcelain")
	status.Dir, status.Env = f.dir, f.env
	if out, _ := status.Output(); strings.TrimSpace(string(out)) != "" && strings.Contains(string(out), "??") {
		t.Errorf("printing a snippet writes nothing:\n%s", out)
	}
}

// Regression: check-unlinked without the flag keeps its exit codes and JSON.
func TestACC_CHK06_CheckUnlinkedKeepsItsBehavior(t *testing.T) {
	f := newCIFixture(t, parityCases[1].files)
	res := runE2E(t, f.dir, f.env, "check-unlinked", "--json")
	res.requireCode(t, 1)
	var out domain.CheckUnlinkedResult
	decodeJSONInto(t, res.stdout, &out)
	if out.Schema != domain.CheckUnlinkedSchema || out.OK || len(out.Linked) != 1 || out.Linked[0].Workspace != "feature-login" {
		t.Errorf("result = %+v", out)
	}
	runE2E(t, f.dir, f.env, "check-unlinked", filepath.Join(f.dir, "missing")).requireCode(t, 2)
}
