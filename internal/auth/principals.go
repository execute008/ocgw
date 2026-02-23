package auth

import (
	"context"
)

// PrincipalKind distinguishes the two authorized identities.
type PrincipalKind int

const (
	KindHuman    PrincipalKind = iota // Human user authenticating via JWT
	KindOpenclaw                      // openclaw service authenticating via static token
)

// Permission is a named capability string.
type Permission string

const (
	PermCreateSession Permission = "session:create"
	PermListSessions  Permission = "session:list"
	PermAttachSession Permission = "session:attach"
	PermStopSession   Permission = "session:stop"
	PermSendInput     Permission = "session:input" // human-only — openclaw cannot send keystrokes
)

// HumanPermissions — full access for the human user.
var HumanPermissions = []Permission{
	PermCreateSession,
	PermListSessions,
	PermAttachSession,
	PermStopSession,
	PermSendInput,
}

// OpenclawPermissions — read/create only; cannot send keystrokes to sessions.
var OpenclawPermissions = []Permission{
	PermCreateSession,
	PermListSessions,
	PermAttachSession,
}

// Principal represents an authenticated identity with its permission set.
// Always use this type — never collapse authentication to a boolean.
type Principal struct {
	Kind        PrincipalKind
	Permissions []Permission
}

// Can returns true if the principal holds the given permission.
func (p Principal) Can(perm Permission) bool {
	for _, pp := range p.Permissions {
		if pp == perm {
			return true
		}
	}
	return false
}

// contextKey is unexported to prevent collisions with other packages using context.WithValue.
type contextKey struct{}

var principalCtxKey = contextKey{}

// WithPrincipal returns a new context carrying the given principal.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey, p)
}

// PrincipalFromCtx extracts the Principal from context.
// Returns (principal, true) if present, (zero Principal, false) if not set.
func PrincipalFromCtx(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalCtxKey).(Principal)
	return p, ok
}
