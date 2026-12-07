package architecture

// StateException tolerates one mutable package-level variable.
type StateException struct {
	// Variable is the package path relative to the module, a dot, and the variable name,
	// for example "encryptor.NilableX25519MainIdentity".
	Variable string
	// Reason says why the variable is tolerated.
	Reason string
}
