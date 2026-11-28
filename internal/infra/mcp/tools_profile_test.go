package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakeProfileRunner struct {
	profiles map[string]domain.Profile
	change   domain.ProfileChange
	planErr  error

	applied  int
	removed  []string
	exported []string
	sources  []string
	syncs    int
}

func (f *fakeProfileRunner) List() ([]domain.ProfileEntry, error) {
	out := []domain.ProfileEntry{}
	for name, p := range f.profiles {
		out = append(out, domain.ProfileEntry{Name: name, Profile: p})
	}
	return out, nil
}

func (f *fakeProfileRunner) Get(name string) (domain.Profile, error) {
	p, ok := f.profiles[name]
	if !ok {
		return domain.Profile{}, domain.NewError(domain.CategoryInput, 2, "Unknown profile '"+name+"'.", "", nil)
	}
	return p, nil
}

func (f *fakeProfileRunner) PlanImport(source string) (domain.ProfileChange, error) {
	f.sources = append(f.sources, source)
	return f.change, f.planErr
}

func (f *fakeProfileRunner) PlanSync() (domain.ProfileChange, error) {
	f.syncs++
	return f.change, f.planErr
}

func (f *fakeProfileRunner) ApplyImport(c domain.ProfileChange) (domain.ProfileChange, error) {
	f.applied++
	c.Applied = true
	return c, nil
}

func (f *fakeProfileRunner) ExportResult(name, path string) (domain.ProfileExportResult, error) {
	f.exported = append(f.exported, name+"->"+path)
	return domain.ProfileExportResult{Schema: "flutree.profile_export/v1", Name: name, Path: path, Content: "schema: flutree.profile/v1\n"}, nil
}

func (f *fakeProfileRunner) Remove(name string) error {
	f.removed = append(f.removed, name)
	return nil
}

func acmeChange() domain.ProfileChange {
	return domain.ProfileChange{
		Schema: domain.ProfileChangeSchema, Name: "acme", Source: "https://example.com/acme.yaml", New: true, Changed: true,
		Diff: []domain.ProfileDiffLine{{Key: "base_branch", New: "develop"}},
	}
}

func TestProfileToolsAnswerWithAPreconditionErrorWithoutAService(t *testing.T) {
	for name, h := range map[string]toolHandler{
		"list_profiles":  makeListProfilesHandler(MCPServices{}),
		"get_profile":    makeGetProfileHandler(MCPServices{}),
		"import_profile": makeImportProfileHandler(MCPServices{}),
		"sync_profile":   makeSyncProfileHandler(MCPServices{}),
	} {
		_, res := callJSON(t, h, map[string]any{"name": "a", "source": "x"})
		if !res.IsError || !strings.Contains(extractTextContent(t, res.Content), `"category":"precondition"`) {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

func TestListAndGetProfile(t *testing.T) {
	svc := MCPServices{Profile: &fakeProfileRunner{profiles: map[string]domain.Profile{"acme": {Match: domain.ProfileMatch{Origin: "github.com/acme/app"}, BaseBranch: "develop"}}}}
	out, _ := callJSON(t, makeListProfilesHandler(svc), nil)
	profiles, _ := out["profiles"].([]any)
	if out["schema"] != "flutree.profile_list/v1" || len(profiles) != 1 || profiles[0].(map[string]any)["name"] != "acme" {
		t.Fatalf("list = %v", out)
	}
	got, _ := callJSON(t, makeGetProfileHandler(svc), map[string]any{"name": "acme"})
	if got["schema"] != "flutree.profile_show/v1" || got["profile"].(map[string]any)["base_branch"] != "develop" {
		t.Fatalf("get = %v", got)
	}
	_, res := callJSON(t, makeGetProfileHandler(svc), map[string]any{"name": "ghost"})
	if !res.IsError || !strings.Contains(extractTextContent(t, res.Content), `"category":"input"`) {
		t.Fatalf("unknown profile: %+v", res)
	}
	_, res = callJSON(t, makeGetProfileHandler(svc), nil)
	if !res.IsError {
		t.Fatal("name is required")
	}
}

func TestImportProfileShowsTheDiffAndOnlyAppliesAfterConfirmation(t *testing.T) {
	fake := &fakeProfileRunner{change: acmeChange()}
	h := makeImportProfileHandler(MCPServices{Profile: fake})

	out, _ := callJSON(t, h, map[string]any{"source": "https://example.com/acme.yaml"})
	if out["needs_user_input"] != true || out["status"] != "confirmation_required" || out["applied"] != false {
		t.Fatalf("without confirm nothing is written: %v", out)
	}
	change, _ := out["change"].(map[string]any)
	if diff, _ := change["diff"].([]any); len(diff) != 1 {
		t.Fatalf("the pending result must carry the diff: %v", out)
	}
	if fake.applied != 0 {
		t.Fatal("nothing may be stored without confirm=true")
	}
	if !strings.Contains(out["instruction"].(string), "import_profile") {
		t.Errorf("instruction = %v", out["instruction"])
	}

	dry, _ := callJSON(t, h, map[string]any{"source": "x", "dry_run": true})
	if dry["schema"] != domain.ProfileChangeSchema || fake.applied != 0 {
		t.Fatalf("dry_run only returns the change: %v", dry)
	}

	done, _ := callJSON(t, h, map[string]any{"source": "https://example.com/acme.yaml", "confirm": true})
	if done["applied"] != true || fake.applied != 1 {
		t.Fatalf("confirmed import must store: %v", done)
	}
}

func TestImportProfileNoChangeWritesNothingAndFetchErrorsAreTyped(t *testing.T) {
	same := acmeChange()
	same.Changed, same.New, same.Diff = false, false, []domain.ProfileDiffLine{}
	fake := &fakeProfileRunner{change: same}
	out, _ := callJSON(t, makeImportProfileHandler(MCPServices{Profile: fake}), map[string]any{"source": "x", "confirm": true})
	if out["changed"] != false || fake.applied != 0 {
		t.Fatalf("an unchanged profile is not rewritten: %v", out)
	}

	failing := &fakeProfileRunner{planErr: domain.NewError(domain.CategoryPrecondition, 3, "Failed to fetch the profile from https://example.com.", "", errors.Join(domain.ErrFetchFailed))}
	_, res := callJSON(t, makeImportProfileHandler(MCPServices{Profile: failing}), map[string]any{"source": "https://example.com/p", "confirm": true})
	text := extractTextContent(t, res.Content)
	if !res.IsError || !strings.Contains(text, "Failed to fetch the profile") || failing.applied != 0 {
		t.Fatalf("a failed fetch is an error and writes nothing: %s", text)
	}

	_, res = callJSON(t, makeImportProfileHandler(MCPServices{Profile: fake}), nil)
	if !res.IsError {
		t.Fatal("source is required")
	}
}

func TestSyncProfileFollowsTheSameConfirmationFlow(t *testing.T) {
	fake := &fakeProfileRunner{change: acmeChange()}
	h := makeSyncProfileHandler(MCPServices{Profile: fake})
	out, _ := callJSON(t, h, nil)
	if out["status"] != "confirmation_required" || fake.applied != 0 || fake.syncs != 1 {
		t.Fatalf("sync without confirm: %v", out)
	}
	done, _ := callJSON(t, h, map[string]any{"confirm": true})
	if done["applied"] != true || fake.applied != 1 {
		t.Fatalf("confirmed sync: %v", done)
	}
}

func TestExportProfileReturnsContentAndAsksBeforeWritingAFile(t *testing.T) {
	fake := &fakeProfileRunner{profiles: map[string]domain.Profile{"acme": {}}}
	h := makeExportProfileHandler(MCPServices{Profile: fake})

	out, _ := callJSON(t, h, map[string]any{"name": "acme"})
	if out["schema"] != "flutree.profile_export/v1" || !strings.Contains(out["content"].(string), "flutree.profile/v1") {
		t.Fatalf("export = %v", out)
	}
	if len(fake.exported) != 1 || fake.exported[0] != "acme->" {
		t.Fatalf("without out nothing is written: %v", fake.exported)
	}

	pending, _ := callJSON(t, h, map[string]any{"name": "acme", "out": "/tmp/acme.yaml"})
	if pending["status"] != "confirmation_required" || pending["exported"] != false || len(fake.exported) != 1 {
		t.Fatalf("writing a file needs confirmation: %v", pending)
	}
	done, _ := callJSON(t, h, map[string]any{"name": "acme", "out": "/tmp/acme.yaml", "confirm": true})
	if done["path"] != "/tmp/acme.yaml" || len(fake.exported) != 2 {
		t.Fatalf("export with out = %v", done)
	}
}

func TestRemoveProfileNeedsConfirmation(t *testing.T) {
	fake := &fakeProfileRunner{profiles: map[string]domain.Profile{"acme": {}}}
	h := makeRemoveProfileHandler(MCPServices{Profile: fake})
	out, _ := callJSON(t, h, map[string]any{"name": "acme"})
	if out["status"] != "confirmation_required" || len(fake.removed) != 0 {
		t.Fatalf("remove without confirm: %v", out)
	}
	done, _ := callJSON(t, h, map[string]any{"name": "acme", "confirm": true})
	if done["removed"] != true || len(fake.removed) != 1 {
		t.Fatalf("remove = %v", done)
	}
	_, res := callJSON(t, h, map[string]any{"name": "ghost", "confirm": true})
	if !res.IsError {
		t.Fatal("unknown profile must fail")
	}
}

type fakeShowConfig struct {
	fakeConfigRunner
	root   string
	result domain.ConfigShowResult
}

func (f *fakeShowConfig) Show(root string) (domain.ConfigShowResult, error) {
	f.root = root
	return f.result, nil
}

func TestShowConfigReturnsEverySettingWithItsSource(t *testing.T) {
	f := &fakeShowConfig{result: domain.ConfigShowResult{
		Schema: domain.ConfigShowSchema, Project: "/code/app", Profile: "acme",
		Settings: []domain.ConfigEntry{{Key: "base_branch", Value: "develop", Source: domain.ProfileSource("acme")}},
	}}
	out, _ := callJSON(t, makeShowConfigHandler(MCPServices{Config: f}), map[string]any{"project": "/code/app"})
	settings, _ := out["settings"].([]any)
	if out["schema"] != "flutree.config_show/v1" || out["profile"] != "acme" || len(settings) != 1 || settings[0].(map[string]any)["source"] != "profile:acme" {
		t.Fatalf("show_config = %v", out)
	}
	if f.root != "/code/app" {
		t.Errorf("root = %q", f.root)
	}
	// A server whose config service cannot show answers with a precondition error.
	_, res := callJSON(t, makeShowConfigHandler(MCPServices{Config: &fakeConfigRunner{}}), nil)
	if !res.IsError {
		t.Fatal("expected a precondition error")
	}
}

func TestLinkRemoteProfileDefaultsAreNotAskedAgainAndViaHubIsMarkedGiven(t *testing.T) {
	plan := linkPlanFixture()
	plan.Conflicts = []domain.LinkRemoteConflict{{Repo: "app", Package: "core"}}
	plan.Unpushed = []string{"core"}
	plan.Profile = "acme"
	plan.ProfileDefaults = map[string]string{"on_conflict": "keep", "on_unpushed": "continue"}
	fake := &fakeLinkRemoteRunner{plan: plan}
	h := makeLinkRemoteHandler(MCPServices{LinkRemote: fake})

	out, _ := callJSON(t, h, map[string]any{"name": "ws"})
	if out["status"] != "confirmation_required" {
		t.Fatalf("decisions the profile supplies are not asked again: %v", out)
	}
	if plan, _ := out["plan"].(map[string]any); plan["profile"] != "acme" {
		t.Errorf("the pending plan names the profile: %v", out["plan"])
	}

	callJSON(t, h, map[string]any{"name": "ws", "via_hub": false, "confirm": true})
	last := fake.runs[len(fake.runs)-1]
	if !last.ViaHubSet || last.ViaHub {
		t.Errorf("an explicit via_hub=false must be marked as given: %+v", last)
	}
	callJSON(t, h, map[string]any{"name": "ws", "confirm": true})
	if last = fake.runs[len(fake.runs)-1]; last.ViaHubSet {
		t.Errorf("an omitted via_hub must not be marked as given: %+v", last)
	}
}
