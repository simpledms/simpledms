package util

import (
	"time"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/util/ocrutil"
	"github.com/simpledms/simpledms/util/timex"
)

// OCRStatus says when the text of a file was extracted, or why there is no text yet.
func OCRStatus(
	ctx ctxx.Context,
	isConfigured bool,
	nilableSucceededAt *time.Time,
	attemptCount int,
	fileSize int64,
) *widget.Text {
	isDone := nilableSucceededAt != nil && !nilableSucceededAt.IsZero()
	switch ocrutil.NewStatus(isConfigured, isDone, attemptCount, fileSize) {
	case ocrutil.StatusDone:
		return widget.Tu(
			timex.NewDateTime(*nilableSucceededAt).String(ctx.MainCtx().LanguageBCP47),
		)
	case ocrutil.StatusNotSetUp:
		return widget.T("Not set up")
	case ocrutil.StatusTooLarge:
		return widget.Tf("Not possible, the file is larger than %d MiB", ocrutil.MaxFileSizeMiB())
	case ocrutil.StatusFailed:
		return widget.T("Failed")
	default:
		return widget.T("Pending")
	}
}
