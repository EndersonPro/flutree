package domain

import (
	"reflect"
	"testing"
)

func TestRefCaseCollisions(t *testing.T) {
	got, _ := RefCaseCollisions("feature/ABC-1/new",
		[]string{"feature/abc-1/old", "feature/abc-1/old-2", "feature/other", "main"})
	want := []RefCaseCollision{{Prefix: "feature/ABC-1", Existing: "feature/abc-1", Refs: []string{"feature/abc-1/old", "feature/abc-1/old-2"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if b := RespellBranch("feature/ABC-1/new", got); b != "feature/abc-1/new" {
		t.Fatalf("respelled %q", b)
	}
	// A first directory spelled differently, a full name spelled differently,
	// and no collision at all.
	if c, _ := RefCaseCollisions("Feature/x", []string{"feature/y"}); len(c) != 1 || c[0].Existing != "feature" {
		t.Fatalf("top directory: %+v", c)
	}
	if c, _ := RefCaseCollisions("feature/K1", []string{"feature/k1"}); len(c) != 1 || c[0].Existing != "feature/k1" {
		t.Fatalf("full name: %+v", c)
	}
	// A branch name equal to another's directory is a different git problem,
	// not a case collision.
	for _, local := range [][]string{{"feature/ABC-1/old"}, {"feature/abc"}, {"feature/abc-1"}} {
		if c, _ := RefCaseCollisions("feature/ABC-1/new", local); len(c) != 0 {
			t.Fatalf("%v: unexpected %+v", local, c)
		}
	}
}

func TestRefCaseCollisionsPreferTheExactLocalDirectory(t *testing.T) {
	local := []string{"Feature/other/old", "feature/abc-1/old", "Feature/ABC-1/different"}
	got, _ := RefCaseCollisions("feature/ABC-1/new", local)
	want := []RefCaseCollision{{Prefix: "feature/ABC-1", Existing: "feature/abc-1", Refs: []string{"feature/abc-1/old"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want only the collision under the exact parent: %+v", got, want)
	}
	if got, _ := RefCaseCollisions("feature/NEW-1/z", local); len(got) != 0 {
		t.Fatalf("unexpected collision for the exact top-level directory: %+v", got)
	}
}
