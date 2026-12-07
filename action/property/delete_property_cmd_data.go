package property

type DeletePropertyCmdData struct {
	PropertyID int64 `validate:"required"`
}
