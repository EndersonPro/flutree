package main

import (
	"fmt"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/spf13/cobra"
)

type doctorReport struct {
	OK        bool                       `json:"ok"`
	Binary    string                     `json:"binary"`
	Warning   string                     `json:"binary_warning,omitempty"`
	Handshake mcpinstall.HandshakeResult `json:"handshake"`
	Clients   []mcpinstall.ClientCheck   `json:"clients"`
	Fixes     []mcpinstall.FixItem       `json:"fixes,omitempty"`
}

// newMCPDoctorCmd diagnoses the binary, each client's config entry and a live
// `mcp serve` handshake. A detected client without a flutree entry is informational; a broken
// command path or a failed handshake is an error (exit 1).
func newMCPDoctorCmd() *cobra.Command {
	var scope, clientFlag string
	var fix, yes, nonInteractive, force bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose the flutree MCP installation (binary, client entries, server handshake)",
		Long: "Report the resolved flutree binary, per client whether it was detected, its config path, " +
			"whether the flutree entry exists and its command is an existing executable, and run a live " +
			"`mcp serve` initialize handshake (5s timeout).\n\n" +
			"An entry whose command lives in a versioned directory (for example a Homebrew Cellar path) breaks on upgrade and is a [WARN]. " +
			"--fix rewrites only the command of flutree entries that are versioned or broken to the stable binary path, " +
			"after showing the plan and asking for confirmation (--yes skips the prompt; required with --non-interactive). " +
			"A config with comments is refused unless --force.\n\n" +
			"A detected client without a flutree entry is informational ([-]); a [WARN] is reserved for real warnings such as a temporary binary path; a broken command path or a failed handshake is an [ERR] and exits 1.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			installer := mcpinstall.DefaultInstaller()
			opts, err := mcpOptions(installer, clientFlag, scope, false)
			if err != nil {
				return err
			}
			stable, err := mcpinstall.ResolveStablePath()
			if err != nil {
				return domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
			}
			bin := stable.Path
			var fixes []mcpinstall.FixItem
			if fix {
				fixes, err = runMCPFix(cmd, installer, opts, bin, fixOptions{yes: yes, nonInteractive: nonInteractive, force: force})
				if err != nil {
					return err
				}
			}
			checks, err := installer.Diagnose(opts)
			if err != nil {
				return domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
			}
			warning := mcpinstall.BinaryWarning(bin)
			if warning == "" {
				warning = stable.Warning
			}
			rep := doctorReport{
				Binary:    bin,
				Warning:   warning,
				Fixes:     fixes,
				Handshake: mcpinstall.Handshake(bin, 5*time.Second),
				Clients:   checks,
			}
			failed := !rep.Handshake.OK
			for _, c := range checks {
				// A detected client whose config cannot be read, or whose
				// entry points at a missing executable, is a failure.
				if (c.Detected && c.Message != "") || (c.EntryPresent && !c.CommandOK) {
					failed = true
				}
			}
			for _, f := range fixes {
				if f.Status != mcpinstall.OutcomeConfigured {
					failed = true
				}
			}
			rep.OK = !failed

			out := cmd.OutOrStdout()
			if jsonOutput(cmd) {
				printJSON(out, rep)
			} else {
				fmt.Fprintf(out, "[OK]   binary: %s\n", bin)
				if rep.Warning != "" {
					fmt.Fprintf(out, "[WARN] binary: %s\n", rep.Warning)
				}
				for _, c := range checks {
					switch {
					case !c.Detected:
						fmt.Fprintf(out, "[-]    %s: not detected\n", c.Client)
					case c.Message != "":
						fmt.Fprintf(out, "[ERR]  %s: %s\n", c.Client, c.Message)
					case !c.EntryPresent:
						fmt.Fprintf(out, "[-]    %s: no flutree entry (%s)\n", c.Client, c.ConfigPath)
					case !c.CommandOK:
						fmt.Fprintf(out, "[ERR]  %s: command %q is not an existing executable (%s)\n", c.Client, c.Command, c.ConfigPath)
					case c.Versioned:
						fmt.Fprintf(out, "[WARN] %s: entry points to a versioned path %s; it breaks on upgrade (run 'flutree mcp doctor --fix' or 'flutree mcp install --force')\n", c.Client, c.Command)
					default:
						fmt.Fprintf(out, "[OK]   %s: entry ok (%s)\n", c.Client, c.ConfigPath)
					}
				}
				if rep.Handshake.OK {
					fmt.Fprintf(out, "[OK]   handshake: %s %s\n", rep.Handshake.ServerName, rep.Handshake.ServerVersion)
				} else {
					fmt.Fprintf(out, "[ERR]  handshake: %s\n", rep.Handshake.Error)
				}
			}
			if failed {
				return domain.NewError(domain.CategoryUnexpected, 1, "flutree mcp doctor found problems.", "", nil)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&scope, "scope", "user", "Config scope to inspect: user (default) or project")
	cmd.Flags().StringVar(&clientFlag, "client", "", "Comma-separated list of clients to inspect ("+clientsHelp+")")
	cmd.Flags().BoolVar(&fix, "fix", false, "Rewrite versioned or broken flutree entries to the stable binary path")
	cmd.Flags().BoolVar(&yes, "yes", false, "Apply --fix without asking for confirmation")
	cmd.Flags().BoolVar(&nonInteractive, "non-interactive", false, "Disable prompts (--fix then requires --yes)")
	cmd.Flags().BoolVar(&force, "force", false, "With --fix, rewrite configs that contain comments (comments are stripped)")
	return cmd
}

type fixOptions struct{ yes, nonInteractive, force bool }

// runMCPFix plans the rewrites, shows them, asks for confirmation and applies
// them. It returns nil items when there is nothing to fix.
func runMCPFix(cmd *cobra.Command, installer *mcpinstall.Installer, opts mcpinstall.Options, stable string, fo fixOptions) ([]mcpinstall.FixItem, error) {
	plan, err := installer.PlanFix(opts, stable)
	if err != nil {
		return nil, domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
	}
	if len(plan) == 0 {
		return nil, nil
	}
	out := cmd.OutOrStdout()
	asJSON := jsonOutput(cmd)
	if !asJSON {
		fmt.Fprintf(out, "Planned changes (only the command of each flutree entry is rewritten):\n")
		for _, it := range plan {
			fmt.Fprintf(out, "  %s (%s): %s -> %s [%s]\n", it.Client, it.ConfigPath, it.From, it.To, it.Reason)
		}
	}
	// A prompt on stdout would corrupt --json output.
	ok, err := prompt.New().Confirm("Apply these changes?", fo.nonInteractive || asJSON, fo.yes)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.NewError(domain.CategoryInput, 2, "Fix cancelled; no file was changed.", "", nil)
	}
	results := installer.ApplyFix(opts, plan, fo.force)
	if !asJSON {
		for _, r := range results {
			if r.Status == mcpinstall.OutcomeConfigured {
				fmt.Fprintf(out, "[OK]   %s: command rewritten to %s\n", r.Client, r.To)
			} else {
				fmt.Fprintf(out, "[ERR]  %s: %s\n", r.Client, r.Message)
			}
		}
	}
	return results, nil
}
