package sso

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/ssoconnection"
	"github.com/simpledms/simpledms/db/entmain/ssoidentity"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
)

// ConnectionService manages the connections of organizations and the links between their
// accounts and the users of their providers. Callers check that the actor is an owner.
type ConnectionService struct {
	access *tenantaccess.TenantAccessService
}

func NewConnectionService() *ConnectionService {
	return &ConnectionService{access: tenantaccess.NewTenantAccessService()}
}

// ByTenantID returns ErrNotConfigured if the organization has no connection.
func (qq *ConnectionService) ByTenantID(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
) (*entmain.SSOConnection, error) {
	return qq.connection(ctx, mainTx.SSOConnection.Query().Where(ssoconnection.TenantID(tenantID)))
}

// PlanAllowsSSO limits hosted SSO to paid organizations. Self-hosted installations
// use a separate license for setup and do not have a subscription plan.
func PlanAllowsSSO(isSaaSModeEnabled bool, organizationPlan plan.Plan) bool {
	return !isSaaSModeEnabled || organizationPlan == plan.Pro || organizationPlan == plan.Unlimited
}

// ByOrganizationID returns the connection and organization for public sign-in.
// Treat an unavailable plan like a missing connection to keep plan details private.
func (qq *ConnectionService) ByOrganizationID(
	ctx context.Context,
	mainTx *entmain.Tx,
	organizationID string,
	isSaaSModeEnabled bool,
) (*entmain.SSOConnection, error) {
	connection, err := qq.connection(ctx, mainTx.SSOConnection.Query().WithTenant().Where(
		ssoconnection.HasTenantWith(
			tenant.PublicID(entx.NewCIText(organizationID)),
			tenant.DeletedAtIsNil(),
		),
	))
	if err != nil {
		return nil, err
	}
	if connection.Edges.Tenant == nil || !PlanAllowsSSO(isSaaSModeEnabled, connection.Edges.Tenant.Plan) {
		return nil, ErrNotConfigured
	}
	return connection, nil
}

func (qq *ConnectionService) connection(
	ctx context.Context,
	query *entmain.SSOConnectionQuery,
) (*entmain.SSOConnection, error) {
	connection, err := query.Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return nil, ErrNotConfigured
		}
		log.Println(err)
		return nil, err
	}
	return connection, nil
}

// AllowsSession checks the owning organization's plan both at sign-in and on
// later requests. Membership in another paid organization does not qualify.
func (qq *ConnectionService) AllowsSession(ctx context.Context, mainTx *entmain.Tx, accountID int64, isSaaSModeEnabled bool) (bool, error) {
	if !isSaaSModeEnabled {
		return true, nil
	}
	owner, err := qq.access.ActiveOwningTenant(ctx, mainTx, accountID)
	if entmain.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return PlanAllowsSSO(isSaaSModeEnabled, owner.Plan), nil
}

// OrganizationIDByEmail returns the public ID of the organization whose provider signs in the
// account with this email, or ErrNotConfigured.
func (qq *ConnectionService) OrganizationIDByEmail(
	ctx context.Context,
	mainTx *entmain.Tx,
	email string,
	isSaaSModeEnabled bool,
) (string, error) {
	accountx, err := mainTx.Account.Query().
		Where(account.Email(entx.NewCIText(email)), account.DeletedAtIsNil()).
		Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return "", ErrNotConfigured
		}
		log.Println(err)
		return "", err
	}
	return qq.OrganizationIDByAccount(ctx, mainTx, accountx.ID, isSaaSModeEnabled)
}

// OrganizationIDByAccount returns the public ID of the organization whose provider signs in the
// account, or ErrNotConfigured.
func (qq *ConnectionService) OrganizationIDByAccount(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
	isSaaSModeEnabled bool,
) (string, error) {
	tenantx, err := qq.access.ActiveOwningTenant(ctx, mainTx, accountID)
	if err != nil {
		if entmain.IsNotFound(err) {
			return "", ErrNotConfigured
		}
		log.Println(err)
		return "", err
	}
	if !PlanAllowsSSO(isSaaSModeEnabled, tenantx.Plan) {
		return "", ErrNotConfigured
	}
	connection, err := qq.ByTenantID(ctx, mainTx, tenantx.ID)
	if err != nil {
		return "", err
	}
	if connection.VerifiedAt == nil {
		return "", ErrNotConfigured
	}
	return tenantx.PublicID.String(), nil
}

// Save creates or changes the connection. Another issuer or client ID has different users, so the
// links and sessions, except the current session, and the test result are removed. So are the
// confirmations of the replaced provider, which pauses MCP and WebDAV credentials until the next
// sign-in. Users who may only use SSO stay bound to it. Otherwise a user who was disabled at the
// provider would get access again.
func (qq *ConnectionService) Save(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	issuer string,
	clientID string,
	clientSecret string,
	currentSessionHash string,
	canConfigureSSO bool,
) error {
	connection, err := qq.ByTenantID(ctx, mainTx, tenantID)
	if errors.Is(err, ErrNotConfigured) {
		if !canConfigureSSO {
			return ErrLicenseRequired
		}
		return mainTx.SSOConnection.Create().
			SetTenantID(tenantID).
			SetIssuer(issuer).
			SetClientID(clientID).
			SetClientSecret(entx.NewEncryptedString(clientSecret)).
			Exec(ctx)
	}
	if err != nil {
		return err
	}

	update := connection.Update().
		SetIssuer(issuer).
		SetClientID(clientID).
		SetClientSecret(entx.NewEncryptedString(clientSecret))
	if connection.Issuer != issuer || connection.ClientID != clientID {
		if !canConfigureSSO {
			return ErrLicenseRequired
		}
		if err := qq.endSSOSessions(ctx, mainTx, connection, currentSessionHash); err != nil {
			return err
		}
		_, err = mainTx.SSOIdentity.Update().
			Where(ssoidentity.SSOConnectionID(connection.ID)).
			ClearSubject().
			ClearLastUsedAt().
			Save(ctx)
		if err != nil {
			log.Println(err)
			return err
		}
		update.ClearVerifiedAt()
	}
	return update.Exec(ctx)
}

// Delete removes the connection, all links and the SSO sessions except the current one.
// Passwords and all MCP and WebDAV credentials work again afterwards.
func (qq *ConnectionService) Delete(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	currentSessionHash string,
) error {
	connection, err := qq.ByTenantID(ctx, mainTx, tenantID)
	if err != nil {
		return err
	}
	if err := qq.endSSOSessions(ctx, mainTx, connection, currentSessionHash); err != nil {
		return err
	}
	_, err = mainTx.SSOIdentity.Delete().
		Where(ssoidentity.SSOConnectionID(connection.ID)).
		Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	return mainTx.SSOConnection.DeleteOne(connection).Exec(ctx)
}

// endSSOSessions ends all SSO sessions of the organization, because the provider that vouched for
// them no longer does. The acting owner stays signed in to finish the change.
func (qq *ConnectionService) endSSOSessions(
	ctx context.Context,
	mainTx *entmain.Tx,
	connection *entmain.SSOConnection,
	currentSessionHash string,
) error {
	accountIDs, err := qq.ownedAccountIDs(ctx, mainTx, connection.TenantID)
	if err != nil {
		return err
	}
	_, err = mainTx.Session.Delete().
		Where(
			session.IsSSOSession(true),
			session.AccountIDIn(accountIDs...),
			session.ValueNEQ(currentSessionHash),
		).
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
	return err
}

func (qq *ConnectionService) ownedAccountIDs(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
) ([]int64, error) {
	var accountIDs []int64
	err := mainTx.TenantAccountAssignment.Query().
		Where(
			tenantaccountassignment.TenantID(tenantID),
			tenantaccountassignment.IsOwningTenant(true),
		).
		Select(tenantaccountassignment.FieldAccountID).
		Scan(ctx, &accountIDs)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	return accountIDs, nil
}

// EnsureFallbackWithout returns ErrNoFallback if SSO is required and, without this account, no
// owner could sign in when the provider fails. Owners whose account belongs to another
// organization do not depend on the provider.
func (qq *ConnectionService) EnsureFallbackWithout(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	accountID int64,
) error {
	connection, err := qq.ByTenantID(ctx, mainTx, tenantID)
	if errors.Is(err, ErrNotConfigured) {
		return nil
	}
	if err != nil {
		return err
	}
	if !connection.IsRequired {
		return nil
	}
	hasFallback, err := mainTx.TenantAccountAssignment.Query().
		Where(
			tenantaccountassignment.TenantID(tenantID),
			tenantaccountassignment.AccountIDNEQ(accountID),
			tenantaccountassignment.RoleEQ(tenantrole.Owner),
			tenantaccountassignment.Or(
				tenantaccountassignment.ExpiresAtIsNil(),
				tenantaccountassignment.ExpiresAtGT(time.Now()),
			),
			tenantaccountassignment.Or(
				tenantaccountassignment.IsOwningTenant(false),
				tenantaccountassignment.HasAccountWith(account.PasskeyLoginEnabled(true)),
			),
		).
		Exist(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	if !hasFallback {
		return ErrNoFallback
	}
	return nil
}

// Require makes SSO mandatory for the accounts the organization owns and signs out their
// sessions that did not use it, except the one of the acting owner.
func (qq *ConnectionService) Require(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	owner *entmain.Account,
	currentSessionHash string,
) error {
	connection, err := qq.ByTenantID(ctx, mainTx, tenantID)
	if err != nil {
		return err
	}
	if connection.VerifiedAt == nil {
		return ErrNotVerified
	}
	// Without a passkey nobody could repair the connection after a provider failure.
	if !owner.PasskeyLoginEnabled {
		return ErrNoFallback
	}
	if err := connection.Update().SetIsRequired(true).Exec(ctx); err != nil {
		log.Println(err)
		return err
	}

	accountIDs, err := qq.ownedAccountIDs(ctx, mainTx, tenantID)
	if err != nil {
		return err
	}
	_, err = mainTx.Session.Delete().
		Where(
			session.AccountIDIn(accountIDs...),
			session.ValueNEQ(currentSessionHash),
			session.Or(session.IsSSOSessionIsNil(), session.IsSSOSession(false)),
		).
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
	return err
}

// StopRequiring lets accounts use passwords and passkeys again, except users who signed in with
// SSO before.
func (qq *ConnectionService) StopRequiring(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
) error {
	connection, err := qq.ByTenantID(ctx, mainTx, tenantID)
	if err != nil {
		return err
	}
	return connection.Update().SetIsRequired(false).Exec(ctx)
}

// SetUserCreationDomains lets users with these email domains be created at their first sign-in.
func (qq *ConnectionService) SetUserCreationDomains(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	domains []string,
) error {
	connection, err := qq.ByTenantID(ctx, mainTx, tenantID)
	if err != nil {
		return err
	}
	return connection.Update().SetUserCreationDomains(domains).Exec(ctx)
}

// Requirement returns the sign-in rule for an account. Only the owning organization can set
// one, because only its provider can sign the account in.
func (qq *ConnectionService) Requirement(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) (SignInRequirement, error) {
	assignment, err := mainTx.TenantAccountAssignment.Query().
		Where(
			tenantaccountassignment.AccountID(accountID),
			tenantaccountassignment.IsOwningTenant(true),
			tenantaccountassignment.Or(
				tenantaccountassignment.ExpiresAtIsNil(),
				tenantaccountassignment.ExpiresAtGT(time.Now()),
			),
			tenantaccountassignment.HasTenantWith(
				tenant.DeletedAtIsNil(),
				tenant.HasSSOConnection(),
			),
		).
		Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return SignInRequirement{}, nil
		}
		log.Println(err)
		return SignInRequirement{}, err
	}
	connection, err := qq.ByTenantID(ctx, mainTx, assignment.TenantID)
	if err != nil {
		return SignInRequirement{}, err
	}

	requirement := SignInRequirement{
		IsSSORequired: connection.IsRequired,
		IsOwner:       assignment.Role == tenantrole.Owner,
	}
	identity, err := mainTx.SSOIdentity.Query().
		Where(
			ssoidentity.SSOConnectionID(connection.ID),
			ssoidentity.AccountID(accountID),
		).
		Only(ctx)
	if entmain.IsNotFound(err) {
		return requirement, nil
	}
	if err != nil {
		log.Println(err)
		return SignInRequirement{}, err
	}
	requirement.ConfirmedAt = identity.LastUsedAt
	// Owners test the connection with their own user and have to be able to repair it.
	requirement.IsSSORequired = connection.IsRequired || !requirement.IsOwner
	return requirement, nil
}

// EnsureCredentialsAllowed returns ErrConfirmationOutdated if the account's MCP and WebDAV
// credentials are paused until the next SSO sign-in.
func (qq *ConnectionService) EnsureCredentialsAllowed(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) error {
	requirement, err := qq.Requirement(ctx, mainTx, accountID)
	if err != nil {
		return err
	}
	if !requirement.AreCredentialsAllowed() {
		return ErrConfirmationOutdated
	}
	return nil
}

// ResolveAccount returns the account of a provider's user. The first sign-in links the account
// by email, later ones use the link. Only accounts owned by the organization can match, so no
// organization can sign in accounts of another one. It returns ErrUnknownEmail if nobody has an
// account with the email.
func (qq *ConnectionService) ResolveAccount(
	ctx context.Context,
	mainTx *entmain.Tx,
	connection *entmain.SSOConnection,
	user *ProviderUser,
) (*entmain.Account, error) {
	identity, err := mainTx.SSOIdentity.Query().
		Where(
			ssoidentity.SSOConnectionID(connection.ID),
			ssoidentity.Subject(user.Subject),
		).
		WithAccount().
		Only(ctx)
	if err == nil {
		if identity.Edges.Account == nil {
			return qq.linkAgain(ctx, mainTx, connection, identity, user)
		}
		if err := qq.requireOwnedBy(ctx, mainTx, identity.AccountID, connection.TenantID); err != nil {
			return nil, err
		}
		if err := identity.Update().SetLastUsedAt(time.Now()).Exec(ctx); err != nil {
			log.Println(err)
			return nil, err
		}
		return identity.Edges.Account, nil
	}
	if !entmain.IsNotFound(err) {
		log.Println(err)
		return nil, err
	}

	return qq.linkByEmail(ctx, mainTx, connection, user)
}

// linkAgain handles a provider's user whose account was deleted. Only an owner can create them
// again, which gives them another account, so it never returns ErrUnknownEmail. The caller rolls
// back after an error, which keeps the old link.
func (qq *ConnectionService) linkAgain(
	ctx context.Context,
	mainTx *entmain.Tx,
	connection *entmain.SSOConnection,
	deleted *entmain.SSOIdentity,
	user *ProviderUser,
) (*entmain.Account, error) {
	if err := mainTx.SSOIdentity.DeleteOne(deleted).Exec(ctx); err != nil {
		log.Println(err)
		return nil, err
	}
	accountx, err := qq.linkByEmail(ctx, mainTx, connection, user)
	if errors.Is(err, ErrUnknownEmail) {
		return nil, ErrNoAccount
	}
	return accountx, err
}

func (qq *ConnectionService) linkByEmail(
	ctx context.Context,
	mainTx *entmain.Tx,
	connection *entmain.SSOConnection,
	user *ProviderUser,
) (*entmain.Account, error) {
	if user.Email == "" {
		return nil, ErrNoAccount
	}
	if user.IsEmailUnverified {
		return nil, ErrEmailUnverified
	}
	accountx, err := qq.ownedAccountByEmail(ctx, mainTx, connection.TenantID, user)
	if err != nil {
		return nil, err
	}

	identity, err := mainTx.SSOIdentity.Query().
		Where(
			ssoidentity.SSOConnectionID(connection.ID),
			ssoidentity.AccountID(accountx.ID),
		).
		Only(ctx)
	switch {
	case entmain.IsNotFound(err):
		err = mainTx.SSOIdentity.Create().
			SetSSOConnectionID(connection.ID).
			SetAccountID(accountx.ID).
			SetSubject(user.Subject).
			SetLastUsedAt(time.Now()).
			Exec(ctx)
	case err == nil && identity.Subject != nil:
		// The provider may have given the email to another person.
		return nil, ErrAccountLinked
	case err == nil:
		// The provider was changed since the last sign-in.
		err = identity.Update().SetSubject(user.Subject).SetLastUsedAt(time.Now()).Exec(ctx)
	}
	if err != nil {
		log.Println(err)
		return nil, err
	}
	log.Printf("sso account linked account_id=%d connection_id=%d", accountx.ID, connection.ID)
	if err := qq.EndSessionsWithoutSSO(ctx, mainTx, accountx.ID); err != nil {
		return nil, err
	}
	return accountx, nil
}

// ownedAccountByEmail returns ErrUnknownEmail if nobody has an account with the email, and
// ErrNoAccount if only other organizations have one.
func (qq *ConnectionService) ownedAccountByEmail(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	user *ProviderUser,
) (*entmain.Account, error) {
	result := ErrUnknownEmail
	for _, email := range user.EmailSpellings() {
		accountx, err := mainTx.Account.Query().
			Where(account.Email(entx.NewCIText(email)), account.DeletedAtIsNil()).
			Only(ctx)
		if entmain.IsNotFound(err) {
			continue
		}
		if err != nil {
			log.Println(err)
			return nil, err
		}
		err = qq.requireOwnedBy(ctx, mainTx, accountx.ID, tenantID)
		if err == nil {
			return accountx, nil
		}
		if !errors.Is(err, ErrNoAccount) {
			return nil, err
		}
		result = ErrNoAccount
	}
	return nil, result
}

// EndSessionsWithoutSSO signs out the older sessions of a user who may only use SSO from now on. It
// does nothing for owners and for users who may still sign in without SSO.
func (qq *ConnectionService) EndSessionsWithoutSSO(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
) error {
	requirement, err := qq.Requirement(ctx, mainTx, accountID)
	if err != nil {
		return err
	}
	if !requirement.IsSSORequired || requirement.IsOwner {
		return nil
	}
	_, err = mainTx.Session.Delete().
		Where(
			session.AccountID(accountID),
			session.Or(session.IsSSOSessionIsNil(), session.IsSSOSession(false)),
		).
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
	return err
}

func (qq *ConnectionService) requireOwnedBy(
	ctx context.Context,
	mainTx *entmain.Tx,
	accountID int64,
	tenantID int64,
) error {
	tenantx, err := qq.access.ActiveOwningTenant(ctx, mainTx, accountID)
	if err != nil {
		if entmain.IsNotFound(err) {
			return ErrNoAccount
		}
		log.Println(err)
		return err
	}
	if tenantx.ID != tenantID {
		return ErrNoAccount
	}
	return nil
}

// ConfirmSession records that the provider confirmed the session's user.
func (qq *ConnectionService) ConfirmSession(
	ctx context.Context,
	mainTx *entmain.Tx,
	sessionID int64,
) error {
	return mainTx.Session.UpdateOneID(sessionID).SetSSOCheckDueAt(NextSessionCheckAt()).Exec(ctx)
}

// PostponeSessionCheck keeps a session usable while the provider cannot be reached. The session
// still ends at its expiry.
func (qq *ConnectionService) PostponeSessionCheck(
	ctx context.Context,
	mainTx *entmain.Tx,
	sessionID int64,
) error {
	return mainTx.Session.UpdateOneID(sessionID).
		SetSSOCheckDueAt(time.Now().Add(sessionCheckRetry)).
		Exec(ctx)
}

// MarkVerified records that the current settings signed in an owner.
func (qq *ConnectionService) MarkVerified(
	ctx context.Context,
	connection *entmain.SSOConnection,
) error {
	return connection.Update().SetVerifiedAt(time.Now()).Exec(ctx)
}

// LinkedAccountIDs returns the accounts that are linked to a user of the provider.
func (qq *ConnectionService) LinkedAccountIDs(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
) (map[int64]bool, error) {
	identities, err := mainTx.SSOIdentity.Query().
		Where(ssoidentity.HasConnectionWith(ssoconnection.TenantID(tenantID))).
		All(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	accountIDs := make(map[int64]bool, len(identities))
	for _, identity := range identities {
		accountIDs[identity.AccountID] = true
	}
	return accountIDs, nil
}

// ResetLink lets the account be linked by email again, for example after the user was created
// anew at the provider. It signs the account's SSO sessions out.
func (qq *ConnectionService) ResetLink(
	ctx context.Context,
	mainTx *entmain.Tx,
	tenantID int64,
	accountID int64,
) error {
	count, err := mainTx.SSOIdentity.Delete().
		Where(
			ssoidentity.AccountID(accountID),
			ssoidentity.HasConnectionWith(ssoconnection.TenantID(tenantID)),
		).
		Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	if count == 0 {
		return ErrNotConfigured
	}
	_, err = mainTx.Session.Delete().
		Where(session.AccountID(accountID), session.IsSSOSession(true)).
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
	return err
}
