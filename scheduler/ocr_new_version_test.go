package scheduler

import (
	"testing"
	"time"

	"github.com/simpledms/simpledms/model/main/common/storagetype"
)

// A user can upload a new version while the text of the previous one is being recognized, which can
// take minutes. The new version then waits for its own recognition.
func TestRecognizedTextOfReplacedVersionIsDropped(t *testing.T) {
	ctx, tenantDB := newOCRMarkdownTestDB(t)
	filex := createOCRMarkdownTestFile(t, ctx, tenantDB, 1, 128, nil)
	const readVersion = 1
	now := time.Now()
	replacement := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("replacement.txt").SetSize(128).SetSizeInStorage(128).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").SetStorageFilename("replacement.txt").
		SetTemporaryStoragePath("tenant/tmp").SetTemporaryStorageFilename("replacement.txt").
		SetUploadSucceededAt(now).SetCopiedToFinalDestinationAt(now).
		SaveX(ctx)
	tenantDB.ReadWriteConn.FileVersion.Create().
		SetFileID(filex.ID).SetStoredFileID(replacement.ID).SetVersionNumber(readVersion + 1).
		SaveX(ctx)

	qq := &Scheduler{}
	if !qq.saveOCRResult(ctx, tenantDB, filex, readVersion, "text of the old version") {
		t.Error("the text recognition stopped")
	}
	if !qq.saveOCRMarkdownResult(ctx, tenantDB, filex, readVersion, testOCRMarkdown, nil) {
		t.Error("the Markdown recognition stopped")
	}

	filex = tenantDB.ReadOnlyConn.File.GetX(ctx, filex.ID)
	if filex.OcrContent != "" || filex.OcrSuccessAt != nil {
		t.Errorf("search text of the old version was stored: %q", filex.OcrContent)
	}
	if filex.OcrMarkdown != "" || filex.OcrMarkdownSuccessAt != nil {
		t.Errorf("Markdown of the old version was stored: %q", filex.OcrMarkdown)
	}
}
