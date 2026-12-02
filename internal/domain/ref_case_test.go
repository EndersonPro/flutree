package domain

import (
	"reflect"
	"testing"
)

func TestRefCaseCollisions(t *testing.T) {
	got := RefCaseCollisions("feature/ABC-1/new",
		[]string{"feature/abc-1/old", "feature/abc-1/old-2", "feature/other", "main"},
		[]string{"origin/feature/abc-1/remote", "origin/develop"})
	want := []RefCaseCollision{{Prefix: "feature/ABC-1", Existing: "feature/abc-1", Refs: []string{"feature/abc-1/old", "feature/abc-1/old-2", "origin/feature/abc-1/remote"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if b := RespellBranch("feature/ABC-1/new", got); b != "feature/abc-1/new" {
		t.Fatalf("respelled %q", b)
	}
	// A first directory spelled differently, a full name spelled differently,
	// and no collision at all.
	if c := RefCaseCollisions("Feature/x", []string{"feature/y"}, nil); len(c) != 1 || c[0].Existing != "feature" {
		t.Fatalf("top directory: %+v", c)
	}
	if c := RefCaseCollisions("feature/K1", []string{"feature/k1"}, nil); len(c) != 1 || c[0].Existing != "feature/k1" {
		t.Fatalf("full name: %+v", c)
	}
	// A branch name equal to another's directory is a different git problem,
	// not a case collision.
	for _, local := range [][]string{{"feature/ABC-1/old"}, {"feature/abc"}, {"feature/abc-1"}} {
		if c := RefCaseCollisions("feature/ABC-1/new", local, nil); len(c) != 0 {
			t.Fatalf("%v: unexpected %+v", local, c)
		}
	}
}
