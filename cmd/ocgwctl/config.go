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

// runFirstRunWizard prompts the user to create a config file on first run.
// All prompts go to stderr so stdout stays clean for piping.
func runFirstRunWizard(path string) (*Config, error) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Fprintln(os.Stderr, "Welcome to ocgwctl! Let's set up your configuration.")
	fmt.Fprintln(os.Stderr)

	// JWT token (required)
	fmt.Fprint(os.Stderr, "Human JWT token (required): ")
	token, err := reader.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("reading JWT token: %w", err)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("JWT token is required")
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
