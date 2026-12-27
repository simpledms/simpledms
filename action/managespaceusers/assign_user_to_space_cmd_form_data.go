package managespaceusers

import (
	"github.com/simpledms/simpledms/model/main/common/spacerole"
)

type AssignUserToSpaceCmdFormData struct {
	AssignUserToSpaceCmdData `structs:",flatten"`
	Role                     spacerole.SpaceRole `validate:"required"`
	UserID                   string              `validate:"required" form_required_message:"Please select a user." structs:"-"`
	// SpaceID string              `validate:"required"` in ctx
}
