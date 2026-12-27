package inbox

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
)

type FileContextMenuWidget struct {
	actions *Actions
}

func NewFileContextMenuWidget(actions *Actions) *FileContextMenuWidget {
	return &FileContextMenuWidget{
		actions: actions,
	}
}

func (qq *FileContextMenuWidget) Widget(ctx ctxx.Context, filex *enttenant.File) *widget.Menu {
	// filem := filemodel.NewFile(filex)
	var menuItems []*widget.MenuItem

	menuItems = append(menuItems,
		&widget.MenuItem{
			LeadingIcon: "edit",
			Label:       widget.T("Rename"),
			HTMXAttrs: qq.actions.Browse.RenameFileCmd.ModalLinkAttrs(
				qq.actions.Browse.RenameFileCmd.Data(filex.PublicID.String(), filex.Name),
				"",
				// "#"+qq.actions.ListDir.WrapperID(),
			),
		},
	)

	menuItems = append(menuItems,
		&widget.MenuItem{
			LeadingIcon: "forward_to_inbox",
			Label:       widget.T("Move to another Inbox"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:        qq.actions.TransferFileDialog.Endpoint(),
				HxVals:        util.JSON(qq.actions.TransferFileDialog.Data(filex.PublicID.String())),
				LoadInPopover: true,
			},
		},
		&widget.MenuItem{
			LeadingIcon: "download",
			Label:       widget.T("Download"),
			DownloadLinkURL: route.Download(
				ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, filex.PublicID.String(),
			),
			DownloadLinkFilename: filex.Name,
		},
		&widget.MenuItem{
			IsDivider: true,
		},
		&widget.MenuItem{
			LeadingIcon: "delete",
			Label:       widget.T("Delete"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost: qq.actions.Browse.DeleteFileCmd.Endpoint(),
				HxSwap: "none",
				HxVals: util.JSON(qq.actions.Browse.DeleteFileCmd.Data(filex.PublicID.String())),
				// HxTarget:  "#" + qq.actions.ListDir.WrapperID(),
				HxConfirm: widget.Tf(
					"Delete «%s»? You can restore it from the Trash.", filex.Name,
				).String(ctx),
			},
		},
	)

	/* TODO support for inbox must be implemented in ArchiveCmd
	if filem.IsZIPArchive(ctx) {
		menuItems = append(menuItems, &wx.MenuItem{
			LeadingIcon: "unarchive",
			Label:        wx.T("Unzip archive"),
			HTMXAttrs: qq.actions.UnzipArchiveCmd.ModalLinkAttrs(
				qq.actions.UnzipArchiveCmd.Data(filem.Data.PublicID.String(), false),
				"",
			),
		})
	}
	*/

	return &widget.Menu{
		Items: menuItems,
	}
}
