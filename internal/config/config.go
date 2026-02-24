package config

import (
	"fmt"

	"github.com/BurntSushi/toml"
)

// Config holds all runtime configuration loaded from the TOML config file.
// All security-sensitive fields are required — no silent defaults for secrets.
type Config struct {
	ListenPort        int    `toml:"listen_port"`
	SocketPath        string `toml:"tmux_socket_path"`
	HumanJWTSecret    string `toml:"human_jwt_secret"`
	OpenclawToken     string `toml:"openclaw_token"`
	MaxSessions       int    `toml:"max_sessions"`
	FCMCredentialFile string `toml:"fcm_credential_file"`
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
	return &cfg, nil
}
