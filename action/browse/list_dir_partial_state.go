package browse

type ListDirPartialState struct {
	ListFilterTagsPartialState
	DocumentTypeFilterPartialState
	PropertiesFilterState
	FileTypes []string `url:"file_types,omitempty"`

	// TODO move to dedicated struct?
	// SpaceIDs []int64 `url:"space_ids,omitempty"` // shared with DocumentTypeFilterPartialState

	SearchQuery     string `url:"q,omitempty"`
	searchQueryRaw  string
	HideDirectories bool `url:"hide_directories,omitempty"`
	HideFiles       bool `url:"hide_files,omitempty"`
	IsRecursive     bool `url:"recursive,omitempty"`
	// FolderMode      bool   `url:"folder_mode,omitempty"`

	// used in JS, thus don't change URL and as param name below
	// TODO multiple?
	ActiveSideSheet string `url:"side_sheet,omitempty"`
	FilterTab       string `url:"filter_tab,omitempty"`
	SortBy          string `url:"sort_by,omitempty"` // TODO enum

	// TODO does offset belong to state? in url, but not really state...
	// Offset int `url:"offset,omitempty"`

	// Order           string `url:"order,omitempty"`

	// OpenDialog string `url:"dialog,omitempty"`

	// not sure if necessary, probably read from DB (user config) and impl switch view?
	// store per folder? recursively? with a global fallback per user, maybe per user and folder
	// ViewType viewtype.ViewType
}

func (qq *ListDirPartialState) isSortedByDate() bool {
	return qq.SortBy == sortByNewestFirst || qq.SortBy == sortByOldestFirst
}

func (qq *ListDirPartialState) hasActiveSearch() bool {
	return qq.SearchQuery != ""
}

// search is not part of the filters because it has its own field in the app bar
func (qq *ListDirPartialState) hasActiveFilter() bool {
	return qq.DocumentTypeID != 0 || len(qq.CheckedTagIDs) > 0 ||
		qq.PropertyFilterCount() > 0 || len(qq.FileTypes) > 0
}

func (qq *ListDirPartialState) resetFilters() {
	qq.DocumentTypeID = 0
	qq.CheckedTagIDs = nil
	qq.PropertyValues = nil
	qq.FileTypes = nil
}

func (qq *ListDirPartialState) normalizeSortBy() {
	if qq.SortBy == sortByRank && !qq.hasActiveSearch() {
		qq.SortBy = ""
	}
}
