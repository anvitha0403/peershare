package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anvitha0403/peershare/model"
	"github.com/anvitha0403/peershare/storage"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/google/uuid"
)

const (
	presignUploadTTL   = 15 * time.Minute
	presignDownloadTTL = 5 * time.Minute
)

var (
	ErrCloudModeOnly = errors.New("this operation is only available in cloud mode")
	ErrFileTooLarge  = errors.New("file exceeds the maximum upload size")
	ErrUploadMissing = errors.New("file has not been uploaded yet")
)

// PresignFile describes one file the client intends to upload.
type PresignFile struct {
	RelPath  string
	Size     int64
	MIMEType string
}

// PresignRequest describes an upload batch. PinCode must already be hashed.
type PresignRequest struct {
	ParentID    *uuid.UUID
	PinCode     string
	DisplayName string
	IsFolder    bool
	Files       []PresignFile
}

// PresignedUpload pairs a pending file record with the URL the client PUTs its bytes to.
type PresignedUpload struct {
	FileID    uuid.UUID
	UploadURL string
}

// IsCloud reports whether files are stored in object storage rather than on local disk.
func (s *Service) IsCloud() bool {
	return s.store != nil
}

// PresignUploads creates pending file records (and any missing folders) and returns a presigned PUT URL for each file, in request order.
func (s *Service) PresignUploads(ctx context.Context, owner uuid.UUID, req PresignRequest) ([]PresignedUpload, error) {
	if !s.IsCloud() {
		return nil, ErrCloudModeOnly
	}
	if len(req.Files) == 0 {
		return nil, errors.New("no files provided")
	}
	logger.Info("presign requested by owner %s: %d file(s), folder=%t, parent=%v", owner, len(req.Files), req.IsFolder, req.ParentID)

	maxSize := getMaxUploadSize()
	relPaths := make([]string, len(req.Files))
	for i, f := range req.Files {
		if f.Size < 0 {
			return nil, fmt.Errorf("invalid size for %q", f.RelPath)
		}
		if f.Size > maxSize {
			return nil, ErrFileTooLarge
		}
		relPaths[i] = f.RelPath
	}

	rootID, rootPrefix, err := s.cloudParent(owner, req.ParentID)
	if err != nil {
		return nil, err
	}

	var rootOverride string
	if req.IsFolder {
		rootOverride = s.resolveRootFolderName(owner, relPaths, req.DisplayName, rootID)
	}

	var pinPtr *string
	if req.PinCode != "" {
		pinPtr = &req.PinCode
	}

	results := make([]PresignedUpload, 0, len(req.Files))
	for _, f := range req.Files {
		segments := cleanRelPath(f.RelPath)
		if len(segments) == 0 {
			return nil, fmt.Errorf("invalid file path %q", f.RelPath)
		}
		if rootOverride != "" {
			if len(segments) > 1 {
				segments[0] = rootOverride
			} else {
				segments = append([]string{rootOverride}, segments...)
			}
		}

		fileName := segments[len(segments)-1]
		dirs := segments[:len(segments)-1]
		if !req.IsFolder {
			dirs = nil
		}

		folderID, folderPrefix := rootID, rootPrefix
		for _, dir := range dirs {
			folderID, folderPrefix, err = s.ensureCloudFolder(owner, folderID, folderPrefix, dir, pinPtr)
			if err != nil {
				return nil, err
			}
		}

		name := fileName
		if !req.IsFolder && len(req.Files) == 1 && strings.TrimSpace(req.DisplayName) != "" {
			name = strings.TrimSpace(req.DisplayName)
			if filepath.Ext(name) == "" {
				name += filepath.Ext(fileName)
			}
		}

		fileID := uuid.New()
		key := objectKey(folderPrefix, fileID, fileName)
		ext := filepath.Ext(name)
		mimeType := f.MIMEType
		if mimeType == "" {
			mimeType = mime.TypeByExtension(ext)
		}

		pending := model.File{
			ID:        fileID,
			FolderID:  folderID,
			OwnerID:   owner,
			Name:      name,
			Path:      key,
			Size:      f.Size,
			Pin:       pinPtr,
			Extension: ext,
			MIMEType:  mimeType,
			Status:    model.FileStatusPending,
			CreatedAt: time.Now(),
		}
		if err := s.repository.CreatePendingFile(&pending); err != nil {
			return nil, fmt.Errorf("could not create pending file: %w", err)
		}
		logger.Info("pending file %s created for owner %s (key: %s, size: %d bytes)", fileID, owner, key, f.Size)

		uploadURL, err := s.store.PresignPut(ctx, key, presignUploadTTL)
		if err != nil {
			return nil, fmt.Errorf("could not presign upload: %w", err)
		}
		results = append(results, PresignedUpload{FileID: fileID, UploadURL: uploadURL})
	}

	logger.Info("presigned %d upload URL(s) for owner %s", len(results), owner)
	return results, nil
}

// ConfirmUpload verifies that a pending file's bytes reached the store and marks it uploaded.
// Confirming an already uploaded file is a no-op.
func (s *Service) ConfirmUpload(ctx context.Context, owner uuid.UUID, fileID uuid.UUID) error {
	if !s.IsCloud() {
		return ErrCloudModeOnly
	}

	file, err := s.repository.GetFile(owner, fileID)
	if err != nil {
		logger.Warn("confirm upload for %s rejected: %v", fileID, err)
		return err
	}
	if file.Status == model.FileStatusUploaded {
		logger.Info("file %s already confirmed, nothing to do", fileID)
		return nil
	}

	size, err := s.store.Head(ctx, file.Path)
	if errors.Is(err, storage.ErrObjectNotFound) {
		logger.Warn("confirm upload for %s: object %s not found in store", fileID, file.Path)
		return ErrUploadMissing
	}
	if err != nil {
		return err
	}

	if size > getMaxUploadSize() {
		logger.Warn("confirm upload for %s: object is %d bytes, over the limit; deleting", fileID, size)
		_ = s.store.Delete(ctx, file.Path)
		_ = s.repository.DeleteFile(owner, fileID)
		return ErrFileTooLarge
	}

	if err := s.repository.MarkFileUploaded(fileID, size); err != nil {
		return err
	}
	logger.Info("file %s confirmed as uploaded (owner %s, %d bytes)", fileID, owner, size)
	return nil
}

// PresignDownloadURL returns a short-lived URL the client can GET directly from the store.
func (s *Service) PresignDownloadURL(ctx context.Context, file *model.File) (string, error) {
	if !s.IsCloud() {
		return "", ErrCloudModeOnly
	}
	logger.Info("presigning download for file %s (key: %s)", file.ID, file.Path)
	return s.store.PresignGet(ctx, file.Path, file.Name, presignDownloadTTL)
}

// RemoveStoredFile deletes a file's bytes from whichever backend is active.
func (s *Service) RemoveStoredFile(ctx context.Context, file *model.File) error {
	if s.IsCloud() {
		logger.Info("deleting object %s from store", file.Path)
		return s.store.Delete(ctx, file.Path)
	}
	logger.Info("deleting local file %s", file.Path)
	return os.Remove(file.Path)
}

// removeStoredFolder deletes every object under a folder's prefix in cloud mode.
// Local folders are removed by the caller with os.RemoveAll.
func (s *Service) removeStoredFolder(ctx context.Context, folder *model.Folder) error {
	if folder.Path == "" {
		return errors.New("refusing to delete folder with an empty storage prefix")
	}
	logger.Info("deleting all objects under prefix %s/", folder.Path)
	return s.store.DeletePrefix(ctx, folder.Path+"/")
}

// openStoredFile opens a file's bytes for reading from whichever backend is active. The caller must close it.
func (s *Service) openStoredFile(ctx context.Context, path string) (io.ReadCloser, error) {
	if s.IsCloud() {
		return s.store.Get(ctx, path)
	}
	return os.Open(path)
}

// cloudParent resolves the folder that new uploads go into and its storage prefix.
// A nil parent means the owner's home folder, whose prefix is the owner's ID.
func (s *Service) cloudParent(owner uuid.UUID, parentID *uuid.UUID) (uuid.UUID, string, error) {
	if parentID == nil || *parentID == owner {
		home, err := s.repository.GetRoot(owner)
		if err != nil {
			return uuid.Nil, "", fmt.Errorf("could not get home folder: %w", err)
		}
		return home.ID, home.Path, nil
	}
	folder, err := s.repository.GetFolder(owner, *parentID)
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("parent folder not found: %w", err)
	}
	return folder.ID, folder.Path, nil
}

// ensureCloudFolder returns the existing child folder with the given name, creating it when missing.
func (s *Service) ensureCloudFolder(owner uuid.UUID, parentID uuid.UUID, parentPrefix, name string, pin *string) (uuid.UUID, string, error) {
	if existing, err := s.repository.GetFolderByNameAndParent(owner, name, parentID); err == nil && existing != nil {
		logger.Debug("reusing existing folder %q (ID: %s, prefix: %s)", name, existing.ID, existing.Path)
		return existing.ID, existing.Path, nil
	}

	prefix := parentPrefix + "/" + name
	folder := model.Folder{
		ID:        uuid.New(),
		Name:      name,
		Path:      prefix,
		ParentID:  &parentID,
		CreatedAt: time.Now(),
		Pin:       pin,
		OwnerID:   owner,
	}
	if err := s.repository.CreateFolder(&folder); err != nil {
		return uuid.Nil, "", fmt.Errorf("could not create folder %q: %w", name, err)
	}
	logger.Info("created folder %q (ID: %s, prefix: %s) for owner %s", name, folder.ID, prefix, owner)
	return folder.ID, prefix, nil
}

// objectKey places each file under its own UUID directory so identical names in one folder never collide.
func objectKey(dirPrefix string, fileID uuid.UUID, fileName string) string {
	key := fileID.String() + "/" + sanitizeKeySegment(fileName)
	if dirPrefix == "" {
		return key
	}
	return dirPrefix + "/" + key
}

func sanitizeKeySegment(name string) string {
	name = strings.NewReplacer("/", "_", "\\", "_").Replace(strings.TrimSpace(name))
	if name == "" {
		return "file"
	}
	return name
}

// cleanRelPath splits a client-supplied relative path, dropping empty, "." and ".." segments.
func cleanRelPath(relPath string) []string {
	var out []string
	for _, seg := range strings.Split(filepath.ToSlash(relPath), "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		out = append(out, seg)
	}
	return out
}
