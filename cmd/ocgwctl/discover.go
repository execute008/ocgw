package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"tailscale.com/client/local"
)

// Gateway represents a discovered ocgw instance on the Tailscale network.
type Gateway struct {
	Hostname string
	IP       string
	Port     int
}

// String returns a human-readable representation of the gateway.
func (g Gateway) String() string {
	return fmt.Sprintf("%s (%s:%d)", g.Hostname, g.IP, g.Port)
}

// tailscaleNode holds the fields we need from both self and peer entries.
type tailscaleNode struct {
	Hostname string
	IP       string
}

// DiscoverGateways probes all online Tailscale nodes (including the local
// machine) for a running gateway by hitting their /healthz endpoint. Returns
// only nodes that respond HTTP 200 with body "ok".
func DiscoverGateways(ctx context.Context, port int) ([]Gateway, error) {
	var lc local.Client
	st, err := lc.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("querying Tailscale status: %w", err)
	}

	// Collect all nodes to probe: self + online peers.
	var nodes []tailscaleNode

	// Include self (the local machine).
	if st.Self != nil {
		for _, ip := range st.Self.TailscaleIPs {
			if ip.Is4() {
				nodes = append(nodes, tailscaleNode{
					Hostname: st.Self.HostName,
					IP:       ip.String(),
				})
				break
			}
		}
	}

	// Include online peers.
	for _, peer := range st.Peer {
		if !peer.Online {
			continue
		}
		for _, ip := range peer.TailscaleIPs {
			if ip.Is4() {
				nodes = append(nodes, tailscaleNode{
					Hostname: peer.HostName,
					IP:       ip.String(),
				})
				break
			}
		}
	}

	var (
		mu      sync.Mutex
		results []Gateway
		wg      sync.WaitGroup
		client  = &http.Client{Timeout: 1 * time.Second}
	)

	for _, node := range nodes {
		hostname := node.Hostname
		ip := node.IP

		wg.Add(1)
		go func() {
			defer wg.Done()

			url := fmt.Sprintf("http://%s:%d/healthz", ip, port)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return
			}

			resp, err := client.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				return
			}

			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return
			}

			if string(body) == "ok" {
				mu.Lock()
				results = append(results, Gateway{
					Hostname: hostname,
					IP:       ip,
					Port:     port,
				})
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	// Sort by hostname for stable output.
	sort.Slice(results, func(i, j int) bool {
		return results[i].Hostname < results[j].Hostname
	})

	return results, nil
}
