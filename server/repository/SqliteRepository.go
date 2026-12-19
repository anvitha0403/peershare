package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/anvitha0403/peershare/model"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/path"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

var RootFolderID = uuid.MustParse("00000000-0000-0000-0000-000000000000")

type sqlLiteDb struct {
	db *sql.DB
}

var _ Repository = &sqlLiteDb{}

func (s *sqlLiteDb) Init() error {
	var err error
	dbPath, err := path.GetFilesPath()
	if err != nil {
		return fmt.Errorf("failed to get db path: %w", err)
	}
	dbPath += "peershare.db"
	logger.Info("repository: opening sqlite database at %s", dbPath)

	dsn := dbPath + "?_foreign_keys=on"
	s.db, err = sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	s.db.SetMaxOpenConns(1)
	logger.Info("repository: connection pool set to 1 open connection")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("failed to ping database: %w", err)
	}

	logger.Info("repository: database ping succeeded")
	if err := s.createTables(); err != nil {
		return fmt.Errorf("failed to set up tables: %w", err)
	}
	return nil
}

func (s *sqlLiteDb) Close() error {
	logger.Info("repository: closing sqlite database")
	return s.db.Close()
}

func (s *sqlLiteDb) createTables() error {
	logger.Info("repository: creating tables if they do not exist")
	query := `
    CREATE TABLE IF NOT EXISTS folders (
        id TEXT PRIMARY KEY,
        name TEXT NOT NULL,
		path TEXT NOT NULL UNIQUE,
        pin TEXT,
        created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
        size INTEGER DEFAULT 0,
        parent_id TEXT,
        owner_id TEXT,
        FOREIGN KEY(parent_id) REFERENCES folders(id) ON DELETE CASCADE
    );

    CREATE TABLE IF NOT EXISTS files (
        id TEXT PRIMARY KEY,
        folder_id TEXT,
        name TEXT NOT NULL,
        path TEXT NOT NULL UNIQUE,
        size INTEGER NOT NULL,
        extension TEXT,
        mimetype TEXT,
        pin TEXT,
        mod_time DATETIME,
        created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
        status TEXT NOT NULL DEFAULT 'uploaded',
        owner_id TEXT,
        FOREIGN KEY(folder_id) REFERENCES folders(id) ON DELETE CASCADE
    );
	CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY NOT NULL,
		username TEXT NOT NULL UNIQUE COLLATE NOCASE,
		password_hash TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS sessions (
		token_hash TEXT PRIMARY KEY NOT NULL,
		user_id TEXT NOT NULL,
		expires_at INTEGER NOT NULL,
		FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
	);
	CREATE TABLE IF NOT EXISTS admins(
		user_name TEXT PRIMARY KEY NOT NULL,
		id TEXT NOT NULL,
		password TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`
	_, err := s.db.Exec(query)
	if err != nil {
		return err
	}
	if err := s.runMigrations(); err != nil {
		return err
	}
	logger.Info("repository: tables created or already exist")
	rootPath, err := path.GetFilesPath()
	rootPath += "Root"
	if err != nil {
		return err
	}
	insertRootQuery := `INSERT INTO folders (id, name, pin, path) VALUES (?, 'Root', NULL,?) ON CONFLICT(id) DO NOTHING;`
	_, err = s.db.Exec(insertRootQuery, RootFolderID, rootPath)
	if err != nil {
		return err
	}
	logger.Info("repository: legacy root folder record ensured at %s", rootPath)

	return nil
}

func NewSqlLiteDB() (*sqlLiteDb, error) {
	sqlLiteDb := &sqlLiteDb{}
	if err := sqlLiteDb.Init(); err != nil {
		return nil, err
	}
	return sqlLiteDb, nil
}

// runMigrations upgrades databases created before status tracking and ownership existed.
// Legacy files keep status 'uploaded'. Legacy rows get a NULL owner_id, so no user can see them.
func (s *sqlLiteDb) runMigrations() error {
	logger.Info("repository: running schema migrations")
	if err := s.addColumnIfMissing("files", "status", `TEXT NOT NULL DEFAULT 'uploaded'`); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("folders", "owner_id", `TEXT`); err != nil {
		return err
	}
	return s.addColumnIfMissing("files", "owner_id", `TEXT`)
}

func (s *sqlLiteDb) addColumnIfMissing(table, column, definition string) error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		logger.Debug("repository: column %s.%s already present, skipping", table, column)
		return nil
	}
	logger.Info("repository: adding missing column %s.%s", table, column)
	_, err := s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

// folder operations
func (s *sqlLiteDb) CreateFolder(folder *model.Folder) error {
	logger.Info("repository: creating folder %q (id=%s, parent=%v, owner=%s, path=%s)", folder.Name, folder.ID, folder.ParentID, folder.OwnerID, folder.Path)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	query := `
        INSERT INTO folders (id, name, path, pin, created_at, size, parent_id, owner_id)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?)
    `

	var pin interface{}
	if folder.Pin != nil {
		pin = *folder.Pin
	} else {
		pin = nil
	}

	if _, err := tx.Exec(
		query,
		folder.ID.String(),
		folder.Name,
		folder.Path,
		pin,
		folder.CreatedAt,
		folder.Size,
		folder.ParentID.String(),
		folder.OwnerID.String(),
	); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *sqlLiteDb) UpdateFolder(newFolder model.Folder, folderID uuid.UUID) error {
	logger.Info("repository: updating folder id=%s to name %q, path %s", folderID, newFolder.Name, newFolder.Path)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	query := `
        UPDATE folders
        SET name = ?, path = ?, pin = ?, created_at = ?, size = ?, parent_id = ?
        WHERE id = ?
    `

	var pin interface{}
	if newFolder.Pin != nil {
		pin = *newFolder.Pin
	} else {
		pin = nil
	}

	if _, err := tx.Exec(
		query,
		newFolder.Name,
		newFolder.Path,
		pin,
		newFolder.CreatedAt,
		newFolder.Size,
		newFolder.ParentID.String(),
		folderID.String(),
	); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *sqlLiteDb) GetFolderByNameAndParent(owner uuid.UUID, name string, parentID uuid.UUID) (*model.Folder, error) {
	logger.Info("repository: looking up folder %q under parent=%s for owner=%s", name, parentID, owner)
	var folder model.Folder
	var Pin sql.NullString

	query := `SELECT id, name, path, pin, created_at, size, parent_id FROM folders WHERE name = ? AND parent_id = ? AND owner_id = ?`

	err := s.db.QueryRow(query, name, parentID.String(), owner.String()).Scan(
		&folder.ID, &folder.Name, &folder.Path, &Pin, &folder.CreatedAt, &folder.Size, &folder.ParentID,
	)
	if err != nil {
		return nil, err
	}

	if Pin.Valid {
		folder.Pin = &Pin.String
	}

	return &folder, nil
}

// GetFolder returns a folder with its children, or sql.ErrNoRows when the folder is not owned by owner.
func (s *sqlLiteDb) GetFolder(owner uuid.UUID, folderId uuid.UUID) (*model.Folder, error) {
	logger.Info("repository: loading folder id=%s for owner=%s", folderId, owner)
	var folder model.Folder
	var parentIDStr sql.NullString
	var Pin sql.NullString
	query := `SELECT id, name, path, pin, created_at, size, parent_id FROM folders WHERE id = ? AND owner_id = ?`

	err := s.db.QueryRow(query, folderId.String(), owner.String()).Scan(
		&folder.ID, &folder.Name, &folder.Path, &Pin, &folder.CreatedAt, &folder.Size, &parentIDStr,
	)
	if err != nil {
		return nil, err
	}

	if parentIDStr.Valid {
		parsedID := uuid.MustParse(parentIDStr.String)
		folder.ParentID = &parsedID
	}
	if Pin.Valid {
		folder.Pin = &Pin.String
	}
	folder.OwnerID = owner

	folder.SubFolder, err = s.GetSubFolders(folderId)
	if err != nil {
		return nil, err
	}
	folder.Files, err = s.getFolderFiles(folderId)
	if err != nil {
		return nil, err
	}

	return &folder, nil
}

func (s *sqlLiteDb) DeleteFolder(owner uuid.UUID, folderId uuid.UUID) error {
	logger.Info("repository: deleting folder id=%s and its contents for owner=%s", folderId, owner)
	// delete sub-content explicitly to avoid leftover rows when FK enforcement is off
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var folderPath string
	if err := tx.QueryRow("SELECT path FROM folders WHERE id = ? AND owner_id = ?", folderId.String(), owner.String()).Scan(&folderPath); err != nil {
		return err
	}

	pathPrefix := likeEscape(folderPath) + "/%"
	pathPrefixNative := likeEscape(folderPath) + string(os.PathSeparator) + "%"

	if _, err := tx.Exec(`DELETE FROM files WHERE path LIKE ? ESCAPE '!' OR path LIKE ? ESCAPE '!'`, pathPrefix, pathPrefixNative); err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM folders WHERE path LIKE ? ESCAPE '!' OR path LIKE ? ESCAPE '!' OR id = ?`, pathPrefix, pathPrefixNative, folderId.String()); err != nil {
		return err
	}

	return tx.Commit()
}

// likeEscape escapes LIKE wildcards so folder names containing % or _ match literally.
func likeEscape(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return r.Replace(s)
}

// Helper to get subfolders
func (s *sqlLiteDb) GetSubFolders(parentID uuid.UUID) ([]model.Folder, error) {
	logger.Info("repository: listing subfolders of parent=%s", parentID)
	rows, err := s.db.Query(`SELECT id, name, path, pin, created_at, size FROM folders WHERE parent_id = ?`, parentID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var folders []model.Folder
	for rows.Next() {
		var folder model.Folder
		var Pin sql.NullString
		if err := rows.Scan(&folder.ID, &folder.Name, &folder.Path, &Pin, &folder.CreatedAt, &folder.Size); err != nil {
			return nil, err
		}
		if Pin.Valid {
			folder.Pin = &Pin.String
		}
		folders = append(folders, folder)
	}
	return folders, nil
}

// Helper to get files in a folder
func (s *sqlLiteDb) getFolderFiles(folderID uuid.UUID) ([]model.File, error) {
	logger.Info("repository: listing uploaded files in folder id=%s", folderID)
	rows, err := s.db.Query(`
        SELECT id, folder_id, name, path, size, extension, mimetype, pin,  created_at 
        FROM files WHERE folder_id = ? AND status = 'uploaded'`, folderID.String())

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var files []model.File
	for rows.Next() {
		var file model.File
		var pin sql.NullString
		if err := rows.Scan(&file.ID, &file.FolderID, &file.Name, &file.Path, &file.Size, &file.Extension, &file.MIMEType, &pin, &file.CreatedAt); err != nil {
			return nil, err
		}

		if pin.Valid {
			file.Pin = &pin.String
		}
		files = append(files, file)
	}
	return files, nil
}

// --- File Operations ---

func (s *sqlLiteDb) CreateFile(file *model.File) error {
	logger.Info("repository: creating uploaded file %q (id=%s, folder=%s, owner=%s, size=%d)", file.Name, file.ID, file.FolderID, file.OwnerID, file.Size)
	query := `
		INSERT INTO files (id, folder_id, name, path, size, extension, mimetype, pin,  created_at, owner_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`

	var pin interface{}
	if file.Pin != nil {
		pin = *file.Pin
	} else {
		pin = nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}

	_, err = tx.Exec(query,
		file.ID.String(),
		file.FolderID.String(),
		file.Name,
		file.Path,
		file.Size,
		file.Extension,
		file.MIMEType,
		pin,
		file.CreatedAt,
		file.OwnerID.String(),
	)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	_, err = tx.Exec(`UPDATE folders SET size = size + ? WHERE id = ?`, file.Size, file.FolderID.String())
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	return tx.Commit()
}

// CreatePendingFile records a file whose bytes have not been confirmed as uploaded yet.
// Pending files do not count towards folder size and are hidden from listings.
func (s *sqlLiteDb) CreatePendingFile(file *model.File) error {
	logger.Info("repository: creating pending file %q (id=%s, folder=%s, owner=%s, key=%s)", file.Name, file.ID, file.FolderID, file.OwnerID, file.Path)
	var pin interface{}
	if file.Pin != nil {
		pin = *file.Pin
	}
	_, err := s.db.Exec(`
		INSERT INTO files (id, folder_id, name, path, size, extension, mimetype, pin, created_at, status, owner_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		file.ID.String(), file.FolderID.String(), file.Name, file.Path, file.Size,
		file.Extension, file.MIMEType, pin, file.CreatedAt, model.FileStatusPending, file.OwnerID.String(),
	)
	return err
}

// MarkFileUploaded transitions a pending file to uploaded, recording its actual size and adding it to the folder total.
func (s *sqlLiteDb) MarkFileUploaded(fileId uuid.UUID, size int64) error {
	logger.Info("repository: marking file id=%s as uploaded (size=%d)", fileId, size)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}

	var folderIDStr string
	err = tx.QueryRow(`SELECT folder_id FROM files WHERE id = ? AND status = ?`, fileId.String(), model.FileStatusPending).Scan(&folderIDStr)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	if _, err = tx.Exec(`UPDATE files SET status = ?, size = ? WHERE id = ?`, model.FileStatusUploaded, size, fileId.String()); err != nil {
		_ = tx.Rollback()
		return err
	}

	if _, err = tx.Exec(`UPDATE folders SET size = size + ? WHERE id = ?`, size, folderIDStr); err != nil {
		_ = tx.Rollback()
		return err
	}

	return tx.Commit()
}

func (s *sqlLiteDb) GetFile(owner uuid.UUID, fileId uuid.UUID) (*model.File, error) {
	logger.Info("repository: loading file id=%s for owner=%s", fileId, owner)
	var file model.File

	var pin sql.NullString

	query := `SELECT id, folder_id, name, path, size, extension, mimetype, pin, status, created_at FROM files WHERE id = ? AND owner_id = ?`

	err := s.db.QueryRow(query, fileId.String(), owner.String()).Scan(
		&file.ID, &file.FolderID, &file.Name, &file.Path, &file.Size, &file.Extension, &file.MIMEType, &pin, &file.Status, &file.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	if pin.Valid {
		file.Pin = &pin.String
	}
	file.OwnerID = owner

	return &file, nil
}

func (s *sqlLiteDb) DeleteFile(owner uuid.UUID, fileId uuid.UUID) error {
	logger.Info("repository: deleting file id=%s for owner=%s", fileId, owner)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}

	var folderIDStr string
	var size int64
	var status string
	err = tx.QueryRow(`SELECT folder_id, size, status FROM files WHERE id = ? AND owner_id = ?`, fileId.String(), owner.String()).Scan(&folderIDStr, &size, &status)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	_, err = tx.Exec("DELETE FROM files WHERE id = ? AND owner_id = ?", fileId.String(), owner.String())
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	if status == model.FileStatusUploaded {
		_, err = tx.Exec(`UPDATE folders SET size = size - ? WHERE id = ?`, size, folderIDStr)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
	}

	return tx.Commit()
}

func (s *sqlLiteDb) GetAllFiles(owner uuid.UUID) ([]model.File, error) {
	logger.Info("repository: listing all uploaded files for owner=%s", owner)
	rows, err := s.db.Query(`SELECT id, folder_id, name, path, size, extension, mimetype, pin, status, created_at FROM files WHERE status = ? AND owner_id = ?`, model.FileStatusUploaded, owner.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var files []model.File
	for rows.Next() {
		var file model.File
		var pin sql.NullString
		if err := rows.Scan(&file.ID, &file.FolderID, &file.Name, &file.Path, &file.Size, &file.Extension, &file.MIMEType, &pin, &file.Status, &file.CreatedAt); err != nil {
			return nil, err
		}
		if pin.Valid {
			file.Pin = &pin.String
		}
		files = append(files, file)
	}
	return files, nil
}

// --- Root Operations ---

// GetRoot returns the owner's home folder. Each user's home folder shares the owner's ID.
func (s *sqlLiteDb) GetRoot(owner uuid.UUID) (*model.Folder, error) {
	logger.Info("repository: loading home folder for owner=%s", owner)
	return s.GetFolder(owner, owner)
}
