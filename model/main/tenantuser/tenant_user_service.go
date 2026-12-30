package tenantuser

import (
	"errors"
	"log"
	"net/http"
	"strings"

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
	"github.com/simpledms/simpledms/util/namex"
)

// maxNameLength is also the limit in the forms. Emails contain the names, so they must not have room
// for a message.
const maxNameLength = 50

// Create adds a user with an account owned by the organization. The user receives a temporary
// password, or the SSO link if the organization requires SSO.
func Create(
	ctx ctxx.Context,
	invitationLimit *InvitationLimit,
	role tenantrole.TenantRole,
	email string,
	firstName string,
	lastName string,
	language language.Language,
	signInURL string,
	ssoSignInURL string,
) error {
	if err := invitationLimit.Ensure(ctx); err != nil {
		return err
	}

	repository := NewEntTenantUserRepository()

	// The forms for signing in remove the spaces too.
	email = strings.TrimSpace(email)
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
		&ctx.TenantCtx().User.ID,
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
	mailer.NewTenantMailer(tenantm.Data.ID).UserCreated(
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
		shortenName(providerUser.FirstName),
		shortenName(providerUser.LastName),
		language.FromBCP47(ctx.VisitorCtx().LanguageBCP47),
		nil,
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
		mailer.NewTenantMailer(tenantx.ID).SSOUserCreated(ctx, ownerx, providerUser.Email, tenantm.Name(), usersURL)
	}
	return nil
}

func shortenName(name string) string {
	characters := []rune(name)
	if len(characters) <= maxNameLength {
		return name
	}
	return strings.TrimSpace(string(characters[:maxNameLength]))
}

// createOwnedUser records the user who creates the new one. Nobody does if the identity provider
// signs in a user for the first time.
func createOwnedUser(
	ctx ctxx.Context,
	tenantTx *enttenant.Tx,
	tenantm *tenantmodel.Tenant,
	role tenantrole.TenantRole,
	email string,
	firstName string,
	lastName string,
	language language.Language,
	nilableCreatorID *int64,
) (*entmain.Account, error) {
	repository := NewEntTenantUserRepository()
	accountx, err := repository.CreateAccount(
		ctx, namex.Clean(firstName), namex.Clean(lastName), language, email,
	)
	if err != nil {
		return nil, err
	}
	err = tenantm.AddAccountAssignment(ctx, accountmodel.NewAccount(accountx), role, true, true)
	if err != nil {
		return nil, err
	}
	_, err = repository.CreateTenantUser(ctx, tenantTx, accountx, role, nilableCreatorID)
	if err != nil {
		return nil, err
	}
	return accountx, nil
}

// Edit changes the role and the name of a user. The acting owner cannot change their own role, so
// an organization always keeps an owner.
func Edit(
	ctx ctxx.Context,
	tenantID int64,
	userPublicID string,
	role tenantrole.TenantRole,
	firstName string,
	lastName string,
) error {
	userx, err := NewEntTenantUserRepository().UserByPublicID(ctx, userPublicID)
	if err != nil {
		if enttenant.IsNotFound(err) {
			return e.NewHTTPErrorf(http.StatusNotFound, "User not found.")
		}
		log.Println(err)
		return err
	}
	assignment, err := tenantmembership.NewEntAccountLifecycleRepository().
		TenantAccountAssignmentByTenantAndAccount(ctx, tenantID, userx.AccountID)
	if err != nil {
		log.Println(err)
		return err
	}

	if role != userx.Role {
		if userx.AccountID == ctx.MainCtx().Account.ID {
			return e.NewHTTPErrorf(
				http.StatusConflict,
				"You cannot change your own role. Another owner has to do it.",
			)
		}
		if err := changeRole(ctx, tenantID, userx, assignment, role); err != nil {
			return err
		}
	}

	firstName = namex.Clean(firstName)
	lastName = namex.Clean(lastName)
	err = userx.Update().SetFirstName(firstName).SetLastName(lastName).Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	// Only the organization that owns an account can change the name of the account itself.
	if !assignment.IsOwningTenant {
		return nil
	}
	err = ctx.MainCtx().MainTx.Account.UpdateOneID(userx.AccountID).
		SetFirstName(firstName).
		SetLastName(lastName).
		Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	return nil
}

// changeRole keeps the user in the organization database and the assignment in the main database
// in sync.
func changeRole(
	ctx ctxx.Context,
	tenantID int64,
	userx *enttenant.User,
	assignment *entmain.TenantAccountAssignment,
	role tenantrole.TenantRole,
) error {
	if userx.Role == tenantrole.Owner {
		if err := ensureSSOFallbackWithout(ctx, tenantID, userx.AccountID); err != nil {
			return err
		}
	}
	if err := userx.Update().SetRole(role).Exec(ctx); err != nil {
		log.Println(err)
		return err
	}
	if err := assignment.Update().SetRole(role).Exec(ctx); err != nil {
		log.Println(err)
		return err
	}
	// Owners may sign in without SSO. The provider would never check such a session of a former
	// owner.
	return sso.NewConnectionService().EndSessionsWithoutSSO(
		ctx,
		ctx.MainCtx().MainTx,
		userx.AccountID,
	)
}

func ensureSSOFallbackWithout(ctx ctxx.Context, tenantID int64, accountID int64) error {
	err := sso.NewConnectionService().EnsureFallbackWithout(
		ctx,
		ctx.MainCtx().MainTx,
		tenantID,
		accountID,
	)
	if errors.Is(err, sso.ErrNoFallback) {
		return e.NewHTTPErrorf(
			http.StatusConflict,
			"Your organization requires SSO, so another owner must register a passkey first in case the identity provider fails.",
		)
	}
	return err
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

	if err := ensureSSOFallbackWithout(ctx, tenantID, userx.AccountID); err != nil {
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
