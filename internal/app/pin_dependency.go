package app

import (
	"fmt"
	"os"
	"path"
	"reflect"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"gopkg.in/yaml.v3"
)

// This file is `unlink-remote --pin-dependency`: it edits, as text, the `ref:` of
// a regular git dependency (under `dependencies:`) of the root pubspec.yaml,
// checks that the ref exists on the origin of that dependency, and reports which
// managed overrides of the root the pinned ref now covers. It never creates a
// tag and never touches `version:`.

// RemoteRepoPort is the optional git capability behind the hub release steps:
// it asks or reads a remote by URL. Reads happen in a temporary repository
// outside the product repositories. A git adapter without it makes the
// features that need it degrade (the ref is not checked, coverage is
// "unverified", a hub that is not a member is not detected offline-only).
type RemoteRepoPort interface {
	// RemoteRefKindAt says whether ref is a "tag" or a "branch" of the repository
	// at url, or "" for neither. Errors are typed like RemoteRefKind.
	RemoteRefKindAt(url, ref string) (string, error)
	// ReadRemoteFile returns file at ref of the repository at url.
	ReadRemoteFile(url, ref, file string) ([]byte, error)
	// RemoteRefContains relates ref of url to the tip of branch in the local
	// repository at repoPath: domain.Containment*.
	RemoteRefContains(url, ref, repoPath, branch string) (string, error)
}

// depRefChange is the edit of one dependency's ref.
type depRefChange struct {
	url, sub string
	from, to string
	// line is the 1-based line that was edited, or inserted.
	line int
	// diff is the unified-style rendering of the edit.
	diff string
}

// pinDependencyRef sets the `ref:` of the git dependency name under
// `dependencies:` to ref, changing only that line (or inserting one when the
// dependency has no ref). file labels the diff.
func pinDependencyRef(content, file, name, ref string) (string, depRefChange, error) {
	next, change, err := pinDependencyRefText(content, file, name, ref)
	if err != nil {
		return "", change, err
	}
	if err := verifyPinnedYAML(content, next, name, ref); err != nil {
		return "", change, err
	}
	return next, change, nil
}

// verifyPinnedYAML is the last guard before anything is written: the edited
// text must still parse, and the whole document must equal the original except
// for the ref of dependency name.
func verifyPinnedYAML(before, after, name, ref string) error {
	refuse := func(detail string) error {
		return domain.NewError(domain.CategoryPrecondition, 3,
			"Pinning the ref of dependency '"+name+"' would corrupt pubspec.yaml ("+detail+"); nothing was written.",
			"Edit the ref of that dependency by hand and run the command again.", nil)
	}
	var want, got any
	if err := yaml.Unmarshal([]byte(before), &want); err != nil {
		return refuse("the original does not parse")
	}
	if err := yaml.Unmarshal([]byte(after), &got); err != nil {
		return refuse("the edited text does not parse: " + err.Error())
	}
	top, _ := want.(map[string]any)
	deps, _ := top["dependencies"].(map[string]any)
	dep, _ := deps[name].(map[string]any)
	gitBody, ok := dep["git"].(map[string]any)
	if !ok {
		return refuse("the dependency has no git mapping")
	}
	gitBody["ref"] = ref
	if !reflect.DeepEqual(want, got) {
		return refuse("other keys of the file changed")
	}
	return nil
}

func pinDependencyRefText(content, file, name, ref string) (string, depRefChange, error) {
	var change depRefChange
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return "", change, domain.NewError(domain.CategoryPrecondition, 3, "pubspec.yaml could not be parsed.", err.Error(), err)
	}
	var deps *yaml.Node
	if len(doc.Content) > 0 && doc.Content[0].Kind == yaml.MappingNode {
		top := doc.Content[0]
		for i := 0; i+1 < len(top.Content); i += 2 {
			if top.Content[i].Value == "dependencies" && top.Content[i+1].Kind == yaml.MappingNode {
				deps = top.Content[i+1]
			}
		}
	}
	var spec *yaml.Node
	var gitDeps []string
	if deps != nil {
		for i := 0; i+1 < len(deps.Content); i += 2 {
			if _, _, ok := gitSpec(deps.Content[i+1]); ok {
				gitDeps = append(gitDeps, deps.Content[i].Value)
			}
			if deps.Content[i].Value == name {
				spec = deps.Content[i+1]
			}
		}
	}
	available := "The root pubspec.yaml has no git dependency under dependencies:."
	if len(gitDeps) > 0 {
		available = "Git dependencies of the root: " + strings.Join(gitDeps, ", ") + "."
	}
	if spec == nil {
		return "", change, domain.NewError(domain.CategoryInput, 2,
			"'"+name+"' is not a dependency of the root pubspec.yaml (under dependencies:).", available+" --pin-dependency takes <package>=<ref>.", nil)
	}
	url, sub, ok := gitSpec(spec)
	if !ok {
		return "", change, domain.NewError(domain.CategoryInput, 2,
			"Dependency '"+name+"' of the root is not a git dependency, so it has no ref to pin.", available, nil)
	}
	change.url, change.sub, change.to = url, sub, ref

	var body *yaml.Node
	for i := 0; i+1 < len(spec.Content); i += 2 {
		if spec.Content[i].Value == "git" {
			body = spec.Content[i+1]
		}
	}
	if body.Kind != yaml.MappingNode {
		return "", change, domain.NewError(domain.CategoryPrecondition, 3,
			"Dependency '"+name+"' declares git: as a plain URL, so it has no ref: line to edit.",
			"flutree edits it as text and supports the block form (git:, url:, ref:). Convert it by hand and run the command again.", nil)
	}
	lines := splitLines(content)
	var refKey, refVal *yaml.Node
	last := 0
	for i := 0; i+1 < len(body.Content); i += 2 {
		k, v := body.Content[i], body.Content[i+1]
		if k.Value == "ref" {
			refKey, refVal = k, v
		}
		for _, n := range []*yaml.Node{k, v} {
			if n.Line > last {
				last = n.Line
			}
		}
	}

	flow := spec.Style&yaml.FlowStyle != 0 || body.Style&yaml.FlowStyle != 0
	if refKey == nil {
		if flow {
			return "", change, domain.NewError(domain.CategoryPrecondition, 3,
				"Dependency '"+name+"' declares git: as an inline {...} mapping without a ref, so a ref: line cannot be added.",
				"Add the ref by hand (or convert the dependency to the block form) and run the command again.", nil)
		}
		// No ref: insert one after the last line of the git mapping.
		idx := last - 1
		indent := body.Content[0].Column - 1
		eol := detectEOL(content)
		newLine := strings.Repeat(" ", indent) + "ref: " + yamlScalar(ref)
		if lineEOL(lines[idx]) == "" {
			lines[idx] += eol
		} else {
			newLine += lineEOL(lines[idx])
		}
		lines = append(lines[:idx+1], append([]string{newLine}, lines[idx+1:]...)...)
		change.line = idx + 2
		change.diff = diffText(file, change.line, "", strings.TrimRight(newLine, "\r\n"))
		return strings.Join(lines, ""), change, nil
	}
	if refVal.Kind != yaml.ScalarNode || refVal.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return "", change, domain.NewError(domain.CategoryPrecondition, 3,
			"The ref of dependency '"+name+"' is not a single-line value.", "Edit it by hand and run the command again.", nil)
	}
	idx := refVal.Line - 1
	body0 := lineBody(lines[idx])
	runes := []rune(body0)
	change.from = refVal.Value
	change.line = idx + 1
	var edited string
	if refVal.Tag == "!!null" && refVal.Value == "" && refVal.Style == 0 {
		// "ref:" with nothing after it.
		edited = strings.TrimRight(body0, " ") + " " + yamlScalar(ref)
	} else {
		col := refVal.Column - 1
		if col < 0 || col > len(runes) {
			return "", change, domain.NewError(domain.CategoryPrecondition, 3, "The ref line of '"+name+"' could not be located.", "", nil)
		}
		end := scalarEnd(runes, col, refVal.Style, flow)
		edited = string(runes[:col]) + renderRef(ref, refVal.Style) + string(runes[end:])
	}
	change.diff = diffText(file, change.line, body0, edited)
	lines[idx] = edited + lineEOL(lines[idx])
	return strings.Join(lines, ""), change, nil
}

// scalarEnd returns the index in runes where the scalar that starts at col ends.
// In a flow mapping ({...}) a plain scalar also ends at ',' or '}'.
func scalarEnd(runes []rune, col int, style yaml.Style, flow bool) int {
	switch {
	case style&yaml.DoubleQuotedStyle != 0:
		for i := col + 1; i < len(runes); i++ {
			if runes[i] == '\\' {
				i++
			} else if runes[i] == '"' {
				return i + 1
			}
		}
	case style&yaml.SingleQuotedStyle != 0:
		for i := col + 1; i < len(runes); i++ {
			if runes[i] == '\'' {
				if i+1 < len(runes) && runes[i+1] == '\'' {
					i++
					continue
				}
				return i + 1
			}
		}
	default:
		end := len(runes)
		if flow {
			for i := col; i < len(runes); i++ {
				if runes[i] == ',' || runes[i] == '}' || runes[i] == ']' {
					end = i
					break
				}
			}
		}
		for i := col; i+1 < end; i++ {
			if (runes[i] == ' ' || runes[i] == '\t') && runes[i+1] == '#' {
				end = i
				break
			}
		}
		for end > col && (runes[end-1] == ' ' || runes[end-1] == '\t') {
			end--
		}
		return end
	}
	return len(runes)
}

// renderRef writes ref the way the replaced value was quoted.
func renderRef(ref string, style yaml.Style) string {
	switch {
	case style&yaml.DoubleQuotedStyle != 0 && !strings.ContainsAny(ref, "\"\\"):
		return `"` + ref + `"`
	case style&yaml.SingleQuotedStyle != 0 && !strings.Contains(ref, "'"):
		return "'" + ref + "'"
	}
	return yamlScalar(ref)
}

// diffText renders one changed (or inserted, when old is empty) line.
func diffText(file string, line int, old, next string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ %s\n@@ line %d @@\n", file, file, line)
	if old != "" {
		b.WriteString("-" + old + "\n")
	}
	b.WriteString("+" + next + "\n")
	return b.String()
}

// pinnedHub is a dependency of the root whose ref was just pinned.
type pinnedHub struct {
	name, url, sub, ref string
	checked             bool
}

// pinDependencies runs `unlink-remote --pin-dependency`: it pins the git
// dependencies of the root, reports which managed overrides of the root the
// pinned refs cover and, when asked (--drop-covered, or the user says yes),
// removes exactly those from the root's managed block. The rest of the block
// stays: this mode does not unlink.
func (s *LinkRemoteService) pinDependencies(input domain.UnlinkRemoteInput, ws string, members []linkMember, result *domain.UnlinkRemoteResult) error {
	if len(input.Pin) > 0 {
		return domain.NewError(domain.CategoryInput, 2,
			"--pin-dependency cannot be combined with --pin.",
			"--pin-dependency pins a dependency of the root and keeps the managed block; --pin unlinks. Run them as two commands.", nil)
	}
	root := members[0]
	raw, err := os.ReadFile(root.pubspec)
	if err != nil {
		return err
	}
	content := string(raw)
	port, canAsk := s.git.(RemoteRepoPort)

	var hubs []pinnedHub
	var changes []domain.UnlinkRemotePinnedDependency
	for _, name := range sortedPinNames(input.PinDependency) {
		ref := strings.TrimSpace(input.PinDependency[name])
		if ref == "" {
			return domain.NewError(domain.CategoryInput, 2, "The ref of --pin-dependency "+name+" is empty.", "Use --pin-dependency <package>=<ref>.", nil)
		}
		next, change, err := pinDependencyRef(content, "pubspec.yaml ("+root.repoName+")", name, ref)
		if err != nil {
			return err
		}
		hub := pinnedHub{name: name, url: change.url, sub: change.sub, ref: ref}
		switch {
		case input.Offline:
			result.Warnings = append(result.Warnings, "Offline: the ref '"+ref+"' of "+name+" was not checked on origin (--offline), so a ref that does not exist there is accepted. Make sure it is pushed before merging.")
		case isFullSHA(ref):
			result.Warnings = append(result.Warnings, "The ref "+name+"="+ref+" is a commit sha: origin cannot be asked for it (git ls-remote), so it was not checked. Make sure that commit is pushed before merging.")
		case !canAsk:
			result.Warnings = append(result.Warnings, "This git adapter cannot ask origin: the ref '"+ref+"' of "+name+" was not checked.")
		default:
			kind, err := port.RemoteRefKindAt(change.url, ref)
			if err != nil && input.DryRun {
				// A plan still shows the diff: the ref is reported unchecked.
				result.Warnings = append(result.Warnings, "Could not check ref '"+ref+"' of "+name+" on origin: "+err.Error()+". The apply checks it again and stops if origin cannot be asked.")
				break
			}
			if err != nil {
				return originLookupError("ref '"+ref+"' of "+name, name, err,
					"Nothing was changed. Fix the network or the credentials and run again, or pass --offline to pin without checking origin.")
			}
			if kind == "" {
				return domain.NewError(domain.CategoryInput, 2,
					"Ref '"+ref+"' of dependency '"+name+"' does not exist on origin ("+domain.RedactURLCredentials(change.url)+"): it is neither a tag nor a branch there. Nothing was changed.",
					"Create and push it first (flutree never creates tags), pin a full commit sha, or pass --offline (MCP: offline=true) to pin without checking origin.", nil)
			}
			hub.checked = true
		}
		content = next
		hubs = append(hubs, hub)
		changes = append(changes, domain.UnlinkRemotePinnedDependency{Package: name, FromRef: change.from, ToRef: ref, Diff: change.diff, Checked: hub.checked})
		result.RemoteChecked = result.RemoteChecked || hub.checked
	}

	// Coverage is judged on the managed block as it is now.
	entries := blockEntries(string(raw), ws)
	covered := s.coverage(members, entries, hubs, input.Offline)
	result.PinnedDependencies, result.Covered = changes, covered
	var coveredNames []string
	for _, c := range covered {
		if c.Status == domain.CoverageCovered {
			coveredNames = append(coveredNames, c.Package)
		}
	}

	if input.DryRun {
		return nil
	}
	interactive := !input.NonInteractive && s.prompt != nil
	if interactive {
		var diffs []string
		for _, c := range changes {
			diffs = append(diffs, c.Diff)
		}
		ok, err := s.prompt.Confirm("Pin these dependencies in the root pubspec.yaml?\n"+strings.Join(diffs, "\n"), false, false)
		if err != nil {
			return err
		}
		if !ok {
			return domain.NewError(domain.CategoryPrecondition, 3, "Aborted: nothing was changed.", "", nil)
		}
	}
	drop := input.DropCovered && len(coveredNames) > 0
	if !drop && len(coveredNames) > 0 {
		if interactive {
			ok, err := s.prompt.Confirm("The pinned ref covers these managed overrides of the root: "+strings.Join(coveredNames, ", ")+". Remove them from the managed block?", false, false)
			if err != nil {
				return err
			}
			drop = ok
		} else {
			result.Warnings = append(result.Warnings, "The pinned ref covers the managed override(s) of "+strings.Join(coveredNames, ", ")+": run again with --drop-covered (MCP: drop_covered=true) to remove exactly those from the block.")
		}
	}
	if drop {
		if edits := managedBlockEdits(content, ws); len(edits) > 0 && !input.Force {
			return domain.NewError(domain.CategoryPrecondition, 3,
				"The managed block of workspace '"+ws+"' was edited by hand; nothing was changed.",
				describeBlockEdits(root.repoName, root.pubspec, edits)+"\nDropping entries rewrites the block and would lose these edits. Review them, or add --force (MCP: force=true).", nil)
		}
		dropSet := map[string]bool{}
		for _, name := range coveredNames {
			dropSet[name] = true
		}
		stripped, removal, err := stripManagedBlock(content, ws, nil)
		if err != nil {
			return fmt.Errorf("%s: %w", root.repoName, err)
		}
		takeOver := map[string]bool{}
		for _, name := range removal.Restored {
			takeOver[name] = true
		}
		var remaining []blockEntry
		for _, e := range blockEntries(content, ws) {
			if dropSet[e.Package] {
				result.Dropped = append(result.Dropped, e.Package)
				continue
			}
			remaining = append(remaining, e)
		}
		if content, err = applyManagedBlock(stripped, ws, root.base, remaining, takeOver); err != nil {
			return fmt.Errorf("%s: %w", root.repoName, err)
		}
		sort.Strings(result.Dropped)
	}
	if content != string(raw) {
		if err := writeKeepingMode(root.pubspec, content); err != nil {
			return fmt.Errorf("%s: %w", root.repoName, err)
		}
	}
	result.Files = append(result.Files, domain.UnlinkRemoteFile{Repo: root.repoName, Pubspec: root.pubspec, Status: "pinned_dependency"})
	return nil
}

// coverage says, for each managed override of the root, whether the pinned hubs
// make it redundant: the pubspec.yaml of a pinned hub, read at its pinned ref,
// must resolve the same package (same repository and folder) to a ref that
// contains the tip of the ticket branch. What cannot be proven is "unverified".
func (s *LinkRemoteService) coverage(members []linkMember, entries []blockEntry, hubs []pinnedHub, offline bool) []domain.UnlinkRemoteCovered {
	port, canAsk := s.git.(RemoteRepoPort)
	pubspecs := map[string]map[string]*yaml.Node{}
	pubspecErr := map[string]error{}
	out := []domain.UnlinkRemoteCovered{}
	rank := map[string]int{domain.CoverageCovered: 3, domain.CoverageUnverified: 2, domain.CoverageNotCovered: 1}
	for _, e := range entries {
		best := domain.UnlinkRemoteCovered{Package: e.Package, Status: domain.CoverageUnverified, Reason: "no dependency of the root was pinned"}
		first := true
		for _, h := range hubs {
			cur := domain.UnlinkRemoteCovered{Package: e.Package}
			switch {
			case offline || !canAsk:
				cur.Status, cur.Reason = domain.CoverageUnverified, "the pubspec.yaml of "+h.name+" at "+h.ref+" was not read ("+map[bool]string{true: "--offline", false: "no git adapter that can read it"}[offline]+")"
			default:
				key := h.name + "@" + h.ref
				deps, ok := pubspecs[key]
				if !ok && pubspecErr[key] == nil {
					data, err := port.ReadRemoteFile(h.url, h.ref, path.Join(h.sub, "pubspec.yaml"))
					if err != nil {
						pubspecErr[key] = err
					} else {
						deps = dependencyNodes(data)
						pubspecs[key] = deps
					}
				}
				if err := pubspecErr[key]; err != nil {
					cur.Status, cur.Reason = domain.CoverageUnverified, "could not read the pubspec.yaml of "+h.name+" at "+h.ref+": "+err.Error()
				} else {
					cur = s.entryCoverage(port, members, e, h, deps)
				}
			}
			if first || rank[cur.Status] > rank[best.Status] {
				best, first = cur, false
			}
		}
		best.Package = e.Package
		out = append(out, best)
	}
	return out
}

// entryCoverage judges one entry against the dependencies the hub declares at
// its pinned ref.
func (s *LinkRemoteService) entryCoverage(port RemoteRepoPort, members []linkMember, e blockEntry, h pinnedHub, deps map[string]*yaml.Node) domain.UnlinkRemoteCovered {
	res := domain.UnlinkRemoteCovered{Package: e.Package, Status: domain.CoverageUnverified}
	spec, ok := deps[e.Package]
	if !ok {
		res.Reason = h.name + " at " + h.ref + " does not declare " + e.Package + " directly (a transitive dependency cannot be proven)"
		return res
	}
	url, sub, isGit := gitSpec(spec)
	if !isGit {
		res.Reason = h.name + " at " + h.ref + " declares " + e.Package + " without a git source"
		return res
	}
	if normalizeRemote(url) != normalizeRemote(e.URL) || sub != strings.Trim(e.Path, "/") {
		res.Reason = h.name + " at " + h.ref + " takes " + e.Package + " from another repository or folder than the managed override"
		return res
	}
	ref := gitRef(spec)
	if ref == "" {
		res.Reason = h.name + " at " + h.ref + " declares " + e.Package + " without a ref (it follows the default branch)"
		return res
	}
	if ref == e.Ref {
		res.Status = domain.CoverageNotCovered
		res.Reason = h.name + " at " + h.ref + " points " + e.Package + " at the ticket branch '" + ref + "' itself, not at a merged or tagged ref"
		return res
	}
	repoPath := ""
	for _, m := range members[1:] {
		for _, node := range m.packageNodes(0) {
			if node.name == e.Package {
				repoPath = m.path
			}
		}
	}
	if repoPath == "" {
		res.Reason = "the repository of " + e.Package + " was not found in the workspace to compare histories"
		return res
	}
	relation, err := port.RemoteRefContains(url, ref, repoPath, e.Ref)
	if err != nil {
		res.Reason = "could not compare " + ref + " with the ticket branch of " + e.Package + ": " + err.Error()
		return res
	}
	switch relation {
	case domain.ContainmentContained:
		res.Status = domain.CoverageCovered
		res.Reason = h.name + " at " + h.ref + " pins " + e.Package + " to " + ref + ", which contains the ticket branch '" + e.Ref + "'"
	case domain.ContainmentOlder:
		res.Status = domain.CoverageNotCovered
		res.Reason = h.name + " at " + h.ref + " pins " + e.Package + " to " + ref + ", which is older than the ticket branch '" + e.Ref + "'"
	default:
		res.Reason = ref + " and the ticket branch '" + e.Ref + "' of " + e.Package + " have diverged (a squash or rebase merge cannot be proven)"
	}
	return res
}

// dependencyNodes returns the dependencies: section of a pubspec.yaml given as
// bytes, by package name.
func dependencyNodes(data []byte) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return out
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "dependencies" || top.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		body := top.Content[i+1]
		for j := 0; j+1 < len(body.Content); j += 2 {
			out[body.Content[j].Value] = body.Content[j+1]
		}
	}
	return out
}
