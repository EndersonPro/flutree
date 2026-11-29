//go:build !windows

package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// accDecScript answers every link_remote elicitation form by the field it
// carries: a choice field gets its scripted answer, the confirm form gets
// confirm. A field without a scripted answer cancels, so an unexpected question
// is visible as a failed expectation instead of a silent default.
func accDecScript(choices map[string]any, confirm map[string]any) elicitScript {
	return func(r elicitRequest) map[string]any {
		if _, ok := r.property("confirm"); ok {
			if confirm == nil {
				return cancelAnswer
			}
			return confirm
		}
		for field, answer := range choices {
			if _, ok := r.property(field); ok {
				if m, isForm := answer.(map[string]any); isForm {
					return m // a scripted decline or cancel
				}
				return accept(map[string]any{field: answer})
			}
		}
		return cancelAnswer
	}
}

// accDecAsked lists, per elicitation, the choice field it asks and its closed
// options (empty for the confirm form).
func accDecAsked(t *testing.T, c *mcpClient) map[string][]string {
	t.Helper()
	got := map[string][]string{}
	for _, r := range c.asked {
		props, _ := r.Schema["properties"].(map[string]any)
		for field, raw := range props {
			var options []string
			if p, ok := raw.(map[string]any); ok {
				if enum, ok := p["enum"].([]any); ok {
					for _, o := range enum {
						options = append(options, o.(string))
					}
				}
			}
			got[field] = options
		}
	}
	return got
}

func accDecChoice(t *testing.T, asked map[string][]string, field string, want ...string) {
	t.Helper()
	options, ok := asked[field]
	if !ok {
		t.Fatalf("%s was not asked: %v", field, asked)
	}
	if strings.Join(options, ",") != strings.Join(want, ",") {
		t.Errorf("%s options = %v, want a closed list %v", field, options, want)
	}
}

// MCP-02 (decision L12): a client that can elicit is asked each link_remote
// decision with a closed-options form instead of getting decision_required.
func TestACC_MCP02_ElicitingClientIsAskedConflictsAndUnpushedWithClosedOptions(t *testing.T) {
	s := newAccLinkScenario(t)
	s.push(t, "root-app", "pkg-hub", "mono") // pkg-a is not on origin: a decision
	manual := accLifeManualRoot(s)           // manual overrides: another decision
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), manual)

	c := startMCPClient(t, s.root, s.env, true, accDecScript(
		map[string]any{"on_conflict": "keep", "on_unpushed": "continue"},
		accept(map[string]any{"confirm": true})))
	_, out := c.callTool("link_remote", map[string]any{"name": s.name})
	if out["applied"] != true || out["needs_user_input"] != nil || out["status"] == "decision_required" {
		t.Fatalf("an eliciting client must be asked, not told decision_required: %v", out)
	}
	asked := accDecAsked(t, c)
	accDecChoice(t, asked, "on_conflict", "take-over", "keep", "abort")
	accDecChoice(t, asked, "on_unpushed", "continue", "abort")
	if len(c.asked) != 3 {
		t.Errorf("expected conflict, unpushed and confirm forms, got %d: %v", len(c.asked), asked)
	}
	got := s.read(t, "root-app", "pubspec.yaml")
	if !strings.Contains(got, manual[strings.Index(manual, "  # my local pin"):]) {
		t.Errorf("the answer keep must leave the manual entries:\n%s", got)
	}
}

// An argument the agent passed explicitly is never asked again.
func TestACC_MCP02_ExplicitArgumentsAreNotAskedAgain(t *testing.T) {
	s := newAccLinkScenario(t)
	s.push(t, "root-app", "pkg-hub", "mono")
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), accLifeManualRoot(s))

	c := startMCPClient(t, s.root, s.env, true, accDecScript(
		map[string]any{"on_unpushed": "continue"},
		accept(map[string]any{"confirm": true})))
	_, out := c.callTool("link_remote", map[string]any{"name": s.name, "on_conflict": "keep"})
	if out["applied"] != true {
		t.Fatalf("link_remote = %v", out)
	}
	asked := accDecAsked(t, c)
	if _, again := asked["on_conflict"]; again {
		t.Errorf("on_conflict was passed by the agent and must not be asked: %v", asked)
	}
	accDecChoice(t, asked, "on_unpushed", "continue", "abort")
}

// A declined or cancelled decision changes nothing and returns user_declined.
func TestACC_MCP02_DeclinedOrCancelledDecisionChangesNothing(t *testing.T) {
	for name, answer := range map[string]map[string]any{"decline": declineAnswer, "cancel": cancelAnswer} {
		t.Run(name, func(t *testing.T) {
			s := newAccLinkScenario(t)
			s.push(t, "root-app", "pkg-hub", "mono")
			writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), accLifeManualRoot(s))
			before := accLifeSnapshot(t, s)

			c := startMCPClient(t, s.root, s.env, true, accDecScript(
				map[string]any{"on_conflict": answer}, accept(map[string]any{"confirm": true})))
			_, out := c.callTool("link_remote", map[string]any{"name": s.name, "on_unpushed": "continue"})
			if out["user_declined"] != true || out["applied"] != false {
				t.Fatalf("link_remote = %v", out)
			}
			accLifeRequireSameSnapshot(t, name, before, accLifeSnapshot(t, s))
		})
	}
}

// No detection source: the stop becomes a package_overrides form (all, none,
// cancel). The answer proceeds; cancel changes nothing.
func TestACC_MCP02_NoDetectionSourceAsksPackageOverrides(t *testing.T) {
	t.Run("answer none proceeds", func(t *testing.T) {
		s := newHubScenario(t, hubOptions{})
		s.env = accLifeHarden(t, s.env)
		s.pushAll(t)
		c := startMCPClient(t, s.root, s.env, true, accDecScript(
			map[string]any{"package_overrides": "none"}, accept(map[string]any{"confirm": true})))
		_, out := c.callTool("link_remote", map[string]any{"name": s.name})
		if out["applied"] != true || out["package_overrides"] != "none" {
			t.Fatalf("link_remote = %v", out)
		}
		accDecChoice(t, accDecAsked(t, c), "package_overrides", "all", "none", "cancel")
	})
	t.Run("answer cancel changes nothing", func(t *testing.T) {
		s := newHubScenario(t, hubOptions{})
		s.env = accLifeHarden(t, s.env)
		s.pushAll(t)
		before := accLifeSnapshot(t, s.linkScenario)
		c := startMCPClient(t, s.root, s.env, true, accDecScript(
			map[string]any{"package_overrides": "cancel"}, accept(map[string]any{"confirm": true})))
		_, out := c.callTool("link_remote", map[string]any{"name": s.name})
		if out["user_declined"] != true || out["applied"] == true {
			t.Fatalf("link_remote = %v", out)
		}
		accLifeRequireSameSnapshot(t, "cancel", before, accLifeSnapshot(t, s.linkScenario))
	})
	t.Run("explicit package_overrides is not asked", func(t *testing.T) {
		s := newHubScenario(t, hubOptions{})
		s.env = accLifeHarden(t, s.env)
		s.pushAll(t)
		c := startMCPClient(t, s.root, s.env, true, accDecScript(nil, accept(map[string]any{"confirm": true})))
		_, out := c.callTool("link_remote", map[string]any{"name": s.name, "package_overrides": "all"})
		if out["applied"] != true {
			t.Fatalf("link_remote = %v", out)
		}
		if _, again := accDecAsked(t, c)["package_overrides"]; again {
			t.Error("package_overrides was passed and must not be asked")
		}
	})
	t.Run("dry_run keeps the precondition error", func(t *testing.T) {
		s := newHubScenario(t, hubOptions{})
		s.env = accLifeHarden(t, s.env)
		s.pushAll(t)
		c := startMCPClient(t, s.root, s.env, true, nil) // any elicitation fails the test
		isErr, _ := c.callTool("link_remote", map[string]any{"name": s.name, "dry_run": true})
		if !isErr {
			t.Error("dry_run with an undetectable graph still reports the error")
		}
	})
}

// A client that cannot elicit keeps getting decision_required and the
// precondition error, and is never asked anything.
func TestACC_MCP02_NonElicitingClientKeepsDecisionRequired(t *testing.T) {
	s := newAccLinkScenario(t)
	s.push(t, "root-app", "pkg-hub", "mono")
	writeFile(t, filepath.Join(s.wt["root-app"], "pubspec.yaml"), accLifeManualRoot(s))
	before := accLifeSnapshot(t, s)

	c := startMCPClient(t, s.root, s.env, false, nil)
	_, out := c.callTool("link_remote", map[string]any{"name": s.name, "confirm": true})
	if out["needs_user_input"] != true || out["status"] != "decision_required" || out["applied"] != false {
		t.Fatalf("non-eliciting result = %v", out)
	}
	accLifeRequireSameSnapshot(t, "decision_required", before, accLifeSnapshot(t, s))

	h := newHubScenario(t, hubOptions{})
	h.env = accLifeHarden(t, h.env)
	h.pushAll(t)
	hc := startMCPClient(t, h.root, h.env, false, nil)
	isErr, _ := hc.callTool("link_remote", map[string]any{"name": h.name, "confirm": true})
	if !isErr {
		t.Error("a non-eliciting client still gets the precondition error for an undetectable graph")
	}
}

// INS-05 (decision L9): `mcp install --repair` applies without a terminal and
// without a confirmation flag (it is the explicit order) and always reports which
// file changed and where its backup is, in text and in JSON.
func TestACC_INS05_RepairAppliesWithoutConfirmationAndReportsFilesAndBackups(t *testing.T) {
	b := newBrewLayout(t)
	original := seedRepairCursor(t, b, b.cellar)

	res := b.run(t, "mcp", "install", "--repair", "--client", "cursor")
	res.requireCode(t, 0)
	if !strings.Contains(res.stdout, b.cursorFile()) || !strings.Contains(res.stdout, "backup: ") || !strings.Contains(res.stdout, ".flutree-bak-") {
		t.Errorf("text output must name the changed file and its backup:\n%s", res.stdout)
	}
	changed, err := os.ReadFile(b.cursorFile())
	if err != nil {
		t.Fatal(err)
	}
	if string(changed) == original || strings.Contains(string(changed), b.cellar) {
		t.Errorf("--repair must have applied without asking:\n%s", changed)
	}
	backups := backupsOf(t, b.cursorFile())
	if len(backups) != 1 || !strings.Contains(res.stdout, backups[0]) {
		t.Fatalf("the reported backup must be the one on disk: %v\n%s", backups, res.stdout)
	}
	if kept, _ := os.ReadFile(backups[0]); string(kept) != original {
		t.Error("the backup must hold the original file")
	}

	// JSON: config_path and backup per fix.
	b2 := newBrewLayout(t)
	seedRepairCursor(t, b2, b2.cellar)
	js := b2.run(t, "mcp", "install", "--repair", "--json", "--client", "cursor")
	js.requireCode(t, 0)
	var doc struct {
		Fixes []struct {
			ConfigPath string `json:"config_path"`
			Backup     string `json:"backup"`
		} `json:"fixes"`
	}
	if err := json.Unmarshal([]byte(js.stdout), &doc); err != nil || len(doc.Fixes) != 1 {
		t.Fatalf("invalid JSON (%v): %s", err, js.stdout)
	}
	if doc.Fixes[0].ConfigPath != b2.cursorFile() || doc.Fixes[0].Backup != backupsOf(t, b2.cursorFile())[0] {
		t.Errorf("JSON must name the file and its backup: %+v", doc.Fixes[0])
	}
}

// The help states that --repair applies without asking and how it differs from
// `mcp doctor --fix`.
func TestACC_INS05_HelpExplainsRepairAppliesWithoutAsking(t *testing.T) {
	b := newBrewLayout(t)
	res := b.run(t, "mcp", "install", "--help")
	res.requireCode(t, 0)
	flat := strings.Join(strings.Fields(res.stdout), " ")
	for _, want := range []string{"applies without asking", "mcp doctor --fix", "--yes"} {
		if !strings.Contains(flat, want) {
			t.Errorf("mcp install --help must mention %q:\n%s", want, res.stdout)
		}
	}
}

// PRN-09 (decision L11): on a partial failure prune reports an error per entry,
// exits non-zero, removes the other entries and keeps the failed entry (with its
// manual_fix) so a retry can finish it.
func TestACC_PRN09_PartialFailureRemovesTheOthersAndKeepsTheFailedEntryWithManualFix(t *testing.T) {
	home := t.TempDir()
	gone := newPruneWS(t, home, "gone")
	if err := os.RemoveAll(gone.wt); err != nil {
		t.Fatal(err)
	}
	locked := lockedGoneWorkspace(t, home, "locked")

	res, doc := pruneJSON(t, home, "--yes")
	if res.code == 0 {
		t.Fatalf("one entry failed: the exit code must be non-zero\n%s", res.stdout)
	}
	if got := removedStatus(t, doc, "gone"); got != "removed" || gone.registered(t) {
		t.Errorf("the other entry is removed and forgotten: status=%q registered=%v", got, gone.registered(t))
	}
	if got := removedStatus(t, doc, "locked"); got != "failed" {
		t.Fatalf("the failed entry has its own error: status=%q %v", got, doc["removed"])
	}
	if !locked.registered(t) {
		t.Error("the failed entry stays registered so a retry can finish it")
	}
	gm := failedMetadata(t, doc, "locked")
	if gm["message"] == "" || len(asSlice(t, gm["manual_fix"])) < 2 {
		t.Errorf("the failed entry carries its reason and manual_fix: %v", gm)
	}

	text := runE2E(t, t.TempDir(), testEnv(home), "prune", "--yes")
	if text.code == 0 || !strings.Contains(text.stdout, "Manual fix") {
		t.Errorf("the text report names the failed entry and its manual fix (code %d):\n%s", text.code, text.stdout)
	}
}
