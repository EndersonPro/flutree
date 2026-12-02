package domain

import "testing"

func TestNormalizeBaseBranch(t *testing.T) {
	for in, want := range map[string]string{
		"develop":                     "develop",
		"remotes/origin/develop":      "develop",
		"origin/develop":              "develop",
		"refs/remotes/origin/develop": "develop",
		"refs/heads/release/1.0":      "release/1.0",
		"":                            "",
	} {
		if got := NormalizeBaseBranch(in); got != want {
			t.Errorf("NormalizeBaseBranch(%q) = %q, want %q", in, got, want)
		}
	}
}
