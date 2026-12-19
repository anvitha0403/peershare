package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/anvitha0403/peershare/services"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/response"
	"github.com/anvitha0403/peershare/utils/security"
	"github.com/google/uuid"
)

const presignRequestLimit = 1 << 20 // 1 MiB of JSON metadata is far more than any batch needs

type presignFileBody struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
}

type presignRequestBody struct {
	ParentID    string            `json:"parent_id"`
	PinCode     string            `json:"pin_code"`
	DisplayName string            `json:"display_name"`
	Type        string            `json:"type"`
	Files       []presignFileBody `json:"files"`
}

type presignedFileBody struct {
	FileID    uuid.UUID `json:"file_id"`
	UploadURL string    `json:"upload_url"`
}

type presignResponseBody struct {
	Files []presignedFileBody `json:"files"`
}

// ModeHandler tells the frontend which storage mode the server runs in.
func (h *Handlers) ModeHandler(w http.ResponseWriter, r *http.Request) {
	mode := "local"
	if h.services.IsCloud() {
		mode = "cloud"
	}
	logger.Debug("mode requested: %s", mode)
	response.ApplicationJson(w, http.StatusOK, map[string]string{"mode": mode})
}

// PresignUploadHandler creates pending file records and returns presigned PUT URLs (cloud mode only).
func (h *Handlers) PresignUploadHandler(w http.ResponseWriter, r *http.Request) {
	if !h.services.IsCloud() {
		response.ApplicationJsonError(w, http.StatusBadRequest, "presigned uploads are only available in cloud mode")
		return
	}
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}

	var body presignRequestBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, presignRequestLimit)).Decode(&body); err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(body.Files) == 0 {
		response.ApplicationJsonError(w, http.StatusBadRequest, "no files provided")
		return
	}

	req := services.PresignRequest{
		DisplayName: body.DisplayName,
		IsFolder:    body.Type == "folder",
	}
	switch body.Type {
	case "file", "files", "folder":
	default:
		response.ApplicationJsonError(w, http.StatusBadRequest, fmt.Sprintf("invalid upload type: %q", body.Type))
		return
	}

	if body.ParentID != "" {
		parentID, err := uuid.Parse(body.ParentID)
		if err != nil {
			response.ApplicationJsonError(w, http.StatusBadRequest, "invalid folder id")
			return
		}
		req.ParentID = &parentID
	}

	if body.PinCode != "" {
		hashed, err := security.HashPassword(body.PinCode)
		if err != nil {
			logger.Error("could not hash pin code: %v", err)
			response.ApplicationJsonError(w, http.StatusInternalServerError, "could not process pin code")
			return
		}
		req.PinCode = hashed
	}

	for _, f := range body.Files {
		relPath := f.Name
		if f.Path != "" {
			relPath = f.Path
		}
		if relPath == "" {
			response.ApplicationJsonError(w, http.StatusBadRequest, "every file needs a name or path")
			return
		}
		if f.Size < 0 {
			response.ApplicationJsonError(w, http.StatusBadRequest, fmt.Sprintf("invalid size for %q", relPath))
			return
		}
		req.Files = append(req.Files, services.PresignFile{RelPath: relPath, Size: f.Size, MIMEType: f.ContentType})
	}

	logger.Info("presign requested by owner %s: type=%s files=%d", owner, body.Type, len(req.Files))
	uploads, err := h.services.PresignUploads(r.Context(), owner, req)
	if err != nil {
		logger.Error("presign failed for owner %s: %v", owner, err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "could not prepare upload")
		return
	}

	out := presignResponseBody{Files: make([]presignedFileBody, 0, len(uploads))}
	for _, u := range uploads {
		out.Files = append(out.Files, presignedFileBody{FileID: u.FileID, UploadURL: u.UploadURL})
	}
	logger.Info("presign issued %d upload URL(s) for owner %s", len(out.Files), owner)
	response.ApplicationJson(w, http.StatusOK, out)
}

// ConfirmUploadHandler marks a pending file as uploaded once its bytes exist in the store (cloud mode only).
func (h *Handlers) ConfirmUploadHandler(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	fileID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}

	logger.Info("confirm upload requested for file %s by owner %s", fileID, owner)
	err = h.services.ConfirmUpload(r.Context(), owner, fileID)
	switch {
	case err == nil:
		logger.Info("upload confirmed for file %s", fileID)
		response.String(w, http.StatusOK, "upload confirmed")
	case errors.Is(err, services.ErrCloudModeOnly):
		response.ApplicationJsonError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, services.ErrUploadMissing):
		response.ApplicationJsonError(w, http.StatusConflict, err.Error())
	case errors.Is(err, services.ErrFileTooLarge):
		response.ApplicationJsonError(w, http.StatusRequestEntityTooLarge, err.Error())
	default:
		logger.Error("confirm upload %s failed: %v", fileID, err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "could not confirm upload")
	}
}
