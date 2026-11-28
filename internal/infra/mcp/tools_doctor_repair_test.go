package mcp

import (
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestDoctorToolDescribesMCPRepair(t *testing.T) {
	tool := buildDoctorTool()
	for _, want := range []string{"repair_mcp_entry", ".flutree-bak-", "applied[].backup"} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("doctor description must mention %q", want)
		}
	}
}

func TestDescribeDoctorFixesShowsRepairDiff(t *testing.T) {
	got := describeDoctorFixes([]domain.DoctorFix{{
		Action: domain.DoctorFixRepairMCP, Subject: "cursor", Description: "repair the flutree MCP entry of cursor",
		Diff: "-  command: /old\n+  command: /new",
	}})
	if !strings.Contains(got, "-  command: /old") || !strings.Contains(got, "+  command: /new") {
		t.Fatalf("the confirmation must show the diff:\n%s", got)
	}
}
