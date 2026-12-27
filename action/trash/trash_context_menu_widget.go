package trash

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/ui/util"
)

type TrashContextMenuWidget struct {
	actions *Actions
}

func NewTrashContextMenuWidget(actions *Actions) *TrashContextMenuWidget {
	return &TrashContextMenuWidget{
		actions: actions,
	}
}

func (qq *TrashContextMenuWidget) Widget(ctx ctxx.Context, filex *enttenant.File) *widget.Menu {
	var items []*widget.MenuItem

	items = append(items, &widget.MenuItem{
		LeadingIcon: "restore_from_trash",
		Label:       widget.T("Restore"),
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.actions.RestoreFileCmd.Endpoint(),
			HxSwap: "none",
			HxVals: util.JSON(qq.actions.RestoreFileCmd.DataWithOptions(filex.PublicID.String())),
		},
	})

	if trashmodel.IsPermanentDeletionAllowed(ctx.TenantCtx().Tenant) {
		items = append(items, &widget.MenuItem{
			LeadingIcon: "delete_forever",
			Label:       widget.T("Delete permanently"),
			HTMXAttrs:   qq.actions.DeletePermanentlyCmd.HTMXAttrs(ctx, filex),
		})
	}

	return &widget.Menu{
		Items: items,
	}
}
