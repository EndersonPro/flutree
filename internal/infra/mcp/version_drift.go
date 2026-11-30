package mcp

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	mcplib "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/EndersonPro/flutree/internal/infra/mcpinstall"
)

const (
	// driftTTL is how long the installed version is cached between checks.
	driftTTL = 60 * time.Second
	// driftTTLEnv overrides driftTTL (a Go duration such as "0s" or "200ms").
	// It exists only so tests can see an upgrade on the next call; it is not a
	// supported setting.
	driftTTLEnv = "FLUTREE_MCP_VERSION_CHECK_TTL"
	// driftRunTimeout bounds the `<binary> --version` call.
	driftRunTimeout = 2 * time.Second
)

// versionDrift compares the version this server runs with the version of the
// binary its client config points to. It never fails a tool call: every
// problem (missing binary, timeout, unparsable output) means "no warning".
type versionDrift struct {
	running string
	binary  string
	ttl     time.Duration
	now     func() time.Time
	run     func(binary string) (string, error)

	mu        sync.Mutex
	checkedAt time.Time
	checked   bool
	installed string
}

// newVersionDrift returns nil (check disabled) when there is no binary path.
func newVersionDrift(running, binary string) *versionDrift {
	binary = strings.TrimSuffix(binary, " (deleted)")
	if binary == "" {
		return nil
	}
	ttl := driftTTL
	if raw := strings.TrimSpace(os.Getenv(driftTTLEnv)); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= 0 {
			ttl = d
		}
	}
	return &versionDrift{
		running: running,
		binary:  binary,
		ttl:     ttl,
		now:     time.Now,
		run: func(b string) (string, error) {
			return mcpinstall.InstalledVersion(b, driftRunTimeout)
		},
	}
}

// check returns the warning, or nil when equal, older or unknown.
func (d *versionDrift) check() *mcpinstall.ServerOutdated {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.checked || d.now().Sub(d.checkedAt) >= d.ttl {
		installed, err := d.run(d.binary)
		if err != nil {
			installed = ""
		}
		d.installed, d.checkedAt, d.checked = installed, d.now(), true
	}
	return mcpinstall.OutdatedFor(d.running, d.installed)
}

// middleware adds server_outdated to every tool result while a newer binary
// is on disk. A panic in the check is swallowed: the tool result is untouched.
func (d *versionDrift) middleware() mcpserver.ServerOption {
	return mcpserver.WithToolHandlerMiddleware(func(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
		return func(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
			res, err := next(ctx, req)
			if res == nil || err != nil {
				return res, err
			}
			if warn := d.safeCheck(); warn != nil {
				annotateOutdated(res, warn)
			}
			return res, err
		}
	})
}

func (d *versionDrift) safeCheck() (warn *mcpinstall.ServerOutdated) {
	defer func() {
		if recover() != nil {
			warn = nil
		}
	}()
	return d.check()
}

// annotateOutdated puts server_outdated in the structured content, in the JSON
// object of the first text block (every flutree tool answers with one) and as
// a visible text line.
func annotateOutdated(res *mcplib.CallToolResult, warn *mcpinstall.ServerOutdated) {
	payload := map[string]json.RawMessage{}
	for i, c := range res.Content {
		tc, ok := c.(mcplib.TextContent)
		if !ok {
			continue
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal([]byte(tc.Text), &obj) == nil && obj != nil {
			payload = obj
			raw, _ := json.Marshal(warn)
			obj["server_outdated"] = raw
			if out, err := json.Marshal(obj); err == nil {
				tc.Text = string(out)
				res.Content[i] = tc
			}
		}
		break
	}
	raw, _ := json.Marshal(warn)
	payload["server_outdated"] = raw
	switch sc := res.StructuredContent.(type) {
	case nil:
		res.StructuredContent = payload
	case map[string]any:
		sc["server_outdated"] = warn
	}
	res.Content = append(res.Content, mcplib.NewTextContent(
		"WARNING server_outdated: this flutree MCP server runs "+warn.Running+" but "+warn.Installed+
			" is installed; "+warn.Hint+"."))
}
