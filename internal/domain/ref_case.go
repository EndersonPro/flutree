package domain

import (
	"slices"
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

const refCaseSampleLimit = 5

// RefCaseCollisions compares ref path components under the same parent in
// refs/heads (loose or packed). An exact local spelling takes precedence over
// a case variant. It reports the first blocking component, with up to five
// example refs across its spellings and the count of refs left out.
func RefCaseCollisions(branch string, local []string) (collisions []RefCaseCollision, omitted int) {
	// Keep the samples and the suggested spelling deterministic without
	// modifying the caller's refs. Git normally returns them sorted already.
	if !slices.IsSorted(local) {
		local = slices.Clone(local)
		slices.Sort(local)
	}
	parts := strings.Split(branch, "/")
	type level struct {
		exact   bool
		count   int
		samples []RefCaseCollision
	}
	levels := make([]level, len(parts))
	for _, name := range local {
		rest := name
		for i, part := range parts {
			component, tail, directory := strings.Cut(rest, "/")
			if directory != (i < len(parts)-1) || !strings.EqualFold(part, component) {
				break
			}
			current := &levels[i]
			if part == component {
				current.exact = true
				rest = tail
				continue
			}
			// All earlier components matched exactly. Do not inspect children
			// of this differently spelled path as if they were under ours.
			current.count++
			if current.count <= refCaseSampleLimit {
				parentLen := len(name) - len(rest)
				existing := name[:parentLen+len(component)]
				last := len(current.samples) - 1
				if last < 0 || current.samples[last].Existing != existing {
					current.samples = append(current.samples, RefCaseCollision{
						Prefix: branch[:parentLen+len(part)], Existing: existing,
					})
					last++
				}
				current.samples[last].Refs = append(current.samples[last].Refs, name)
			}
			break
		}
	}
	for _, current := range levels {
		if !current.exact && current.count != 0 {
			return current.samples, max(0, current.count-refCaseSampleLimit)
		}
	}
	return nil, 0
}

// RespellBranch uses the first existing spelling for the colliding prefix.
func RespellBranch(branch string, collisions []RefCaseCollision) string {
	if len(collisions) > 0 {
		c := collisions[0]
		return c.Existing + strings.TrimPrefix(branch, c.Prefix)
	}
	return branch
}
