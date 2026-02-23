package auth

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

func RequireAuth(humanSecret, openclawToken string) func(http.Handler) http.Handler {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithExpirationRequired(),
	)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")

			// Check openclaw static token first (constant-time)
			if subtle.ConstantTimeCompare([]byte(tokenStr), []byte(openclawToken)) == 1 {
				ctx := WithPrincipal(r.Context(), Principal{Kind: KindOpenclaw, Permissions: OpenclawPermissions})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			// Attempt JWT (human token)
			token, err := parser.ParseWithClaims(tokenStr, &jwt.RegisteredClaims{},
				func(t *jwt.Token) (any, error) {
					return []byte(humanSecret), nil
				},
			)
			if err != nil || !token.Valid {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			ctx := WithPrincipal(r.Context(), Principal{Kind: KindHuman, Permissions: HumanPermissions})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
