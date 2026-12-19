package services

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anvitha0403/peershare/model"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/path"
	"github.com/anvitha0403/peershare/utils/security"
	"github.com/google/uuid"
)

// SessionLifetime is how long a login stays valid.
const SessionLifetime = 7 * 24 * time.Hour

var (
	ErrUsernameTaken      = errors.New("username is already taken")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrInvalidInput       = errors.New("username must be 3-32 characters and password at least 8")
)

// Register creates a user with an empty home folder. Its ID doubles as the owner key.
func (s *Service) Register(username, password string) (*model.User, error) {
	username = strings.TrimSpace(username)
	logger.Info("register requested for username %q", username)
	if len(username) < 3 || len(username) > 32 || len(password) < 8 {
		logger.Warn("register rejected for %q: input failed validation", username)
		return nil, ErrInvalidInput
	}

	if _, err := s.repository.GetUserByUsername(username); err == nil {
		logger.Warn("register rejected for %q: username already taken", username)
		return nil, ErrUsernameTaken
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("could not check username: %w", err)
	}

	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("could not hash password: %w", err)
	}

	now := time.Now()
	user := &model.User{ID: uuid.New(), Username: username, PasswordHash: hash, CreatedAt: now}
	home := &model.Folder{ID: user.ID, Name: "Root", CreatedAt: now, OwnerID: user.ID}

	if s.IsCloud() {
		home.Path = user.ID.String()
	} else {
		filesPath, err := path.GetFilesPath()
		if err != nil {
			return nil, fmt.Errorf("could not resolve files path: %w", err)
		}
		home.Path = filepath.Join(filesPath, "Root", user.ID.String())
		if err := os.MkdirAll(home.Path, 0o755); err != nil {
			return nil, fmt.Errorf("could not create home folder: %w", err)
		}
	}

	if err := s.repository.CreateUser(user, home); err != nil {
		return nil, fmt.Errorf("could not create user: %w", err)
	}
	logger.Info("user %q registered (ID: %s, home folder: %s)", username, user.ID, home.Path)
	return user, nil
}

// Login verifies credentials and returns a new session token for the browser cookie.
func (s *Service) Login(username, password string) (string, error) {
	username = strings.TrimSpace(username)
	logger.Info("login attempt for username %q", username)
	user, err := s.repository.GetUserByUsername(username)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			logger.Warn("login failed for %q: unknown username", username)
			return "", ErrInvalidCredentials
		}
		return "", fmt.Errorf("could not load user: %w", err)
	}
	if !security.CheckPasswordHash(password, user.PasswordHash) {
		logger.Warn("login failed for %q: wrong password", username)
		return "", ErrInvalidCredentials
	}
	token, err := s.createSession(user.ID)
	if err != nil {
		return "", err
	}
	logger.Info("login succeeded for %q (ID: %s)", username, user.ID)
	return token, nil
}

func (s *Service) createSession(userID uuid.UUID) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("could not generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := time.Now().Add(SessionLifetime).Unix()
	if err := s.repository.CreateSession(hashToken(token), userID, expires); err != nil {
		return "", fmt.Errorf("could not store session: %w", err)
	}
	return token, nil
}

// ResolveSession returns the user that owns a live session token.
func (s *Service) ResolveSession(token string) (uuid.UUID, bool) {
	if token == "" {
		return uuid.Nil, false
	}
	userID, err := s.repository.GetSessionUserID(hashToken(token), time.Now().Unix())
	if err != nil {
		logger.Debug("session lookup failed: %v", err)
		return uuid.Nil, false
	}
	logger.Debug("session resolved for user %s", userID)
	return userID, true
}

// Logout invalidates a session token. Unknown tokens are ignored.
func (s *Service) Logout(token string) error {
	if token == "" {
		logger.Debug("logout called without a session token")
		return nil
	}
	if err := s.repository.DeleteSession(hashToken(token)); err != nil {
		return err
	}
	logger.Info("session ended by logout")
	return nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
