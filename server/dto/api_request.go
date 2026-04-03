package dto

import (
	"mime/multipart"

	"github.com/google/uuid"
)

type UploadRequestBody struct {
	FileHeaders    []*multipart.FileHeader
	DisplayName    string     `json:"display_name,omitempty" form:"display_name"`
	Pin        string     `json:"pin,omitempty" form:"pin"`
	ParentFolderID *uuid.UUID `json:"parent_folder_id,omitempty" form:"parent_id"`
	ContentType    string     `json:"contentType,omitempty" form:"contentType"`
}
