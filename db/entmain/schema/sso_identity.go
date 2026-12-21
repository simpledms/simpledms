package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SSOIdentity links an account to its user at the provider of the owning organization.
type SSOIdentity struct {
	ent.Schema
}

func (SSOIdentity) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int64("sso_connection_id").Immutable(),
		field.Int64("account_id").Immutable(),
		// The provider's `sub` claim. Unlike an email it is never given to another person. NULL
		// after the provider was changed, until the account is linked by email again. The row stays,
		// because it marks users who may only use SSO.
		field.String("subject").NotEmpty().Sensitive().Optional().Nillable(),
		field.Time("last_used_at").Optional().Nillable(),
	}
}

func (SSOIdentity) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("connection", SSOConnection.Type).
			Ref("identities").
			Unique().
			Required().
			Immutable().
			Field("sso_connection_id"),
		edge.To("account", Account.Type).
			Unique().
			Required().
			Immutable().
			Field("account_id").
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (SSOIdentity) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("sso_connection_id", "subject").Unique(),
		index.Fields("sso_connection_id", "account_id").Unique(),
		index.Fields("account_id"),
	}
}

func (SSOIdentity) Mixin() []ent.Mixin {
	return []ent.Mixin{
		NewCommonMixin(SSOIdentity.Type),
	}
}
