package auth

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	// IdentityConfirmationFieldName is the form field that ConfirmIdentity reads.
	IdentityConfirmationFieldName = "IdentityConfirmation"

	// passkeyAssertionPrefix tells a signed passkey response from a backup code.
	passkeyAssertionPrefix = "passkey:"

	// recentSignInWindow leaves an SSO user time to finish a form after signing in for it. The
	// message of ensureRecentSignIn names it.
	recentSignInWindow = 15 * time.Minute
)

// identityProof is what the user of a session confirms a sensitive request with.
type identityProof int

const (
	identityProofPassword identityProof = iota
	identityProofPasskey
	identityProofRecentSSOSignIn
)

// ConfirmIdentity keeps somebody with a stolen session from adding a way to sign in or to read the
// documents. The request must carry the password, or a passkey response if the account signs in with
// a passkey. It confirms this request only and does not unlock later ones. Sessions of an identity
// provider have neither, so they must be recent.
//
// Call it after autil.FormData, which limits the size of the request.
func ConfirmIdentity(infra *common.Infra, req *httpx.Request, ctx *ctxx.MainContext) error {
	return confirmIdentity(infra, req, ctx, req.PostFormValue(IdentityConfirmationFieldName), false)
}

func confirmIdentity(
	infra *common.Infra,
	req *httpx.Request,
	ctx *ctxx.MainContext,
	proof string,
	acceptsBackupCode bool,
) error {
	requiredProof, err := requiredIdentityProof(ctx)
	if err != nil {
		return err
	}
	if requiredProof == identityProofRecentSSOSignIn {
		return ensureRecentSignIn(req, ctx)
	}
	if proof == "" {
		if requiredProof == identityProofPasskey {
			return newPasskeyRequiredError()
		}
		return e.NewHTTPErrorf(http.StatusForbidden, "Please enter your password to continue.")
	}

	forgetAttempts, err := limitIdentityAttempts(infra, req)
	if err != nil {
		return err
	}
	if requiredProof == identityProofPasskey {
		err = confirmWithPasskey(infra, req, ctx, proof, acceptsBackupCode)
	} else {
		err = confirmWithPassword(ctx, proof)
	}
	if err != nil {
		return err
	}
	forgetAttempts()
	return nil
}

// limitIdentityAttempts keeps somebody who took over a session from trying out passwords. A limit
// for the account would also stop its owner. Call forgetAttempts after a correct proof.
func limitIdentityAttempts(infra *common.Infra, req *httpx.Request) (forgetAttempts func(), err error) {
	sessionValue, err := currentSessionValue(req)
	if err != nil {
		return nil, err
	}
	rateLimiter := infra.IdentityConfirmationRateLimiter()
	key := rateLimitKey("confirm-identity", sessionmodel.HashValue(sessionValue))
	if !rateLimiter.Allow(key, signInRateLimitWindow, identityConfirmationRateLimit) {
		return nil, e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many attempts. Please try again in a minute.",
		)
	}
	return func() { rateLimiter.Forget(key) }, nil
}

func confirmWithPassword(ctx *ctxx.MainContext, password string) error {
	accountm := account.NewAccount(ctx.Account)
	if accountm.HasPassword() && accountm.IsPasswordValid(ctx, password) {
		return nil
	}
	if accountm.HasTemporaryPassword() {
		isValid, err := accountm.IsAnyPasswordValid(ctx, password)
		if err != nil {
			return err
		}
		if isValid {
			return nil
		}
	}
	return e.NewHTTPErrorf(http.StatusForbidden, "The password is wrong.")
}

// requiredIdentityProof follows how the session was signed in, because the user has that at hand.
func requiredIdentityProof(ctx *ctxx.MainContext) (identityProof, error) {
	if ctx.IsSSOSession {
		return identityProofRecentSSOSignIn, nil
	}
	accountm := account.NewAccount(ctx.Account)
	policy, err := accountm.PasskeyPolicy(ctx)
	if err != nil {
		return 0, err
	}
	if !policy.IsPasswordSignInAllowed() {
		return identityProofPasskey, nil
	}
	if !accountm.HasPassword() && !accountm.HasTemporaryPassword() {
		return 0, e.NewHTTPErrorf(http.StatusForbidden, "Please set a password for your account first.")
	}
	return identityProofPassword, nil
}

func confirmWithPasskey(
	infra *common.Infra,
	req *httpx.Request,
	ctx *ctxx.MainContext,
	proof string,
	acceptsBackupCode bool,
) error {
	assertionJSON, isAssertion := strings.CutPrefix(proof, passkeyAssertionPrefix)
	if !isAssertion {
		if !acceptsBackupCode {
			return newPasskeyRequiredError()
		}
		// The code still works if the user cancels the registration. Adding the passkey replaces all codes.
		if !account.NewAccount(ctx.Account).IsPasskeyRecoveryCodeValid(proof) {
			return e.NewHTTPErrorf(
				http.StatusForbidden, "The backup code is wrong or was already used.",
			)
		}
		return nil
	}

	var assertion struct {
		ChallengeID string          `json:"challengeId"`
		Credential  json.RawMessage `json:"credential"`
	}
	err := json.Unmarshal([]byte(assertionJSON), &assertion)
	if err != nil || assertion.ChallengeID == "" || len(assertion.Credential) == 0 {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid passkey response payload.")
	}
	accountx, err := newPasskeyService(infra).FinishDiscoverableSignIn(
		ctx, req, assertion.ChallengeID, assertion.Credential,
	)
	if httpErr, ok := errors.AsType[*e.HTTPError](err); ok && httpErr.StatusCode() == http.StatusUnauthorized {
		// Its message says that the sign-in failed, but the user is signed in.
		return newPasskeyRefusedError()
	}
	if err != nil {
		return err
	}
	if accountx.ID != ctx.Account.ID {
		return newPasskeyRefusedError()
	}
	return nil
}

func newPasskeyService(infra *common.Infra) *account.PasskeyService {
	return account.NewPasskeyService(
		infra.SystemConfig().PublicOrigin(),
		infra.SystemConfig().WebAuthnRPID(),
		infra.SystemConfig().WebAuthnRPName(),
		infra.PasskeyResponseLimiter(),
	)
}

func newSignInRequiredError() error {
	return e.NewHTTPErrorf(http.StatusUnauthorized, "You must be signed in to perform this action.")
}

func newPasskeyRequiredError() error {
	return e.NewHTTPErrorf(http.StatusForbidden, "Please confirm with your passkey to continue.")
}

func newPasskeyRefusedError() error {
	return e.NewHTTPErrorf(
		http.StatusForbidden,
		"Passkey confirmation failed. Please try again with a passkey of the account you are signed in with.",
	)
}

// confirmIdentityForPasskeys exempts accounts without backup codes. Whoever lost their passkey and
// used the last code has no proof left.
func confirmIdentityForPasskeys(
	infra *common.Infra,
	req *httpx.Request,
	ctx *ctxx.MainContext,
	proof string,
	acceptsBackupCode bool,
) error {
	if isExemptForPasskeys(ctx) {
		return nil
	}
	return confirmIdentity(infra, req, ctx, proof, acceptsBackupCode)
}

func isExemptForPasskeys(ctx *ctxx.MainContext) bool {
	return ctx.Account.PasskeyLoginEnabled && len(ctx.Account.PasskeyRecoveryCodeHashes) == 0
}

func ensureRecentSignIn(req *httpx.Request, ctx *ctxx.MainContext) error {
	isRecent, err := isRecentSignIn(req, ctx)
	if err != nil {
		return err
	}
	if !isRecent {
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"Please sign out and sign in again. This action needs a sign-in within the last 15 minutes.",
		)
	}
	return nil
}

func isRecentSignIn(req *httpx.Request, ctx *ctxx.MainContext) (bool, error) {
	sessionValue, err := currentSessionValue(req)
	if err != nil {
		return false, err
	}
	isRecent, err := ctx.MainTx.Session.Query().
		Where(
			session.Value(sessionmodel.HashValue(sessionValue)),
			session.AccountID(ctx.Account.ID),
			session.CreatedAtGT(time.Now().Add(-recentSignInWindow)),
		).
		Exist(ctx)
	if err != nil {
		log.Println(err)
		return false, err
	}
	return isRecent, nil
}

// IdentityConfirmationFields returns the fields of a form that ConfirmIdentity checks. It refuses
// an SSO session that is too old already when the form opens, so that nobody fills it in for
// nothing.
func IdentityConfirmationFields(req *httpx.Request, ctx ctxx.Context) ([]widget.IWidget, error) {
	if !ctx.IsMainCtx() {
		return nil, newSignInRequiredError()
	}
	return identityConfirmationFields(req, ctx.MainCtx(), false)
}

func identityConfirmationFields(
	req *httpx.Request,
	ctx *ctxx.MainContext,
	acceptsBackupCode bool,
) ([]widget.IWidget, error) {
	requiredProof, err := requiredIdentityProof(ctx)
	if err != nil {
		return nil, err
	}
	if requiredProof == identityProofRecentSSOSignIn {
		return nil, ensureRecentSignIn(req, ctx)
	}
	return []widget.IWidget{newIdentityConfirmation(ctx, requiredProof, acceptsBackupCode)}, nil
}

func newIdentityConfirmation(
	ctx *ctxx.MainContext,
	requiredProof identityProof,
	acceptsBackupCode bool,
) *widget.IdentityConfirmation {
	confirmation := &widget.IdentityConfirmation{
		Name:  IdentityConfirmationFieldName,
		Email: ctx.Account.Email.String(),
	}
	if requiredProof == identityProofPasskey {
		confirmation.IsPasskey = true
		confirmation.IsBackupCodeAccepted = acceptsBackupCode
		return confirmation
	}
	accountm := account.NewAccount(ctx.Account)
	// Without "your", an owner could take it for the password of the user they create.
	switch {
	case !accountm.HasTemporaryPassword():
		confirmation.PasswordLabel = widget.T("Your password")
	case accountm.HasPassword():
		confirmation.PasswordLabel = widget.T("Your current or temporary password")
	default:
		confirmation.PasswordLabel = widget.T("Your temporary password")
	}
	return confirmation
}

// OwnerConfirmationFields is IdentityConfirmationFields for a form that needs the proof only if its
// Role field makes somebody an owner.
func OwnerConfirmationFields(_ *httpx.Request, ctx ctxx.Context) ([]widget.IWidget, error) {
	if !ctx.IsMainCtx() {
		return nil, newSignInRequiredError()
	}
	requiredProof, err := requiredIdentityProof(ctx.MainCtx())
	if _, isRefusal := errors.AsType[*e.HTTPError](err); isRefusal {
		// The form still works for other roles.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if requiredProof == identityProofRecentSSOSignIn {
		return nil, nil
	}
	confirmation := newIdentityConfirmation(ctx.MainCtx(), requiredProof, false)
	confirmation.NeededIfField = "Role"
	confirmation.NeededIfValue = tenantrole.Owner.String()
	return []widget.IWidget{confirmation}, nil
}
