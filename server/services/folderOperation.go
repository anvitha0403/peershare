package services

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anvitha0403/peershare/model"
	"github.com/bytedance/gopkg/util/logger"

	"github.com/google/uuid"
)

func (s *Service) DeleteFolder(folderID uuid.UUID) error {
	folder, err := s.repository.GetFolder(folderID)
	if err != nil {
		return fmt.Errorf("error loading error:%v", err)
	}
	if s.IsCloud() {
		if err := s.removeStoredFolder(context.Background(), folder); err != nil {
			return err
		}
	} else if err := os.RemoveAll(folder.Path); err != nil {
		return err
	}
	return s.repository.DeleteFolder(folderID)
}

func (s *Service) GetFolder(folderID uuid.UUID) (*model.Folder, error) {
	folder, err := s.repository.GetFolder(folderID)
	if err != nil {
		return nil, fmt.Errorf("error loading folder:%v", err)
	}
	return folder, nil
}

func (s *Service) GetRoot() (*model.Folder, error) {
	rootFolder, err := s.repository.GetRoot()
	if err != nil {
		return nil, fmt.Errorf("error loading root folder:%v", err)
	}
	return rootFolder, nil
}

func (s *Service) GetFolderContentByID(folderID uuid.UUID) ([]model.File, []model.Folder, error) {
	folder, err := s.repository.GetFolder(folderID)
	if err != nil {
		return nil, nil, err
	}
	files := folder.Files
	subFolders := folder.SubFolder
	return files, subFolders, nil
}

func (s *Service) resolveRootFolderName(relPaths []string, displayName string, parentFolderID *uuid.UUID) string {
	baseName := strings.TrimSpace(displayName)
	if baseName == "" {
		if len(relPaths) == 0 {
			return ""
		}
		parts := strings.Split(filepath.ToSlash(relPaths[0]), "/")
		if len(parts) > 1 {
			baseName = parts[0]
		}
	}

	if baseName == "" {
		return ""
	}

	name := baseName
	if existing, err := s.repository.GetFolderByNameAndParent(name, parentFolderID); err == nil && existing != nil {
		for i := 1; ; i++ {
			candidate := fmt.Sprintf("%s (%d)", baseName, i)
			if existing, err := s.repository.GetFolderByNameAndParent(candidate, parentFolderID); err != nil || existing == nil {
				name = candidate
				break
			}
		}
	}

	return name
}

// SaveFolder saves an entire folder structure with nested files and subfolders
// Parameters:
// - c: Gin context for accessing request data and multipart form
// - files: Array o file headers from the multipart form
// - pathsList: Array o relative paths corresponding to each file
// - parentFolderID: UUID o the parent folder where this structure will be created
// - pinCode: Optional PIN code for file protection
// Returns error if folder creation, file save, or database operations fail
func (s *Service) SaveFolder(files []*multipart.FileHeader, pathsList []string, parentFolderID *uuid.UUID, pinCode string, displayName string) error {
	// Determine the base path for saving files
	var basePath string

	if parentFolderID != nil {
		// Look up the parent folder to get its path
		parentFolder, err := s.repository.GetFolder(*parentFolderID)
		if err != nil {
			logger.Warn("Parent folder with ID %s not found: %v", parentFolderID.String(), err)
			return fmt.Errorf("parent folder not found: %w", err)
		}
		// Use the parent folder's path as the base
		basePath = parentFolder.Path
	} else {
		// No parent folder specified, use the Root folder path
		rootFolder, err := s.repository.GetRoot()
		if err != nil {
			return fmt.Errorf("could not get root folder: %w", err)
		}
		basePath = rootFolder.Path
	}

	// Track the current parent ID as we traverse the folder structure
	currentParentID := parentFolderID

	relPaths := make([]string, len(files))
	for i, fileHeader := range files {
		relPaths[i] = fileHeader.Filename
		if i < len(pathsList) && pathsList[i] != "" {
			relPaths[i] = pathsList[i]
		}
	}
	rootNameOverride := s.resolveRootFolderName(relPaths, displayName, parentFolderID)

	// Iterate through each file and its corresponding path

	for i, fileHeader := range files {
		// Determine the relative path for this file
		relPath := fileHeader.Filename

		if i < len(pathsList) && pathsList[i] != "" {
			relPath = pathsList[i]
		}

		// Split the path into components (e.g., "folder/sub/file.txt" -> ["folder", "sub", "file.txt"])
		parts := strings.Split(filepath.ToSlash(relPath), "/")
		if rootNameOverride != "" {
			if len(parts) > 1 {
				parts[0] = rootNameOverride
			} else if len(parts) == 1 {
				parts = []string{rootNameOverride, parts[0]}
			}
			relPath = filepath.ToSlash(filepath.Join(parts...))
		}
		currentParentID = parentFolderID

		// If there are folders in the path, create/find them in the database
		if len(parts) > 1 {
			for _, folderName := range parts[:len(parts)-1] {
				// Check if folder already exists under current parent
				existingFolder, err := s.repository.GetFolderByNameAndParent(folderName, currentParentID)
				if err == nil && existingFolder != nil {
					// Folder exists, use its ID as the parent for the next level
					currentParentID = &existingFolder.ID
				} else {
					// Folder doesn't exist, create it
					newFolderID := uuid.New()

					// Build the physical path for this folder
					var folderPath string
					if currentParentID != nil {
						// Get the current parent's path
						currentParent, err := s.repository.GetFolder(*currentParentID)
						if err != nil {
							logger.Errorf("Failed to get parent folder: %v", err)
							continue
						}
						folderPath = filepath.Join(currentParent.Path, folderName)
					} else {
						folderPath = filepath.Join(basePath, folderName)
					}

					// Create the physical directory on disk
					if err := os.MkdirAll(folderPath, os.ModePerm); err != nil {
						logger.Error("Failed to create directory %s: %v", folderPath, err)
						continue
					}

					// Create folder record in database
					var folderPin *string
					if pinCode != "" {
						folderPin = &pinCode
					}
					newFolder := model.Folder{
						ID:        newFolderID,
						Name:      folderName,
						Path:      folderPath,
						ParentID:  currentParentID,
						CreatedAt: time.Now(),
						Pin:       folderPin,
					}
					if err := s.repository.CreateFolder(&newFolder); err != nil {
						logger.Errorf("Failed to create folder record %s: %v", folderName, err)
						continue
					}

					// Update current parent to the newly created folder
					currentParentID = &newFolderID
				}
			}
		}

		// Now save the file using the SaveFile function
		// The file will be saved under the currentParentID (which is the deepest folder in the path)
		finalPath := filepath.Join(basePath, relPath)

		err := s.SaveUploadedFile(fileHeader, finalPath)
		if err != nil {
			return err
		}
		if err := s.SaveFile(fileHeader.Filename, finalPath, pinCode, *currentParentID); err != nil {
			logger.Error("Failed to save file %s: %v", fileHeader.Filename, err)
			// Continue with other files even if one fails
			continue
		}
	}

	logger.Info("Successfully uploaded folder structure with %d files", len(files))
	return nil
}

func (s *Service) BuildFolderZipBuffer(folder *model.Folder, basePath string) (*bytes.Buffer, error) {
	logger.Debugf("Building zip buffer for folder: %s, files: %d, subfolders: %d", folder.Name, len(folder.Files), len(folder.SubFolder))
	buf := &bytes.Buffer{}
	zipWriter := zip.NewWriter(buf)

	if err := s.addFolderToZip(folder, basePath, zipWriter); err != nil {
		zipWriter.Close()
		return nil, err
	}

	// Close the zip writer to finalize and flush all data
	if err := zipWriter.Close(); err != nil {
		return nil, fmt.Errorf("error closing zip: %v", err)
	}

	logger.Debugf("Zip buffer created successfully, size: %d bytes", buf.Len())
	return buf, nil
}

func (s *Service) addFolderToZip(folder *model.Folder, basePath string, zipWriter *zip.Writer) error {
	for _, file := range folder.Files {
		srcFile, err := s.openStoredFile(context.Background(), file.Path)
		if err != nil {
			logger.Errorf("Failed to open file %s: %v", file.Path, err)
			continue
		}

		zipPath := filepath.ToSlash(filepath.Join(basePath, file.Name))
		zipFile, err := zipWriter.Create(zipPath)
		if err != nil {
			srcFile.Close()
			return err
		}

		if _, err := io.Copy(zipFile, srcFile); err != nil {
			srcFile.Close()
			return err
		}
		srcFile.Close()
	}

	for _, subFolder := range folder.SubFolder {
		fullSubFolder, err := s.repository.GetFolder(subFolder.ID)
		if err != nil {
			logger.Errorf("Failed to fetch subfolder %s: %v", subFolder.Name, err)
			continue
		}

		newBasePath := filepath.ToSlash(filepath.Join(basePath, subFolder.Name))
		if err := s.addFolderToZip(fullSubFolder, newBasePath, zipWriter); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) CreateFolderZip(folder *model.Folder, basePath string, responseWriter http.ResponseWriter) error {
	zipBuf, err := s.BuildFolderZipBuffer(folder, basePath)
	if err != nil {
		return fmt.Errorf("error creating zip: %v", err)
	}

	if _, err := zipBuf.WriteTo(responseWriter); err != nil {
		return fmt.Errorf("error writing zip to response: %v", err)
	}

	return nil
}
