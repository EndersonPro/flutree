package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

// newDoctorService wires the doctor with the real git, registry and MCP check.
// The CLI and the MCP doctor tool share it.
func newDoctorService() *app.DoctorService {
	reg := registry.NewDefault()
	return app.NewDoctorService(&infraGit.Gateway{}, reg).
		WithWorktreesRoot(filepath.Dir(reg.Path)).
		WithDefaultBase(newDefaultBaseSource(reg)).
		WithMCPCheck(mcpDoctorItems).
		WithMCPRepair(mcpRepairer{})
}

func newDoctorCmd() *cobra.Command {
	var fix, yes, nonInteractive, pruneWorktrees bool
	var base string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose the flutree state (registry, worktrees, source repos, branches, disk, MCP binary)",
		Long: "Read-only health report: registry entries whose folder is gone and orphan worktree folders (a live worktree of a repository the registry does not know is resolved from its .git file and offered to `flutree prune --include-unregistered`), broken worktrees, " +
			"prunable `git worktree list --porcelain` entries per source repository, workspaces whose source clone no longer " +
			"exists, branches already merged into origin/<base> (the local base when there is no origin ref; also squash or rebase merges; a record without a recorded base gets an inferred one, marked base_inferred, and --base <branch> forces it; when several bases are equally close the item carries base_ambiguous and base_candidates and nothing is acted on), dirty worktrees, " +
			"disk size per workspace and the health of the MCP binary. A git_refs check appears only when it finds something: " +
			"a worktree whose HEAD does not resolve [ERR] (with what to check: symbolic-ref HEAD and a ref path spelled with other case) " +
			"and a source repository with a local branch literally named origin/<x> [WARN], which makes refs ambiguous (never deleted).\n\n" +
			"Output is grouped by check with [OK]/[WARN]/[ERR]; --json prints the stable document with schema \"flutree.doctor/v1\". " +
			"Exit code 0 when there is no [ERR], 1 otherwise.\n\n" +
			"--fix lists the safe actions (remove registry entries whose folder is gone; remove the git metadata of those flutree worktrees in their source repositories, never touching other worktrees)" +
			", asks for confirmation (or pass --yes when there is no terminal) and applies only those. " +
			"Entries of the flutree MCP server in AI client configs that point to a missing or version-pinned binary (for example a deleted Homebrew Cellar path) are repaired too: the plan shows the diff per file, each file is backed up to <file>.flutree-bak-<timestamp> first, and only the command of the flutree entry is rewritten to the stable path (same as `flutree mcp install --repair`). " +
			"--prune-worktrees (with --fix) also plans `git worktree prune` in every known source repository that still lists worktrees whose folder is gone, which drops the git metadata of non-flutree ones too. " +
			"It never deletes folders or branches: removing folders is what `flutree prune` is for.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if pruneWorktrees && !fix {
				return domain.NewError(domain.CategoryInput, 2, "--prune-worktrees needs --fix.", "Run: flutree doctor --fix --prune-worktrees", nil)
			}
			service := newDoctorService()
			opts := domain.DoctorOptions{Base: base, PruneWorktrees: pruneWorktrees}
			report, err := service.DiagnoseWith(opts)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			asJSON := jsonOutput(cmd)

			if fix && len(report.Fixes) > 0 {
				// Planned fixes go to stderr in JSON mode so stdout stays one document.
				planOut := out
				if asJSON {
					planOut = cmd.ErrOrStderr()
				}
				stopAfterPlan := planOnlyRequested(nonInteractive, yes, false)
				if stopAfterPlan && asJSON {
					// stdout is the report, stderr is only the plan_only envelope.
					printJSON(out, report)
					return domain.NewPlanOnlyError("doctor --fix", map[string]any{"fixes": report.Fixes})
				}
				fmt.Fprintln(planOut, "Safe fixes:")
				for _, f := range report.Fixes {
					fmt.Fprintf(planOut, "  - %s\n", f.Description)
					printIndented(planOut, f.Diff, "      ")
				}
				if stopAfterPlan {
					return domain.NewPlanOnlyError("doctor --fix", map[string]any{"fixes": report.Fixes})
				}
				noPrompt := nonInteractive || asJSON || !ui.SupportsInteractiveWizard()
				confirmed, err := prompt.New().Confirm("Apply these fixes?", noPrompt, yes)
				if err != nil {
					return err
				}
				if confirmed {
					applied := service.ApplyFixes(report.Fixes)
					report, err = service.DiagnoseWith(opts)
					if err != nil {
						return err
					}
					report.Applied = applied
				}
			}

			if asJSON {
				printJSON(out, report)
			} else {
				renderDoctorReport(out, report, fix)
			}
			if !report.OK {
				return domain.NewError(domain.CategoryUnexpected, 1, "flutree doctor found problems.", "Fix every [ERR] item and run it again.", nil)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "Apply the safe fixes (remove registry entries whose folder is gone and their git worktree metadata) after confirmation")
	addNonInteractiveFlags(cmd, &nonInteractive, &yes)
	cmd.Flags().BoolVar(&pruneWorktrees, "prune-worktrees", false, "With --fix, also run git worktree prune in every known source repository that lists worktrees whose folder is gone")
	cmd.Flags().StringVar(&base, "base", "", "Force this base branch for the merged-branches check (default: the recorded base, else an inferred one)")
	return cmd
}

func renderDoctorReport(w io.Writer, report domain.DoctorReport, fixRequested bool) {
	labels := map[string]string{domain.DoctorOK: "[OK]  ", domain.DoctorWarn: "[WARN]", domain.DoctorErr: "[ERR] "}
	for _, check := range report.Checks {
		fmt.Fprintf(w, "%s\n", check.Title)
		for _, it := range check.Items {
			line := labels[it.Status] + " "
			if it.Subject != "" {
				line += it.Subject + ": "
			}
			line += it.Message
			if it.Path != "" && it.Path != it.Subject {
				line += " (" + it.Path + ")"
			}
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
	fmt.Fprintf(w, "\nSummary: %d ok, %d warn, %d err\n", report.Summary.OK, report.Summary.Warn, report.Summary.Err)
	switch {
	case len(report.Applied) > 0:
		fmt.Fprintln(w, "Applied fixes:")
		for _, r := range report.Applied {
			fmt.Fprintf(w, "  - %s %s: %s (%s)\n", r.Action, r.Subject, r.Status, r.Message)
			if r.Backup != "" {
				fmt.Fprintf(w, "      backup: %s\n", r.Backup)
			}
			if len(r.ManualFix) > 0 {
				fmt.Fprintln(w, "      Manual fix (run these, then `flutree doctor --fix` again):")
				for _, c := range r.ManualFix {
					fmt.Fprintf(w, "        %s\n", c)
				}
			}
		}
	case len(report.Fixes) > 0 && !fixRequested:
		fmt.Fprintf(w, "%d safe fix(es) available; run `flutree doctor --fix` to apply them.\n", len(report.Fixes))
	case len(report.Fixes) > 0:
		fmt.Fprintln(w, "No fixes were applied.")
	case fixRequested:
		fmt.Fprintln(w, "Nothing to fix.")
	}
}

// mcpDoctorItems checks the MCP binary: it resolves and is not temporary, it
// answers an initialize handshake, and every flutree entry in a detected
// client points to an existing executable. It is read-only.
func mcpDoctorItems() []domain.DoctorItem {
	bin, err := mcpinstall.RealExecResolver()()
	if err != nil {
		return []domain.DoctorItem{{Status: domain.DoctorErr, Message: "could not resolve the flutree binary: " + err.Error()}}
	}
	items := []domain.DoctorItem{{Status: domain.DoctorOK, Subject: "binary", Path: bin, Message: "resolved flutree binary"}}
	if warning := mcpinstall.BinaryWarning(bin); warning != "" {
		items = append(items, domain.DoctorItem{Status: domain.DoctorWarn, Subject: "binary", Message: warning})
	}
	if hs := mcpinstall.Handshake(bin, 5*time.Second); hs.OK {
		items = append(items, domain.DoctorItem{Status: domain.DoctorOK, Subject: "handshake", Message: strings.TrimSpace(hs.ServerName + " " + hs.ServerVersion)})
	} else {
		items = append(items, domain.DoctorItem{Status: domain.DoctorErr, Subject: "handshake", Message: hs.Error})
	}
	cwd, _ := os.Getwd()
	checks, err := mcpinstall.DefaultInstaller().Diagnose(mcpinstall.Options{Scope: mcpinstall.ScopeUser, Cwd: cwd})
	if err != nil {
		return append(items, domain.DoctorItem{Status: domain.DoctorWarn, Subject: "clients", Message: "could not inspect MCP clients: " + err.Error()})
	}
	for _, c := range checks {
		switch {
		case !c.Detected:
		case c.Message != "":
			items = append(items, domain.DoctorItem{Status: domain.DoctorErr, Subject: c.Client, Path: c.ConfigPath, Message: c.Message})
		case c.EntryPresent && !c.CommandOK:
			items = append(items, domain.DoctorItem{Status: domain.DoctorErr, Subject: c.Client, Path: c.ConfigPath, Message: fmt.Sprintf("command %q is not an existing executable", c.Command)})
		case c.EntryPresent:
			items = append(items, domain.DoctorItem{Status: domain.DoctorOK, Subject: c.Client, Path: c.ConfigPath, Message: "flutree entry ok"})
		}
	}
	return items
}
