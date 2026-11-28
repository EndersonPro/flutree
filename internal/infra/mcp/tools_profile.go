package mcp

import (
	"context"
	"fmt"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// profileRunner serves the team profile tools. It is optional in MCPServices:
// without it the profile tools answer with a precondition error.
type profileRunner interface {
	List() ([]domain.ProfileEntry, error)
	Get(name string) (domain.Profile, error)
	PlanImport(source string) (domain.ProfileChange, error)
	PlanSync() (domain.ProfileChange, error)
	ApplyImport(change domain.ProfileChange) (domain.ProfileChange, error)
	ExportResult(name, path string) (domain.ProfileExportResult, error)
	Remove(name string) error
}

// configShower is the optional effective-config view (`config show --origin`).
type configShower interface {
	Show(root string) (domain.ConfigShowResult, error)
}

const profileConceptNote = "A team profile holds the defaults a team shares for ONE root repository (default packages, base branch per repository, hub package name, branch template, sdk.manager, sync.update_local_base, copy_root_files, link_remote defaults, cleanup.stale_days). It lives in the user's local flutree config, never in a repository, and is matched to a root repository by its normalized origin URL (fallback: the root package name); create, plan_create, add_repo and link_remote apply the matching one automatically and report it as profile. Precedence: explicit tool arguments > the user's own project section > the matching profile > global config > defaults (the source of each value is flag, project, profile:<name>, global or default). flutree never adds, requires or reads a file committed in a repository, never fetches a profile on its own and never executes anything from one."

func profilesUnavailable() *mcpCallToolResult {
	return toToolError(domain.NewError(domain.CategoryPrecondition, 3, "Team profiles are not available in this server.", "Use the flutree CLI: flutree profile --help.", nil))
}

func buildListProfilesTool() mcplib.Tool {
	return mcplib.NewTool("list_profiles",
		mcplib.WithDescription("List the team profiles stored in the user's local flutree config. "+profileConceptNote+" Read-only. Returns {schema:\"flutree.profile_list/v1\", profiles:[{name, match:{origin?, package?}, packages?, base_branch?, package_base?, hub?, branch_template?, sdk?, sync?, copy_root_files?, link_remote?, cleanup?}]}. Use it before planning a workspace to know which defaults a team already shares; use get_profile for one."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}

func makeListProfilesHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, _ mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Profile == nil {
				return profilesUnavailable(), nil
			}
			entries, err := svc.Profile.List()
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(domain.NewProfileListResult(entries))
		})
	}
}

func buildGetProfileTool() mcplib.Tool {
	return mcplib.NewTool("get_profile",
		mcplib.WithDescription("Read one team profile by name. Read-only. Returns {schema:\"flutree.profile_show/v1\", name, profile:{match, packages?, base_branch?, package_base?, hub?, branch_template?, sdk?, sync?, copy_root_files?, link_remote?, cleanup?}}. Fails with category input when the profile does not exist (list_profiles shows the names)."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Profile name, as shown by list_profiles.")),
	)
}

func makeGetProfileHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Profile == nil {
				return profilesUnavailable(), nil
			}
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass a profile name from list_profiles."), nil
			}
			profile, err := svc.Profile.Get(name)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(domain.NewProfileShowResult(name, profile))
		})
	}
}

func buildExportProfileTool() mcplib.Tool {
	return mcplib.NewTool("export_profile",
		mcplib.WithDescription("Render a team profile as a standalone, versioned YAML document (schema flutree.profile/v1) that the team can share outside the product repositories (wiki, gist, internal tooling repo; never in a product repo) and that import_profile reads. Without out nothing is written: the document comes back in content. With out it is also written to that file (an existing file is replaced), which asks the user first. Returns {schema:\"flutree.profile_export/v1\", name, path?, content}. Tell the user where the file is and that it must not be committed to a product repository."),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Profile name, as shown by list_profiles.")),
		mcplib.WithString("out", mcplib.Description("File to write the document to. Omit it to only get the content.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user approved writing the file. Only used with out; a client that can ask the user still asks.")),
	)
}

func makeExportProfileHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Profile == nil {
				return profilesUnavailable(), nil
			}
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass a profile name from list_profiles."), nil
			}
			out := strings.TrimSpace(req.GetString("out", ""))
			if out != "" {
				if res, ok := requiresConfirmation(ctx, req, confirmSpec{
					Message:     "Write the profile '" + name + "' to " + out + " (an existing file is replaced)?",
					Pending:     map[string]any{"exported": false, "status": "confirmation_required"},
					Instruction: "Nothing was written. Ask the user whether to write the profile file to " + out + ", and only after they explicitly say yes call export_profile again with the same arguments and confirm=true. The file must not go into a product repository.",
				}); !ok {
					return res, nil
				}
			}
			result, err := svc.Profile.ExportResult(name, out)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}

// describeProfileChange is the question shown to the user before a profile is stored.
func describeProfileChange(change domain.ProfileChange) string {
	var b strings.Builder
	verb := "Update"
	if change.New {
		verb = "Import"
	}
	fmt.Fprintf(&b, "%s the team profile '%s' from %s in your local flutree config?\n", verb, change.Name, change.Source)
	for _, d := range change.Diff {
		switch {
		case d.Old == "":
			fmt.Fprintf(&b, "+ %s = %s\n", d.Key, d.New)
		case d.New == "":
			fmt.Fprintf(&b, "- %s (was %s)\n", d.Key, d.Old)
		default:
			fmt.Fprintf(&b, "~ %s: %s -> %s\n", d.Key, d.Old, d.New)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// applyProfileChange shows the diff, asks and stores a planned profile change.
func applyProfileChange(ctx context.Context, req mcplib.CallToolRequest, svc MCPServices, change domain.ProfileChange, tool string) (*mcpCallToolResult, error) {
	if req.GetBool("dry_run", false) || !change.Changed {
		return marshalStructured(change)
	}
	if res, ok := requiresConfirmation(ctx, req, confirmSpec{
		Message: describeProfileChange(change),
		Pending: map[string]any{"applied": false, "status": "confirmation_required", "change": change},
		Instruction: "Nothing was changed. Show the diff in change.diff to the user (it lists what the profile sets and what it replaces), and only after they explicitly say yes call " +
			tool + " again with the same arguments and confirm=true.",
	}); !ok {
		return res, nil
	}
	applied, err := svc.Profile.ApplyImport(change)
	if err != nil {
		return toToolError(err), nil
	}
	return marshalStructured(applied)
}

func buildImportProfileTool() mcplib.Tool {
	return mcplib.NewTool("import_profile",
		mcplib.WithDescription("Import a team profile from a file path or an https URL into the user's local flutree config, after showing the diff. "+profileConceptNote+" HOW TO USE: 1) call it with the source the user gave (ask the user where the team keeps the file; never look for it inside a product repository). 2) The file is read and validated (schema flutree.profile/v1, unknown keys and wrong types are rejected with an input error), nothing is written yet, and you get {status:\"confirmation_required\", applied:false, change:{schema:\"flutree.profile_change/v1\", name, source, new, changed, diff:[{key, old, new}], match}}. 3) Show the diff to the user and, only after they explicitly say yes, call again with the same source and confirm=true (a client that can ask the user asks itself). dry_run=true only returns the change. If nothing differs the result is the change with changed=false and nothing is written. Only https URLs are accepted (never http), redirects to non-https are refused, the download is limited to 1 MiB and times out after 15 seconds; a failed fetch is a typed error (category precondition, message 'Failed to fetch the profile') and leaves the local profile unchanged. Nothing from the file is ever executed. Returns the change document with applied=true once stored."),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithOpenWorldHintAnnotation(true),
		mcplib.WithString("source", mcplib.Required(), mcplib.Description("Path of a profile file (YAML or JSON) or an https URL.")),
		mcplib.WithBoolean("dry_run", mcplib.Description("Only validate and return the diff; write nothing. Default false.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the diff. A client that can ask the user still asks unless you pass it.")),
	)
}

func makeImportProfileHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Profile == nil {
				return profilesUnavailable(), nil
			}
			source := strings.TrimSpace(req.GetString("source", ""))
			if source == "" {
				return missingArg("source", "Ask the user for the profile file path or https URL."), nil
			}
			change, err := svc.Profile.PlanImport(source)
			if err != nil {
				return toToolError(err), nil
			}
			return applyProfileChange(ctx, req, svc, change, "import_profile")
		})
	}
}

func buildSyncProfileTool() mcplib.Tool {
	return mcplib.NewTool("sync_profile",
		mcplib.WithDescription("Refresh the local team profile on demand from the source the user configured: the FLUTREE_PROFILE_SOURCE environment variable (wins) or the profile.source config key (a file path or an https URL; set it with set_config only when the user asks). It never runs on its own. Same flow as import_profile: the source is read and validated, nothing is written, you get {status:\"confirmation_required\", change:{... diff ...}}, you show the diff to the user and only after they say yes call again with confirm=true (or dry_run=true to only see the diff). A failed fetch is a typed error and leaves the local profile unchanged. Fails with category input when no source is configured: then ask the user for a source and use import_profile."),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithOpenWorldHintAnnotation(true),
		mcplib.WithBoolean("dry_run", mcplib.Description("Only validate and return the diff; write nothing. Default false.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the diff. A client that can ask the user still asks unless you pass it.")),
	)
}

func makeSyncProfileHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Profile == nil {
				return profilesUnavailable(), nil
			}
			change, err := svc.Profile.PlanSync()
			if err != nil {
				return toToolError(err), nil
			}
			return applyProfileChange(ctx, req, svc, change, "sync_profile")
		})
	}
}

func buildRemoveProfileTool() mcplib.Tool {
	return mcplib.NewTool("remove_profile",
		mcplib.WithDescription("DESTRUCTIVE for the user's config, needs the user's approval: remove one team profile from the user's local flutree config (nothing in any repository changes). Use it only when the user asks; the user is always asked first. Returns {schema:\"flutree.profile_change/v1\", name, removed}. Fails with category input when the profile does not exist."),
		mcplib.WithDestructiveHintAnnotation(true),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Profile name, as shown by list_profiles.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved the removal. A client that can ask the user still asks.")),
	)
}

func makeRemoveProfileHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if svc.Profile == nil {
				return profilesUnavailable(), nil
			}
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass a profile name from list_profiles."), nil
			}
			if _, err := svc.Profile.Get(name); err != nil {
				return toToolError(err), nil
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     "Remove the team profile '" + name + "' from your local flutree config?",
				Always:      true,
				Pending:     map[string]any{"removed": false, "status": "confirmation_required"},
				Instruction: "Nothing was removed. Ask the user whether to remove the profile '" + name + "', and only after they explicitly say yes call remove_profile again with confirm=true.",
			}); !ok {
				return res, nil
			}
			if err := svc.Profile.Remove(name); err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(map[string]any{"schema": domain.ProfileChangeSchema, "name": name, "removed": true})
		})
	}
}

func buildShowConfigTool() mcplib.Tool {
	return mcplib.NewTool("show_config",
		mcplib.WithDescription("Show EVERY effective flutree setting with the layer that decided it (`flutree config show --origin`). Read-only. Without project it shows the global keys. With project (the absolute path of a ROOT repository) the user's project section and the team profile that matches that repository take part: precedence project section > profile > global config > default. Returns {schema:\"flutree.config_show/v1\", project?, profile?, settings:[{key, value, source}]} where source is project (the user's own section), profile:<name>, global or default; flag never appears because a show involves no flags. Use it to see what a plan_create would start from and which team profile applies, before asking the user for values. Same data as flutree://config for the global view."),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithString("project", mcplib.Description("Absolute path of a ROOT repository whose project section and matching profile take part. Omit it for the global view.")),
	)
}

func makeShowConfigHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			shower, ok := svc.Config.(configShower)
			if !ok {
				return toToolError(domain.NewError(domain.CategoryPrecondition, 3, "The effective config view is not available in this server.", "Use get_config and list_config.", nil)), nil
			}
			project, _, bad := projectArg(req)
			if bad != nil {
				return bad, nil
			}
			result, err := shower.Show(project)
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}

// projectBase is the root base branch the user's section or the matching
// profile decides ("" when neither does). It is nil-safe.
func projectBase(p *domain.ProjectConfig) string {
	v, _ := p.EffBaseBranch()
	return v
}

// projectPackages is the default package selection the user's section or the
// matching profile decides. It is nil-safe.
func projectPackages(p *domain.ProjectConfig) []string {
	v, _ := p.EffPackages()
	return v
}
