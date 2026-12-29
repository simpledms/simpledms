package managetenantusers

import (
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

type EditUserCmdData struct {
	UserID    string                `validate:"required" form_attr_type:"hidden"`
	Role      tenantrole.TenantRole `validate:"required"`
	FirstName string                `validate:"required,max=50"`
	LastName  string                `validate:"required,max=50"`
}
