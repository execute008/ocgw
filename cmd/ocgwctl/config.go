package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config holds CLI client configuration loaded from config.toml.
type Config struct {
	HumanJWTToken string `toml:"human_jwt_token"`
	GatewayPort   int    `toml:"gateway_port"`
}

// configPath returns the default config file location: ~/.config/ocgwctl/config.toml
func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("determining config directory: %w", err)
	}
	return filepath.Join(dir, "ocgwctl", "config.toml"), nil
}

// LoadConfig loads configuration from disk. If the config file doesn't exist,
// it launches the first-run wizard to create one.
func LoadConfig() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}

	if _, err := os.Stat(path); os.IsNotExist(err) {
		return runFirstRunWizard(path)
	}

	var cfg Config
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, fmt.Errorf("loading config %s: %w", path, err)
	}

	if cfg.GatewayPort == 0 {
		cfg.GatewayPort = 8080
	}
	return &cfg, nil
}

// gatewayConfigPath is the well-known location of the gateway's config file.
const gatewayConfigPath = "/etc/ocgw/config.toml"

// gatewayJWTPath is the well-known location where the gateway saves its
// auto-generated human JWT token.
const gatewayJWTPath = "/etc/ocgw/human.jwt"

// tryReadGatewayJWT attempts to read the JWT token from the gateway's
// well-known file. Returns the token string or empty if unavailable.
func tryReadGatewayJWT() string {
	data, err := os.ReadFile(gatewayJWTPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// gatewayConfig is a minimal struct to read just the fields we need from
// the gateway's config without importing the full config package.
type gatewayConfig struct {
	AllowedWorkdirs []string `toml:"allowed_workdirs"`
}

// defaultWorkdir returns the first allowed_workdirs entry from the gateway's
// config, or falls back to cwd / home. Used as the default when creating
// new sessions interactively.
func defaultWorkdir() string {
	var gc gatewayConfig
	if _, err := toml.DecodeFile(gatewayConfigPath, &gc); err == nil && len(gc.AllowedWorkdirs) > 0 {
		return gc.AllowedWorkdirs[0]
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	home, _ := os.UserHomeDir()
	return home
}

// runFirstRunWizard prompts the user to create a config file on first run.
// If running on the same machine as the gateway, it auto-detects the JWT
// from /etc/ocgw/human.jwt. All prompts go to stderr.
func runFirstRunWizard(path string) (*Config, error) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Fprintln(os.Stderr, "Welcome to ocgwctl! Let's set up your configuration.")
	fmt.Fprintln(os.Stderr)

	// Try to auto-detect JWT from gateway's file.
	token := tryReadGatewayJWT()
	if token != "" {
		fmt.Fprintf(os.Stderr, "Found JWT token at %s\n", gatewayJWTPath)
	} else {
		// Prompt for JWT token (required).
		fmt.Fprint(os.Stderr, "Human JWT token (required): ")
		var err error
		token, err = reader.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("reading JWT token: %w", err)
		}
		token = strings.TrimSpace(token)
		if token == "" {
			return nil, fmt.Errorf("JWT token is required")
		}
	}

	// Gateway port (default 8080)
	fmt.Fprint(os.Stderr, "Gateway port [8080]: ")
	portStr, err := reader.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("reading gateway port: %w", err)
	}
	portStr = strings.TrimSpace(portStr)
	port := 8080
	if portStr != "" {
		port, err = strconv.Atoi(portStr)
		if err != nil {
			return nil, fmt.Errorf("invalid port number: %w", err)
		}
	}

	cfg := &Config{
		HumanJWTToken: token,
		GatewayPort:   port,
	}

	// Create parent directories with restricted permissions.
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("creating config directory %s: %w", dir, err)
	}

	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("creating config file %s: %w", path, err)
	}
	defer f.Close()

	if err := toml.NewEncoder(f).Encode(cfg); err != nil {
		return nil, fmt.Errorf("writing config: %w", err)
	}

	fmt.Fprintf(os.Stderr, "\nConfig saved to %s\n\n", path)
	return cfg, nil
}
