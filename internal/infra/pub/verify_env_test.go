package pub

import (
	"strings"
	"testing"
)

func envValues(env []string, key string) []string {
	var vals []string
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			vals = append(vals, strings.TrimPrefix(kv, key+"="))
		}
	}
	return vals
}

// verify-remote must never wait for a credential or ssh prompt, and must
// never replace the user's own ssh selection (GIT_SSH, core.sshCommand).
func TestNonInteractiveEnv(t *testing.T) {
	env := nonInteractiveEnv([]string{"PATH=/bin", "GIT_TERMINAL_PROMPT=1"}, "")
	if v := envValues(env, "GIT_TERMINAL_PROMPT"); len(v) != 1 || v[0] != "0" {
		t.Errorf("GIT_TERMINAL_PROMPT = %v, want exactly [0]", v)
	}
	if v := envValues(env, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "ssh -o BatchMode=yes" {
		t.Errorf("with no user ssh config, GIT_SSH_COMMAND = %v, want [ssh -o BatchMode=yes]", v)
	}
	if v := envValues(env, "PATH"); len(v) != 1 || v[0] != "/bin" {
		t.Errorf("other variables must be kept, PATH = %v", v)
	}

	custom := nonInteractiveEnv([]string{"GIT_SSH_COMMAND=ssh -i ~/.ssh/work"}, "")
	if v := envValues(custom, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "ssh -i ~/.ssh/work -o BatchMode=yes" {
		t.Errorf("an ssh GIT_SSH_COMMAND is kept and gains BatchMode, got %v", v)
	}
	plinkCmd := nonInteractiveEnv([]string{"GIT_SSH_COMMAND=plink -batch"}, "")
	if v := envValues(plinkCmd, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "plink -batch" {
		t.Errorf("a non-ssh GIT_SSH_COMMAND must be left untouched, got %v", v)
	}
	already := nonInteractiveEnv([]string{"GIT_SSH_COMMAND=ssh -o BatchMode=yes -p 2222"}, "")
	if v := envValues(already, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "ssh -o BatchMode=yes -p 2222" {
		t.Errorf("an existing BatchMode must not be duplicated, got %v", v)
	}

	gitSSH := nonInteractiveEnv([]string{"GIT_SSH=/usr/bin/plink"}, "")
	if v := envValues(gitSSH, "GIT_SSH_COMMAND"); len(v) != 0 {
		t.Errorf("GIT_SSH must keep precedence: no GIT_SSH_COMMAND may be added, got %v", v)
	}
	if v := envValues(gitSSH, "GIT_SSH"); len(v) != 1 || v[0] != "/usr/bin/plink" {
		t.Errorf("GIT_SSH must be kept, got %v", v)
	}

	core := nonInteractiveEnv([]string{"PATH=/bin"}, "ssh -i ~/.ssh/client")
	if v := envValues(core, "GIT_SSH_COMMAND"); len(v) != 0 {
		t.Errorf("core.sshCommand must keep precedence: no GIT_SSH_COMMAND may be added, got %v", v)
	}
}
