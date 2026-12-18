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
	GetFolderByNameAndParent(name string, parentID *uuid.UUID) (*model.Folder, error)
	GetFolder(folderId uuid.UUID) (*model.Folder, error)
	DeleteFolder(folderId uuid.UUID) error
	GetSubFolders(parentID uuid.UUID) ([]model.Folder, error)
	CreateFile(file *model.File) error
	CreatePendingFile(file *model.File) error
	MarkFileUploaded(fileId uuid.UUID, size int64) error
	GetFile(fileId uuid.UUID) (*model.File, error)
	DeleteFile(fileId uuid.UUID) error
	GetAllFiles() ([]model.File, error)
	GetRootFolders() ([]model.Folder, error)
	GetRootFiles() ([]model.File, error)
	GetRoot() (*model.Folder, error)
}
