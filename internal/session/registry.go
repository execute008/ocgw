package session

import "sync"

// Registry is a thread-safe in-memory store of session metadata.
// It is keyed by session ID (e.g. "s-a1b2c3"). Status is NOT cached —
// tmux is always the source of truth for session liveness.
type Registry struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

// NewRegistry creates an empty session registry.
func NewRegistry() *Registry {
	return &Registry{
		sessions: make(map[string]*Session),
	}
}

// Add inserts a session into the registry. If a session with the same ID
// already exists, it is silently overwritten.
func (r *Registry) Add(s *Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[s.ID] = s
}

// Get retrieves a session by ID. Returns the session and true if found,
// nil and false otherwise.
func (r *Registry) Get(id string) (*Session, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.sessions[id]
	return s, ok
}

// Remove deletes a session from the registry by ID. No-op if the session
// does not exist.
func (r *Registry) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, id)
}

// List returns a slice of all sessions in the registry.
// The order is non-deterministic.
func (r *Registry) List() []*Session {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]*Session, 0, len(r.sessions))
	for _, s := range r.sessions {
		result = append(result, s)
	}
	return result
}

// Count returns the number of sessions in the registry.
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.sessions)
}

// AddIfUnderLimit atomically checks the session count against maxSessions
// and adds the session only if the limit has not been reached.
// Returns true if the session was added, false if at capacity.
//
// This method holds the write lock across the count check and insertion
// to prevent the race condition where two concurrent requests both see
// count < max and both proceed (RESEARCH.md Pitfall 3).
func (r *Registry) AddIfUnderLimit(s *Session, maxSessions int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.sessions) >= maxSessions {
		return false
	}
	r.sessions[s.ID] = s
	return true
}
