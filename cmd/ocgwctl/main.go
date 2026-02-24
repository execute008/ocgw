package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	args := os.Args[1:]
	if len(args) == 0 {
		// Interactive mode — implemented in Task 2.
		cfg, err := LoadConfig()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if err := runInteractive(ctx, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	switch args[0] {
	case "discover":
		cmdDiscover(ctx, args[1:])
	case "sessions":
		cmdSessions(ctx, args[1:])
	case "new":
		cmdNew(ctx, args[1:])
	case "attach":
		cmdAttach(ctx, args[1:])
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", args[0])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `ocgwctl — opencode gateway CLI client

Usage:
  ocgwctl                           Interactive mode (discover → pick → attach)
  ocgwctl discover                  List online gateways on the Tailscale network
  ocgwctl sessions [--gateway IP]   List sessions on a gateway
  ocgwctl new --name NAME [--workdir PATH] [--gateway IP]
                                   Create a new session
  ocgwctl attach SESSION_ID [--gateway IP]
                                   Attach to a session (raw terminal mode)
  ocgwctl help                      Show this help message

Configuration:
  First run will prompt for JWT token and gateway port.
  Config stored at ~/.config/ocgwctl/config.toml`)
}

func cmdDiscover(ctx context.Context, _ []string) {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	gateways, err := DiscoverGateways(ctx, cfg.GatewayPort)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error discovering gateways: %v\n", err)
		os.Exit(1)
	}

	if len(gateways) == 0 {
		fmt.Fprintln(os.Stderr, "No gateways found on the Tailscale network.")
		return
	}

	fmt.Printf("%-30s %-20s %s\n", "HOSTNAME", "IP", "PORT")
	for _, gw := range gateways {
		fmt.Printf("%-30s %-20s %d\n", gw.Hostname, gw.IP, gw.Port)
	}
}

func cmdSessions(ctx context.Context, args []string) {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	gatewayFlag := parseFlag(args, "--gateway")
	gw, err := resolveGateway(ctx, cfg, gatewayFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	client := NewGatewayClient(*gw, cfg.HumanJWTToken)
	sessions, err := client.ListSessions(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error listing sessions: %v\n", err)
		os.Exit(1)
	}

	if len(sessions) == 0 {
		fmt.Fprintln(os.Stderr, "No sessions found.")
		return
	}

	fmt.Printf("%-12s %-20s %-15s %s\n", "ID", "NAME", "STATUS", "CREATED")
	for _, s := range sessions {
		fmt.Printf("%-12s %-20s %-15s %s\n", s.ID, s.Name, s.Status, s.CreatedAt.Format(time.RFC3339))
	}
}

func cmdNew(ctx context.Context, args []string) {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	name := parseFlag(args, "--name")
	if name == "" {
		fmt.Fprintln(os.Stderr, "Error: --name is required")
		os.Exit(1)
	}

	workdir := parseFlag(args, "--workdir")
	if workdir == "" {
		workdir = defaultWorkdir()
	}

	gatewayFlag := parseFlag(args, "--gateway")
	gw, err := resolveGateway(ctx, cfg, gatewayFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	client := NewGatewayClient(*gw, cfg.HumanJWTToken)
	s, err := client.CreateSession(ctx, name, workdir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating session: %v\n", err)
		os.Exit(1)
	}

	data, _ := json.MarshalIndent(s, "", "  ")
	fmt.Println(string(data))
}

func cmdAttach(ctx context.Context, args []string) {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintln(os.Stderr, "Error: session ID is required")
		fmt.Fprintln(os.Stderr, "Usage: ocgwctl attach SESSION_ID [--gateway IP]")
		os.Exit(1)
	}

	sessionID := args[0]
	gatewayFlag := parseFlag(args[1:], "--gateway")
	gw, err := resolveGateway(ctx, cfg, gatewayFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if err := Attach(ctx, *gw, cfg.HumanJWTToken, sessionID); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// parseFlag extracts the value of a --flag from args. Returns "" if not found.
func parseFlag(args []string, flag string) string {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// resolveGateway determines which gateway to target. If flagValue is given,
// it probes that specific host. Otherwise, it discovers all gateways and
// returns the single result (or errors if zero or multiple found).
func resolveGateway(ctx context.Context, cfg *Config, flagValue string) (*Gateway, error) {
	if flagValue != "" {
		// Probe specific host to verify it's a gateway.
		gw := Gateway{
			Hostname: flagValue,
			IP:       flagValue,
			Port:     cfg.GatewayPort,
		}

		url := fmt.Sprintf("http://%s:%d/healthz", gw.IP, gw.Port)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, fmt.Errorf("creating probe request: %w", err)
		}

		client := &http.Client{Timeout: 2 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("gateway at %s is not responding: %w", flagValue, err)
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("gateway at %s returned status %d", flagValue, resp.StatusCode)
		}

		return &gw, nil
	}

	// Discover all gateways.
	gateways, err := DiscoverGateways(ctx, cfg.GatewayPort)
	if err != nil {
		return nil, fmt.Errorf("discovering gateways: %w", err)
	}

	switch len(gateways) {
	case 0:
		return nil, fmt.Errorf("no gateways found on the Tailscale network")
	case 1:
		return &gateways[0], nil
	default:
		names := make([]string, len(gateways))
		for i, gw := range gateways {
			names[i] = gw.String()
		}
		return nil, fmt.Errorf("multiple gateways found (%v); use --gateway to specify one", names)
	}
}
