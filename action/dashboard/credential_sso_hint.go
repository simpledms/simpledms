package dashboard

import (
	"log"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/sso"
)

// credentialListWithSSOHint tells users above their credentials when these stop working.
func credentialListWithSSOHint(ctx ctxx.Context, items []*widget.ListItem) widget.IWidget {
	list := &widget.List{Children: items}
	mainCtx := ctx.MainCtx()
	requirement, err := sso.NewConnectionService().Requirement(ctx, mainCtx.MainTx, mainCtx.Account.ID)
	if err != nil {
		log.Println(err)
	}
	if !requirement.IsSSORequired || requirement.IsOwner {
		return list
	}
	return []widget.IWidget{
		&widget.Column{
			MarginY:          widget.Margin3,
			NoOverflowHidden: true,
			AutoHeight:       true,
			Children: widget.Tf(
				"Your credentials stop working if you do not sign in with SSO for %d days. They work again after your next sign-in.",
				sso.CredentialConfirmationDays,
			).SetWrap(),
		},
		list,
	}
}
