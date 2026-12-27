package util

import (
	"context"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/util/ocrutil"
)

func TestOCRStatusExplainsMissingText(t *testing.T) {
	ctx := ctxx.NewVisitorContext(
		context.Background(), nil, i18n.NewI18n(), "en", "UTC", false, false, false,
	)
	tooLarge := ocrutil.MaxFileSizeBytes() + 1

	for name, test := range map[string]struct {
		isConfigured bool
		succeededAt  *time.Time
		attemptCount int
		fileSize     int64
		want         string
	}{
		"not set up":       {isConfigured: false, want: "Not set up"},
		"waiting":          {isConfigured: true, want: "Pending"},
		"waiting to retry": {isConfigured: true, attemptCount: 2, want: "Pending"},
		"given up":         {isConfigured: true, attemptCount: 3, want: "Failed"},
		"too large": {
			isConfigured: true, attemptCount: 3, fileSize: tooLarge,
			want: "Not possible, the file is larger than 25 MiB",
		},
	} {
		got := OCRStatus(
			ctx, test.isConfigured, test.succeededAt, test.attemptCount, test.fileSize,
		).String(ctx)
		if got != test.want {
			t.Errorf("%s: status = %q, want %q", name, got, test.want)
		}
	}
}
