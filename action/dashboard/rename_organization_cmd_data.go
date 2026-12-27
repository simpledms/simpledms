package dashboard

type RenameOrganizationCmdData struct {
	Name string `validate:"required" form_attrs:"autofocus"`
}
