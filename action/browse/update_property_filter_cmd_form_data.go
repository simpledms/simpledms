package browse

type UpdatePropertyFilterCmdFormData struct {
	UpdatePropertyFilterCmdData
	Operator   string
	Value      string // TODO typed? is string in URL...
	ValueStart string
	ValueEnd   string
}
