package mcp

import (
	"context"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakePushRunner struct {
	plan  domain.PushResult
	calls []domain.PushInput
}

func (f *fakePushRunner) Run(in domain.PushInput) (domain.PushResult, error) {
	f.calls = append(f.calls, in)
	out := f.plan
	out.Applied = in.Apply
	return out, nil
}

func pushCall(t *testing.T, svc MCPServices, args map[string]any) *mcplib.CallToolResult {
	t.Helper()
	req := mcplib.CallToolRequest{}
	req.Params.Name = "push_workspace"
	req.Params.Arguments = args
	res, err := makePushWorkspaceHandler(svc)(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPushWorkspaceNeverRunsTheApplyWithoutConfirm(t *testing.T) {
	fake := &fakePushRunner{plan: domain.PushResult{Schema: domain.PushSchema, Plan: []domain.PushStep{
		{Order: 1, Repo: "a", Branch: "feature/x", Commits: 2, Action: domain.PushActionPush}}}}
	svc := fullServices()
	svc.Push = fake

	res := pushCall(t, svc, map[string]any{"name": "ws"})
	if res.IsError || len(fake.calls) != 1 || fake.calls[0].Apply {
		t.Fatalf("without confirm only the plan may run: %+v isError=%v", fake.calls, res.IsError)
	}
	pushCall(t, svc, map[string]any{"name": "ws", "confirm": true})
	if len(fake.calls) != 3 || !fake.calls[2].Apply {
		t.Fatalf("with confirm the second call applies: %+v", fake.calls)
	}

	fake.calls = nil
	pushCall(t, svc, map[string]any{"name": "ws", "dry_run": true, "confirm": true})
	if len(fake.calls) != 1 || fake.calls[0].Apply {
		t.Fatalf("dry_run never applies, even with confirm: %+v", fake.calls)
	}
}

func TestPushWorkspaceWithoutAServiceIsAPreconditionError(t *testing.T) {
	svc := fullServices()
	svc.Push = nil
	if res := pushCall(t, svc, map[string]any{"name": "ws"}); !res.IsError {
		t.Fatal("expected an error result")
	}
}
