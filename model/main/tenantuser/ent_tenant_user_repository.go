package tenantuser

import (
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

type EntTenantUserRepository struct{}

func NewEntTenantUserRepository() *EntTenantUserRepository {
	return &EntTenantUserRepository{}
}

// AccountExistsByEmail includes accounts of other organizations, which the privacy policy hides.
func (qq *EntTenantUserRepository) AccountExistsByEmail(ctx ctxx.Context, email string) (bool, error) {
	return ctx.TenantCtx().MainTx.Account.Query().
		Where(account.EmailEQ(entx.NewCIText(email))).
		Exist(privacy.DecisionContext(ctx, privacy.Allow))
}

// HasEverHadUser reports whether a user has or had one of the emails. It includes users that were
// deleted.
func (qq *EntTenantUserRepository) HasEverHadUser(
	ctx ctxx.Context,
	tenantTx *enttenant.Tx,
	emails []string,
) (bool, error) {
	values := make([]entx.CIText, 0, len(emails))
	for _, email := range emails {
		values = append(values, entx.NewCIText(email))
	}
	return tenantTx.User.Query().
		Where(user.EmailIn(values...)).
		Exist(schema.SkipSoftDelete(ctx))
}

// OwnerAccounts returns the accounts of the organization's owners. The privacy policy would hide
// those that belong to another organization.
func (qq *EntTenantUserRepository) OwnerAccounts(
	ctx ctxx.Context,
	tenantID int64,
) ([]*entmain.Account, error) {
	return ctx.VisitorCtx().MainTx.Account.Query().
		Where(account.HasTenantAssignmentWith(
			tenantaccountassignment.TenantID(tenantID),
			tenantaccountassignment.RoleEQ(tenantrole.Owner),
			tenantaccountassignment.Or(
				tenantaccountassignment.ExpiresAtIsNil(),
				tenantaccountassignment.ExpiresAtGT(time.Now()),
			),
		)).
		All(privacy.DecisionContext(ctx, privacy.Allow))
}

func (qq *EntTenantUserRepository) CreateAccount(
	ctx ctxx.Context,
	firstName string,
	lastName string,
	language language.Language,
	email string,
) (*entmain.Account, error) {
	return ctx.VisitorCtx().MainTx.Account.Create().
		SetFirstName(firstName).
		SetLastName(lastName).
		SetLanguage(language).
		SetEmail(entx.NewCIText(email)).
		SetRole(mainrole.User).
		Save(ctx)
}

func (qq *EntTenantUserRepository) CreateTenantUser(
	ctx ctxx.Context,
	tenantTx *enttenant.Tx,
	accountx *entmain.Account,
	role tenantrole.TenantRole,
	nilableCreatorID *int64,
) (*enttenant.User, error) {
	return tenantTx.User.Create().
		SetAccountID(accountx.ID).
		SetRole(role).
		SetEmail(accountx.Email).
		SetFirstName(accountx.FirstName).
		SetLastName(accountx.LastName).
		SetNillableCreatedBy(nilableCreatorID).
		Save(ctx)
}

func (qq *EntTenantUserRepository) UserByPublicID(ctx ctxx.Context, userPublicID string) (*enttenant.User, error) {
	return ctx.TenantCtx().TTx.User.Query().
		Where(user.PublicID(entx.NewCIText(userPublicID))).
		Only(ctx)
}
