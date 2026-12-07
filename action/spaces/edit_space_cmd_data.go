package spaces

type EditSpaceCmdData struct {
	SpaceID               string `validate:"required" form_attr_type:"hidden"`
	Name                  string `validate:"required"`
	Description           string
	AcceptsInboxTransfers bool
}
