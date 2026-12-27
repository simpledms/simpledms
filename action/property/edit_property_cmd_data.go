package property

type EditPropertyCmdData struct {
	PropertyID int64  `validate:"required" form_attr_type:"hidden"`
	Name       string `validate:"required"`
	// don't allow to change type because that would mess with (corrupt)
	// values if already assigned to files
	Unit string `form_supporting_text:"For numbers and amounts, for example km or CHF"`
}
