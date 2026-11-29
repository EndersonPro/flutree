package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
	"gopkg.in/yaml.v3"
)

// This file edits a pubspec.yaml as text, never by re-serializing it, so every
// comment, blank line, key order and entry outside flutree's managed block stays
// byte-identical. The managed block is a contiguous run of whole lines:
//
//	# flutree:managed-begin <workspace>
//	# Temporary: remove before merging into <base>
//	[# flutree:was-at <line> [noeol]]        (one per manual entry link-remote took over,
//	[# flutree:was <line of that entry>]      followed by the lines of the entry)
//	[dependency_overrides:]                  (only when the block created the section)
//	  <package>:
//	    git:
//	      url: <origin URL>
//	      ref: <branch>
//	      path: <subfolder>                  (only when not at the repo root)
//	# flutree:sum <hash> <hash> ...          (a fingerprint of every line above, see blockSumLines)
//	# flutree:managed-end
//
// Removing exactly those lines gives the original file back. When the block was
// appended to a file with no final newline, the end marker has no newline either,
// and removing the block also removes the newline the block added.

// wasGroup is a manual entry that link-remote took over: its lines are kept in
// the managed block as "# flutree:was" comments so unlink gives them back. at is
// the 0-based line the entry had in the file before link-remote (the entry is
// put back exactly there); positioned is false for the older format, where the
// lines come back at the block's own position. noEOL says the entry was the last
// line of a file without a final newline.
type wasGroup struct {
	at         int
	positioned bool
	noEOL      bool
	raws       []string
}

// wasAtPrefix starts a positioned group inside a block.
const wasAtPrefix = "# flutree:was-at "

// blockEntry is one git override the managed block carries.
type blockEntry struct {
	Package string
	URL     string
	Ref     string
	Path    string
}

// splitLines splits content into lines that keep their own terminator.
func splitLines(content string) []string {
	var lines []string
	for len(content) > 0 {
		i := strings.IndexByte(content, '\n')
		if i < 0 {
			lines = append(lines, content)
			break
		}
		lines = append(lines, content[:i+1])
		content = content[i+1:]
	}
	return lines
}

func lineBody(line string) string { return strings.TrimRight(line, "\r\n") }

func lineEOL(line string) string { return line[len(lineBody(line)):] }

func detectEOL(content string) string {
	if strings.Contains(content, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func leadingSpaces(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// managedBlock locates one managed block in a file (0-based, inclusive lines).
type managedBlock struct {
	workspace  string
	begin, end int
}

// findManagedBlocks scans the lines for managed blocks.
func findManagedBlocks(lines []string) ([]managedBlock, error) {
	var blocks []managedBlock
	open := -1
	workspace := ""
	for i, line := range lines {
		text := strings.TrimSpace(lineBody(line))
		switch {
		case text == domain.ManagedBlockBegin || strings.HasPrefix(text, domain.ManagedBlockBegin+" "):
			if open >= 0 {
				return nil, brokenBlockError(open + 1)
			}
			open = i
			workspace = strings.TrimSpace(strings.TrimPrefix(text, domain.ManagedBlockBegin))
		case text == domain.ManagedBlockEnd:
			if open < 0 {
				return nil, brokenBlockError(i + 1)
			}
			blocks = append(blocks, managedBlock{workspace: workspace, begin: open, end: i})
			open = -1
		}
	}
	if open >= 0 {
		return nil, brokenBlockError(open + 1)
	}
	return blocks, nil
}

func brokenBlockError(line int) error {
	return domain.NewError(domain.CategoryPrecondition, 3,
		fmt.Sprintf("The flutree managed block near line %d is not closed or is nested.", line),
		"Fix the "+domain.ManagedBlockBegin+" / "+domain.ManagedBlockEnd+" markers by hand and try again.", nil)
}

// findLinkedWorkspaces reports the workspace of every managed block in content
// with the 1-based line of its begin marker. It never parses YAML, so it also
// works on files that are not valid pubspecs.
func findLinkedWorkspaces(content string) []domain.LinkedFile {
	var found []domain.LinkedFile
	for i, line := range splitLines(content) {
		text := strings.TrimSpace(lineBody(line))
		if text == domain.ManagedBlockBegin || strings.HasPrefix(text, domain.ManagedBlockBegin+" ") {
			found = append(found, domain.LinkedFile{
				Workspace: strings.TrimSpace(strings.TrimPrefix(text, domain.ManagedBlockBegin)),
				Line:      i + 1,
			})
		}
	}
	return found
}

// overrideLoc is one dependency_overrides entry with its lines (0-based,
// inclusive) and the column of its key.
type overrideLoc struct {
	name        string
	first, last int
	keyCol      int
	node        *yaml.Node
}

// overridesLayout describes where dependency_overrides sits in a pubspec.
type overridesLayout struct {
	// keyLine is the line of "dependency_overrides:" or -1 when absent.
	keyLine int
	// empty is true when the key has no entries (a null value).
	empty   bool
	entries []overrideLoc
}

// layoutOverrides parses content just enough to find the dependency_overrides
// section and the line range of each of its entries.
func layoutOverrides(content string, lines []string) (overridesLayout, error) {
	layout := overridesLayout{keyLine: -1}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return layout, domain.NewError(domain.CategoryPrecondition, 3,
			"pubspec.yaml could not be parsed.", err.Error(), err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return layout, nil
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		key, body := top.Content[i], top.Content[i+1]
		if key.Value != "dependency_overrides" {
			continue
		}
		layout.keyLine = key.Line - 1
		sectionEnd := len(lines) - 1
		if i+2 < len(top.Content) {
			sectionEnd = top.Content[i+2].Line - 2
			// A head comment of the next key belongs to it, not to this section.
			for sectionEnd > layout.keyLine && isBlankOrComment(lines[sectionEnd]) {
				sectionEnd--
			}
		}
		switch {
		case body.Kind == yaml.ScalarNode && body.Tag == "!!null" && body.Value == "" && body.Line-1 >= layout.keyLine:
			layout.empty = true
		case body.Kind == yaml.MappingNode && body.Style&yaml.FlowStyle == 0:
			for j := 0; j+1 < len(body.Content); j += 2 {
				layout.entries = append(layout.entries, overrideLoc{
					name: body.Content[j].Value, first: body.Content[j].Line - 1,
					keyCol: body.Content[j].Column - 1, node: body.Content[j+1],
				})
			}
			for j := range layout.entries {
				end := sectionEnd
				if j+1 < len(layout.entries) {
					end = layout.entries[j+1].first - 1
				}
				for end > layout.entries[j].first && isBlankOrComment(lines[end]) {
					end--
				}
				layout.entries[j].last = end
			}
		default:
			return layout, domain.NewError(domain.CategoryPrecondition, 3,
				"dependency_overrides in pubspec.yaml is not a plain block mapping.",
				"flutree edits it as text and supports only the block style (one 'package:' per line). Convert it by hand, or use --on-conflict keep after moving entries out of the flow style.", nil)
		}
		return layout, nil
	}
	return layout, nil
}

func isBlankOrComment(line string) bool {
	text := strings.TrimSpace(lineBody(line))
	return text == "" || strings.HasPrefix(text, "#")
}

// yamlScalar renders s as a YAML scalar, quoted only when it has to be.
func yamlScalar(s string) string {
	out, err := yaml.Marshal(s)
	if err != nil {
		return s
	}
	return strings.TrimRight(string(out), "\n")
}

// entryLines renders one entry as block YAML with the key at indent.
func entryLines(e blockEntry, indent int, eol string) []string {
	pad := strings.Repeat(" ", indent)
	lines := []string{
		pad + e.Package + ":",
		pad + "  git:",
		pad + "    url: " + yamlScalar(e.URL),
		pad + "    ref: " + yamlScalar(e.Ref),
	}
	if e.Path != "" {
		lines = append(lines, pad+"    path: "+yamlScalar(e.Path))
	}
	for i := range lines {
		lines[i] += eol
	}
	return lines
}

// blockLines renders the whole managed block. indent is the column of the
// markers and entries; createSection adds the dependency_overrides key (and
// puts the markers at column 0 and the entries at 2).
func blockLines(workspace, base string, entries []blockEntry, was []wasGroup, indent int, createSection bool, eol string) []string {
	if createSection {
		indent = 0
	}
	pad := strings.Repeat(" ", indent)
	note := "Temporary: remove before merging into " + base
	if strings.TrimSpace(base) == "" {
		note = "Temporary: remove before merging into the base branch"
	}
	lines := []string{pad + domain.ManagedBlockBegin + " " + workspace + eol, pad + "# " + note + eol}
	for _, group := range was {
		if group.positioned {
			header := fmt.Sprintf("%s%s%d", pad, wasAtPrefix, group.at)
			if group.noEOL {
				header += " noeol"
			}
			lines = append(lines, header+eol)
		}
		for _, raw := range group.raws {
			lines = append(lines, pad+domain.ManagedBlockWas+raw+eol)
		}
	}
	entryIndent := indent
	if createSection {
		lines = append(lines, "dependency_overrides:"+eol)
		entryIndent = 2
	}
	for _, e := range entries {
		lines = append(lines, entryLines(e, entryIndent, eol)...)
	}
	lines = append(lines, blockSumLines(lines, indent, eol)...)
	return append(lines, pad+domain.ManagedBlockEnd+eol)
}

// sumsPerLine is how many line hashes one "# flutree:sum" line carries.
const sumsPerLine = 8

// lineHash is the short fingerprint of one block line, without its terminator.
func lineHash(line string) string {
	sum := sha256.Sum256([]byte(lineBody(line)))
	return hex.EncodeToString(sum[:4])
}

// blockSumLines fingerprints every line of a block (the begin marker included,
// the end marker and the sum lines themselves excluded), eight hashes per
// "# flutree:sum" comment line. unlink-remote recomputes them to tell a block
// flutree wrote from one somebody edited. A block written before this existed
// has no sum lines and is not checked.
func blockSumLines(lines []string, indent int, eol string) []string {
	pad := strings.Repeat(" ", indent)
	var out []string
	for i := 0; i < len(lines); i += sumsPerLine {
		end := i + sumsPerLine
		if end > len(lines) {
			end = len(lines)
		}
		var hashes []string
		for _, line := range lines[i:end] {
			hashes = append(hashes, lineHash(line))
		}
		out = append(out, pad+domain.ManagedBlockSum+" "+strings.Join(hashes, " ")+eol)
	}
	return out
}

// blockEdit is one file's difference between a managed block and what flutree
// wrote: Changed are lines present now that flutree did not write, Missing the
// number of lines flutree wrote that are gone. SumEdited is true when a
// "# flutree:sum" line itself is not what flutree writes (a malformed hash). A
// hash that cannot be read then matches any one line, and when the number of
// hashes no longer matches the number of lines nothing can be compared, so no
// line is listed.
type blockEdit struct {
	Line      int // 1-based line of the begin marker
	Changed   []string
	Missing   int
	SumEdited bool
}

// wellFormedHash reports whether token looks like a lineHash (8 hex digits).
func wellFormedHash(token string) bool {
	if len(token) != 8 {
		return false
	}
	for _, c := range token {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// managedBlockEdits compares every managed block of workspace in content with
// its sum lines. It returns nothing for a block without sum lines (written
// before they existed) and for a block that still holds exactly what flutree
// wrote. Only whole lines are compared, so line endings do not matter.
func managedBlockEdits(content, workspace string) []blockEdit {
	lines := splitLines(content)
	blocks, err := findManagedBlocks(lines)
	if err != nil {
		return nil
	}
	var edits []blockEdit
	for _, b := range blocks {
		if b.workspace != workspace {
			continue
		}
		var expected, actual []string
		hasSum, sumEdited := false, false
		for n := b.begin; n < b.end; n++ {
			text := strings.TrimSpace(lineBody(lines[n]))
			if strings.HasPrefix(text, domain.ManagedBlockSum) {
				hasSum = true
				tokens := strings.Fields(strings.TrimPrefix(text, domain.ManagedBlockSum))
				if len(tokens) == 0 || len(tokens) > sumsPerLine {
					sumEdited = true
				}
				for _, token := range tokens {
					if !wellFormedHash(token) {
						// An unreadable hash matches any one line, so the
						// lines around it are still compared.
						sumEdited, token = true, ""
					}
					expected = append(expected, token)
				}
				continue
			}
			actual = append(actual, lineBody(lines[n]))
		}
		if !hasSum {
			continue
		}
		hashes := make([]string, len(actual))
		for i, line := range actual {
			hashes[i] = lineHash(line)
		}
		var changed []int
		missing := 0
		if !sumEdited || len(expected) == len(hashes) {
			changed, missing = diffHashes(expected, hashes)
		}
		if len(changed) == 0 && missing == 0 && !sumEdited {
			continue
		}
		edit := blockEdit{Line: b.begin + 1, Missing: missing, SumEdited: sumEdited}
		for _, i := range changed {
			edit.Changed = append(edit.Changed, actual[i])
		}
		edits = append(edits, edit)
	}
	return edits
}

// diffHashes aligns the hashes flutree wrote (want) with the hashes of the
// lines found (got) by their longest common subsequence and returns the indexes
// of the found lines that are not in it, and how many written lines are gone.
// An empty want entry is a hash that could not be read: it matches any line.
func diffHashes(want, got []string) (changed []int, missing int) {
	n, m := len(want), len(got)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if want[i] == got[j] || want[i] == "" {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case want[i] == got[j] || want[i] == "":
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			missing++
			i++
		default:
			changed = append(changed, j)
			j++
		}
	}
	missing += n - i
	for ; j < m; j++ {
		changed = append(changed, j)
	}
	return changed, missing
}

// blockEntries returns the git overrides the managed blocks of workspace carry
// in content, in file order.
func blockEntries(content, workspace string) []blockEntry {
	lines := splitLines(content)
	blocks, err := findManagedBlocks(lines)
	if err != nil {
		return nil
	}
	layout, err := layoutOverrides(content, lines)
	if err != nil {
		return nil
	}
	var out []blockEntry
	for _, b := range blocks {
		if b.workspace != workspace {
			continue
		}
		for _, loc := range layout.entries {
			if loc.first > b.begin && loc.first < b.end {
				out = append(out, decodeBlockEntry(loc.name, loc.node))
			}
		}
	}
	return out
}

// manualConflicts returns the packages of entries that content already
// overrides outside any managed block, with the text of the manual entry.
func manualConflicts(content string, entries []blockEntry) (map[string]string, error) {
	lines := splitLines(content)
	layout, err := layoutOverrides(content, lines)
	if err != nil {
		return nil, err
	}
	blocks, err := findManagedBlocks(lines)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, e := range entries {
		want[e.Package] = true
	}
	out := map[string]string{}
	for _, loc := range layout.entries {
		if !want[loc.name] || insideAnyBlock(blocks, loc.first) {
			continue
		}
		out[loc.name] = strings.TrimRight(strings.Join(trimLineEnds(lines[loc.first:loc.last+1]), "\n"), "\n")
	}
	return out, nil
}

func insideAnyBlock(blocks []managedBlock, line int) bool {
	for _, b := range blocks {
		if line >= b.begin && line <= b.end {
			return true
		}
	}
	return false
}

func trimLineEnds(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = lineBody(l)
	}
	return out
}

// applyManagedBlock inserts the managed block for workspace into content, which
// must not hold a block of its own (strip it first). takeOver names packages
// whose manual entry is replaced: its lines move into the block as
// "# flutree:was" lines so unlink can give them back.
func applyManagedBlock(content, workspace, base string, entries []blockEntry, takeOver map[string]bool) (string, error) {
	if len(entries) == 0 {
		return content, nil
	}
	lines := splitLines(content)
	eol := detectEOL(content)
	layout, err := layoutOverrides(content, lines)
	if err != nil {
		return "", err
	}

	// A taken-over entry leaves its place and moves into the one managed block as
	// "# flutree:was" lines, tagged with the line it had so unlink gives it back
	// exactly there, with its comments and neighbours untouched. Last to first
	// keeps the line numbers of earlier entries valid.
	var groups []wasGroup
	for i := len(layout.entries) - 1; i >= 0; i-- {
		loc := layout.entries[i]
		if !takeOver[loc.name] {
			continue
		}
		group := wasGroup{at: loc.first, positioned: true, noEOL: lineEOL(lines[loc.last]) == ""}
		for _, line := range lines[loc.first : loc.last+1] {
			group.raws = append(group.raws, lineBody(line))
		}
		groups = append([]wasGroup{group}, groups...)
		lines = append(append([]string{}, lines[:loc.first]...), lines[loc.last+1:]...)
	}

	if layout.keyLine < 0 {
		return appendBlock(lines, workspace, base, entries, nil, eol), nil
	}
	indent := 2
	if len(layout.entries) > 0 {
		indent = layout.entries[0].keyCol
	}
	block := blockLines(workspace, base, entries, groups, indent, false, eol)
	at := layout.keyLine + 1
	if lineEOL(lines[layout.keyLine]) == "" {
		// The key is the last line and has no newline: the block supplies one.
		lines[layout.keyLine] += eol
		block[len(block)-1] = strings.TrimRight(block[len(block)-1], "\r\n")
	}
	out := append([]string{}, lines[:at]...)
	out = append(out, block...)
	out = append(out, lines[at:]...)
	return strings.Join(out, ""), nil
}

// appendBlock adds a block that creates dependency_overrides at the end of the
// file. A file with no final newline gets one, and the end marker then has none.
func appendBlock(lines []string, workspace, base string, entries []blockEntry, was []wasGroup, eol string) string {
	block := blockLines(workspace, base, entries, was, 0, true, eol)
	prefix := strings.Join(lines, "")
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		prefix += eol
		block[len(block)-1] = strings.TrimRight(block[len(block)-1], "\r\n")
	}
	return prefix + strings.Join(block, "")
}

// blockRemoval is what stripManagedBlock found and did.
type blockRemoval struct {
	// Removed is true when a block of the workspace was removed.
	Removed bool
	// Entries are the git overrides the block carried, by package.
	Entries map[string]blockEntry
	// Restored lists manual entries given back; Pinned the packages pinned.
	Restored []string
	Pinned   []string
	// Foreign names workspaces of other blocks that were left alone.
	Foreign []string
}

// stripManagedBlock removes the managed block of workspace, giving back the
// manual entries link-remote took over, and replaces the entries named in pin
// with a pinned git override outside the block (url and path kept, ref
// replaced). Without pins the result is byte-identical to the file before the
// block was added.
func stripManagedBlock(content, workspace string, pin map[string]string) (string, blockRemoval, error) {
	res := blockRemoval{Entries: map[string]blockEntry{}}
	lines := splitLines(content)
	blocks, err := findManagedBlocks(lines)
	if err != nil {
		return "", res, err
	}
	layout, err := layoutOverrides(content, lines)
	if err != nil {
		return "", res, err
	}
	eol := detectEOL(content)

	var mine []managedBlock
	for _, b := range blocks {
		if b.workspace == workspace {
			mine = append(mine, b)
		} else {
			res.Foreign = append(res.Foreign, b.workspace)
		}
	}
	if len(mine) == 0 {
		return content, res, nil
	}

	// Work from the last block to the first so earlier line numbers stay valid.
	for i := len(mine) - 1; i >= 0; i-- {
		b := mine[i]
		createdSection := false
		var groups []*wasGroup
		indent := 2
		first := true
		for n := b.begin; n <= b.end; n++ {
			body := lineBody(lines[n])
			text := strings.TrimSpace(body)
			if text == "dependency_overrides:" {
				createdSection = true
			}
			if strings.HasPrefix(text, wasAtPrefix) {
				fields := strings.Fields(strings.TrimPrefix(text, wasAtPrefix))
				group := &wasGroup{positioned: true}
				if len(fields) > 0 {
					group.at, _ = strconv.Atoi(fields[0])
				}
				group.noEOL = len(fields) > 1 && fields[1] == "noeol"
				groups = append(groups, group)
			} else if idx := strings.Index(body, domain.ManagedBlockWas); idx >= 0 {
				if len(groups) == 0 {
					groups = append(groups, &wasGroup{})
				}
				last := groups[len(groups)-1]
				last.raws = append(last.raws, body[idx+len(domain.ManagedBlockWas):])
			}
		}
		for _, loc := range layout.entries {
			if loc.first < b.begin || loc.first > b.end {
				continue
			}
			if first {
				indent, first = loc.keyCol, false
			}
			res.Entries[loc.name] = decodeBlockEntry(loc.name, loc.node)
		}

		// A group without a position (older blocks) comes back where the block
		// was; a positioned one goes back to the line it had before link-remote.
		var replacement []string
		var positioned []wasGroup
		for _, group := range groups {
			restored, restoredNames := filterWasLines(group.raws, pin)
			res.Restored = append(res.Restored, restoredNames...)
			if !group.positioned {
				for _, raw := range restored {
					replacement = append(replacement, raw+eol)
				}
				continue
			}
			if len(restored) > 0 {
				positioned = append(positioned, wasGroup{at: group.at, noEOL: group.noEOL, raws: restored})
			}
		}

		var pinLines []string
		for _, name := range sortedPinNames(pin) {
			entry, ok := res.Entries[name]
			if !ok || !entryInRange(layout, name, b) {
				continue
			}
			entry.Ref = pin[name]
			pinLines = append(pinLines, entryLines(entry, indent, eol)...)
			res.Pinned = append(res.Pinned, name)
		}
		if createdSection && len(pinLines) > 0 {
			replacement = append(replacement, "dependency_overrides:"+eol)
		}
		replacement = append(replacement, pinLines...)

		endLine := lines[b.end]
		next := append([]string{}, lines[:b.begin]...)
		switch {
		case len(replacement) == 0 && lineEOL(endLine) == "" && len(next) > 0:
			// The block added the newline of the previous line: take it back.
			next[len(next)-1] = strings.TrimRight(next[len(next)-1], "\r\n")
		case len(replacement) > 0 && lineEOL(endLine) == "":
			// The block was the last line, without a newline: so was what it held.
			replacement[len(replacement)-1] = strings.TrimRight(replacement[len(replacement)-1], "\r\n")
		}
		next = append(next, replacement...)
		next = append(next, lines[b.end+1:]...)
		sort.SliceStable(positioned, func(a, b int) bool { return positioned[a].at < positioned[b].at })
		for _, group := range positioned {
			var back []string
			for _, raw := range group.raws {
				back = append(back, raw+eol)
			}
			if group.noEOL {
				back[len(back)-1] = strings.TrimRight(back[len(back)-1], "\r\n")
			}
			at := group.at
			if at > len(next) {
				at = len(next)
			}
			next = append(next[:at:at], append(back, next[at:]...)...)
		}
		lines = next
		res.Removed = true
	}
	return strings.Join(lines, ""), res, nil
}

func entryInRange(layout overridesLayout, name string, b managedBlock) bool {
	for _, loc := range layout.entries {
		if loc.name == name && loc.first >= b.begin && loc.first <= b.end {
			return true
		}
	}
	return false
}

// filterWasLines drops, from the taken-over lines, the entries that are being
// pinned (their manual spec is replaced) and names the ones that stay.
func filterWasLines(was []string, pin map[string]string) ([]string, []string) {
	if len(was) == 0 {
		return nil, nil
	}
	base := -1
	for _, raw := range was {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if n := leadingSpaces(raw); base < 0 || n < base {
			base = n
		}
	}
	var out, names []string
	skipping := false
	for _, raw := range was {
		if strings.TrimSpace(raw) != "" && leadingSpaces(raw) <= base && !strings.HasPrefix(strings.TrimSpace(raw), "#") {
			name := strings.TrimSpace(strings.SplitN(strings.TrimSpace(raw), ":", 2)[0])
			_, skipping = pin[name]
			if !skipping {
				names = append(names, name)
			}
		}
		if !skipping {
			out = append(out, raw)
		}
	}
	return out, names
}

// decodeBlockEntry reads the git spec of an override into a blockEntry.
func decodeBlockEntry(name string, node *yaml.Node) blockEntry {
	entry := blockEntry{Package: name}
	var spec struct {
		Git struct {
			URL  string `yaml:"url"`
			Ref  string `yaml:"ref"`
			Path string `yaml:"path"`
		} `yaml:"git"`
	}
	if node != nil && node.Decode(&spec) == nil {
		entry.URL, entry.Ref, entry.Path = spec.Git.URL, spec.Git.Ref, spec.Git.Path
	}
	return entry
}

func sortedPinNames(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
