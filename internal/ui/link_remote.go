package ui

import (
	"fmt"
	"io"

	"github.com/EndersonPro/flutree/internal/domain"
)

// RenderLinkRemote prints the report of `flutree link-remote` as plain text.
func RenderLinkRemote(w io.Writer, result domain.LinkRemoteResult) {
	title := "link-remote"
	if result.DryRun {
		title += " (dry run: nothing was written)"
	}
	fmt.Fprintf(w, "%s %s\n", title, result.Workspace)
	if result.Profile != "" {
		fmt.Fprintf(w, "Team profile applied: %s (profile:%s)\n", result.Profile, result.Profile)
	}
	if result.Hub != "" {
		fmt.Fprintf(w, "Hub: %s (its packages are linked inside the hub; the others point at the hub)\n", result.Hub)
	}
	for _, repo := range result.Repos {
		fmt.Fprintf(w, "[%s] %s (%s, branch %s)\n", repo.Status, repo.Repo, repo.Role, repo.Branch)
		fmt.Fprintf(w, "       %s\n", repo.Pubspec)
		for _, entry := range repo.Entries {
			line := fmt.Sprintf("       %s -> %s @ %s", entry.Package, entry.URL, entry.Ref)
			if entry.Path != "" {
				line += " (path: " + entry.Path + ")"
			}
			if entry.TookOver {
				line += " [replaced a manual entry, kept in the block]"
			}
			fmt.Fprintln(w, line)
		}
		for _, name := range repo.Kept {
			fmt.Fprintf(w, "       %s: manual entry kept, not linked\n", name)
		}
	}
	for _, conflict := range result.Conflicts {
		line := fmt.Sprintf("[CONFLICT] %s: %s already has a manual override", conflict.Repo, conflict.Package)
		if conflict.Resolution != "" {
			line += " (" + conflict.Resolution + ")"
		}
		fmt.Fprintln(w, line)
	}
	for _, branch := range result.Branches {
		state := "on origin"
		if !branch.OnOrigin {
			state = "NOT on origin"
		}
		fmt.Fprintf(w, "[branch] %s: %s is %s\n", branch.Repo, branch.Branch, state)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "[WARN] %s\n", warning)
	}
	if len(result.PushOrder) > 0 {
		fmt.Fprintln(w, "Push order (leaf packages first, root last):")
		for _, step := range result.PushOrder {
			fmt.Fprintf(w, "  %d. %s  (git -C %s push -u origin %s)\n", step.Order, step.Repo, step.Path, step.Branch)
		}
	}
	for _, path := range result.Overrides {
		fmt.Fprintf(w, "pubspec_overrides.yaml: %s (local pub get keeps resolving to the worktrees)\n", path)
	}
	switch {
	case result.DryRun:
		fmt.Fprintln(w, "Run again without --dry-run to write the managed blocks.")
	case result.Applied:
		fmt.Fprintln(w, "Linked. These pubspec.yaml changes are temporary and uncommitted: flutree never commits. Remove them with 'flutree unlink-remote "+result.Workspace+"' before merging.")
	}
}

// RenderUnlinkRemote prints the report of `flutree unlink-remote`.
func RenderUnlinkRemote(w io.Writer, result domain.UnlinkRemoteResult) {
	fmt.Fprintf(w, "unlink-remote %s\n", result.Workspace)
	for _, file := range result.Files {
		fmt.Fprintf(w, "[%s] %s\n", file.Status, file.Pubspec)
		for _, name := range file.Pinned {
			fmt.Fprintf(w, "       %s: pinned outside the block\n", name)
		}
		for _, name := range file.Restored {
			fmt.Fprintf(w, "       %s: manual entry given back\n", name)
		}
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(w, "[WARN] %s\n", warning)
	}
	for _, path := range result.Overrides {
		fmt.Fprintf(w, "pubspec_overrides.yaml: %s\n", path)
	}
	if result.Unlinked {
		fmt.Fprintln(w, "Unlinked. Without a pin the pubspec.yaml files are byte-identical to what they were before link-remote.")
	} else {
		fmt.Fprintln(w, "Nothing to unlink: no managed block of this workspace was found.")
	}
}

// RenderCheckUnlinked prints the report of `flutree check-unlinked`.
func RenderCheckUnlinked(w io.Writer, result domain.CheckUnlinkedResult) {
	if result.OK {
		fmt.Fprintf(w, "OK: no flutree managed block in %d pubspec.yaml file(s) under %s\n", result.Checked, result.Path)
		return
	}
	for _, linked := range result.Linked {
		fmt.Fprintf(w, "%s:%d: flutree managed block of workspace '%s' (remove with: flutree unlink-remote %s)\n",
			linked.File, linked.Line, linked.Workspace, linked.Workspace)
	}
}
