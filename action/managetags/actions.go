package managetags

import (
	"github.com/simpledms/simpledms/action/tagging"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type Actions struct {
	Tagging *tagging.Actions

	ManageTagsPage    *ManageTagsPage
	ToggleTagGroupCmd *ToggleTagGroupCmd
	TagListPartial    *TagListPartial
	// TagDetails     *TagDetails
}

func NewActions(infra *common.Infra, taggingActions *tagging.Actions) *Actions {
	actions := new(Actions)

	*actions = Actions{
		Tagging: taggingActions,

		ManageTagsPage:    NewManageTagsPage(infra, actions),
		ToggleTagGroupCmd: NewToggleTagGroupCmd(infra, actions),
		TagListPartial:    NewTagListPartial(infra, actions),
		// TagDetails:     NewTagDetails(infra, actions),
	}
	return actions
}

func (qq *Actions) Route(path string) string {
	return route.ManageTagsActionsRoute() + path
}
