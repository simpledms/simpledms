package spaces

import (
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	spacemodel "github.com/simpledms/simpledms/model/tenant/space"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type EditSpaceCmdData struct {
	SpaceID               string `validate:"required" form_attr_type:"hidden"`
	Name                  string `validate:"required"`
	Description           string
	AcceptsInboxTransfers bool
}

type EditSpaceCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[EditSpaceCmdData]
}

func NewRenameSpace(infra *common.Infra, actions *Actions) *EditSpaceCmd {
	config := actionx.NewConfig(actions.Route("edit-space-cmd"), false)
	return &EditSpaceCmd{
		infra:      infra,
		actions:    actions,
		Config:     config,
		FormHelper: autil.NewFormHelper[EditSpaceCmdData](infra, config, widget.T("Edit Space")),
	}
}

func (qq *EditSpaceCmd) Data(
	spaceID, name, description string, acceptsInboxTransfers bool,
) *EditSpaceCmdData {
	return &EditSpaceCmdData{
		SpaceID:               spaceID,
		Name:                  name,
		Description:           description,
		AcceptsInboxTransfers: acceptsInboxTransfers,
	}
}

func (qq *EditSpaceCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[EditSpaceCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	spacex, err := ctx.TenantCtx().TTx.Space.Query().
		Where(space.PublicID(entx.NewCIText(data.SpaceID))).
		Only(ctx)
	if err != nil {
		if enttenant.IsNotFound(err) {
			return e.NewHTTPErrorf(http.StatusNotFound, "Space not found.")
		}
		return err
	}

	err = spacemodel.NewSpace(spacex).Edit(
		ctx, data.Name, data.Description, data.AcceptsInboxTransfers,
	)
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.SpaceUpdated.String())
	rw.AddRenderables(widget.NewSnackbarf("Changes saved."))

	return nil
}
