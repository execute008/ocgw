package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/execute008/ocgw/internal/session"
)

// GatewayClient is a thin HTTP client for the ocgw REST API.
type GatewayClient struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewGatewayClient creates a client targeting the given gateway with a Bearer token.
func NewGatewayClient(gw Gateway, token string) *GatewayClient {
	return &GatewayClient{
		baseURL: fmt.Sprintf("http://%s:%d", gw.IP, gw.Port),
		token:   token,
		client:  &http.Client{},
	}
}

// doRequest builds, sends, and returns an HTTP request with auth headers.
func (c *GatewayClient) doRequest(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshalling request body: %w", err)
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sending request: %w", err)
	}

	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	return resp, nil
}

// sessionsResponse matches the gateway's GET /sessions JSON shape.
type sessionsResponse struct {
	Sessions []session.SessionWithStatus `json:"sessions"`
}

// ListSessions returns all sessions from the gateway.
func (c *GatewayClient) ListSessions(ctx context.Context) ([]session.SessionWithStatus, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/sessions", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result sessionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding sessions response: %w", err)
	}
	return result.Sessions, nil
}

// createRequest matches the gateway's POST /sessions JSON body.
type createRequest struct {
	Name    string `json:"name"`
	Workdir string `json:"workdir"`
}

// CreateSession creates a new session on the gateway.
func (c *GatewayClient) CreateSession(ctx context.Context, name, workdir string) (*session.SessionWithStatus, error) {
	resp, err := c.doRequest(ctx, http.MethodPost, "/sessions", createRequest{
		Name:    name,
		Workdir: workdir,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var s session.SessionWithStatus
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return nil, fmt.Errorf("decoding create response: %w", err)
	}
	return &s, nil
}

// GetSession returns a single session by ID.
func (c *GatewayClient) GetSession(ctx context.Context, id string) (*session.SessionWithStatus, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/sessions/"+id, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var s session.SessionWithStatus
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return nil, fmt.Errorf("decoding session response: %w", err)
	}
	return &s, nil
}

// DeleteSession kills a session on the gateway.
func (c *GatewayClient) DeleteSession(ctx context.Context, id string) error {
	resp, err := c.doRequest(ctx, http.MethodDelete, "/sessions/"+id, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}
