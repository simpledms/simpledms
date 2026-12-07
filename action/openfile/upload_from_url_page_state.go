package openfile

type UploadFromURLPageState struct {
	URL            string `url:"url"`
	Source         string `url:"source"`
	CallbackOrigin string `url:"callback_origin"`
	PermissionID   string `url:"permission_id"`
	FilePath       string `url:"file_path"`
}
