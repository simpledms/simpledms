package architecture

// ImportException tolerates one import that an ImportRule forbids.
type ImportException struct {
	// Importer and Imported are package patterns.
	Importer string
	Imported string
	// Reason says why the import is tolerated.
	Reason string
}
