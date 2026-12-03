package spaces

import (
	"strings"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	SpaceCardsPartial       *SpaceCardsPartial
	SpaceContextMenuPartial *SpaceContextMenuPartial

	CreateSpaceCmd    *CreateSpaceCmd
	CreateSpaceDialog *CreateSpaceDialog
	EditSpaceCmd      *EditSpaceCmd
	DeleteSpaceCmd    *DeleteSpaceCmd
}

func NewActions(infra *common.Infra) *Actions {
	actions := new(Actions)

	*actions = Actions{
		SpaceCardsPartial:       NewSpaceCardsPartial(infra, actions),
		SpaceContextMenuPartial: NewSpaceContextMenuPartial(infra, actions),

		CreateSpaceCmd:    NewCreateSpaceCmd(infra, actions),
		CreateSpaceDialog: NewCreateSpaceDialog(infra, actions),
		EditSpaceCmd:      NewRenameSpace(infra, actions),
		DeleteSpaceCmd:    NewDeleteSpaceCmd(infra, actions),
	}
	return actions
}

func (qq *Actions) Route(path string) string {
	return route.SpacesActionsRoute() + path
}

// tenantRoute puts the organization into the path, so the action also works from pages
// outside an organization, such as the dashboard.
func (qq *Actions) tenantRoute(path string) string {
	return "/org/{tenant_id}" + qq.Route(path)
}

// tenantEndpoint resolves the organization in an endpoint registered with tenantRoute.
func tenantEndpoint(endpoint string, tenantID string) string {
	return strings.Replace(endpoint, "{tenant_id}", tenantID, 1)
}
