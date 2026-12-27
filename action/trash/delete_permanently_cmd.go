package trash

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type DeletePermanentlyCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewDeletePermanentlyCmd(infra *common.Infra, actions *Actions) *DeletePermanentlyCmd {
	return &DeletePermanentlyCmd{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("delete-permanently-cmd"),
			false,
		),
	}
}

func (qq *DeletePermanentlyCmd) Data(fileID string) *DeletePermanentlyCmdData {
	return &DeletePermanentlyCmdData{
		FileID: fileID,
	}
}

func (qq *DeletePermanentlyCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormData[DeletePermanentlyCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	filex, err := trashmodel.NewTrashService(qq.infra.FileSystem().PermanentFileDeletion()).
		DeleteFile(ctx.SpaceCtx(), data.FileID)
	if err != nil {
		return trashError(err)
	}

	rw.Header().Set("HX-Trigger", event.FileDeletedPermanently.String())
	rw.AddRenderables(widget.NewSnackbarf("«%s» deleted permanently.", filex.Name))
	return nil
}

// HTMXAttrs returns the attributes of an element that deletes the file after a confirmation.
func (qq *DeletePermanentlyCmd) HTMXAttrs(ctx ctxx.Context, filex *enttenant.File) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost: qq.Endpoint(),
		HxVals: util.JSON(qq.Data(filex.PublicID.String())),
		HxSwap: "none",
		HxConfirm: widget.Tf(
			"Delete «%s» permanently? All its versions, tags, field values and notes will be deleted as well. This cannot be undone.",
			filex.Name,
		).String(ctx),
	}
}
