package model

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	FileStatusPending  = "pending"
	FileStatusUploaded = "uploaded"
)

type File struct {
	ID        uuid.UUID `json:"id"`
	OwnerID   uuid.UUID `json:"-"`
	FolderID  uuid.UUID `json:"folder_id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Pin       *string   `json:"pin,omitempty"`
	Extension string    `json:"extension"`
	MIMEType  string    `json:"mime_type"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func GetExtension(fileName string) string {
	dot := strings.LastIndex(fileName, ".")
	if dot == -1 {
		return ""
	}
	return fileName[dot+1:]
}
