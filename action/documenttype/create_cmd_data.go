package documenttype

type CreateCmdData struct {
	Name string `validate:"required"`
}
