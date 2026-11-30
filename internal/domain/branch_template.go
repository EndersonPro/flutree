package domain

import (
	"fmt"
	"regexp"
	"strings"
)

// Branch template placeholders. {name} and {desc} are slugified (lowercase,
// letters and digits separated by "-"); {ticket} is used verbatim, so its case
// is kept.
const (
	PlaceholderName   = "{name}"
	PlaceholderTicket = "{ticket}"
	PlaceholderDesc   = "{desc}"
)

var (
	branchPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)
	slugUnsafe        = regexp.MustCompile(`[^a-z0-9]+`)
	hasWhitespace     = regexp.MustCompile(`\s`)
)

// SlugifyName lowercases s and replaces every run of characters other than
// letters and digits with "-". It returns "" when nothing is left.
func SlugifyName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugUnsafe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// BranchTemplateValues are the inputs a branch template is expanded with.
type BranchTemplateValues struct {
	// Name is the workspace name (slugified for {name}).
	Name string
	// Ticket is used verbatim for {ticket}.
	Ticket string
	// Desc is slugified for {desc}.
	Desc string
}

// DeriveWorkspaceName decides the workspace name when the user gave none but
// gave a ticket and/or a description: the slug of "<ticket>-<desc>" (for
// example ABC-123 and "refactor taxes" give abc-123-refactor-taxes). It
// returns "" when neither is usable.
func DeriveWorkspaceName(ticket, desc string) string {
	return SlugifyName(strings.TrimSpace(ticket) + " " + strings.TrimSpace(desc))
}

// ValidateBranchTemplate requires at least one of {name}, {ticket} or {desc}
// (otherwise every workspace would get the same branch) and rejects any other
// placeholder.
func ValidateBranchTemplate(tmpl string) error {
	if strings.TrimSpace(tmpl) == "" {
		return fmt.Errorf("The template cannot be empty.")
	}
	found := false
	for _, ph := range branchPlaceholder.FindAllString(tmpl, -1) {
		switch ph {
		case PlaceholderName, PlaceholderTicket, PlaceholderDesc:
			found = true
		default:
			return fmt.Errorf("Unknown placeholder %s. Supported: {name}, {ticket}, {desc}.", ph)
		}
	}
	if !found {
		return fmt.Errorf("The template must contain {name}, {ticket} or {desc}, for example feature/{name} or feature/{ticket}/{desc}.")
	}
	return nil
}

// ExpandBranchTemplate renders tmpl. A placeholder the template uses whose
// value is missing is an input error naming the flag (and MCP argument) to
// pass.
func ExpandBranchTemplate(tmpl string, v BranchTemplateValues) (string, error) {
	missing := func(flag string) error {
		return NewError(CategoryInput, 2,
			fmt.Sprintf("Branch template '%s' needs --%s.", tmpl, flag),
			fmt.Sprintf("Ask the user for the %s and pass --%s (MCP argument `%s`), or pass --branch to name the branch explicitly.", flag, flag, flag), nil)
	}
	if err := ValidateBranchTemplate(tmpl); err != nil {
		return "", NewError(CategoryInput, 2, "Invalid branch template.", err.Error(), nil)
	}
	out := tmpl
	if strings.Contains(out, PlaceholderName) {
		name := SlugifyName(v.Name)
		if name == "" {
			name = "workspace"
		}
		out = strings.ReplaceAll(out, PlaceholderName, name)
	}
	if strings.Contains(out, PlaceholderTicket) {
		ticket := strings.TrimSpace(v.Ticket)
		if ticket == "" {
			return "", missing("ticket")
		}
		if hasWhitespace.MatchString(ticket) {
			return "", NewError(CategoryInput, 2, fmt.Sprintf("Invalid --ticket '%s'.", ticket), "A ticket is used verbatim in the branch name and cannot contain whitespace.", nil)
		}
		out = strings.ReplaceAll(out, PlaceholderTicket, ticket)
	}
	if strings.Contains(out, PlaceholderDesc) {
		if strings.TrimSpace(v.Desc) == "" {
			return "", missing("desc")
		}
		desc := SlugifyName(v.Desc)
		if desc == "" {
			return "", NewError(CategoryInput, 2, fmt.Sprintf("Invalid --desc '%s'.", v.Desc), "The description needs at least one letter or digit.", nil)
		}
		out = strings.ReplaceAll(out, PlaceholderDesc, desc)
	}
	return out, nil
}

// ValidateBranchPattern checks that pattern is a valid Go regular expression.
func ValidateBranchPattern(pattern string) error {
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("The pattern cannot be empty.")
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("Not a valid regular expression: %v.", err)
	}
	return nil
}

// CheckBranchPattern refuses a branch that does not match pattern (an empty
// pattern matches everything). source says where the pattern comes from
// ("project", "profile:<name>"...) and is shown in the hint. The match is
// case-sensitive and unanchored: use ^...$ to match the whole branch.
func CheckBranchPattern(pattern string, source ConfigSource, branch string) error {
	if pattern == "" {
		return nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return NewError(CategoryInput, 2, fmt.Sprintf("Invalid branch_pattern '%s'.", pattern), err.Error(), nil)
	}
	if re.MatchString(branch) {
		return nil
	}
	hint := "Pass a branch that matches the pattern (--branch, or --ticket/--desc with a branch_template), or change branch_pattern."
	if source != "" && source != ConfigSourceDefault {
		hint = fmt.Sprintf("branch_pattern comes from the %s config. ", source) + hint
	}
	return NewError(CategoryInput, 2,
		fmt.Sprintf("Branch '%s' does not match the branch_pattern '%s'.", branch, pattern), hint,
		nil)
}
