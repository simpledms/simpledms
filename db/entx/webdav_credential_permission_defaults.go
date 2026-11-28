package entx

import (
	atlasschema "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect/sql/schema"
)

// WithWebDAVCredentialPermissionDefaults keeps the new permission columns additive on SQLite.
// Ent v0.14.6 otherwise represents boolean defaults as expressions, forcing a table rebuild.
func WithWebDAVCredentialPermissionDefaults() schema.MigrateOption {
	return schema.WithDiffHook(func(next schema.Differ) schema.Differ {
		return schema.DiffFunc(func(current, desired *atlasschema.Schema) ([]atlasschema.Change, error) {
			for _, table := range desired.Tables {
				if table.Name != "web_dav_credentials" {
					continue
				}
				for _, column := range table.Columns {
					switch column.Name {
					case "can_upload_to_inbox":
						column.Default = &atlasschema.Literal{V: "true"}
					case "can_read_inbox", "can_read_files":
						column.Default = &atlasschema.Literal{V: "false"}
					}
				}
			}
			return next.Diff(current, desired)
		})
	})
}
