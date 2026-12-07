package architecture

// Violation is one place where the code breaks an architecture rule.
type Violation struct {
	Rule string
	// Position is a package, or a file with its line.
	Position string
	Message  string
}

func NewViolation(rule string, position string, message string) Violation {
	return Violation{
		Rule:     rule,
		Position: position,
		Message:  message,
	}
}

func (qq Violation) String() string {
	return qq.Rule + ": " + qq.Position + ": " + qq.Message
}
