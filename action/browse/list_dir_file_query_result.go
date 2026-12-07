package browse

import (
	"github.com/simpledms/simpledms/db/enttenant"
)

type ListDirFileQueryResult struct {
	CurrentDir           *enttenant.File
	Children             []*enttenant.File
	HasMore              bool
	ChildCounts          map[int64]fileChildCounts
	ChildParentFullPaths map[int64]string
}
