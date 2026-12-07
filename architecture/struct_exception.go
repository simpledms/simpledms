package architecture

// StructException tolerates one struct outside a file of its own.
type StructException struct {
	// Struct is the package path relative to the module, a dot, and the struct name, for
	// example "util/uploadx.MultipartFile".
	Struct string
	// Reason says why the struct is tolerated.
	Reason string
}
