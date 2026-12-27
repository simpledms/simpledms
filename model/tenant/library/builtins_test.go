package library

import (
	"testing"

	"github.com/simpledms/simpledms/model/main/common/attributetype"
)

// A document type can use a tag group or field only once, so the import drops a repeated one.
func TestBuiltinTemplatesUseEachTagGroupAndFieldOnce(t *testing.T) {
	for _, template := range BuiltinTemplates() {
		seen := map[string]string{}
		for _, attributex := range template.Attributes {
			key := "field:" + attributex.FieldKey
			if attributex.Type == attributetype.Tag {
				key = "tag:" + attributex.TagKey
			}
			if firstName, ok := seen[key]; ok {
				t.Errorf(
					"%s: attributes %q and %q share %s",
					template.Name, firstName, attributex.Name, key,
				)
			}
			seen[key] = attributex.Name
		}
	}
}
