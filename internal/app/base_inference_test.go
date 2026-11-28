package app

import (
	"errors"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

// inferenceGit scripts the git answers base inference and merge detection use.
type inferenceGit struct {
	fakeGit
	existing    map[string]bool
	originHead  string
	closest     string
	merged      bool
	mergedErr   error
	squash      bool
	gone        bool
	prMerged    bool
	prKnown     bool
	squashCalls int
	prCalls     int
}

func (g *inferenceGit) BaseBranchExists(_, branch string) (bool, error) {
	return g.existing[branch], nil
}
func (g *inferenceGit) BranchMergedInto(string, string, string) (bool, string, error) {
	return g.merged, "origin/main", g.mergedErr
}
func (g *inferenceGit) OriginDefaultBranch(string) (string, bool) {
	return g.originHead, g.originHead != ""
}
func (g *inferenceGit) ClosestBase(string, string, []string) (string, bool) {
	return g.closest, g.closest != ""
}
func (g *inferenceGit) SquashMergedInto(string, string, string) (bool, error) {
	g.squashCalls++
	return g.squash, nil
}
func (g *inferenceGit) BranchGoneFromOrigin(string, string) bool { return g.gone }
func (g *inferenceGit) BranchPRMerged(string, string) (bool, bool) {
	g.prCalls++
	return g.prMerged, g.prKnown
}

func TestBaseResolverOrder(t *testing.T) {
	rec := domain.RegistryRecord{Name: "ws", Branch: "feature/ws", RepoRoot: "/repo"}
	git := &inferenceGit{existing: map[string]bool{"release": true, "trunk": true}, originHead: "trunk", closest: "main"}
	config := func(domain.RegistryRecord) string { return "release" }

	cases := []struct {
		name     string
		resolver baseResolver
		rec      domain.RegistryRecord
		want     baseInference
	}{
		{"forced wins over everything", baseResolver{git: git, forced: "develop", defaultBase: config}, withBase(rec, "main"),
			baseInference{Base: "develop", Source: BaseSourceFlag, Inferred: true}},
		{"recorded wins over inference", baseResolver{git: git, defaultBase: config}, withBase(rec, "main"),
			baseInference{Base: "main", Source: BaseSourceRecorded}},
		{"configured default base first", baseResolver{git: git, defaultBase: config}, rec,
			baseInference{Base: "release", Source: BaseSourceConfig, Inferred: true}},
		{"then origin/HEAD", baseResolver{git: git}, rec,
			baseInference{Base: "trunk", Source: BaseSourceOriginHead, Inferred: true}},
		{"a configured base that does not resolve is skipped", baseResolver{git: git, defaultBase: func(domain.RegistryRecord) string { return "ghost" }}, rec,
			baseInference{Base: "trunk", Source: BaseSourceOriginHead, Inferred: true}},
		{"then the closest of develop, main and master", baseResolver{git: &inferenceGit{closest: "develop"}}, rec,
			baseInference{Base: "develop", Source: BaseSourceClosest, Inferred: true}},
		{"nothing resolves: no base", baseResolver{git: &inferenceGit{}}, rec, baseInference{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.resolver.resolve(tc.rec); got != tc.want {
				t.Fatalf("resolve = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func withBase(rec domain.RegistryRecord, base string) domain.RegistryRecord {
	rec.BaseBranch = base
	return rec
}

func TestDetectMergeKeepsTheSafeSide(t *testing.T) {
	t.Run("an ancestor is merged without asking anyone else", func(t *testing.T) {
		g := &inferenceGit{merged: true}
		if v := detectMerge(g, "/repo", "b", "main"); !v.Merged || v.Method != MergeMethodAncestor || g.squashCalls != 0 {
			t.Fatalf("verdict = %+v squashCalls=%d", v, g.squashCalls)
		}
	})
	t.Run("an unknown merge state stays unmerged and is reported", func(t *testing.T) {
		g := &inferenceGit{mergedErr: domain.NewError(domain.CategoryGit, 1, "no reflog", "", domain.ErrMergeStateUnknown), squash: true}
		v := detectMerge(g, "/repo", "b", "main")
		if v.Merged || !errors.Is(v.Err, domain.ErrMergeStateUnknown) || g.squashCalls != 0 {
			t.Fatalf("verdict = %+v squashCalls=%d: unknown must never become merged", v, g.squashCalls)
		}
	})
	t.Run("a squash merge is merged", func(t *testing.T) {
		if v := detectMerge(&inferenceGit{squash: true}, "/repo", "b", "main"); !v.Merged || v.Method != MergeMethodSquash {
			t.Fatalf("verdict = %+v", v)
		}
	})
	t.Run("deleted on origin needs the forge to confirm", func(t *testing.T) {
		g := &inferenceGit{gone: true, prKnown: true, prMerged: true}
		if v := detectMerge(g, "/repo", "b", "main"); !v.Merged || v.Method != MergeMethodForgePR {
			t.Fatalf("verdict = %+v", v)
		}
		for _, g := range []*inferenceGit{
			{gone: true},                    // no forge answer: silent, unmerged
			{gone: true, prKnown: true},     // no merged pull request
			{prKnown: true, prMerged: true}, // still on origin: the forge is not even asked
		} {
			if v := detectMerge(g, "/repo", "b", "main"); v.Merged || v.Err != nil {
				t.Fatalf("verdict = %+v, want a silent unmerged", v)
			}
			if !g.gone && g.prCalls != 0 {
				t.Fatal("a branch still on origin must not call the forge CLI")
			}
		}
	})
	t.Run("a git adapter without the optional ports only knows ancestry", func(t *testing.T) {
		if v := detectMerge(&fakeGit{}, "/repo", "b", "main"); v.Merged || v.Err != nil {
			t.Fatalf("verdict = %+v", v)
		}
	})
}
