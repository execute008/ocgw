package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"tailscale.com/client/local"

	"github.com/execute008/ocgw/internal/auth"
	"github.com/execute008/ocgw/internal/config"
	"github.com/execute008/ocgw/internal/events"
	"github.com/execute008/ocgw/internal/handler"
	"github.com/execute008/ocgw/internal/notify"
	"github.com/execute008/ocgw/internal/pty"
	"github.com/execute008/ocgw/internal/session"
)

func main() {
	configPath := flag.String("config", "/etc/ocgw/config.toml", "Path to TOML config file")
	flag.Parse()

	cfg, err := config.LoadFile(*configPath)
	if err != nil {
		slog.Error("failed to load config", "path", *configPath, "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tsIP, err := discoverTailscaleIP(ctx)
	if err != nil {
		slog.Error("Tailscale not available", "error", err)
		os.Exit(1)
	}

	// --- Startup lifecycle: executor, socket permissions, registry, rediscovery ---

	executor := session.NewExecutor(cfg.SocketPath)

	// Ensure socket permissions (tmux 3.6a resets to 0600 on every server start).
	// Log warning but continue if socket doesn't exist yet.
	if err := executor.EnsureSocketPermissions(); err != nil {
		slog.Warn("failed to chmod tmux socket (may not exist yet)", "path", cfg.SocketPath, "error", err)
	}

	registry := session.NewRegistry()

	// Rediscover existing tmux sessions (survives gateway restarts).
	existingIDs, err := executor.ListSessions(ctx)
	if err != nil {
		slog.Warn("failed to list tmux sessions for rediscovery", "error", err)
	}
	for _, name := range existingIDs {
		sess := &session.Session{
			ID:   name,
			Name: name,
		}
		registry.Add(sess)
		slog.Info("rediscovered session", "id", name)
	}

	detectStatus := func(ctx context.Context, sessionID string) session.Status {
		return session.DetectStatus(ctx, executor, sessionID)
	}
	sessionHandler := handler.NewSessionHandler(registry, executor, cfg.MaxSessions, detectStatus)

	sm := &streamerManager{streamers: make(map[string]*pty.Streamer)}
	streamHandler := handler.NewStreamHandler(registry, executor, sm)

	// --- Event system: bus, analyzer, handler ---
	eventBus := events.NewBus()
	analyzer := events.NewAnalyzer(registry, detectStatus, eventBus, 1*time.Second)
	analyzer.Start(ctx)
	eventHandler := handler.NewEventHandler(registry, eventBus)

	// --- FCM push notifications ---
	tokenStore := notify.NewTokenStore()
	notifier, err := notify.NewNotifier(ctx, cfg.FCMCredentialFile, tokenStore)
	if err != nil {
		slog.Error("failed to initialise FCM notifier", "error", err)
		os.Exit(1)
	}

	// Notification dispatcher goroutine: subscribes to event bus and sends
	// FCM push notifications only when no WebSocket client is watching.
	notifyCh := eventBus.Subscribe("fcm-notifier")
	go func() {
		for {
			select {
			case evt, ok := <-notifyCh:
				if !ok {
					return // channel closed (bus shutdown)
				}
				// Only send push for actionable events.
				switch evt.Event {
				case events.EventSessionNeedsInput, events.EventSessionCompleted, events.EventSessionExited:
				default:
					continue
				}
				// Skip if a WebSocket client is connected to this session.
				if sm.HasConnectedClients(evt.SessionID) {
					slog.Debug("skipping FCM notification (WS client connected)", "session", evt.SessionID, "event", evt.Event)
					continue
				}
				notifier.Send(ctx, evt)
			case <-ctx.Done():
				return
			}
		}
	}()

	tokenHandler := handler.NewTokenHandler(tokenStore)

	addr := net.JoinHostPort(tsIP, strconv.Itoa(cfg.ListenPort))
	slog.Info("starting ocgw", "addr", addr, "sessions_rediscovered", len(existingIDs))

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	// Public health check — no authentication required.
	r.Get("/healthz", healthzHandler)

	// Protected route group — all routes here require a valid token.
	// RequireAuth validates human JWT (HS256) or openclaw static token,
	// attaching a typed Principal to the request context.
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(cfg.HumanJWTSecret, cfg.OpenclawToken))

		// Probe endpoint: verifies auth enforcement and RequirePermission.
		// Returns 200 for any authenticated principal.
		r.Get("/probe", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("authenticated")) //nolint:errcheck
		})

		// Human-only probe: verifies that openclaw token returns 403.
		// Guarded by PermSendInput which openclaw does not hold.
		// Phase 2+ session routes will use the same pattern.
		r.With(auth.RequirePermission(auth.PermSendInput)).Get("/probe/human-only", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("human authenticated")) //nolint:errcheck
		})

		// Session lifecycle routes.
		r.With(auth.RequirePermission(auth.PermCreateSession)).Post("/sessions", sessionHandler.Create)
		r.With(auth.RequirePermission(auth.PermListSessions)).Get("/sessions", sessionHandler.List)
		r.With(auth.RequirePermission(auth.PermListSessions)).Get("/sessions/{id}", sessionHandler.Get)
		r.With(auth.RequirePermission(auth.PermStopSession)).Delete("/sessions/{id}", sessionHandler.Delete)

		// WebSocket PTY streaming route.
		// PermAttachSession allows both human and openclaw to connect.
		// PermSendInput is checked inside the handler for input messages only.
		r.With(auth.RequirePermission(auth.PermAttachSession)).Get("/sessions/{id}/stream", streamHandler.HandleStream)

		// WebSocket event stream route.
		// PermAttachSession allows both human and openclaw to receive events (read-only).
		r.With(auth.RequirePermission(auth.PermAttachSession)).Get("/sessions/{id}/events", eventHandler.HandleEventStream)

		// FCM device token registration route.
		// Any authenticated principal that can create sessions can register for push notifications.
		r.With(auth.RequirePermission(auth.PermCreateSession)).Post("/device-tokens", tokenHandler.RegisterToken)
	})

	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	// Start server in background goroutine.
	serverErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	// Wait for shutdown signal or server error.
	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received, stopping server")
	case err := <-serverErr:
		slog.Error("server error", "error", err)
		os.Exit(1)
	}

	// Stop event analyzer before closing the bus (analyzer publishes to bus).
	analyzer.Stop()
	eventBus.Unsubscribe("fcm-notifier")
	eventBus.Close()

	// Stop all PTY streamers before shutting down the HTTP server.
	sm.mu.Lock()
	for id, s := range sm.streamers {
		s.Stop()
		slog.Info("stopped PTY streamer", "session", id)
	}
	sm.mu.Unlock()

	// Graceful shutdown: allow in-flight requests to complete.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	slog.Info("server stopped")
}

// streamerManager manages per-session PTY streamers. It implements
// handler.PTYStreamerManager, lazily creating streamers on first connection.
type streamerManager struct {
	mu        sync.Mutex
	streamers map[string]*pty.Streamer
}

// GetOrStartStreamer returns an existing PTY streamer for the session, or
// creates and starts a new one reading from ptsPath. The returned
// streamerSession satisfies handler.PTYSubscription.
func (sm *streamerManager) GetOrStartStreamer(_ context.Context, sessionID, ptsPath string) (handler.PTYSubscription, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if s, ok := sm.streamers[sessionID]; ok && s.IsRunning() {
		return &streamerSession{s: s}, nil
	}

	s := pty.NewStreamer(sessionID)
	if err := s.Start(ptsPath); err != nil {
		return nil, fmt.Errorf("start PTY streamer for %s: %w", sessionID, err)
	}
	sm.streamers[sessionID] = s
	slog.Info("started PTY streamer", "session", sessionID, "pts", ptsPath)
	return &streamerSession{s: s}, nil
}

// HasConnectedClients returns true if any WebSocket client is subscribed to
// the PTY streamer for the given session. Used by the FCM notification
// dispatcher to suppress push notifications when a client is already watching.
func (sm *streamerManager) HasConnectedClients(sessionID string) bool {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	s, ok := sm.streamers[sessionID]
	if !ok {
		return false
	}
	return s.SubscriberCount() > 0
}

// streamerSession wraps a *pty.Streamer to satisfy handler.PTYSubscription.
// It bridges the Streamer's Subscribe(*Subscriber) API to the handler's
// Subscribe(id, closeSlow) <-chan []byte API.
type streamerSession struct {
	s *pty.Streamer
}

func (ss *streamerSession) Subscribe(id string, closeSlow func()) <-chan []byte {
	sub := pty.NewSubscriber(id, closeSlow)
	ss.s.Subscribe(sub)
	return sub.C()
}

func (ss *streamerSession) Unsubscribe(id string) {
	ss.s.Unsubscribe(id)
}

// discoverTailscaleIP queries the local Tailscale daemon for its IPv4 address.
// Returns an error if Tailscale is not running or no IPv4 address is assigned.
func discoverTailscaleIP(ctx context.Context) (string, error) {
	var lc local.Client
	st, err := lc.Status(ctx)
	if err != nil {
		return "", fmt.Errorf("querying Tailscale status: %w", err)
	}
	if st.BackendState != "Running" {
		return "", fmt.Errorf("Tailscale is not running (state: %s)", st.BackendState)
	}
	for _, ip := range st.TailscaleIPs {
		if ip.Is4() {
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("no Tailscale IPv4 address found")
}

// healthzHandler returns HTTP 200 with body "ok" for health checks.
func healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok")) //nolint:errcheck
}
