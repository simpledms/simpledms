package tagging

type CreateAndAssignTagCmdData struct {
	FileID           string `form_attr_type:"hidden"`
	CreateTagCmdData `structs:",flatten"`
}
