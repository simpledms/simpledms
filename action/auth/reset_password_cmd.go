package auth

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entx"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/model/main/sso"

	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type ResetPasswordCmd struct {
	infra              *common.Infra
	actions            *Actions
	requestRateLimiter *account2.RequestRateLimiter
	connectionService  *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[ResetPasswordCmdData]
}

func NewResetPasswordCmd(
	infra *common.Infra,
	actions *Actions,
	requestRateLimiter *account2.RequestRateLimiter,
	connectionService *sso.ConnectionService,
) *ResetPasswordCmd {
	config := actionx.NewConfig(actions.Route("reset-password-cmd"), false).
		EnablePublicAccess()
	return &ResetPasswordCmd{
		infra:              infra,
		actions:            actions,
		requestRateLimiter: requestRateLimiter,
		connectionService:  connectionService,
		Config:             config,
		FormHelper: autil.NewFormHelperX[ResetPasswordCmdData](
			infra,
			config,
			widget.T("Reset password"),
			widget.T("Reset"),
		),
	}
}

func (qq *ResetPasswordCmd) Data(email string) *ResetPasswordCmdData {
	return &ResetPasswordCmdData{
		Email: email,
	}
}

func (qq *ResetPasswordCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	return autil.RunPrepared(qq, rw, req, ctx)
}

func (qq *ResetPasswordCmd) PrepareWrite(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) (autil.PreparedWrite, error) {
	data, err := autil.FormData[ResetPasswordCmdData](rw, req, ctx)
	if err != nil {
		return nil, err
	}
	data.Email = normalizeEmail(data.Email)
	if !qq.infra.SystemConfig().CanSendMails() {
		// Nobody would get the new password, and a temporary one that still works would be replaced.
		return nil, e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Passwords cannot be reset because this server does not send emails. Please contact your administrator.",
		)
	}
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("reset-password-ip", clientKeyFromRequest(req)),
		resetRateLimitWindow,
		resetRateLimitPerIP,
	) {
		return nil, e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many password reset requests. Please try again in 10 minutes.",
		)
	}
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("reset-password-email", data.Email),
		resetRateLimitWindow,
		resetRateLimitPerEmail,
	) {
		return nil, e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many password reset requests. Please try again in 10 minutes.",
		)
	}

	// Generate a password for every address before acquiring the writer.
	password, err := account2.NewTemporaryPassword()
	if err != nil {
		return nil, err
	}
	return func(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
		if err := qq.sendTemporaryPassword(ctx, data.Email, password); err != nil {
			return err
		}
		rw.AddRenderables(widget.NewSnackbarf("If an account with this email exists, an email with the next steps was sent."))
		return nil
	}, nil
}

func (qq *ResetPasswordCmd) sendTemporaryPassword(ctx ctxx.Context, email string, password *account2.TemporaryPassword) error {
	accountx, err := ctx.VisitorCtx().MainTx.Account.Query().Where(account.Email(entx.NewCIText(email))).Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return nil
		}

		log.Println(err)
		return err
	}

	requirement, err := qq.connectionService.Requirement(ctx, ctx.VisitorCtx().MainTx, accountx.ID)
	if err != nil {
		return err
	}
	if requirement.IsSSORequired && CanUseSSO(accountx, qq.infra.SystemConfig().IsSaaSModeEnabled()) {
		return nil
	}

	signInURL := qq.infra.SystemConfig().AbsoluteURL("/")
	if accountx.PasskeyLoginEnabled {
		// A password would not work as long as the account has a passkey.
		mailer.NewMailer().ResetPasswordWithPasskey(ctx, accountx, signInURL)
		return nil
	}

	accountm := account2.NewAccount(accountx)

	newPassword, expiresAt, err := accountm.InstallTemporaryPassword(ctx, password)
	if err != nil {
		log.Println(err)
		return err
	}

	mailer.NewMailer().ResetPassword(
		ctx,
		accountx,
		newPassword,
		expiresAt,
		signInURL,
	)
	return nil
}
