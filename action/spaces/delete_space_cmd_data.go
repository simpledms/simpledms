package spaces

type DeleteSpaceCmdData struct {
	SpaceID string `validate:"required" form_attr_type:"hidden"`
}
