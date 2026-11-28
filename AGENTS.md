# AGENTS.md

Guidance for any coding agent working on this repository.

## flutree is AI-native

flutree is built to be driven by AI agents as much as by people. An agent with
no prior knowledge of this project must be able to discover every capability,
get every instruction it needs, and create a workspace quickly and correctly.
Treat agent usability as a product requirement, not as documentation polish:
a change that a person can use but an agent cannot discover or use correctly
is incomplete.

Agents learn flutree through these surfaces. Keep all of them in sync:

| Surface | Where |
| --- | --- |
| MCP tools (names, descriptions, argument descriptions, result shapes) | `internal/infra/mcp/server.go`, `tools_*.go` |
| MCP server instructions | `internal/infra/mcp/instructions.go` |
| MCP resources (`flutree://guide`, `flutree://config`, `flutree://workspaces`, `flutree://workspace/...`) and prompts | `internal/infra/mcp/resources.go`, `prompts.go` |
| CLI help text and `--json` output | `cmd/flutree/` |
| User and agent docs | `README.md` (including "Let your AI agent set it up", "What the agent gets" and "Multi-repo ticket end to end"), `docs/mcp.md`, `docs/usage.md`, `docs/team-adoption.md` |

## Rules for every change

When you add or change a command, flag, config key, output field, error or
MCP tool:

1. **Expose it to agents.** Every CLI capability an agent needs has an MCP
   equivalent (or a documented reason why not), and every command that reports
   a result supports `--json`. Changes stay additive; ask before breaking an
   existing flag, command, JSON field or MCP contract.
2. **Describe it for an agent that knows nothing.** Tool and argument
   descriptions say when to use the tool, what to ask the user first, what each
   value accepts, defaults, and the exact result shape. Instructions say what
   the agent must tell the user (for example where the workspace is and the
   directory to open the agent from, `agent_dir`).
3. **Keep the user in control.** Descriptions keep the existing safety rules:
   ask the user for decisions instead of guessing, dry-run (`plan_create`)
   before creating, change configuration only when the user asks.
4. **Update every surface in the table above** in the same change, including
   tool counts mentioned in the README and tests.
5. **Test it through the public interface.** Cover the MCP tool (tools/list,
   arguments, result fields, errors) as well as the CLI. Existing contract tests
   such as `TestMCPServeToolsListContainsAllTools` and
   `integration/mcp_server_e2e_test.go` must keep passing.

## Verify that agents can use it

Before calling a change done, check from an agent's point of view:

- `flutree mcp serve` lists the tool and its description explains the change;
  the instructions and `flutree://guide` mention it where an agent would look.
- An agent following only the MCP instructions can complete the flow end to
  end (discover repos, plan, confirm with the user, create, and report the
  location and `agent_dir`).
- `flutree mcp doctor` still passes.

## Build and test

```sh
go build ./cmd/flutree
go vet ./...
go test ./...
LC_ALL=C go test ./...
./scripts/e2e.sh
```

Generated artifacts (code, comments, tests, docs, commit messages) are in
English. Commits follow Conventional Commits.
