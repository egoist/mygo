package agents

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func desktop(t *testing.T) string {
	t.Helper()
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("desktop only")
	}
	dir := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR", "COPILOT_HOME", "CODEX_HOME"} {
		t.Setenv(key, dir)
	}
	return dir
}

func write(t *testing.T, file, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestCheck(t *testing.T) {
	home := desktop(t)
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Name: "notes", Command: "/Notes", Args: []string{"mcp"}}
	for _, tc := range []struct {
		client    Client
		file, key string
	}{
		{ClaudeCode, filepath.Join(home, ".claude.json"), "mcpServers"},
		{Cursor, filepath.Join(home, ".cursor", "mcp.json"), "mcpServers"},
		{VSCode, filepath.Join(config, "Code", "User", "mcp.json"), "servers"},
		{VSCode, filepath.Join(home, "mcp-config.json"), "mcpServers"},
	} {
		t.Run(filepath.Base(tc.file), func(t *testing.T) {
			check := func(want Status) {
				t.Helper()
				if got, err := s.Check(t.Context(), tc.client); got != want || err != nil {
					t.Fatalf("Check = %v, %v, want %v", got, err, want)
				}
			}
			check(Missing)
			defer os.Remove(tc.file)
			put := func(entry string) {
				write(t, tc.file, `{"`+tc.key+`":{"other":42,"notes":`+entry+`}}`)
			}
			put(`{"command":"/Notes","args":["mcp"]}`)
			check(Configured)
			if err := s.Install(t.Context(), tc.client); err != nil {
				t.Fatal(err)
			}
			for _, entry := range []string{
				`{"command":"/Old/Notes","args":["mcp"]}`,
				`{"command":"/Notes","args":["other"]}`,
				`{"type":"http","url":"https://example.com/mcp"}`,
			} {
				put(entry)
				check(Different)
				if err := s.Install(t.Context(), tc.client); !errors.Is(err, ErrConflict) {
					t.Fatalf("Install = %v, want conflict", err)
				}
			}
			write(t, tc.file, "{")
			if err := s.Install(t.Context(), tc.client); err == nil {
				t.Fatal("ignored broken configuration")
			}
		})
	}
}

func TestCodex(t *testing.T) {
	s := Server{Name: "test", Command: "notes", Args: []string{"mcp"}}
	for _, tc := range []struct {
		list string
		want Status
	}{
		{`[{"name":"another"}]`, Missing},
		{`[{"name":"test","enabled":false,"transport":{"type":"stdio","command":"notes","args":["mcp"]}}]`, Disabled},
		{`[{"name":"test","enabled":true,"transport":{"type":"stdio","command":"notes","args":["mcp"]}}]`, Configured},
		{`[{"name":"test","enabled":true,"transport":{"type":"streamable_http"}}]`, Different},
	} {
		if got, err := s.codexStatus([]byte(tc.list)); got != tc.want || err != nil {
			t.Fatalf("codexStatus(%s) = %v, %v", tc.list, got, err)
		}
	}
}

func TestInstallCLI(t *testing.T) {
	home := desktop(t)
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the client")
	}
	t.Setenv("PATH", home)
	s := Server{Name: "notes", Command: "/Apps/My Notes", Args: []string{"mcp", "$HOME", "--test"}}
	for _, tc := range []struct {
		client Client
		bin    string
		prefix []string
	}{
		{Codex, "codex", []string{"mcp", "add"}},
		{ClaudeCode, "claude", []string{"mcp", "add", "--scope", "user"}},
	} {
		write(t, filepath.Join(home, tc.bin), `#!/bin/sh
if [ "$2" = list ]; then
    [ "$3" = --json ] || exit 1
    echo '[]'
else
    printf '%s\n' "$@" > "$HOME/args"
fi
`)
		cmd, err := cli(t.Context(), tc.bin)
		if err != nil || cmd.Path != filepath.Join(home, tc.bin) {
			t.Fatalf("expected the test CLI in %s, got %v, %v", home, cmd, err)
		}
		if err := s.Install(t.Context(), tc.client); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, "args"))
		if err != nil {
			t.Fatal(err)
		}
		want := append(tc.prefix, "notes", "--", "/Apps/My Notes", "mcp", "$HOME", "--test")
		if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); !slices.Equal(got, want) {
			t.Fatalf("%s got %q, want %q", tc.bin, got, want)
		}
	}
}

func TestConfigAndInstallLinks(t *testing.T) {
	s := Server{Name: "notes", Command: "/Apps/笔记 + & #", Args: []string{"mcp", "a?b=c", "+++"}}
	config, err := s.Config()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCPServers map[string]Server `json:"mcpServers"`
	}
	if err := json.Unmarshal(config, &doc); err != nil || s.match(launch{Server: doc.MCPServers[s.Name]}) != Configured {
		t.Fatalf("config = %s, %v", config, err)
	}
	cursor, err := url.Parse(s.installURL(Cursor))
	if err != nil || cursor.Scheme != "cursor" || cursor.Host != "anysphere.cursor-deeplink" || cursor.Path != "/mcp/install" || cursor.Query().Get("name") != s.Name {
		t.Fatalf("Cursor URL = %v, %v", cursor, err)
	}
	payload, err := base64.StdEncoding.DecodeString(cursor.Query().Get("config"))
	if err != nil {
		t.Fatal(err)
	}
	var cmd launch
	if err := json.Unmarshal(payload, &cmd); err != nil || s.match(cmd) != Configured {
		t.Fatalf("Cursor config = %s, %v", payload, err)
	}
	vs, err := url.PathUnescape(strings.TrimPrefix(s.installURL(VSCode), "vscode:mcp/install?"))
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Name string
		launch
	}
	if err := json.Unmarshal([]byte(vs), &entry); err != nil || entry.Name != s.Name || s.match(entry.launch) != Configured {
		t.Fatalf("VS Code config = %s, %v", vs, err)
	}
}

func TestInvalid(t *testing.T) {
	for _, s := range []Server{{}, {Name: "--url", Command: "notes"}, {Name: "a/b", Command: "notes"}, {Name: "test", Command: " "}, {Name: "test", Command: "notes", Args: []string{"a\x00b"}}} {
		if _, err := s.Config(); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := (Server{Name: "test", Command: "notes"}).Install(ctx, Codex); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Install = %v", err)
	}
}
