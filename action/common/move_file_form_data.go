package common

type MoveFileFormData struct {
	MoveFileData  `structs:",flatten"`
	NewFolderName string `form_leading_icon:"create_new_folder"`        // TODO jumps around on selection with autofocus... `form_attrs:"autofocus"`
	Filename      string `validate:"required" form_leading_icon:"edit"` // TODO or `save` or `edit`?
}
