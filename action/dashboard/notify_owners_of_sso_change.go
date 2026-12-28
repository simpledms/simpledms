package dashboard

import (
	"log"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/model/main/tenantuser"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// notifyOwnersOfSSOChange queues the mails in the transaction of the change, so none is sent
// without it. The acting owner gets one too, because somebody else may use their session.
func notifyOwnersOfSSOChange(infra *common.Infra, ctx ctxx.Context, change *widget.Text) error {
	tenantx := ctx.TenantCtx().Tenant
	owners, err := tenantuser.NewEntTenantUserRepository().OwnerAccounts(ctx, tenantx.ID)
	if err != nil {
		log.Println(err)
		return err
	}
	settingsURL := ""
	if infra.SystemConfig().PublicOrigin() != "" {
		settingsURL = infra.SystemConfig().AbsoluteURL(route.OrganizationSettings(tenantx.PublicID.String()))
	}
	for _, ownerx := range owners {
		mailer.NewTenantMailer(tenantx.ID).SSOConnectionChanged(ctx, ownerx, change, settingsURL)
	}
	return nil
}
