package mcp

import (
	"errors"
	"testing"
	"time"
)

func fakeDrift(running string, versions *[]string, clock *time.Time, calls *int) *versionDrift {
	d := newVersionDrift(running, "/opt/flutree")
	d.now = func() time.Time { return *clock }
	d.run = func(string) (string, error) {
		*calls++
		if len(*versions) == 0 {
			return "", errors.New("boom")
		}
		v := (*versions)[0]
		return v, nil
	}
	return d
}

func TestVersionDriftWarnsOnlyWhenTheBinaryIsNewer(t *testing.T) {
	cases := []struct {
		running, installed string
		warn               bool
	}{
		{"2.3.0", "2.4.0", true},
		{"2.3.0", "v2.3.1", true},
		{"2.4.0-rc1", "2.4.0", true},
		{"2.4.0", "2.4.0", false},
		{"2.4.0", "2.3.0", false},
		{"2.4.0", "2.4.0-rc1", false},
		{"dev", "2.4.0", false},
		{"2.4.0", "dev", false},
		{"2.4.0", "", false},
		{"2.4.0", "garbage", false},
	}
	for _, c := range cases {
		clock := time.Unix(0, 0)
		calls := 0
		vs := []string{c.installed}
		w := fakeDrift(c.running, &vs, &clock, &calls).check()
		if (w != nil) != c.warn {
			t.Errorf("running %q installed %q: warn=%v, want %v", c.running, c.installed, w != nil, c.warn)
		}
		if w != nil && (w.Running != c.running || w.Hint != "restart the MCP client to load the new tools") {
			t.Errorf("bad warning %+v", w)
		}
	}
}

func TestVersionDriftCachesForSixtySecondsAndNeverFails(t *testing.T) {
	clock := time.Unix(1000, 0)
	calls := 0
	vs := []string{"2.4.0"}
	d := fakeDrift("2.3.0", &vs, &clock, &calls)
	for i := 0; i < 3; i++ {
		if d.check() == nil {
			t.Fatal("expected a warning")
		}
	}
	if calls != 1 {
		t.Fatalf("runner called %d times inside the TTL, want 1", calls)
	}
	clock = clock.Add(61 * time.Second)
	vs = nil // the runner now fails: the check degrades to "no warning"
	if d.check() != nil || calls != 2 {
		t.Fatalf("after the TTL the binary is asked again (calls=%d) and a failure means no warning", calls)
	}
	if (*versionDrift)(nil).check() != nil {
		t.Fatal("a disabled check never warns")
	}
}

func TestVersionDriftTTLEnvOverride(t *testing.T) {
	t.Setenv(driftTTLEnv, "0s")
	if d := newVersionDrift("1.0.0", "/x"); d.ttl != 0 {
		t.Fatalf("ttl = %v, want 0", d.ttl)
	}
	t.Setenv(driftTTLEnv, "nonsense")
	if d := newVersionDrift("1.0.0", "/x"); d.ttl != driftTTL {
		t.Fatalf("ttl = %v, want the default", d.ttl)
	}
	if newVersionDrift("1.0.0", "") != nil {
		t.Fatal("no binary path disables the check")
	}
}
