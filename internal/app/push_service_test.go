package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestClassifyPushFailureTypesTheCause(t *testing.T) {
	step := domain.PushStep{Repo: "pkg-a", Branch: "feature/x"}
	for _, tc := range []struct {
		output, kind, hintHas string
	}{
		{" ! [rejected]        feature/x -> feature/x (non-fast-forward)", domain.PushKindRejected, "flutree sync ws"},
		{"fatal: Authentication failed for 'https://u:tok@host/r.git'", domain.PushKindCredentials, "credentials"},
		{"fatal: unable to access 'https://host/r.git': Could not resolve host: host", domain.PushKindNetwork, "network"},
		{"remote: pre-receive hook declined", domain.PushKindGit, "git said"},
	} {
		f := classifyPushFailure(step, tc.output, errors.New("exit status 1"), "ws")
		if f.Kind != tc.kind || f.Hint == "" || !hasFold(f.Hint, tc.hintHas) {
			t.Errorf("%q: kind=%q hint=%q, want %s with %q", tc.output, f.Kind, f.Hint, tc.kind, tc.hintHas)
		}
		if hasFold(f.Output, "tok@") {
			t.Errorf("credentials must be redacted: %q", f.Output)
		}
	}
}

func hasFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func TestPushOrderFallsBackToPackagesBeforeTheRoot(t *testing.T) {
	s := &PushService{order: failingOrder{}}
	members := []pushMember{
		{rec: domain.RegistryRecord{Path: "/r"}, role: "root", repo: "root"},
		{rec: domain.RegistryRecord{Path: "/a"}, role: "package", repo: "a"},
		{rec: domain.RegistryRecord{Path: "/b"}, role: "package", repo: "b"},
	}
	ordered, source, warnings, err := s.orderMembers("ws", members)
	if err != nil {
		t.Fatal(err)
	}
	if source != "fallback" || len(warnings) != 1 {
		t.Fatalf("source=%q warnings=%v", source, warnings)
	}
	if ordered[0].repo != "a" || ordered[1].repo != "b" || ordered[2].repo != "root" {
		t.Errorf("packages first, root last: %+v", ordered)
	}
}

type failingOrder struct{}

func (failingOrder) WorkspacePushOrder(string) ([]domain.LinkRemotePushStep, []string, error) {
	return nil, nil, domain.NewError(domain.CategoryPrecondition, 3, domain.NoDetectionSourcePrefix+" pkg_a reaches: nothing.", "", nil)
}
