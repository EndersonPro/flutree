package main

import (
	"fmt"
	"io"
	"path/filepath"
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
	configRepo := infraConfig.NewDefault()
	cfg := app.NewConfigService(configRepo)
	return app.NewPruneService(git, reg, app.NewCompleteService(git, reg, prompt.New())).
		WithStaleDays(cfg.StaleDays).
		WithProfiles(newProfileService(configRepo)).
		WithWorktreesRoot(filepath.Dir(reg.Path)).
		WithDefaultBase(newDefaultBaseSource(reg))
}

// newDefaultBaseSource reads the configured default base of a repository (the
// project section of the local config) for prune and doctor, which use it to
// infer the base of a record without base_branch.
func newDefaultBaseSource(reg app.RegistryPort) app.DefaultBaseSource {
	configRepo := infraConfig.NewDefault()
	resolver := app.NewConfigResolver(newProjectLoader(configRepo), app.NewConfigService(configRepo))
	return app.NewDefaultBaseSource(resolver, reg)
}

func newPruneCmd() *cobra.Command {
	var dryRun, yes, nonInteractive, all, includeUnregistered bool
	var selectNames []string
	var staleDays int
	var base string
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Find and remove workspaces that are merged, broken, missing or stale",
		Long: "Lists the workspaces that can be cleaned up, with size, age, dirty state and merge state, and removes them on request.\n\n" +
			"A workspace is a candidate when its branch is merged into origin/<base> in every repository (the local base when there is no origin ref), " +
			"when it is broken or missing, or when it is older than cleanup.stale_days (default 60; override once with --stale-days). " +
			"Age is the created_at of the registry entry, else the modification time of the workspace folder; --stale-days 0 treats every workspace as stale.\n\n" +
			"A workspace is merged also when its branch was squash- or rebase-merged (its content is already in the base) or, with the GitHub CLI available, when origin deleted the branch and its pull request is merged; " +
			"a merge state that cannot be told stays unmerged. A worktree recorded without a base branch gets an inferred base: the configured default base of the repository, then origin/HEAD, then the closest of develop, main and master " +
			"(base_inferred in --json, marked in the text); --base <branch> forces the base for every check. When several bases are equally close (for example develop and main) prune never picks one silently: the worktree is marked base_ambiguous in --json with base_candidates (its merge state against each tied base) and the text names them; merged into only some of them it counts as unverified and is never removed by --yes, and --base decides.\n\n" +
			"Without --yes and without a terminal it is a dry run: it prints the report and exits 0. In a terminal it offers a numbered selection. " +
			"--yes removes only the safe candidates: missing ones, and those with no uncommitted changes and nothing unmerged. A broken workspace whose folder still exists cannot be verified and needs --select. " +
			"A dirty or unmerged workspace is never removed unless named with --select, and the report lists what would be lost first (uncommitted files, unmerged commits). " +
			"Healthy worktrees go through the same flow as `flutree complete`; broken ones, which git cannot remove, have their folder and registry entry deleted, " +
			"only inside ~/Documents/worktrees and without following symlinks. Branches are never deleted.\n\n" +
			"--all selects every registered workspace (still showing what would be lost, and still needing --yes or the interactive confirmation). " +
			"A workspace whose folders are already gone is removed whatever its layout (registry entry and git worktree metadata), exactly like `flutree complete` and `flutree doctor --fix`.\n\n" +
			"Folders under ~/Documents/worktrees that the registry does not know are always listed, classified as live_worktree (a git worktree of a source repository; one the registry does not know is resolved from the gitdir in its .git file, owner_from_gitdir in --json), " +
			"dead_git (a checkout whose git metadata is gone; its unpushed work cannot be verified, for example \"cannot verify unpushed work: branch <b> not found locally or on origin\"), " +
			"empty_or_non_git (an empty or plain folder, or a symlink) or foreign_git (a checkout whose owning repository cannot be resolved; never removed). " +
			"--include-unregistered lets prune remove them under the same rules: --yes removes only the safe ones (empty folders, symlinks as links, clean live worktrees with nothing unmerged); " +
			"the others are named with --select <path relative to ~/Documents/worktrees>. Live worktrees go through `git worktree remove` in their owning repository. When the folders of a workspace are already gone, removed[].git_metadata (and the text) says per worktree whether git's metadata was removed; it never claims so when git still lists the worktree: that workspace is reported as failed, its registry entry is kept for a retry, git_metadata[].manual_fix (also printed in the text) holds the exact commands to run by hand, and prune exits non-zero.\n\n" +
			"--json prints the stable document with schema \"flutree.prune/v1\".",
		Example: `  flutree prune
  flutree prune --yes
  flutree prune --select wip-feature --yes
  flutree prune --stale-days 30 --json
  flutree prune --all --yes
  flutree prune --include-unregistered --yes
  flutree prune --base develop`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("stale-days") && staleDays < 0 {
				return domain.NewError(domain.CategoryInput, 2, "Invalid value for --stale-days.", "Use a whole number of days; 0 treats every workspace as stale.", nil)
			}
			asJSON := jsonOutput(cmd)
			out := cmd.OutOrStdout()
			svc := newPruneService()
			staleSet := cmd.Flags().Changed("stale-days")
			input := domain.PruneInput{
				Select: selectNames, StaleDays: staleDays, StaleDaysSet: staleSet, Apply: yes && !dryRun,
				All: all, IncludeUnregistered: includeUnregistered, Base: base,
			}

			report, err := svc.Run(input)
			if err != nil {
				return err
			}

			if planOnlyRequested(nonInteractive, yes, dryRun) && len(selectablePruneNames(report, includeUnregistered)) > 0 {
				return planOnly(cmd, "prune", report, func(w io.Writer) { renderPruneReport(w, report) })
			}

			if !yes && !dryRun && !nonInteractive && !asJSON && ui.SupportsInteractiveWizard() && len(selectablePruneNames(report, includeUnregistered)) > 0 {
				renderPruneReport(out, report)
				preselected := selectNames
				if all {
					preselected = append(append([]string{}, selectNames...), selectablePruneNames(report, includeUnregistered)...)
				}
				chosen, err := promptPruneSelection(report, preselected, includeUnregistered)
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
				report, err = svc.Run(domain.PruneInput{
					Select: chosen, StaleDays: staleDays, StaleDaysSet: staleSet, Apply: true, Only: chosen,
					IncludeUnregistered: includeUnregistered, Base: base,
				})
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
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	cmd.Flags().StringSliceVar(&selectNames, "select", nil, "Workspace to remove even when dirty or unmerged (repeatable)")
	cmd.Flags().IntVar(&staleDays, "stale-days", 0, "Treat workspaces older than N days as stale (default: cleanup.stale_days, 60; 0 = everything is stale)")
	cmd.Flags().BoolVar(&all, "all", false, "Select every registered workspace (the report still shows what would be lost; removal still needs --yes or the confirmation)")
	cmd.Flags().BoolVar(&includeUnregistered, "include-unregistered", false, "Also remove the unregistered folders under ~/Documents/worktrees (safe ones with --yes, the others named with --select <relative path>)")
	cmd.Flags().StringVar(&base, "base", "", "Force this base branch for every merge check (default: the recorded base, else an inferred one)")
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

// selectablePruneNames lists, in the order the report numbers them, the
// candidates and (with includeUnregistered) the removable unregistered folders.
func selectablePruneNames(report domain.PruneReport, includeUnregistered bool) []string {
	names := make([]string, 0, len(report.Candidates))
	for _, c := range report.Candidates {
		names = append(names, c.Name)
	}
	if includeUnregistered {
		for _, e := range report.Unregistered {
			if e.Removable {
				names = append(names, e.Name)
			}
		}
	}
	return names
}

// promptPruneSelection asks which candidates to remove with a numbered list.
// "safe" picks every safe candidate; the --select names are always included.
func promptPruneSelection(report domain.PruneReport, preselected []string, includeUnregistered bool) ([]string, error) {
	answer, err := prompt.New().AskText("Remove which workspaces? Numbers separated by commas, 'safe' for every safe one, empty to cancel", "", false)
	if err != nil {
		return nil, err
	}
	selectable := selectablePruneNames(report, includeUnregistered)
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
			if includeUnregistered {
				for _, e := range report.Unregistered {
					if e.Removable && e.Safe {
						chosen[e.Name] = true
					}
				}
			}
		default:
			i, err := strconv.Atoi(token)
			if err != nil || i < 1 || i > len(selectable) {
				return nil, domain.NewError(domain.CategoryInput, 2, "Invalid selection '"+token+"'.", "Pick numbers from the list, or 'safe'.", err)
			}
			chosen[selectable[i-1]] = true
		}
	}
	names := make([]string, 0, len(chosen))
	for _, name := range selectable { // keep the list order
		if chosen[name] {
			names = append(names, name)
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
	} else {
		fmt.Fprintf(w, "Prune candidates (stale after %d days):\n", report.StaleDays)
	}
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
		for _, wt := range c.Worktrees {
			if line := worktreeNote(wt); line != "" {
				fmt.Fprintf(w, "       %s\n", line)
			}
		}
		if c.WouldLose != nil {
			fmt.Fprintf(w, "       would lose: %s\n", describeLoss(*c.WouldLose))
		}
	}
	if len(report.Unregistered) > 0 {
		fmt.Fprintf(w, "\nUnregistered folders under the workspaces root (not in the registry):\n")
		for _, e := range report.Unregistered {
			safety := "safe"
			switch {
			case !e.Removable:
				safety = "never removed"
			case !e.Safe:
				safety = "needs --select"
			}
			fmt.Fprintf(w, "  - %s  [%s, %s]\n", e.Name, e.Kind, safety)
			if e.OwnerFromGitdir {
				fmt.Fprintf(w, "       owner: %s (not in the registry; resolved from the folder's .git file, removed with git worktree remove there)\n", e.RepoRoot)
			}
			if e.Warning != "" {
				fmt.Fprintf(w, "       %s\n", e.Warning)
			}
			if e.WouldLose != nil {
				fmt.Fprintf(w, "       would lose: %s\n", describeLoss(*e.WouldLose))
			}
		}
		fmt.Fprintf(w, "  Add --include-unregistered to remove them (--yes removes the safe ones; name the others with --select <path above>).\n")
	}
	if report.DryRun && len(report.Candidates) > 0 {
		fmt.Fprintf(w, "\nDry run: nothing was removed. --yes removes the %d safe candidate(s); name a dirty or unmerged workspace with --select <workspace> to remove it too. Branches are always kept.\n", report.Summary.Safe)
	}
}

// worktreeNote reports, for one worktree of a candidate, the inferred base, the
// merge evidence when it is not a plain merge, and what cannot be verified.
func worktreeNote(wt domain.PruneWorktree) string {
	var parts []string
	if wt.BaseInferred && wt.BaseBranch != "" {
		parts = append(parts, fmt.Sprintf("base %s (inferred: %s)", wt.BaseBranch, wt.BaseSource))
	}
	if wt.Merged && wt.MergeMethod != "" && wt.MergeMethod != "ancestor" {
		parts = append(parts, "merged via "+wt.MergeMethod)
	}
	if wt.Warning != "" {
		parts = append(parts, wt.Warning)
	}
	if len(parts) == 0 {
		return ""
	}
	return wt.Name + ": " + strings.Join(parts, "; ")
}

func renderPruneOutcome(w io.Writer, report domain.PruneReport) {
	if len(report.Removed) == 0 {
		fmt.Fprintln(w, "\nNothing was removed.")
		return
	}
	fmt.Fprintln(w, "\nRemoved:")
	for _, r := range report.Removed {
		fmt.Fprintf(w, "  - %s: %s (%s)\n", r.Name, r.Status, r.Message)
		for _, m := range r.GitMetadata {
			if len(m.ManualFix) == 0 {
				continue
			}
			fmt.Fprintf(w, "      Manual fix for %s (git: %s):\n", m.Name, m.Message)
			for _, c := range m.ManualFix {
				fmt.Fprintf(w, "        %s\n", c)
			}
		}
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
