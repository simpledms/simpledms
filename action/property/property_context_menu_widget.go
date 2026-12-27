package property

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/ui/util"
)

type PropertyContextMenuWidget struct {
	actions *Actions
}

func NewPropertyContextMenuWidget(actions *Actions) *PropertyContextMenuWidget {
	return &PropertyContextMenuWidget{
		actions: actions,
	}
}

func (qq *PropertyContextMenuWidget) Widget(ctx ctxx.Context, propertyx *enttenant.Property) *widget.Menu {
	renameItem := &widget.MenuItem{
		LeadingIcon: "edit",
		Label:       widget.T("Edit"),
		HTMXAttrs: qq.actions.EditPropertyCmd.ModalLinkAttrs(
			qq.actions.EditPropertyCmd.Data(
				propertyx.ID,
				propertyx.Name,
				propertyx.Unit,
			),
			"",
		),
	}

	deleteConfirm := widget.Tf("Delete the field «%s»?", propertyx.Name)
	fileCount := ctx.SpaceCtx().TTx.FilePropertyAssignment.Query().
		Where(filepropertyassignment.PropertyID(propertyx.ID)).
		CountX(ctx)
	if fileCount > 0 {
		deleteConfirm = widget.Tf(
			"Delete the field «%s»? Its value will be removed from all files that use it (%d). "+
				"This cannot be undone.",
			propertyx.Name, fileCount,
		)
	}
	deleteItem := &widget.MenuItem{
		LeadingIcon: "delete",
		Label:       widget.T("Delete"),
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.actions.DeletePropertyCmd.Endpoint(),
			HxSwap:    "none",
			HxVals:    util.JSON(qq.actions.DeletePropertyCmd.Data(propertyx.ID)),
			HxConfirm: deleteConfirm.String(ctx),
		},
	}

	menuItems := []*widget.MenuItem{
		renameItem,
		{
			IsDivider: true,
		},
		deleteItem,
	}

	return &widget.Menu{
		Items: menuItems,
	}

}
