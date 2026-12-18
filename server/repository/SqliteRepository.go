package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/anvitha0403/peershare/model"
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

	dsn := dbPath + "?_foreign_keys=on"
	s.db, err = sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	s.db.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("failed to ping database: %w", err)
	}

	if err := s.createTables(); err != nil {
		return fmt.Errorf("failed to set up tables: %w", err)
	}
	return nil
}

func (s *sqlLiteDb) Close() error {
	return s.db.Close()
}

func (s *sqlLiteDb) createTables() error {
	query := `
    CREATE TABLE IF NOT EXISTS folders (
        id TEXT PRIMARY KEY,
        name TEXT NOT NULL,
		path TEXT NOT NULL UNIQUE,
        pin TEXT,
        created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
        size INTEGER DEFAULT 0,
        parent_id TEXT,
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
        FOREIGN KEY(folder_id) REFERENCES folders(id) ON DELETE CASCADE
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
	if err := s.addFileStatusColumnIfMissing(); err != nil {
		return err
	}
	fmt.Println("Tables created or already exist")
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

	return nil
}

func NewSqlLiteDB() (*sqlLiteDb, error) {
	sqlLiteDb := &sqlLiteDb{}
	if err := sqlLiteDb.Init(); err != nil {
		return nil, err
	}
	return sqlLiteDb, nil
}

// addFileStatusColumnIfMissing upgrades databases created before file status tracking existed.
// Existing rows default to 'uploaded', which matches their prior behaviour.
func (s *sqlLiteDb) addFileStatusColumnIfMissing() error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('files') WHERE name = 'status'`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := s.db.Exec(`ALTER TABLE files ADD COLUMN status TEXT NOT NULL DEFAULT 'uploaded'`)
	return err
}

// folder operations
func (s *sqlLiteDb) CreateFolder(folder *model.Folder) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	query := `
        INSERT INTO folders (id, name, path, pin, created_at, size, parent_id)
        VALUES (?, ?, ?, ?, ?, ?, ?)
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
	); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *sqlLiteDb) UpdateFolder(newFolder model.Folder, folderID uuid.UUID) error {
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

func (s *sqlLiteDb) GetFolderByNameAndParent(name string, parentID *uuid.UUID) (*model.Folder, error) {
	var folder model.Folder
	var Pin sql.NullString

	query := `SELECT id, name, path, pin, created_at, size, parent_id FROM folders WHERE name = ? AND `
	var args []interface{}
	args = append(args, name)

	if parentID == nil {

		query += `parent_id = ?`
		args = append(args, RootFolderID)
	} else {
		query += `parent_id = ?`
		args = append(args, parentID.String())
	}

	err := s.db.QueryRow(query, args...).Scan(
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

func (s *sqlLiteDb) GetFolder(folderId uuid.UUID) (*model.Folder, error) {
	var folder model.Folder
	var parentIDStr sql.NullString
	var Pin sql.NullString
	fmt.Println("Getting folder with ID:", folderId.String())
	query := `SELECT id, name, path, pin, created_at, size, parent_id FROM folders WHERE id = ?`

	err := s.db.QueryRow(query, folderId.String()).Scan(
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

func (s *sqlLiteDb) DeleteFolder(folderId uuid.UUID) error {
	// delete sub-content explicitly to avoid leftover rows when FK enforcement is off
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var folderPath string
	if err := tx.QueryRow("SELECT path FROM folders WHERE id = ?", folderId.String()).Scan(&folderPath); err != nil {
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
	query := `
		INSERT INTO files (id, folder_id, name, path, size, extension, mimetype, pin,  created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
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

	fmt.Println(query,
		file.ID.String(),
		file.FolderID.String(),
		file.Name,
		file.Path,
		file.Size,
		file.Extension,
		file.MIMEType,
		pin,

		file.CreatedAt,
	)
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
	var pin interface{}
	if file.Pin != nil {
		pin = *file.Pin
	}
	_, err := s.db.Exec(`
		INSERT INTO files (id, folder_id, name, path, size, extension, mimetype, pin, created_at, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		file.ID.String(), file.FolderID.String(), file.Name, file.Path, file.Size,
		file.Extension, file.MIMEType, pin, file.CreatedAt, model.FileStatusPending,
	)
	return err
}

// MarkFileUploaded transitions a pending file to uploaded, recording its actual size and adding it to the folder total.
func (s *sqlLiteDb) MarkFileUploaded(fileId uuid.UUID, size int64) error {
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

func (s *sqlLiteDb) GetFile(fileId uuid.UUID) (*model.File, error) {
	var file model.File

	var pin sql.NullString

	query := `SELECT id, folder_id, name, path, size, extension, mimetype, pin, status, created_at FROM files WHERE id = ?`

	err := s.db.QueryRow(query, fileId.String()).Scan(
		&file.ID, &file.FolderID, &file.Name, &file.Path, &file.Size, &file.Extension, &file.MIMEType, &pin, &file.Status, &file.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	if pin.Valid {
		file.Pin = &pin.String
	}

	return &file, nil
}

func (s *sqlLiteDb) DeleteFile(fileId uuid.UUID) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}

	var folderIDStr string
	var size int64
	var status string
	err = tx.QueryRow(`SELECT folder_id, size, status FROM files WHERE id = ?`, fileId.String()).Scan(&folderIDStr, &size, &status)
	if err != nil {
		_ = tx.Rollback()
		return err
	}

	_, err = tx.Exec("DELETE FROM files WHERE id = ?", fileId.String())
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

func (s *sqlLiteDb) GetAllFiles() ([]model.File, error) {
	rows, err := s.db.Query(`SELECT id, folder_id, name, path, size, extension, mimetype, pin, status, created_at FROM files WHERE status = ?`, model.FileStatusUploaded)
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

func (s *sqlLiteDb) GetRootFolders() ([]model.Folder, error) {
	rows, err := s.db.Query(`SELECT id, name, path, pin, created_at, size FROM folders WHERE parent_id = ?`, RootFolderID)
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

func (s *sqlLiteDb) GetRootFiles() ([]model.File, error) {
	rows, err := s.db.Query(`
        SELECT id, folder_id, name, path, size, extension, mimetype, pin, created_at
        FROM files WHERE folder_id = ? AND status = 'uploaded'`, RootFolderID)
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

func (s *sqlLiteDb) GetRoot() (*model.Folder, error) {
	subFolders, err := s.GetRootFolders()
	if err != nil {
		return nil, err
	}

	files, err := s.GetRootFiles()
	if err != nil {
		return nil, err
	}

	rootID := RootFolderID

	var rootPath string
	err = s.db.QueryRow(`SELECT path FROM folders WHERE id = ?`, RootFolderID.String()).Scan(&rootPath)
	if err != nil {
		return nil, err
	}

	return &model.Folder{
		ID:        rootID,
		Name:      "Root",
		Path:      rootPath,
		SubFolder: subFolders,
		Files:     files,
	}, nil
}
