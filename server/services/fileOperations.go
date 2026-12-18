package services

import (
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"path/filepath"
	"time"

	"github.com/anvitha0403/peershare/model"
	"github.com/anvitha0403/peershare/repository"
	"github.com/anvitha0403/peershare/storage"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/google/uuid"
)

type Service struct {
	repository repository.Repository
	// store is nil in local mode; when set, file bytes live in object storage.
	store storage.ObjectStore
}

// NewService builds the service. Pass a nil store for local mode.
func NewService(repo repository.Repository, store storage.ObjectStore) *Service {
	return &Service{repository: repo, store: store}
}
func (s *Service) GetAllFiles() []model.File {
	files, err := s.repository.GetAllFiles()
	if err != nil {
		return []model.File{}
	}
	return files
}

func (s *Service) GetFileByID(id uuid.UUID) (*model.File, bool) {
	file, err := s.repository.GetFile(id)
	if err != nil {
		return nil, false
	}
	return file, true
}

func (s *Service) HasPinCode(file *model.File) bool {
	return file.Pin != nil && *file.Pin != ""
}

func (s *Service) DeleteFiles(files []model.File) error {
	for _, file := range files {
		err := os.Remove(file.Path)
		if err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) DeleteFileFromDB(fileID uuid.UUID) error {

	err := s.repository.DeleteFile(fileID)
	if err != nil {
		return err
	}
	return nil

}

func getMaxUploadSize() int64 {

	return 10 * 1024 * 1024 * 1024
}
func (s *Service) GetRootFiles() ([]model.File, error) {
	files, err := s.repository.GetRootFiles()
	if err != nil {
		return nil, fmt.Errorf("error loading root files:%v", err)
	}
	return files, nil
}


func (s *Service) SaveUploadedFile(file *multipart.FileHeader, dstPath string) error {
	return saveMultipartToPath(file, dstPath, getMaxUploadSize())
}

// SaveFile persists metadata for a file that already exists on disk.
func (s *Service) SaveFile(filename string, diskPath string, pinCode string, folderID uuid.UUID) error {
	return s.saveFileMetadata(filename, diskPath, pinCode, folderID, getMaxUploadSize())
}

func (s *Service) SaveUploadedFileAndCreateRecord(fileHeader *multipart.FileHeader, diskPath string, pinCode string, folderID uuid.UUID, displayName string) error {
	maxSize := getMaxUploadSize()

	if err := saveMultipartToPath(fileHeader, diskPath, maxSize); err != nil {
		return err
	}

	finalName := fileHeader.Filename
	if displayName != "" {
		finalName = displayName
		if filepath.Ext(finalName) == "" {
			finalName = finalName + filepath.Ext(fileHeader.Filename)
		}
	}

	if err := s.saveFileMetadata(finalName, diskPath, pinCode, folderID, maxSize); err != nil {
		_ = os.Remove(diskPath)
		return err
	}
	return nil
}

func (s *Service) saveFileMetadata(filename string, diskPath string, pinCode string, folderID uuid.UUID, maxSize int64) error {
	info, err := os.Stat(diskPath)
	if err != nil {
		_ = os.Remove(diskPath)
		return fmt.Errorf("could not stat saved file: %w", err)
	}

	if maxSize > 0 && info.Size() > maxSize {
		_ = os.Remove(diskPath)
		return fmt.Errorf("file size %d exceeds allowed maximum %d", info.Size(), maxSize)
	}

	extension := filepath.Ext(filename)

	var pinPtr *string
	if pinCode != "" {
		pinPtr = &pinCode
	}

	uploadedFile := model.File{
		ID:        uuid.New(),
		FolderID:  folderID,
		Name:      filename,
		Path:      diskPath,
		Pin:       pinPtr,
		Size:      info.Size(),
		Extension: extension,
		MIMEType:  mime.TypeByExtension(extension),
		CreatedAt: time.Now(),
	}

	if err := s.repository.CreateFile(&uploadedFile); err != nil {
		_ = os.Remove(diskPath)
		logger.Error("Failed to save file metadata to database: %v", err)
		return fmt.Errorf("could not save file to database: %w", err)
	}

	logger.Info("Successfully uploaded file: %s (ID: %s, Size: %d bytes)",
		filename, uploadedFile.ID.String(), uploadedFile.Size)

	return nil
}

func saveMultipartToPath(file *multipart.FileHeader, dstPath string, maxSize int64) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return err
	}

	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".upload-*")
	if err != nil {
		return err
	}

	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
	}()

	var written int64
	if maxSize > 0 {
		limited := io.LimitReader(src, maxSize+1)
		written, err = io.Copy(tmp, limited)
	} else {
		written, err = io.Copy(tmp, src)
	}
	if err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if maxSize > 0 && written > maxSize {
		_ = os.Remove(tmpName)
		return fmt.Errorf("uploaded file too large: %d bytes (max %d)", written, maxSize)
	}

	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	if err := os.Rename(tmpName, dstPath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	if err := os.Chmod(dstPath, 0644); err != nil {
		_ = os.Remove(dstPath)
		return err
	}

	return nil
}
