package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

type fakeResolver map[string]uuid.UUID

func (f fakeResolver) ResolveSession(token string) (uuid.UUID, bool) {
	id, ok := f[token]
	return id, ok
}

func TestRequireRejectsMissingOrUnknownSession(t *testing.T) {
	resolver := fakeResolver{"good": uuid.New()}
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })
	guarded := Require(resolver, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})(next)

	for name, cookie := range map[string]*http.Cookie{
		"no cookie":      nil,
		"unknown token": {Name: CookieName, Value: "bad"},
	} {
		reached = false
		req := httptest.NewRequest(http.MethodGet, "/rootfilesandfolders", nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || reached {
			t.Errorf("%s: status = %d, reached = %v; want 401 and not reached", name, rec.Code, reached)
		}
	}
}

func TestRequireStoresUserIDForValidSession(t *testing.T) {
	want := uuid.New()
	resolver := fakeResolver{"good": want}
	var got uuid.UUID
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := UserIDFromContext(r.Context())
		if !ok {
			t.Error("user ID missing from context")
		}
		got = id
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "good"})
	Require(resolver, nil)(next).ServeHTTP(httptest.NewRecorder(), req)

	if got != want {
		t.Errorf("user ID = %v, want %v", got, want)
	}
}
