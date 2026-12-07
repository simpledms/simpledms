package tagging

// TODO rename to FileActions?
type AssignedTagActions struct {
	List                  *ListAssignedTagsPartial
	ListItem              *ListItemAssignedTagsPartial
	CreateAndAssignTagCmd *CreateAndAssignTagCmd // TODO on FileActions or TagActions
	Edit                  *EditAssignedTagsPartial
	EditListItem          *EditAssignedTagsItemPartial
	Count                 *CountAssignedTagsPartial

	// TODO move to FileActions
	AssignTagCmd   *AssignTagCmd
	UnassignTagCmd *UnassignTagCmd
}
