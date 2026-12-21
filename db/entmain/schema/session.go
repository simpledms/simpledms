package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Session struct {
	ent.Schema
}

func (Session) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.String("value").Unique().Sensitive(),
		field.Int64("account_id").Immutable(),

		field.Bool("is_temporary_session"),
		field.Time("expires_at"), // can be zero value for temporary sessions

		// SSO sessions are not renewed, so that the provider is asked again after they expire.
		// Optional keeps the migration additive; NULL is read as false.
		field.Bool("is_sso_session").Optional().Immutable(),
		// When the provider has to confirm the user of an SSO session again.
		field.Time("sso_check_due_at").Optional().Nillable(),

		// necessary to cleanup database
		field.Time("deletable_at"),

		field.Time("created_at").Immutable().Default(time.Now),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (Session) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("account", Account.Type).
			Unique().
			Required().
			Immutable().
			Field("account_id"),
	}
}

func (Session) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("account_id"),
		index.Fields("deletable_at"),
	}
}
