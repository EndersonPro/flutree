package main

import (
	"github.com/EndersonPro/flutree/internal/app"
	"github.com/EndersonPro/flutree/internal/domain"
	infraConfig "github.com/EndersonPro/flutree/internal/infra/config"
	infraGit "github.com/EndersonPro/flutree/internal/infra/git"
	"github.com/EndersonPro/flutree/internal/infra/registry"
	"github.com/EndersonPro/flutree/internal/ui"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	var showAll, globalScope bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List managed worktrees",
		Long: "Lists the managed workspaces with their status, size on disk and age. A workspace older than cleanup.stale_days (default 60) is flagged stale. " +
			"Size is every regular file in the root and package worktrees, build outputs included, symlinks not followed. " +
			"Age counts from the created_at of the registry entry, else the modification time of the workspace folder. " +
			"--json adds size_bytes, age_days and stale to each managed row.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			service := app.NewListService(&infraGit.Gateway{}, registry.NewDefault()).
				WithStaleDays(app.NewConfigService(infraConfig.NewDefault()).StaleDays)
			rows, err := service.Run(domain.ListInput{ShowAll: showAll, GlobalScope: globalScope})
			if err != nil {
				return err
			}
			if jsonOutput(cmd) {
				printJSON(cmd.OutOrStdout(), rows)
				return nil
			}
			ui.RenderList(rows, showAll)
			return nil
		},
	}
	cmd.Flags().BoolVar(&showAll, "all", false, "Include unmanaged Git worktrees")
	cmd.Flags().BoolVar(&globalScope, "global", false, "List across all registered repositories")
	return cmd
}
