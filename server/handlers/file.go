package handlers

import (
	"fmt"
	"net/http"
	"os"

	"github.com/anvitha0403/peershare/auth"
	"github.com/anvitha0403/peershare/model"
	"github.com/anvitha0403/peershare/services"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/response"
	"github.com/anvitha0403/peershare/utils/security"

	"github.com/google/uuid"
)

type Handlers struct {
	services *services.Service
}

func NewHandlers(s *services.Service) *Handlers {
	return &Handlers{services: s}
}

// ownerOf returns the logged-in user's ID, or writes 401 and reports false.
func (h *Handlers) ownerOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	owner, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		response.ApplicationJsonError(w, http.StatusUnauthorized, "login required")
		return uuid.Nil, false
	}
	return owner, true
}

func (h Handlers) DownloadFileHandler(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	fileIdStr := r.PathValue("id")
	pinCode := r.URL.Query().Get("pin")

	fileId, err := uuid.Parse(fileIdStr)
	if err != nil {
		logger.Warn("invalid UUID format:%v", err)
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return

	}
	logger.Info("download requested for file %s by owner %s", fileId, owner)

	file, found := h.services.GetFileByID(owner, fileId)
	if !found {
		logger.Warn("File not found")
		response.ApplicationJsonError(w, http.StatusNotFound, "File not found")
		return
	}

	if file.Pin != nil && *file.Pin != "" {

		if pinCode == "" {
			logger.Warn("download of file %s rejected: PIN missing", fileId)
			response.ApplicationJsonError(w, http.StatusUnauthorized, "PIN code ruired")
			return
		}

		verified := security.CheckPasswordHash(pinCode, *file.Pin)
		if !verified {
			logger.Warn("download of file %s rejected: incorrect PIN", fileId)
			response.ApplicationJsonError(w, http.StatusUnauthorized, "Incorrect PIN code")
			return
		}
	}

	logger.Info("Sent %s with size of %d", file.Name, file.Size)

	if h.services.IsCloud() {
		if file.Status != model.FileStatusUploaded {
			logger.Warn("download of file %s rejected: upload not confirmed (status %s)", fileId, file.Status)
			response.ApplicationJsonError(w, http.StatusNotFound, "File not found")
			return
		}
		downloadURL, err := h.services.PresignDownloadURL(r.Context(), file)
		if err != nil {
			logger.Error("could not presign download for %s: %v", file.ID, err)
			response.ApplicationJsonError(w, http.StatusInternalServerError, "Could not create download link")
			return
		}
		logger.Info("redirecting file %s to a presigned download URL", fileId)
		http.Redirect(w, r, downloadURL, http.StatusFound)
		return
	}

	// 1. Set the header to force a download with a specific name
	w.Header().Set("Content-Disposition", "attachment; filename="+file.Name)
	w.Header().Set("Content-Type", "application/octet-stream")

	// 2. Use http.ServeFile to stream the content safely
	http.ServeFile(w, r, file.Path)

}

func (h *Handlers) DeleteFileHandler(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	fileIdStr := r.PathValue("id")
	fileId, err := uuid.Parse(fileIdStr)
	if err != nil {
		logger.Warn("Invalid UUID format:%v", err)
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}
	logger.Info("delete requested for file %s by owner %s", fileId, owner)
	file, found := h.services.GetFileByID(owner, fileId)
	if !found {
		logger.Warn("File not found")
		response.ApplicationJsonError(w, http.StatusNotFound, "File not found")
		return
	}
	if h.services.IsCloud() {
		err = h.services.RemoveStoredFile(r.Context(), file)
	} else {
		logger.Info("removing local file %s", file.Path)
		err = os.Remove(file.Path)
	}
	if err != nil {
		logger.Error("Error deleting file:%v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "Error deleting file")
		return
	}

	err = h.services.DeleteFileFromDB(owner, fileId)
	if err != nil {
		logger.Error("Error deleting file from db:%v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "Error deleting file from db")
		return
	}

	logger.Info("Deleted file with ID:%s ", fileIdStr)
	response.String(w, http.StatusOK, fmt.Sprintf("File '%s' deleted successfully", file.Name))
}
