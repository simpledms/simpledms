package auth

import (
	"github.com/simpledms/simpledms/model/main/common/language"
)

type EditAccountCmdData struct {
	// TODO change email flow (needs confirmation)
	AccountID string `validate:"required" form_attr_type:"hidden"`
	// don't allow name for the moment because it would also require changing all users...
	// FirstName             string            `validate:"required"`
	// LastName              string            `validate:"required"`
	Language              language.Language `validate:"required"`
	SubscribeToNewsletter bool
}
