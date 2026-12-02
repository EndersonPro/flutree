package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	infraSDK "github.com/EndersonPro/flutree/internal/infra/sdk"
	"github.com/spf13/cobra"
)

// addNonInteractiveFlags registers the two flags every command that can ask or
// write shares: --non-interactive (never prompt) and --yes (accept the plan
// that was shown). A flag the command already registered keeps its definition.
//
// Contract: with --non-interactive and without --yes a command prints its plan
// and exits with domain.ExitCodePlanOnly (4, category plan_only) having changed
// nothing; with --yes it applies the plan. Without --non-interactive each
// command keeps its own behavior (prompt in a terminal, refuse without one).
func addNonInteractiveFlags(cmd *cobra.Command, nonInteractive, yes *bool) {
	f := cmd.Flags()
	if f.Lookup("non-interactive") == nil {
		f.BoolVar(nonInteractive, "non-interactive", false, "Never prompt. Without --yes the command prints its plan, changes nothing and exits 4 (category plan_only)")
	}
	if f.Lookup("yes") == nil {
		f.BoolVar(yes, "yes", false, "Accept the plan and apply it without asking (with --non-interactive: required to apply, otherwise the command only prints the plan and exits 4)")
	}
}

// planOnlyRequested reports whether a command must stop after showing its plan:
// --non-interactive was passed explicitly, --yes was not, and the command is
// not already a dry run (which has its own exit code).
func planOnlyRequested(nonInteractive, yes, dryRun bool) bool {
	return nonInteractive && !yes && !dryRun
}

// planOnly renders the plan (render writes the text form; asJSON prints plan as
// the stdout document) and returns the plan_only error that exits 4. The plan
// also travels in the JSON error envelope as details.plan.
func planOnly(cmd *cobra.Command, command string, plan any, render func(w io.Writer)) error {
	if jsonOutput(cmd) {
		printJSON(cmd.OutOrStdout(), plan)
	} else if render != nil {
		render(cmd.OutOrStdout())
	}
	return domain.NewPlanOnlyError(command, plan)
}

// exitPlanOnly reports a plan_only outcome (stderr text or JSON envelope) and
// exits with its code. It returns false for any other error.
func exitPlanOnly(appErr *domain.AppError, asJSON bool) bool {
	if appErr == nil || appErr.Category != domain.CategoryPlanOnly {
		return false
	}
	if asJSON {
		printJSON(os.Stderr, map[string]any{"error": map[string]any{
			"category": string(appErr.Category),
			"code":     domain.ExitCodePlanOnly,
			"message":  appErr.Message,
			"hint":     appErr.Hint,
			"details":  appErr.Details,
		}})
	} else {
		fmt.Fprintf(os.Stderr, "[%s] %s\nHint: %s\n", appErr.Category, appErr.Message, appErr.Hint)
	}
	os.Exit(domain.ExitCodePlanOnly)
	return true
}

// planOnlyAfterRendered is planOnly for commands that already printed the text
// plan before they knew they would stop.
func planOnlyAfterRendered(cmd *cobra.Command, command string, plan any) error {
	return planOnly(cmd, command, plan, nil)
}

// PlanSchema identifies the plan document of commands that have no richer plan
// of their own (complete, unlink-remote).
const PlanSchema = "flutree.plan/v1"

type plannedWorktree struct {
	Repo   string `json:"repo"`
	Role   string `json:"role"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Dirty  bool   `json:"dirty,omitempty"`
}

// genericPlan is what complete and unlink-remote print before they change
// anything: the command, the workspace, each action in words and the worktrees
// it touches.
type genericPlan struct {
	Schema    string            `json:"schema"`
	Command   string            `json:"command"`
	Workspace string            `json:"workspace"`
	Actions   []string          `json:"actions"`
	Worktrees []plannedWorktree `json:"worktrees,omitempty"`
	Options   map[string]any    `json:"options,omitempty"`
	// PinnedDependencies is the exact diff and checked state of every
	// unlink-remote --pin-dependency edit (nothing is written).
	PinnedDependencies []domain.UnlinkRemotePinnedDependency `json:"pinned_dependencies,omitempty"`
	// Covered is what the pinned refs cover (unlink-remote --pin-dependency).
	Covered []domain.UnlinkRemoteCovered `json:"covered,omitempty"`
	// Warnings are notes of the plan, for example a ref not checked on origin.
	Warnings []string `json:"warnings,omitempty"`
}

// buildWorkspacePlan reads the validated status of a workspace and lists its
// worktrees. It changes nothing.
func buildWorkspacePlan(command, workspace string, actions []string, options map[string]any) (genericPlan, error) {
	status, err := app.NewInspectService(&infraGit.Gateway{}, &infraSDK.Gateway{}, registry.NewDefault()).WorkspaceStatus(workspace)
	if err != nil {
		return genericPlan{}, err
	}
	plan := genericPlan{Schema: PlanSchema, Command: command, Workspace: workspace, Actions: actions, Options: options}
	for _, wt := range append([]domain.WorktreeStatus{status.Root}, status.Packages...) {
		if wt.Path == "" {
			continue
		}
		plan.Worktrees = append(plan.Worktrees, plannedWorktree{Repo: wt.Name, Role: wt.Role, Path: wt.Path, Branch: wt.Branch, Dirty: wt.Dirty})
	}
	return plan, nil
}

func renderGenericPlan(w io.Writer, plan genericPlan) {
	fmt.Fprintf(w, "Plan: %s %s\n", plan.Command, plan.Workspace)
	for _, action := range plan.Actions {
		fmt.Fprintf(w, "  - %s\n", action)
	}
	for _, wt := range plan.Worktrees {
		dirty := ""
		if wt.Dirty {
			dirty = " [uncommitted changes]"
		}
		fmt.Fprintf(w, "  %s %s (branch %s)%s\n", wt.Role, wt.Path, wt.Branch, dirty)
	}
	for _, pin := range plan.PinnedDependencies {
		checked := "not checked on origin"
		if pin.Checked {
			checked = "checked on origin"
		}
		fmt.Fprintf(w, "  diff of %s (%s):\n", pin.Package, checked)
		for _, line := range strings.Split(strings.TrimRight(pin.Diff, "\n"), "\n") {
			fmt.Fprintf(w, "    %s\n", line)
		}
	}
	for _, c := range plan.Covered {
		fmt.Fprintf(w, "  [%s] %s: %s\n", c.Status, c.Package, c.Reason)
	}
	for _, warning := range plan.Warnings {
		fmt.Fprintf(w, "  [WARN] %s\n", warning)
	}
	fmt.Fprintln(w, "Nothing was changed. Re-run with --yes to apply this plan.")
}
