package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
	"github.com/spf13/cobra"
)

const clientsHelp = "claude-code, opencode, codex, cursor, vscode, gemini, claude-desktop, windsurf"

// mcpOptions turns the shared --client/--scope/--dry-run flags into Options,
// validating before any I/O so bad input exits 2.
func mcpOptions(installer *mcpinstall.Installer, clientFlag, scope string, dryRun bool) (mcpinstall.Options, error) {
	var clients []string
	for _, c := range strings.Split(clientFlag, ",") {
		if t := strings.TrimSpace(c); t != "" {
			clients = append(clients, t)
		}
	}
	if err := installer.ValidateClients(clients); err != nil {
		return mcpinstall.Options{}, domain.NewError(domain.CategoryInput, 2, err.Error(), "", err)
	}
	if scope != string(mcpinstall.ScopeUser) && scope != string(mcpinstall.ScopeProject) {
		msg := fmt.Sprintf("invalid --scope %q; valid values: user, project", scope)
		return mcpinstall.Options{}, domain.NewError(domain.CategoryInput, 2, msg, "", nil)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return mcpinstall.Options{}, domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
	}
	return mcpinstall.Options{Clients: clients, DryRun: dryRun, Scope: mcpinstall.Scope(scope), Cwd: cwd}, nil
}

// reportResults prints per-client results (JSON keyed by client, or text lines)
// and reports whether any client failed.
func reportResults(cmd *cobra.Command, results []mcpinstall.InstallResult) bool {
	out := cmd.OutOrStdout()
	if jsonOutput(cmd) {
		byClient := make(map[string]mcpinstall.InstallResult, len(results))
		for _, r := range results {
			byClient[r.Client] = r
		}
		printJSON(out, byClient)
		for _, r := range results {
			if r.Status == mcpinstall.OutcomeError {
				return true
			}
		}
		return false
	}
	hasError := false
	for _, r := range results {
		prefix := ""
		if r.DryRun {
			prefix = "would be "
		}
		switch r.Status {
		case mcpinstall.OutcomeConfigured:
			fmt.Fprintf(out, "[OK]   %s: %sconfigured%s\n", r.Client, prefix, pathSuffix(r.ConfigPath))
			printEntry(out, r)
			printPathNotes(out, r)
		case mcpinstall.OutcomeRemoved:
			fmt.Fprintf(out, "[OK]   %s: %sremoved%s\n", r.Client, prefix, pathSuffix(r.ConfigPath))
		case mcpinstall.OutcomeAlreadyExists:
			fmt.Fprintf(out, "[SKIP] %s: already_exists%s\n", r.Client, pathSuffix(r.ConfigPath))
		case mcpinstall.OutcomeNotFound:
			fmt.Fprintf(out, "[SKIP] %s: not_found%s\n", r.Client, pathSuffix(r.ConfigPath))
		case mcpinstall.OutcomeNotInstalled:
			fmt.Fprintf(out, "[-]    %s: not_installed\n", r.Client)
		case mcpinstall.OutcomeUnsupportedScope:
			fmt.Fprintf(out, "[-]    %s: unsupported_scope (%s)\n", r.Client, r.Message)
		case mcpinstall.OutcomeError:
			fmt.Fprintf(os.Stderr, "[ERR]  %s: %s\n", r.Client, r.Message)
			hasError = true
		}
	}
	return hasError
}

// printPathNotes explains a stable-path decision: the versioned path avoided,
// or the warning when only a versioned path exists.
func printPathNotes(out io.Writer, r mcpinstall.InstallResult) {
	if r.Avoided != "" {
		fmt.Fprintf(out, "         avoided versioned path %s (breaks on upgrade)\n", r.Avoided)
	}
	if r.Warning != "" {
		fmt.Fprintf(out, "         warning: %s\n", r.Warning)
	}
}

func printEntry(out io.Writer, r mcpinstall.InstallResult) {
	if r.Entry == "" {
		return
	}
	for _, line := range strings.Split(r.Entry, "\n") {
		fmt.Fprintf(out, "         %s\n", line)
	}
}

// newMCPInstallCmd installs the flutree MCP server entry into each detected AI
// coding client's config file.
func newMCPInstallCmd() *cobra.Command {
	var clientFlag, scope string
	var force, dryRun, repair bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install the flutree MCP server entry into detected AI coding clients",
		Long: "Install the flutree MCP server entry into every detected AI coding client.\n\n" +
			"Clients: " + clientsHelp + ".\n" +
			"Existing keys and other servers are preserved; an existing flutree entry is kept unless --force.\n" +
			"Use --scope project to write the project config of the current directory " +
			"(clients without one report unsupported_scope) and --dry-run to preview without writing.\n\n" +
			"--repair does not install anything new: it rewrites every existing flutree entry whose command is missing or pinned to a version directory " +
			"(Homebrew Cellar/<version>, scoop apps/flutree/<version>, ...) to the stable path of the running binary. " +
			"It shows a diff per file, copies each file it changes to <file>.flutree-bak-<timestamp> (the backup path is reported), " +
			"edits only the command value in place (key order, indentation, line endings and comments of the file are kept byte for byte; --force has no effect with --repair and is deprecated in that combination). " +
			"A config it cannot read (malformed JSON) is reported as an error and never rewritten. " +
			"--repair applies without asking: no terminal and no --yes are needed because passing --repair is the explicit order (use --dry-run to preview); it always reports every file it changed and where each backup is, in text and in --json. " +
			"This differs from 'flutree mcp doctor --fix', which shows a plan and asks for confirmation (without a terminal it requires --yes). " +
			"Run it after upgrading flutree if an AI client can no longer start the MCP server. --dry-run shows the diffs without writing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			installer := mcpinstall.DefaultInstaller()
			opts, err := mcpOptions(installer, clientFlag, scope, dryRun)
			if err != nil {
				return err
			}
			if repair {
				if force {
					fmt.Fprintln(cmd.ErrOrStderr(), "Warning: --force has no effect with --repair and is deprecated in that combination; the repair edits the command in place and keeps comments. Drop the flag (it will be removed for --repair in the next major version).")
				}
				return runMCPRepair(cmd, installer, opts)
			}
			opts.Force = force
			results, err := installer.Install(opts)
			if err != nil {
				return domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
			}
			if reportResults(cmd, results) {
				return domain.NewError(domain.CategoryUnexpected, 1, "One or more clients failed to install.", "", nil)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&clientFlag, "client", "", "Comma-separated list of clients to target ("+clientsHelp+")")
	cmd.Flags().StringVar(&scope, "scope", "user", "Config scope: user (default) or project (current directory)")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite existing entries (deprecated and without effect together with --repair, which edits in place and keeps comments)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the target file and entry per client without writing")
	cmd.Flags().BoolVar(&repair, "repair", false, "Rewrite existing flutree entries with a missing or version-pinned command to the stable path (diff per file, backup of each changed file)")
	return cmd
}

// repairReport is the --json document of `mcp install --repair`.
type repairReport struct {
	DryRun  bool                 `json:"dry_run"`
	Binary  string               `json:"binary"`
	Warning string               `json:"warning,omitempty"`
	Fixes   []mcpinstall.FixItem `json:"fixes"`
}

// runMCPRepair plans the rewrites of broken or version-pinned entries, shows a
// diff per file and, unless --dry-run, applies them with a backup per file.
func runMCPRepair(cmd *cobra.Command, installer *mcpinstall.Installer, opts mcpinstall.Options) error {
	stable, err := mcpinstall.ResolveStablePath()
	if err != nil {
		return domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
	}
	plan, err := installer.PlanFix(opts, stable.Path)
	if err != nil {
		return domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
	}
	unreadable, err := installer.UnreadableConfigs(opts)
	if err != nil {
		return domain.NewError(domain.CategoryUnexpected, 1, err.Error(), "", err)
	}
	fixes := plan
	if !opts.DryRun && len(plan) > 0 {
		fixes = installer.ApplyFix(opts, plan)
	}
	fixes = append(fixes, unreadable...)
	failed := false
	for _, f := range fixes {
		if f.Status != "" && f.Status != mcpinstall.OutcomeConfigured {
			failed = true
		}
	}
	out := cmd.OutOrStdout()
	if jsonOutput(cmd) {
		if fixes == nil {
			fixes = []mcpinstall.FixItem{}
		}
		printJSON(out, repairReport{DryRun: opts.DryRun, Binary: stable.Path, Warning: stable.Warning, Fixes: fixes})
	} else {
		renderRepair(out, cmd, stable, fixes, opts.DryRun)
	}
	if failed {
		return domain.NewError(domain.CategoryUnexpected, 1, "One or more entries could not be repaired.", "", nil)
	}
	return nil
}

func renderRepair(out io.Writer, cmd *cobra.Command, stable mcpinstall.StablePath, fixes []mcpinstall.FixItem, dryRun bool) {
	if stable.Warning != "" {
		fmt.Fprintf(out, "warning: %s\n", stable.Warning)
	}
	if len(fixes) == 0 {
		fmt.Fprintf(out, "Nothing to repair: no flutree entry points to a missing or version-pinned path (stable path: %s).\n", stable.Path)
		return
	}
	for _, f := range fixes {
		switch {
		case f.Reason == mcpinstall.FixUnreadable:
			fmt.Fprintf(cmd.ErrOrStderr(), "[ERR]  %s: %s (%s)\n", f.Client, f.Message, f.ConfigPath)
			continue
		case dryRun:
			fmt.Fprintf(out, "[DRY]  %s: would rewrite the command to %s (%s) [%s]\n", f.Client, f.To, f.ConfigPath, f.Reason)
		case f.Status == mcpinstall.OutcomeConfigured:
			fmt.Fprintf(out, "[OK]   %s: command rewritten to %s (%s)\n", f.Client, f.To, f.ConfigPath)
			fmt.Fprintf(out, "         backup: %s\n", f.Backup)
		default:
			fmt.Fprintf(cmd.ErrOrStderr(), "[ERR]  %s: %s\n", f.Client, f.Message)
		}
		printIndented(out, f.Diff, "         ")
	}
}

func pathSuffix(path string) string {
	if path == "" {
		return ""
	}
	return " (" + path + ")"
}
