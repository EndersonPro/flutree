package mcpinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/jsonc"
)

// FixReason says why an entry needs rewriting.
type FixReason string

const (
	// FixVersioned: the command lives in a per-version directory.
	FixVersioned FixReason = "versioned"
	// FixBroken: the command is not an existing executable.
	FixBroken FixReason = "broken"
	// FixUnreadable: the config exists but cannot be read, so it is reported
	// and never rewritten.
	FixUnreadable FixReason = "unreadable"
)

// FixItem is one planned (and, after ApplyFix, executed) command rewrite.
type FixItem struct {
	Client     string    `json:"client"`
	ConfigPath string    `json:"config_path,omitempty"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Reason     FixReason `json:"reason"`
	// Diff is the change to the config file, set by PlanFix.
	Diff string `json:"diff,omitempty"`
	// Status, Message and Backup are set by ApplyFix. Backup is the copy of
	// the original file taken before it was rewritten.
	Status  Outcome `json:"status,omitempty"`
	Message string  `json:"message,omitempty"`
	Backup  string  `json:"backup,omitempty"`
}

// BackupInfix separates a config file name from the timestamp of its backup
// (<file>.flutree-bak-<timestamp>).
const BackupInfix = ".flutree-bak-"

// FixDiff renders the change a fix makes to its config file: only the command
// of the flutree entry changes, everything else in the file stays as it is.
func FixDiff(configPath, from, to string) string {
	return fmt.Sprintf("--- %s\n+++ %s\n@@ flutree entry @@\n-  command: %s\n+  command: %s", configPath, configPath, from, to)
}

// backupConfig copies path to <path>.flutree-bak-<timestamp> (never replacing
// an existing backup) and returns the backup path.
func backupConfig(path string, now time.Time) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	base := path + BackupInfix + now.Format("20060102T150405")
	for n := 0; ; n++ {
		dst := base
		if n > 0 {
			dst = fmt.Sprintf("%s-%d", base, n)
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			os.Remove(dst)
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(dst)
			return "", err
		}
		return dst, nil
	}
}

// PlanFix lists the flutree entries whose command is versioned or broken and
// that stable can replace. It writes nothing. A broken entry is only planned
// when stable is an existing executable; a versioned one only when stable is
// not itself versioned.
func (inst *Installer) PlanFix(opts Options, stable string) ([]FixItem, error) {
	checks, err := inst.Diagnose(opts)
	if err != nil {
		return nil, err
	}
	var items []FixItem
	for _, c := range checks {
		if !c.Detected || !c.EntryPresent || c.Command == stable || stable == "" {
			continue
		}
		var reason FixReason
		switch {
		case c.Versioned && !IsVersionedPath(stable):
			reason = FixVersioned
		case !c.CommandOK && commandExecutable(stable):
			reason = FixBroken
		default:
			continue
		}
		items = append(items, FixItem{Client: c.Client, ConfigPath: c.ConfigPath, From: c.Command, To: stable, Reason: reason, Diff: FixDiff(c.ConfigPath, c.Command, stable)})
	}
	return items, nil
}

// UnreadableConfigs lists, as failed items, the detected configs that cannot
// be read: a repair cannot tell whether they hold a stale flutree entry, so it
// reports them instead of saying there is nothing to repair. It writes nothing.
func (inst *Installer) UnreadableConfigs(opts Options) ([]FixItem, error) {
	checks, err := inst.Diagnose(opts)
	if err != nil {
		return nil, err
	}
	var items []FixItem
	for _, c := range checks {
		if !c.Unreadable {
			continue
		}
		items = append(items, FixItem{
			Client: c.Client, ConfigPath: c.ConfigPath, Reason: FixUnreadable, Status: OutcomeError,
			Message: "cannot read config: " + c.Message + "; fix the file by hand, flutree never rewrites it",
		})
	}
	return items, nil
}

// ApplyFix rewrites only the command of each planned entry (SetCommand),
// preserving args, every other field of the entry and every other server. A config with
// comments (JSONC or TOML) is refused unless force is set, the same policy as
// install. Each file is copied to <file>.flutree-bak-<timestamp> before its
// first rewrite and the backup path is reported in the item.
func (inst *Installer) ApplyFix(opts Options, items []FixItem, force bool) []FixItem {
	out := make([]FixItem, len(items))
	backups := map[string]string{}
	now := time.Now()
	for i, it := range items {
		out[i] = it
		m := inst.merger(it.Client)
		if m == nil {
			out[i].Status, out[i].Message = OutcomeError, "unknown client"
			continue
		}
		if c, ok := m.(Client); ok {
			scoped, ok := c.WithScope(opts.Scope, opts.Cwd)
			if !ok {
				out[i].Status, out[i].Message = OutcomeUnsupportedScope, "no config for this scope"
				continue
			}
			m = scoped
			if !force && hasComments(scoped.ConfigPath()) {
				out[i].Status = OutcomeError
				out[i].Message = fmt.Sprintf("%s: config contains comments; use --force to strip them and proceed", it.Client)
				continue
			}
		}
		c, ok := m.(Client)
		if !ok {
			out[i].Status, out[i].Message = OutcomeError, "client cannot update only the command"
			continue
		}
		path := c.ConfigPath()
		backup, done := backups[path]
		if !done {
			b, err := backupConfig(path, now)
			if err != nil {
				out[i].Status, out[i].Message = OutcomeError, fmt.Sprintf("%s: could not back up %s: %v; nothing was changed", it.Client, path, err)
				continue
			}
			backup = b
			backups[path] = b
		}
		outcome, err := c.SetCommand(it.To)
		out[i].Status = outcome
		out[i].Backup = backup
		if err != nil {
			out[i].Message = err.Error()
		}
		if outcome != OutcomeConfigured && !done {
			// Nothing was rewritten: do not leave a useless backup behind.
			os.Remove(backup)
			delete(backups, path)
			out[i].Backup = ""
		}
	}
	return out
}

func (inst *Installer) merger(name string) Merger {
	for _, m := range inst.mergers {
		if m.Name() == name {
			return m
		}
	}
	return nil
}

// hasComments reports whether rewriting the file would drop comments or
// trailing commas (JSONC) or comments (TOML).
func hasComments(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return false
	}
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		return tomlHasComments(data)
	}
	return string(jsonc.ToJSONInPlace(append([]byte(nil), data...))) != string(data)
}
