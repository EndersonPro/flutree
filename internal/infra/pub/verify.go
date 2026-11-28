package pub

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/EndersonPro/flutree/internal/domain"
)

// maxVerifyOutput bounds the output kept in memory: only its tail matters.
const maxVerifyOutput = 64 * 1024

// tailBuffer keeps the last maxVerifyOutput bytes written to it.
type tailBuffer struct{ buf bytes.Buffer }

func (t *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	t.buf.Write(p)
	if over := t.buf.Len() - maxVerifyOutput; over > 0 {
		t.buf.Next(over)
	}
	return n, nil
}

// RunPub runs `<tool> pub get` or `<tool> analyze` in dir. The command stops
// when ctx is cancelled (its whole process group on Unix). Git terminal
// prompts are disabled so a missing credential fails instead of hanging.
func (g *Gateway) RunPub(ctx context.Context, dir string, tool domain.PubTool, analyze bool) domain.VerifyCommandResult {
	var args []string
	if analyze {
		args = []string{"analyze"}
	} else {
		args = []string{"pub", "get"}
	}
	command := string(tool)
	if tool != domain.PubToolFlutter && tool != domain.PubToolDart {
		return domain.VerifyCommandResult{ExitCode: -1, Err: errors.New("unknown pub tool " + string(tool))}
	}
	line := command + " " + strings.Join(args, " ")

	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = dir
	cmd.Env = nonInteractiveEnv(os.Environ(), coreSSHCommand(dir))
	configureProcessGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	var out tailBuffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	result := domain.VerifyCommandResult{Command: line, Output: out.buf.String(), ExitCode: 0}
	if err == nil {
		return result
	}
	result.Err = err
	result.ExitCode = -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
		result.ExitCode = exitErr.ExitCode()
	}
	if errors.Is(err, exec.ErrNotFound) {
		result.Err = errors.New(command + " was not found in PATH")
	}
	return result
}

// nonInteractiveEnv makes git fail instead of waiting for input, without
// overriding how the user picks ssh. git ranks GIT_SSH_COMMAND above GIT_SSH
// and core.sshCommand, so a GIT_SSH_COMMAND is only added when the user has
// none of the three; an ssh GIT_SSH_COMMAND the user set gains
// -o BatchMode=yes, and any other choice (GIT_SSH, core.sshCommand, a non-ssh
// command such as plink) is left untouched. GIT_TERMINAL_PROMPT=0 always
// disables the HTTPS credential prompt.
func nonInteractiveEnv(base []string, coreSSH string) []string {
	env := make([]string, 0, len(base)+2)
	userCmd, hasGitSSH := "", false
	for _, kv := range base {
		switch {
		case strings.HasPrefix(kv, "GIT_TERMINAL_PROMPT="):
			continue
		case strings.HasPrefix(kv, "GIT_SSH_COMMAND="):
			userCmd = strings.TrimSpace(strings.TrimPrefix(kv, "GIT_SSH_COMMAND="))
			continue
		case strings.HasPrefix(kv, "GIT_SSH="):
			hasGitSSH = strings.TrimSpace(strings.TrimPrefix(kv, "GIT_SSH=")) != ""
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0")
	switch {
	case userCmd != "":
		if isSSHCommand(userCmd) && !strings.Contains(userCmd, "BatchMode") {
			userCmd += " -o BatchMode=yes"
		}
		env = append(env, "GIT_SSH_COMMAND="+userCmd)
	case hasGitSSH || strings.TrimSpace(coreSSH) != "":
		// The user's ssh selection wins; adding GIT_SSH_COMMAND would hide it.
	default:
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	return env
}

// isSSHCommand reports whether the command runs OpenSSH (so -o is valid).
func isSSHCommand(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	name := strings.ToLower(filepath.Base(fields[0]))
	return name == "ssh" || name == "ssh.exe"
}

// coreSSHCommand returns git's core.sshCommand for dir, or "" when unset.
func coreSSHCommand(dir string) string {
	out, err := exec.Command("git", "-C", dir, "config", "--get", "core.sshCommand").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
