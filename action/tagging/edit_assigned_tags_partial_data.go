package tagging

type EditAssignedTagsPartialData struct {
	FileID      string
	ParentTagID int64 // to load group children
}
