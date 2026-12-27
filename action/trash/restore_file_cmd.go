package trash

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type RestoreFileCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewRestoreFileCmd(infra *common.Infra, actions *Actions) *RestoreFileCmd {
	return &RestoreFileCmd{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("restore-file-cmd"),
			false,
		),
	}
}

func (qq *RestoreFileCmd) Data(fileID string) *RestoreFileCmdData {
	return &RestoreFileCmdData{
		FileID: fileID,
	}
}

func (qq *RestoreFileCmd) DataWithOptions(fileID string) *RestoreFileCmdData {
	return &RestoreFileCmdData{
		FileID: fileID,
	}
}

func (qq *RestoreFileCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[RestoreFileCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	ctxWithDeleted := schema.SkipSoftDelete(ctx)
	filex := ctx.SpaceCtx().TTx.File.Query().
		Where(
			file.PublicID(entx.NewCIText(data.FileID)),
			file.SpaceID(ctx.SpaceCtx().Space.ID), // not necessary because implicit, just for safety
		).
		OnlyX(ctxWithDeleted)

	if filex.IsDirectory {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Folders cannot be restored.")
	}
	if filex.DeletedAt.IsZero() {
		return e.NewHTTPErrorf(http.StatusBadRequest, "File is not deleted.")
	}

	parentx, err := ctx.TenantCtx().TTx.File.Query().
		Where(
			file.ID(filex.ParentID),
			file.SpaceID(ctx.SpaceCtx().Space.ID),
		).
		Only(ctx)
	if err != nil && !enttenant.IsNotFound(err) {
		log.Println(err)
		return err
	}
	parentExists := err == nil

	update := filex.Update().
		ClearDeletedAt().
		ClearDeletedBy()

	if !parentExists {
		update = update.
			SetIsInInbox(true).
			SetParentID(ctx.SpaceCtx().SpaceRootDir().ID)
	}

	filex = update.SaveX(ctx)

	tenantID, spaceID, fileID := ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, data.FileID
	var snackbar *widget.Snackbar
	action := &widget.Link{
		Href:  route.Inbox(tenantID, spaceID, fileID),
		Child: widget.T("Open file"),
	}
	switch {
	case !parentExists:
		snackbar = widget.NewSnackbarf("The original parent folder is missing. Restored to Inbox.")
	case filex.IsInInbox:
		snackbar = widget.NewSnackbarf("«%s» restored to the Inbox.", filex.Name)
	case parentx.IsRootDir:
		snackbar = widget.NewSnackbarf("«%s» restored.", filex.Name)
		action.Href = route.BrowseFile(tenantID, spaceID, parentx.PublicID.String(), fileID)
	default:
		snackbar = widget.NewSnackbarf("«%s» restored to «%s».", filex.Name, parentx.Name)
		action.Href = route.BrowseFile(tenantID, spaceID, parentx.PublicID.String(), fileID)
	}
	rw.AddRenderables(snackbar.WithAction(action))

	rw.Header().Set("HX-Trigger", event.FileRestored.String())
	return nil
}
