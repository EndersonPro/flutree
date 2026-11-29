package app

import (
	"strings"
	"testing"
)

var blockTestEntries = []blockEntry{
	{Package: "pkg_a", URL: "git@example.com:team/pkg-a.git", Ref: "Feature/ABC-1/x"},
	{Package: "pkg_b", URL: "https://example.com/team/mono.git", Ref: "feature/abc-1/x", Path: "packages/pkg_b"},
}

const blockTestBase = "name: app\n" +
	"# the app\n" +
	"\n" +
	"dependencies:\n" +
	"  flutter:\n" +
	"    sdk: flutter # keep me\n" +
	"  pkg_a: ^1.0.0\n" +
	"\n"

func TestManagedBlockRoundTripIsByteIdentical(t *testing.T) {
	cases := map[string]string{
		"no section":                 blockTestBase,
		"no section, no final eol":   strings.TrimSuffix(blockTestBase, "\n"),
		"empty file":                 "",
		"section with entries":       blockTestBase + "# why\ndependency_overrides:\n  # manual note\n  other: ^2.0.0 # trailing\n\n  third:\n    path: ../third\n\nflutter:\n  uses-material-design: true\n",
		"section last, no final eol": blockTestBase + "dependency_overrides:\n  other: ^2.0.0",
		"empty section":              blockTestBase + "dependency_overrides:\n# nothing yet\n\nflutter:\n  x: 1\n",
		"empty section at eof":       blockTestBase + "dependency_overrides:",
		"crlf":                       strings.ReplaceAll(blockTestBase+"dependency_overrides:\n  other: ^2.0.0\n", "\n", "\r\n"),
		"four space indent":          "name: app\ndependency_overrides:\n    other: ^2.0.0\n",
	}
	for name, original := range cases {
		t.Run(name, func(t *testing.T) {
			linked, err := applyManagedBlock(original, "ticket-1", "develop", blockTestEntries, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(linked, "# flutree:managed-begin ticket-1") ||
				!strings.Contains(linked, "# Temporary: remove before merging into develop") ||
				!strings.Contains(linked, "# flutree:managed-end") {
				t.Fatalf("block markers missing:\n%s", linked)
			}
			for _, want := range []string{"pkg_a:", "url: git@example.com:team/pkg-a.git", "ref: Feature/ABC-1/x", "path: packages/pkg_b"} {
				if !strings.Contains(linked, want) {
					t.Errorf("linked content lacks %q:\n%s", want, linked)
				}
			}
			layout, err := layoutOverrides(linked, splitLines(linked))
			if err != nil {
				t.Fatalf("linked content is not valid YAML: %v\n%s", err, linked)
			}
			found := 0
			for _, e := range layout.entries {
				if e.name == "pkg_a" || e.name == "pkg_b" {
					found++
				}
			}
			if found != 2 {
				t.Fatalf("expected both overrides in dependency_overrides, got %d:\n%s", found, linked)
			}

			restored, removal, err := stripManagedBlock(linked, "ticket-1", nil)
			if err != nil {
				t.Fatal(err)
			}
			if restored != original {
				t.Fatalf("unlink is not byte-identical\n--- original\n%q\n--- restored\n%q", original, restored)
			}
			if !removal.Removed || len(removal.Entries) != 2 {
				t.Errorf("removal = %+v", removal)
			}
		})
	}
}

func TestManagedBlockKeepsEverythingOutsideTheBlock(t *testing.T) {
	original := blockTestBase + "dependency_overrides:\n  # manual note\n  other: ^2.0.0 # trailing\n"
	linked, err := applyManagedBlock(original, "ws", "main", blockTestEntries, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.SplitAfter(original, "\n") {
		if line != "" && !strings.Contains(linked, line) {
			t.Errorf("line %q lost after linking:\n%s", line, linked)
		}
	}
}

func TestManagedBlockConflictTakeOverGivesTheManualEntryBack(t *testing.T) {
	original := "name: app\ndependency_overrides:\n  keep_me: ^1.0.0\n  pkg_a:\n    path: ../pkg_a\n  zed: ^3.0.0\n"
	conflicts, err := manualConflicts(original, blockTestEntries)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || !strings.Contains(conflicts["pkg_a"], "path: ../pkg_a") {
		t.Fatalf("conflicts = %v", conflicts)
	}
	linked, err := applyManagedBlock(original, "ws", "main", blockTestEntries, map[string]bool{"pkg_a": true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(linked, "\n  pkg_a:\n") != 1 || !strings.Contains(linked, "# flutree:was   pkg_a:") {
		t.Fatalf("take-over must leave one pkg_a entry and keep the manual one in the block:\n%s", linked)
	}
	if again, _ := manualConflicts(linked, blockTestEntries); len(again) != 0 {
		t.Errorf("an entry inside the block must not count as a conflict: %v", again)
	}
	restored, removal, err := stripManagedBlock(linked, "ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(removal.Restored) != 1 || removal.Restored[0] != "pkg_a" {
		t.Errorf("restored = %v", removal.Restored)
	}
	for _, want := range []string{"keep_me: ^1.0.0", "pkg_a:\n    path: ../pkg_a", "zed: ^3.0.0"} {
		if !strings.Contains(restored, want) {
			t.Errorf("restored content lacks %q:\n%s", want, restored)
		}
	}
	if strings.Contains(restored, "flutree") {
		t.Errorf("no flutree text may remain:\n%s", restored)
	}
}

func TestManagedBlockPinReplacesTheManagedEntryOutsideTheBlock(t *testing.T) {
	for name, original := range map[string]string{
		"section created by the block": "name: app\n",
		"section already there":        "name: app\ndependency_overrides:\n  other: ^2.0.0\n",
	} {
		t.Run(name, func(t *testing.T) {
			linked, err := applyManagedBlock(original, "ws", "main", blockTestEntries, nil)
			if err != nil {
				t.Fatal(err)
			}
			pinned, removal, err := stripManagedBlock(linked, "ws", map[string]string{"pkg_b": "v1.2.0"})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(pinned, "flutree:") {
				t.Fatalf("no marker may remain after a pin:\n%s", pinned)
			}
			layout, err := layoutOverrides(pinned, splitLines(pinned))
			if err != nil {
				t.Fatalf("pinned content is not valid YAML: %v\n%s", err, pinned)
			}
			names := map[string]string{}
			for _, e := range layout.entries {
				names[e.name] = decodeBlockEntry(e.name, e.node).Ref
			}
			if len(names) == 0 || names["pkg_b"] != "v1.2.0" {
				t.Fatalf("pkg_b must be pinned to v1.2.0 outside the block: %v\n%s", names, pinned)
			}
			if _, stillLinked := names["pkg_a"]; stillLinked {
				t.Errorf("only the pinned package stays; pkg_a was not pinned:\n%s", pinned)
			}
			if !strings.Contains(pinned, "url: https://example.com/team/mono.git") || !strings.Contains(pinned, "path: packages/pkg_b") {
				t.Errorf("the pin keeps url and path:\n%s", pinned)
			}
			if len(removal.Pinned) != 1 || removal.Pinned[0] != "pkg_b" {
				t.Errorf("pinned = %v", removal.Pinned)
			}
		})
	}
}

func TestManagedBlockRejectsFlowStyleSection(t *testing.T) {
	_, err := applyManagedBlock("name: app\ndependency_overrides: {}\n", "ws", "main", blockTestEntries, nil)
	if err == nil || !strings.Contains(err.Error(), "block mapping") {
		t.Fatalf("expected a clear error for flow style, got %v", err)
	}
}

func TestManagedBlockOnlyTouchesItsOwnWorkspace(t *testing.T) {
	linked, err := applyManagedBlock("name: app\n", "ws-a", "main", blockTestEntries, nil)
	if err != nil {
		t.Fatal(err)
	}
	same, removal, err := stripManagedBlock(linked, "ws-b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if same != linked || removal.Removed || len(removal.Foreign) != 1 || removal.Foreign[0] != "ws-a" {
		t.Errorf("a block of another workspace must stay: removal=%+v", removal)
	}
	if _, _, err := stripManagedBlock("name: app\n# flutree:managed-begin x\n", "x", nil); err == nil {
		t.Error("an unclosed block must be an error")
	}
}

func TestFindLinkedWorkspaces(t *testing.T) {
	linked, _ := applyManagedBlock("name: app\n", "ws-a", "main", blockTestEntries, nil)
	found := findLinkedWorkspaces(linked)
	if len(found) != 1 || found[0].Workspace != "ws-a" || found[0].Line != 2 {
		t.Errorf("found = %+v", found)
	}
	if got := findLinkedWorkspaces("name: app\n"); len(got) != 0 {
		t.Errorf("a plain pubspec is not linked: %+v", got)
	}
}

func TestManagedBlockTakeOverRoundTripIsByteIdentical(t *testing.T) {
	cases := map[string]string{
		"leading comment":     "name: app\ndependency_overrides:\n  # manual one\n  pkg_a:\n    path: ../elsewhere\n  other: ^1.0.0\n",
		"middle entry":        "name: app\ndependency_overrides:\n  keep_me: ^1.0.0\n  pkg_a:\n    path: ../pkg_a\n  zed: ^3.0.0\n",
		"two, not contiguous": "name: app\ndependency_overrides:\n  pkg_a: ^1.0.0 # mine\n  keep_me: ^1.0.0\n\n  # b note\n  pkg_b:\n    path: ../b\n",
		"last, no final eol":  "name: app\ndependency_overrides:\n  keep_me: ^1.0.0\n  pkg_a:\n    path: ../pkg_a",
		"crlf":                "name: app\r\ndependency_overrides:\r\n  # c\r\n  pkg_a: ^1.0.0\r\n  zed: ^3.0.0\r\n",
	}
	takeOver := map[string]bool{"pkg_a": true, "pkg_b": true}
	for name, original := range cases {
		t.Run(name, func(t *testing.T) {
			linked, err := applyManagedBlock(original, "ws", "main", blockTestEntries, takeOver)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(linked, "# flutree:managed-begin"); n != 1 {
				t.Fatalf("a take-over merges into ONE managed block, found %d:\n%s", n, linked)
			}
			layout, err := layoutOverrides(linked, splitLines(linked))
			if err != nil {
				t.Fatalf("linked content is not valid YAML: %v\n%s", err, linked)
			}
			seen := map[string]int{}
			for _, e := range layout.entries {
				seen[e.name]++
			}
			if seen["pkg_a"] != 1 || seen["pkg_b"] != 1 {
				t.Fatalf("one managed entry per package expected, got %v:\n%s", seen, linked)
			}
			restored, _, err := stripManagedBlock(linked, "ws", nil)
			if err != nil {
				t.Fatal(err)
			}
			if restored != original {
				t.Fatalf("take-over round trip is not byte-identical\n--- original\n%q\n--- linked\n%q\n--- restored\n%q", original, linked, restored)
			}
		})
	}
}

func TestManagedBlockEditsDetectsChangedAddedAndRemovedLines(t *testing.T) {
	linked, err := applyManagedBlock(blockTestBase+"dependency_overrides:\n  other: ^2.0.0\n", "ws", "main", blockTestEntries, nil)
	if err != nil {
		t.Fatal(err)
	}
	if edits := managedBlockEdits(linked, "ws"); len(edits) != 0 {
		t.Fatalf("an untouched block has no edits: %+v", edits)
	}
	if edits := managedBlockEdits(strings.ReplaceAll(linked, "\n", "\r\n"), "ws"); len(edits) != 0 {
		t.Fatalf("line endings are not edits: %+v", edits)
	}
	if edits := managedBlockEdits(linked, "other-ws"); len(edits) != 0 {
		t.Fatalf("another workspace's block is not checked: %+v", edits)
	}

	changed := strings.Replace(linked, "ref: Feature/ABC-1/x", "ref: hand-edited", 1)
	edits := managedBlockEdits(changed, "ws")
	if len(edits) != 1 || len(edits[0].Changed) != 1 || !strings.Contains(edits[0].Changed[0], "ref: hand-edited") || edits[0].Missing != 1 {
		t.Errorf("a changed line = one changed, one gone: %+v", edits)
	}
	added := strings.Replace(linked, "# flutree:managed-end", "  # note\n# flutree:managed-end", 1)
	if edits := managedBlockEdits(added, "ws"); len(edits) != 1 || len(edits[0].Changed) != 1 || edits[0].Missing != 0 {
		t.Errorf("an added line: %+v", edits)
	}
	removed := strings.Replace(linked, "      path: packages/pkg_b\n", "", 1)
	if edits := managedBlockEdits(removed, "ws"); len(edits) != 1 || len(edits[0].Changed) != 0 || edits[0].Missing != 1 {
		t.Errorf("a removed line: %+v", edits)
	}

	// A block written before the fingerprint existed is never checked and still unlinks.
	var old []string
	for _, line := range splitLines(changed) {
		if !strings.Contains(line, "# flutree:sum") {
			old = append(old, line)
		}
	}
	if edits := managedBlockEdits(strings.Join(old, ""), "ws"); len(edits) != 0 {
		t.Errorf("an old block has no fingerprint: %+v", edits)
	}
	back, removal, err := stripManagedBlock(strings.Join(old, ""), "ws", nil)
	if err != nil || !removal.Removed || strings.Contains(back, "flutree:") {
		t.Errorf("an old block still unlinks: %v %v\n%s", err, removal, back)
	}
}
