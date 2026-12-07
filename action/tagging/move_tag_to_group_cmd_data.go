package tagging

type MoveTagToGroupCmdData struct {
	TagID      int64 `form_attr_type:"hidden"`
	GroupTagID int64 `form_attr_type:"hidden"`
}
