package tagging

type SubTagActions struct {
	// TODO is name unique enough? only composed tags can have subtags, thus probably?
	List              *ListSubTagsPartial
	Edit              *EditSubTagsPartial
	AssignSubTagCmd   *AssignSubTagCmd
	UnassignSubTagCmd *UnassignSubTagCmd
}
