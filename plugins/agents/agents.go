// Package agents helps desktop apps register their own stdio MCP server
// with coding agents. It runs no server and does nothing on import.
package agents

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

// Client is a coding agent that accepts an MCP server.
type Client string

const (
	Codex      Client = "codex"
	ClaudeCode Client = "claude-code"
	Cursor     Client = "cursor"
	VSCode     Client = "vscode"
)

// Server describes the process the client should start. Use a stable
// absolute path to the executable and pass each argument separately.
type Server struct {
	Name    string   `json:"-"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

func (s Server) validate() error {
	const allowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"
	if s.Name == "" || strings.HasPrefix(s.Name, "-") || strings.Trim(s.Name, allowed) != "" {
		return errors.New("agents: expected a server name of letters, digits, underscores and hyphens")
	}
	if strings.TrimSpace(s.Command) == "" || strings.ContainsRune(s.Command, 0) {
		return errors.New("agents: invalid command")
	}
	for _, arg := range s.Args {
		if strings.ContainsRune(arg, 0) {
			return errors.New("agents: invalid argument")
		}
	}
	return nil
}

// Config returns indented JSON for a user to copy into a client that
// accepts an mcpServers object. Include only arguments safe to share.
func (s Server) Config() ([]byte, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	return json.MarshalIndent(map[string]map[string]Server{"mcpServers": {s.Name: s}}, "", "  ")
}

// ErrConflict means the name is already in use by a different or disabled
// entry. Let the user resolve it in the client.
var ErrConflict = errors.New("agents: MCP server name already in use")

// Install registers s with the user's CLI or opens the editor's install
// prompt. Call from a goroutine after a user action, with the app running.
// An identical entry is left alone. For editors, check again after the
// user returns: opening the prompt does not mean they accepted it.
func (s Server) Install(ctx context.Context, client Client) error {
	state, err := s.Check(ctx, client)
	if err != nil {
		return err
	}
	switch state {
	case Configured:
		return nil
	case Different, Disabled:
		return ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	switch client {
	case Codex, ClaudeCode:
		name, args := s.addCommand(client)
		cmd, err := cli(ctx, name, args...)
		if err != nil {
			return err
		}
		return cmd.Run()
	case Cursor, VSCode:
		return mygo.Shell.OpenExternal(s.installURL(client))
	}
	return errors.ErrUnsupported
}

func (s Server) addCommand(client Client) (string, []string) {
	if client == ClaudeCode {
		return "claude", append([]string{"mcp", "add", "--scope", "user", s.Name, "--", s.Command}, s.Args...)
	}
	return "codex", append([]string{"mcp", "add", s.Name, "--", s.Command}, s.Args...)
}

func (s Server) installURL(client Client) string {
	if client == Cursor {
		b, _ := json.Marshal(s)
		q := url.Values{"name": {s.Name}, "config": {base64.StdEncoding.EncodeToString(b)}}
		return "cursor://anysphere.cursor-deeplink/mcp/install?" + q.Encode()
	}
	b, _ := json.Marshal(struct {
		Name string `json:"name"`
		Server
	}{s.Name, s})
	return "vscode:mcp/install?" + strings.ReplaceAll(url.QueryEscape(string(b)), "+", "%20")
}

// Use the user's home as the working directory so a CLI won't pick up
// project settings from whichever directory the app was started in.
func cli(ctx context.Context, name string, args ...string) (*exec.Cmd, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// Apps started from the desktop can lack the PATH of a terminal.
	path, err := exec.LookPath(name)
	if errors.Is(err, exec.ErrNotFound) {
		dirs := []string{filepath.Join(home, ".local", "bin")}
		if runtime.GOOS != "windows" {
			dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
		}
		for _, dir := range dirs {
			if candidate, e := exec.LookPath(filepath.Join(dir, name)); e == nil {
				path, err = candidate, nil
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	cmd.Dir = home
	return cmd, nil
}
