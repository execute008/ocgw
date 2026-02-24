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

// DiscoverGateways probes all online Tailscale peers for a running gateway
// by hitting their /healthz endpoint. Returns only peers that respond HTTP 200
// with body "ok".
func DiscoverGateways(ctx context.Context, port int) ([]Gateway, error) {
	var lc local.Client
	st, err := lc.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("querying Tailscale status: %w", err)
	}

	var (
		mu      sync.Mutex
		results []Gateway
		wg      sync.WaitGroup
		client  = &http.Client{Timeout: 1 * time.Second}
	)

	for _, peer := range st.Peer {
		if !peer.Online {
			continue
		}

		// Find first IPv4 address.
		var ipv4 string
		for _, ip := range peer.TailscaleIPs {
			if ip.Is4() {
				ipv4 = ip.String()
				break
			}
		}
		if ipv4 == "" {
			continue
		}

		hostname := peer.HostName
		ip := ipv4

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
