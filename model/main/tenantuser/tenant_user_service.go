package tenantuser

import (
	"errors"
	"log"
	"net/http"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	accountmodel "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/model/main/sso"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/model/main/tenantmembership"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
	"github.com/simpledms/simpledms/util/e"
)

// Create adds a user with an account owned by the organization. The user receives a temporary
// password, or the SSO link if the organization requires SSO.
func Create(
	ctx ctxx.Context,
	role tenantrole.TenantRole,
	email string,
	firstName string,
	lastName string,
	language language.Language,
	signInURL string,
	ssoSignInURL string,
) error {
	repository := NewEntTenantUserRepository()

	exists, err := repository.AccountExistsByEmail(ctx, email)
	if err != nil {
		return err
	}
	if exists {
		return e.NewHTTPErrorf(
			http.StatusConflict,
			"A user with this email address already exists, please contact support if you want to add this user anyway.",
		)
	}

	tenantm := tenantmodel.NewTenant(ctx.TenantCtx().Tenant)
	accountx, err := createOwnedUser(
		ctx,
		ctx.TenantCtx().TTx,
		tenantm,
		role,
		email,
		firstName,
		lastName,
		language,
	)
	if err != nil {
		return err
	}
	accountm := accountmodel.NewAccount(accountx)

	requirement, err := sso.NewConnectionService().Requirement(ctx, ctx.MainCtx().MainTx, accountx.ID)
	if err != nil {
		return err
	}
	if requirement.IsSSORequired {
		mailer.NewMailer().CreateSSOUser(ctx, accountx, ssoSignInURL)
	} else {
		password, expiresAt, err := accountm.GenerateTemporaryPassword(ctx)
		if err != nil {
			log.Println(err)
			return err
		}
		mailer.NewMailer().CreateUser(
			ctx,
			accountx,
			password,
			expiresAt,
			signInURL,
		)
	}
	mailer.NewMailer().UserCreated(
		ctx,
		ctx.MainCtx().Account,
		email,
		tenantm.Name(),
		requirement.IsSSORequired,
	)

	return nil
}

// CreateFromProvider adds the user whom the organization's identity provider just signed in for
// the first time, and tells the owners, who have to give access to Spaces. The caller checks
// with sso.UserCreationRule whether the organization wants that. Users an owner deleted are not
// created again, because they may still be active at the provider.
func CreateFromProvider(
	ctx ctxx.Context,
	tenantTx *enttenant.Tx,
	tenantx *entmain.Tenant,
	providerUser *sso.ProviderUser,
	usersURL string,
) error {
	repository := NewEntTenantUserRepository()
	hasHadUser, err := repository.HasEverHadUser(ctx, tenantTx, providerUser.EmailSpellings())
	if err != nil {
		log.Println(err)
		return err
	}
	if hasHadUser {
		return sso.ErrNoAccount
	}

	tenantm := tenantmodel.NewTenant(tenantx)
	accountx, err := createOwnedUser(
		ctx,
		tenantTx,
		tenantm,
		tenantrole.User,
		providerUser.Email,
		providerUser.FirstName,
		providerUser.LastName,
		language.FromBCP47(ctx.VisitorCtx().LanguageBCP47),
	)
	if err != nil {
		log.Println(err)
		return err
	}
	log.Printf("sso user created account_id=%d tenant_id=%d", accountx.ID, tenantx.ID)

	owners, err := repository.OwnerAccounts(ctx, tenantx.ID)
	if err != nil {
		log.Println(err)
		return err
	}
	for _, ownerx := range owners {
		mailer.NewMailer().SSOUserCreated(ctx, ownerx, providerUser.Email, tenantm.Name(), usersURL)
	}
	return nil
}

func createOwnedUser(
	ctx ctxx.Context,
	tenantTx *enttenant.Tx,
	tenantm *tenantmodel.Tenant,
	role tenantrole.TenantRole,
	email string,
	firstName string,
	lastName string,
	language language.Language,
) (*entmain.Account, error) {
	repository := NewEntTenantUserRepository()
	accountx, err := repository.CreateAccount(ctx, firstName, lastName, language, email)
	if err != nil {
		return nil, err
	}
	err = tenantm.AddAccountAssignment(ctx, accountmodel.NewAccount(accountx), role, true, true)
	if err != nil {
		return nil, err
	}
	_, err = repository.CreateTenantUser(ctx, tenantTx, accountx, role)
	if err != nil {
		return nil, err
	}
	return accountx, nil
}

func Delete(
	ctx ctxx.Context,
	tenantID int64,
	userPublicID string,
	actingAccountID int64,
	actingUserID int64,
) (*tenantmembership.RemoveAccountFromTenantResult, error) {
	repository := NewEntTenantUserRepository()

	userx, err := repository.UserByPublicID(ctx, userPublicID)
	if err != nil {
		return nil, err
	}

	if userx.AccountID == actingAccountID {
		return nil, e.NewHTTPErrorf(
			http.StatusConflict,
			"You cannot delete your own user in organization management.",
		)
	}

	err = sso.NewConnectionService().EnsureFallbackWithout(
		ctx,
		ctx.MainCtx().MainTx,
		tenantID,
		userx.AccountID,
	)
	if errors.Is(err, sso.ErrNoFallback) {
		return nil, e.NewHTTPErrorf(
			http.StatusConflict,
			"Your organization requires SSO, so another owner must register a passkey first in case the identity provider fails.",
		)
	}
	if err != nil {
		return nil, err
	}

	userm := usermodel.NewUser(userx)
	err = userm.Delete(ctx, actingUserID)
	if err != nil {
		return nil, err
	}

	result, err := tenantmembership.RemoveAccountFromTenant(
		ctx,
		tenantID,
		userm.Data.AccountID,
	)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return result, nil
}
