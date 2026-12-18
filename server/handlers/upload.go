package handlers

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/anvitha0403/peershare/dto"
	"github.com/anvitha0403/peershare/repository"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/path"
	"github.com/anvitha0403/peershare/utils/response"
	"github.com/anvitha0403/peershare/utils/security"
	"github.com/google/uuid"
)

func (h *Handlers) parseUploadForm(r *http.Request) (dto.UploadRequestBody, string, error) {
	var requestBody dto.UploadRequestBody
	var basePath string

	err := r.ParseMultipartForm(32 << 20) // 32MB
	if err != nil {
		return dto.UploadRequestBody{}, "", fmt.Errorf("multipart form: %w", err)
	}

	requestBody.FileHeaders = r.MultipartForm.File["files"]
	requestBody.Pin = r.PostFormValue("pin_code")
	if requestBody.Pin == "" {
		requestBody.Pin = r.PostFormValue("pinCode")
	}

	requestBody.DisplayName = strings.TrimSpace(r.PostFormValue("display_name"))
	if requestBody.DisplayName == "" {
		requestBody.DisplayName = strings.TrimSpace(r.PostFormValue("fileName"))
	}

	folderIdStr := r.PostFormValue("parent_id")
	if folderIdStr == "" {
		folderIdStr = r.PostFormValue("folderId")
	}

	requestBody.ContentType = r.PostFormValue("contentType")
	if requestBody.ContentType == "" {
		requestBody.ContentType = r.PostFormValue("type")
	}

	if requestBody.Pin != "" {
		requestBody.Pin, err = security.HashPassword(requestBody.Pin)
		if err != nil {
			return dto.UploadRequestBody{}, "", fmt.Errorf("error parsing pin code: %w", err)
		}
	}

	if folderIdStr != "" {
		parsed, err := uuid.Parse(folderIdStr)
		if err != nil {
			return dto.UploadRequestBody{}, "", fmt.Errorf("invalid folder id: %w", err)
		}
		requestBody.ParentFolderID = &parsed
	}

	basePath, err = path.GetFilesPath()
	if err != nil {
		logger.Error("Could not get default path: %v", err)
		basePath = ""
	}
	return requestBody, basePath, nil
}

func (h *Handlers) UploadHandler(w http.ResponseWriter, r *http.Request) {
	if h.services.IsCloud() {
		response.ApplicationJsonError(w, http.StatusBadRequest, "in cloud mode, use POST /upload/presign and then PUT the bytes to the returned URL")
		return
	}

	requestBody, basePath, err := h.parseUploadForm(r)
	if err != nil {
		logger.Warn("upload parse error: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, err.Error())
		return
	}

	switch requestBody.ContentType {
	case "file":
		if len(requestBody.FileHeaders) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "No file provided")
			return
		}
		if err := h.handleSingleFile(requestBody, basePath); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, err.Error())
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "File uploaded successfully!")
	case "files":
		if len(requestBody.FileHeaders) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "No files provided")
			return
		}
		if err := h.handleMultipleFiles(requestBody, basePath); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, err.Error())
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "%d files uploaded successfully!", len(requestBody.FileHeaders))
	case "folder":
		if len(requestBody.FileHeaders) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "No files provided")
			return
		}
		pathsList := r.MultipartForm.Value["paths"]

		if requestBody.ParentFolderID == nil {
			requestBody.ParentFolderID = &repository.RootFolderID
		}
		if err := h.services.SaveFolder(requestBody.FileHeaders, pathsList, requestBody.ParentFolderID, requestBody.Pin, requestBody.DisplayName); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintf(w, "Failed to upload folder: %v", err)
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "Folder uploaded successfully with %d files!", len(requestBody.FileHeaders))
	default:
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, "Invalid upload type: %s", requestBody.ContentType)
	}
}

func uniqueDiskName(original string) string {

	sanetizedName := filepath.Base(original)

	ext := filepath.Ext(sanetizedName)
	base := strings.TrimSuffix(sanetizedName, ext)
	if base == "" {
		base = "upload"
	}
	return fmt.Sprintf("%s-%s%s", base, uuid.New().String(), ext)
}

func (h *Handlers) handleSingleFile(requestBody dto.UploadRequestBody, basePath string) error {
	var targetDir string
	var fileFolderID uuid.UUID

	if requestBody.ParentFolderID != nil {
		folder, err := h.services.GetFolder(*requestBody.ParentFolderID)
		if err != nil {
			return fmt.Errorf("folder not found: %w", err)
		}
		targetDir = folder.Path
		fileFolderID = folder.ID
	} else {
		rootFolder, err := h.services.GetRoot()
		if err != nil {
			return fmt.Errorf("no root folder available for upload: %w", err)
		}
		targetDir = rootFolder.Path
		fileFolderID = rootFolder.ID
	}

	fileHeader := requestBody.FileHeaders[0]
	diskPath := filepath.Join(targetDir, uniqueDiskName(fileHeader.Filename))
	if err := h.services.SaveUploadedFileAndCreateRecord(fileHeader, diskPath, requestBody.Pin, fileFolderID, requestBody.DisplayName); err != nil {
		return fmt.Errorf("save upload: %w", err)
	}
	return nil
}

func (h *Handlers) handleMultipleFiles(requestBody dto.UploadRequestBody, basePath string) error {
	var targetDir string
	var fileFolderID uuid.UUID

	if requestBody.ParentFolderID != nil {
		f, err := h.services.GetFolder(*requestBody.ParentFolderID)
		if err != nil {
			return fmt.Errorf("folder not found: %w", err)
		}
		targetDir = f.Path
		fileFolderID = f.ID
	} else {
		rootFolder, err := h.services.GetRoot()
		if err != nil {
			return fmt.Errorf("no root folder available for upload: %w", err)
		}
		targetDir = rootFolder.Path
		fileFolderID = rootFolder.ID
	}

	for _, fh := range requestBody.FileHeaders {
		diskPath := filepath.Join(targetDir, uniqueDiskName(fh.Filename))

		if err := h.services.SaveUploadedFileAndCreateRecord(fh, diskPath, requestBody.Pin, fileFolderID, ""); err != nil {
			logger.Error("failed saving upload for %s: %v", fh.Filename, err)
			continue
		}
	}
	return nil
}
