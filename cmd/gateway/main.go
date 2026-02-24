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
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/golang-jwt/jwt/v5"
	"tailscale.com/client/local"

	"github.com/execute008/ocgw/internal/auth"
	"github.com/execute008/ocgw/internal/config"
	"github.com/execute008/ocgw/internal/events"
	"github.com/execute008/ocgw/internal/handler"
	"github.com/execute008/ocgw/internal/notify"
	"github.com/execute008/ocgw/internal/pty"
	"github.com/execute008/ocgw/internal/session"
)

const defaultConfigPath = "/etc/ocgw/config.toml"

func main() {
	// Subcommand routing: check first non-flag argument before flag.Parse().
	// "token" subcommand generates a new human JWT and exits.
	// No subcommand (or "serve") starts the daemon.
	if len(os.Args) > 1 && os.Args[1] == "token" {
		cmdToken(os.Args[2:])
		return
	}

	configPath := flag.String("config", defaultConfigPath, "Path to TOML config file")
	flag.Parse()

	cfg, err := loadOrBootstrap(*configPath)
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
	executor.SetAccessUsers(cfg.TmuxAccessUsers)

	// Ensure socket permissions (tmux 3.6a resets to 0600 on every server start).
	// If the socket doesn't exist yet, log a warning and continue (tmux server
	// may start later). If it exists but chmod fails (e.g., owned by different
	// user), this is fatal — the gateway cannot create or manage sessions.
	if err := executor.EnsureSocketPermissions(); err != nil {
		if os.IsNotExist(err) {
			slog.Warn("tmux socket not found (server may not be running yet)", "path", cfg.SocketPath)
		} else {
			slog.Error("tmux socket exists but is inaccessible — fix permissions before starting gateway", "path", cfg.SocketPath, "error", err)
			os.Exit(1)
		}
	}

	// Set tmux prefix to Ctrl+\ so it doesn't conflict with opencode's TUI
	// (opencode captures Ctrl+B, making the default tmux prefix unusable).
	if err := executor.ConfigurePrefix(ctx); err != nil {
		slog.Warn("failed to configure tmux prefix", "error", err)
	}

	// Grant tmux server-access to configured users. tmux 3.6a maintains an
	// access list — only the server owner and root can connect by default.
	// Cross-user access (e.g. openclaw attaching via tmux) requires an
	// explicit `server-access -a <user>` call. This is idempotent.
	for _, user := range cfg.TmuxAccessUsers {
		if err := executor.GrantAccess(ctx, user); err != nil {
			slog.Warn("failed to grant tmux access", "user", user, "error", err)
		} else {
			slog.Info("granted tmux server access", "user", user)
		}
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
	sessionHandler := handler.NewSessionHandler(registry, executor, cfg.MaxSessions, detectStatus, cfg.IsWorkdirAllowed)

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

// loadOrBootstrap loads the config file, or bootstraps a new one if it doesn't
// exist. On bootstrap, it also generates and saves the initial human JWT token.
func loadOrBootstrap(path string) (*config.Config, error) {
	if _, err := os.Stat(path); err == nil {
		return config.LoadFile(path)
	}

	slog.Info("config file not found, bootstrapping", "path", path)
	cfg, err := config.Bootstrap(path)
	if err != nil {
		return nil, fmt.Errorf("bootstrapping config: %w", err)
	}
	slog.Info("config bootstrapped", "path", path)

	// Generate and save the initial human JWT.
	tokenStr, expiry, err := generateHumanJWT(cfg.HumanJWTSecret, 30*24*time.Hour)
	if err != nil {
		slog.Warn("failed to generate initial human JWT", "error", err)
		return cfg, nil // config is valid, JWT generation is best-effort
	}

	jwtPath := filepath.Join(filepath.Dir(path), "human.jwt")
	if err := os.WriteFile(jwtPath, []byte(tokenStr), 0600); err != nil {
		slog.Warn("failed to save human JWT", "path", jwtPath, "error", err)
	} else {
		slog.Info("human JWT saved", "path", jwtPath, "expires", expiry.Format(time.RFC3339))
	}

	fmt.Println(tokenStr)
	return cfg, nil
}

// cmdToken handles the "gateway token" subcommand. It loads the config,
// generates a new 30-day human JWT, prints it to stdout, and saves it
// alongside the config file.
func cmdToken(args []string) {
	fs := flag.NewFlagSet("token", flag.ExitOnError)
	cfgPath := fs.String("config", defaultConfigPath, "Path to TOML config file")
	duration := fs.Duration("duration", 30*24*time.Hour, "Token validity duration (e.g. 720h for 30 days)")
	fs.Parse(args)

	cfg, err := config.LoadFile(*cfgPath)
	if err != nil {
		slog.Error("failed to load config", "path", *cfgPath, "error", err)
		os.Exit(1)
	}

	tokenStr, expiry, err := generateHumanJWT(cfg.HumanJWTSecret, *duration)
	if err != nil {
		slog.Error("failed to generate JWT", "error", err)
		os.Exit(1)
	}

	jwtPath := filepath.Join(filepath.Dir(*cfgPath), "human.jwt")
	if err := os.WriteFile(jwtPath, []byte(tokenStr), 0600); err != nil {
		slog.Warn("failed to save JWT to file", "path", jwtPath, "error", err)
	} else {
		fmt.Fprintf(os.Stderr, "Token saved to %s (expires %s)\n", jwtPath, expiry.Format(time.RFC3339))
	}

	fmt.Println(tokenStr)
}

// generateHumanJWT creates an HS256-signed JWT with standard claims.
// Returns the signed token string and the expiry time.
func generateHumanJWT(secret string, validity time.Duration) (string, time.Time, error) {
	now := time.Now()
	expiry := now.Add(validity)

	claims := jwt.RegisteredClaims{
		Subject:   "exe008",
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(expiry),
		Issuer:    "ocgw",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, err := token.SignedString([]byte(secret))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("signing JWT: %w", err)
	}
	return tokenStr, expiry, nil
}
