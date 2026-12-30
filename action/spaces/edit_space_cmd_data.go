package spaces

type EditSpaceCmdData struct {
	SpaceID               string `validate:"required" form_attr_type:"hidden"`
	Name                  string `validate:"required" form_attrs:"autofocus"`
	Description           string
	AcceptsInboxTransfers bool `form_supporting_text:"All users of the organization can send files from their Inboxes to this Space, even if they are not assigned to it."`
}
