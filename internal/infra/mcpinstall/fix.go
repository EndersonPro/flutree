package mcpinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tidwall/jsonc"
)

// FixReason says why an entry needs rewriting.
type FixReason string

const (
	// FixVersioned: the command lives in a per-version directory.
	FixVersioned FixReason = "versioned"
	// FixBroken: the command is not an existing executable.
	FixBroken FixReason = "broken"
)

// FixItem is one planned (and, after ApplyFix, executed) command rewrite.
type FixItem struct {
	Client     string    `json:"client"`
	ConfigPath string    `json:"config_path,omitempty"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Reason     FixReason `json:"reason"`
	// Status and Message are set by ApplyFix.
	Status  Outcome `json:"status,omitempty"`
	Message string  `json:"message,omitempty"`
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
		items = append(items, FixItem{Client: c.Client, ConfigPath: c.ConfigPath, From: c.Command, To: stable, Reason: reason})
	}
	return items, nil
}

// ApplyFix rewrites only the command of each planned entry (SetCommand),
// preserving args, every other field of the entry and every other server. A config with
// comments (JSONC or TOML) is refused unless force is set, the same policy as
// install.
func (inst *Installer) ApplyFix(opts Options, items []FixItem, force bool) []FixItem {
	out := make([]FixItem, len(items))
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
		outcome, err := c.SetCommand(it.To)
		out[i].Status = outcome
		if err != nil {
			out[i].Message = err.Error()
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
