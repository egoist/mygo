# 编程智能体

桌面应用通过标准输入输出提供 MCP 服务时，可以用 `plugins/agents` 帮用户把服务添加到 Codex、Claude Code、Cursor 和 VS Code。插件完全用 Go 实现。应用自行实现 MCP 服务，决定何时允许智能体访问。

## 添加服务

指定客户端要执行的命令。选择更新后仍然有效的路径。使用 AppImage 时，传入 AppImage 文件本身的路径。

```go
import "github.com/egoist/mygo/plugins/agents"

server := agents.Server{
    Name:    "notes",
    Command: exe,
    Args:    []string{"mcp"},
}
```

这个例子中，应用在获取单实例锁或打开窗口之前处理 `mcp` 子命令。服务名可以包含英文字母、数字、下划线和短横线，不能以短横线开头。请勿在命令或参数中放入密钥。

检查和安装都在后台 goroutine 中执行。例如，在应用运行期间，用户点击「添加到 Codex」后执行以下代码。

```go
go func() {
    ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
    defer cancel()
    err := server.Install(ctx, agents.Codex)
    window.Update(func() { showResult(err) })
}()
```

`Install` 会先检查现有配置。配置一致时直接返回成功。如果同名服务使用了不同的命令或参数，或用户已在 Codex 里禁用了此服务，调用会返回 `agents.ErrConflict`。请让用户在客户端中处理冲突。检查失败时也会停止安装。

## 显示配置状态

`server.Check(ctx, client)` 返回状态和错误。如果有错误，请显示「状态未知」。否则，状态为 `agents.Missing`（未配置）、`agents.Configured`（已配置）、`agents.Different`（配置不同）或 `agents.Disabled`（已禁用）。检查会逐项比较命令和参数，无法判断客户端是否正在运行或已经连接。

| 客户端 | 检查方式 | 安装方式 |
| --- | --- | --- |
| `agents.Codex` | `codex mcp list --json` | `codex mcp add` |
| `agents.ClaudeCode` | 用户的 `.claude.json`，遵循 `CLAUDE_CONFIG_DIR` | `claude mcp add --scope user` |
| `agents.Cursor` | `~/.cursor/mcp.json` | 打开 [Cursor 安装链接](https://cursor.com/docs/context/mcp/install-links) |
| `agents.VSCode` | 先查 `COPILOT_HOME` 或 `~/.copilot` 下的 `mcp-config.json`，再查 Code 默认配置目录里的 `mcp.json` | 打开 [VS Code 安装链接](https://code.visualstudio.com/api/extension-guides/ai/mcp) |

插件读取标准 JSON，遇到注释或尾随逗号会返回错误。编辑器可能要求确认，用户也可以取消。应用重新获得焦点时再检查一次。对于其他客户端，可以用 `server.Config()` 获取带 `mcpServers` 的 JSON，供用户复制。

检查和安装支持 macOS、Linux 和 Windows，在其他平台返回 `errors.ErrUnsupported`。插件先在 PATH 中查找命令行程序，再检查 `~/.local/bin`。在 macOS 和 Linux 上还会检查 `/opt/homebrew/bin` 和 `/usr/local/bin`。查找过程中不会启动交互式 shell。
