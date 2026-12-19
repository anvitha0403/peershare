package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/anvitha0403/peershare/auth"
	"github.com/anvitha0403/peershare/services"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/response"
)

const accountBodyLimit = 1 << 14

// LoginHandler checks form credentials, sets the session cookie, and tells the page where to go.
func (h *Handlers) LoginHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "invalid form")
		return
	}
	token, err := h.services.Login(r.PostFormValue("username"), r.PostFormValue("password"))
	if errors.Is(err, services.ErrInvalidCredentials) {
		response.ApplicationJsonError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err != nil {
		logger.Error("login failed: %v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "could not log in")
		return
	}
	auth.SetSessionCookie(w, r, token, int(services.SessionLifetime.Seconds()))
	response.ApplicationJson(w, http.StatusOK, map[string]any{"success": true, "redirect": "/dashboard"})
}

// RegisterHandler creates an account from a JSON body. Users then sign in on the login page.
func (h *Handlers) RegisterHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, accountBodyLimit)).Decode(&body); err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	_, err := h.services.Register(body.Username, body.Password)
	switch {
	case err == nil:
		response.ApplicationJson(w, http.StatusCreated, map[string]any{"success": true, "redirect": "/login"})
	case errors.Is(err, services.ErrInvalidInput):
		response.ApplicationJsonError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, services.ErrUsernameTaken):
		response.ApplicationJsonError(w, http.StatusConflict, err.Error())
	default:
		logger.Error("register failed: %v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "could not create account")
	}
}

// LogoutHandler ends the current session and clears its cookie.
func (h *Handlers) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.CookieName); err == nil {
		if err := h.services.Logout(cookie.Value); err != nil {
			logger.Error("logout failed: %v", err)
		}
	}
	auth.ClearSessionCookie(w, r)
	response.ApplicationJson(w, http.StatusOK, map[string]any{"success": true, "redirect": "/login"})
}
