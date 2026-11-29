//go:build !windows

// Not built on Windows: reuses the brew layout (symlinks) of mcp_stable_path_e2e_test.go.

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const repairSeedOther = `"other":{"command":"/usr/bin/other","args":["x"],"env":{"A":"1"}}`

// seedRepairCursor writes a Cursor config with another server and an unrelated
// key, plus a flutree entry pointing at command.
func seedRepairCursor(t *testing.T, b brewLayout, command string) string {
	t.Helper()
	body := `{"mcpServers":{` + repairSeedOther + `,"flutree":{"type":"stdio","command":"` + command + `","args":["mcp","serve"]}},"theme":"dark"}`
	mustWrite(t, b.cursorFile(), body)
	return body
}

// backupsOf lists the <file>.flutree-bak-* files next to file.
func backupsOf(t *testing.T, file string) []string {
	t.Helper()
	matches, err := filepath.Glob(file + ".flutree-bak-*")
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func requireOthersUntouched(t *testing.T, b brewLayout) {
	t.Helper()
	cfg := readJSON(t, b.cursorFile())
	servers := cfg["mcpServers"].(map[string]any)
	other, _ := json.Marshal(servers["other"])
	if string(other) != `{"args":["x"],"command":"/usr/bin/other","env":{"A":"1"}}` {
		t.Fatalf("other server must be untouched: %s", other)
	}
	if cfg["theme"] != "dark" {
		t.Fatalf("unrelated keys must be preserved: %v", cfg)
	}
}

func TestMCPInstallRepairRewritesVersionedEntryWithDiffAndBackup(t *testing.T) {
	b := newBrewLayout(t)
	original := seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	res.requireCode(t, 0)
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want stable %q", got, b.shim)
	}
	requireOthersUntouched(t, b)
	if !strings.Contains(res.stdout, "-") || !strings.Contains(res.stdout, b.cellar) || !strings.Contains(res.stdout, b.shim) {
		t.Fatalf("expected a per-file diff naming both paths:\n%s", res.stdout)
	}
	backups := backupsOf(t, b.cursorFile())
	if len(backups) != 1 {
		t.Fatalf("expected one backup, got %v", backups)
	}
	if data, _ := os.ReadFile(backups[0]); string(data) != original {
		t.Fatalf("backup must hold the original content:\n%s", data)
	}
	if !strings.Contains(res.stdout, backups[0]) {
		t.Fatalf("the backup path must be reported:\n%s", res.stdout)
	}
	// A second run has nothing to repair and must not create another backup.
	again := b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	again.requireCode(t, 0)
	if len(backupsOf(t, b.cursorFile())) != 1 {
		t.Fatalf("a no-op repair must not back up again: %v", backupsOf(t, b.cursorFile()))
	}
}

func TestMCPInstallRepairFixesDeletedVersionedPath(t *testing.T) {
	b := newBrewLayout(t)
	gone := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(b.cellar))), "2.0.0", "bin", "flutree")
	seedRepairCursor(t, b, gone)
	res := b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	res.requireCode(t, 0)
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
}

func TestMCPInstallRepairDryRunWritesNothing(t *testing.T) {
	b := newBrewLayout(t)
	original := seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "install", "--repair", "--dry-run", "--client", "cursor")
	res.requireCode(t, 0)
	if data, _ := os.ReadFile(b.cursorFile()); string(data) != original {
		t.Fatalf("dry run must not change the file:\n%s", data)
	}
	if len(backupsOf(t, b.cursorFile())) != 0 {
		t.Fatal("dry run must not create a backup")
	}
	if !strings.Contains(res.stdout, b.cellar) || !strings.Contains(res.stdout, b.shim) {
		t.Fatalf("dry run must show the diff:\n%s", res.stdout)
	}
}

func TestMCPInstallRepairJSON(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	dry := b.run(t, "mcp", "install", "--repair", "--dry-run", "--json", "--client", "cursor")
	dry.requireCode(t, 0)
	var doc struct {
		DryRun bool   `json:"dry_run"`
		Binary string `json:"binary"`
		Fixes  []struct {
			Client     string `json:"client"`
			ConfigPath string `json:"config_path"`
			From       string `json:"from"`
			To         string `json:"to"`
			Reason     string `json:"reason"`
			Status     string `json:"status"`
			Diff       string `json:"diff"`
			Backup     string `json:"backup"`
		} `json:"fixes"`
	}
	if err := json.Unmarshal([]byte(dry.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, dry.stdout)
	}
	if !doc.DryRun || doc.Binary != b.shim || len(doc.Fixes) != 1 {
		t.Fatalf("unexpected dry-run document: %+v", doc)
	}
	f := doc.Fixes[0]
	if f.Client != "cursor" || f.From != b.cellar || f.To != b.shim || f.Reason != "versioned" || f.Diff == "" || f.Backup != "" {
		t.Fatalf("unexpected fix: %+v", f)
	}
	real := b.run(t, "mcp", "install", "--repair", "--json", "--client", "cursor")
	real.requireCode(t, 0)
	if err := json.Unmarshal([]byte(real.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, real.stdout)
	}
	if doc.DryRun || len(doc.Fixes) != 1 || doc.Fixes[0].Status != "configured" || !strings.Contains(doc.Fixes[0].Backup, ".flutree-bak-") {
		t.Fatalf("unexpected applied document: %+v", doc)
	}
	if len(backupsOf(t, b.cursorFile())) != 1 {
		t.Fatal("the reported backup must exist")
	}
}

func TestMCPInstallRepairNothingToDo(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.shim)
	res := b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, "Nothing to repair") {
		t.Fatalf("expected a nothing-to-repair message:\n%s", res.stdout)
	}
	if len(backupsOf(t, b.cursorFile())) != 0 {
		t.Fatal("no backup expected")
	}
}

func TestMCPInstallRepairKeepsEntryMissingFromOtherClients(t *testing.T) {
	// --repair only rewrites existing flutree entries; it never installs one.
	b := newBrewLayout(t)
	mustWrite(t, b.cursorFile(), `{"mcpServers":{`+repairSeedOther+`}}`)
	res := b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	res.requireCode(t, 0)
	servers := readJSON(t, b.cursorFile())["mcpServers"].(map[string]any)
	if _, ok := servers["flutree"]; ok {
		t.Fatalf("--repair must not add an entry: %v", servers)
	}
}

func TestMCPInstallWithoutRepairStillInstalls(t *testing.T) {
	// Regression: the plain install keeps its behavior and creates no backup.
	b := newBrewLayout(t)
	res := b.run(t, "mcp", "install", "--client", "cursor")
	res.requireCode(t, 0)
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
	if len(backupsOf(t, b.cursorFile())) != 0 {
		t.Fatal("plain install must not create backups")
	}
}

func TestMCPDoctorFixReportsDiffAndBackup(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--yes", "--json")
	res.requireCode(t, 0)
	var doc struct {
		Fixes []struct {
			Status string `json:"status"`
			Diff   string `json:"diff"`
			Backup string `json:"backup"`
		} `json:"fixes"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Fixes) != 1 || doc.Fixes[0].Diff == "" || !strings.Contains(doc.Fixes[0].Backup, ".flutree-bak-") {
		t.Fatalf("mcp doctor --fix must report diff and backup: %+v", doc)
	}
	requireOthersUntouched(t, b)
}

type doctorDoc struct {
	OK     bool `json:"ok"`
	Checks []struct {
		ID    string `json:"id"`
		Items []struct {
			Status  string `json:"status"`
			Subject string `json:"subject"`
			Message string `json:"message"`
		} `json:"items"`
	} `json:"checks"`
	Fixes []struct {
		Action      string `json:"action"`
		Subject     string `json:"subject"`
		Description string `json:"description"`
		Diff        string `json:"diff"`
	} `json:"fixes"`
	Applied []struct {
		Action  string `json:"action"`
		Subject string `json:"subject"`
		Status  string `json:"status"`
		Backup  string `json:"backup"`
	} `json:"applied"`
}

func TestDoctorFixRepairsBrokenMCPEntry(t *testing.T) {
	b := newBrewLayout(t)
	gone := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(b.cellar))), "2.0.0", "bin", "flutree")
	original := seedRepairCursor(t, b, gone)

	// Without --fix: still reported as ERR, planned as a fix, nothing written.
	plain := b.run(t, "doctor", "--json")
	var doc doctorDoc
	if err := json.Unmarshal([]byte(plain.stdout), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, plain.stdout)
	}
	sawErr := false
	for _, c := range doc.Checks {
		if c.ID != "mcp_binary" {
			continue
		}
		for _, it := range c.Items {
			sawErr = sawErr || (it.Status == "err" && it.Subject == "cursor")
		}
	}
	if !sawErr {
		t.Fatalf("the broken entry must stay an ERR in mcp_binary:\n%s", plain.stdout)
	}
	if len(doc.Fixes) != 1 || doc.Fixes[0].Action != "repair_mcp_entry" || doc.Fixes[0].Subject != "cursor" || doc.Fixes[0].Diff == "" {
		t.Fatalf("expected one repair_mcp_entry fix with a diff: %+v", doc.Fixes)
	}
	if data, _ := os.ReadFile(b.cursorFile()); string(data) != original {
		t.Fatal("doctor without --fix must not write")
	}

	// With --fix --yes: applied, backed up, rest of the file untouched.
	fixed := b.run(t, "doctor", "--fix", "--yes", "--json")
	var after doctorDoc
	if err := json.Unmarshal([]byte(fixed.stdout), &after); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, fixed.stdout)
	}
	if len(after.Applied) != 1 || after.Applied[0].Status != "applied" || !strings.Contains(after.Applied[0].Backup, ".flutree-bak-") {
		t.Fatalf("expected an applied repair with a backup: %+v", after.Applied)
	}
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
	requireOthersUntouched(t, b)
	if len(backupsOf(t, b.cursorFile())) != 1 {
		t.Fatal("expected one backup")
	}
}

func TestMCPInstallRepairReportsAnUnreadableConfig(t *testing.T) {
	b := newBrewLayout(t)
	file := b.cursorFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "{\n  // my servers\n  \"mcpServers\": {\"flutree\": {\"command\": \"/opt/homebrew/Cellar/flutree/2.1.0/bin/flutree\"}}\n}\n"
	if err := os.WriteFile(file, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"mcp", "install", "--repair", "--client", "cursor"},
		{"mcp", "install", "--repair", "--client", "cursor", "--force"},
		{"mcp", "install", "--repair", "--client", "cursor", "--dry-run"},
	} {
		res := b.run(t, args...)
		res.requireCode(t, 1)
		if strings.Contains(res.stdout, "Nothing to repair") || !strings.Contains(res.stdout+res.stderr, "cannot read") {
			t.Fatalf("%v: an unreadable config must be reported, not skipped:\n%s\n%s", args, res.stdout, res.stderr)
		}
	}
	res := b.run(t, "mcp", "install", "--repair", "--client", "cursor", "--json")
	res.requireCode(t, 1)
	if !strings.Contains(res.stdout, `"reason":"unreadable"`) && !strings.Contains(res.stdout, `"reason": "unreadable"`) {
		t.Fatalf("--json must list the unreadable config:\n%s", res.stdout)
	}
	if got, _ := os.ReadFile(file); string(got) != original {
		t.Fatalf("an unreadable config must never be rewritten:\n%s", got)
	}
	if len(backupsOf(t, file)) != 0 {
		t.Fatal("no backup expected")
	}
}

func TestMCPInstallRepairKeepsEveryOtherByteOfTheConfig(t *testing.T) {
	b := newBrewLayout(t)
	original := "{\n\t\"theme\": \"dark\",\n\t\"mcpServers\": {\n\t\t\"zeta\": {\"command\": \"/usr/bin/z\"},\n\t\t\"flutree\": {\n\t\t\t\"type\": \"stdio\",\n\t\t\t\"command\": \"" + b.cellar + "\",\n\t\t\t\"args\": [\"mcp\", \"serve\"]\n\t\t},\n\t\t\"alpha\": {\"command\": \"/usr/bin/a\"}\n\t},\n\t\"aaa\": [1,   2]\n}\r\n"
	mustWrite(t, b.cursorFile(), original)
	for _, args := range [][]string{
		{"mcp", "install", "--repair", "--client", "cursor"},
	} {
		res := b.run(t, args...)
		res.requireCode(t, 0)
	}
	want := strings.Replace(original, b.cellar, b.shim, 1)
	if got, _ := os.ReadFile(b.cursorFile()); string(got) != want {
		t.Fatalf("only the command value may change.\nwant %q\ngot  %q", want, got)
	}
}

func TestMCPInstallWithoutRepairKeepsItsBehavior(t *testing.T) {
	b := newBrewLayout(t)
	original := "{\n    \"theme\": \"dark\",\n    \"mcpServers\": {\"flutree\": {\"command\": \"" + b.cellar + "\"}}\n}\n"
	mustWrite(t, b.cursorFile(), original)
	// An existing entry is kept (nothing is written) without --force.
	res := b.run(t, "mcp", "install", "--client", "cursor")
	res.requireCode(t, 0)
	if got, _ := os.ReadFile(b.cursorFile()); string(got) != original {
		t.Fatalf("install without --force must not touch an existing entry:\n%s", got)
	}
	if len(backupsOf(t, b.cursorFile())) != 0 {
		t.Fatal("install makes no repair backup")
	}
}

func TestMCPDoctorFixForceIsDeprecatedButStillRepairs(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--force", "--yes", "--json")
	res.requireCode(t, 0)
	if !strings.Contains(res.stderr, "--force") || !strings.Contains(res.stderr, "deprecated") || !strings.Contains(res.stderr, "no effect") {
		t.Fatalf("stderr must carry the deprecation warning:\n%s", res.stderr)
	}
	var doc struct {
		Binary string `json:"binary"`
		Fixes  []struct {
			Status string `json:"status"`
			Diff   string `json:"diff"`
			Backup string `json:"backup"`
		} `json:"fixes"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &doc); err != nil {
		t.Fatalf("stdout must stay valid JSON: %v\n%s", err, res.stdout)
	}
	if len(doc.Fixes) != 1 || doc.Fixes[0].Status != "configured" || doc.Fixes[0].Diff == "" || !strings.Contains(doc.Fixes[0].Backup, ".flutree-bak-") {
		t.Fatalf("the repair must still happen with the same fields: %+v", doc)
	}
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
}

func TestMCPDoctorWithoutForceDoesNotWarn(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "doctor", "--client", "cursor", "--fix", "--yes", "--json")
	res.requireCode(t, 0)
	if strings.Contains(res.stderr, "deprecated") {
		t.Fatalf("no warning expected without --force:\n%s", res.stderr)
	}
}

func TestMCPInstallRepairForceWarns(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "install", "--repair", "--force", "--client", "cursor")
	res.requireCode(t, 0)
	if !strings.Contains(res.stderr, "--force has no effect with --repair and is deprecated in that combination") {
		t.Fatalf("stderr must carry the deprecation warning:\n%s", res.stderr)
	}
	if strings.Contains(res.stdout, "deprecated") {
		t.Fatalf("the warning must not go to stdout:\n%s", res.stdout)
	}
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("command = %q, want %q", got, b.shim)
	}
	res = b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	res.requireCode(t, 0)
	if strings.Contains(res.stderr, "deprecated") {
		t.Fatalf("no warning without --force:\n%s", res.stderr)
	}
}

func TestMCPInstallForceWithoutRepairDoesNotWarnAndOverwrites(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	res := b.run(t, "mcp", "install", "--force", "--client", "cursor")
	res.requireCode(t, 0)
	if strings.Contains(res.stderr, "deprecated") {
		t.Fatalf("--force without --repair is not deprecated:\n%s", res.stderr)
	}
	if got := cursorCommand(t, b.cursorFile()); got != b.shim {
		t.Fatalf("--force must still overwrite the entry: command = %q, want %q", got, b.shim)
	}
}

// Without a terminal and without --yes, the text mode says the same as the
// JSON mode, keeps the diff and exits 2 without changing the file.
func TestMCPDoctorFixWithoutTerminalAndYesAsksForConfirmationInText(t *testing.T) {
	b := newBrewLayout(t)
	seedRepairCursor(t, b, b.cellar)
	before, _ := os.ReadFile(b.cursorFile())
	for _, args := range [][]string{
		{"mcp", "doctor", "--client", "cursor", "--fix"},
		{"mcp", "doctor", "--client", "cursor", "--fix", "--json"},
	} {
		res := b.run(t, args...)
		res.requireCode(t, 2)
		if !strings.Contains(res.stderr, "Confirmation required in non-interactive mode") || !strings.Contains(res.stderr, "--yes") {
			t.Errorf("%v must ask for --yes:\n%s", args, res.stderr)
		}
		if strings.Contains(res.stdout+res.stderr, "Prompt aborted") || strings.Contains(res.stdout, "[y/N]") {
			t.Errorf("%v must not show the interactive prompt:\n%s\n%s", args, res.stdout, res.stderr)
		}
		if len(args) == 5 && !strings.Contains(res.stdout, "Planned changes") {
			t.Errorf("the text mode keeps the diff:\n%s", res.stdout)
		}
	}
	if after, _ := os.ReadFile(b.cursorFile()); string(after) != string(before) {
		t.Error("nothing may change without confirmation")
	}
}
