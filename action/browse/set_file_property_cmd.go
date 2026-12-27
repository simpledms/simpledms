package browse

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/property"
	propertymodel "github.com/simpledms/simpledms/model/tenant/property"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO in browse or property package?
type SetFilePropertyCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewSetFilePropertyCmd(infra *common.Infra, actions *Actions) *SetFilePropertyCmd {
	config := actionx.NewConfig(
		actions.Route("set-file-property-cmd"),
		false,
	)
	return &SetFilePropertyCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *SetFilePropertyCmd) Data(fileID string, propertyID int64) *SetFilePropertyCmdData {
	return &SetFilePropertyCmdData{
		FileID:     fileID,
		PropertyID: propertyID,
	}
}

func (qq *SetFilePropertyCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormData[SetFilePropertyCmdFormData](rw, req, ctx)
	if err != nil {
		return err
	}

	filex, err := qq.infra.FileRepo.Get(ctx, data.FileID)
	if err != nil {
		return err
	}

	propertyx := ctx.SpaceCtx().Space.QueryProperties().Where(property.ID(data.PropertyID)).OnlyX(ctx)
	service := propertymodel.NewFilePropertyAssignmentService()
	message := wx.NewSnackbarf("«%s» saved.", propertyx.Name)
	if isFilePropertyCleared(propertyx.Type, req.PostForm) {
		if _, _, err := service.Remove(ctx, filex.Data.ID, data.PropertyID); err != nil {
			return err
		}
		message = wx.NewSnackbarf("«%s» removed.", propertyx.Name)
	} else {
		value, err := filePropertyValue(propertyx.Type, filePropertyValuesFromSet(data))
		if err != nil {
			return err
		}
		if _, _, err := service.Set(ctx, filex.Data.ID, data.PropertyID, value); err != nil {
			return err
		}
	}

	rw.Header().Set("HX-Reswap", "none")
	rw.Header().Set("HX-Trigger", event.FilePropertyUpdated.String())

	rw.AddRenderables(message)

	return nil
}
