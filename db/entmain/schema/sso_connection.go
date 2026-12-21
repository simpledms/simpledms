package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"

	"github.com/simpledms/simpledms/db/entx"
)

// SSOConnection is the OpenID Connect provider of one organization, see ADR organization_sso.
type SSOConnection struct {
	ent.Schema
}

func (SSOConnection) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int64("tenant_id").Immutable(),
		field.String("issuer").NotEmpty(),
		field.String("client_id").NotEmpty(),
		field.Bytes("client_secret").Sensitive().GoType(entx.EncryptedString("")),
		// Set by the first successful sign-in with the current issuer and client ID.
		field.Time("verified_at").Optional().Nillable(),
		field.Bool("is_required").Default(false),
		// Users with these email domains are created at their first sign-in. Empty turns it off.
		field.Strings("user_creation_domains").
			Default([]string{}).
			Annotations(entsql.Default("[]")), // for migrations
	}
}

func (SSOConnection) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("tenant", Tenant.Type).
			Ref("sso_connection").
			Unique().
			Required().
			Immutable().
			Field("tenant_id"),
		edge.To("identities", SSOIdentity.Type),
	}
}

func (SSOConnection) Mixin() []ent.Mixin {
	return []ent.Mixin{
		NewCommonMixin(SSOConnection.Type),
	}
}
