package browse

type ListFilterTagsPartialState struct {
	// int instead of int64 because of query (sql.InInts)
	// TODO is this okay? should be if we run on 64 bit system
	CheckedTagIDs []int `url:"tag_ids,omitempty"` // shared with DocumentTypeFilterPartialState
}
