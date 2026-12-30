package browse

// necessary to make request with hx-include="this" working; if just one struct is used, hx-vals
// contains all empty values and TextValue gets overwritten by empty value from hx-vals
type SetFilePropertyCmdFormData struct {
	SetFilePropertyCmdData `structs:",flatten"`
	filePropertyValues     `structs:",flatten"`
}
