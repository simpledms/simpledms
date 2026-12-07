package documenttype

type AddPropertyAttributeCmdFormData struct {
	AddPropertyAttributeCmdData `structs:",flatten"`
	// TODO name?
	PropertyID   int64 `validate:"required" structs:"-"` // used in a string below
	IsNameGiving bool
}
