package managetenantusers

import (
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	ManageUsersOfTenantPage *ManageUsersOfTenantPage
	UserListPartial         *UserListPartial
	CreateUserCmd           *CreateUserCmd
	EditUserCmd             *EditUserCmd
	DeleteUserCmd           *DeleteUserCmd
	ResetSSOLinkCmd         *ResetSSOLinkCmd
}

func NewActions(infra *common.Infra) *Actions {
	connectionService := sso.NewConnectionService()
	actions := new(Actions)

	*actions = Actions{
		ManageUsersOfTenantPage: NewManageUsersOfTenantPage(infra, actions),
		UserListPartial:         NewUserListPartial(infra, actions, connectionService),
		CreateUserCmd:           NewCreateUserCmd(infra, actions, connectionService),
		EditUserCmd:             NewEditUserCmd(infra, actions),
		DeleteUserCmd:           NewDeleteUserCmd(infra, actions),
		ResetSSOLinkCmd:         NewResetSSOLinkCmd(infra, actions, connectionService),
	}

	return actions
}

func (qq *Actions) Route(path string) string {
	return route.ManageUsersOfTenantActionsRoute() + path
}
