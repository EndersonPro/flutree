package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// VerifyRemotePort runs the pub commands of verify-remote under a context, so
// an interrupt stops them.
type VerifyRemotePort interface {
	// DetectTool tells flutter from dart by the pubspec in repoPath.
	DetectTool(repoPath string) (domain.PubTool, error)
	// RunPub runs `<tool> pub get` (analyze=false) or `<tool> analyze` in dir.
	RunPub(ctx context.Context, dir string, tool domain.PubTool, analyze bool) domain.VerifyCommandResult
}

const (
	verifyTailLines = 40
	verifyTailBytes = 4000
	verifyOverrides = "pubspec_overrides.yaml"
)

// VerifyRemoteService checks that a workspace resolves and compiles the way CI
// will see it: in a temporary copy of the root worktree, without the local
// pubspec_overrides.yaml. The workspace itself is never modified.
type VerifyRemoteService struct {
	registry RegistryPort
	pub      VerifyRemotePort
	git      GitPort
}

func NewVerifyRemoteService(registry RegistryPort, pub VerifyRemotePort, git GitPort) *VerifyRemoteService {
	return &VerifyRemoteService{registry: registry, pub: pub, git: git}
}

// Run verifies the workspace. Step failures are reported in the result (OK is
// false); the error is only for problems that stop it before any step: an
// unknown workspace, a missing root folder or no pubspec.
func (s *VerifyRemoteService) Run(ctx context.Context, input domain.VerifyRemoteInput) (domain.VerifyRemoteResult, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return domain.VerifyRemoteResult{}, domain.NewError(domain.CategoryInput, 2,
			"Missing workspace name.", "Usage: flutree verify-remote <workspace> [--analyze]", nil)
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.VerifyRemoteResult{}, err
	}
	rootRecord, packageRecords, err := resolveWorkspaceRecords(name, records)
	if err != nil {
		return domain.VerifyRemoteResult{}, err
	}
	if info, statErr := os.Stat(rootRecord.Path); statErr != nil || !info.IsDir() {
		return domain.VerifyRemoteResult{}, domain.NewError(domain.CategoryPrecondition, 3,
			"Root worktree folder of '"+rootRecord.Name+"' does not exist.", rootRecord.Path, statErr)
	}
	tool, err := s.pub.DetectTool(rootRecord.Path)
	if err != nil {
		return domain.VerifyRemoteResult{}, err
	}

	paths := []string{rootRecord.Path}
	for _, rec := range packageRecords {
		if info, statErr := os.Stat(rec.Path); statErr == nil && info.IsDir() {
			paths = append(paths, rec.Path)
		}
	}
	return s.verify(ctx, input, rootRecord, tool, paths), nil
}

func (s *VerifyRemoteService) verify(ctx context.Context, input domain.VerifyRemoteInput, root domain.RegistryRecord, tool domain.PubTool, worktrees []string) (result domain.VerifyRemoteResult) {
	result = domain.VerifyRemoteResult{
		Schema:    domain.VerifyRemoteSchema,
		Workspace: root.Name,
		Root:      root.Path,
		Tool:      tool,
		Analyze:   input.Analyze,
		Steps:     []domain.VerifyRemoteStep{},
	}
	before := s.snapshot(worktrees)

	tmp, err := os.MkdirTemp("", "flutree-verify-remote-")
	if err != nil {
		result.Steps = append(result.Steps, failedStep(domain.VerifyStepCopy, "Could not create a temporary directory: "+err.Error()))
		result.Worktree = s.compare(worktrees, before)
		return result
	}
	result.TempDir = tmp
	// The copy is always removed: on success, on error and on interrupt (the
	// context is cancelled by the signal and Run returns normally).
	defer func() {
		if rmErr := os.RemoveAll(tmp); rmErr != nil {
			result.Warnings = append(result.Warnings, "Could not remove the temporary directory "+tmp+": "+rmErr.Error())
		} else {
			result.TempDirRemoved = true
		}
		result.Worktree = s.compare(worktrees, before)
		if !result.Worktree.Unchanged {
			result.OK = false
		}
	}()

	if within(tmp, destinationRoot()) {
		result.Steps = append(result.Steps, failedStep(domain.VerifyStepCopy,
			"The temporary directory "+tmp+" is inside the worktrees root; set TMPDIR to a folder outside "+destinationRoot()+"."))
		return result
	}

	copyDir := filepath.Join(tmp, filepath.Base(root.Path))
	if err := s.copyTree(ctx, root.Path, copyDir); err != nil {
		step := failedStep(domain.VerifyStepCopy, "Could not copy the root worktree: "+err.Error())
		if ctx.Err() != nil {
			step.Kind = domain.VerifyKindInterrupted
		}
		result.Steps = append(result.Steps, step, skippedStep(domain.VerifyStepPubGet, "the copy failed"), s.analyzeSkipped(input, "the copy failed"))
		return result
	}
	result.Steps = append(result.Steps, domain.VerifyRemoteStep{
		Name:   domain.VerifyStepCopy,
		Status: domain.VerifyStatusPassed,
		Message: "Copied the root source tree without .git, .dart_tool, build and " + verifyOverrides +
			"; pubspec.lock is the committed one (or absent).",
	})
	result.Warnings = append(result.Warnings, pathDependencyWarnings(copyDir, tmp)...)

	pubGet := s.runStep(ctx, domain.VerifyStepPubGet, copyDir, tool, false)
	result.Steps = append(result.Steps, pubGet)
	if pubGet.Status != domain.VerifyStatusPassed {
		result.Steps = append(result.Steps, s.analyzeSkipped(input, "pub get failed"))
		return result
	}
	if !input.Analyze {
		result.Steps = append(result.Steps, s.analyzeSkipped(input, ""))
		result.OK = true
		return result
	}
	analyze := s.runStep(ctx, domain.VerifyStepAnalyze, copyDir, tool, true)
	result.Steps = append(result.Steps, analyze)
	result.OK = analyze.Status == domain.VerifyStatusPassed
	return result
}

func (s *VerifyRemoteService) analyzeSkipped(input domain.VerifyRemoteInput, reason string) domain.VerifyRemoteStep {
	if !input.Analyze {
		reason = "not requested (pass --analyze)"
	}
	return skippedStep(domain.VerifyStepAnalyze, reason)
}

func (s *VerifyRemoteService) runStep(ctx context.Context, name, dir string, tool domain.PubTool, analyze bool) domain.VerifyRemoteStep {
	res := s.pub.RunPub(ctx, dir, tool, analyze)
	code := res.ExitCode
	step := domain.VerifyRemoteStep{
		Name:     name,
		Command:  domain.RedactURLCredentials(res.Command),
		ExitCode: &code,
		Status:   domain.VerifyStatusPassed,
	}
	step.OutputTail, step.OutputTruncated = tailOutput(domain.RedactURLCredentials(res.Output))
	if res.Err == nil {
		return step
	}
	step.Status = domain.VerifyStatusFailed
	switch {
	case ctx.Err() != nil:
		step.Kind = domain.VerifyKindInterrupted
		step.Message = "Interrupted; the temporary copy was removed."
	default:
		step.Kind = classifyVerifyFailure(res.Output)
		step.Message = domain.RedactURLCredentials(verifyFailureMessage(step.Kind, res))
	}
	return step
}

func verifyFailureMessage(kind string, res domain.VerifyCommandResult) string {
	switch kind {
	case domain.VerifyKindCredentials:
		return "Authentication failed while fetching a dependency from git: check your credentials (SSH key or token) for the remote named in the output. Terminal prompts are disabled."
	case domain.VerifyKindNetwork:
		return "A dependency could not be fetched: check the network connection and the remote named in the output."
	}
	if res.Err != nil && res.ExitCode < 0 {
		return res.Err.Error()
	}
	return fmt.Sprintf("The command exited with code %d.", res.ExitCode)
}

// classifyVerifyFailure recognizes network and credential failures in the output
// of pub or git so the report can say so instead of only echoing the output.
func classifyVerifyFailure(output string) string {
	text := strings.ToLower(output)
	for _, marker := range []string{
		"authentication failed", "permission denied (publickey)", "could not read username",
		"could not read password", "terminal prompts disabled", "terminal prompt disabled",
		"repository not found", "invalid username or password", "access denied", "host key verification failed",
		"http 401", "http 403", "status code 401", "status code 403",
		"returned error: 401", "returned error: 403",
	} {
		if strings.Contains(text, marker) {
			return domain.VerifyKindCredentials
		}
	}
	for _, marker := range []string{
		"could not resolve host", "could not resolve hostname", "name or service not known",
		"network is unreachable", "connection timed out", "connection refused", "failed host lookup",
		"unable to access", "temporary failure in name resolution", "socketexception", "operation timed out",
		"could not connect",
	} {
		if strings.Contains(text, marker) {
			return domain.VerifyKindNetwork
		}
	}
	return ""
}

func failedStep(name, message string) domain.VerifyRemoteStep {
	return domain.VerifyRemoteStep{Name: name, Status: domain.VerifyStatusFailed, Message: message}
}

func skippedStep(name, reason string) domain.VerifyRemoteStep {
	return domain.VerifyRemoteStep{Name: name, Status: domain.VerifyStatusSkipped, Message: "Skipped: " + reason + "."}
}

// tailOutput keeps the last lines and bytes of a command output.
func tailOutput(output string) (string, bool) {
	text := strings.TrimRight(output, "\r\n ")
	truncated := false
	lines := strings.Split(text, "\n")
	if len(lines) > verifyTailLines {
		lines = lines[len(lines)-verifyTailLines:]
		truncated = true
	}
	text = strings.Join(lines, "\n")
	if len(text) > verifyTailBytes {
		text = text[len(text)-verifyTailBytes:]
		truncated = true
	}
	return text, truncated
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(canonicalPath(dir), canonicalPath(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// copyTree copies the source tree of src into dst for the verification: no
// .git, no .dart_tool, no pubspec_overrides.yaml and no pub `build` folder (a
// build directory next to a pubspec.yaml). A pubspec.lock is replaced by the
// committed one, or left out when HEAD has none, so the copy resolves like a
// fresh checkout.
func (s *VerifyRemoteService) copyTree(ctx context.Context, src, dst string) error {
	statusPort, _ := s.git.(WorktreeStatusPort)
	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		name := d.Name()
		if name == ".git" || name == ".dart_tool" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if name == "build" {
				if _, statErr := os.Stat(filepath.Join(filepath.Dir(path), "pubspec.yaml")); statErr == nil {
					return filepath.SkipDir
				}
			}
			return os.MkdirAll(target, 0o755)
		}
		if name == verifyOverrides {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if name == "pubspec.lock" {
			if statusPort == nil {
				return copyFile(path, target)
			}
			content, found, err := statusPort.HeadFile(src, filepath.ToSlash(rel))
			if err != nil || !found {
				return nil // not committed: a fresh checkout would not have it
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			return os.WriteFile(target, []byte(content), info.Mode().Perm())
		}
		return copyFile(path, target)
	}); err != nil {
		return err
	}
	return restoreMissingLockfiles(statusPort, src, dst)
}

// restoreMissingLockfiles writes into the copy every pubspec.lock committed at
// HEAD that the walk never saw because it is absent from the working tree: a
// fresh CI checkout has it. Only the copy is written; a lockfile whose folder
// is not part of the copy (build, .dart_tool) is left out.
func restoreMissingLockfiles(statusPort WorktreeStatusPort, src, dst string) error {
	if statusPort == nil {
		return nil
	}
	committed, err := statusPort.HeadFilesNamed(src, "pubspec.lock")
	if err != nil {
		return nil
	}
	for _, rel := range committed {
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if _, err := os.Lstat(target); err == nil {
			continue
		}
		if _, err := os.Lstat(filepath.Join(src, filepath.FromSlash(rel))); err == nil {
			continue // present locally: the walk already decided about it
		}
		if st, err := os.Stat(filepath.Dir(target)); err != nil || !st.IsDir() {
			continue
		}
		content, found, err := statusPort.HeadFile(src, rel)
		if err != nil || !found {
			continue
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// pathDependencyWarnings reports the path dependencies of the copy's pubspec
// that point outside the repository (or at an absolute location): in the copy
// they resolve against the temporary directory, not against the checkout. They
// are only reported, never rewritten.
func pathDependencyWarnings(copyDir, tmp string) []string {
	pubspec := filepath.Join(copyDir, "pubspec.yaml")
	warnings := []string{}
	for _, section := range []string{"dependencies", "dev_dependencies", "dependency_overrides"} {
		set, err := readPubspecSection(pubspec, section)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, dep := range names {
			dir, isPath := pathSpec(set[dep])
			if !isPath {
				continue
			}
			if filepath.IsAbs(dir) {
				warnings = append(warnings, fmt.Sprintf("Path dependency '%s' (%s, in %s) is an absolute path: it exists only on this machine and CI will not have it.", dep, dir, section))
				continue
			}
			rel, err := filepath.Rel(copyDir, filepath.Clean(filepath.Join(copyDir, dir)))
			if err == nil && isOutside(rel) {
				warnings = append(warnings, fmt.Sprintf("Path dependency '%s' (path: %s, in %s) points outside the repository: in the temporary copy (%s) it resolves against the copy's location, not your checkout, so it will probably fail to resolve. flutree does not rewrite it.", dep, dir, section, tmp))
			}
		}
	}
	return warnings
}

// verifySnapshot is the observable state of one worktree that verify-remote
// promises not to change.
type verifySnapshot struct {
	status    string
	overrides string
}

func (s *VerifyRemoteService) snapshot(worktrees []string) map[string]verifySnapshot {
	out := make(map[string]verifySnapshot, len(worktrees))
	for _, path := range worktrees {
		out[path] = verifySnapshot{status: s.statusFingerprint(path), overrides: overridesFingerprint(path)}
	}
	return out
}

func (s *VerifyRemoteService) statusFingerprint(path string) string {
	if port, ok := s.git.(WorktreeStatusPort); ok {
		entries, err := port.StatusEntries(path)
		if err != nil {
			return "unavailable: " + err.Error()
		}
		lines := make([]string, 0, len(entries))
		for _, e := range entries {
			lines = append(lines, e.Code+" "+e.Path)
		}
		sort.Strings(lines)
		return strings.Join(lines, "\n")
	}
	n, err := s.git.DirtyFileCount(path)
	if err != nil {
		return "unavailable: " + err.Error()
	}
	return fmt.Sprintf("%d entries", n)
}

func overridesFingerprint(worktree string) string {
	b, err := os.ReadFile(filepath.Join(worktree, verifyOverrides))
	if errors.Is(err, os.ErrNotExist) {
		return "absent"
	}
	if err != nil {
		return "unreadable: " + err.Error()
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *VerifyRemoteService) compare(worktrees []string, before map[string]verifySnapshot) domain.VerifyRemoteIntegrity {
	integrity := domain.VerifyRemoteIntegrity{Unchanged: true, Checked: append([]string{}, worktrees...)}
	after := s.snapshot(worktrees)
	for _, path := range worktrees {
		if before[path].status != after[path].status {
			integrity.Differences = append(integrity.Differences, path+": git status --porcelain changed")
		}
		if before[path].overrides != after[path].overrides {
			integrity.Differences = append(integrity.Differences, path+": "+verifyOverrides+" changed")
		}
	}
	integrity.Unchanged = len(integrity.Differences) == 0
	return integrity
}
