package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// runInteractive launches the interactive picker flow:
// discover gateways → pick gateway → list sessions → pick or create → attach.
// All prompts and menus print to stderr to keep stdout clean for terminal output.
func runInteractive(ctx context.Context, cfg *Config) error {
	// Step 1: Discover gateways.
	fmt.Fprintln(os.Stderr, "Discovering gateways on Tailscale network...")
	gateways, err := DiscoverGateways(ctx, cfg.GatewayPort)
	if err != nil {
		return fmt.Errorf("discovering gateways: %w", err)
	}

	if len(gateways) == 0 {
		fmt.Fprintln(os.Stderr, "No gateways found on the Tailscale network.")
		return nil
	}

	// Step 2: Select gateway.
	var gw Gateway
	if len(gateways) == 1 {
		gw = gateways[0]
		fmt.Fprintf(os.Stderr, "Found gateway: %s (%s)\n", gw.Hostname, gw.IP)
	} else {
		names := make([]string, len(gateways))
		for i, g := range gateways {
			names[i] = g.String()
		}
		idx, err := pickFromList("Select gateway:", names)
		if err != nil {
			return err
		}
		gw = gateways[idx]
	}

	// Step 3: List sessions.
	client := NewGatewayClient(gw, cfg.HumanJWTToken)
	sessions, err := client.ListSessions(ctx)
	if err != nil {
		return fmt.Errorf("listing sessions: %w", err)
	}

	// Step 4: Show session menu.
	items := make([]string, 0, len(sessions)+1)
	for _, s := range sessions {
		items = append(items, fmt.Sprintf("%s — %s (%s)", s.ID, s.Name, s.Status))
	}
	items = append(items, "Create new session")

	idx, err := pickFromList("Select session:", items)
	if err != nil {
		return err
	}

	var sessionID string

	if idx < len(sessions) {
		// User picked an existing session.
		sessionID = sessions[idx].ID
	} else {
		// User picked "Create new session".
		name := promptString("Session name", fmt.Sprintf("session-%d", len(sessions)+1))
		workdir := promptString("Working directory", ".")

		s, err := client.CreateSession(ctx, name, workdir)
		if err != nil {
			return fmt.Errorf("creating session: %w", err)
		}
		sessionID = s.ID
		fmt.Fprintf(os.Stderr, "Created session: %s\n", sessionID)
	}

	// Step 5: Attach.
	fmt.Fprintf(os.Stderr, "Attaching to %s on %s...\n", sessionID, gw.Hostname)
	return Attach(ctx, gw, cfg.HumanJWTToken, sessionID)
}

// pickFromList displays a numbered menu on stderr and reads the user's choice.
// Returns the 0-indexed selection. Re-prompts on invalid input (max 3 retries).
func pickFromList(prompt string, items []string) (int, error) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Fprintln(os.Stderr, prompt)
	for i, item := range items {
		fmt.Fprintf(os.Stderr, "  [%d] %s\n", i+1, item)
	}

	for retries := 0; retries < 3; retries++ {
		fmt.Fprint(os.Stderr, "> ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return 0, fmt.Errorf("reading input: %w", err)
		}

		n, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || n < 1 || n > len(items) {
			fmt.Fprintf(os.Stderr, "Invalid selection. Enter a number between 1 and %d.\n", len(items))
			continue
		}
		return n - 1, nil
	}

	return 0, fmt.Errorf("too many invalid attempts")
}

// promptString displays a prompt on stderr with an optional default value,
// reads a line from stdin, and returns the trimmed input (or default if empty).
func promptString(label, defaultVal string) string {
	reader := bufio.NewReader(os.Stdin)

	if defaultVal != "" {
		fmt.Fprintf(os.Stderr, "%s [%s]: ", label, defaultVal)
	} else {
		fmt.Fprintf(os.Stderr, "%s: ", label)
	}

	line, err := reader.ReadString('\n')
	if err != nil {
		return defaultVal
	}

	line = strings.TrimSpace(line)
	if line == "" {
		return defaultVal
	}
	return line
}
