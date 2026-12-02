package mcp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

// linkRemoteRunner serves link_remote, unlink_remote and check_unlinked: the
// opt-in edit of pubspec.yaml with a managed block of git overrides, its removal
// and the read-only check that no block is left.
type linkRemoteRunner interface {
	Run(input domain.LinkRemoteInput) (domain.LinkRemoteResult, error)
	Unlink(input domain.UnlinkRemoteInput) (domain.UnlinkRemoteResult, error)
	CheckUnlinked(path string) (domain.CheckUnlinkedResult, error)
}

// linkedStatusNote and linkedDoctorNote extend the descriptions of two existing
// tools with what the opt-in link_remote adds to their results.
const (
	linkedStatusNote = "The result also has linked (true when a pubspec.yaml of the workspace holds a flutree managed block written by link_remote) and linked_files (those pubspec.yaml paths); when linked is true tell the user the pubspec.yaml changes are temporary and that unlink_remote removes them before merging. stale_overrides[{file, package, ref, branch}] (always present, empty when none) lists managed-block overrides whose ref no longer matches the branch checked out in the repository they point to (a branch was renamed or switched after link_remote ran): tell the user and, if they agree, re-run link_remote to refresh them. Read-only."
	linkedDoctorNote = "When a workspace is linked by link_remote, an extra check linked_overrides (status warn) lists it with the unlink_remote command; the check is absent when nothing is linked. A managed-block override whose ref no longer matches the real branch of its repository is an extra warn item of that check with stale_overrides[{file, package, ref, branch}]: tell the user to re-run link_remote (read-only, doctor changes nothing)."
)

// withDescriptionSuffix returns tool with extra text appended to its description.
func withDescriptionSuffix(tool mcplib.Tool, suffix string) mcplib.Tool {
	tool.Description += " " + suffix
	return tool
}

func buildLinkRemoteTool() mcplib.Tool {
	return mcplib.NewTool("link_remote",
		mcplib.WithDescription("OPT-IN, EDITS pubspec.yaml FILES (the only tool that does): write temporary git overrides into the pubspec.yaml of every repository of a workspace (root and packages) so CI, which never sees pubspec_overrides.yaml, resolves the sibling packages from the ticket branches. Use it only when the user asks for it (typically a ticket that spans several repositories and has a PR in CI). It writes, into dependency_overrides, git overrides: git:{url: origin URL of that package's repository, ref: the branch actually checked out in that worktree (never assumed, case can differ per repository), path: subfolder when the package is not at the repository root}. WHICH overrides: the ROOT gets one for EVERY workspace package (the root's overrides apply to the whole graph, so they win over whatever a hub pins; root_only_graph=true falls back to the strict graph, only what the root's pubspec.yaml reaches). Each PACKAGE repository gets one for every sibling workspace package in its own resolved graph, because pub ignores the overrides of a package's dependencies and the CI of a package resolves that package alone: the graph comes from the package's pubspec.lock (tracked or local), else from the pubspec.yaml of its dependencies in the pub cache or in a local clone with the same origin URL, and when neither exists the tool stops with a precondition error (never assuming 'no dependency'); package_overrides=all gives every package an override for every sibling (harmless, adds lines), none links only the root. A package that lives inside a repository gets its own block in its own pubspec.yaml. Every entry says why it is there (reason: direct, lockfile, hub or all). Everything sits between '# flutree:managed-begin <workspace>' and '# flutree:managed-end' with the note 'Temporary: remove before merging into <base>'; comments, order and every other entry stay byte-identical, and unlink_remote restores the file byte for byte. pubspec_overrides.yaml (root and packages) is regenerated so a local pub get keeps resolving to the worktrees. It looks every referenced branch up on origin with git ls-remote --heads (network) BEFORE anything is decided or written: when origin cannot be queried (authentication, HTTP 403, DNS, timeout) it stops with a git error 'could not check branches on origin: <reason>' and on_unpushed=continue does not hide it; offline=true plans without that check (warning, remote_checked=false, branches empty). Tell the user when that happens and ask whether to fix access or plan offline. It NEVER commits or pushes. HOW TO USE: 1) call with dry_run=true: it writes nothing and returns the plan. 2) Show it to the user, including push_order (leaf packages first, root last) and tracked_lockfiles (repositories that track pubspec.lock: it must be refreshed against the remote refs by running pub get in a clean checkout of the pushed branch, without pubspec_overrides.yaml; verify_remote only checks the root in a temporary copy and never changes pubspec.lock). 3) If the result lists conflicts (a manual override of the same package outside the block) ask the user: take-over (flutree replaces it while linked and gives it back on unlink), keep (leave the manual entry, nothing linked for that package) or abort; pass the answer as on_conflict. If unpushed is not empty (a branch is not on origin) ask the user: continue (link anyway; CI cannot resolve it until it is pushed) or abort; pass it as on_unpushed. A client that can elicit is asked each missing decision itself with a closed-options form (on_conflict: take-over | keep | abort; on_unpushed: continue | abort; and, when a package's dependency graph cannot be detected, package_overrides: all | none | cancel), so do not ask those yourself; a declined or cancelled form changes nothing and returns user_declined, and an argument you pass explicitly is never asked again. A client that cannot elicit gets needs_user_input (status decision_required) with those questions and nothing is changed: ask the user and pass the answers. 4) Apply with the same arguments, confirm=true (after the user approved) and the answers; a client that can elicit asks the user itself. Returns {schema:\"flutree.link_remote/v1\", workspace, applied, dry_run, hub?, repos[{repo, role, package, pubspec, branch, base, status: linked|unchanged|unlinked|planned, entries[{package, url, ref, path?, repo, took_over?}], kept?}], conflicts[{repo, package, pubspec, existing, resolution?}], branches[{repo, branch, url, on_origin}], unpushed[], push_order[{order, repo, role, branch, path}], tracked_lockfiles[], overrides[], warnings[], root_rule: all|graph|hub, package_overrides: graph|all|none, remote_checked, cycles[[repo...]], delivery[], release_plan?} with entries[{package, url, ref, path?, repo, took_over?, reason: direct|lockfile|hub|all}]. Tell the user: the pubspec.yaml changes are temporary and uncommitted, the push order (packages included, leaf first: a package's CI only passes once the sibling branches it points to are pushed), cycles (groups of repositories that override each other: push all of them before any CI can pass), and the delivery notes (and, when present, release_plan[{step, description, command: string|null, manual}] (present ONLY when the root reaches workspace packages through a hub, a workspace member or a git dependency of the root that is not one: the full release order, 1 merge the package PRs, 2 tag the packages if the team does so, 3 update the hub on a ticket branch to the merged or tagged refs and merge and tag it, 4 pin the hub tag in the root and remove the overrides it covers with unlink_remote pin_dependency + drop_covered, 5 merge the root; tell the user each step and which are manual)): every repository with a block, packages included and not only the root, must run unlink_remote (or pin the released tag) before merging into its base, and check_unlinked belongs in the CI of every repository. via_hub=true links the hub (an aggregator package) instead of every package behind it; the hub is detected from the dependency graph, pass hub (a package name) when several candidates exist. When the root repository matches a team profile (see list_profiles) its hub, via_hub, on_conflict and on_unpushed defaults apply to whatever you do not pass: the result has profile (the profile name) and profile_defaults (the options it supplied), and a decision the profile supplies is not asked again; tell the user which profile was applied. A workspace without package repositories has nothing to link (applied=false with a warning); a workspace WITH packages where nothing would be linked is an error, never an empty plan. Fails with category precondition when the workspace is not registered, a worktree folder is missing, a package's graph cannot be detected (run pub get there, or pass package_overrides), nothing would be linked, a manual override is aborted or a branch is not on origin and not continued; with category git when origin cannot be queried. The matching team profile's package_overrides and root_only_graph apply to what you do not pass."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithBoolean("dry_run", mcplib.Description("Only report the plan (entries, conflicts, branches on origin, push order); writes nothing and needs no confirmation. Default false.")),
		mcplib.WithString("on_conflict", mcplib.Description("What to do when a package already has a manual override outside the managed block: take-over | keep | abort. Ask the user; there is no default."), mcplib.Enum(domain.ConflictTakeOver, domain.ConflictKeep, domain.ConflictAbort)),
		mcplib.WithString("on_unpushed", mcplib.Description("What to do when a referenced branch is not on origin yet: continue | abort. Ask the user; there is no default."), mcplib.Enum(domain.UnpushedContinue, domain.UnpushedAbort)),
		mcplib.WithBoolean("via_hub", mcplib.Description("Link the hub (aggregator package) instead of every package behind it. Default false.")),
		mcplib.WithString("hub", mcplib.Description("Package name of the hub for via_hub. Omit it to detect the hub from the dependency graph.")),
		mcplib.WithBoolean("root_only_graph", mcplib.Description("The root overrides only the packages its dependency graph reaches instead of every workspace package (the default). Ask the user before using it; with it a root that reaches the packages only through a hub links nothing and the tool says so.")),
		mcplib.WithString("package_overrides", mcplib.Description("Which siblings each package repository overrides: graph (its resolved graph from pubspec.lock or the hub's pubspec; default), all (every sibling; harmless, adds lines) or none (only the root is linked). Use all or none when the tool stops because a package's graph cannot be detected, after asking the user."), mcplib.Enum(domain.PackageOverridesGraph, domain.PackageOverridesAll, domain.PackageOverridesNone)),
		mcplib.WithBoolean("offline", mcplib.Description("Plan without asking origin which branches exist (no network). The result says remote_checked=false and warns; unpushed branches cannot be reported. Use it only when the user cannot reach origin and agrees. Default false.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved editing the pubspec.yaml files listed in the plan. Required (unless dry_run) when the client cannot ask the user itself; a client that can ask still asks unless you pass it.")),
		mcplib.WithDestructiveHintAnnotation(false),
		mcplib.WithOpenWorldHintAnnotation(true),
	)
}

func linkInput(req mcplib.CallToolRequest, name string) domain.LinkRemoteInput {
	return domain.LinkRemoteInput{
		Name:       name,
		OnConflict: strings.TrimSpace(req.GetString("on_conflict", "")),
		OnUnpushed: strings.TrimSpace(req.GetString("on_unpushed", "")),
		ViaHub:     req.GetBool("via_hub", false),
		ViaHubSet:  hasArgument(req, "via_hub"),
		Hub:        strings.TrimSpace(req.GetString("hub", "")),

		RootOnlyGraph:    req.GetBool("root_only_graph", false),
		RootOnlyGraphSet: hasArgument(req, "root_only_graph"),
		PackageOverrides: strings.TrimSpace(req.GetString("package_overrides", "")),
		Offline:          req.GetBool("offline", false),
		// A tool never prompts on its own: a missing decision comes back as
		// needs_user_input and a service error otherwise.
		NonInteractive: true,
	}
}

// linkFlagArguments maps the link-remote CLI flags the service names in its
// messages to the matching tool argument, so an MCP caller is never told to pass
// a flag it cannot set.
var linkFlagArguments = regexp.MustCompile(`--(package-overrides|root-only-graph|via-hub|hub|on-conflict|on-unpushed|offline)\b`)

// toolArgumentWording rewrites the CLI flag names in a link_remote error to the
// tool arguments (--package-overrides all becomes package_overrides all). The
// CLI keeps its own wording: the service says flags and only this layer renames.
func toolArgumentWording(err error) error {
	var appErr *domain.AppError
	if !errors.As(err, &appErr) {
		return err
	}
	rename := func(text string) string {
		return linkFlagArguments.ReplaceAllStringFunc(text, func(flag string) string {
			return strings.ReplaceAll(strings.TrimPrefix(flag, "--"), "-", "_")
		})
	}
	renamed := *appErr
	renamed.Message, renamed.Hint = rename(appErr.Message), rename(appErr.Hint)
	return &renamed
}

// hasArgument reports whether the caller passed the argument at all (even false).
func hasArgument(req mcplib.CallToolRequest, name string) bool {
	v, ok := req.GetArguments()[name]
	return ok && v != nil
}

// linkChoiceCancel is the extra answer of the package_overrides form: stop
// without changing anything.
const linkChoiceCancel = "cancel"

func isNoDetectionSource(err error) bool { return domain.IsNoDetectionSource(err) }

func describeLink(plan domain.LinkRemoteResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Write temporary git overrides into the pubspec.yaml of workspace '%s'? Nothing is committed or pushed.\n", plan.Workspace)
	for _, repo := range plan.Repos {
		names := make([]string, len(repo.Entries))
		for i, e := range repo.Entries {
			names[i] = e.Package
		}
		fmt.Fprintf(&b, "- %s: %s\n", repo.Pubspec, strings.Join(names, ", "))
	}
	if len(plan.Unpushed) > 0 {
		fmt.Fprintf(&b, "Not on origin yet: %s.\n", strings.Join(plan.Unpushed, ", "))
	}
	b.WriteString("They are temporary: unlink_remote removes them before merging.")
	return b.String()
}

func makeLinkRemoteHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass the workspace name from list_worktrees."), nil
			}
			input := linkInput(req, name)

			plan := input
			plan.DryRun = true
			planned, err := svc.LinkRemote.Run(plan)
			if err != nil && !req.GetBool("dry_run", false) && input.PackageOverrides == "" && isNoDetectionSource(err) && clientElicits(ctx) {
				// No detection source: ask which siblings each package overrides
				// instead of stopping, then plan again with the answer.
				answer, res := elicitChoice(ctx, "A package's dependency graph cannot be detected (no pubspec.lock, nothing in the pub cache). "+toolArgumentWording(err).Error()+"\n\nWhich siblings should each package repository override?", "package_overrides", "Package overrides",
					"all: an override for every sibling (harmless, adds lines). none: link only the root. cancel: change nothing.",
					[]string{domain.PackageOverridesAll, domain.PackageOverridesNone, linkChoiceCancel}, map[string]any{"applied": false, "status": "decision_required"})
				if res != nil {
					return res, nil
				}
				input.PackageOverrides = answer
				plan.PackageOverrides = answer
				planned, err = svc.LinkRemote.Run(plan)
			}
			if err != nil {
				return toToolError(toolArgumentWording(err)), nil
			}
			if req.GetBool("dry_run", false) {
				return marshalStructured(planned)
			}
			if len(planned.Repos) == 0 {
				return marshalStructured(planned) // nothing to link: nothing to confirm
			}

			var questions []userQuestion
			elicits := clientElicits(ctx)
			elicitPending := map[string]any{"applied": false, "status": "decision_required", "plan": planned}
			// A value the matching team profile supplies is already decided, and
			// so is one the agent passed.
			if len(planned.Conflicts) > 0 && input.OnConflict == "" && planned.ProfileDefaults["on_conflict"] == "" {
				var lines []string
				for _, c := range planned.Conflicts {
					lines = append(lines, c.Repo+": "+c.Package)
				}
				prompt := "These packages already have a manual override outside the managed block (" + strings.Join(lines, "; ") + "). take-over replaces them while linked and gives them back on unlink, keep leaves them alone, abort changes nothing."
				options := []string{domain.ConflictTakeOver, domain.ConflictKeep, domain.ConflictAbort}
				if elicits {
					answer, res := elicitChoice(ctx, prompt, "on_conflict", "Manual overrides", "take-over, keep or abort.", options, elicitPending)
					if res != nil {
						return res, nil
					}
					input.OnConflict = answer
				} else {
					questions = append(questions, userQuestion{Field: "on_conflict", Prompt: prompt, Type: "string", Options: options})
				}
			}
			if len(planned.Unpushed) > 0 && input.OnUnpushed == "" && planned.ProfileDefaults["on_unpushed"] == "" {
				prompt := "The branch of " + strings.Join(planned.Unpushed, ", ") + " is not on origin yet, so CI cannot resolve the link until it is pushed. Continue anyway?"
				options := []string{domain.UnpushedContinue, domain.UnpushedAbort}
				if elicits {
					answer, res := elicitChoice(ctx, prompt, "on_unpushed", "Branches not on origin", "continue links anyway, abort changes nothing.", options, elicitPending)
					if res != nil {
						return res, nil
					}
					input.OnUnpushed = answer
				} else {
					questions = append(questions, userQuestion{Field: "on_unpushed", Prompt: prompt, Type: "string", Options: options})
				}
			}
			pending := map[string]any{"applied": false, "status": "confirmation_required", "plan": planned}
			if len(questions) > 0 {
				pending["status"] = "decision_required"
				return needsInputResult(pending,
					"Nothing was changed. Show the plan to the user, ask these questions and call link_remote again with the same arguments, the answers (on_conflict / on_unpushed) and confirm=true after the user approved.",
					questions), nil
			}

			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message:     describeLink(planned),
				Pending:     pending,
				Instruction: "Nothing was changed. link_remote edits pubspec.yaml files (temporarily, never committing). Show the plan (repos, push_order, tracked_lockfiles) to the user, and only after they explicitly say yes call link_remote again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}

			result, err := svc.LinkRemote.Run(input)
			if err != nil {
				return toToolError(toolArgumentWording(err)), nil
			}
			return marshalStructured(result)
		})
	}
}

func buildUnlinkRemoteTool() mcplib.Tool {
	return mcplib.NewTool("unlink_remote",
		mcplib.WithDescription("EDITS pubspec.yaml FILES: remove exactly the managed blocks ('# flutree:managed-begin <workspace>' ... '# flutree:managed-end') that link_remote wrote into the pubspec.yaml files of a workspace, give back the manual entries a take-over kept, and regenerate pubspec_overrides.yaml. If nothing else changed, every file ends up byte-identical to its content before link_remote. Use it when the user wants to merge or is done with the remote link; running it on a workspace that is not linked changes nothing (unlinked=false). pin maps a package name to a tag or ref (for example {\"core\":\"v1.4.0\"}): that package's managed override is replaced by a pinned git override OUTSIDE the block (same url and path, the given ref), for the 'merge the package, tag it, pin it' step; the pin stays in pubspec.yaml for the user to commit. Pinning a package that has no managed override fails with category input and changes nothing. pin_dependency (object, package -> ref, for example {\"hub_pkg\":\"v2.1.0\"}) is the separate, opt-in HUB RELEASE STEP, root only: it edits, as text, the ref: of a regular git dependency under dependencies: of the root pubspec.yaml (only that line changes, version: is never touched, no tag is ever created or moved) and does NOT unlink: the managed block stays. Use it only when the user says the hub was merged and tagged. The ref must exist on the origin of that dependency (git ls-remote over tags and branches): a missing ref fails with category input and writes nothing, an origin that cannot be asked fails with category git 'could not check ref <ref> of <package> on origin: <reason>' (tell the user; offline=true skips the check with a warning), a full commit sha is accepted unchecked with a warning. It returns pinned_dependencies[{package, from_ref, to_ref, diff, checked}] (show the diff to the user), covered[{package, status: covered|unverified|not_covered, reason}] (which managed overrides of the root the pinned ref now covers: covered means the pinned dependency's pubspec.yaml at that ref declares the same package at a ref that contains the ticket branch; unverified means it could not be proven, for example offline, after a squash merge or when the hub reaches the package only transitively; tell the user and never treat unverified as covered) and dropped[] (the overrides removed). drop_covered=true removes exactly the covered entries from the block and leaves the rest: pass it only after the user agreed; without it nothing is removed. Afterwards call unlink_remote again without pin_dependency to remove what is left of the block before merging. pin and pin_dependency cannot be combined; drop_covered without pin_dependency fails with category input. Before anything is written each pinned ref is looked up on the origin of that package with git ls-remote over tags and branches (network, nothing is fetched): a tag or a branch that exists on origin is accepted; a ref origin has as neither fails with category input and writes nothing; a full 40-character commit sha cannot be looked up, so it is accepted with a warning and reported as not checked; an origin that cannot be asked (authentication, HTTP 403, DNS, timeout) fails with category git, 'could not check ref <ref> of <package> on origin: <reason>', and writes nothing: tell the user and ask whether to fix access or pin with offline=true, which skips the check (warning, remote_checked=false). EDITED BLOCKS: if a managed block no longer holds exactly what link_remote wrote (somebody changed, added or removed a line), the tool fails with category precondition, lists the changed lines per file in the error hint and changes nothing in any repository: show the user those lines and ask; only if they agree to lose those edits call again with force=true, which removes the block anyway. Blocks written by older flutree versions carry no fingerprint and are never checked. It never commits. Asks the user first: a client that can elicit asks, any other client gets needs_user_input until you call again with confirm=true after asking the user. With pin_dependency, that confirmation (and needs_user_input) carries pinned_dependencies[{package, from_ref, to_ref, diff, checked}] and covered[] computed without writing anything: show the user the exact one-line diff and whether the ref was checked on origin. Returns {schema:\"flutree.unlink_remote/v1\", workspace, unlinked, files[{repo, pubspec, status: unlinked|unchanged|pinned_dependency, pinned?, restored?}], overrides[], warnings[], pins[{package, ref, kind: tag|branch|sha|ref, checked}] (only when something was pinned; kind sha or ref means origin was not asked), pinned_dependencies?, covered?, dropped? (only with pin_dependency), remote_checked (true only when origin was asked about at least one pin or pinned dependency; false without pin, with offline=true, or when every pin is a sha)}. Fails with category precondition when the workspace is not registered or a block was edited (without force), with category input for a pin whose tag is missing on origin, and with category git when origin cannot be queried."),
		mcplib.WithString("name", mcplib.Required(), mcplib.Description("Workspace name, as shown by list_worktrees.")),
		mcplib.WithObject("pin", mcplib.Description("Package name -> tag, branch or full commit sha (a tag or branch must exist on the origin of that package). Replaces that package's managed override with a pinned git override outside the block. Only for packages the user says were merged and tagged.")),
		mcplib.WithObject("pin_dependency", mcplib.Description("Package name -> tag, branch or full commit sha of a regular git dependency of the ROOT pubspec.yaml (for example {\"hub_pkg\":\"v2.1.0\"}): edits only its ref: line, checks the ref exists on the origin of that dependency, never creates the tag, and does not unlink (the managed block stays). Only after the user says the hub was merged and tagged. Returns pinned_dependencies[], covered[] and dropped[].")),
		mcplib.WithBoolean("drop_covered", mcplib.Description("Default false. With pin_dependency: remove from the root's managed block exactly the overrides the pinned ref covers (status covered), keeping the rest. Pass true only after the user agreed; without it covered overrides are only reported.")),
		mcplib.WithBoolean("force", mcplib.Description("Default false. Set true only after the user saw the changed lines of an edited managed block (the error hint lists them) and agreed to lose those edits: the block is then removed anyway.")),
		mcplib.WithBoolean("offline", mcplib.Description("Default false. Set true only when the user agreed to pin without checking that the refs exist on origin (for example origin cannot be reached): the check is skipped with a warning and remote_checked is false.")),
		mcplib.WithBoolean("confirm", mcplib.Description("Set true only after the user explicitly approved removing the managed blocks. Required when the client cannot ask the user itself; a client that can ask still asks unless you pass it.")),
		mcplib.WithDestructiveHintAnnotation(false),
	)
}

func makeUnlinkRemoteHandler(svc MCPServices) toolHandler {
	return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			name := strings.TrimSpace(req.GetString("name", ""))
			if name == "" {
				return missingArg("name", "Pass the workspace name from list_worktrees."), nil
			}
			pin := getStringMap(req, "pin")
			pinDep := getStringMap(req, "pin_dependency")
			message := "Remove the flutree managed blocks from the pubspec.yaml files of workspace '" + name + "' (the files go back to what they were before link_remote)?"
			if len(pin) > 0 {
				var pins []string
				for _, pkg := range sortedPinNames(pin) {
					pins = append(pins, pkg+"="+pin[pkg])
				}
				message += " These packages are pinned instead: " + strings.Join(pins, ", ") + "."
			}
			if len(pinDep) > 0 {
				var deps []string
				for _, pkg := range sortedPinNames(pinDep) {
					deps = append(deps, pkg+"="+pinDep[pkg])
				}
				message = "Pin these dependencies of the root pubspec.yaml of workspace '" + name + "' (only the ref line changes, the managed block stays): " + strings.Join(deps, ", ") + "."
				if req.GetBool("drop_covered", false) {
					message += " The managed overrides the pinned ref covers are removed from the block."
				}
			}
			pending := map[string]any{"unlinked": false, "status": "confirmation_required"}
			if len(pinDep) > 0 && !req.GetBool("confirm", false) {
				// The exact one-line diff and checked state, before asking.
				preview, err := svc.LinkRemote.Unlink(domain.UnlinkRemoteInput{Name: name, PinDependency: pinDep, DropCovered: req.GetBool("drop_covered", false),
					Force: req.GetBool("force", false), Offline: req.GetBool("offline", false), NonInteractive: true, DryRun: true})
				if err != nil {
					return toToolError(err), nil
				}
				pending["pinned_dependencies"], pending["covered"] = preview.PinnedDependencies, preview.Covered
				if len(preview.Warnings) > 0 {
					pending["warnings"] = preview.Warnings
				}
				for _, p := range preview.PinnedDependencies {
					checked := "not checked on origin"
					if p.Checked {
						checked = "checked on origin"
					}
					message += "\n" + p.Package + " (" + checked + "):\n" + strings.TrimRight(p.Diff, "\n")
				}
			}
			if res, ok := requiresConfirmation(ctx, req, confirmSpec{
				Message: message,
				Pending: pending,
				Instruction: "Nothing was changed. unlink_remote edits pubspec.yaml files. Ask the user whether to unlink workspace '" + name +
					"' (workspace_status shows which files are linked), and only after they explicitly say yes call unlink_remote again with the same arguments and confirm=true.",
			}); !ok {
				return res, nil
			}
			result, err := svc.LinkRemote.Unlink(domain.UnlinkRemoteInput{Name: name, Pin: pin, Force: req.GetBool("force", false), Offline: req.GetBool("offline", false),
				PinDependency: pinDep, DropCovered: req.GetBool("drop_covered", false), NonInteractive: true})
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}

func sortedPinNames(m map[string]string) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func buildCheckUnlinkedTool() mcplib.Tool {
	return mcplib.NewTool("check_unlinked",
		mcplib.WithDescription("READ-ONLY: look for flutree managed blocks (written by link_remote) in the pubspec.yaml files under a path and report them. It is the same check as `flutree check-unlinked`, which CI and git hooks run to stop a temporary link from being merged. Use it before the user merges or pushes to a protected branch, or to see which files of a worktree are still linked (workspace_status shows it per workspace). It only reads files, needs no registry, skips .git, .dart_tool, build and node_modules and never follows symlinks. path is a repository or worktree folder (searched recursively) or a pubspec.yaml; it defaults to the server's working directory. Returns {schema:\"flutree.check_unlinked/v1\", path, ok, checked, linked[{file, workspace, line}]}; ok=false is a normal result (show the files and tell the user to run unlink_remote with the workspace name). CI WITHOUT FLUTREE: when the team's shared CI pipeline cannot install flutree, pass ci_snippet (sh, pwsh or github-actions) to get a ready-to-copy guard that needs only git instead of running the check: it fails when any tracked pubspec.yaml has a line '# flutree:managed-begin', ignoring .dart_tool, build, node_modules, .symlinks and .pub-cache, and it finds the same files and lines and gives the same pass/fail as this tool on tracked files (this tool also reads untracked files). Show the snippet to the user to add to their pipeline themselves (flutree never writes it into their repositories); with ci_snippet nothing is checked and path is ignored, and the result is {schema:\"flutree.ci_snippet/v1\", kind, snippet}. Fails with category input when the path does not exist or ci_snippet is not one of sh, pwsh, github-actions."),
		mcplib.WithString("path", mcplib.Description("Folder (searched recursively) or pubspec.yaml file to check. Default: the server's working directory. Ignored when ci_snippet is given.")),
		mcplib.WithString("ci_snippet", mcplib.Description("Optional: return a CI guard snippet that needs no flutree binary instead of checking: sh (POSIX shell), pwsh (PowerShell) or github-actions (a workflow step running the sh guard). No default: omit it to run the check.")),
		mcplib.WithReadOnlyHintAnnotation(true), mcplib.WithDestructiveHintAnnotation(false),
	)
}

func makeCheckUnlinkedHandler(svc MCPServices) toolHandler {
	return func(_ context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
		return withPanicRecovery(func() (*mcpCallToolResult, error) {
			if kind := strings.TrimSpace(req.GetString("ci_snippet", "")); kind != "" {
				snippet, err := domain.CISnippet(kind)
				if err != nil {
					return toToolError(err), nil
				}
				return marshalStructured(domain.CISnippetResult{Schema: domain.CISnippetSchema, Kind: kind, Snippet: snippet})
			}
			result, err := svc.LinkRemote.CheckUnlinked(strings.TrimSpace(req.GetString("path", "")))
			if err != nil {
				return toToolError(err), nil
			}
			return marshalStructured(result)
		})
	}
}
