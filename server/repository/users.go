package repository

import (
	"database/sql"

	"github.com/anvitha0403/peershare/model"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/google/uuid"
)

// CreateUser stores a user and their home folder in one transaction.
// The home folder's ID equals the user's ID, so it doubles as the owner key.
func (s *sqlLiteDb) CreateUser(user *model.User, home *model.Folder) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(
		`INSERT INTO users (id, username, password_hash, created_at) VALUES (?, ?, ?, ?)`,
		user.ID.String(), user.Username, user.PasswordHash, user.CreatedAt,
	); err != nil {
		return err
	}

	if _, err := tx.Exec(
		`INSERT INTO folders (id, name, path, pin, created_at, size, parent_id, owner_id) VALUES (?, ?, ?, NULL, ?, 0, ?, ?)`,
		home.ID.String(), home.Name, home.Path, home.CreatedAt, RootFolderID.String(), user.ID.String(),
	); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	logger.Info("committed user %s with home folder %s", user.ID, home.ID)
	return nil
}

func (s *sqlLiteDb) GetUserByUsername(username string) (*model.User, error) {
	var user model.User
	var id string
	err := s.db.QueryRow(
		`SELECT id, username, password_hash, created_at FROM users WHERE username = ?`, username,
	).Scan(&id, &user.Username, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		return nil, err
	}
	user.ID, err = uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *sqlLiteDb) CreateSession(tokenHash string, userID uuid.UUID, expiresAt int64) error {
	_, err := s.db.Exec(
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		tokenHash, userID.String(), expiresAt,
	)
	if err != nil {
		return err
	}
	logger.Info("session stored for user %s (expires at unix %d)", userID, expiresAt)
	return nil
}

// GetSessionUserID returns the owner of a live session. Expired or unknown tokens yield sql.ErrNoRows.
func (s *sqlLiteDb) GetSessionUserID(tokenHash string, now int64) (uuid.UUID, error) {
	var id string
	err := s.db.QueryRow(
		`SELECT user_id FROM sessions WHERE token_hash = ? AND expires_at > ?`, tokenHash, now,
	).Scan(&id)
	if err == sql.ErrNoRows {
		return uuid.Nil, err
	}
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(id)
}

func (s *sqlLiteDb) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}
