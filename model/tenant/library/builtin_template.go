package library

type BuiltinTemplate struct {
	Key        string
	Name       string
	Icon       string
	Fields     []BuiltinField
	Tags       []BuiltinTag
	Attributes []BuiltinAttribute
}
