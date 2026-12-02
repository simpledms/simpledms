package scheduler

import (
	"context"
	"log"
	"regexp"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"filippo.io/age"
	"github.com/marcobeierer/go-tika"

	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	"github.com/simpledms/simpledms/db/enttenant/predicate"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/storedfile"
	"github.com/simpledms/simpledms/db/sqlx"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/util/ocrutil"
)

func (qq *Scheduler) applyOCR() {
	if qq.tikaClientNilable == nil {
		log.Println("tika client not initialized")
		return
	}

	// TODO is this to short? how expensive is this in larger instances?
	qq.runPeriodically(5*time.Second, qq.applyOCRx)
}

func (qq *Scheduler) applyOCRx(ctx context.Context) {
	dateThreshold := time.Now().Add(-12 * time.Hour)

	// TODO transaction? if so, make sure OCRRetryCount gets increased
	// TODO ensure that only files at final destination get processed;
	//		are inbox files at final destination?
	// Runs every few seconds for each tenant, mostly finding nothing. The pending condition
	// is written verbatim so the partial index stays usable, and EXISTS lets SQLite start
	// from the files instead of reading all file versions; generated predicates prevented
	// both.
	pending := []predicate.File{
		func(selector *entsql.Selector) {
			selector.Where(entsql.ExprP(schema.FileOCRPendingCondition))
		},
		file.OcrLastTriedAtLT(dateThreshold), // TODO is this correct? what is value?
		// has to be rechecked later because current version has to be
		// at final destination. This query checks only for any version
		hasVersionAtFinalDestination,
	}
	qq.processOCRPendingFiles(ctx, pending, qq.applyOCRPendingFile)
}

// processOCRPendingFiles passes one batch of each tenant's files that match pending to
// processFile, in ID order, until processFile returns false. The tenant is only loaded if
// files are pending. Shared by applyOCRx and applyOCRMarkdownx.
func (qq *Scheduler) processOCRPendingFiles(
	ctx context.Context,
	pending []predicate.File,
	processFile func(
		ctx context.Context,
		tenantDB *sqlx.TenantDB,
		tenantIdentity *age.X25519Identity,
		fileToProcess *enttenant.File,
	) bool,
) {
	// iterate over all due tenantDBs (or create one scheduler per tenant?)
	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		filesToProcess, err := tenantDB.ReadOnlyConn.File.
			Query().
			Where(pending...).
			Order(file.ByID(entsql.OrderAsc())).
			Limit(defaultSchedulerBatchSize).
			All(ctx)
		if err != nil {
			log.Println(err)
			return true
		}

		if len(filesToProcess) == 0 {
			return true
		}
		tenantx, found := qq.tenantByID(ctx, tenantID)
		if !found {
			return true
		}
		tenantIdentity := tenantx.X25519IdentityEncrypted.Identity()

		for _, fileToProcess := range filesToProcess {
			if !processFile(ctx, tenantDB, tenantIdentity, fileToProcess) {
				return true
			}
		}
		return true
	})
}

// The result indicates whether processing can continue with the next pending file.
func (qq *Scheduler) applyOCRPendingFile(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	tenantIdentity *age.X25519Identity,
	fileToProcess *enttenant.File,
) bool {
	currentVersion, err := filemodel.NewFile(fileToProcess).CurrentVersion(ctx)
	if err != nil {
		log.Println(err)
		return true
	}
	content, fileNotReady, fileTooLarge, err := qq.applyOCROneFile(ctx, tenantIdentity, currentVersion)
	if err != nil {
		log.Println(err)
		err = tenantDB.ReadWriteConn.File.UpdateOneID(fileToProcess.ID).
			SetOcrRetryCount(fileToProcess.OcrRetryCount + 1).
			SetOcrLastTriedAt(time.Now()).
			Exec(ctx)
		if err != nil {
			log.Println(err)
			// TODO continue or not
		}
		return false
	}
	if fileNotReady {
		return true
	}
	if fileTooLarge {
		// TODO find a more expressive solution to store in database
		//		that file is to large
		err = tenantDB.ReadWriteConn.File.UpdateOneID(fileToProcess.ID).
			SetOcrContent("").
			SetOcrRetryCount(3).
			SetOcrLastTriedAt(time.Now()).
			Exec(ctx)
		if err != nil {
			log.Println(err)
		}
		return true
	}

	// FIXME start transaction?
	err = tenantDB.ReadWriteConn.File.UpdateOneID(fileToProcess.ID).
		SetOcrRetryCount(0).
		SetOcrLastTriedAt(time.Time{}).
		SetOcrSuccessAt(time.Now()).
		SetOcrContent(content).
		SetIsOcrContentFromMarkdown(false).
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
	return true
}

// bool return values indicate if file is not ready, for example not moved to final destination
// second bool value indicates if OCR was not applied because file is too large
func (qq *Scheduler) applyOCROneFile(
	ctx context.Context,
	tenantIdentity *age.X25519Identity,
	currentVersion *storedfilemodel.StoredFile,
) (string, bool, bool, error) {
	// TODO use language of user?
	tikaHeader := tika.NewHeader().AcceptText().SetOCRLanguage("eng+deu+fra+ita+spa")

	if ocrutil.IsFileTooLarge(currentVersion.Data.Size) {
		return "", false, true, nil
	}

	if !currentVersion.IsMovedToFinalDestination() {
		return "", true, false, nil
	}

	openedFile, err := qq.infra.FileSystem().UnsafeOpenFile(ctx, tenantIdentity, currentVersion)
	if err != nil {
		log.Println(err)
		return "", false, false, err
	}
	defer func() {
		err := openedFile.Close()
		if err != nil {
			log.Println(err)
		}
	}()

	parsedContent, err := qq.tikaClientNilable.Parse(context.Background(), openedFile, tikaHeader)
	if err != nil {
		log.Println(err)
		return "", false, false, err
	}

	return removeAllWhitespace(parsedContent), false, false, nil
}

var regexpEndsAlphanumeric = regexp.MustCompile("[a-zA-Z0-9]$")

func removeAllWhitespace(text string) string {
	parsedContentSlice := strings.Split(text, "\n")
	var contentSlice []string

	// remove all whitespace
	for _, paragraph := range parsedContentSlice {
		trimmed := strings.TrimSpace(paragraph)

		if trimmed == "" {
			continue
		}

		// add dot if last char is alphanumeric
		// TODO not a perfect solution, sometimes to many dots are added,
		// 		for example if paragraph was not detected correctly by OCR
		if regexpEndsAlphanumeric.MatchString(trimmed) {
			trimmed += "."
		}

		contentSlice = append(contentSlice, trimmed)
	}

	return strings.Join(contentSlice, " ")
}

// hasVersionAtFinalDestination is file.HasVersionsWith(
// storedfile.CopiedToFinalDestinationAtNotNil()) as a correlated EXISTS, see applyOCRx.
func hasVersionAtFinalDestination(selector *entsql.Selector) {
	versions := entsql.Table(fileversion.Table)
	storedFiles := entsql.Table(storedfile.Table)
	selector.Where(entsql.Exists(
		entsql.Select(versions.C(fileversion.FieldFileID)).
			From(versions).
			Join(storedFiles).
			On(versions.C(fileversion.FieldStoredFileID), storedFiles.C(storedfile.FieldID)).
			Where(entsql.And(
				entsql.ColumnsEQ(versions.C(fileversion.FieldFileID), selector.C(file.FieldID)),
				entsql.NotNull(storedFiles.C(storedfile.FieldCopiedToFinalDestinationAt)),
			)),
	))
}
