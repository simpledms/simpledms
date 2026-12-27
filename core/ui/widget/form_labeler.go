package widget

// formLabeler is implemented by enums whose names do not work as labels.
type formLabeler interface {
	FormLabel() string
}
