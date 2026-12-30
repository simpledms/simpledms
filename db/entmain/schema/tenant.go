package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/plan"
)

// Tenant holds the schema definition for the Tenant entity.
type Tenant struct {
	ent.Schema
}

// Fields of the Tenant.
func (Tenant) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Time("purge_started_at").Optional().Nillable(),
		// Since when it is known that all files are in the tenant's own storage. Restores with old
		// versions could leave some in the storage of the original tenant, so it is nil for tenants
		// that such a version created, until a check finds none.
		field.Time("storage_checked_at").Optional().Nillable().Default(time.Now),
		// Shown in app if multiple tenants
		field.String("name"), // TODO instance_name or name? // Unique or not? not possible if it could be empty on registration; just needed if others get invited...
		// field.Enum("language").Values("English", "German"),

		// invoicing details
		field.String("first_name").Default(""),
		field.String("last_name").Default(""),
		// field.String("company_name").Default(""), // name on invoice // TODO or company_name?
		field.String("street").Default(""),
		field.String("house_number").Default(""),
		field.String("additional_address_info").Default(""),
		field.String("postal_code").Default(""),
		field.String("city").Default(""),
		// TODO state?
		field.Enum("country").GoType(country.Unknown),
		// Older organizations use their country default until an owner selects a zone.
		field.String("time_zone").Optional(),
		field.Enum("plan").
			GoType(plan.Unknown).
			Annotations(entsql.Default(plan.Unknown.String())), // for migrations
		field.String("vat_id").Default(""),
		// when an owner last accepted that a paid plan is charged by invoice
		field.Time("invoice_charges_accepted_at").Optional().Nillable(),

		field.Time("terms_of_service_accepted"),
		field.Time("privacy_policy_accepted"),

		// TODO remove
		field.Bool("two_factor_auth_enforced").Default(false),
		field.Bool("passkey_auth_enforced").Default(false),

		// nil means using global default; 0 means unlimited
		field.Int64("max_upload_size_mib_override").Optional().Nillable(),

		// optional because done during in initialization
		field.Bytes("x25519_identity_encrypted").Optional().Sensitive().GoType(entx.EncryptedX25519Identity{}),
		field.Time("maintenance_mode_enabled_at").Optional().Nillable(),
		// nil, the default, means that users can delete files in the Trash permanently
		field.Time("permanent_deletion_disabled_at").Optional().Nillable(),

		field.Time("initialized_at").Optional().Nillable(),
		// TODO add retries, last try, etc.?

		/*
			field.String("s3_custom_backup_endpoint"),
			field.String("s3_custom_backup_access_key_id"),
			field.String("s3_custom_backup_secret_access_key").Sensitive(),
			field.String("s3_custom_backup_bucket_name"),
			field.Bool("s3_custom_backup_use_ssl"),
		*/
	}
}

// Edges of the Tenant.
func (Tenant) Edges() []ent.Edge {
	return []ent.Edge{
		// TODO or just user_assignment?
		edge.
			From("accounts", Account.Type).
			Ref("tenants").
			Through("account_assignment", TenantAccountAssignment.Type), // TODO unique?
		edge.To("sso_connection", SSOConnection.Type).Unique(),
	}
}

/*
func (Tenant) Hooks() []ent.Hook {
	return []ent.Hook{
		hook.On(func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
				mutation, ok := m.(interface {
					Plan() (plan.Plan, bool)
					SetPlan(plan.Plan)
				})
				if !ok {
					return next.Mutate(ctx, m)
				}

				if _, exists := mutation.Plan(); !exists {
					mutation.SetPlan(plan.Unknown)
				}

				return next.Mutate(ctx, m)
			})
		}, ent.OpCreate),
	}
}
*/

func (Tenant) Mixin() []ent.Mixin {
	// TODO
	return []ent.Mixin{
		NewCommonMixin(Tenant.Type),
		NewSoftDeleteMixin(Tenant.Type),
		entx.NewPublicIDMixin(true),
	}
}
