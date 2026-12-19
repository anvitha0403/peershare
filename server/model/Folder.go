package model

import (
	"time"

	"github.com/google/uuid"
)

type Folder struct {
	ID        uuid.UUID `json:"id" form:"id"`
	OwnerID   uuid.UUID `json:"-"`
	Name      string    `json:"name" form:"name"`
	Path      string
	Pin   *string    `json:"pin,omitempty"`
	CreatedAt time.Time  `json:"created_at" form:"created_at"`
	Size      int64      `json:"size" form:"size"`
	ParentID  *uuid.UUID `json:"parent_id,omitempty" form:"parent_id"`
	SubFolder []Folder   `json:"folders" form:"folders"`
	Files     []File     `json:"files" form:"files"`
}
