package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeVerifyRemoteRunner struct {
	result domain.VerifyRemoteResult
	err    error
	inputs []domain.VerifyRemoteInput
}

func (f *fakeVerifyRemoteRunner) Run(_ context.Context, input domain.VerifyRemoteInput) (domain.VerifyRemoteResult, error) {
	f.inputs = append(f.inputs, input)
	r := f.result
	r.Schema = domain.VerifyRemoteSchema
	return r, f.err
}

func TestVerifyRemotePassesNameAndAnalyze(t *testing.T) {
	fake := &fakeVerifyRemoteRunner{result: domain.VerifyRemoteResult{OK: true, Workspace: "ws"}}
	out, _ := callJSON(t, makeVerifyRemoteHandler(MCPServices{VerifyRemote: fake}), map[string]any{"name": "ws", "analyze": true})
	if len(fake.inputs) != 1 || fake.inputs[0].Name != "ws" || !fake.inputs[0].Analyze {
		t.Fatalf("inputs = %+v", fake.inputs)
	}
	if out["schema"] != domain.VerifyRemoteSchema || out["ok"] != true {
		t.Fatalf("result = %v", out)
	}
}

func TestVerifyRemoteRequiresNameAndMapsErrors(t *testing.T) {
	h := makeVerifyRemoteHandler(MCPServices{VerifyRemote: &fakeVerifyRemoteRunner{}})
	if _, res := callJSON(t, h, map[string]any{}); !res.IsError {
		t.Fatal("missing name must be a tool error")
	}
	failing := makeVerifyRemoteHandler(MCPServices{VerifyRemote: &fakeVerifyRemoteRunner{err: errors.New("boom")}})
	if _, res := callJSON(t, failing, map[string]any{"name": "ws"}); !res.IsError {
		t.Fatal("a service error must be a tool error")
	}
}

func TestVerifyRemoteToolDescriptionStatesNetworkAndReadOnly(t *testing.T) {
	tool := buildVerifyRemoteTool()
	for _, want := range []string{"READ-ONLY", "NETWORK"} {
		if !strings.Contains(strings.ToLower(tool.Description), strings.ToLower(want)) {
			t.Fatalf("description must mention %q: %s", want, tool.Description)
		}
	}
}
