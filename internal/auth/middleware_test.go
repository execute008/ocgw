package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testJWTSecret    = "test-jwt-secret-key-32bytes!!"
	testOpenclawToken = "test-openclaw-token-xyz"
)

// makeJWT creates a HS256 JWT signed with the given secret and expiry.
func makeJWT(secret string, expiry time.Time) string {
	claims := &jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(expiry),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := token.SignedString([]byte(secret))
	if err != nil {
		panic("makeJWT: " + err.Error())
	}
	return s
}

type handlerRecorder struct {
	called    bool
	principal Principal
	hasPrinc  bool
}

func (h *handlerRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.called = true
	h.principal, h.hasPrinc = PrincipalFromCtx(r.Context())
	w.WriteHeader(http.StatusOK)
}

func newRecorder() *handlerRecorder {
	return &handlerRecorder{}
}

func TestRequireAuth_ValidJWT(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	token := makeJWT(testJWTSecret, time.Now().Add(time.Hour))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if !rec.called {
		t.Fatal("handler should have been called for valid JWT")
	}
	if !rec.hasPrinc {
		t.Fatal("principal should be present in context")
	}
	if rec.principal.Kind != KindHuman {
		t.Errorf("Kind = %v, want KindHuman", rec.principal.Kind)
	}
	if len(rec.principal.Permissions) != len(HumanPermissions) {
		t.Errorf("Permissions length = %d, want %d", len(rec.principal.Permissions), len(HumanPermissions))
	}
}

func TestRequireAuth_ExpiredJWT(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	token := makeJWT(testJWTSecret, time.Now().Add(-time.Hour))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called for expired JWT")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestRequireAuth_InvalidSecret(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	token := makeJWT("wrong-secret-key-32bytes!!!!!!", time.Now().Add(time.Hour))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called for JWT signed with wrong secret")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestRequireAuth_ValidOpenclawToken(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if !rec.called {
		t.Fatal("handler should have been called for valid openclaw token")
	}
	if !rec.hasPrinc {
		t.Fatal("principal should be present in context")
	}
	if rec.principal.Kind != KindOpenclaw {
		t.Errorf("Kind = %v, want KindOpenclaw", rec.principal.Kind)
	}
	if len(rec.principal.Permissions) != len(OpenclawPermissions) {
		t.Errorf("Permissions length = %d, want %d", len(rec.principal.Permissions), len(OpenclawPermissions))
	}
}

func TestRequireAuth_NoAuthHeader(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called without auth header")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestRequireAuth_MalformedHeader(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called for non-Bearer auth")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestRequireAuth_EmptyBearer(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer ")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called for empty bearer token")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestRequireAuth_OpenclawCheckedFirst(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+testOpenclawToken)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if !rec.called {
		t.Fatal("handler should have been called")
	}
	if rec.principal.Kind != KindOpenclaw {
		t.Errorf("Kind = %v, want KindOpenclaw (openclaw token should be matched first)", rec.principal.Kind)
	}
}

func TestRequireAuth_JWTWrongAlgorithm(t *testing.T) {
	middleware := RequireAuth(testJWTSecret, testOpenclawToken)
	rec := newRecorder()
	handler := middleware(rec)

	// Create an unsigned JWT using "none" algorithm
	claims := &jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	s, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("creating none-signed JWT: %v", err)
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+s)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if rec.called {
		t.Error("handler should NOT have been called for JWT with 'none' algorithm")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}
