package domain

import (
	"sort"
	"strings"
)

// RefCaseCollision is a part of a new branch's ref path that an existing ref
// spells with other case: Prefix as the new branch spells it ("feature/ABC-1"),
// Existing as the existing refs spell it ("feature/abc-1"), Refs the existing
// refs that hold it.
type RefCaseCollision struct {
	Prefix   string   `json:"prefix"`
	Existing string   `json:"existing"`
	Refs     []string `json:"refs"`
}

// RefCaseCollisions compares every directory of branch's ref path (and the
// full name) case-insensitively with the existing branch names. existing are
// local branch names (feature/abc-1/old) and remote-tracking names
// (origin/feature/abc-1/old); the remote name is dropped from the latter for
// the comparison and kept in Refs. On a case-insensitive file system git
// stores a loose ref under the existing directory, so feature/ABC-1/new would
// land in feature/abc-1/ and HEAD would not resolve.
func RefCaseCollisions(branch string, local, remote []string) []RefCaseCollision {
	parts := strings.Split(branch, "/")
	byPrefix := map[string]*RefCaseCollision{}
	check := func(name, display string) {
		other := strings.Split(name, "/")
		for k := 1; k <= len(parts) && k <= len(other); k++ {
			// A directory of branch against a directory of name, or the full
			// name against the full name.
			if (k < len(parts)) != (k < len(other)) {
				break
			}
			mine, theirs := strings.Join(parts[:k], "/"), strings.Join(other[:k], "/")
			if !strings.EqualFold(mine, theirs) {
				break
			}
			if mine == theirs {
				continue
			}
			c := byPrefix[mine+"\x00"+theirs]
			if c == nil {
				c = &RefCaseCollision{Prefix: mine, Existing: theirs}
				byPrefix[mine+"\x00"+theirs] = c
			}
			c.Refs = append(c.Refs, display)
			break
		}
	}
	for _, name := range local {
		check(name, name)
	}
	for _, name := range remote {
		if _, rest, ok := strings.Cut(name, "/"); ok {
			check(rest, name)
		}
	}
	out := make([]RefCaseCollision, 0, len(byPrefix))
	for _, c := range byPrefix {
		sort.Strings(c.Refs)
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Prefix+out[i].Existing < out[j].Prefix+out[j].Existing })
	return out
}

// RespellBranch returns branch with every colliding prefix spelled like the
// existing refs.
func RespellBranch(branch string, collisions []RefCaseCollision) string {
	for _, c := range collisions {
		if strings.HasPrefix(branch, c.Prefix) {
			branch = c.Existing + branch[len(c.Prefix):]
		}
	}
	return branch
}
