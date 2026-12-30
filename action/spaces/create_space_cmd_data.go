package spaces

type CreateSpaceCmdData struct {
	Name              string `validate:"required" form_attrs:"autofocus"`
	Description       string
	AddMeAsSpaceOwner bool
	// FolderMode  bool
	// TODO icon
}
