package admin

import (
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	ChangePassphraseCmd              *ChangePassphraseCmd
	RemovePassphraseCmd              *RemovePassphraseCmd
	SetGlobalUploadLimitForm         *SetGlobalUploadLimitForm
	SetGlobalUploadLimitCmd          *SetGlobalUploadLimitCmd
	SetTenantUploadLimitOverrideForm *SetTenantUploadLimitOverrideForm
	SetTenantUploadLimitOverrideCmd  *SetTenantUploadLimitOverrideCmd
}

func NewActions(infra *common.Infra) *Actions {
	actions := new(Actions)

	*actions = Actions{
		ChangePassphraseCmd:              NewChangePassphraseCmd(infra, actions),
		RemovePassphraseCmd:              NewRemovePassphraseCmd(infra, actions),
		SetGlobalUploadLimitForm:         NewSetGlobalUploadLimitForm(infra, actions),
		SetGlobalUploadLimitCmd:          NewSetGlobalUploadLimitCmd(infra, actions),
		SetTenantUploadLimitOverrideForm: NewSetTenantUploadLimitOverrideForm(infra, actions),
		SetTenantUploadLimitOverrideCmd:  NewSetTenantUploadLimitOverrideCmd(infra, actions),
	}

	return actions
}

func (qq *Actions) Route(path string) string {
	return route.AdminActionsRoute() + path
}
