package ui

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"github.com/charmbracelet/lipgloss"
)

func RenderCreateDryPlan(plan domain.CreateDryPlan) {
	rows := [][]string{{
		"root",
		plan.Root.Repo.Name,
		plan.Root.Repo.PackageName,
		plan.Root.Branch,
		baseColumn(plan.Root),
		plan.Root.Path,
	}}
	for _, pkg := range plan.Packages {
		rows = append(rows, []string{"package", pkg.Repo.Name, packageColumn(pkg.Repo), pkg.Branch, baseColumn(pkg), pkg.Path})
	}
	worktreeTable := renderTable([]string{"Role", "Repository", "Package", "Branch", "Base Branch", "Path"}, rows)

	fileRows := [][]string{}
	if plan.OverridePath != "" {
		fileRows = append(fileRows, []string{"Override", plan.OverridePath})
	}
	for _, po := range plan.PackageOverrides {
		if po.Content != "" {
			fileRows = append(fileRows, []string{"Package override", po.Path})
		}
	}
	if plan.WorkspacePath != "" {
		fileRows = append(fileRows, []string{"Workspace", plan.WorkspacePath})
	}
	filesTable := renderTable([]string{"Type", "Path"}, fileRows)

	planHeader := uiIconStyle.Render("📋") + uiHeaderStyle.Render("Create Dry Plan")
	filesHeader := uiIconStyle.Render("📁") + uiSubheaderStyle.Render("Planned Files")
	safetyMsg := uiIconStyle.Render("⚡") + uiMutedStyle.Render("Safety gate: No git/filesystem side effects have been executed yet.")

	var b strings.Builder
	b.WriteString(planHeader)
	b.WriteString("\n")
	b.WriteString(uiBodyStyle.Render(worktreeTable))
	b.WriteString("\n")
	if len(fileRows) > 0 {
		b.WriteString(filesHeader)
		b.WriteString("\n")
		b.WriteString(uiBodyStyle.Render(filesTable))
		b.WriteString("\n")
	}
	if len(plan.BranchPlan) > 0 {
		b.WriteString(uiIconStyle.Render("🌿") + uiSubheaderStyle.Render("Branch plan (create --from-existing)"))
		b.WriteString("\n")
		for _, line := range branchPlanLines(plan.BranchPlan, plan.Root.BaseBranch) {
			b.WriteString(uiBodyStyle.Render(line))
			b.WriteString("\n")
		}
	}
	for _, w := range plan.Warnings {
		b.WriteString(uiIconStyle.Render("⚠") + uiMutedStyle.Render(w))
		b.WriteString("\n")
	}
	if line := baseSourcesLine(plan); line != "" {
		b.WriteString(uiIconStyle.Render("🌱") + uiMutedStyle.Render(line))
		b.WriteString("\n")
	}
	if plan.Profile != "" {
		b.WriteString(uiIconStyle.Render("👥") + uiMutedStyle.Render("Team profile applied: "+plan.Profile+" (profile:"+plan.Profile+")"))
		b.WriteString("\n")
	}
	if line := configSourcesLine(plan.ConfigFile, plan.ConfigSources); line != "" {
		b.WriteString(uiIconStyle.Render("⚙") + uiMutedStyle.Render(line))
		b.WriteString("\n")
	}
	b.WriteString(safetyMsg)
	fmt.Println(b.String())
}

// baseColumn is the base branch of a planned worktree, marked "(detected)"
// when neither a flag, the config nor the user gave it.
func baseColumn(p domain.PlannedWorktree) string {
	if p.BaseSource == "origin_head" || p.BaseSource == "local_default" {
		return p.BaseBranch + " (detected)"
	}
	return p.BaseBranch
}

// baseSourcesLine says where every base branch came from.
func baseSourcesLine(plan domain.CreateDryPlan) string {
	parts := []string{}
	for _, p := range append([]domain.PlannedWorktree{plan.Root}, plan.Packages...) {
		if p.BaseSource == "" {
			continue
		}
		parts = append(parts, p.Repo.Name+"="+p.BaseBranch+" from "+baseSourceLabel(p.BaseSource))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Base branches: " + strings.Join(parts, ", ")
}

func baseSourceLabel(source string) string {
	switch source {
	case "origin_head":
		return "origin/HEAD"
	case "local_default":
		return "the local default branch"
	case "flag":
		return "flags"
	case "project":
		return "project config"
	case "global":
		return "global config"
	case "prompt":
		return "your answer"
	}
	return source
}

// branchPlanLines renders one line per repository of a --from-existing plan:
// the real branch, its source and how it will be used.
func branchPlanLines(entries []domain.BranchPlanEntry, base string) []string {
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		line := fmt.Sprintf("  %s  %s  source=%s", e.Repo, e.Branch, e.Source)
		if e.RequestedBranch != "" {
			line += " (matches requested " + e.RequestedBranch + ")"
		}
		switch e.Source {
		case domain.BranchSourceNew:
			line += " (will be created from " + base + ")"
		case domain.BranchSourceOrigin:
			line += " (tracks " + e.Upstream + ")"
		case domain.BranchSourceBoth:
			line += fmt.Sprintf(" ahead=%d behind=%d (tracks %s)", e.Ahead, e.Behind, e.Upstream)
		case domain.BranchSourceLocal:
			line += " (not on origin)"
		}
		lines = append(lines, line)
	}
	return lines
}

// configSourcesLine is the one-line summary of which layer decided each value,
// shown only when the root repository has a project section in the local config.
func configSourcesLine(file string, sources domain.ConfigSources) string {
	if file == "" || len(sources) == 0 {
		return ""
	}
	groups := []struct {
		match func(domain.ConfigSource) bool
		label func(domain.ConfigSource) string
	}{
		{func(s domain.ConfigSource) bool { return s == domain.ConfigSourceFlag }, func(domain.ConfigSource) string { return "flags" }},
		{func(s domain.ConfigSource) bool { return s == domain.ConfigSourceProject }, func(domain.ConfigSource) string { return "project config" }},
		{func(s domain.ConfigSource) bool {
			return strings.HasPrefix(string(s), domain.ConfigSourceProfilePrefix)
		}, func(s domain.ConfigSource) string { return string(s) }},
		{func(s domain.ConfigSource) bool { return s == domain.ConfigSourceGlobal }, func(domain.ConfigSource) string { return "global config" }},
	}
	parts := []string{}
	for _, g := range groups {
		// One part per distinct source (profile:<name> keeps its name).
		byLabel := map[string][]string{}
		labels := []string{}
		for key, source := range sources {
			if !g.match(source) {
				continue
			}
			label := g.label(source)
			if _, seen := byLabel[label]; !seen {
				labels = append(labels, label)
			}
			byLabel[label] = append(byLabel[label], key)
		}
		sort.Strings(labels)
		for _, label := range labels {
			keys := byLabel[label]
			sort.Strings(keys)
			parts = append(parts, label+": "+strings.Join(keys, ", "))
		}
	}
	if len(parts) == 0 {
		return "Config " + file + " found; every value is a default."
	}
	return "Config decided by " + strings.Join(parts, "; ") + " (" + file + ")."
}

func RenderCreateSuccess(result domain.CreateResult) {
	var b strings.Builder
	b.WriteString(KeyValue("Name", result.Record.Name))
	b.WriteString("\n")
	b.WriteString(KeyValue("Branch", result.Record.Branch))
	b.WriteString("\n")
	b.WriteString(KeyValue("Path", result.Record.Path))
	b.WriteString("\n")
	b.WriteString(KeyValue("Packages", strings.Join(result.SelectedPackages, ", ")))
	if result.Profile != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Profile", result.Profile))
	}
	if result.WorkspacePath != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Workspace", result.WorkspacePath))
	}
	if result.ContainerPath != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Location", result.ContainerPath))
	}
	if len(result.BranchPlan) > 0 {
		b.WriteString("\n")
		b.WriteString(KeyValue("Branches", strings.TrimSpace(strings.Join(branchPlanLines(result.BranchPlan, ""), "; "))))
	}
	if result.Linked {
		b.WriteString("\n")
		note := "managed block already in " + fmt.Sprint(len(result.LinkedFiles)) + " pubspec file(s)"
		if result.LinkedAs != "" {
			note += " (named " + result.LinkedAs + "; nothing changed)"
		}
		b.WriteString(KeyValue("Linked", note))
	}
	writePackageOverrideSummary(&b, result.PackageOverrides)
	writeSDKSummary(&b, result.SDKSetup)
	writeLocalBaseSummary(&b, result.LocalBaseUpdates)
	b.WriteString("\n")
	b.WriteString(KeyValue("Next", result.NextStep))
	if result.AgentDir != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Open your agent from", result.AgentDir))
	}

	header := uiIconStyle.Render("✅") + uiSuccessHeader.Render("Worktree Created")
	fmt.Println(header)
	fmt.Println(SuccessBox(b.String()))
	for _, w := range result.Warnings {
		fmt.Fprintf(os.Stderr, "[warning] %s\n", w)
	}
	warnSDKFailures(result.SDKSetup)
	warnPostCreateDirty(result.PostCreateDirty)
}

// writeSDKSummary adds one "SDK" line listing the worktrees whose SDK manager
// ran successfully ("<repo>: <manager> <version>") and one "SDK skipped" line
// for the worktrees that already pinned the version.
func writeSDKSummary(b *strings.Builder, results []domain.SDKSetupResult) {
	configured := []string{}
	skipped := []string{}
	for _, r := range results {
		switch r.Status {
		case "configured":
			configured = append(configured, fmt.Sprintf("%s: %s %s", r.Repo, r.Manager, r.Version))
		case "skipped":
			skipped = append(skipped, fmt.Sprintf("%s: %s %s (%s)", r.Repo, r.Manager, r.Version, r.Message))
		}
	}
	if len(configured) > 0 {
		b.WriteString("\n")
		b.WriteString(KeyValue("SDK", strings.Join(configured, ", ")))
	}
	if len(skipped) > 0 {
		b.WriteString("\n")
		b.WriteString(KeyValue("SDK skipped", "already pinned - "+strings.Join(skipped, ", ")))
	}
	for _, r := range results {
		if len(r.RestoredFiles) > 0 {
			b.WriteString("\n")
			b.WriteString(KeyValue("SDK restored "+r.Repo, strings.Join(r.RestoredFiles, ", ")+" (restored: only formatting or the same version changed)"))
		}
	}
}

// warnSDKFailures prints one stderr warning per worktree whose SDK manager
// failed, and one per tracked file it changed for real; the worktree itself
// was created and stays usable.
func warnSDKFailures(results []domain.SDKSetupResult) {
	for _, r := range results {
		for _, w := range r.Warnings {
			fmt.Fprintf(os.Stderr, "[warning] SDK setup in %s: %s\n", r.Repo, w)
		}
		if r.Status != "failed" {
			continue
		}
		fmt.Fprintf(os.Stderr, "[warning] SDK setup failed for %s (%s %s): %s\n", r.Repo, r.Manager, r.Version, r.Message)
		fmt.Fprintf(os.Stderr, "Hint: run the SDK manager manually in %s\n", r.Path)
	}
}

// writeLocalBaseSummary lists what happened to each local base branch after a
// sync: updated N commits, or skipped with the reason.
func writeLocalBaseSummary(b *strings.Builder, updates []domain.LocalBaseUpdate) {
	for _, u := range updates {
		var line string
		switch u.Status {
		case domain.LocalBaseUpdated:
			line = fmt.Sprintf("updated %d commits", u.Commits)
		case domain.LocalBaseUpToDate:
			line = "already up to date"
		default:
			line = u.Status
			if u.Reason != "" {
				line += ": " + u.Reason
			}
		}
		b.WriteString("\n")
		b.WriteString(KeyValue("Local "+u.Base+" ("+u.Repo+")", line))
	}
}

// warnPostCreateDirty prints one stderr warning per new worktree that is not
// clean after creation, besides the files flutree owns.
func warnPostCreateDirty(dirty []domain.PostCreateDirty) {
	for _, d := range dirty {
		fmt.Fprintf(os.Stderr, "[warning] %s is not clean after creation (%s): %s\n", d.Repo, d.Path, strings.Join(d.Files, ", "))
	}
}

func RenderDryRunOnly() {
	var b strings.Builder
	b.WriteString(uiMutedStyle.Render("No filesystem or git changes were applied."))

	header := uiIconStyle.Render("ℹ️") + uiInfoHeader.Render("Dry Plan Completed")
	fmt.Println(header)
	fmt.Println(InfoBox(b.String()))
}

func RenderCompleteSuccess(result domain.CompleteResult) {
	var b strings.Builder
	b.WriteString(KeyValue("Name", result.Record.Name))
	b.WriteString("\n")
	b.WriteString(KeyValue("Worktree", "removed"))
	if result.StaleCleaned {
		b.WriteString("\n")
		b.WriteString(KeyValue("Registry", "stale entry cleaned (missing path)"))
	}
	b.WriteString("\n")
	if result.Branches == nil {
		b.WriteString(KeyValue("Branch", result.Record.Branch+" (retained)"))
	} else {
		for i, br := range result.Branches {
			if i > 0 {
				b.WriteString("\n")
			}
			status := br.Status
			if br.MergeMethod != "" && br.MergeMethod != "ancestor" {
				status += " [merged via " + br.MergeMethod + "]"
			}
			if br.BaseInferred {
				status += " [base " + br.BaseBranch + ", inferred]"
			}
			if br.Reason != "" {
				status += " (" + br.Reason + ")"
			}
			b.WriteString(KeyValue("Branch", br.Branch+": "+status))
		}
	}

	for _, r := range result.AtRisk {
		if r.DirtyCount > 0 {
			b.WriteString("\n")
			b.WriteString(KeyValue("Removed uncommitted", r.Name+": "+strings.Join(r.DirtyFiles, ", ")))
		}
		if r.UnpushedCommits > 0 {
			subjects := make([]string, 0, len(r.Unpushed))
			for _, c := range r.Unpushed {
				subjects = append(subjects, c.Sha+" "+c.Subject)
			}
			b.WriteString("\n")
			b.WriteString(KeyValue("Unpushed", r.Branch+": "+strings.Join(subjects, "; ")+" (kept on the branch)"))
		}
	}

	header := uiIconStyle.Render("✅") + uiSuccessHeader.Render("Worktree Completed")
	fmt.Println(header)
	fmt.Println(SuccessBox(b.String()))
}

func RenderPubGetSuccess(result domain.PubGetResult) {
	var b strings.Builder
	b.WriteString(KeyValue("Workspace", result.WorkspaceName))
	if result.Force {
		b.WriteString("\n")
		b.WriteString(KeyValue("Mode", "force (clean + lock removal)"))
	}
	b.WriteString("\n")

	for _, pkg := range result.Packages {
		b.WriteString(uiBodyStyle.Render(
			lipgloss.NewStyle().Foreground(uiInfoColor).Render("•") + " " +
				lipgloss.NewStyle().Render(fmt.Sprintf("package | %s | tool=%s | %s", pkg.Name, pkg.Tool, pkg.Path)),
		))
		b.WriteString("\n")
	}
	b.WriteString(uiBodyStyle.Render(
		lipgloss.NewStyle().Foreground(uiSuccessColor).Render("★") + " " +
			lipgloss.NewStyle().Render(fmt.Sprintf("root    | %s | tool=%s | %s", result.Root.Name, result.Root.Tool, result.Root.Path)),
	))

	header := uiIconStyle.Render("✅") + uiSuccessHeader.Render("Pub Get Completed")
	fmt.Println(header)
	fmt.Println(SuccessBox(b.String()))
}

func RenderCleanSuccess(result domain.CleanResult) {
	var b strings.Builder
	b.WriteString(KeyValue("Worktree", result.Record.Name))
	b.WriteString("\n")
	b.WriteString(KeyValue("Path", result.Record.Path))
	b.WriteString("\n")
	b.WriteString(KeyValue("Tool", string(result.Tool)))
	if result.Force {
		b.WriteString("\n")
		b.WriteString(KeyValue("Mode", "force"))
	}
	if result.LockRemoved {
		b.WriteString("\n")
		b.WriteString(KeyValue("Lock", "pubspec.lock removed"))
	}

	header := uiIconStyle.Render("✅") + uiSuccessHeader.Render("Worktree Clean Completed")
	fmt.Println(header)
	fmt.Println(SuccessBox(b.String()))
}

// writePackageOverrideSummary lists the package override files and any skip note.
func writePackageOverrideSummary(b *strings.Builder, results []domain.PackageOverrideResult) {
	for _, r := range results {
		b.WriteString("\n")
		line := r.Status + " " + r.Path
		if r.Note != "" {
			line += " (" + r.Note + ")"
		}
		b.WriteString(KeyValue("Package override "+r.Repo, line))
	}
}

func RenderAddRepoSuccess(result domain.AddRepoResult) {
	var b strings.Builder
	b.WriteString(KeyValue("Workspace", result.WorkspaceName))
	b.WriteString("\n")
	b.WriteString(KeyValue("Branch", result.SelectedBranch))
	b.WriteString("\n")
	b.WriteString(KeyValue("Added repos", strings.Join(result.AddedRepos, ", ")))
	if len(result.AddedPackages) > 0 {
		b.WriteString("\n")
		b.WriteString(KeyValue("Added packages", strings.Join(result.AddedPackages, ", ")))
	}
	b.WriteString("\n")
	b.WriteString(KeyValue("Override updated", result.OverridePath))
	if result.Profile != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Profile", result.Profile))
	}
	if result.ContainerPath != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Location", result.ContainerPath))
	}
	writePackageOverrideSummary(&b, result.PackageOverrides)
	writeSDKSummary(&b, result.SDKSetup)
	writeLocalBaseSummary(&b, result.LocalBaseUpdates)
	if result.AgentDir != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Open your agent from", result.AgentDir))
	}

	header := uiIconStyle.Render("✅") + uiSuccessHeader.Render("Repository Attached")
	fmt.Println(header)
	fmt.Println(SuccessBox(b.String()))
	warnSDKFailures(result.SDKSetup)
	warnPostCreateDirty(result.PostCreateDirty)
}

// listSize is the Size cell of `flutree list`; unmanaged worktrees have none.
func listSize(row domain.ListRow) string {
	if row.SizeBytes == nil {
		return "-"
	}
	return domain.FormatBytes(*row.SizeBytes)
}

// listAge is the Age cell: whole days since creation, flagged when stale.
func listAge(row domain.ListRow) string {
	if row.AgeDays == nil {
		return "-"
	}
	age := fmt.Sprintf("%dd", *row.AgeDays)
	if row.Stale {
		age += " (stale)"
	}
	return age
}

func RenderList(rows []domain.ListRow, includeUnmanaged bool) {
	if len(rows) == 0 {
		next := "Run `flutree create <name> --branch <branch>` to start one."
		if includeUnmanaged {
			next = "No managed or unmanaged worktrees found in discovered repositories."
		}

		var b strings.Builder
		b.WriteString(uiMutedStyle.Render("No managed worktrees found."))
		b.WriteString("\n")
		b.WriteString(uiMutedStyle.Render(next))

		header := uiIconStyle.Render("📭") + uiHeaderStyle.Render("Empty State")
		fmt.Println(header)
		fmt.Println(InfoBox(b.String()))
		return
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Status != rows[j].Status {
			return rows[i].Status < rows[j].Status
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Path < rows[j].Path
	})

	tableRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		displayName := row.Name
		if n := max(row.PackageCount, row.MemberCount); n > 0 {
			displayName = fmt.Sprintf("%s (+%d packages)", row.Name, n)
		}
		tableRows = append(tableRows, []string{displayName, row.Branch, statusWithReason(row.Status, row.Reason), listSize(row), listAge(row), row.Path})
	}

	header := uiIconStyle.Render("🌳") + uiHeaderStyle.Render("Managed Worktrees")
	fmt.Println(header)
	fmt.Println(uiBodyStyle.Render(renderStyledTable([]string{"Name", "Branch", "Status", "Size", "Age", "Path"}, tableRows, rows)))
}

// statusWithReason shows "broken (source_repo_missing)" for a broken status.
func statusWithReason(status, reason string) string {
	if reason == "" {
		return status
	}
	return status + " (" + reason + ")"
}

// RenderWorkspaceStatus prints the validated state of a workspace: one row per
// worktree with its status, dirtiness and ahead/behind, then any warnings.
func RenderWorkspaceStatus(status domain.WorkspaceStatus) {
	var b strings.Builder
	b.WriteString(KeyValue("Workspace", status.Name))
	b.WriteString("\n")
	b.WriteString(KeyValue("Branch", status.Branch))
	b.WriteString("\n")
	b.WriteString(KeyValue("Status", statusWithReason(status.Status, status.Reason)))
	b.WriteString("\n")
	b.WriteString(KeyValue("Container", status.ContainerPath))
	if status.WorkspaceFile != "" {
		b.WriteString("\n")
		b.WriteString(KeyValue("Workspace file", status.WorkspaceFile))
	}
	if status.Linked {
		b.WriteString("\n")
		b.WriteString(KeyValue("Linked", fmt.Sprintf("yes: %d pubspec.yaml file(s) hold a flutree managed block; run 'flutree unlink-remote %s' before merging", len(status.LinkedFiles), status.Name)))
	}
	if status.ReadyToPush != nil {
		b.WriteString("\n")
		b.WriteString(KeyValue("Ready to push", ReadyToPushSummary(*status.ReadyToPush)))
	}

	worktrees := append([]domain.WorktreeStatus{status.Root}, status.Packages...)
	rows := make([][]string, 0, len(worktrees))
	var notes []string
	for _, wt := range worktrees {
		dirty := "clean"
		if wt.HeadOK != nil && !*wt.HeadOK {
			// Never clean: the state is the broken HEAD itself.
			rows = append(rows, []string{wt.Role, wt.Name, "broken: " + wt.Reason, wt.Branch, "-", "-", wt.Path})
			notes = append(notes, wt.Name+": "+wt.AheadBehindNote)
			continue
		}
		if wt.DirtyError != "" {
			dirty = "unknown"
			notes = append(notes, wt.Name+": could not check for uncommitted changes: "+wt.DirtyError)
		} else if wt.Dirty {
			dirty = "dirty"
		}
		rows = append(rows, []string{wt.Role, wt.Name, statusWithReason(wt.Status, wt.Reason), wt.Branch, dirty, aheadBehindCell(wt), wt.Path})
		for _, member := range wt.Members {
			overrides := "no pubspec_overrides.yaml"
			if member.Overrides.Exists {
				overrides = fmt.Sprintf("pubspec_overrides.yaml with %d entries", len(member.Overrides.Entries))
			}
			notes = append(notes, fmt.Sprintf("%s holds package %s at %s (%s)", wt.Name, member.Package, member.Subpath, overrides))
		}
		if wt.BaseWarning != "" {
			notes = append(notes, wt.Name+": "+wt.BaseWarning)
		}
		if wt.Ahead == nil && wt.AheadBehindNote != "" {
			notes = append(notes, wt.Name+": "+wt.AheadBehindNote)
		}
	}

	fmt.Println(uiIconStyle.Render("🌳") + uiHeaderStyle.Render("Workspace Status"))
	fmt.Println(InfoBox(b.String()))
	fmt.Println(uiBodyStyle.Render(renderStyledTableNoZebra(
		[]string{"Role", "Name", "Status", "Branch", "Changes", "Ahead/Behind", "Path"}, rows)))
	for _, note := range notes {
		fmt.Println(uiMutedStyle.Render("note: " + note))
	}
}

// ReadyToPushSummary is the one-line text of the ready-to-push block of status:
// how many commits are unpushed and which branches are missing on origin.
func ReadyToPushSummary(r domain.ReadyToPush) string {
	parts := []string{}
	if r.TotalUnpushed > 0 {
		parts = append(parts, fmt.Sprintf("%d unpushed commit(s)", r.TotalUnpushed))
	}
	// A branch is "not on origin" only when origin itself answered; from local
	// refs it is only "not seen on origin".
	when := "an unknown time"
	if r.LocalRefsFetchedAt != "" {
		when = r.LocalRefsFetchedAt
	}
	byName := map[string]domain.ReadyToPushRepo{}
	for _, repo := range r.Repos {
		byName[repo.Repo] = repo
	}
	var notOnOrigin, notSeen []string
	seenAt, seenAtKnown := "", true
	for _, name := range r.MissingOnOrigin {
		repo := byName[name]
		if repo.RemoteChecked {
			notOnOrigin = append(notOnOrigin, name)
			continue
		}
		notSeen = append(notSeen, name)
		// The oldest fetch time of the repositories named (RFC 3339 UTC sorts).
		switch {
		case repo.LocalRefsFetchedAt == "":
			seenAtKnown = false
		case seenAt == "" || repo.LocalRefsFetchedAt < seenAt:
			seenAt = repo.LocalRefsFetchedAt
		}
	}
	seenWhen := "an unknown time"
	if seenAtKnown && seenAt != "" {
		seenWhen = seenAt
	}
	if len(notOnOrigin) > 0 {
		parts = append(parts, "branch not on origin: "+strings.Join(notOnOrigin, ", "))
	}
	if len(notSeen) > 0 {
		parts = append(parts, "not seen on origin: "+strings.Join(notSeen, ", ")+" (local refs from "+seenWhen+", may be stale)")
	}
	if unchecked := r.NotChecked(); len(unchecked) > 0 {
		items := make([]string, 0, len(unchecked))
		for _, repo := range unchecked {
			items = append(items, repo.Repo+" ("+repo.RemoteError.Kind+": "+repo.RemoteError.Message+")")
		}
		parts = append(parts, "origin not checked: "+strings.Join(items, ", "))
	}
	nothing := len(parts) == 0
	if nothing {
		parts = append(parts, "nothing to push")
	}
	if r.UsesLocalRefs() && len(notSeen) == 0 {
		parts = append(parts, "based on local refs from "+when+", may be stale")
	}
	if nothing {
		return strings.Join(parts, "; ")
	}
	return strings.Join(parts, "; ") + "; 'flutree push <workspace> --dry-run' shows the plan"
}

func aheadBehindCell(wt domain.WorktreeStatus) string {
	if wt.Ahead == nil || wt.Behind == nil {
		return "-"
	}
	cell := fmt.Sprintf("+%d/-%d", *wt.Ahead, *wt.Behind)
	if wt.ComparedTo != "" {
		cell += " vs " + wt.ComparedTo
	}
	return cell
}

// RenderVerifyRemote prints the verify-remote report: one block per step with
// its status and the tail of the tool output, the path-dependency warnings and
// the proof that the workspace was left untouched.
func RenderVerifyRemote(w io.Writer, result domain.VerifyRemoteResult) {
	fmt.Fprintf(w, "verify-remote %s (root: %s)\n", result.Workspace, result.Root)
	labels := map[string]string{
		domain.VerifyStatusPassed:  "[OK]  ",
		domain.VerifyStatusFailed:  "[FAIL]",
		domain.VerifyStatusSkipped: "[SKIP]",
	}
	for _, step := range result.Steps {
		line := labels[step.Status] + " " + step.Name
		if step.Command != "" {
			line += ": " + step.Command
		}
		if step.ExitCode != nil && *step.ExitCode != 0 {
			line += fmt.Sprintf(" (exit %d)", *step.ExitCode)
		}
		fmt.Fprintln(w, line)
		if step.Message != "" {
			fmt.Fprintf(w, "       %s\n", step.Message)
		}
		if step.Status == domain.VerifyStatusFailed && step.OutputTail != "" {
			prefix := "       | "
			if step.OutputTruncated {
				fmt.Fprintf(w, "%s(output truncated to its tail)\n", prefix)
			}
			for _, outLine := range strings.Split(step.OutputTail, "\n") {
				fmt.Fprintf(w, "%s%s\n", prefix, outLine)
			}
		}
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "[WARN] %s\n", warning)
	}
	if result.Worktree.Unchanged {
		fmt.Fprintf(w, "Workspace unchanged: git status and pubspec_overrides.yaml are identical before and after (%d worktree(s) checked).\n", len(result.Worktree.Checked))
	} else {
		fmt.Fprintln(w, "[FAIL] Workspace CHANGED while verifying:")
		for _, diff := range result.Worktree.Differences {
			fmt.Fprintf(w, "       %s\n", diff)
		}
	}
	if result.TempDirRemoved {
		fmt.Fprintln(w, "Temporary copy removed.")
	} else if result.TempDir != "" {
		fmt.Fprintf(w, "[WARN] Temporary copy NOT removed: %s\n", result.TempDir)
	}
	if result.OK {
		fmt.Fprintln(w, "Result: the workspace resolves without its local overrides.")
	} else {
		fmt.Fprintln(w, "Result: FAILED.")
	}
}

// packageColumn shows the package of a repository, or the members of a
// repository whose packages live in subfolders as "name (subpath), ...".
func packageColumn(repo domain.DiscoveredFlutterRepo) string {
	if len(repo.Members) == 0 {
		return repo.PackageName
	}
	parts := make([]string, 0, len(repo.Members))
	for _, m := range repo.Members {
		parts = append(parts, m.Name+" ("+m.Subpath+")")
	}
	return strings.Join(parts, ", ")
}
