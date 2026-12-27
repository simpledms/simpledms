package documenttype

type ImportFromLibraryCmdFormData struct {
	ImportFromLibraryCmdData `structs:",flatten"`
	TemplateKeys             []string `validate:"required" form:"library_template_keys" form_required_message:"Please select at least one document type."`
}
