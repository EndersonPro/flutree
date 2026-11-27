package pub

import (
	"strings"
	"testing"
)

// verify-remote must never wait for a credential or ssh prompt.
func TestNonInteractiveEnv(t *testing.T) {
	get := func(env []string, key string) []string {
		var vals []string
		for _, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				vals = append(vals, strings.TrimPrefix(kv, key+"="))
			}
		}
		return vals
	}

	env := nonInteractiveEnv([]string{"PATH=/bin", "GIT_TERMINAL_PROMPT=1"})
	if v := get(env, "GIT_TERMINAL_PROMPT"); len(v) != 1 || v[0] != "0" {
		t.Errorf("GIT_TERMINAL_PROMPT = %v, want exactly [0]", v)
	}
	if v := get(env, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "ssh -o BatchMode=yes" {
		t.Errorf("GIT_SSH_COMMAND = %v, want [ssh -o BatchMode=yes]", v)
	}
	if v := get(env, "PATH"); len(v) != 1 || v[0] != "/bin" {
		t.Errorf("other variables must be kept, PATH = %v", v)
	}

	custom := nonInteractiveEnv([]string{"GIT_SSH_COMMAND=ssh -i ~/.ssh/work"})
	if v := get(custom, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "ssh -i ~/.ssh/work -o BatchMode=yes" {
		t.Errorf("a user GIT_SSH_COMMAND must be kept and gain BatchMode, got %v", v)
	}
	already := nonInteractiveEnv([]string{"GIT_SSH_COMMAND=ssh -o BatchMode=yes -p 2222"})
	if v := get(already, "GIT_SSH_COMMAND"); len(v) != 1 || v[0] != "ssh -o BatchMode=yes -p 2222" {
		t.Errorf("an existing BatchMode must not be duplicated, got %v", v)
	}
}
