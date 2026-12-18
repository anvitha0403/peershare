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
func (s *Service) PresignUploads(ctx context.Context, req PresignRequest) ([]PresignedUpload, error) {
	if !s.IsCloud() {
		return nil, ErrCloudModeOnly
	}
	if len(req.Files) == 0 {
		return nil, errors.New("no files provided")
	}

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

	rootID, rootPrefix, err := s.cloudParent(req.ParentID)
	if err != nil {
		return nil, err
	}

	var rootOverride string
	if req.IsFolder {
		rootOverride = s.resolveRootFolderName(relPaths, req.DisplayName, req.ParentID)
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
			folderID, folderPrefix, err = s.ensureCloudFolder(folderID, folderPrefix, dir, pinPtr)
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

		uploadURL, err := s.store.PresignPut(ctx, key, presignUploadTTL)
		if err != nil {
			return nil, fmt.Errorf("could not presign upload: %w", err)
		}
		results = append(results, PresignedUpload{FileID: fileID, UploadURL: uploadURL})
	}

	return results, nil
}

// ConfirmUpload verifies that a pending file's bytes reached the store and marks it uploaded.
// Confirming an already uploaded file is a no-op.
func (s *Service) ConfirmUpload(ctx context.Context, fileID uuid.UUID) error {
	if !s.IsCloud() {
		return ErrCloudModeOnly
	}

	file, err := s.repository.GetFile(fileID)
	if err != nil {
		return err
	}
	if file.Status == model.FileStatusUploaded {
		return nil
	}

	size, err := s.store.Head(ctx, file.Path)
	if errors.Is(err, storage.ErrObjectNotFound) {
		return ErrUploadMissing
	}
	if err != nil {
		return err
	}

	if size > getMaxUploadSize() {
		_ = s.store.Delete(ctx, file.Path)
		_ = s.repository.DeleteFile(fileID)
		return ErrFileTooLarge
	}

	return s.repository.MarkFileUploaded(fileID, size)
}

// PresignDownloadURL returns a short-lived URL the client can GET directly from the store.
func (s *Service) PresignDownloadURL(ctx context.Context, file *model.File) (string, error) {
	if !s.IsCloud() {
		return "", ErrCloudModeOnly
	}
	return s.store.PresignGet(ctx, file.Path, file.Name, presignDownloadTTL)
}

// RemoveStoredFile deletes a file's bytes from whichever backend is active.
func (s *Service) RemoveStoredFile(ctx context.Context, file *model.File) error {
	if s.IsCloud() {
		return s.store.Delete(ctx, file.Path)
	}
	return os.Remove(file.Path)
}

// removeStoredFolder deletes every object under a folder's prefix in cloud mode.
// Local folders are removed by the caller with os.RemoveAll.
func (s *Service) removeStoredFolder(ctx context.Context, folder *model.Folder) error {
	if folder.Path == "" {
		return errors.New("refusing to delete folder with an empty storage prefix")
	}
	return s.store.DeletePrefix(ctx, folder.Path+"/")
}

// openStoredFile opens a file's bytes for reading from whichever backend is active. The caller must close it.
func (s *Service) openStoredFile(ctx context.Context, path string) (io.ReadCloser, error) {
	if s.IsCloud() {
		return s.store.Get(ctx, path)
	}
	return os.Open(path)
}

// cloudParent resolves the folder that new uploads go into and the key prefix it maps to.
// The root folder maps to an empty prefix, so its children sit at the top of the bucket.
func (s *Service) cloudParent(parentID *uuid.UUID) (uuid.UUID, string, error) {
	root, err := s.repository.GetRoot()
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("could not get root folder: %w", err)
	}
	if parentID == nil || *parentID == root.ID {
		return root.ID, "", nil
	}
	folder, err := s.repository.GetFolder(*parentID)
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("parent folder not found: %w", err)
	}
	return folder.ID, folder.Path, nil
}

// ensureCloudFolder returns the existing child folder with the given name, creating it when missing.
func (s *Service) ensureCloudFolder(parentID uuid.UUID, parentPrefix, name string, pin *string) (uuid.UUID, string, error) {
	if existing, err := s.repository.GetFolderByNameAndParent(name, &parentID); err == nil && existing != nil {
		return existing.ID, existing.Path, nil
	}

	prefix := name
	if parentPrefix != "" {
		prefix = parentPrefix + "/" + name
	}
	folder := model.Folder{
		ID:        uuid.New(),
		Name:      name,
		Path:      prefix,
		ParentID:  &parentID,
		CreatedAt: time.Now(),
		Pin:       pin,
	}
	if err := s.repository.CreateFolder(&folder); err != nil {
		return uuid.Nil, "", fmt.Errorf("could not create folder %q: %w", name, err)
	}
	return folder.ID, prefix, nil
}

// objectKey places each file under its own UUID directory so identical names in one folder never collide.
func objectKey(dirPrefix string, fileID uuid.UUID, fileName string) string {
	base := fileID.String() + "/" + sanitizeKeySegment(fileName)
	if dirPrefix == "" {
		return base
	}
	return dirPrefix + "/" + base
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
