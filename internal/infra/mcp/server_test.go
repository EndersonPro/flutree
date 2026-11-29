package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// expectedToolNames is the canonical list of the tools flutree exposes via MCP.
var expectedToolNames = []string{
	"list_worktrees",
	"create_worktree",
	"add_repo",
	"remove_repo",
	"complete_worktree",
	"pubget",
	"clean_worktree",
	"get_config",
	"set_config",
	"unset_config",
	"list_config",
	"get_version",
	"discover_repos",
	"inspect_repo",
	"list_branches",
	"plan_create",
	"create_workspace",
	"workspace_status",
	"doctor",
	"prune",
	"verify_remote",
	"link_remote",
	"unlink_remote",
	"check_unlinked",
	"sync_workspace",
	"push_workspace",
	"list_profiles",
	"get_profile",
	"import_profile",
	"export_profile",
	"sync_profile",
	"remove_profile",
	"show_config",
}

func fullServices() MCPServices {
	return MCPServices{
		List:     &fakeListRunner{},
		Create:   &fakeCreateRunner{},
		AddRepo:  &fakeAddRepoRunner{},
		Complete: &fakeCompleteRunner{},
		PubGet:   &fakePubGetRunner{},
		Clean:    &fakeCleanRunner{},
		Config:   &fakeConfigRunner{},
		Inspect:  &fakeInspectRunner{},
		Doctor:   &fakeDoctorRunner{},
		Prune:    &fakePruneRunner{},

		VerifyRemote: &fakeVerifyRemoteRunner{},
		LinkRemote:   &fakeLinkRemoteRunner{},
	}
}

func TestBuildServerIsNotNil(t *testing.T) {
	s, err := BuildServer("0.0.0-test", fullServices())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s == nil {
		t.Fatal("expected non-nil MCPServer")
	}
}

func TestBuildServerRegistersExactlyTheExpectedTools(t *testing.T) {
	s, err := BuildServer("0.0.0-test", fullServices())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tools := s.ListTools()
	if len(tools) != len(expectedToolNames) {
		t.Errorf("expected %d tools, got %d", len(expectedToolNames), len(tools))
	}

	for _, name := range expectedToolNames {
		if _, ok := tools[name]; !ok {
			t.Errorf("tool %q not registered", name)
		}
	}
}

func TestBuildServerGetVersionHandlerReturnsVersion(t *testing.T) {
	const v = "1.2.3"
	svc := fullServices()
	s, err := BuildServer(v, svc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tools := s.ListTools()
	versionTool, ok := tools["get_version"]
	if !ok {
		t.Fatal("get_version tool not registered")
	}

	result, err := versionTool.Handler(context.Background(), makeRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error")
	}

	text := extractTextContent(t, result.Content)
	var m map[string]string
	if jsonErr := json.Unmarshal([]byte(text), &m); jsonErr != nil {
		t.Fatalf("result not valid JSON: %v — got: %q", jsonErr, text)
	}
	if m["version"] != v {
		t.Errorf("expected version=%q, got %q", v, m["version"])
	}
}

func TestBuildServerNilServiceReturnsError(t *testing.T) {
	cases := []struct {
		name string
		svc  MCPServices
	}{
		{"nil List", MCPServices{Create: &fakeCreateRunner{}, AddRepo: &fakeAddRepoRunner{}, Complete: &fakeCompleteRunner{}, PubGet: &fakePubGetRunner{}, Clean: &fakeCleanRunner{}, Config: &fakeConfigRunner{}}},
		{"nil Create", MCPServices{List: &fakeListRunner{}, AddRepo: &fakeAddRepoRunner{}, Complete: &fakeCompleteRunner{}, PubGet: &fakePubGetRunner{}, Clean: &fakeCleanRunner{}, Config: &fakeConfigRunner{}}},
		{"nil AddRepo", MCPServices{List: &fakeListRunner{}, Create: &fakeCreateRunner{}, Complete: &fakeCompleteRunner{}, PubGet: &fakePubGetRunner{}, Clean: &fakeCleanRunner{}, Config: &fakeConfigRunner{}}},
		{"nil Complete", MCPServices{List: &fakeListRunner{}, Create: &fakeCreateRunner{}, AddRepo: &fakeAddRepoRunner{}, PubGet: &fakePubGetRunner{}, Clean: &fakeCleanRunner{}, Config: &fakeConfigRunner{}}},
		{"nil PubGet", MCPServices{List: &fakeListRunner{}, Create: &fakeCreateRunner{}, AddRepo: &fakeAddRepoRunner{}, Complete: &fakeCompleteRunner{}, Clean: &fakeCleanRunner{}, Config: &fakeConfigRunner{}}},
		{"nil Clean", MCPServices{List: &fakeListRunner{}, Create: &fakeCreateRunner{}, AddRepo: &fakeAddRepoRunner{}, Complete: &fakeCompleteRunner{}, PubGet: &fakePubGetRunner{}, Config: &fakeConfigRunner{}}},
		{"nil Config", MCPServices{List: &fakeListRunner{}, Create: &fakeCreateRunner{}, AddRepo: &fakeAddRepoRunner{}, Complete: &fakeCompleteRunner{}, PubGet: &fakePubGetRunner{}, Clean: &fakeCleanRunner{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildServer("0.0.0-test", tc.svc)
			if err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

// An agent only learns about a tool from the tool list, the server
// instructions and flutree://guide: every registered tool must appear in the
// last two, so none is left undiscoverable.
func TestEveryToolIsMentionedInTheInstructionsAndTheGuide(t *testing.T) {
	s, err := BuildServer("0.0.0-test", fullServices())
	if err != nil {
		t.Fatal(err)
	}
	for name := range s.ListTools() {
		if !strings.Contains(serverInstructions, name) {
			t.Errorf("the server instructions never mention the tool %q", name)
		}
		if !strings.Contains(guideMarkdown, name) {
			t.Errorf("flutree://guide never mentions the tool %q", name)
		}
	}
}
