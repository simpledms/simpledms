package account

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	gonanoid "github.com/matoous/go-nanoid"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/passkeycredential"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/entmain/webauthnchallenge"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/e"
)

type Account struct {
	Data *entmain.Account
}

const passkeyRecoveryCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
const passkeyRecoveryCodeGroupLength = 5
const passkeyRecoveryCodeGroupCount = 4

func NewAccount(data *entmain.Account) *Account {
	return &Account{
		Data: data,
	}
}

/*
// Tenant instead of ID is more type safe
func (qq *Account) BelongsToTenant(ctx context.Context, tenantm *tenant2.Tenant) bool {
	return qq.Data.QueryTenants().Where(tenant.ID(tenantm.Data.ID)).ExistX(ctx)
}
*/

// TODO rename to Login?
func (qq *Account) Auth(ctx ctxx.Context, password string) (bool, error) {
	passkeyPolicy, err := qq.PasskeyPolicy(ctx)
	if err != nil {
		return false, err
	}

	return qq.AuthWithPasskeyPolicy(ctx, qq.PreparePasswordAttempt(password, time.Now()), passkeyPolicy)
}

func (qq *Account) AuthWithPasskeyPolicy(
	ctx ctxx.Context,
	attempt PasswordAttempt,
	passkeyPolicy *PasskeyPolicy,
) (bool, error) {
	err := qq.ensurePasswordSignInAllowedWithPasskeyPolicy(passkeyPolicy)
	if err != nil {
		return false, err
	}

	return qq.authenticatePasswordSignIn(ctx, attempt)
}

func (qq *Account) ensurePasswordSignInAllowedWithPasskeyPolicy(passkeyPolicy *PasskeyPolicy) error {
	if !passkeyPolicy.IsPasswordSignInAllowed() {
		return e.NewHTTPErrorf(http.StatusUnauthorized, "Passkey sign-in is required for this account.")
	}

	return nil
}

func (qq *Account) PasskeyPolicy(ctx ctxx.Context) (*PasskeyPolicy, error) {
	if qq.Data.PasskeyLoginEnabled {
		return NewPasskeyPolicy(true, false, false), nil
	}

	isTenantPasskeyRequired, err := qq.isTenantPasskeyAuthEnforced(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	if !isTenantPasskeyRequired {
		return NewPasskeyPolicy(false, false, false), nil
	}

	hasPasskeyCredentials, err := ctx.VisitorCtx().MainTx.PasskeyCredential.Query().
		Where(passkeycredential.AccountID(qq.Data.ID)).
		Exist(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return NewPasskeyPolicy(false, true, hasPasskeyCredentials), nil
}

// IsTenantPasskeyEnrollmentRequired reports whether the account must register a passkey before
// it can continue. In SSO sessions the identity provider decides on the second factor.
func (qq *Account) IsTenantPasskeyEnrollmentRequired(ctx ctxx.Context) (bool, error) {
	if ctx.VisitorCtx().IsSSOSession {
		return false, nil
	}
	passkeyPolicy, err := qq.PasskeyPolicy(ctx)
	if err != nil {
		log.Println(err)
		return false, err
	}

	return passkeyPolicy.IsTenantPasskeyEnrollmentRequired(), nil
}

func (qq *Account) authenticatePasswordSignIn(
	ctx ctxx.Context,
	attempt PasswordAttempt,
) (bool, error) {
	// Use the same start time as the in-memory limit so waiting for the writer
	// cannot restart a cooldown that has already elapsed.
	if qq.Data.LastLoginAttemptAt.After(attempt.startedAt.Add(-PasswordAttemptWindow)) {
		return false, e.NewHTTPErrorf(http.StatusUnauthorized, "Too many sign-in attempts. Please try again in 10 seconds.")
	}
	if err := qq.Data.Update().SetLastLoginAttemptAt(attempt.startedAt).Exec(ctx); err != nil {
		return false, err
	}
	return qq.checkPasswordAttempt(attempt)
}

func (qq *Account) PreparePasswordAttempt(password string, startedAt time.Time) PasswordAttempt {
	return PasswordAttempt{
		startedAt: startedAt,
		regular:   accountutil.PasswordHash(password, qq.Data.PasswordSalt),
		temporary: accountutil.PasswordHash(password, qq.Data.TemporaryPasswordSalt),
	}
}

func (qq *Account) IsAnyPasswordValid(ctx ctxx.Context, password string) (bool, error) {
	return qq.checkPasswordAttempt(qq.PreparePasswordAttempt(password, time.Now()))
}

func (qq *Account) checkPasswordAttempt(attempt PasswordAttempt) (bool, error) {
	if attempt.regular != "" && attempt.regular == qq.Data.PasswordHash {
		return true, nil
	}
	if attempt.temporary == "" || attempt.temporary != qq.Data.TemporaryPasswordHash {
		return false, nil
	}
	if !qq.Data.TemporaryPasswordExpiresAt.After(time.Now()) {
		return false, e.NewHTTPErrorf(http.StatusUnauthorized, "Temporary password expired.")
	}
	return true, nil
}

const PasswordAttemptWindow = 10 * time.Second

// NilableRecordSuccessfulLogin records the time of a successfully created login session.
func (qq *Account) NilableRecordSuccessfulLogin(ctx ctxx.Context) error {
	updatedAccount, err := qq.Data.Update().SetLastLoginAt(time.Now()).Save(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	qq.Data = updatedAccount
	return nil
}

func (qq *Account) IsPasskeyLoginRequired(ctx ctxx.Context) (bool, error) {
	passkeyPolicy, err := qq.PasskeyPolicy(ctx)
	if err != nil {
		log.Println(err)
		return false, err
	}

	return passkeyPolicy.IsPasskeyLoginRequired(), nil
}

func (qq *Account) IsTenantPasskeyAuthEnforced(ctx ctxx.Context) (bool, error) {
	return qq.isTenantPasskeyAuthEnforced(ctx)
}

func (qq *Account) isTenantPasskeyAuthEnforced(ctx ctxx.Context) (bool, error) {
	return ctx.VisitorCtx().MainTx.Tenant.Query().
		Where(
			tenant.PasskeyAuthEnforced(true),
			tenant.HasAccountAssignmentWith(
				tenantaccountassignment.AccountID(qq.Data.ID),
				tenantaccountassignment.Or(
					tenantaccountassignment.ExpiresAtIsNil(),
					tenantaccountassignment.ExpiresAtGT(time.Now()),
				),
			),
		).
		Exist(ctx)
}

func (qq *Account) IsPasskeyLoginEnabled() bool {
	return qq.Data.PasskeyLoginEnabled
}

func (qq *Account) GenerateAndSetPasskeyRecoveryCodes(ctx context.Context, count int) ([]string, error) {
	if count <= 0 {
		count = 10
	}

	salt, ok := accountutil.RandomSalt()
	if !ok {
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not generate backup codes.")
	}

	recoveryCodes := make([]string, 0, count)
	recoveryCodeHashes := make([]string, 0, count)

	for i := 0; i < count; i++ {
		recoveryCode, err := gonanoid.Generate(
			passkeyRecoveryCodeAlphabet,
			passkeyRecoveryCodeGroupLength*passkeyRecoveryCodeGroupCount,
		)
		if err != nil {
			log.Println(err)
			return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not generate backup codes.")
		}

		formattedCode := qq.formatPasskeyRecoveryCode(recoveryCode)
		recoveryCodes = append(recoveryCodes, formattedCode)

		normalizedCode := qq.normalizePasskeyRecoveryCode(formattedCode)
		recoveryCodeHashes = append(recoveryCodeHashes, accountutil.PasswordHash(normalizedCode, salt))
	}

	qq.Data = qq.Data.Update().
		SetPasskeyRecoveryCodeSalt(salt).
		SetPasskeyRecoveryCodeHashes(recoveryCodeHashes).
		SaveX(ctx)

	return recoveryCodes, nil
}

// IsPasskeyRecoveryCodeValid does not use up the code.
func (qq *Account) IsPasskeyRecoveryCodeValid(recoveryCode string) bool {
	hash := accountutil.PasswordHash(
		qq.normalizePasskeyRecoveryCode(recoveryCode),
		qq.Data.PasskeyRecoveryCodeSalt,
	)
	return slices.Contains(qq.Data.PasskeyRecoveryCodeHashes, hash)
}

func (qq *Account) consumePasskeyRecoveryCode(ctx ctxx.Context, codeHash string) (bool, error) {
	recoveryCodeHashes := qq.Data.PasskeyRecoveryCodeHashes

	for qi, existingHash := range recoveryCodeHashes {
		if codeHash == existingHash {
			recoveryCodeHashes = append(recoveryCodeHashes[:qi], recoveryCodeHashes[qi+1:]...)
			qq.Data = qq.Data.Update().SetPasskeyRecoveryCodeHashes(recoveryCodeHashes).SaveX(ctx)
			return true, nil
		}
	}

	return false, nil
}

func (qq *Account) SetPasskeyLoginEnabled(ctx ctxx.Context, isEnabled bool) {
	qq.Data = qq.Data.Update().SetPasskeyLoginEnabled(isEnabled).SaveX(ctx)
}

func (qq *Account) EnablePasskeyLogin(ctx ctxx.Context) {
	if qq.Data.PasskeyLoginEnabled {
		return
	}

	qq.SetPasskeyLoginEnabled(ctx, true)
}

func (qq *Account) DisablePasskeyLoginAndClearRecoveryCodes(ctx ctxx.Context) {
	qq.Data = qq.Data.Update().
		SetPasskeyLoginEnabled(false).
		SetPasskeyRecoveryCodeSalt("").
		SetPasskeyRecoveryCodeHashes([]string{}).
		SaveX(ctx)
}

func (qq *Account) ClearPasskeys(ctx ctxx.Context) error {
	_, err := ctx.MainCtx().MainTx.PasskeyCredential.Delete().
		Where(passkeycredential.AccountID(qq.Data.ID)).
		Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}

	qq.DisablePasskeyLoginAndClearRecoveryCodes(ctx)

	return nil
}

func (qq *Account) DisablePasskeyLoginAndClearRecoveryCodesIfNoCredentials(
	ctx ctxx.Context,
) (bool, error) {
	hasPasskeyCredentials, err := ctx.VisitorCtx().MainTx.PasskeyCredential.Query().
		Where(passkeycredential.AccountID(qq.Data.ID)).
		Exist(ctx)
	if err != nil {
		log.Println(err)
		return false, err
	}
	if hasPasskeyCredentials {
		return false, nil
	}

	qq.DisablePasskeyLoginAndClearRecoveryCodes(ctx)

	return true, nil
}

func (qq *Account) ClearPasskeyRecoveryCodes(ctx ctxx.Context) {
	qq.Data = qq.Data.Update().
		SetPasskeyRecoveryCodeSalt("").
		SetPasskeyRecoveryCodeHashes([]string{}).
		SaveX(ctx)
}

func (qq *Account) normalizePasskeyRecoveryCode(recoveryCode string) string {
	recoveryCode = strings.TrimSpace(recoveryCode)
	recoveryCode = strings.ReplaceAll(recoveryCode, "-", "")
	recoveryCode = strings.ToUpper(recoveryCode)
	return recoveryCode
}

func (qq *Account) formatPasskeyRecoveryCode(recoveryCode string) string {
	groups := make([]string, 0, passkeyRecoveryCodeGroupCount)
	for qi := 0; qi < len(recoveryCode); qi += passkeyRecoveryCodeGroupLength {
		groups = append(groups, recoveryCode[qi:qi+passkeyRecoveryCodeGroupLength])
	}

	return strings.Join(groups, "-")
}

func (qq *Account) IsPasswordValid(ctx ctxx.Context, password string) bool {
	passwordHash := accountutil.PasswordHash(password, qq.Data.PasswordSalt)
	return passwordHash == qq.Data.PasswordHash
}

func (qq *Account) ClearTemporaryPassword(ctx context.Context) {
	qq.Data.Update().
		SetTemporaryPasswordSalt("").
		SetTemporaryPasswordHash("").
		SetTemporaryPasswordExpiresAt(time.Time{}).
		SaveX(ctx)
}

// Unsafe because must be used with care...
//
// ctx is a plain context because removing the accounts of a deleted tenant runs with a privacy
// bypass that must not become a request context; see tenantmembership.
func (qq *Account) UnsafeDelete(ctx context.Context, mainTx *entmain.Tx, deletedBy int64, deletedAt time.Time) error {
	updated, err := qq.Data.Update().
		SetPasswordSalt("").
		SetPasswordHash("").
		SetTemporaryPasswordSalt("").
		SetTemporaryPasswordHash("").
		SetTemporaryPasswordExpiresAt(time.Time{}).
		SetTemporaryTwoFactorAuthKeyEncrypted("").
		SetTwoFactoryAuthKeyEncrypted("").
		SetTwoFactorAuthRecoveryCodeSalt("").
		SetTwoFactorAuthRecoveryCodeHashes([]string{}).
		SetPasskeyLoginEnabled(false).
		SetPasskeyRecoveryCodeSalt("").
		SetPasskeyRecoveryCodeHashes([]string{}).
		SetDeletedAt(deletedAt).
		SetDeletedBy(deletedBy). // TODO SetDeleter
		Save(ctx)
	if err != nil {
		return err
	}
	qq.Data = updated

	if _, err := mainTx.Session.Delete().Where(session.AccountID(qq.Data.ID)).Exec(ctx); err != nil {
		return err
	}
	if _, err := mainTx.PasskeyCredential.Delete().Where(passkeycredential.AccountID(qq.Data.ID)).Exec(ctx); err != nil {
		return err
	}
	// SSO identities stay, so that the provider's user is not created again; see sso.ResolveAccount.
	_, err = mainTx.WebAuthnChallenge.Delete().Where(webauthnchallenge.AccountID(qq.Data.ID)).Exec(ctx)
	return err
}

func (qq *Account) RemoveAllTenantAssignments(ctx ctxx.Context) error {
	_, err := ctx.MainCtx().MainTx.TenantAccountAssignment.Delete().
		Where(tenantaccountassignment.AccountID(qq.Data.ID)).
		Exec(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (qq *Account) InvalidateSessions(ctx ctxx.Context) error {
	_, err := ctx.MainCtx().MainTx.Session.Delete().
		Where(session.AccountID(qq.Data.ID)).
		Exec(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (qq *Account) GenerateTemporaryPassword(ctx context.Context) (string, time.Time, error) {
	password, err := NewTemporaryPassword()
	if err != nil {
		return "", time.Time{}, err
	}
	return qq.InstallTemporaryPassword(ctx, password)
}

func (qq *Account) SetTemporaryPassword(ctx context.Context, password string) (time.Time, error) {
	prepared, err := prepareTemporaryPassword(password)
	if err != nil {
		return time.Time{}, err
	}
	_, expires, err := qq.InstallTemporaryPassword(ctx, prepared)
	return expires, err
}

func (qq *Account) InstallTemporaryPassword(ctx context.Context, password *TemporaryPassword) (string, time.Time, error) {
	expiresAt := time.Now().Add(7 * 24 * time.Hour)
	if err := qq.Data.Update().SetTemporaryPasswordSalt(password.salt).SetTemporaryPasswordHash(password.hash).SetTemporaryPasswordExpiresAt(expiresAt).Exec(ctx); err != nil {
		return "", time.Time{}, err
	}
	return password.plaintext, expiresAt, nil
}

// ErrWrongCurrentPassword is returned by ChangePassword.
var ErrWrongCurrentPassword = errors.New("wrong current password")

// ChangePassword keeps the session identified by currentSessionValue and signs out all
// other sessions, so that a compromised session does not survive the change.
func (qq *Account) ChangePassword(
	ctx ctxx.Context,
	currentPassword string,
	newPassword string,
	confirmPassword string,
	currentSessionValue string,
) error {
	isValid, err := qq.IsAnyPasswordValid(ctx, currentPassword)
	if err != nil {
		return err
	}
	if !isValid {
		return ErrWrongCurrentPassword
	}

	if currentPassword == newPassword {
		return e.NewHTTPErrorf(http.StatusBadRequest, "New password must be different from current password.")
	}

	return qq.setPasswordAndSignOutOtherSessions(
		ctx,
		newPassword,
		confirmPassword,
		currentSessionValue,
	)
}

// SetInitialPassword lets accounts that signed in with a temporary password choose a
// password. Replacing an existing password requires ChangePassword and the current password.
// Other sessions are signed out because the temporary password may have been intercepted.
func (qq *Account) SetInitialPassword(
	ctx ctxx.Context,
	password string,
	confirmPassword string,
	currentSessionValue string,
) error {
	if qq.HasPassword() {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"A password is already set. Please use the change password form instead.",
		)
	}

	return qq.setPasswordAndSignOutOtherSessions(
		ctx,
		password,
		confirmPassword,
		currentSessionValue,
	)
}

func (qq *Account) setPasswordAndSignOutOtherSessions(
	ctx ctxx.Context,
	password string,
	confirmPassword string,
	currentSessionValue string,
) error {
	if err := qq.SetPassword(ctx, password, confirmPassword); err != nil {
		return err
	}
	return qq.SignOutOtherSessions(ctx, currentSessionValue)
}

// SignOutOtherSessions keeps the session identified by currentSessionValue.
func (qq *Account) SignOutOtherSessions(ctx ctxx.Context, currentSessionValue string) error {
	if strings.TrimSpace(currentSessionValue) == "" {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid session cookie.")
	}

	if _, err := ctx.MainCtx().MainTx.WebAuthnChallenge.Delete().Where(webauthnchallenge.AccountID(qq.Data.ID), webauthnchallenge.UsedAtIsNil()).Exec(ctx); err != nil {
		return err
	}
	_, err := ctx.MainCtx().MainTx.Session.Delete().
		Where(
			session.AccountID(qq.Data.ID),
			session.ValueNEQ(sessionmodel.HashValue(currentSessionValue)),
		).
		Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	return nil
}

func (qq *Account) SetPassword(ctx ctxx.Context, password, confirmPassword string) error {
	// TODO add additional password rules?
	if utf8.RuneCountInString(password) < 12 {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Password must be at least twelve characters long.")
	}

	if password != confirmPassword {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Passwords do not match.")
	}

	salt, ok := accountutil.RandomSalt()
	if !ok {
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not generate salt.")
	}

	passwordHash := accountutil.PasswordHash(password, salt)

	qq.Data.Update().
		SetPasswordSalt(salt).
		SetPasswordHash(passwordHash).
		// Clear temporary password fields
		SetTemporaryPasswordSalt("").
		SetTemporaryPasswordHash("").
		SetTemporaryPasswordExpiresAt(time.Time{}).
		SaveX(ctx)

	return nil
}

func (qq *Account) HasPassword() bool {
	return qq.Data.PasswordHash != "" && qq.Data.PasswordSalt != ""
}

func (qq *Account) HasTemporaryPassword() bool {
	return qq.Data.TemporaryPasswordHash != "" && qq.Data.TemporaryPasswordSalt != "" &&
		qq.Data.TemporaryPasswordExpiresAt.After(time.Now())
}

// same in User.Name()
func (qq *Account) Name() string {
	var elems []string
	if qq.Data.FirstName != "" {
		elems = append(elems, qq.Data.FirstName)
	}
	if qq.Data.LastName != "" {
		elems = append(elems, qq.Data.LastName)
	}
	if len(elems) > 0 {
		return strings.Join(elems, " ")
	}
	// TODO does this expose to many details?
	return qq.Data.Email.String()
}
