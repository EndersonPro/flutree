package domain

import "strings"

// NormalizeBaseBranch returns the branch name of a recorded base. 2.5.1 could
// record remotes/origin/<base> when a local branch literally named
// origin/<base> made origin/HEAD ambiguous; a base is always a branch name.
func NormalizeBaseBranch(base string) string {
	base = strings.TrimSpace(base)
	for _, prefix := range []string{"refs/remotes/origin/", "remotes/origin/", "origin/", "refs/heads/"} {
		if s, ok := strings.CutPrefix(base, prefix); ok && s != "" {
			return s
		}
	}
	return base
}
