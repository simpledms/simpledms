package documenttype

type AddPropertyAttributeCmdFormData struct {
	AddPropertyAttributeCmdData `structs:",flatten"`
	// TODO name?
	PropertyID   int64 `validate:"required" form_required_message:"Please select a field." structs:"-"` // used in a string below
	IsNameGiving bool
}
