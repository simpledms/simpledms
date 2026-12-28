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
	"github.com/simpledms/simpledms/util/accountutil"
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
	data, err := autil.FormData[ResetPasswordCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	if !qq.infra.SystemConfig().CanSendMails() {
		// Nobody would get the new password, and a temporary one that still works would be replaced.
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Passwords cannot be reset because this server does not send emails. Please contact your administrator.",
		)
	}
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("reset-password-ip", clientKeyFromRequest(req)),
		resetRateLimitWindow,
		resetRateLimitPerIP,
	) {
		return e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many password reset requests. Please try again in 10 minutes.",
		)
	}
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("reset-password-email", normalizeRateLimitedEmail(data.Email)),
		resetRateLimitWindow,
		resetRateLimitPerEmail,
	) {
		return e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many password reset requests. Please try again in 10 minutes.",
		)
	}

	isSent, err := qq.sendTemporaryPassword(ctx, data.Email)
	if err != nil {
		return err
	}
	if !isSent {
		// Takes as long as setting a temporary password. Otherwise the form would tell which emails
		// have an account with a password.
		accountutil.PasswordHash(data.Email, "")
	}
	rw.AddRenderables(widget.NewSnackbarf(
		"If an account with this email exists, a new temporary password was sent.",
	))

	return nil
}

// sendTemporaryPassword reports whether an account with the email exists and can use a password.
func (qq *ResetPasswordCmd) sendTemporaryPassword(ctx ctxx.Context, email string) (bool, error) {
	accountx, err := ctx.VisitorCtx().MainTx.Account.Query().Where(account.Email(entx.NewCIText(email))).Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return false, nil
		}

		log.Println(err)
		return false, err
	}

	requirement, err := qq.connectionService.Requirement(ctx, ctx.VisitorCtx().MainTx, accountx.ID)
	if err != nil {
		return false, err
	}
	if requirement.IsSSORequired && CanUseSSO(accountx, qq.infra.SystemConfig().IsSaaSModeEnabled()) {
		return false, nil
	}

	accountm := account2.NewAccount(accountx)

	newPassword, expiresAt, err := accountm.GenerateTemporaryPassword(ctx)
	if err != nil {
		log.Println(err)
		return false, err
	}

	mailer.NewMailer().ResetPassword(
		ctx,
		accountx,
		newPassword,
		expiresAt,
		qq.infra.SystemConfig().AbsoluteURL("/"),
	)
	return true, nil
}
