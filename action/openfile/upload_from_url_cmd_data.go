package openfile

type UploadFromURLCmdData struct {
	URL          string `form:"url" validate:"required"`
	Source       string `form:"source"`
	PermissionID string `form:"permission_id"`
}
