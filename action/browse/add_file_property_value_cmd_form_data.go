package browse

type AddFilePropertyValueCmdFormData struct {
	AddFilePropertyValueCmdData `structs:",flatten"`
	filePropertyValues          `structs:",flatten"`
}
