package mcpinstall

import (
	"fmt"
	"strings"
)

// patchTOMLCommand returns data with only the string value of "command"
// inside the [mcp_servers.flutree] table replaced by absCmd. Comments, key
// order, spacing, quote style and line endings everywhere else are kept.
// Layouts it does not follow (inline table, dotted keys, multi-line strings)
// return errNoSurgicalEdit.
func patchTOMLCommand(data []byte, absCmd string) ([]byte, error) {
	text := string(data)
	inTable := false
	depth := 0
	for off := 0; off < len(text); {
		end := strings.IndexByte(text[off:], '\n')
		lineEnd := len(text)
		if end >= 0 {
			lineEnd = off + end
		}
		line := text[off:lineEnd]
		if strings.Contains(line, `"""`) || strings.Contains(line, `'''`) {
			return nil, errNoSurgicalEdit
		}
		trimmed := strings.TrimLeft(line, " \t")
		switch {
		case depth == 0 && strings.HasPrefix(trimmed, "["):
			path, ok := tomlTableHeader(trimmed)
			inTable = ok && len(path) == 2 && path[0] == "mcp_servers" && path[1] == entryName
		case depth == 0 && inTable && tomlKeyIs(trimmed, "command"):
			valueAt := off + (len(line) - len(trimmed)) + strings.IndexByte(trimmed, '=') + 1
			return replaceTOMLString(text, valueAt, absCmd)
		}
		depth += tomlBracketDelta(line)
		if depth < 0 {
			depth = 0
		}
		off = lineEnd + 1
	}
	return nil, errNoSurgicalEdit
}

// tomlKeyIs reports whether the line starts with `key =`.
func tomlKeyIs(trimmed, key string) bool {
	if !strings.HasPrefix(trimmed, key) {
		return false
	}
	rest := strings.TrimLeft(trimmed[len(key):], " \t")
	return strings.HasPrefix(rest, "=")
}

// tomlTableHeader parses a `[a.b."c"]` line into its key parts. Array tables
// (`[[...]]`) are not tables of interest.
func tomlTableHeader(trimmed string) ([]string, bool) {
	if strings.HasPrefix(trimmed, "[[") {
		return nil, false
	}
	var parts []string
	var cur strings.Builder
	quote := byte(0)
	i := 1
	started := false
	for ; i < len(trimmed); i++ {
		c := trimmed[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, started = c, true
		case c == '.':
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
			started = false
		case c == ']':
			if started || cur.Len() > 0 {
				parts = append(parts, strings.TrimSpace(cur.String()))
			}
			return parts, true
		default:
			cur.WriteByte(c)
		}
	}
	return nil, false
}

// tomlBracketDelta counts array/inline-table nesting opened by a line, ignoring
// strings and comments, so a multi-line array whose continuation lines start
// with `[` is not taken for a table header.
func tomlBracketDelta(line string) int {
	delta := 0
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			return delta
		case c == '[' || c == '{':
			delta++
		case c == ']' || c == '}':
			delta--
		}
	}
	return delta
}

// replaceTOMLString swaps the string literal that starts after valueAt (past
// the `=`), keeping its quote style when absCmd allows it.
func replaceTOMLString(text string, valueAt int, absCmd string) ([]byte, error) {
	i := valueAt
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if i >= len(text) || (text[i] != '"' && text[i] != '\'') {
		return nil, errNoSurgicalEdit
	}
	q := text[i]
	j := i + 1
	for j < len(text) && text[j] != '\n' {
		if q == '"' && text[j] == '\\' {
			j += 2
			continue
		}
		if text[j] == q {
			break
		}
		j++
	}
	if j >= len(text) || text[j] != q {
		return nil, errNoSurgicalEdit
	}
	token := tomlBasicString(absCmd)
	if q == '\'' && !strings.ContainsAny(absCmd, "'\n\r") {
		token = "'" + absCmd + "'"
	}
	return []byte(text[:i] + token + text[j+1:]), nil
}

func tomlBasicString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
