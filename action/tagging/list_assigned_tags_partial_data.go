package tagging

type ListAssignedTagsPartialData struct {
	FileID string
	// TODO enum / const? // TODO abstract config in struct?
	// TODO or as url param like `wrapper`?
	// later stuff like filters might added
	Layout string
}
