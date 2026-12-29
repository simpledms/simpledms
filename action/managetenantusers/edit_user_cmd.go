package managetenantusers

import (
	"log"

	"github.com/simpledms/simpledms/action/auth"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	tenantusermodel "github.com/simpledms/simpledms/model/main/tenantuser"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type EditUserCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[EditUserCmdData]
}

func NewEditUserCmd(infra *common.Infra, actions *Actions) *EditUserCmd {
	config := actionx.NewConfig(actions.Route("edit-user-cmd"), false)
	return &EditUserCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
		FormHelper: autil.NewFormHelper[EditUserCmdData](
			infra, config, widget.T("Edit user"),
		).SetExtraFields(func(req *httpx.Request, ctx ctxx.Context) ([]widget.IWidget, error) {
			if req.PostFormValue("Role") == tenantrole.Owner.String() {
				return nil, nil
			}
			return auth.OwnerConfirmationFields(req, ctx)
		}),
	}
}

func (qq *EditUserCmd) Data(userx *enttenant.User) *EditUserCmdData {
	return &EditUserCmdData{
		UserID:    userx.PublicID.String(),
		Role:      userx.Role,
		FirstName: userx.FirstName,
		LastName:  userx.LastName,
	}
}

func (qq *EditUserCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	data, err := autil.FormData[EditUserCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	if data.Role == tenantrole.Owner {
		isOwner, err := ctx.TenantCtx().TTx.User.Query().
			Where(
				user.PublicID(entx.NewCIText(data.UserID)),
				user.RoleEQ(tenantrole.Owner),
			).
			Exist(ctx)
		if err != nil {
			log.Println(err)
			return err
		}
		if !isOwner {
			// Owners can connect a provider that signs in all accounts of the organization.
			if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
				return err
			}
		}
	}

	err = tenantusermodel.Edit(
		ctx,
		ctx.TenantCtx().Tenant.ID,
		data.UserID,
		data.Role,
		data.FirstName,
		data.LastName,
	)
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.UserUpdated.String())
	rw.AddRenderables(widget.NewSnackbarf("Changes saved."))
	return nil
}
