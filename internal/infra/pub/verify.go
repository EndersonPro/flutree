package pub

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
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
	cmd.Env = nonInteractiveEnv(os.Environ())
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

// nonInteractiveEnv makes git fail instead of waiting for input: no HTTPS
// credential prompt, and ssh in batch mode (no passphrase or host-key
// prompt). A GIT_SSH_COMMAND the user already set is kept and only gains
// -o BatchMode=yes.
func nonInteractiveEnv(base []string) []string {
	env := make([]string, 0, len(base)+2)
	sshCmd := "ssh"
	for _, kv := range base {
		switch {
		case strings.HasPrefix(kv, "GIT_TERMINAL_PROMPT="):
			continue
		case strings.HasPrefix(kv, "GIT_SSH_COMMAND="):
			if v := strings.TrimSpace(strings.TrimPrefix(kv, "GIT_SSH_COMMAND=")); v != "" {
				sshCmd = v
			}
			continue
		}
		env = append(env, kv)
	}
	if !strings.Contains(sshCmd, "BatchMode") {
		sshCmd += " -o BatchMode=yes"
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND="+sshCmd)
}
