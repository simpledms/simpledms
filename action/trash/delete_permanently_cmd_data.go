package trash

type DeletePermanentlyCmdData struct {
	FileID string `validate:"required" form_attr_type:"hidden"`
}
