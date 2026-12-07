package browse

type DocumentTypeFilterPartialState struct {
	DocumentTypeID int64 `url:"document_type_id,omitempty"`
	// CheckedTagIDs  []int `url:"tag_ids,omitempty"` // shared with ListFilterTagsPartialState
}
