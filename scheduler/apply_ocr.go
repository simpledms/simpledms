package scheduler

import (
	"regexp"
	"strings"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	"github.com/simpledms/simpledms/db/enttenant/storedfile"
)

var regexpEndsAlphanumeric = regexp.MustCompile("[a-zA-Z0-9]$")

func removeAllWhitespace(text string) string {
	parsedContentSlice := strings.Split(text, "\n")
	var contentSlice []string

	// remove all whitespace
	for _, paragraph := range parsedContentSlice {
		trimmed := strings.TrimSpace(paragraph)

		if trimmed == "" {
			continue
		}

		// add dot if last char is alphanumeric
		// TODO not a perfect solution, sometimes to many dots are added,
		// 		for example if paragraph was not detected correctly by OCR
		if regexpEndsAlphanumeric.MatchString(trimmed) {
			trimmed += "."
		}

		contentSlice = append(contentSlice, trimmed)
	}

	return strings.Join(contentSlice, " ")
}

// hasVersionAtFinalDestination is file.HasVersionsWith(
// storedfile.CopiedToFinalDestinationAtNotNil()) as a correlated EXISTS, see applyOCRx.
func hasVersionAtFinalDestination(selector *entsql.Selector) {
	versions := entsql.Table(fileversion.Table)
	storedFiles := entsql.Table(storedfile.Table)
	selector.Where(entsql.Exists(
		entsql.Select(versions.C(fileversion.FieldFileID)).
			From(versions).
			Join(storedFiles).
			On(versions.C(fileversion.FieldStoredFileID), storedFiles.C(storedfile.FieldID)).
			Where(entsql.And(
				entsql.ColumnsEQ(versions.C(fileversion.FieldFileID), selector.C(file.FieldID)),
				entsql.NotNull(storedFiles.C(storedfile.FieldCopiedToFinalDestinationAt)),
			)),
	))
}
