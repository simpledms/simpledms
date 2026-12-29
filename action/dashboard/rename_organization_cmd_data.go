package dashboard

type RenameOrganizationCmdData struct {
	Name string `validate:"required,max=80" form_attrs:"autofocus"`
}
