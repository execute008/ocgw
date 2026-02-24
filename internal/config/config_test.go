package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTempConfig writes content to a temp TOML file and returns the path.
func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("writing temp config: %v", err)
	}
	return path
}

func TestLoadFile_ValidConfig(t *testing.T) {
	path := writeTempConfig(t, `
listen_port = 9090
tmux_socket_path = "/tmp/test.sock"
human_jwt_secret = "test-secret-abc"
openclaw_token = "test-token-xyz"
max_sessions = 5
`)
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.ListenPort != 9090 {
		t.Errorf("ListenPort = %d, want 9090", cfg.ListenPort)
	}
	if cfg.SocketPath != "/tmp/test.sock" {
		t.Errorf("SocketPath = %q, want /tmp/test.sock", cfg.SocketPath)
	}
	if cfg.HumanJWTSecret != "test-secret-abc" {
		t.Errorf("HumanJWTSecret = %q, want test-secret-abc", cfg.HumanJWTSecret)
	}
	if cfg.OpenclawToken != "test-token-xyz" {
		t.Errorf("OpenclawToken = %q, want test-token-xyz", cfg.OpenclawToken)
	}
	if cfg.MaxSessions != 5 {
		t.Errorf("MaxSessions = %d, want 5", cfg.MaxSessions)
	}
}

func TestLoadFile_Defaults(t *testing.T) {
	path := writeTempConfig(t, `
human_jwt_secret = "secret"
openclaw_token = "token"
`)
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.SocketPath != "/run/tmux-shared/opencode.sock" {
		t.Errorf("SocketPath default = %q, want /run/tmux-shared/opencode.sock", cfg.SocketPath)
	}
	if cfg.ListenPort != 8080 {
		t.Errorf("ListenPort default = %d, want 8080", cfg.ListenPort)
	}
	if cfg.MaxSessions != 10 {
		t.Errorf("MaxSessions default = %d, want 10", cfg.MaxSessions)
	}
}

func TestLoadFile_MissingJWTSecret(t *testing.T) {
	path := writeTempConfig(t, `
openclaw_token = "token"
`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for missing human_jwt_secret")
	}
	if !strings.Contains(err.Error(), "human_jwt_secret is required") {
		t.Errorf("error = %q, want to contain 'human_jwt_secret is required'", err.Error())
	}
}

func TestLoadFile_MissingOpenclawToken(t *testing.T) {
	path := writeTempConfig(t, `
human_jwt_secret = "secret"
`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for missing openclaw_token")
	}
	if !strings.Contains(err.Error(), "openclaw_token is required") {
		t.Errorf("error = %q, want to contain 'openclaw_token is required'", err.Error())
	}
}

func TestLoadFile_BothSecretsMissing(t *testing.T) {
	path := writeTempConfig(t, ``)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for empty config")
	}
	// First check hit should be human_jwt_secret
	if !strings.Contains(err.Error(), "human_jwt_secret is required") {
		t.Errorf("error = %q, want to contain 'human_jwt_secret is required'", err.Error())
	}
}

func TestLoadFile_UnknownKeys(t *testing.T) {
	path := writeTempConfig(t, `
human_jwt_secret = "secret"
openclaw_token = "token"
listn_port = 9090
`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for unknown config key (typo)")
	}
	if !strings.Contains(err.Error(), "unknown config keys") {
		t.Errorf("error = %q, want to contain 'unknown config keys'", err.Error())
	}
}

func TestLoadFile_FileNotFound(t *testing.T) {
	_, err := LoadFile("/nonexistent/path/config.toml")
	if err == nil {
		t.Fatal("expected error for non-existent file")
	}
}

func TestLoadFile_InvalidTOML(t *testing.T) {
	path := writeTempConfig(t, `not = valid = toml`)
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for invalid TOML syntax")
	}
}

func TestLoadFile_ZeroMaxSessions(t *testing.T) {
	path := writeTempConfig(t, `
human_jwt_secret = "secret"
openclaw_token = "token"
max_sessions = 0
`)
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	// When max_sessions = 0, default (10) is applied because code checks == 0
	if cfg.MaxSessions != 10 {
		t.Errorf("MaxSessions = %d, want 10 (default applied for zero value)", cfg.MaxSessions)
	}
}
