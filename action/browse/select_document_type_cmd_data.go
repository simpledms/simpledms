package browse

type SelectDocumentTypeCmdData struct {
	FileID         string
	DocumentTypeID int64 // 0 deselects
}
