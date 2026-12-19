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
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	folderIDStr := r.PathValue("id")
	pinCode := r.URL.Query().Get("pin")
	folderId, err := uuid.Parse(folderIDStr)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}
	logger.Info("folder download requested for %s by owner %s", folderId, owner)

	folder, err := h.services.GetFolder(owner, folderId)
	if err != nil {
		logger.Warn("folder download: folder %s not found for owner %s: %v", folderId, owner, err)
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
	zipBuf, err := h.services.BuildFolderZipBuffer(owner, folder, "")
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
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	folderIDStr := r.PathValue("id")
	folderId, err := uuid.Parse(folderIDStr)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}
	logger.Info("delete folder requested for %s by owner %s", folderId, owner)
	err = h.services.DeleteFolder(owner, folderId)
	if err != nil {
		logger.Error("delete folder %s failed: %v", folderId, err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, fmt.Sprintf("error couldn't delete file:%v", err))
		return
	}
	response.ApplicationJsonError(w, http.StatusOK, fmt.Sprintf("deleted folder:%s", folderIDStr))
}

func (h *Handlers) GetRootFilesAndFoldersHandler(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	logger.Info("home folder listing requested by owner %s", owner)
	rootFolder, err := h.services.GetRoot(owner)
	if err != nil {
		logger.Error("Failed to get root folder:%v", err)
		response.ApplicationJsonError(w, http.StatusInternalServerError, "Failed to get root folder")
		return
	}

	response.ApplicationJson(w, http.StatusOK, dto.CreateResponseBody(*rootFolder))
}

func (h *Handlers) GetFolderHandler(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.ownerOf(w, r)
	if !ok {
		return
	}
	folderIDStr := r.PathValue("id")
	pinCode := r.URL.Query().Get("pin")
	folderId, err := uuid.Parse(folderIDStr)
	if err != nil {
		response.ApplicationJsonError(w, http.StatusBadRequest, "Invalid UUID format")
		return
	}
	folderMeta, err := h.services.GetFolder(owner, folderId)
	if err != nil {
		logger.Warn("folder %s not found for owner %s: %v", folderId, owner, err)
		response.ApplicationJsonError(w, http.StatusNotFound, "Folder not found")
		return
	}
	logger.Info("folder %s listing requested by owner %s", folderId, owner)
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
