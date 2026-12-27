# Coding agents

If your desktop app provides an MCP server over standard input and output,
`plugins/agents` helps users add it to Codex, Claude Code, Cursor and VS
Code. The plugin is Go only. Your app implements the server and decides
when agents have access.

## Add a server

Use the command the client should run, with a stable path that will still
work after an update. For an AppImage, use the path of the AppImage itself.

```go
import "github.com/egoist/mygo/plugins/agents"

server := agents.Server{
    Name:    "notes",
    Command: exe,
    Args:    []string{"mcp"},
}
```

Here the app handles `mcp` before taking a single-instance lock or opening a
window. Choose a name with ASCII letters, digits, underscores or hyphens,
without a leading hyphen. Keep secrets out of the command and arguments.

Run checks and installation on a goroutine. For example, in response to
the user clicking **Add to Codex** while the app is running:

```go
go func() {
    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()
    err := server.Install(ctx, agents.Codex)
    window.Update(func() { showResult(err) })
}()
```

`Install` first checks the existing entry. A matching entry needs no work.
If the name is taken by another command, or the user disabled the entry
in Codex, it returns `agents.ErrConflict`. Let the user resolve that in the
client. A failed check stops installation too.

## Show the status

`server.Check(ctx, client)` returns a status and an error. On error, show
the status as unknown. Otherwise the status is `agents.Missing`,
`agents.Configured`, `agents.Different` or `agents.Disabled`. The check
compares the command and arguments exactly. It cannot tell whether the
client is running or connected.

| Client | Check | Install |
| --- | --- | --- |
| `agents.Codex` | `codex mcp list --json` | `codex mcp add` |
| `agents.ClaudeCode` | User's `.claude.json`, respecting `CLAUDE_CONFIG_DIR` | `claude mcp add --scope user` |
| `agents.Cursor` | `~/.cursor/mcp.json` | Open the [Cursor install link](https://cursor.com/docs/context/mcp/install-links) |
| `agents.VSCode` | `mcp-config.json` under `COPILOT_HOME` or `~/.copilot`, then the default Code profile's `mcp.json` | Open the [VS Code install link](https://code.visualstudio.com/api/extension-guides/ai/mcp) |

The plugin reads ordinary JSON. A file with comments or trailing commas
returns an error. An editor can ask for confirmation or the user can
cancel. Check again when the app regains focus. To offer a copy button for
other clients, `server.Config()` returns JSON with an `mcpServers` entry.

Checking and installing work on macOS, Linux and Windows. Elsewhere
they return `errors.ErrUnsupported`. The plugin looks for CLI executables
on PATH, then in `~/.local/bin` and, on macOS and Linux, in
`/opt/homebrew/bin` and `/usr/local/bin`. It uses no interactive shell.
