//go:build !windows

package integration_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// I3: every command that can ask or write accepts --non-interactive and --yes.
// Without --yes in non-interactive mode it prints its plan, changes nothing and
// exits 4 (category plan_only). Catalog: INV-04, CRT-01, MCP-01, PAR-01..PAR-10.

// niFixture is one command ready to run: where, with which environment, the
// arguments without the two flags, and a snapshot of everything it could change.
type niFixture struct {
	dir      string
	env      []string
	args     []string
	snapshot func() string
}

// niWorld hashes every file below the roots, git metadata excluded (git itself
// refreshes its index when a command only reads; flutree's own empty user
// config, bootstrapped on first read, is not a change either), so "nothing was changed" is
// a byte comparison.
func niWorld(t *testing.T, roots ...string) func() string {
	t.Helper()
	return func() string {
		var lines []string
		for _, root := range roots {
			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if d.Name() == ".git" {
						return filepath.SkipDir
					}
					return nil
				}
				if d.Name() == ".flutree_config.json" {
					// Every command bootstraps its own empty user config on first read.
					return nil
				}
				raw, _ := os.ReadFile(path)
				lines = append(lines, fmt.Sprintf("f %s %x", path, sha256.Sum256(raw)))
				return nil
			})
		}
		sort.Strings(lines)
		return strings.Join(lines, "\n")
	}
}

func niLinkFixture(t *testing.T, linked bool, args func(s *linkScenario) []string) niFixture {
	t.Helper()
	s := newAccLinkScenario(t)
	s.pushAll(t)
	if linked {
		s.link(t)
	}
	return niFixture{dir: s.root, env: s.env, args: args(s), snapshot: niWorld(t, s.home, s.scope)}
}

var niCommands = []struct {
	name  string
	setup func(t *testing.T) niFixture
}{
	{"create", func(t *testing.T) niFixture {
		home, scope := t.TempDir(), filepath.Join(t.TempDir(), "workspace")
		repo := filepath.Join(scope, "root-app")
		initRepo(t, repo)
		return niFixture{dir: repo, env: testEnv(home), snapshot: niWorld(t, home, scope),
			args: []string{"create", "feature-login", "--scope", scope, "--root-repo", "root-app", "--no-package"}}
	}},
	{"add-repo", func(t *testing.T) niFixture {
		ws := createWorkspace(t, "feature-add", nil, "")
		initRepoWithPackageName(t, filepath.Join(ws.scope, "extra-pkg"), "extra_pkg")
		return niFixture{dir: ws.rootRepo, env: testEnv(ws.home), snapshot: niWorld(t, ws.home, ws.scope),
			args: []string{"add-repo", ws.name, "--scope", ws.scope, "--repo", "extra-pkg", "--package-base", "extra-pkg=main", "--sync-policy", "never"}}
	}},
	{"remove-repo", func(t *testing.T) niFixture {
		ws := createWorkspace(t, "feature-rm", []string{"core-pkg"}, "")
		return niFixture{dir: ws.rootRepo, env: testEnv(ws.home), snapshot: niWorld(t, ws.home, ws.scope),
			args: []string{"remove-repo", ws.name, "--repo", "core-pkg"}}
	}},
	{"link-remote", func(t *testing.T) niFixture {
		return niLinkFixture(t, false, func(s *linkScenario) []string { return []string{"link-remote", s.name} })
	}},
	{"unlink-remote", func(t *testing.T) niFixture {
		return niLinkFixture(t, true, func(s *linkScenario) []string { return []string{"unlink-remote", s.name} })
	}},
	{"sync", func(t *testing.T) niFixture {
		return niLinkFixture(t, false, func(s *linkScenario) []string { return []string{"sync", s.name} })
	}},
	{"push", func(t *testing.T) niFixture {
		return niLinkFixture(t, false, func(s *linkScenario) []string { return []string{"push", s.name} })
	}},
	{"complete", func(t *testing.T) niFixture {
		ws := createWorkspace(t, "feature-done", []string{"core-pkg"}, "")
		return niFixture{dir: ws.rootRepo, env: testEnv(ws.home), snapshot: niWorld(t, ws.home, ws.scope),
			args: []string{"complete", ws.name}}
	}},
	{"prune", func(t *testing.T) niFixture {
		ws := createWorkspace(t, "feature-gone", []string{"core-pkg"}, "")
		if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
			t.Fatal(err)
		}
		return niFixture{dir: t.TempDir(), env: testEnv(ws.home), snapshot: niWorld(t, ws.home, ws.scope),
			args: []string{"prune"}}
	}},
	{"doctor --fix", func(t *testing.T) niFixture {
		ws := createWorkspace(t, "feature-doc", []string{"core-pkg"}, "")
		if err := os.RemoveAll(ws.pkgWTs["core-pkg"]); err != nil {
			t.Fatal(err)
		}
		return niFixture{dir: t.TempDir(), env: testEnv(ws.home), snapshot: niWorld(t, ws.home, ws.scope),
			args: []string{"doctor", "--fix"}}
	}},
}

// ACC INV-04 / PAR-01..PAR-10: both flags exist on every command, and
// --non-interactive without --yes is "plan only" (exit 4) in text and in JSON.
func TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes(t *testing.T) {
	for _, c := range niCommands {
		c := c
		t.Run(c.name, func(t *testing.T) {
			fx := c.setup(t)
			before := fx.snapshot()

			help := runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args[0]), "--help")...)
			help.requireCode(t, 0)
			for _, flag := range []string{"--non-interactive", "--yes"} {
				if !strings.Contains(help.stdout, flag) {
					t.Errorf("%s --help does not list %s", fx.args[0], flag)
				}
			}

			text := runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive")...)
			text.requireCode(t, 4)
			if strings.Contains(text.stderr, "unknown flag") {
				t.Fatalf("--non-interactive must be known:\n%s", text.stderr)
			}
			if !strings.Contains(text.stderr, "[plan_only]") {
				t.Errorf("stderr must name the plan_only category:\n%s", text.stderr)
			}
			if strings.TrimSpace(text.stdout) == "" {
				t.Errorf("the plan must be printed on stdout:\n%s", text.stderr)
			}
			if after := fx.snapshot(); after != before {
				t.Fatalf("plan only must change nothing:\nbefore:\n%s\nafter:\n%s", before, after)
			}

			js := runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--json")...)
			js.requireCode(t, 4)
			var plan map[string]any
			decodeJSONInto(t, js.stdout, &plan)
			if len(plan) == 0 {
				t.Errorf("--json must print the plan on stdout:\n%s", js.stdout)
			}
			var env struct {
				Error struct {
					Category string         `json:"category"`
					Code     int            `json:"code"`
					Details  map[string]any `json:"details"`
				} `json:"error"`
			}
			decodeJSONInto(t, js.stderr, &env)
			if env.Error.Category != "plan_only" || env.Error.Code != 4 {
				t.Errorf("envelope = %+v, want category plan_only, code 4", env.Error)
			}
			if env.Error.Details["plan"] == nil {
				t.Errorf("the envelope must carry the plan in details.plan:\n%s", js.stderr)
			}
			if after := fx.snapshot(); after != before {
				t.Fatal("plan only with --json must change nothing")
			}

			// --yes is accepted next to --non-interactive (the apply path below
			// is covered per command by the regression tests).
			if c.name == "create" || c.name == "complete" {
				return
			}
			dry := append(append([]string{}, fx.args...), "--non-interactive", "--yes", "--dry-run")
			switch c.name {
			case "unlink-remote", "doctor --fix", "add-repo":
				return // no --dry-run: their --yes path is exercised below
			}
			if res := runE2E(t, fx.dir, fx.env, dry...); strings.Contains(res.stderr, "unknown flag") {
				t.Errorf("--non-interactive --yes must be known:\n%s", res.stderr)
			}
		})
	}
}

// Plan only is not an error of input (2) nor a failure (1).
func TestACC_PAR_PlanOnlyExitCodeIsDocumentedAndDistinct(t *testing.T) {
	for _, doc := range []string{"README.md", filepath.Join("docs", "usage.md")} {
		raw, err := os.ReadFile(filepath.Join("..", doc))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "plan_only") || !strings.Contains(string(raw), "`4`") {
			t.Errorf("%s must document exit code 4 / plan_only", doc)
		}
	}
}

// CRT-01 / MCP-01: create --dry-run prints the same plan plan_create returns,
// exits 0 and writes nothing; --json prints exactly the plan_only document.
func TestACC_CRT01_CreateDryRunPrintsThePlanAndWritesNothing(t *testing.T) {
	fx := niCommands[0].setup(t)
	before := fx.snapshot()

	text := runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--dry-run")...)
	text.requireCode(t, 0)
	if !strings.Contains(text.stdout, "Create Dry Plan") {
		t.Errorf("--dry-run must print the plan:\n%s", text.stdout)
	}

	dry := runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--dry-run", "--json")...)
	dry.requireCode(t, 0)
	var dryDoc map[string]any
	decodeJSONInto(t, dry.stdout, &dryDoc)

	only := runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--json")...)
	only.requireCode(t, 4)
	var onlyDoc map[string]any
	decodeJSONInto(t, only.stdout, &onlyDoc)
	a, _ := json.Marshal(dryDoc)
	b, _ := json.Marshal(onlyDoc)
	if string(a) != string(b) {
		t.Errorf("--dry-run and --non-interactive must print the same plan:\n%s\n%s", a, b)
	}
	if dryDoc["name"] != "feature-login" {
		t.Errorf("plan name = %v", dryDoc["name"])
	}
	if after := fx.snapshot(); after != before {
		t.Fatal("create --dry-run must change nothing")
	}
}

// Regression: --yes with --non-interactive still executes.
func TestACC_PAR_YesStillAppliesThePlan(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		fx := niCommands[0].setup(t)
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
	})
	t.Run("remove-repo", func(t *testing.T) {
		fx := niCommands[2].setup(t)
		before := fx.snapshot()
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
		if fx.snapshot() == before {
			t.Fatal("remove-repo --yes must remove the repository")
		}
	})
	t.Run("unlink-remote", func(t *testing.T) {
		fx := niCommands[4].setup(t)
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
		out := runE2E(t, fx.dir, fx.env, "check-unlinked", "--help")
		out.requireCode(t, 0)
	})
	t.Run("link-remote", func(t *testing.T) {
		fx := niCommands[3].setup(t)
		before := fx.snapshot()
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
		if fx.snapshot() == before {
			t.Fatal("link-remote --yes must write the managed blocks")
		}
	})
	t.Run("add-repo", func(t *testing.T) {
		fx := niCommands[1].setup(t)
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
	})
	t.Run("complete", func(t *testing.T) {
		fx := niCommands[7].setup(t)
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
	})
	t.Run("prune", func(t *testing.T) {
		fx := niCommands[8].setup(t)
		before := fx.snapshot()
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
		if fx.snapshot() == before {
			t.Fatal("prune --yes must remove the candidate")
		}
	})
	t.Run("doctor --fix", func(t *testing.T) {
		fx := niCommands[9].setup(t)
		before := fx.snapshot()
		runE2E(t, fx.dir, fx.env, append(append([]string{}, fx.args...), "--non-interactive", "--yes")...).requireCode(t, 0)
		if fx.snapshot() == before {
			t.Fatal("doctor --fix --yes must apply the fixes")
		}
	})
}

// Regression: the old forms keep their meaning.
func TestACC_PAR_OldFormsKeepWorking(t *testing.T) {
	// A bare read-only command is untouched by the new flags.
	home := t.TempDir()
	runE2E(t, t.TempDir(), testEnv(home), "list", "--json").requireCode(t, 0)
	// push without --yes and without --non-interactive is still the dry plan (exit 0).
	fx := niCommands[6].setup(t)
	runE2E(t, fx.dir, fx.env, fx.args...).requireCode(t, 0)
	// prune without --yes and without --non-interactive is still a report (exit 0).
	pr := niCommands[8].setup(t)
	runE2E(t, pr.dir, pr.env, pr.args...).requireCode(t, 0)
	// complete without --yes and without a terminal still refuses with exit 2.
	cp := niCommands[7].setup(t)
	runE2E(t, cp.dir, cp.env, cp.args...).requireCode(t, 2)
}
