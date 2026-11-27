package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// sdkTarget is a freshly created worktree whose SDK must be prepared.
type sdkTarget struct {
	repo       string
	path       string
	sourceRoot string
	// owned lists the files flutree wrote into the worktree itself; the
	// post-create check never reports them.
	owned []string
}

// setupSDKs runs the preferred SDK manager in every target that declares a pin
// for it. Failures are reported per worktree and never undo the worktrees: the
// workspace stays usable and the user can rerun the manager by hand.
//
// The manager must not leave tracked files modified: a worktree that already
// pins the version skips the command, and a tracked file the manager rewrote
// is restored when only its formatting changed or it carries the same version.
func setupSDKs(port SDKPort, git GitPort, preferenceFn func() (domain.SDKManager, error), targets []sdkTarget) []domain.SDKSetupResult {
	if port == nil {
		return nil
	}
	preference := domain.SDKManagerAuto
	if preferenceFn != nil {
		p, err := preferenceFn()
		if err != nil {
			return []domain.SDKSetupResult{{Status: "failed", Message: "read sdk.manager: " + err.Error()}}
		}
		preference = p
	}
	if preference == domain.SDKManagerNone {
		return nil
	}
	results := []domain.SDKSetupResult{}
	for _, target := range targets {
		pins, err := port.Pins(target.path, target.sourceRoot)
		if err != nil {
			results = append(results, domain.SDKSetupResult{Repo: target.repo, Path: target.path, Status: "failed", Message: err.Error()})
			continue
		}
		manager, version := chooseSDK(preference, pins)
		if manager == "" {
			continue
		}
		result := domain.SDKSetupResult{Repo: target.repo, Path: target.path, Manager: string(manager), Version: version, Status: "configured"}
		if checker, ok := port.(SDKStatePort); ok && checker.AlreadyConfigured(target.path, manager, version) {
			result.Status = "skipped"
			result.Message = "already pinned"
			results = append(results, result)
			continue
		}
		guard := newTrackedGuard(git, target.path)
		if err := port.Use(target.path, manager, version); err != nil {
			result.Status = "failed"
			result.Message = err.Error()
		}
		result.RestoredFiles, result.Warnings = guard.restore(manager)
		results = append(results, result)
	}
	return results
}

// trackedGuard remembers which tracked files were already modified before the
// SDK manager ran, so only what the manager changed is ever touched.
type trackedGuard struct {
	git    WorktreeStatusPort
	path   string
	before map[string]bool
}

func newTrackedGuard(git GitPort, path string) *trackedGuard {
	port, ok := git.(WorktreeStatusPort)
	if !ok {
		return &trackedGuard{}
	}
	g := &trackedGuard{git: port, path: path, before: map[string]bool{}}
	entries, err := port.StatusEntries(path)
	if err != nil {
		// Without a baseline nothing can be told apart: touch nothing.
		g.git = nil
		return g
	}
	for _, e := range entries {
		g.before[e.Path] = true
	}
	return g
}

// restore puts back the tracked files the manager rewrote without changing the
// pinned version, and reports (never touches) the ones whose content really
// differs. Untracked files are left alone: the post-create check reports them.
func (g *trackedGuard) restore(manager domain.SDKManager) (restored, warnings []string) {
	if g.git == nil {
		return nil, nil
	}
	entries, err := g.git.StatusEntries(g.path)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		if e.Code == "??" || g.before[e.Path] {
			continue
		}
		// Only plain worktree edits are restored: `git checkout --` would
		// bring back the index, not HEAD, for anything staged.
		if e.Code != " M" {
			warnings = append(warnings, fmt.Sprintf("%s: %s by %s, kept", e.Path, describeStatus(e.Code), manager))
			continue
		}
		verdict, detail := g.classify(e.Path)
		switch verdict {
		case restorable:
			if err := g.git.RestoreFile(g.path, e.Path); err != nil {
				warnings = append(warnings, fmt.Sprintf("%s: could not restore: %v", e.Path, err))
				continue
			}
			restored = append(restored, e.Path)
		default:
			warnings = append(warnings, fmt.Sprintf("%s: changed by %s and kept (%s)", e.Path, manager, detail))
		}
	}
	return restored, warnings
}

func describeStatus(code string) string {
	switch strings.TrimSpace(code) {
	case "D":
		return "deleted"
	case "A":
		return "added"
	case "R":
		return "renamed"
	default:
		return "status " + strings.TrimSpace(code)
	}
}

type restoreVerdict int

const (
	restorable restoreVerdict = iota
	keepAndWarn
)

// pinKeys maps the SDK pin files to the JSON key that holds the version.
var pinKeys = map[string]string{
	".fvmrc":          "flutter",
	"fvm_config.json": "flutterSdkVersion",
	".puro.json":      "env",
}

// classify decides whether a modified tracked file can be put back: its content
// only differs in formatting, or it pins the same version as HEAD.
func (g *trackedGuard) classify(file string) (restoreVerdict, string) {
	head, found, err := g.git.HeadFile(g.path, file)
	if err != nil || !found {
		return keepAndWarn, "cannot read the committed version"
	}
	current, err := os.ReadFile(filepath.Join(g.path, filepath.FromSlash(file)))
	if err != nil {
		return keepAndWarn, "cannot read the file"
	}
	if bytes.Equal(bytes.TrimSpace([]byte(head)), bytes.TrimSpace(current)) {
		return restorable, "whitespace only"
	}
	var headDoc, curDoc map[string]any
	if json.Unmarshal([]byte(head), &headDoc) != nil || json.Unmarshal(current, &curDoc) != nil {
		return keepAndWarn, "content differs"
	}
	if reflect.DeepEqual(headDoc, curDoc) {
		return restorable, "formatting only"
	}
	key, isPin := pinKeys[filepath.Base(file)]
	if !isPin {
		return keepAndWarn, "content differs"
	}
	headVersion, _ := headDoc[key].(string)
	curVersion, _ := curDoc[key].(string)
	if strings.TrimSpace(headVersion) != "" && strings.TrimSpace(headVersion) == strings.TrimSpace(curVersion) {
		return restorable, "same version"
	}
	return keepAndWarn, fmt.Sprintf("version differs: %q committed, %q written", headVersion, curVersion)
}

// chooseSDK picks the manager for one repo. auto prefers fvm when pinned,
// then puro; a forced manager only runs when the repo pins a version for it.
func chooseSDK(preference domain.SDKManager, pins domain.SDKPins) (domain.SDKManager, string) {
	switch preference {
	case domain.SDKManagerFVM:
		if pins.FVMVersion != "" {
			return domain.SDKManagerFVM, pins.FVMVersion
		}
	case domain.SDKManagerPuro:
		if pins.PuroEnv != "" {
			return domain.SDKManagerPuro, pins.PuroEnv
		}
	case domain.SDKManagerAuto, "":
		if pins.FVMVersion != "" {
			return domain.SDKManagerFVM, pins.FVMVersion
		}
		if pins.PuroEnv != "" {
			return domain.SDKManagerPuro, pins.PuroEnv
		}
	}
	return "", ""
}
