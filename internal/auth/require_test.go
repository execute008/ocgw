package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequirePermission_HasPermission(t *testing.T) {
	p := Principal{Kind: KindHuman, Permissions: HumanPermissions}
	middleware := RequirePermission(PermCreateSession)

	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(WithPrincipal(req.Context(), p))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if !rec.called {
		t.Error("handler should have been called when principal has permission")
	}
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestRequirePermission_LacksPermission(t *testing.T) {
	p := Principal{Kind: KindOpenclaw, Permissions: OpenclawPermissions}
	middleware := RequirePermission(PermStopSession)

	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(WithPrincipal(req.Context(), p))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called when principal lacks permission")
	}
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", w.Code)
	}
}

func TestRequirePermission_NoPrincipal(t *testing.T) {
	middleware := RequirePermission(PermCreateSession)

	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called with no principal in context")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestRequirePermission_Integration(t *testing.T) {
	authMW := RequireAuth(testJWTSecret, testOpenclawToken)
	permMW := RequirePermission(PermStopSession)

	// Openclaw token + PermStopSession → 403
	t.Run("openclaw_denied_stop", func(t *testing.T) {
		rec := newRecorder()
		handler := authMW(permMW(rec))

		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if rec.called {
			t.Error("handler should NOT have been called — openclaw lacks PermStopSession")
		}
		if w.Code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", w.Code)
		}
	})

	// Valid JWT + PermStopSession → 200
	t.Run("human_allowed_stop", func(t *testing.T) {
		rec := newRecorder()
		handler := authMW(permMW(rec))

		token := makeJWT(testJWTSecret, time.Now().Add(time.Hour))
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if !rec.called {
			t.Error("handler should have been called — human has PermStopSession")
		}
		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
	})
}
