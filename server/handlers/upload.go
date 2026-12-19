package handlers

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/anvitha0403/peershare/dto"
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
	owner, ok := h.ownerOf(w, r)
	if !ok {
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
		if err := h.handleSingleFile(owner, requestBody, basePath); err != nil {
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
		if err := h.handleMultipleFiles(owner, requestBody, basePath); err != nil {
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

		if err := h.services.SaveFolder(owner, requestBody.FileHeaders, pathsList, requestBody.ParentFolderID, requestBody.Pin, requestBody.DisplayName); err != nil {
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

// uploadTarget resolves the owner's folder that receives an upload. A nil parent means the home folder.
func (h *Handlers) uploadTarget(owner uuid.UUID, parentID *uuid.UUID) (string, uuid.UUID, error) {
	if parentID != nil {
		folder, err := h.services.GetFolder(owner, *parentID)
		if err != nil {
			return "", uuid.Nil, fmt.Errorf("folder not found: %w", err)
		}
		return folder.Path, folder.ID, nil
	}
	home, err := h.services.GetRoot(owner)
	if err != nil {
		return "", uuid.Nil, fmt.Errorf("no home folder available for upload: %w", err)
	}
	return home.Path, home.ID, nil
}

func (h *Handlers) handleSingleFile(owner uuid.UUID, requestBody dto.UploadRequestBody, basePath string) error {
	targetDir, fileFolderID, err := h.uploadTarget(owner, requestBody.ParentFolderID)
	if err != nil {
		return err
	}

	fileHeader := requestBody.FileHeaders[0]
	diskPath := filepath.Join(targetDir, uniqueDiskName(fileHeader.Filename))
	if err := h.services.SaveUploadedFileAndCreateRecord(owner, fileHeader, diskPath, requestBody.Pin, fileFolderID, requestBody.DisplayName); err != nil {
		return fmt.Errorf("save upload: %w", err)
	}
	return nil
}

func (h *Handlers) handleMultipleFiles(owner uuid.UUID, requestBody dto.UploadRequestBody, basePath string) error {
	targetDir, fileFolderID, err := h.uploadTarget(owner, requestBody.ParentFolderID)
	if err != nil {
		return err
	}

	for _, fh := range requestBody.FileHeaders {
		diskPath := filepath.Join(targetDir, uniqueDiskName(fh.Filename))

		if err := h.services.SaveUploadedFileAndCreateRecord(owner, fh, diskPath, requestBody.Pin, fileFolderID, ""); err != nil {
			logger.Error("failed saving upload for %s: %v", fh.Filename, err)
			continue
		}
	}
	return nil
}
