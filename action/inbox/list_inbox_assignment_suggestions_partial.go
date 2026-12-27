package inbox

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entquery"
	"github.com/simpledms/simpledms/db/enttenant/file"
)

// TODO or InboxAssignmentSuggestionsList
type ListInboxAssignmentSuggestionsPartial struct {
	infra   *common.Infra
	actions *Actions
	// *actionx.Config
}

func NewListInboxAssignmentSuggestionsPartial(infra *common.Infra, actions *Actions) *ListInboxAssignmentSuggestionsPartial {
	return &ListInboxAssignmentSuggestionsPartial{
		infra:   infra,
		actions: actions,
		/*Config: actionx.NewConfig(
			"/list-inbox-assignment-suggestions",
			true,
		),*/
	}
}

func (qq *ListInboxAssignmentSuggestionsPartial) Data(fileID int64) *ListInboxAssignmentSuggestionsPartialData {
	return &ListInboxAssignmentSuggestionsPartialData{
		FileID: fileID,
	}
}

// https://www.lawlessfrench.com/pronunciation/accents/
// https://en.wikipedia.org/wiki/Diacritic
// https://www.ut.edu/academics/college-of-arts-and-letters/department-of-languages-and-linguistics/typing-accented-characters
// last was used for list below
var regexpLowerAlphaNum = regexp.MustCompile("[^a-z0-9àèìòùáéíóúýâêîôûãñõäëïöüÿåæœçðø¿¡ß]+")

func (qq *ListInboxAssignmentSuggestionsPartial) Widget(ctx ctxx.Context, fileID int64) *widget.List {
	// TODO
	fileToAssign := ctx.TenantCtx().TTx.File.GetX(ctx, fileID)

	filename := filepath.Clean(fileToAssign.Name)
	// remove file extension
	extIndex := strings.LastIndex(filename, ".")
	if extIndex != -1 {
		filename = filename[:extIndex]
	}
	// to prevent collisions with search operators, OR AND must be uppercase in sqlite fts queries
	// to be interpreted as search operator; search itself is case insensitive;
	// IMPORTANT
	// must be before regexp replace so that regexp doesn't have to list upper case letters
	filename = strings.ToLower(filename)
	// replace all non alpha chars with space
	filename = regexpLowerAlphaNum.ReplaceAllString(filename, " ")

	// remove redundant whitespace (double space, etc.)
	filenameArr := strings.Fields(filename)

	// remove duplicate entires, only works if sorted, order seems not to affect fts rank
	slices.Sort(filenameArr)
	filenameArr = slices.Clip(slices.Compact(filenameArr)) // not sure if slices.Clip is necessary

	// TODO get rid of all number elements? probably just date (test first if it affects search result if we keep it)

	// TODO add * as suffix to each elem?
	searchQuery := strings.Join(filenameArr, " OR ")
	// searchQuery := "module* OR go* OR simpledms*"

	// TODO also query content via OCR

	// select *, rank from file_search where filename match 'module* OR go* OR simpledms*' and is_directory and rank < -5 order by rank limit 10;
	// is not case-sensitive
	destDirs := ctx.TenantCtx().TTx.File.Query().
		Where(
			file.SpaceID(ctx.SpaceCtx().Space.ID),
			file.IsInInbox(false),
			file.IsDirectory(true),
			func(qs *sql.Selector) {
				entquery.ApplyFileSearchCandidateFilterWithDirectory(
					qs,
					searchQuery,
					ctx.SpaceCtx().Space.ID,
					false,
					true,
				)
			},
		).
		Limit(10).
		AllX(ctx)

	var destDirParentIDs []int64
	for _, child := range destDirs {
		destDirParentIDs = append(destDirParentIDs, child.ParentID)
	}
	slices.Sort(destDirParentIDs) // necessary for compact to work?
	destDirParentIDs = slices.Compact(destDirParentIDs)
	destDirParentFullPaths := qq.infra.FileSystem().FileTree().FullPathsByFileIDX(ctx, destDirParentIDs)

	var items []*widget.ListItem

	for _, destDir := range destDirs {
		// TODO context menu: Open / Browse (for pasting)
		// TODO click open rename
		// TODO use a custom one and share code with file list?
		// TODO show breadcrumbs (first and last folder only?)
		items = append(items, qq.actions.AssignmentDirectoryListItemPartial.Widget(
			ctx,
			destDir,
			fileToAssign,
			destDirParentFullPaths[destDir.ParentID],
		))
	}

	if len(items) == 0 {
		items = append(items, &widget.ListItem{
			Headline: widget.T("No matching folders."),
			Type:     widget.ListItemTypeHelper,
		})
	}

	return &widget.List{
		Children: items,
	}

	/*
		return &Column{
			Children: []IWidget{
				&ListView{
					Children: items,
				},
			},
		}

	*/
}
