package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// PushOrderSource supplies the order in which the repositories of a workspace
// are pushed (leaves first, the root last): LinkRemoteService.WorkspacePushOrder.
type PushOrderSource interface {
	WorkspacePushOrder(name string) ([]domain.LinkRemotePushStep, []string, error)
}

// PushGitPort is the git capability behind push.
type PushGitPort interface {
	CurrentBranch(repoRoot string) (string, error)
	BaseBranchExists(repoRoot, branch string) (bool, error)
	IsDirty(path string) (bool, error)
	PushStatusPort
	UnpushedPort
	PushPort
	RemoteHeadPort
}

// PushService pushes the branches of a workspace in dependency order. It only
// ever runs `git push [-u] origin <branch>`: there is no force option anywhere,
// and a rejected push stops the run.
type PushService struct {
	registry RegistryPort
	git      PushGitPort
	order    PushOrderSource
	// defaultBase feeds base inference for records without a base_branch.
	defaultBase DefaultBaseSource
}

// WithDefaultBase sets the configured default base used to infer the base
// branch of a record that has none.
func (s *PushService) WithDefaultBase(source DefaultBaseSource) *PushService {
	s.defaultBase = source
	return s
}

func NewPushService(registry RegistryPort, git PushGitPort, order PushOrderSource) *PushService {
	return &PushService{registry: registry, git: git, order: order}
}

type pushMember struct {
	rec    domain.RegistryRecord
	role   string
	repo   string
	branch string
}

// Run plans the push and, with input.Apply (and no DryRun), executes it.
func (s *PushService) Run(input domain.PushInput) (domain.PushResult, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return domain.PushResult{}, domain.NewError(domain.CategoryInput, 2, "Missing workspace name.",
			"Usage: flutree push <workspace> [--dry-run] [--yes] [--offline]", nil)
	}
	records, err := s.registry.ListRecords()
	if err != nil {
		return domain.PushResult{}, err
	}
	root, packages, err := resolveWorkspaceRecords(name, records)
	if err != nil {
		return domain.PushResult{}, err
	}
	result := domain.PushResult{
		Schema: domain.PushSchema, Workspace: root.Name, DryRun: input.DryRun || !input.Apply,
		Plan: []domain.PushStep{}, Pushed: []domain.PushOutcome{}, NotAttempted: []domain.PushOutcome{}, Warnings: []string{},
	}

	members := []pushMember{{rec: root, role: "root"}}
	for _, rec := range packages {
		members = append(members, pushMember{rec: rec, role: "package"})
	}
	for i := range members {
		m := &members[i]
		if info, statErr := statDir(m.rec.Path); statErr != nil || !info {
			return result, domain.NewError(domain.CategoryPrecondition, 3,
				"The "+m.role+" worktree folder of '"+m.rec.Name+"' does not exist.",
				"Run 'flutree doctor' to see the state of the workspace. "+m.rec.Path, statErr)
		}
		m.repo = filepath.Base(m.rec.RepoRoot)
		if m.branch, err = s.git.CurrentBranch(m.rec.Path); err != nil {
			return result, err
		}
		if m.branch == "" {
			return result, domain.NewError(domain.CategoryPrecondition, 3,
				"The worktree of '"+m.repo+"' has a detached HEAD.",
				"Check out the workspace branch in "+m.rec.Path+" before pushing; flutree never pushes a detached HEAD.", nil)
		}
		if base, hit := s.baseBranchHit(m.rec, m.branch); hit {
			return result, domain.NewError(domain.CategoryPrecondition, 3,
				"Refusing to push the base branch '"+base+"' of '"+m.repo+"'.",
				"The workspace branch of '"+m.repo+"' is its base branch. Check out the ticket branch in "+m.rec.Path+" first; flutree only pushes work branches.", nil)
		}
	}

	ordered, source, warnings, err := s.orderMembers(root.Name, members)
	if err != nil {
		return result, err
	}
	result.OrderSource = source
	result.Warnings = append(result.Warnings, warnings...)

	for n, m := range ordered {
		step, err := s.planStep(m, input.Offline)
		if err != nil {
			return result, err
		}
		step.Order = n + 1
		result.Plan = append(result.Plan, step)
	}
	result.Warnings = append(result.Warnings, s.worktreeWarnings(root.Name, ordered)...)
	if source, ok := s.order.(ReleasePlanSource); ok {
		// Optional: without a hub (or when the plan cannot be built) there is none.
		if plan, err := source.WorkspaceReleasePlan(root.Name, input.Offline); err == nil {
			result.ReleasePlan = plan
		}
	}
	if input.Offline {
		result.Warnings = append(result.Warnings, "Offline: origin was not asked, so the plan comes from local refs only.")
	}

	if !input.Apply || input.DryRun || len(result.ToPush()) == 0 {
		return result, nil
	}
	s.execute(&result)
	return result, nil
}

// baseBranchHit reports whether branch is the base branch of rec: the recorded
// one or, for a record without base_branch, the one prune and complete infer
// (an ambiguous inference refuses any of its candidates).
func (s *PushService) baseBranchHit(rec domain.RegistryRecord, branch string) (string, bool) {
	inf := baseResolver{git: s.git, defaultBase: s.defaultBase}.resolve(rec)
	candidates := inf.Candidates
	if !inf.Ambiguous {
		candidates = []string{inf.Base}
	}
	for _, c := range candidates {
		if c = strings.TrimSpace(c); c != "" && c == branch {
			return c, true
		}
	}
	return "", false
}

// orderMembers sorts members by the dependency order of link-remote. Only an
// undetectable graph (domain.IsNoDetectionSource) or a workspace with nothing to link
// puts the packages before the root, with a warning; any other error from the
// order source stops the plan.
func (s *PushService) orderMembers(ws string, members []pushMember) ([]pushMember, string, []string, error) {
	byPath := map[string]pushMember{}
	for _, m := range members {
		byPath[m.rec.Path] = m
	}
	var steps []domain.LinkRemotePushStep
	var warnings []string
	var orderErr error
	if s.order != nil {
		steps, warnings, orderErr = s.order.WorkspacePushOrder(ws)
	}
	if orderErr != nil && !domain.IsNoDetectionSource(orderErr) {
		return nil, "", nil, orderErr
	}
	source := "link_graph"
	if s.order == nil || orderErr != nil || len(steps) == 0 {
		source = "fallback"
		reason := "the workspace has nothing to link"
		if orderErr != nil {
			reason = orderErr.Error()
		}
		var out []pushMember
		for _, m := range members[1:] {
			out = append(out, m)
		}
		out = append(out, members[0])
		return out, source, []string{"The dependency order could not be detected (" + reason + "), so the packages are pushed before the root. Run 'flutree link-remote " + ws + " --dry-run' to see why."}, nil
	}
	var out []pushMember
	seen := map[string]bool{}
	for _, st := range steps {
		if m, ok := byPath[st.Path]; ok && m.role != "root" && !seen[st.Path] {
			out = append(out, m)
			seen[st.Path] = true
		}
	}
	for _, m := range members[1:] { // packages the graph does not mention
		if !seen[m.rec.Path] {
			out = append(out, m)
		}
	}
	out = append(out, members[0])
	var kept []string
	for _, w := range warnings {
		if !strings.HasPrefix(w, "Offline:") {
			kept = append(kept, w)
		}
	}
	return out, source, kept, nil
}

// planStep decides, for one repository, whether there is something to push.
func (s *PushService) planStep(m pushMember, offline bool) (domain.PushStep, error) {
	step := domain.PushStep{Repo: m.repo, Role: m.role, Branch: m.branch, Path: m.rec.Path, Action: domain.PushActionSkip}
	commits, known, err := s.git.UnpushedCommits(m.rec.Path, m.branch)
	if err != nil {
		return step, err
	}
	step.Commits = len(commits)
	tracked, trackedKnown, err := s.git.OriginBranchTracked(m.rec.Path, m.branch)
	if err != nil {
		return step, err
	}
	onOrigin := tracked
	if !offline {
		found, err := s.git.RemoteHeadExists(m.rec.Path, m.branch)
		if err != nil {
			return step, originLookupError("branches", m.repo, err,
				"Nothing was pushed. Fix the network or the credentials and run again, or pass --offline to plan from local refs.")
		}
		onOrigin = found
	}
	step.NewBranch = !onOrigin
	step.SetUpstream = !s.git.UpstreamIsOrigin(m.rec.Path, m.branch)

	// An existing destination is compared with its own remote branch: the
	// aggregate count above also excludes commits other origin branches hold.
	behind := 0
	if deltaPort, ok := s.git.(OriginBranchDeltaPort); ok && tracked {
		if a, b, deltaKnown, err := deltaPort.OriginBranchDelta(m.rec.Path, m.branch); err != nil {
			return step, err
		} else if deltaKnown {
			step.Commits, behind = a, b
			known = true
		}
	}

	switch {
	case tracked && behind > 0 && step.Commits == 0:
		step.Reason = fmt.Sprintf("behind origin by %d commit(s); nothing to push (run 'flutree sync' or pull)", behind)
	case !known && !trackedKnown:
		// No origin ref is known locally: whatever is committed is unpushed.
		step.Action, step.NewBranch, step.SetUpstream = domain.PushActionPush, !onOrigin, true
		step.Reason = "no origin ref is known locally, so the branch is pushed as it is"
	case step.Commits > 0 && step.NewBranch:
		step.Action = domain.PushActionPush
		step.Reason = fmt.Sprintf("%d commit(s) not on origin; the branch is new there", step.Commits)
	case step.Commits > 0:
		step.Action = domain.PushActionPush
		step.Reason = fmt.Sprintf("%d commit(s) not on origin", step.Commits)
	case step.NewBranch:
		step.Reason = "the branch has no commits of its own yet (it equals what origin already has), so there is nothing to push"
	default:
		step.Reason = "up to date with origin"
	}
	if step.Action == domain.PushActionSkip {
		step.SetUpstream = false
	}
	return step, nil
}

// worktreeWarnings reports uncommitted changes and uncommitted managed blocks:
// push sends commits only, so neither travels.
func (s *PushService) worktreeWarnings(ws string, members []pushMember) []string {
	var out []string
	for _, m := range members {
		if dirty, err := s.git.IsDirty(m.rec.Path); err == nil && dirty {
			out = append(out, "'"+m.repo+"' has uncommitted changes; push sends commits only, so they stay local.")
		}
		for _, file := range linkedPubspecs(ws, m.rec.Path) {
			rel, relErr := filepath.Rel(m.rec.Path, file)
			if relErr != nil {
				rel = file
			}
			if s.uncommitted(m.rec.Path, filepath.ToSlash(rel)) {
				out = append(out, "'"+m.repo+"' has an uncommitted flutree managed block in "+filepath.ToSlash(rel)+"; it is not pushed (flutree never commits it). Run 'flutree unlink-remote "+ws+"' before merging.")
			}
		}
	}
	return out
}

func (s *PushService) uncommitted(path, rel string) bool {
	port, ok := s.git.(WorktreeStatusPort)
	if !ok {
		return false
	}
	entries, err := port.StatusEntries(path)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if filepath.ToSlash(e.Path) == rel {
			return true
		}
	}
	return false
}

// execute pushes the planned repositories in order and stops at the first
// failure.
func (s *PushService) execute(result *domain.PushResult) {
	result.Applied = true
	todo := result.ToPush()
	for i, step := range todo {
		out := domain.PushOutcome{Repo: step.Repo, Branch: step.Branch, Commits: step.Commits, SetUpstream: step.SetUpstream}
		output, err := s.git.PushBranch(step.Path, step.Branch, step.SetUpstream)
		if err != nil {
			result.Failed = classifyPushFailure(step, output, err, result.Workspace)
			for _, rest := range todo[i+1:] {
				result.NotAttempted = append(result.NotAttempted, domain.PushOutcome{
					Repo: rest.Repo, Branch: rest.Branch, Commits: rest.Commits, SetUpstream: rest.SetUpstream})
			}
			return
		}
		result.Pushed = append(result.Pushed, out)
	}
}

// classifyPushFailure types a failed git push: a non-fast-forward rejection
// (hint: flutree sync), credentials, network (the classifier verify-remote and
// link-remote use) or any other git failure.
func classifyPushFailure(step domain.PushStep, output string, err error, ws string) *domain.PushFailure {
	text := domain.RedactURLCredentials(strings.TrimSpace(output))
	f := &domain.PushFailure{Repo: step.Repo, Branch: step.Branch, Output: text}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "non-fast-forward") || strings.Contains(lower, "fetch first") ||
		strings.Contains(lower, "updates were rejected") || strings.Contains(lower, "tip of your current branch is behind"):
		f.Kind = domain.PushKindRejected
		f.Message = "origin rejected the push of '" + step.Branch + "' in '" + step.Repo + "': it is not a fast-forward."
		f.Hint = "Origin has commits this branch lacks. Run 'flutree sync " + ws + "' to bring them in, then push again. flutree never force-pushes."
	case classifyVerifyFailure(text) == domain.VerifyKindCredentials:
		f.Kind = domain.PushKindCredentials
		f.Message = "could not push '" + step.Branch + "' in '" + step.Repo + "': origin refused access."
		f.Hint = "Check your credentials for origin (ssh key, token), then push again."
	case classifyVerifyFailure(text) == domain.VerifyKindNetwork:
		f.Kind = domain.PushKindNetwork
		f.Message = "could not push '" + step.Branch + "' in '" + step.Repo + "': origin is unreachable."
		f.Hint = "Check the network and the origin URL, then push again."
	default:
		f.Kind = domain.PushKindGit
		f.Message = "git push of '" + step.Branch + "' in '" + step.Repo + "' failed."
		f.Hint = "See what git said (output); fix it and push again. Pushed repositories stay pushed."
		if text == "" && err != nil {
			f.Output = err.Error()
		}
	}
	return f
}

// PushError turns a failed result into the typed error the CLI exits with.
func PushError(result domain.PushResult) error {
	if result.Failed == nil {
		return nil
	}
	f := result.Failed
	hint := f.Hint
	if len(result.Pushed) > 0 {
		hint += fmt.Sprintf(" Already pushed: %d repository(ies).", len(result.Pushed))
	}
	if len(result.NotAttempted) > 0 {
		hint += fmt.Sprintf(" Not attempted: %d.", len(result.NotAttempted))
	}
	return domain.NewError(domain.CategoryGit, 1, f.Message, hint, errors.New("push "+f.Kind))
}

func statDir(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}
