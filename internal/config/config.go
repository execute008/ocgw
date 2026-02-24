package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config holds all runtime configuration loaded from the TOML config file.
// All security-sensitive fields are required — no silent defaults for secrets.
type Config struct {
	ListenPort        int      `toml:"listen_port"`
	SocketPath        string   `toml:"tmux_socket_path"`
	HumanJWTSecret    string   `toml:"human_jwt_secret"`
	OpenclawToken     string   `toml:"openclaw_token"`
	MaxSessions       int      `toml:"max_sessions"`
	FCMCredentialFile string   `toml:"fcm_credential_file"`
	AllowedWorkdirs   []string `toml:"allowed_workdirs"`
	TmuxAccessUsers   []string `toml:"tmux_access_users"`
}

// IsWorkdirAllowed checks whether the given absolute path falls under one of
// the configured allowed_workdirs prefixes. Returns true if allowed_workdirs
// is empty (no restriction). The path must be absolute.
func (c *Config) IsWorkdirAllowed(path string) bool {
	if len(c.AllowedWorkdirs) == 0 {
		return true // no restriction configured
	}
	// Clean the path to prevent traversal tricks.
	path = filepath.Clean(path)
	for _, allowed := range c.AllowedWorkdirs {
		allowed = filepath.Clean(allowed)
		if path == allowed || strings.HasPrefix(path, allowed+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// LoadFile reads and parses the TOML config file at path.
// It returns an error if the file is missing, has syntax errors,
// contains unknown keys (typo detection), or is missing required fields.
func LoadFile(path string) (*Config, error) {
	var cfg Config
	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return nil, fmt.Errorf("loading config %s: %w", path, err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return nil, fmt.Errorf("unknown config keys (possible typo): %v", keys)
	}
	if cfg.HumanJWTSecret == "" {
		return nil, fmt.Errorf("human_jwt_secret is required in config")
	}
	if cfg.OpenclawToken == "" {
		return nil, fmt.Errorf("openclaw_token is required in config")
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = "/run/tmux-shared/opencode.sock"
	}
	if cfg.ListenPort == 0 {
		cfg.ListenPort = 8080
	}
	if cfg.MaxSessions == 0 {
		cfg.MaxSessions = 10
	}
	// Clean all allowed workdir paths.
	for i, dir := range cfg.AllowedWorkdirs {
		cfg.AllowedWorkdirs[i] = filepath.Clean(dir)
	}
	return &cfg, nil
}

// Bootstrap creates a new config file at path with auto-generated secrets.
// It generates cryptographically random values for human_jwt_secret and
// openclaw_token, sets sensible defaults for all other fields, and writes
// the file. The parent directory is created with mode 0700 if needed.
// Returns the generated config.
func Bootstrap(path string) (*Config, error) {
	secret, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("generating human_jwt_secret: %w", err)
	}
	token, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("generating openclaw_token: %w", err)
	}

	cfg := &Config{
		ListenPort:      8080,
		SocketPath:      "/run/tmux-shared/opencode.sock",
		HumanJWTSecret:  secret,
		OpenclawToken:   token,
		MaxSessions:     10,
		AllowedWorkdirs: []string{"/mnt/7h3h04rd/projects"},
		TmuxAccessUsers: []string{"openclaw"},
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("creating config directory %s: %w", dir, err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("creating config file %s: %w", path, err)
	}
	defer f.Close()

	if err := toml.NewEncoder(f).Encode(cfg); err != nil {
		return nil, fmt.Errorf("writing config: %w", err)
	}

	return cfg, nil
}

// randomHex generates n cryptographically random bytes and returns them
// as a hex-encoded string.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
