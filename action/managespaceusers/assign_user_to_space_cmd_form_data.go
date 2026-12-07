package managespaceusers

import (
	"github.com/simpledms/simpledms/model/main/common/spacerole"
)

type AssignUserToSpaceCmdFormData struct {
	AssignUserToSpaceCmdData `structs:",flatten"`
	Role                     spacerole.SpaceRole `validate:"required"`
	UserID                   string              `validate:"required" structs:"-"`
	// SpaceID string              `validate:"required"` in ctx
}
