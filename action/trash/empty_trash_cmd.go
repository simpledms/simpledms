package trash

import (
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type EmptyTrashCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewEmptyTrashCmd(infra *common.Infra, actions *Actions) *EmptyTrashCmd {
	return &EmptyTrashCmd{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("empty-trash-cmd"),
			false,
		),
	}
}

func (qq *EmptyTrashCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	err := trashmodel.NewTrashService(qq.infra.FileSystem().PermanentFileDeletion()).
		Empty(ctx.SpaceCtx())
	if err != nil {
		return trashError(err)
	}

	rw.Header().Set("HX-Trigger", event.FileDeletedPermanently.String())
	rw.AddRenderables(widget.NewSnackbarf("Trash emptied."))
	return nil
}
