package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// ObjectRemoval is an object of permanently deleted files that must still be removed from the
// object storage. It is created in the transaction that deletes the files, so that a failed
// request to the storage cannot leave the object behind.
type ObjectRemoval struct {
	ent.Schema
}

func (ObjectRemoval) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		// including the storage path
		field.String("object_name").NotEmpty().Immutable(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}
