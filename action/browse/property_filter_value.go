package browse

type PropertyFilterValue struct {
	PropertyID int64  `url:"id,omitempty"`
	Operator   string `url:"operator,omitempty"`
	Value      string `url:"value,omitempty"` // TODO typed?
}
