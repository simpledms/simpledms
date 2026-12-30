package dashboard

import (
	"github.com/simpledms/simpledms/core/ui/widget"
)

type PasskeyContextMenuWidget struct {
	actions *Actions
}

func NewPasskeyContextMenuWidget(actions *Actions) *PasskeyContextMenuWidget {
	return &PasskeyContextMenuWidget{
		actions: actions,
	}
}

func (qq *PasskeyContextMenuWidget) Widget(
	passkeyID, passkeyName string, isLastPasskey bool,
) *widget.Menu {
	return &widget.Menu{
		Items: []*widget.MenuItem{
			{
				LeadingIcon: "edit",
				Label:       widget.T("Rename"),
				HTMXAttrs: qq.actions.AuthActions.RenamePasskeyCmd.ModalLinkAttrs(
					qq.actions.AuthActions.RenamePasskeyCmd.Data(passkeyID, passkeyName),
					"",
				),
			},
			{
				IsDivider: true,
			},
			{
				LeadingIcon: "delete",
				Label:       widget.T("Delete"),
				HTMXAttrs: qq.actions.AuthActions.DeletePasskeyCmd.ModalLinkAttrs(
					qq.actions.AuthActions.DeletePasskeyCmd.Data(passkeyID, passkeyName, isLastPasskey),
					"",
				),
			},
		},
	}
}
