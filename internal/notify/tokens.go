package notify

import (
	"log/slog"
	"sync"
)

// TokenStore is a thread-safe in-memory store mapping principal identifiers
// to FCM device tokens. In v1 there is typically one human user, but the
// store supports multiple principals for future extensibility.
type TokenStore struct {
	mu     sync.RWMutex
	tokens map[string]string // principalID → FCM device token
}

// NewTokenStore creates an empty token store.
func NewTokenStore() *TokenStore {
	return &TokenStore{
		tokens: make(map[string]string),
	}
}

// SetToken stores or replaces the FCM device token for the given principal.
func (ts *TokenStore) SetToken(principalID string, token string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.tokens[principalID] = token
	slog.Info("FCM token registered", "principal", principalID)
}

// GetToken returns the FCM device token for the given principal and whether
// it exists.
func (ts *TokenStore) GetToken(principalID string) (string, bool) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	tok, ok := ts.tokens[principalID]
	return tok, ok
}

// DeleteToken removes the FCM device token for the given principal.
func (ts *TokenStore) DeleteToken(principalID string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	delete(ts.tokens, principalID)
	slog.Info("FCM token deleted", "principal", principalID)
}

// GetAllTokens returns a copy of all stored principal → token mappings.
func (ts *TokenStore) GetAllTokens() map[string]string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	cp := make(map[string]string, len(ts.tokens))
	for k, v := range ts.tokens {
		cp[k] = v
	}
	return cp
}
