package browse

// OCRContentDialogData identifies the file whose OCR content is shown. IsMarkdown selects the
// Xberg markdown instead of the search content.
type OCRContentDialogData struct {
	FileID     string
	IsMarkdown bool
}
