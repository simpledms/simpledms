package spaces

type CreateSpaceCmdFormData struct {
	CreateSpaceCmdData  `structs:",flatten"`
	LibraryTemplateKeys []string `form:"library_template_keys"`
}
