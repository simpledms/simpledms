package inbox

import (
	"github.com/simpledms/simpledms/model/main/common/filesource"
	"github.com/simpledms/simpledms/util/sqlutil"
)

type FilesListPartialState struct {
	SearchQuery string `url:"q,omitempty"`
	// used in JS, thus don't change URL and as param name below
	ActiveSideSheet string   `url:"side_sheet,omitempty"`
	SortBy          string   `url:"sort_by,omitempty"` // TODO enum
	SourceValues    []string `url:"source,omitempty"`
}

func (qq *FilesListPartialState) isSortedByDate() bool {
	return qq.SortBy == "" || qq.SortBy == sortByNewestFirst || qq.SortBy == sortByOldestFirst
}

func (qq *FilesListPartialState) hasActiveSearch() bool {
	return sqlutil.FTSSafeAndQuery(qq.SearchQuery, 300) != ""
}

func (qq *FilesListPartialState) normalizeSortBy() {
	if qq.SortBy == sortByRank && !qq.hasActiveSearch() {
		qq.SortBy = ""
	}
}

func (qq *FilesListPartialState) sources() ([]filesource.FileSource, error) {
	if len(qq.SourceValues) == 0 {
		return nil, nil
	}
	sources := make([]filesource.FileSource, 0, len(qq.SourceValues))
	seen := map[filesource.FileSource]bool{}
	for _, value := range qq.SourceValues {
		source, err := filesource.FileSourceString(value)
		if err != nil {
			return nil, err
		}
		if seen[source] {
			continue
		}
		seen[source] = true
		sources = append(sources, source)
	}
	return sources, nil
}

func (qq *FilesListPartialState) hasSource(source filesource.FileSource) bool {
	for _, value := range qq.SourceValues {
		if value == source.String() {
			return true
		}
	}
	return false
}
