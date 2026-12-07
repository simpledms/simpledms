package managespaceusers

type UnassignUserFromSpaceCmdData struct {
	// TODO or assignment ID?
	UserAssignmentID int64 `validate:"required"`
}
