package handlers

import (
	"fmt"
	"net/http"

	"github.com/anvitha0403/peershare/dto"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/response"
	"github.com/anvitha0403/peershare/utils/security"

	"github.com/google/uuid"
)

func (h *Handlers) DownloadFolderHandler(w http.ResponseWriter, r *http.Request) {
	folderIDStr := r.PathValue("id")
	pinCode := r.URL.Query().Get("pin")
	folderId, err := uuid.Parse(folderIDStr)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}

	folder, err := h.services.GetFolder(folderId)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusNotFound, "Folder not found")
		return
	}

	if folder.Pin != nil && *folder.Pin != "" {
		if pinCode == "" {
			response.ApplicationJsonError(w, http.StatusUnauthorized, "PIN code required")
			return
		}

		verified := security.CheckPasswordHash(pinCode, *folder.Pin)
		if !verified {
			response.ApplicationJsonError(w, http.StatusUnauthorized, "Incorrect PIN code")
			return
		}
	}

	// Create zip in memory buffer first to ensure it's valid before sending headers
	zipBuf, err := h.services.BuildFolderZipBuffer(folder, "")
	if err != nil {
		logger.Error("Error creating zip: %v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "Failed to create zip file")
		return
	}

	// Only set headers if zip was created successfully
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s.zip\"", folder.Name))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", zipBuf.Len()))
	w.WriteHeader(http.StatusOK)

	// Write zip to response
	if _, err := zipBuf.WriteTo(w); err != nil {
		logger.Error("Error writing zip to response: %v", err)
	}
}

func (h *Handlers) DeleteFolderHandler(w http.ResponseWriter, r *http.Request) {
	folderIDStr := r.PathValue("id")
	folderId, err := uuid.Parse(folderIDStr)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}
	err = h.services.DeleteFolder(folderId)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusInternalServerError, fmt.Sprintf("error couldn't delete file:%v", err))
		return
	}
	response.ApplicationJsonError(w, http.StatusOK, fmt.Sprintf("deleted folder:%s", folderIDStr))
}

func (h *Handlers) GetRootFilesAndFoldersHandler(w http.ResponseWriter, r *http.Request) {
	rootFolder, err := h.services.GetRoot()
	if err != nil {
		logger.Error("Failed to get root folder:%v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "Failed to get root folder")
		return
	}

	response.ApplicationJson(w, http.StatusOK, dto.CreateResponseBody(*rootFolder))
}

func (h *Handlers) GetFolderHandler(w http.ResponseWriter, r *http.Request) {
	folderIDStr := r.PathValue("id")
	pinCode := r.URL.Query().Get("pin")
	folderId, err := uuid.Parse(folderIDStr)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}
	folderMeta, err := h.services.GetFolder(folderId)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusNotFound, "Folder not found")
		return
	}
	if folderMeta.Pin != nil && *folderMeta.Pin != "" {
		if pinCode == "" {
			response.ApplicationJsonError(w, http.StatusUnauthorized, "PIN code ruired")
			return
		}
		verified := security.CheckPasswordHash(pinCode, *folderMeta.Pin)
		if !verified {
			response.ApplicationJsonError(w, http.StatusUnauthorized, "Incorrect PIN code")
			return
		}
	}

	response.ApplicationJson(w, http.StatusOK, dto.CreateResponseBody(*folderMeta))
}
