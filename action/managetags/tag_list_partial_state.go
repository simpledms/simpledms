package managetags

type TagListPartialState struct {
	// IMPORTANT URL name used in code below
	ExpandedGroups []int64 `url:"expanded_groups,omitempty"` // TODO or ExpandedTags?
}
