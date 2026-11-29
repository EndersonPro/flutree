package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

func TestRepositoryUpsertGetRemoveRoundtrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	repo := &Repository{Path: path}

	record := domain.RegistryRecord{
		Name:     "demo",
		Branch:   "feature/demo",
		Path:     "/tmp/worktrees/demo",
		RepoRoot: "/tmp/repo",
		Status:   "active",
	}
	if err := repo.Upsert(record); err != nil {
		t.Fatalf("upsert failed: %v", err)
	}

	got, err := repo.Get("demo")
	if err != nil {
		t.Fatalf("get failed: %v", err)
	}
	if got.Name != "demo" || got.Branch != "feature/demo" {
		t.Fatalf("unexpected record: %+v", got)
	}

	removed, err := repo.Remove("demo")
	if err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	if removed.Name != "demo" {
		t.Fatalf("unexpected removed record: %+v", removed)
	}
}

func TestRepositoryRejectsDuplicateNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	payload := domain.RegistryDocument{
		Version: 1,
		Records: []domain.RegistryRecord{
			{Name: "demo", Branch: "a", Path: "/a", RepoRoot: "/repo", Status: "active"},
			{Name: "demo", Branch: "b", Path: "/b", RepoRoot: "/repo", Status: "active"},
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	repo := &Repository{Path: path}
	_, err = repo.ListRecords()
	if err == nil {
		t.Fatalf("expected integrity error for duplicate names")
	}
}

func TestRecordSubpathsAreAdditiveAndOldRecordsStillLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	// A registry written before records had subpaths.
	legacy := `{"version":1,"records":[{"name":"demo","branch":"feature/demo","path":"/w/demo/root/app","repo_root":"/r/app","status":"active"},` +
		`{"name":"demo__pkg__core","branch":"feature/demo","path":"/w/demo/packages/core","repo_root":"/r/core","status":"active","base_branch":"main"}]}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := &Repository{Path: path}
	records, err := repo.ListRecords()
	if err != nil || len(records) != 2 {
		t.Fatalf("legacy records must load: %v %v", records, err)
	}
	for _, rec := range records {
		if rec.Subpaths != nil {
			t.Fatalf("a legacy record has no subpaths: %+v", rec)
		}
	}

	hub := domain.RegistryRecord{Name: "demo__pkg__hub", Branch: "feature/demo", Path: "/w/demo/packages/hub", RepoRoot: "/r/hub", Status: "active", Subpaths: []string{"pkg_a", "pkg_b"}}
	if err := repo.Upsert(hub); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get("demo__pkg__hub")
	if err != nil || len(got.Subpaths) != 2 || got.Subpaths[1] != "pkg_b" {
		t.Fatalf("subpaths must round-trip: %+v %v", got, err)
	}
	raw, _ := os.ReadFile(path)
	var doc struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, rec := range doc.Records {
		_, has := rec["subpaths"]
		if has != (rec["name"] == "demo__pkg__hub") {
			t.Fatalf("only the hub record may carry subpaths: %v", rec)
		}
	}
}
