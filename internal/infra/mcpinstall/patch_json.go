package mcpinstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// errNoSurgicalEdit means the file layout is not one the in-place editors
// understand; callers fall back to a rewrite only when that loses nothing.
var errNoSurgicalEdit = errors.New("entry layout cannot be edited in place")

// patchJSONCommand returns data with only the executable of the entry at
// entryPath (object keys from the root) replaced by absCmd: the string value
// of "command", or element 0 when "command" is an array. Every other byte
// (key order, indentation, line endings, comments, trailing commas) is kept.
func patchJSONCommand(data []byte, entryPath []string, absCmd string) ([]byte, error) {
	s := &jsonScanner{b: data}
	s.skipBOM()
	pos := s.skipSpace(s.i)
	for _, key := range entryPath {
		start, _, ok := s.member(pos, key)
		if !ok {
			return nil, errNoSurgicalEdit
		}
		pos = start
	}
	cmdStart, _, ok := s.member(pos, "command")
	if !ok || cmdStart >= len(data) {
		return nil, errNoSurgicalEdit
	}
	var from, to int
	switch data[cmdStart] {
	case '"':
		end, ok := s.stringEnd(cmdStart)
		if !ok {
			return nil, errNoSurgicalEdit
		}
		from, to = cmdStart, end
	case '[':
		first := s.skipSpace(cmdStart + 1)
		if first >= len(data) || data[first] != '"' {
			return nil, errNoSurgicalEdit
		}
		end, ok := s.stringEnd(first)
		if !ok {
			return nil, errNoSurgicalEdit
		}
		from, to = first, end
	default:
		return nil, errNoSurgicalEdit
	}
	tok, err := jsonString(absCmd)
	if err != nil {
		return nil, fmt.Errorf("encode command: %w", err)
	}
	out := make([]byte, 0, len(data)+len(tok))
	out = append(out, data[:from]...)
	out = append(out, tok...)
	out = append(out, data[to:]...)
	return out, nil
}

// jsonString encodes s as a JSON string without HTML escaping, so a path with
// &, < or > is written as is.
func jsonString(s string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// jsonScanner walks JSON or JSONC bytes by offset, never building a value.
type jsonScanner struct {
	b []byte
	i int
}

func (s *jsonScanner) skipBOM() {
	if bytes.HasPrefix(s.b, []byte{0xEF, 0xBB, 0xBF}) {
		s.i = 3
	}
}

// skipSpace returns the first offset >= i that is neither whitespace nor part
// of a // or /* */ comment.
func (s *jsonScanner) skipSpace(i int) int {
	for i < len(s.b) {
		switch c := s.b[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '/' && i+1 < len(s.b) && s.b[i+1] == '/':
			for i < len(s.b) && s.b[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s.b) && s.b[i+1] == '*':
			end := bytes.Index(s.b[i+2:], []byte("*/"))
			if end < 0 {
				return len(s.b)
			}
			i += end + 4
		default:
			return i
		}
	}
	return i
}

// stringEnd returns the offset just past the string starting at i.
func (s *jsonScanner) stringEnd(i int) (int, bool) {
	if i >= len(s.b) || s.b[i] != '"' {
		return 0, false
	}
	for j := i + 1; j < len(s.b); j++ {
		switch s.b[j] {
		case '\\':
			j++
		case '"':
			return j + 1, true
		}
	}
	return 0, false
}

// valueEnd returns the offset just past the value starting at i.
func (s *jsonScanner) valueEnd(i int) (int, bool) {
	if i >= len(s.b) {
		return 0, false
	}
	switch s.b[i] {
	case '"':
		return s.stringEnd(i)
	case '{', '[':
		depth := 0
		for j := i; j < len(s.b); {
			switch c := s.b[j]; {
			case c == '"':
				end, ok := s.stringEnd(j)
				if !ok {
					return 0, false
				}
				j = end
			case c == '/' && j+1 < len(s.b) && (s.b[j+1] == '/' || s.b[j+1] == '*'):
				j = s.skipSpace(j)
			case c == '{' || c == '[':
				depth++
				j++
			case c == '}' || c == ']':
				depth--
				j++
				if depth == 0 {
					return j, true
				}
			default:
				j++
			}
		}
		return 0, false
	default:
		j := i
		for j < len(s.b) && !bytes.ContainsRune([]byte(" \t\r\n,}]/"), rune(s.b[j])) {
			j++
		}
		return j, j > i
	}
}

// member finds key in the object starting at obj and returns the span of its
// value. With duplicate keys the last one wins, like encoding/json.
func (s *jsonScanner) member(obj int, key string) (start, end int, found bool) {
	if obj >= len(s.b) || s.b[obj] != '{' {
		return 0, 0, false
	}
	i := s.skipSpace(obj + 1)
	for i < len(s.b) && s.b[i] != '}' {
		kEnd, ok := s.stringEnd(i)
		if !ok {
			return 0, 0, false
		}
		var name string
		if json.Unmarshal(s.b[i:kEnd], &name) != nil {
			return 0, 0, false
		}
		i = s.skipSpace(kEnd)
		if i >= len(s.b) || s.b[i] != ':' {
			return 0, 0, false
		}
		vStart := s.skipSpace(i + 1)
		vEnd, ok := s.valueEnd(vStart)
		if !ok {
			return 0, 0, false
		}
		if name == key {
			start, end, found = vStart, vEnd, true
		}
		i = s.skipSpace(vEnd)
		if i < len(s.b) && s.b[i] == ',' {
			i = s.skipSpace(i + 1)
		}
	}
	return start, end, found
}
