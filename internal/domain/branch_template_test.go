package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestExpandBranchTemplate(t *testing.T) {
	cases := []struct {
		name string
		tmpl string
		v    BranchTemplateValues
		want string
	}{
		{"name only is the old behavior", "feature/{name}", BranchTemplateValues{Name: "My Task_1"}, "feature/my-task-1"},
		{"ticket keeps its case, desc is a slug", "feature/{ticket}/{desc}", BranchTemplateValues{Ticket: "ABC-123", Desc: "Refactor  taxes!"}, "feature/ABC-123/refactor-taxes"},
		{"all three", "{ticket}/{name}-{desc}", BranchTemplateValues{Name: "W", Ticket: "Abc-1", Desc: "x y"}, "Abc-1/w-x-y"},
		{"a placeholder may repeat", "{ticket}/{ticket}", BranchTemplateValues{Ticket: "T-1"}, "T-1/T-1"},
		{"values the template does not use are ignored", "feature/{name}", BranchTemplateValues{Name: "a", Ticket: "T-1", Desc: "d"}, "feature/a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExpandBranchTemplate(tc.tmpl, tc.v)
			if err != nil || got != tc.want {
				t.Fatalf("ExpandBranchTemplate(%q) = %q, %v; want %q", tc.tmpl, got, err, tc.want)
			}
		})
	}
}

func TestExpandBranchTemplateMissingValueNamesTheFlag(t *testing.T) {
	_, err := ExpandBranchTemplate("feature/{ticket}/{desc}", BranchTemplateValues{Desc: "x"})
	var app *AppError
	if !errors.As(err, &app) || app.Category != CategoryInput || app.Code != 2 {
		t.Fatalf("want an input error, got %v", err)
	}
	if app.Message != "Branch template 'feature/{ticket}/{desc}' needs --ticket." {
		t.Errorf("message = %q", app.Message)
	}
	_, err = ExpandBranchTemplate("feature/{ticket}/{desc}", BranchTemplateValues{Ticket: "A-1"})
	if !errors.As(err, &app) || !strings.HasSuffix(app.Message, "needs --desc.") {
		t.Errorf("want a message naming --desc, got %v", err)
	}
	if _, err = ExpandBranchTemplate("feature/{ticket}", BranchTemplateValues{Ticket: "A 1"}); err == nil {
		t.Error("a ticket with whitespace must be refused")
	}
}

func TestValidateBranchTemplate(t *testing.T) {
	for _, ok := range []string{"feature/{name}", "feature/{ticket}", "{desc}", "feature/{ticket}/{desc}", "x/{name}/{name}"} {
		if err := ValidateBranchTemplate(ok); err != nil {
			t.Errorf("%q must be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "  ", "feature/x", "feature/{other}", "feature/{name}/{id}"} {
		if err := ValidateBranchTemplate(bad); err == nil {
			t.Errorf("%q must be invalid", bad)
		}
	}
}

func TestDeriveWorkspaceName(t *testing.T) {
	for _, tc := range []struct{ ticket, desc, want string }{
		{"ABC-123", "refactor taxes", "abc-123-refactor-taxes"},
		{"ABC-123", "", "abc-123"},
		{"", "Refactor Taxes", "refactor-taxes"},
		{"", "", ""},
		{"!!", "", ""},
	} {
		if got := DeriveWorkspaceName(tc.ticket, tc.desc); got != tc.want {
			t.Errorf("DeriveWorkspaceName(%q, %q) = %q, want %q", tc.ticket, tc.desc, got, tc.want)
		}
	}
}

func TestBranchPattern(t *testing.T) {
	if err := ValidateBranchPattern("^feature/[A-Z]+-[0-9]+/.+$"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateBranchPattern("(["); err == nil {
		t.Error("an invalid regular expression must be refused")
	}
	if err := CheckBranchPattern("", ConfigSourceDefault, "anything"); err != nil {
		t.Errorf("no pattern accepts everything: %v", err)
	}
	pattern := "^feature/[A-Z]+-[0-9]+/.+$"
	if err := CheckBranchPattern(pattern, ConfigSourceProject, "feature/ABC-123/refactor-taxes"); err != nil {
		t.Errorf("matching branch refused: %v", err)
	}
	err := CheckBranchPattern(pattern, ConfigSourceProject, "feature/abc-123/refactor-taxes")
	var app *AppError
	if !errors.As(err, &app) || app.Category != CategoryInput || app.Code != 2 || !strings.Contains(app.Message, pattern) {
		t.Errorf("want an input error showing the pattern, got %v", err)
	}
}

func TestProfileBranchPatternValidatedAndFlattened(t *testing.T) {
	p := Profile{Match: ProfileMatch{Package: "app"}, BranchPattern: "(["}
	if err := p.Validate("acme"); err == nil {
		t.Error("an invalid branch_pattern must be refused")
	}
	p.BranchPattern = " ^feature/.+$ "
	p = p.Normalize()
	if err := p.Validate("acme"); err != nil {
		t.Fatal(err)
	}
	if p.Flatten()["branch_pattern"] != "^feature/.+$" {
		t.Errorf("flatten = %v", p.Flatten())
	}
}
