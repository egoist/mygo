package agents

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// Status describes a registration, not whether the client is running.
type Status int

const (
	Missing    Status = iota // no entry by this name
	Configured               // same command and arguments
	Different                // same name, different command, arguments or transport
	Disabled                 // same command and arguments, disabled in Codex
)

// Check looks up s by name in the user's configuration. Codex is queried
// with its CLI. The other clients' files are read without running them.
// Run Check off the UI thread. On error the status is unknown.
func (s Server) Check(ctx context.Context, client Client) (Status, error) {
	if err := s.validate(); err != nil {
		return Missing, err
	}
	if err := ctx.Err(); err != nil {
		return Missing, err
	}
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		return Missing, errors.ErrUnsupported
	}
	if client == Codex {
		cmd, err := cli(ctx, "codex", "mcp", "list", "--json")
		if err != nil {
			return Missing, err
		}
		cmd.Stderr = io.Discard
		data, err := cmd.Output()
		if err != nil {
			return Missing, err
		}
		return s.codexStatus(data)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Missing, err
	}
	switch client {
	case ClaudeCode:
		return s.read(filepath.Join(envDir("CLAUDE_CONFIG_DIR", home), ".claude.json"), "mcpServers")
	case Cursor:
		return s.read(filepath.Join(home, ".cursor", "mcp.json"), "mcpServers")
	case VSCode:
		dir := envDir("COPILOT_HOME", filepath.Join(home, ".copilot"))
		status, err := s.read(filepath.Join(dir, "mcp-config.json"), "mcpServers")
		if err != nil || status != Missing {
			return status, err
		}
		// VS Code's original local profile.
		config, err := os.UserConfigDir()
		if err != nil {
			return Missing, err
		}
		return s.read(filepath.Join(config, "Code", "User", "mcp.json"), "servers")
	}
	return Missing, errors.ErrUnsupported
}

func envDir(key, fallback string) string {
	if dir := os.Getenv(key); dir != "" {
		return dir
	}
	return fallback
}

type launch struct {
	Server
	Type string `json:"type"`
}

func (s Server) match(other launch) Status {
	if (other.Type == "" || other.Type == "stdio" || other.Type == "local") && s.Command == other.Command && slices.Equal(s.Args, other.Args) {
		return Configured
	}
	return Different
}

func (s Server) codexStatus(data []byte) (Status, error) {
	var entries []struct {
		Name      string
		Enabled   bool
		Transport launch
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return Missing, err
	}
	for _, entry := range entries {
		if entry.Name == s.Name {
			status := s.match(entry.Transport)
			if status == Configured && !entry.Enabled {
				return Disabled, nil
			}
			return status, nil
		}
	}
	return Missing, nil
}

// Decode just this entry. Other servers can have entirely different schemas.
func (s Server) read(file, key string) (Status, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return Missing, nil
	}
	if err != nil {
		return Missing, err
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return Missing, err
	}
	if root[key] == nil {
		return Missing, nil
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(root[key], &entries); err != nil {
		return Missing, err
	}
	if entries[s.Name] == nil {
		return Missing, nil
	}
	var entry launch
	if err := json.Unmarshal(entries[s.Name], &entry); err != nil {
		return Missing, err
	}
	return s.match(entry), nil
}
