package app

import (
	"strings"
	"testing"
)

func TestPinDependencyRefFlowStyleKeepsEverythingButTheRef(t *testing.T) {
	cases := map[string]struct{ before, want string }{
		"plain": {
			"name: app\ndependencies:\n  hub:\n    git: {url: \"https://example.com/hub.git\", ref: main, path: pkg}\n",
			"name: app\ndependencies:\n  hub:\n    git: {url: \"https://example.com/hub.git\", ref: v1, path: pkg}\n",
		},
		"last key and comment": {
			"dependencies:\n  hub:\n    git: {url: https://example.com/hub.git, path: pkg, ref: main}  # keep\n",
			"dependencies:\n  hub:\n    git: {url: https://example.com/hub.git, path: pkg, ref: v1}  # keep\n",
		},
		"quoted": {
			"dependencies:\n  hub: {git: {url: https://example.com/hub.git, ref: 'main', path: pkg}}\n",
			"dependencies:\n  hub: {git: {url: https://example.com/hub.git, ref: 'v1', path: pkg}}\n",
		},
		"block untouched": {
			"dependencies:\n  hub:\n    git:\n      url: https://example.com/hub.git\n      ref: main # c\n      path: pkg\n",
			"dependencies:\n  hub:\n    git:\n      url: https://example.com/hub.git\n      ref: v1 # c\n      path: pkg\n",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, change, err := pinDependencyRef(tc.before, "pubspec.yaml", "hub", "v1")
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			if change.from != "main" || change.to != "v1" {
				t.Errorf("change = %+v", change)
			}
		})
	}
}

func TestPinDependencyRefFlowStyleWithoutRefIsRefused(t *testing.T) {
	before := "dependencies:\n  hub:\n    git: {url: https://example.com/hub.git, path: pkg}\n"
	if _, _, err := pinDependencyRef(before, "pubspec.yaml", "hub", "v1"); err == nil || !strings.Contains(err.Error(), "inline") {
		t.Fatalf("err = %v, want a refusal for the inline mapping without ref", err)
	}
}

func TestVerifyPinnedYAMLRefusesAnEditThatBreaksTheFile(t *testing.T) {
	before := "dependencies:\n  hub:\n    git: {url: https://example.com/hub.git, ref: main, path: pkg}\n"
	broken := "dependencies:\n  hub:\n    git: {url: https://example.com/hub.git, ref: v1\n"
	lost := "dependencies:\n  hub:\n    git: {url: https://example.com/hub.git, ref: v1}\n"
	for name, after := range map[string]string{"unparsable": broken, "dropped key": lost} {
		if err := verifyPinnedYAML(before, after, "hub", "v1"); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
	good := strings.Replace(before, "ref: main", "ref: v1", 1)
	if err := verifyPinnedYAML(before, good, "hub", "v1"); err != nil {
		t.Errorf("good edit refused: %v", err)
	}
}
