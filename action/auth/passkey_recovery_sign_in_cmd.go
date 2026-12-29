package auth

import (
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type PasskeyRecoverySignInCmd struct {
	infra              *common.Infra
	actions            *Actions
	passkeyService     *account2.PasskeyService
	requestRateLimiter *account2.RequestRateLimiter
	*actionx.Config
	*autil.FormHelper[PasskeyRecoverySignInCmdData]
}

func NewPasskeyRecoverySignInCmd(
	infra *common.Infra,
	actions *Actions,
	passkeyService *account2.PasskeyService,
	requestRateLimiter *account2.RequestRateLimiter,
) *PasskeyRecoverySignInCmd {
	config := actionx.NewConfig(actions.Route("passkey-recovery-sign-in-cmd"), false).
		EnablePublicAccess()
	return &PasskeyRecoverySignInCmd{
		infra:              infra,
		actions:            actions,
		passkeyService:     passkeyService,
		requestRateLimiter: requestRateLimiter,
		Config:             config,
		FormHelper: autil.NewFormHelperX[PasskeyRecoverySignInCmdData](
			infra,
			config,
			widget.T("Sign in with backup code"),
			widget.T("Sign in"),
		),
	}
}

func (qq *PasskeyRecoverySignInCmd) Data(email, recoveryCode string) *PasskeyRecoverySignInCmdData {
	return &PasskeyRecoverySignInCmdData{
		Email:      email,
		BackupCode: recoveryCode,
	}
}

func (qq *PasskeyRecoverySignInCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	return autil.RunPrepared(qq, rw, req, ctx)
}

func (qq *PasskeyRecoverySignInCmd) PrepareWrite(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) (autil.PreparedWrite, error) {
	data, err := autil.FormData[PasskeyRecoverySignInCmdData](rw, req, ctx)
	if err != nil {
		return nil, err
	}
	data.Email = normalizeEmail(data.Email)

	if !qq.requestRateLimiter.Allow(
		rateLimitKey("backup-code-ip", clientKeyFromRequest(req)),
		signInRateLimitWindow,
		signInRateLimitPerIP,
	) {
		return nil, e.NewHTTPErrorf(http.StatusTooManyRequests, "Too many sign-in attempts. Please try again in a minute.")
	}
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("backup-code-email", data.Email),
		backupCodeRateLimitWindow,
		backupCodeRateLimitPerEmail,
	) {
		return nil, e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many backup sign-in attempts. Please try again in 10 seconds.",
		)
	}

	attempt, err := qq.passkeyService.PrepareRecoveryAttempt(ctx, data.Email, data.BackupCode)
	if err != nil {
		return nil, err
	}
	return func(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
		accountx, err := qq.passkeyService.SignInWithRecoveryCode(
			ctx,
			data.Email,
			attempt,
		)
		if err != nil {
			return err
		}

		err = createAccountSession(
			rw,
			req,
			ctx,
			accountx,
			SignInMethodBackupCode,
			data.TemporarySession,
			qq.infra.SystemConfig().IsSaaSModeEnabled(),
			qq.infra.SystemConfig().AllowInsecureCookies(),
		)
		if err != nil {
			return err
		}

		updatedAccountx, err := ctx.VisitorCtx().MainTx.Account.Get(ctx, accountx.ID)
		if err != nil {
			return err
		}

		recoveryCodesCount := len(updatedAccountx.PasskeyRecoveryCodeHashes)
		mailer.NewMailer().RecoveryCodeSignIn(ctx, updatedAccountx, recoveryCodesCount)
		message := widget.NewSnackbarf("Signed in. %d backup codes left.", recoveryCodesCount)
		if recoveryCodesCount == 1 {
			message = widget.NewSnackbarf("Signed in. 1 backup code left.")
		}
		rw.AddRenderables(message)
		rw.Header().Set("HX-Redirect", route.Dashboard())

		return nil
	}, nil
}
