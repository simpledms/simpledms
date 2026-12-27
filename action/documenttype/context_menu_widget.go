package documenttype

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/ui/util"
)

// TODO name?
type ContextMenuWidget struct {
	actions *Actions
}

func NewContextMenuWidget(actions *Actions) *ContextMenuWidget {
	return &ContextMenuWidget{
		actions: actions,
	}
}

func (qq *ContextMenuWidget) Widget(ctx ctxx.Context, documentType *enttenant.DocumentType) *widget.Menu {
	renameItem := &widget.MenuItem{
		LeadingIcon: "edit",
		Label:       widget.T("Rename"),
		HTMXAttrs: qq.actions.RenameCmd.ModalLinkAttrs(
			qq.actions.RenameCmd.Data(documentType.ID, documentType.Name),
			"",
			// "#"+qq.actions.ListDir.WrapperID(),
		),
	}

	deleteConfirm := widget.Tf("Delete the document type «%s»?", documentType.Name)
	fileCount := ctx.SpaceCtx().TTx.File.Query().
		Where(file.DocumentTypeID(documentType.ID)).
		CountX(ctx)
	if fileCount > 0 {
		deleteConfirm = widget.Tf(
			"Delete the document type «%s»? It will be removed from all files that use it (%d). "+
				"Their tags and field values stay.",
			documentType.Name, fileCount,
		)
	}
	deleteItem := &widget.MenuItem{
		LeadingIcon: "delete",
		Label:       widget.T("Delete"),
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.actions.DeleteCmd.Endpoint(),
			HxVals:    util.JSON(qq.actions.DeleteCmd.Data(documentType.ID)),
			HxConfirm: deleteConfirm.String(ctx),
			HxSwap:    "none",
			// HxTarget:  "#" + qq.actions.ListDir.WrapperID(),
		},
	}

	return &widget.Menu{
		Items: []*widget.MenuItem{
			renameItem,
			{
				IsDivider: true,
			},
			deleteItem,
		},
	}
}
