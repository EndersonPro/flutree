package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
	"github.com/EndersonPro/flutree/internal/infra/prompt"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

type doctorReport struct {
	OK        bool                       `json:"ok"`
	Binary    string                     `json:"binary"`
	Warning   string                     `json:"binary_warning,omitempty"`
	Handshake mcpinstall.HandshakeResult `json:"handshake"`
	// InstalledVersion is what `<binary> --version` prints now; RunningVersion
	// is the serverInfo.version the handshake reported. ServerOutdated is set
	// when the binary on disk is newer than the server the handshake reached.
	InstalledVersion string                     `json:"installed_version,omitempty"`
	RunningVersion   string                     `json:"running_version,omitempty"`
	ServerOutdated   *mcpinstall.ServerOutdated `json:"server_outdated,omitempty"`
	Clients          []mcpinstall.ClientCheck   `json:"clients"`
	Fixes            []mcpinstall.FixItem       `json:"fixes,omitempty"`
}

// newMCPDoctorCmd diagnoses the binary, each client's config entry and a live
// `mcp serve` handshake. A detected client without a flutree entry is informational; a broken
// command path or a failed handshake is an error (exit 1).
func newMCPDoctorCmd() *cobra.Command {
	var scope, clientFlag string
	var fix, yes, nonInteractive bool
	var force bool // deprecated, kept so existing scripts keep working
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose the flutree MCP installation (binary, client entries, server handshake)",
		Long: "Report the resolved flutree binary, per client whether it was detected, its config path, " +
			"whether the flutree entry exists and its command is an existing executable, and run a live " +
			"`mcp serve` initialize handshake (5s timeout). It also reports the version the handshake returned and the version " +
			"of the installed binary (`<binary> --version`); when the binary on disk is newer than the server the handshake reached, " +
			"it prints a [WARN] and --json carries server_outdated {running, installed, hint}: a server a client started before an upgrade keeps the old tools until the client is restarted (flutree never restarts or kills a client).\n\n" +
			"An entry whose command lives in a versioned directory (for example a Homebrew Cellar path) breaks on upgrade and is a [WARN]. " +
			"--fix rewrites only the command of flutree entries that are versioned or broken to the stable binary path, " +
			"after showing the plan and asking for confirmation (--yes skips the prompt; required with --non-interactive). " +
			"The edit is made in place: key order, indentation, line endings and comments of the config are kept (--force is deprecated and has no effect).\n\n" +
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
				fixes, err = runMCPFix(cmd, installer, opts, bin, fixOptions{yes: yes, nonInteractive: nonInteractive})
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
			if rep.Handshake.OK {
				rep.RunningVersion = rep.Handshake.ServerVersion
				if v, verr := mcpinstall.InstalledVersion(bin, 5*time.Second); verr == nil {
					rep.InstalledVersion = v
					rep.ServerOutdated = mcpinstall.OutdatedFor(rep.RunningVersion, v)
				}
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
					if rep.InstalledVersion != "" {
						fmt.Fprintf(out, "[OK]   versions: running server %s, installed binary %s\n", rep.RunningVersion, rep.InstalledVersion)
					}
					if rep.ServerOutdated != nil {
						fmt.Fprintf(out, "[WARN] a running MCP server may be older than the installed binary (%s < %s): %s\n", rep.ServerOutdated.Running, rep.ServerOutdated.Installed, rep.ServerOutdated.Hint)
					}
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
	cmd.Flags().BoolVar(&force, "force", false, "Deprecated, no effect: --fix edits the command in place and keeps comments")
	_ = cmd.Flags().MarkDeprecated("force", "it has no effect because the repair edits the command in place and keeps comments; it will be removed in the next major version, just drop the flag")
	return cmd
}

// mcpRepairer is the doctor's repair_mcp_entry fix: it plans and applies the
// same rewrite as `flutree mcp install --repair` and `mcp doctor --fix`.
type mcpRepairer struct{}

func (mcpRepairer) options() (*mcpinstall.Installer, mcpinstall.Options, string, bool) {
	stable, err := mcpinstall.ResolveStablePath()
	if err != nil || stable.Path == "" {
		return nil, mcpinstall.Options{}, "", false
	}
	cwd, _ := os.Getwd()
	return mcpinstall.DefaultInstaller(), mcpinstall.Options{Scope: mcpinstall.ScopeUser, Cwd: cwd}, stable.Path, true
}

func (r mcpRepairer) Plan() []domain.DoctorFix {
	installer, opts, stable, ok := r.options()
	if !ok {
		return nil
	}
	plan, err := installer.PlanFix(opts, stable)
	if err != nil {
		return nil
	}
	fixes := make([]domain.DoctorFix, 0, len(plan))
	for _, it := range plan {
		fixes = append(fixes, domain.DoctorFix{
			Action:      domain.DoctorFixRepairMCP,
			Subject:     it.Client,
			Description: fmt.Sprintf("repair the flutree MCP entry of %s (%s): command %s -> %s (the file is backed up first)", it.Client, it.ConfigPath, it.From, it.To),
			Diff:        it.Diff,
		})
	}
	return fixes
}

func (r mcpRepairer) Apply(fix domain.DoctorFix) (string, string, string) {
	installer, opts, stable, ok := r.options()
	if !ok {
		return "skipped", "could not resolve the flutree binary", ""
	}
	opts.Clients = []string{fix.Subject}
	// Re-plan right before acting: the entry may have been fixed meanwhile.
	plan, err := installer.PlanFix(opts, stable)
	if err != nil || len(plan) == 0 {
		return "skipped", "the entry no longer needs repair", ""
	}
	res := installer.ApplyFix(opts, plan)[0]
	if res.Status != mcpinstall.OutcomeConfigured {
		return "failed", res.Message, ""
	}
	return "applied", "command rewritten to " + res.To, res.Backup
}

func printIndented(out io.Writer, text, indent string) {
	for _, line := range strings.Split(text, "\n") {
		if line != "" {
			fmt.Fprintf(out, "%s%s\n", indent, line)
		}
	}
}

type fixOptions struct{ yes, nonInteractive bool }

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
			printIndented(out, it.Diff, "      ")
		}
		fmt.Fprintf(out, "Each file is copied to <file>%s<timestamp> before it is rewritten.\n", mcpinstall.BackupInfix)
	}
	// A prompt on stdout would corrupt --json output, and a prompt nobody can
	// answer (stdin is not a terminal) must say what is needed instead of
	// failing with "Prompt aborted".
	noTerminal := !isatty.IsTerminal(os.Stdin.Fd()) && !isatty.IsCygwinTerminal(os.Stdin.Fd())
	ok, err := prompt.New().Confirm("Apply these changes?", fo.nonInteractive || asJSON || noTerminal, fo.yes)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.NewError(domain.CategoryInput, 2, "Fix cancelled; no file was changed.", "", nil)
	}
	results := installer.ApplyFix(opts, plan)
	if !asJSON {
		for _, r := range results {
			if r.Status == mcpinstall.OutcomeConfigured {
				fmt.Fprintf(out, "[OK]   %s: command rewritten to %s (backup: %s)\n", r.Client, r.To, r.Backup)
			} else {
				fmt.Fprintf(out, "[ERR]  %s: %s\n", r.Client, r.Message)
			}
		}
	}
	return results, nil
}
