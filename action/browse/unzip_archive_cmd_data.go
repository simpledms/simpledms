package browse

type UnzipArchiveCmdData struct {
	// TODO show warning that flatten if not in folder mode
	// TODO extracted in current folder
	FileID          string `validate:"required" form_attr_type:"hidden"`
	DeleteOnSuccess bool
	// TargetDirID string // TODO only in FolderMode
	// Flat
}
