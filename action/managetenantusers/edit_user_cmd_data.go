package managetenantusers

import (
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

type EditUserCmdData struct {
	UserID string                `validate:"required" form_attr_type:"hidden"`
	Role   tenantrole.TenantRole `validate:"required"`
	// Users created by SSO can lack one of the names.
	FirstName string `validate:"max=50"`
	LastName  string `validate:"max=50"`
}
