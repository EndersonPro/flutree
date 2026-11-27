package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

// newPruneService wires prune with the real git, registry and config. The CLI
// and the MCP prune tool share it.
func newPruneService() *app.PruneService {
	git := &infraGit.Gateway{}
	reg := registry.NewDefault()
	cfg := app.NewConfigService(infraConfig.NewDefault())
	return app.NewPruneService(git, reg, app.NewCompleteService(git, reg, prompt.New())).WithStaleDays(cfg.StaleDays)
}

func newPruneCmd() *cobra.Command {
	var dryRun, yes bool
	var selectNames []string
	var staleDays int
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Find and remove workspaces that are merged, broken, missing or stale",
		Long: "Lists the workspaces that can be cleaned up, with size, age, dirty state and merge state, and removes them on request.\n\n" +
			"A workspace is a candidate when its branch is merged into origin/<base> in every repository (the local base when there is no origin ref), " +
			"when it is broken or missing, or when it is older than cleanup.stale_days (default 60; override once with --stale-days). " +
			"Age is the created_at of the registry entry, else the modification time of the workspace folder.\n\n" +
			"Without --yes and without a terminal it is a dry run: it prints the report and exits 0. In a terminal it offers a numbered selection. " +
			"--yes removes only the safe candidates: missing ones, and those with no uncommitted changes and nothing unmerged. A broken workspace whose folder still exists cannot be verified and needs --select. " +
			"A dirty or unmerged workspace is never removed unless named with --select, and the report lists what would be lost first (uncommitted files, unmerged commits). " +
			"Healthy worktrees go through the same flow as `flutree complete`; broken ones, which git cannot remove, have their folder and registry entry deleted, " +
			"only inside ~/Documents/worktrees and without following symlinks. Branches are never deleted.\n\n" +
			"--json prints the stable document with schema \"flutree.prune/v1\".",
		Example: `  flutree prune
  flutree prune --yes
  flutree prune --select wip-feature --yes
  flutree prune --stale-days 30 --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("stale-days") && staleDays < 1 {
				return domain.NewError(domain.CategoryInput, 2, "Invalid value for --stale-days.", "Use a positive whole number of days.", nil)
			}
			asJSON := jsonOutput(cmd)
			out := cmd.OutOrStdout()
			svc := newPruneService()
			input := domain.PruneInput{Select: selectNames, StaleDays: staleDays, Apply: yes && !dryRun}

			report, err := svc.Run(input)
			if err != nil {
				return err
			}

			if !yes && !dryRun && !asJSON && ui.SupportsInteractiveWizard() && len(report.Candidates) > 0 {
				renderPruneReport(out, report)
				chosen, err := promptPruneSelection(report, selectNames)
				if err != nil {
					return err
				}
				if len(chosen) == 0 {
					fmt.Fprintln(out, "Nothing selected; nothing was removed.")
					return nil
				}
				confirmed, err := prompt.New().Confirm(fmt.Sprintf("Remove %d workspace(s) (branches are kept)?", len(chosen)), false, false)
				if err != nil {
					return err
				}
				if !confirmed {
					fmt.Fprintln(out, "Cancelled; nothing was removed.")
					return nil
				}
				report, err = svc.Run(domain.PruneInput{Select: chosen, StaleDays: staleDays, Apply: true, Only: chosen})
				if err != nil {
					return err
				}
				renderPruneOutcome(out, report)
				return pruneFailure(report)
			}

			if asJSON {
				printJSON(out, report)
			} else {
				renderPruneReport(out, report)
				if input.Apply {
					renderPruneOutcome(out, report)
				}
			}
			return pruneFailure(report)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Only report; never remove anything (the default without --yes)")
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove the safe candidates without prompting (merged and clean, broken, missing)")
	cmd.Flags().StringSliceVar(&selectNames, "select", nil, "Workspace to remove even when dirty or unmerged (repeatable)")
	cmd.Flags().IntVar(&staleDays, "stale-days", 0, "Treat workspaces older than N days as stale (default: cleanup.stale_days, 60)")
	return cmd
}

func pruneFailure(report domain.PruneReport) error {
	for _, r := range report.Removed {
		if r.Status == domain.PruneFailed {
			return domain.NewError(domain.CategoryUnexpected, 1, "flutree prune could not remove every workspace.", "See the failed entries ("+r.Name+": "+r.Message+").", nil)
		}
	}
	return nil
}

// promptPruneSelection asks which candidates to remove with a numbered list.
// "safe" picks every safe candidate; the --select names are always included.
func promptPruneSelection(report domain.PruneReport, preselected []string) ([]string, error) {
	answer, err := prompt.New().AskText("Remove which workspaces? Numbers separated by commas, 'safe' for every safe one, empty to cancel", "", false)
	if err != nil {
		return nil, err
	}
	chosen := map[string]bool{}
	for _, name := range preselected {
		if name = strings.TrimSpace(name); name != "" {
			chosen[name] = true
		}
	}
	for _, token := range strings.Split(answer, ",") {
		token = strings.TrimSpace(token)
		switch {
		case token == "":
		case strings.EqualFold(token, "safe"):
			for _, c := range report.Candidates {
				if c.Safe {
					chosen[c.Name] = true
				}
			}
		default:
			i, err := strconv.Atoi(token)
			if err != nil || i < 1 || i > len(report.Candidates) {
				return nil, domain.NewError(domain.CategoryInput, 2, "Invalid selection '"+token+"'.", "Pick numbers from the list, or 'safe'.", err)
			}
			chosen[report.Candidates[i-1].Name] = true
		}
	}
	names := make([]string, 0, len(chosen))
	for _, c := range report.Candidates { // keep the list order
		if chosen[c.Name] {
			names = append(names, c.Name)
		}
	}
	for name := range chosen { // selected workspaces that are not candidates
		found := false
		for _, n := range names {
			found = found || n == name
		}
		if !found {
			names = append(names, name)
		}
	}
	return names, nil
}

func renderPruneReport(w io.Writer, report domain.PruneReport) {
	if len(report.Candidates) == 0 {
		fmt.Fprintf(w, "No prune candidates: nothing is merged, broken, missing or older than %d days.\n", report.StaleDays)
		return
	}
	fmt.Fprintf(w, "Prune candidates (stale after %d days):\n", report.StaleDays)
	for i, c := range report.Candidates {
		safety := "safe"
		if !c.Safe {
			safety = "needs --select"
		}
		fmt.Fprintf(w, "  %d. %s  [%s]\n", i+1, c.Name, safety)
		dirty := "clean"
		if c.Dirty {
			dirty = "dirty"
		}
		merge := "not merged"
		if c.Merged {
			merge = "merged"
		}
		fmt.Fprintf(w, "       size %s | age %dd | %s | %s | status %s | reasons: %s\n",
			domain.FormatBytes(c.SizeBytes), c.AgeDays, dirty, merge, statusWithReason(c), strings.Join(c.Reasons, ", "))
		if c.WouldLose != nil {
			fmt.Fprintf(w, "       would lose: %s\n", describeLoss(*c.WouldLose))
		}
	}
	if report.DryRun {
		fmt.Fprintf(w, "\nDry run: nothing was removed. --yes removes the %d safe candidate(s); name a dirty or unmerged workspace with --select <workspace> to remove it too. Branches are always kept.\n", report.Summary.Safe)
	}
}

func renderPruneOutcome(w io.Writer, report domain.PruneReport) {
	if len(report.Removed) == 0 {
		fmt.Fprintln(w, "\nNothing was removed.")
		return
	}
	fmt.Fprintln(w, "\nRemoved:")
	for _, r := range report.Removed {
		fmt.Fprintf(w, "  - %s: %s (%s)\n", r.Name, r.Status, r.Message)
	}
}

func statusWithReason(c domain.PruneCandidate) string {
	if c.Reason != "" {
		return c.Status + " (" + c.Reason + ")"
	}
	return c.Status
}

func describeLoss(l domain.PruneLoss) string {
	parts := []string{
		fmt.Sprintf("%d uncommitted file(s)", l.UncommittedFiles),
		fmt.Sprintf("%d unmerged commit(s)", l.UnmergedCommits),
	}
	if l.Unverified > 0 {
		parts = append(parts, fmt.Sprintf("%d worktree(s) that could not be compared with their base", l.Unverified))
	}
	return strings.Join(parts, ", ")
}
