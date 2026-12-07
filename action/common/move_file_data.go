package common

// TODO rename to MoveFileCommand or MoveFileCmd?
type MoveFileData struct {
	FileID       string `form_attr_type:"hidden"`
	CurrentDirID string `form_attr_type:"hidden"`
}
