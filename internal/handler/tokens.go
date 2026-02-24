package handler

import (
	"encoding/json"
	"net/http"

	"github.com/execute008/ocgw/internal/auth"
)

// TokenHandler handles FCM device token registration requests.
type TokenHandler struct {
	tokens TokenManager
}

// NewTokenHandler creates a new TokenHandler.
func NewTokenHandler(tokens TokenManager) *TokenHandler {
	return &TokenHandler{tokens: tokens}
}

// tokenRequest is the JSON body for POST /device-tokens.
type tokenRequest struct {
	Token string `json:"token"`
}

// RegisterToken handles POST /device-tokens — stores the FCM device token
// for the authenticated principal. Returns 204 No Content on success.
func (h *TokenHandler) RegisterToken(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}

	principal, ok := auth.PrincipalFromCtx(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "no principal in context")
		return
	}

	// Derive a principalID from the principal kind.
	var principalID string
	switch principal.Kind {
	case auth.KindHuman:
		principalID = "human"
	case auth.KindOpenclaw:
		principalID = "openclaw"
	default:
		principalID = "unknown"
	}

	h.tokens.SetToken(principalID, req.Token)
	w.WriteHeader(http.StatusNoContent)
}
