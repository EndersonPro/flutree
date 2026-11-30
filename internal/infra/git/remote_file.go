package git

import (
	"os"
	"os/exec"
	"path"
	"strings"

	"github.com/EndersonPro/flutree/internal/domain"
)

// This file asks or reads a remote by URL, for the hub release steps
// (unlink-remote --pin-dependency and the hub detection of the release plan).
// Everything that needs objects happens in a temporary repository outside any
// product repository: the worktrees of the workspace are only ever read.

// remoteName is how a URL is named in messages: its last path segment.
func remoteName(url string) string {
	u := strings.TrimRight(strings.TrimSpace(url), "/")
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		u = u[i+1:]
	}
	return strings.TrimSuffix(u, ".git")
}

// tempGit runs git with prompts disabled, inside dir (a scratch directory).
func (g *Gateway) tempGit(dir string, args ...string) (string, int, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return string(out), exitErr.ExitCode(), err
	}
	return string(out), -1, err
}

// RemoteRefKindAt reports whether ref is a tag ("tag"), a branch ("branch") or
// neither ("") of the repository at url, using `git ls-remote` only (nothing is
// fetched). A remote that cannot be queried is a typed fetch error
// (errors.Is(err, domain.ErrFetchFailed)).
func (g *Gateway) RemoteRefKindAt(url, ref string) (string, error) {
	url, ref = strings.TrimSpace(url), strings.TrimSpace(ref)
	if ref == "" {
		return "", domain.NewError(domain.CategoryInput, 2, "Ref cannot be empty.", "", nil)
	}
	for _, kind := range []struct{ dir, name string }{{"tags", "tag"}, {"heads", "branch"}} {
		out, code, err := g.tempGit("", "ls-remote", "--exit-code", "--"+kind.dir, url, "refs/"+kind.dir+"/"+ref)
		switch code {
		case 0:
			return kind.name, nil
		case 2:
			continue
		default:
			return "", domain.NewFetchError(remoteName(url), "origin", url, strings.TrimSpace(out), err)
		}
	}
	return "", nil
}

// ReadRemoteFile returns the content of file at ref of the repository at url.
// It fetches that one commit (depth 1) into a temporary repository that is
// removed afterwards. An unreachable remote is a typed fetch error; a ref or a
// file that does not exist is a precondition error.
func (g *Gateway) ReadRemoteFile(url, ref, file string) ([]byte, error) {
	url, ref = strings.TrimSpace(url), strings.TrimSpace(ref)
	if ref == "" {
		ref = "HEAD"
	}
	tmp, err := os.MkdirTemp("", "flutree-remote-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if out, _, err := g.tempGit(tmp, "init", "--quiet"); err != nil {
		return nil, domain.NewError(domain.CategoryGit, 1, "Could not create a scratch repository.", strings.TrimSpace(out), err)
	}
	out, code, err := g.tempGit(tmp, "fetch", "--quiet", "--depth", "1", "--no-tags", url, ref)
	if code != 0 {
		if strings.Contains(out, "couldn't find remote ref") || strings.Contains(out, "not our ref") || strings.Contains(out, "unadvertised object") {
			return nil, domain.NewError(domain.CategoryPrecondition, 3,
				"Ref '"+ref+"' does not exist on "+domain.RedactURLCredentials(url)+".", "", err)
		}
		return nil, domain.NewFetchError(remoteName(url), "origin", url, strings.TrimSpace(out), err)
	}
	show, code, err := g.tempGit(tmp, "show", "FETCH_HEAD:"+path.Clean(file))
	if code != 0 {
		return nil, domain.NewError(domain.CategoryPrecondition, 3,
			"'"+file+"' does not exist at ref '"+ref+"' of "+domain.RedactURLCredentials(url)+".", strings.TrimSpace(show), err)
	}
	return []byte(show), nil
}

// RemoteRefContains tells how ref of the repository at url relates to the tip
// of branch in the local repository repoPath (a workspace worktree): see the
// domain.Containment* constants. Both histories are fetched into a temporary
// bare repository; repoPath and the remote are only read.
func (g *Gateway) RemoteRefContains(url, ref, repoPath, branch string) (string, error) {
	url, ref = strings.TrimSpace(url), strings.TrimSpace(ref)
	tmp, err := os.MkdirTemp("", "flutree-contains-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if out, _, err := g.tempGit(tmp, "init", "--quiet", "--bare"); err != nil {
		return "", domain.NewError(domain.CategoryGit, 1, "Could not create a scratch repository.", strings.TrimSpace(out), err)
	}
	if out, code, err := g.tempGit(tmp, "fetch", "--quiet", url,
		"+refs/heads/*:refs/remotes/o/*", "+refs/tags/*:refs/tags/*"); code != 0 {
		return "", domain.NewFetchError(remoteName(url), "origin", url, strings.TrimSpace(out), err)
	}
	var target string
	candidates := []string{"refs/tags/" + ref, "refs/remotes/o/" + ref}
	if len(ref) == 40 {
		candidates = append(candidates, ref)
	}
	for _, c := range candidates {
		if out, code, _ := g.tempGit(tmp, "rev-parse", "--verify", "--quiet", c+"^{commit}"); code == 0 {
			target = strings.TrimSpace(out)
			break
		}
	}
	if target == "" {
		return "", domain.NewError(domain.CategoryPrecondition, 3,
			"Ref '"+ref+"' was not found on "+domain.RedactURLCredentials(url)+".", "", nil)
	}
	if out, code, err := g.tempGit(tmp, "fetch", "--quiet", "--no-tags", repoPath, "refs/heads/"+branch); code != 0 {
		return "", domain.NewError(domain.CategoryGit, 1,
			"Could not read branch '"+branch+"' of "+repoPath+".", strings.TrimSpace(out), err)
	}
	tipOut, code, err := g.tempGit(tmp, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if code != 0 {
		return "", domain.NewError(domain.CategoryGit, 1, "Could not resolve branch '"+branch+"'.", strings.TrimSpace(tipOut), err)
	}
	tip := strings.TrimSpace(tipOut)
	if _, code, _ := g.tempGit(tmp, "merge-base", "--is-ancestor", tip, target); code == 0 {
		return domain.ContainmentContained, nil
	}
	if _, code, _ := g.tempGit(tmp, "merge-base", "--is-ancestor", target, tip); code == 0 {
		return domain.ContainmentOlder, nil
	}
	return domain.ContainmentDiverged, nil
}
