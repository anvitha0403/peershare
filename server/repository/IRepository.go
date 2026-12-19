package repository

import (
	"github.com/anvitha0403/peershare/model"
	"github.com/google/uuid"
)

type Repository interface {
	Init() error
	Close() error
	CreateFolder(folder *model.Folder) error
	UpdateFolder(newFolder model.Folder, folderID uuid.UUID) error
	GetFolderByNameAndParent(owner uuid.UUID, name string, parentID uuid.UUID) (*model.Folder, error)
	GetFolder(owner uuid.UUID, folderId uuid.UUID) (*model.Folder, error)
	DeleteFolder(owner uuid.UUID, folderId uuid.UUID) error
	GetSubFolders(parentID uuid.UUID) ([]model.Folder, error)
	CreateFile(file *model.File) error
	CreatePendingFile(file *model.File) error
	MarkFileUploaded(fileId uuid.UUID, size int64) error
	GetFile(owner uuid.UUID, fileId uuid.UUID) (*model.File, error)
	DeleteFile(owner uuid.UUID, fileId uuid.UUID) error
	GetAllFiles(owner uuid.UUID) ([]model.File, error)
	GetRoot(owner uuid.UUID) (*model.Folder, error)

	CreateUser(user *model.User, home *model.Folder) error
	GetUserByUsername(username string) (*model.User, error)
	CreateSession(tokenHash string, userID uuid.UUID, expiresAt int64) error
	GetSessionUserID(tokenHash string, now int64) (uuid.UUID, error)
	DeleteSession(tokenHash string) error
}
