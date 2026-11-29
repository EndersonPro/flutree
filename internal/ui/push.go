package ui

import (
	"fmt"
	"io"

	"github.com/EndersonPro/flutree/internal/domain"
)

// RenderPush prints the report of `flutree push` as plain text: the ordered
// plan, then (when it pushed) what was pushed, what failed and what was not
// attempted.
func RenderPush(w io.Writer, result domain.PushResult) {
	title := "push"
	if result.DryRun {
		title += " (plan: nothing was pushed)"
	}
	fmt.Fprintf(w, "%s %s\n", title, result.Workspace)
	for _, step := range result.Plan {
		if step.Action == domain.PushActionSkip {
			fmt.Fprintf(w, "  %d. [skip] %s (%s): %s\n", step.Order, step.Repo, step.Branch, step.Reason)
			continue
		}
		cmd := "git push origin " + step.Branch
		if step.SetUpstream {
			cmd = "git push -u origin " + step.Branch
		}
		fmt.Fprintf(w, "  %d. [push] %s (%s): %s\n       %s  (in %s)\n", step.Order, step.Repo, step.Branch, step.Reason, cmd, step.Path)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "[WARN] %s\n", warning)
	}
	if result.Applied {
		for _, p := range result.Pushed {
			fmt.Fprintf(w, "[pushed] %s (%s)\n", p.Repo, p.Branch)
		}
		if f := result.Failed; f != nil {
			fmt.Fprintf(w, "[FAILED] %s (%s): %s\n         %s\n", f.Repo, f.Branch, f.Message, f.Hint)
			if f.Output != "" {
				fmt.Fprintf(w, "         git said: %s\n", f.Output)
			}
		}
		for _, p := range result.NotAttempted {
			fmt.Fprintf(w, "[not attempted] %s (%s)\n", p.Repo, p.Branch)
		}
		return
	}
	if len(result.ToPush()) == 0 {
		fmt.Fprintln(w, "Nothing to push.")
		return
	}
	if result.DryRun {
		fmt.Fprintf(w, "Run 'flutree push %s --yes' to push in this order (never forced).\n", result.Workspace)
	}
}
