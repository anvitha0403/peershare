package auth

import (
	"context"
	"net/http"

	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/google/uuid"
)

const CookieName = "peershare_session"

// SessionResolver maps a session token to the user it belongs to.
type SessionResolver interface {
	ResolveSession(token string) (uuid.UUID, bool)
}

type ctxKey struct{}

// Require allows a request through only when it carries a live session cookie.
// The user ID is stored in the request context. Unauthenticated requests go to onUnauthorized.
func Require(resolver SessionResolver, onUnauthorized http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(CookieName)
			if err != nil {
				logger.Debug("auth: no session cookie on %s %s", r.Method, r.URL.Path)
				onUnauthorized(w, r)
				return
			}
			userID, ok := resolver.ResolveSession(cookie.Value)
			if !ok {
				logger.Info("auth: rejected invalid or expired session on %s %s", r.Method, r.URL.Path)
				onUnauthorized(w, r)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, userID)))
		})
	}
}

// UserIDFromContext returns the authenticated user's ID set by Require.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(ctxKey{}).(uuid.UUID)
	return id, ok
}

// SetSessionCookie writes the session token as an HttpOnly cookie.
func SetSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAgeSeconds int) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie expires the session cookie in the browser.
func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	SetSessionCookie(w, r, "", -1)
}
