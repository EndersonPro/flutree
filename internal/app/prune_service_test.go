package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/EndersonPro/flutree/internal/domain"
)

type fakePruneRegistry struct {
	RegistryPort
	records []domain.RegistryRecord
}

func (f *fakePruneRegistry) Get(name string) (domain.RegistryRecord, error) {
	for _, r := range f.records {
		if r.Name == name {
			return r, nil
		}
	}
	return domain.RegistryRecord{}, os.ErrNotExist
}

func TestRemoveBrokenFolderGuards(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	managed := filepath.Join(root, "ws", "root", "app")
	stray := filepath.Join(outside, "ws", "root", "app")
	for _, p := range []string{managed, stray, filepath.Join(root, "ws", "other")} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "evil")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	reg := &fakePruneRegistry{records: []domain.RegistryRecord{
		{Name: "ws", Path: managed},
		{Name: "stray", Path: stray},
		{Name: "evil", Path: filepath.Join(link, "ws", "root", "app")},
		{Name: "shallow", Path: filepath.Join(root, "ws", "other")},
		{Name: "rootitself", Path: root},
	}}
	svc := NewPruneService(nil, reg, nil).WithWorktreesRoot(root)

	for _, name := range []string{"stray", "evil", "shallow", "rootitself"} {
		rec, _ := reg.Get(name)
		if err := svc.removeBrokenFolder(rec); err == nil {
			t.Errorf("%s: removal must be refused", name)
		}
	}
	for _, p := range []string{stray, root, filepath.Join(root, "ws", "other")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s must still exist: %v", p, err)
		}
	}
	// A path that is not what the registry holds is refused too.
	if err := svc.removeBrokenFolder(domain.RegistryRecord{Name: "ws", Path: filepath.Join(root, "ws", "root", "x")}); err == nil {
		t.Error("a path the registry does not manage must be refused")
	}

	rec, _ := reg.Get("ws")
	if err := svc.removeBrokenFolder(rec); err != nil {
		t.Fatalf("a managed folder inside the root is removed: %v", err)
	}
	if _, err := os.Stat(managed); !os.IsNotExist(err) {
		t.Error("the managed folder must be gone")
	}
}

func TestStaleDaysConfigKey(t *testing.T) {
	store := &fakeConfigPort{loadDoc: domain.UserConfigDocument{Version: 1}}
	svc := NewConfigService(store)
	if got, err := svc.Get("cleanup.stale_days"); err != nil || got != "60" {
		t.Fatalf("default = %q, %v", got, err)
	}
	if got, err := svc.Set("cleanup.stale_days", " 15 "); err != nil || got != "15" || store.savedDoc.Cleanup.StaleDays != 15 {
		t.Fatalf("set = %q, %v, %+v", got, err, store.savedDoc)
	}
	store.loadDoc = store.savedDoc
	if got, _ := svc.Get("cleanup.stale_days"); got != "15" {
		t.Fatalf("get = %q", got)
	}
	for _, bad := range []string{"0", "-1", "x", "2.5", ""} {
		if _, err := svc.Set("cleanup.stale_days", bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}
