package scheduler

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"slices"
	"sync"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/privacy"
	"filippo.io/age"
	"github.com/marcobeierer/go-tika"
	"github.com/minio/minio-go/v7"
	mailer "github.com/wneessen/go-mail"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/mail"
	entmainschema "github.com/simpledms/simpledms/db/entmain/schema"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/systemconfig"
	"github.com/simpledms/simpledms/db/entmain/temporaryfile"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	"github.com/simpledms/simpledms/db/enttenant/predicate"
	previewconversion "github.com/simpledms/simpledms/db/enttenant/previewconversion"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/storedfile"
	enttenantwebdavresource "github.com/simpledms/simpledms/db/enttenant/webdavresource"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/internal/gotenberg"
	"github.com/simpledms/simpledms/internal/xberg"
	appmodel "github.com/simpledms/simpledms/model/main/app"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	mailermodel "github.com/simpledms/simpledms/model/main/mailer"
	temporaryfilemodel "github.com/simpledms/simpledms/model/main/temporaryfile"
	tenant2 "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	previewmodel "github.com/simpledms/simpledms/model/tenant/previewconversion"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/model/tenant/tenantdatamigration"
	webdavresourcemodel "github.com/simpledms/simpledms/model/tenant/webdavresource"
	"github.com/simpledms/simpledms/pathx"
	"github.com/simpledms/simpledms/util/ocrutil"
	"github.com/simpledms/simpledms/util/recoverx"
)

const defaultSchedulerBatchSize = 100

// TODO rename to Runner?
type Scheduler struct {
	infra                  *common.Infra
	mainDB                 *sqlx.MainDB
	tenantDBs              *tenantdbs.TenantDBs
	s3Client               *minio.Client
	bucketName             string
	tikaClientNilable      *tika.Client
	xbergClientNilable     *xberg.XbergClient
	gotenbergClientNilable *gotenberg.GotenbergClient
	previewDiscoveryCursor map[*sqlx.TenantDB]int64
	objectRemovalCursor    map[int64]int64
	lastOrphanObjectScan   time.Time
	// tenant ID -> stored file ID -> earliest retry of a failed copy to the final destination;
	// kept in memory, so a restart retries all files once
	copyRetryNotBefore map[int64]map[int64]time.Time
	// zero until Run starts leasing idle tenants; see rangeDueTenants
	firstPassesStartedAt  time.Time
	idleTenantLeasesMutex sync.Mutex
	// tenant ID -> end of lease
	idleTenantLeases map[int64]time.Time
	// last leased tenant ID; only used by leaseNextIdleTenants
	idleTenantCursor int64
}

func NewScheduler(
	infra *common.Infra,
	mainDB *sqlx.MainDB,
	tenantDBs *tenantdbs.TenantDBs,
	s3Client *minio.Client,
	bucketName string,
	tikaClient *tika.Client,
	xbergClient *xberg.XbergClient,
	gotenbergClient *gotenberg.GotenbergClient,
) *Scheduler {
	return &Scheduler{
		infra:                  infra,
		mainDB:                 mainDB,
		tenantDBs:              tenantDBs,
		s3Client:               s3Client,
		bucketName:             bucketName,
		tikaClientNilable:      tikaClient,
		xbergClientNilable:     xbergClient,
		gotenbergClientNilable: gotenbergClient,
		previewDiscoveryCursor: make(map[*sqlx.TenantDB]int64),
		objectRemovalCursor:    make(map[int64]int64),
	}
}

func (qq *Scheduler) Run(devMode bool, metaPath string, migrationsTenantFS fs.FS) {
	// IMPORTANT
	// recover must be implement independent of loop, otherwise an error in tenant loop
	// might stop mail loop, maybe in middle of execution

	// TODO use transactions instead of db directly?

	/*
		ctx := context.Background()
		if qq.mainDB.SystemConfig.Query().Where(systemconfig.InitializedAtNotNil()).CountX(ctx) == 0 {
			log.Println("App not initialized yet, scheduler not started")
			return
		}
	*/

	qq.runTenantDataMigrationsOnce(
		privacy.DecisionContext(context.Background(), privacy.Allow),
		tenantdatamigration.NewRunner(),
	)

	qq.firstPassesStartedAt = time.Now()
	go qq.runRecovering("lease idle tenants", time.Minute, qq.leaseIdleTenants)

	go qq.runRecovering("initialize tenants", time.Minute, func() {
		qq.initializeTenants(devMode, metaPath, migrationsTenantFS)
	})
	go qq.runRecovering("send mails", time.Minute, qq.sendMails)
	// runs once per start; retries itself until it succeeds
	go qq.runRecovering("cleanup sessions", cleanupSessionsRetryDelay, qq.cleanupSessions)
	go qq.runRecovering("process files", time.Minute, qq.processFiles)
	go qq.runRecovering("apply OCR", time.Minute, qq.applyOCR)
	if qq.xbergClientNilable != nil {
		go qq.runRecovering("apply OCR markdown", time.Minute, qq.applyOCRMarkdown)
	}
	go qq.runRecovering("backfill content hashes", time.Minute, qq.backfillContentHashes)
	if qq.gotenbergClientNilable != nil {
		go qq.runRecovering("convert previews", time.Minute, qq.convertPreviews)
	}
}

// runRecovering runs a job and restarts it after recoverDelay whenever it panics. Each job
// recovers independently, so a panic in one loop never stops another loop mid-execution.
// It returns when the job returns normally.
//
// TODO what is a good recover delay?
func (qq *Scheduler) runRecovering(name string, recoverDelay time.Duration, job func()) {
	for runUntilPanic(name, job) {
		time.Sleep(recoverDelay)
	}
}

// runPeriodically runs pass with a privacy-allowed context, pauses for interval after each run,
// and never returns.
func (qq *Scheduler) runPeriodically(interval time.Duration, pass func(ctx context.Context)) {
	for {
		ctx := context.Background()
		ctx = privacy.DecisionContext(ctx, privacy.Allow)

		pass(ctx)

		time.Sleep(interval)
	}
}

// tenantByID loads the main-DB row of a tenant whose DB is open. The bool is false if the tenant
// cannot be loaded; the reason is logged.
func (qq *Scheduler) tenantByID(ctx context.Context, tenantID int64) (*entmain.Tenant, bool) {
	// TODO is tx necessary on mainDB?
	tenantx, err := qq.mainDB.ReadOnlyConn.Tenant.Query().Where(tenant.ID(tenantID)).Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			// can happen if tenant was deleted and not removed from tenantDBs yet
			log.Println("tenant not found", tenantID)
			return nil, false
		}
		log.Println(err)
		return nil, false
	}
	return tenantx, true
}

func runUntilPanic(name string, job func()) (hasPanicked bool) {
	defer func() {
		if r := recover(); r != nil {
			recoverx.LogPanic(name, r)
			hasPanicked = true
		}
	}()
	job()
	return false
}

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
			selector.Where(entsql.ExprP(enttenantschema.FileOCRPendingCondition))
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
	currentVersion, versionNumber, err := qq.versionToRecognize(ctx, fileToProcess)
	if err != nil {
		log.Println(err)
		return true
	}
	content, fileNotReady, fileTooLarge, err := qq.applyOCROneFile(ctx, tenantIdentity, currentVersion)
	if err != nil {
		log.Println(err)
		execOCRUpdate(ctx, ocrUpdate(tenantDB, fileToProcess, versionNumber).
			SetOcrRetryCount(fileToProcess.OcrRetryCount+1).
			SetOcrLastTriedAt(time.Now()))
		return false
	}
	if fileNotReady {
		return true
	}
	if fileTooLarge {
		// TODO find a more expressive solution to store in database
		//		that file is to large
		execOCRUpdate(ctx, ocrUpdate(tenantDB, fileToProcess, versionNumber).
			SetOcrContent("").
			SetOcrRetryCount(ocrutil.MaxAttempts).
			SetOcrLastTriedAt(time.Now()))
		return true
	}
	return qq.saveOCRResult(ctx, tenantDB, fileToProcess, versionNumber, content)
}

// The result indicates whether processing can continue with the next pending file.
func (qq *Scheduler) saveOCRResult(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	fileToProcess *enttenant.File,
	versionNumber int,
	content string,
) bool {
	execOCRUpdate(ctx, ocrUpdate(tenantDB, fileToProcess, versionNumber).
		SetOcrRetryCount(0).
		SetOcrLastTriedAt(time.Time{}).
		SetOcrSuccessAt(time.Now()).
		SetOcrContent(content).
		SetIsOcrContentFromMarkdown(false))
	return true
}

// versionToRecognize returns the current version of the file with its number.
func (qq *Scheduler) versionToRecognize(
	ctx context.Context,
	filex *enttenant.File,
) (*storedfilemodel.StoredFile, int, error) {
	version, err := filex.QueryFileVersions().
		Order(fileversion.ByVersionNumber(entsql.OrderDesc())).
		WithStoredFile().
		First(ctx)
	if err != nil {
		return nil, 0, err
	}
	return storedfilemodel.NewStoredFile(version.Edges.StoredFile), version.VersionNumber, nil
}

// ocrUpdate updates the file only while the version whose text was read is the current one. The
// recognition can take minutes, and a version uploaded meanwhile waits for its own.
func ocrUpdate(
	tenantDB *sqlx.TenantDB,
	filex *enttenant.File,
	versionNumber int,
) *enttenant.FileUpdateOne {
	return tenantDB.ReadWriteConn.File.UpdateOneID(filex.ID).
		Where(file.Not(file.HasFileVersionsWith(fileversion.VersionNumberGT(versionNumber))))
}

func execOCRUpdate(ctx context.Context, update *enttenant.FileUpdateOne) {
	if err := update.Exec(ctx); err != nil && !enttenant.IsNotFound(err) {
		log.Println(err)
	}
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

	parsedContent, err := qq.tikaClientNilable.Parse(ctx, openedFile, tikaHeader)
	if err != nil {
		log.Println(err)
		return "", false, false, err
	}

	return removeAllWhitespace(parsedContent), false, false, nil
}

// applyOCRMarkdown stores Xberg markdown, which keeps tables, for LLMs (MCP). It runs
// independently of the Tika OCR in applyOCR, which provides the full-text search content.
func (qq *Scheduler) applyOCRMarkdown() {
	qq.runPeriodically(5*time.Second, qq.applyOCRMarkdownx)
}

func (qq *Scheduler) applyOCRMarkdownx(ctx context.Context) {
	dateThreshold := time.Now().Add(-12 * time.Hour)

	// see applyOCRx for why the pending condition is written verbatim
	pending := []predicate.File{
		func(selector *entsql.Selector) {
			selector.Where(entsql.ExprP(enttenantschema.FileOCRMarkdownPendingCondition))
		},
		file.Or(
			file.OcrMarkdownLastTriedAtIsNil(),
			file.OcrMarkdownLastTriedAtLT(dateThreshold),
		),
		hasVersionAtFinalDestination,
	}
	qq.processOCRPendingFiles(ctx, pending, qq.applyOCRMarkdownPendingFile)
}

// The result indicates whether processing can continue with the next pending file.
func (qq *Scheduler) applyOCRMarkdownPendingFile(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	tenantIdentity *age.X25519Identity,
	fileToProcess *enttenant.File,
) bool {
	currentVersion, versionNumber, err := qq.versionToRecognize(ctx, fileToProcess)
	if err != nil {
		log.Println(err)
		return true
	}
	if ocrutil.IsFileTooLarge(currentVersion.Data.Size) {
		qq.saveOCRMarkdownTooLarge(ctx, tenantDB, fileToProcess, versionNumber)
		return true
	}
	if !currentVersion.IsMovedToFinalDestination() {
		return true
	}

	markdown, err := qq.extractOCRMarkdown(ctx, tenantIdentity, currentVersion)
	return qq.saveOCRMarkdownResult(ctx, tenantDB, fileToProcess, versionNumber, markdown, err)
}

func (qq *Scheduler) extractOCRMarkdown(
	ctx context.Context,
	tenantIdentity *age.X25519Identity,
	currentVersion *storedfilemodel.StoredFile,
) (string, error) {
	openedFile, err := qq.infra.FileSystem().UnsafeOpenFile(ctx, tenantIdentity, currentVersion)
	if err != nil {
		log.Println(err)
		return "", err
	}
	defer func() {
		err := openedFile.Close()
		if err != nil {
			log.Println(err)
		}
	}()

	markdown, err := qq.xbergClientNilable.ExtractMarkdown(
		ctx,
		currentVersion.Data.Filename,
		currentVersion.Data.MimeType,
		openedFile,
	)
	if err != nil {
		log.Println(err)
		return "", err
	}
	return markdown, nil
}

// saveOCRMarkdownResult stores the markdown and, without Tika, also the search content if the
// file has none yet; applyOCR replaces it once Tika is configured. Unsupported formats are stored as empty markdown because retrying cannot
// succeed. The result indicates whether processing can continue with the next pending file.
func (qq *Scheduler) saveOCRMarkdownResult(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	fileToProcess *enttenant.File,
	versionNumber int,
	markdown string,
	extractErr error,
) bool {
	if extractErr != nil && !errors.Is(extractErr, xberg.ErrUnsupportedFormat) {
		execOCRUpdate(ctx, ocrUpdate(tenantDB, fileToProcess, versionNumber).
			SetOcrMarkdownRetryCount(fileToProcess.OcrMarkdownRetryCount+1).
			SetOcrMarkdownLastTriedAt(time.Now()))
		return false
	}

	now := time.Now()
	update := ocrUpdate(tenantDB, fileToProcess, versionNumber).
		SetOcrMarkdown(markdown).
		SetOcrMarkdownSuccessAt(now).
		SetOcrMarkdownRetryCount(0).
		ClearOcrMarkdownLastTriedAt()
	if qq.tikaClientNilable == nil && fileToProcess.OcrSuccessAt == nil {
		update.
			SetOcrContent(removeAllWhitespace(markdown)).
			SetIsOcrContentFromMarkdown(true).
			SetOcrSuccessAt(now).
			SetOcrRetryCount(0).
			SetOcrLastTriedAt(time.Time{})
	}
	execOCRUpdate(ctx, update)
	return true
}

func (qq *Scheduler) saveOCRMarkdownTooLarge(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	fileToProcess *enttenant.File,
	versionNumber int,
) {
	now := time.Now()
	// retry count 3 marks the file as done, like applyOCRPendingFile does
	update := ocrUpdate(tenantDB, fileToProcess, versionNumber).
		SetOcrMarkdown("").
		SetOcrMarkdownRetryCount(ocrutil.MaxAttempts).
		SetOcrMarkdownLastTriedAt(now)
	if qq.tikaClientNilable == nil && fileToProcess.OcrSuccessAt == nil {
		update.
			SetOcrContent("").
			SetOcrRetryCount(ocrutil.MaxAttempts).
			SetOcrLastTriedAt(now)
	}
	execOCRUpdate(ctx, update)
}

// cleanupSessions runs once per start and is retried until it succeeds once.
func (qq *Scheduler) cleanupSessions() {
	ctx := context.Background()
	ctx = privacy.DecisionContext(ctx, privacy.Allow)

	for {
		err := qq.deleteExpiredSessions(ctx)
		if err == nil {
			return
		}
		log.Println(err)
		time.Sleep(cleanupSessionsRetryDelay)
	}
}

func (qq *Scheduler) deleteExpiredSessions(ctx context.Context) error {
	// delete normal session
	_, err := qq.mainDB.ReadWriteConn.Session.Delete().Where(
		// have 5 minutes buffer to not accidentally kill a session or get a conc conflict if
		// a user signs out in the meantime;
		// longer values could be a security risk if the expiration date is not checked
		// when validating the session; the check is implement, so a short value is just
		// another security layer
		session.DeletableAtLT(time.Now().Add(-5 * time.Minute)),
	).Exec(ctx)
	return err
}

func (qq *Scheduler) backfillContentHashes() {
	config := contentHashBackfillConfigFromEnv()
	if !config.Enabled {
		log.Println("content hash backfill disabled")
		return
	}

	qq.runPeriodically(config.Interval, func(ctx context.Context) {
		qq.backfillContentHashesOnce(ctx, config.Backfill)
	})
}

func (qq *Scheduler) backfillContentHashesOnce(
	ctx context.Context,
	config filesystem.ContentHashBackfillConfig,
) {
	service := filesystem.NewContentHashBackfillService(qq.infra.FileSystem())

	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		loadIdentity := func() (*age.X25519Identity, error) {
			tenantx, err := qq.mainDB.ReadOnlyConn.Tenant.Query().Where(tenant.ID(tenantID)).Only(ctx)
			if err != nil {
				log.Println(err)
				return nil, err
			}
			return tenantx.X25519IdentityEncrypted.Identity(), nil
		}

		result, err := service.RunTenant(
			ctx,
			tenantDB.ReadOnlyConn,
			tenantDB.ReadWriteConn,
			loadIdentity,
			config,
		)
		if err != nil {
			log.Println(err)
			return true
		}
		if result.ProcessedFiles > 0 {
			log.Printf(
				"content hash backfill processed %d files and %d bytes for tenant %d",
				result.ProcessedFiles,
				result.ProcessedBytes,
				tenantID,
			)
		}

		return true
	})
}

func (qq *Scheduler) convertPreviews() {
	qq.runPeriodically(previewSchedulerInterval, qq.convertPreviewsOnce)
}

func (qq *Scheduler) convertPreviewsOnce(ctx context.Context) {
	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		loadTenant := sync.OnceValues(func() (*entmain.Tenant, error) {
			tenantx, err := qq.mainDB.ReadOnlyConn.Tenant.Query().Where(tenant.ID(tenantID)).Only(ctx)
			if err != nil {
				log.Println(err)
			}
			return tenantx, err
		})

		qq.discoverPreviewConversions(ctx, tenantDB)
		qq.reconcilePreviewConversions(ctx, tenantDB, loadTenant)
		qq.recoverInvalidReadyPreviewConversions(ctx, tenantDB)
		qq.recoverStalePreviewClaims(ctx, tenantDB)
		qq.cleanupOrphanedPreviewConversions(ctx, tenantDB)
		qq.processDuePreviewConversions(ctx, tenantDB, loadTenant)
		return true
	})
}

func (qq *Scheduler) discoverPreviewConversions(ctx context.Context, tenantDB *sqlx.TenantDB) {
	// Final storage is the readiness marker; legacy files have no upload status timestamps.
	sourceQuery := tenantDB.ReadOnlyConn.StoredFile.Query().
		Where(
			storedfile.CopiedToFinalDestinationAtNotNil(),
			storedfile.HasFileVersionsWith(
				fileversion.HasFileWith(file.IsDirectory(false), file.DeletedAtIsNil()),
			),
			func(selector *entsql.Selector) {
				conversionTable := entsql.Table(previewconversion.Table)
				selector.Where(
					entsql.NotIn(
						selector.C(storedfile.FieldID),
						entsql.Select(conversionTable.C(previewconversion.FieldSourceStoredFileID)).
							From(conversionTable),
					),
				)
			},
		)
	if cursor := qq.previewDiscoveryCursor[tenantDB]; cursor != 0 {
		sourceQuery.Where(storedfile.IDGT(cursor))
	}
	sources, err := sourceQuery.
		Order(storedfile.ByID(entsql.OrderAsc())).
		Limit(defaultSchedulerBatchSize).
		All(ctx)
	if err != nil {
		log.Println(err)
		return
	}
	if len(sources) == 0 {
		delete(qq.previewDiscoveryCursor, tenantDB)
		return
	}
	qq.previewDiscoveryCursor[tenantDB] = sources[len(sources)-1].ID

	for _, source := range sources {
		if _, eligible := previewmodel.Classify(source.MimeType, source.Filename, false); !eligible {
			continue
		}
		hasConversion, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().
			Where(previewconversion.SourceStoredFileID(source.ID)).
			Exist(ctx)
		if err != nil {
			log.Println(err)
			continue
		}
		if hasConversion {
			continue
		}

		_, err = tenantDB.ReadWriteConn.PreviewConversion.Create().
			SetSourceID(source.ID).
			SetStatus(previewmodel.Pending).
			Save(ctx)
		if err != nil && !enttenant.IsConstraintError(err) {
			log.Println(err)
		}
	}
}

func (qq *Scheduler) reconcilePreviewConversions(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	loadTenant func() (*entmain.Tenant, error),
) {
	conversions, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().
		Where(
			previewconversion.StatusEQ(previewmodel.Processing),
			previewconversion.PreviewStoredFileIDNotNil(),
		).
		WithPreview().
		All(ctx)
	if err != nil {
		log.Println(err)
		return
	}

	for _, conversion := range conversions {
		preview := conversion.Edges.Preview
		if preview == nil || preview.CopiedToFinalDestinationAt == nil {
			continue
		}
		tenantx, err := loadTenant()
		if err != nil {
			return
		}
		if err := qq.verifyPreviewReadable(ctx, tenantx.X25519IdentityEncrypted.Identity(), preview); err != nil {
			log.Println(err)
			qq.failPreviewConversion(ctx, tenantDB, conversion, gotenberg.FailureCategoryInvalidResponse)
			continue
		}

		err = tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
			SetStatus(previewmodel.Ready).
			ClearProcessingStartedAt().
			ClearNextAttemptAt().
			ClearFailureCategory().
			Exec(ctx)
		if err != nil {
			log.Println(err)
		}
	}
}

func (qq *Scheduler) recoverInvalidReadyPreviewConversions(ctx context.Context, tenantDB *sqlx.TenantDB) {
	conversions, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().
		Where(
			previewconversion.StatusEQ(previewmodel.Ready),
			previewconversion.Or(
				previewconversion.PreviewStoredFileIDIsNil(),
				previewconversion.Not(previewconversion.HasPreview()),
				previewconversion.HasPreviewWith(storedfile.CopiedToFinalDestinationAtIsNil()),
			),
		).
		Limit(defaultSchedulerBatchSize).
		All(ctx)
	if err != nil {
		log.Println(err)
		return
	}

	for _, conversion := range conversions {
		var preview *enttenant.StoredFile
		if conversion.PreviewStoredFileID != nil {
			var err error
			previewCtx := tenantprivacy.DecisionContext(ctx, tenantprivacy.Allow)
			preview, err = tenantDB.ReadOnlyConn.StoredFile.Get(previewCtx, *conversion.PreviewStoredFileID)
			if err != nil && !enttenant.IsNotFound(err) {
				log.Println(err)
				continue
			}
		}
		if preview != nil && preview.CopiedToFinalDestinationAt != nil {
			continue
		}

		update := tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
			ClearNextAttemptAt().
			ClearFailureCategory()
		if preview == nil {
			update.ClearPreviewStoredFileID().
				SetStatus(previewmodel.Pending).
				SetRetryCount(0).
				ClearLastAttemptedAt().
				ClearProcessingStartedAt()
		} else {
			update.SetStatus(previewmodel.Processing).
				SetProcessingStartedAt(time.Now())
		}
		if err := update.Exec(ctx); err != nil {
			log.Println(err)
		}
	}
}

func (qq *Scheduler) recoverStalePreviewClaims(ctx context.Context, tenantDB *sqlx.TenantDB) {
	threshold := time.Now().Add(-previewClaimTimeout)
	conversions, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().
		Where(
			previewconversion.StatusEQ(previewmodel.Processing),
			previewconversion.ProcessingStartedAtLT(threshold),
		).
		WithPreview().
		All(ctx)
	if err != nil {
		log.Println(err)
		return
	}

	for _, conversion := range conversions {
		if conversion.Edges.Preview != nil {
			if err := qq.discardPreview(ctx, tenantDB, conversion.Edges.Preview); err != nil {
				log.Println(err)
				continue
			}
		}
		update := tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
			ClearPreviewStoredFileID().
			SetStatus(previewmodel.Pending).
			ClearProcessingStartedAt()
		if err := update.Exec(ctx); err != nil {
			log.Println(err)
		}
	}
}

func (qq *Scheduler) cleanupOrphanedPreviewConversions(ctx context.Context, tenantDB *sqlx.TenantDB) {
	conversions, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().
		WithPreview().
		Limit(defaultSchedulerBatchSize).
		All(ctx)
	if err != nil {
		log.Println(err)
		return
	}
	for _, conversion := range conversions {
		hasSourceVersion, err := tenantDB.ReadOnlyConn.FileVersion.Query().
			Where(fileversion.StoredFileID(conversion.SourceStoredFileID)).
			Exist(ctx)
		if err != nil {
			log.Println(err)
			continue
		}
		if hasSourceVersion {
			continue
		}
		if conversion.Edges.Preview != nil {
			if err := qq.discardPreview(ctx, tenantDB, conversion.Edges.Preview); err != nil {
				log.Println(err)
				continue
			}
		}
		if err := tenantDB.ReadWriteConn.PreviewConversion.DeleteOneID(conversion.ID).Exec(ctx); err != nil {
			log.Println(err)
		}
	}
}

func (qq *Scheduler) processDuePreviewConversions(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	loadTenant func() (*entmain.Tenant, error),
) {
	conversions, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().
		Where(
			previewconversion.StatusEQ(previewmodel.Pending),
			previewconversion.Or(
				previewconversion.NextAttemptAtIsNil(),
				previewconversion.NextAttemptAtLTE(time.Now()),
			),
		).
		Order(previewconversion.ByID(entsql.OrderAsc())).
		Limit(previewBatchSize).
		WithSource().
		All(ctx)
	if err != nil {
		log.Println(err)
		return
	}

	for _, conversion := range conversions {
		tenantx, err := loadTenant()
		if err != nil {
			return
		}
		claimed := tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
			Where(
				previewconversion.StatusEQ(previewmodel.Pending),
				previewconversion.Or(
					previewconversion.NextAttemptAtIsNil(),
					previewconversion.NextAttemptAtLTE(time.Now()),
				),
			).
			SetStatus(previewmodel.Processing).
			SetLastAttemptedAt(time.Now()).
			SetProcessingStartedAt(time.Now())
		_, err = claimed.Save(ctx)
		if err != nil {
			if !enttenant.IsNotFound(err) {
				log.Println(err)
			}
			continue
		}

		qq.convertOnePreview(ctx, tenantDB, tenantx, conversion)
	}
}

func (qq *Scheduler) convertOnePreview(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	tenantx *entmain.Tenant,
	conversion *enttenant.PreviewConversion,
) {
	source := conversion.Edges.Source
	if source == nil {
		qq.failOrRetryPreview(ctx, tenantDB, conversion, &gotenberg.ConversionError{
			Category: gotenberg.FailureCategorySourceUnreadable,
		})
		return
	}

	classification, eligible := previewmodel.Classify(source.MimeType, source.Filename, false)
	if !eligible || source.CopiedToFinalDestinationAt == nil {
		qq.failOrRetryPreview(ctx, tenantDB, conversion, &gotenberg.ConversionError{
			Category:  gotenberg.FailureCategorySourceUnreadable,
			Retryable: false,
		})
		return
	}

	identity := tenantx.X25519IdentityEncrypted.Identity()
	openedSource, err := qq.infra.FileSystem().UnsafeOpenFile(ctx, identity, storedfilemodel.NewStoredFile(source))
	if err != nil {
		log.Println(err)
		qq.failOrRetryPreview(ctx, tenantDB, conversion, &gotenberg.ConversionError{
			Category: gotenberg.FailureCategorySourceUnreadable,
			Err:      err,
		})
		return
	}
	defer func() {
		if err := openedSource.Close(); err != nil {
			log.Println(err)
		}
	}()

	pdf, err := qq.gotenbergClientNilable.Convert(ctx, classification, openedSource)
	if err != nil {
		log.Println(err)
		qq.failOrRetryPreview(ctx, tenantDB, conversion, err)
		return
	}

	fileInfo, storageFilename, fileSize, contentSHA256, storageCRC32C, err := qq.infra.FileSystem().SaveDerivedPDF(
		ctx,
		tenantx.PublicID.String(),
		identity,
		pdf,
		classification.OutputFilename,
	)
	closeErr := pdf.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		log.Println(err)
		qq.failOrRetryPreview(ctx, tenantDB, conversion, &gotenberg.ConversionError{
			Category:  gotenberg.FailureCategoryService,
			Retryable: true,
			Err:       err,
		})
		return
	}

	temporaryStoragePath := pathx.S3TemporaryStoragePrefix(tenantx.PublicID.String())
	finalStoragePath := pathx.S3StoragePrefix(tenantx.PublicID.String())
	storedPreview, err := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename(classification.OutputFilename).
		SetSize(fileSize).
		SetSizeInStorage(fileInfo.Size).
		SetSha256(fileInfo.ChecksumSHA256).
		SetContentSha256(contentSHA256).
		SetStorageCrc32c(storageCRC32C).
		SetMimeType("application/pdf").
		SetStorageType(storagetype.S3).
		SetBucketName(qq.bucketName).
		SetStoragePath(finalStoragePath).
		SetStorageFilename(storageFilename).
		SetTemporaryStoragePath(temporaryStoragePath).
		SetTemporaryStorageFilename(storageFilename).
		SetUploadStartedAt(time.Now()).
		SetUploadSucceededAt(time.Now()).
		Save(ctx)
	if err != nil {
		log.Println(err)
		if cleanupErr := qq.infra.FileSystem().RemoveTemporaryObject(ctx, temporaryStoragePath, storageFilename); cleanupErr != nil {
			log.Println(cleanupErr)
		}
		qq.failOrRetryPreview(ctx, tenantDB, conversion, &gotenberg.ConversionError{
			Category:  gotenberg.FailureCategoryService,
			Retryable: true,
			Err:       err,
		})
		return
	}

	conversionUpdate := tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
		SetPreviewID(int64(storedPreview.ID)).
		SetStatus(previewmodel.Processing).
		SetProcessingStartedAt(time.Now()).
		ClearNextAttemptAt().
		ClearFailureCategory()
	if err := conversionUpdate.Exec(ctx); err != nil {
		log.Println(err)
		if cleanupErr := qq.discardPreview(ctx, tenantDB, storedPreview); cleanupErr != nil {
			log.Println(cleanupErr)
		}
		return
	}

	log.Printf(
		"preview conversion stored source=%d preview=%d route=%s",
		source.ID,
		storedPreview.ID,
		classification.Route,
	)
}

func (qq *Scheduler) failOrRetryPreview(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	conversion *enttenant.PreviewConversion,
	err error,
) {
	conversionErr := &gotenberg.ConversionError{Category: gotenberg.FailureCategoryService, Retryable: true, Err: err}
	if typedErr, ok := err.(*gotenberg.ConversionError); ok {
		conversionErr = typedErr
	}
	log.Printf(
		"preview conversion failed source=%d attempt=%d category=%s retryable=%t trace_id=%s: %v",
		conversion.SourceStoredFileID,
		conversion.RetryCount+1,
		conversionErr.Category,
		conversionErr.Retryable,
		conversionErr.TraceID,
		conversionErr,
	)

	if conversion.PreviewStoredFileID != nil {
		preview, getErr := tenantDB.ReadOnlyConn.StoredFile.Get(ctx, *conversion.PreviewStoredFileID)
		if getErr == nil {
			if discardErr := qq.discardPreview(ctx, tenantDB, preview); discardErr != nil {
				log.Println(discardErr)
				return
			}
		}
	}

	update := tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
		ClearPreviewStoredFileID().
		SetFailureCategory(conversionErr.Category).
		ClearProcessingStartedAt()
	if conversionErr.Retryable && conversion.RetryCount < 3 {
		retryCount := conversion.RetryCount + 1
		update.SetStatus(previewmodel.Pending).SetRetryCount(retryCount)
		nextAttemptAt := time.Now().Add(previewRetryDelay(retryCount))
		update.SetNextAttemptAt(nextAttemptAt)
	} else {
		update.SetStatus(previewmodel.Failed).ClearNextAttemptAt()
	}
	if updateErr := update.Exec(ctx); updateErr != nil {
		log.Println(updateErr)
	}
}

func (qq *Scheduler) failPreviewConversion(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	conversion *enttenant.PreviewConversion,
	category string,
) {
	if conversion.Edges.Preview != nil {
		if err := qq.discardPreview(ctx, tenantDB, conversion.Edges.Preview); err != nil {
			log.Println(err)
			return
		}
	}
	err := tenantDB.ReadWriteConn.PreviewConversion.UpdateOneID(conversion.ID).
		ClearPreviewStoredFileID().
		SetStatus(previewmodel.Failed).
		SetFailureCategory(category).
		ClearProcessingStartedAt().
		ClearNextAttemptAt().
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
}

func (qq *Scheduler) discardPreview(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	preview *enttenant.StoredFile,
) error {
	if err := qq.infra.FileSystem().RemoveTenantStoredFileObjects(ctx, preview); err != nil {
		return err
	}
	return tenantDB.ReadWriteConn.StoredFile.DeleteOneID(preview.ID).Exec(ctx)
}

func (qq *Scheduler) verifyPreviewReadable(
	ctx context.Context,
	tenantX25519Identity *age.X25519Identity,
	preview *enttenant.StoredFile,
) error {
	openedPreview, err := qq.infra.FileSystem().UnsafeOpenFile(ctx, tenantX25519Identity, storedfilemodel.NewStoredFile(preview))
	if err != nil {
		return err
	}
	defer func() {
		if err := openedPreview.Close(); err != nil {
			log.Println(err)
		}
	}()
	magic := make([]byte, 5)
	if _, err := io.ReadFull(openedPreview, magic); err != nil {
		return err
	}
	if string(magic) != "%PDF-" {
		return errors.New("stored preview is not a PDF")
	}
	return nil
}

// rangeDueTenants calls fn for each open tenant DB that is due for background work: tenants
// with a recent write and tenants leased by leaseNextIdleTenants. Until Run has started the
// leases and its first passes are done, all tenants are due, because skipping tenants without
// leases would starve them, and work may be pending from before the start.
//
// Passes that must see every tenant, such as the scan for orphaned temporary objects, use
// tenantDBs.Range instead.
func (qq *Scheduler) rangeDueTenants(fn func(tenantID int64, tenantDB *sqlx.TenantDB) bool) {
	now := time.Now()
	qq.tenantDBs.Range(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		if !qq.isTenantDue(tenantID, tenantDB, now) {
			return true
		}
		return fn(tenantID, tenantDB)
	})
}

func (qq *Scheduler) isTenantDue(tenantID int64, tenantDB *sqlx.TenantDB, now time.Time) bool {
	if qq.firstPassesStartedAt.IsZero() || now.Before(qq.firstPassesStartedAt.Add(idleTenantLease)) {
		return true
	}
	// Writes before the start, such as the schema and data migrations of every tenant, are
	// covered by the first passes.
	lastWriteAt := tenantDB.LastWriteAt()
	if lastWriteAt.After(qq.firstPassesStartedAt) && now.Sub(lastWriteAt) < recentWriteWindow {
		return true
	}
	qq.idleTenantLeasesMutex.Lock()
	defer qq.idleTenantLeasesMutex.Unlock()
	return now.Before(qq.idleTenantLeases[tenantID])
}

func (qq *Scheduler) leaseIdleTenants() {
	qq.runPeriodically(idleTenantLeaseInterval, func(ctx context.Context) {
		qq.leaseNextIdleTenants(time.Now())
	})
}

// leaseNextIdleTenants leases the next tenants in ID order, continuing after the last leased
// one, so that every tenant is leased once per idleTenantVisitCycle. Leasing few tenants at a
// time spreads their connections over the cycle instead of opening all of them at once.
func (qq *Scheduler) leaseNextIdleTenants(now time.Time) {
	var tenantIDs []int64
	qq.tenantDBs.Range(func(tenantID int64, _ *sqlx.TenantDB) bool {
		tenantIDs = append(tenantIDs, tenantID)
		return true
	})
	if len(tenantIDs) == 0 {
		return
	}
	slices.Sort(tenantIDs)

	ticksPerCycle := int(idleTenantVisitCycle / idleTenantLeaseInterval)
	count := min((len(tenantIDs)+ticksPerCycle-1)/ticksPerCycle, len(tenantIDs))
	start, found := slices.BinarySearch(tenantIDs, qq.idleTenantCursor)
	if found {
		start++
	}

	qq.idleTenantLeasesMutex.Lock()
	defer qq.idleTenantLeasesMutex.Unlock()
	if qq.idleTenantLeases == nil {
		qq.idleTenantLeases = make(map[int64]time.Time)
	}
	for tenantID, leasedUntil := range qq.idleTenantLeases {
		if !now.Before(leasedUntil) {
			delete(qq.idleTenantLeases, tenantID)
		}
	}
	for i := range count {
		tenantID := tenantIDs[(start+i)%len(tenantIDs)]
		qq.idleTenantLeases[tenantID] = now.Add(idleTenantLease)
		qq.idleTenantCursor = tenantID
	}
}

// initializeTenants initializes registered tenants in the background. A pass that initialized
// tenants is followed by the next one right away, because tenants registered during the pass
// would otherwise wait the idle interval on top of the pass; the owner of a new organization
// should not have to wait longer than necessary before signing in.
func (qq *Scheduler) initializeTenants(devMode bool, metaPath string, migrationsTenantFS fs.FS) {
	for {
		// TODO in transaction or not? if so, don't forget rollback in recovery logic
		ctx := privacy.DecisionContext(context.Background(), privacy.Allow)

		if qq.initializePendingTenants(ctx, devMode, metaPath, migrationsTenantFS) == 0 {
			time.Sleep(initializeTenantsIdleInterval)
		}
	}
}

// initializePendingTenants initializes one batch of tenants that are not initialized yet, starting
// with the one that waits the longest, and returns how many it initialized. Tenants whose initialization fails stay pending and are
// retried in a later pass.
func (qq *Scheduler) initializePendingTenants(
	ctx context.Context,
	devMode bool,
	metaPath string,
	migrationsTenantFS fs.FS,
) int {
	tenants, err := qq.mainDB.ReadOnlyConn.Tenant.
		Query().
		Where(tenant.InitializedAtIsNil()).
		Order(tenant.ByCreatedAt(), tenant.ByID()).
		Limit(defaultSchedulerBatchSize).
		All(ctx)
	if err != nil {
		log.Println(err)
		return 0
	}

	initialized := 0
	for _, tenantCandidate := range tenants {
		tenantx, err := qq.mainDB.ReadWriteConn.Tenant.Get(ctx, tenantCandidate.ID)
		if err != nil {
			if entmain.IsNotFound(err) {
				continue
			}
			log.Println(err)
			continue
		}

		tenantm := tenant2.NewTenant(tenantx)

		// TODO implement more robust error handling with pause between retries
		tenantDB, err := tenantm.Init(devMode, metaPath, migrationsTenantFS)
		if err != nil {
			log.Println(err)
			continue
		}
		initialized++

		// A request may have opened the freshly initialized DB in the meantime.
		tenantDB = qq.tenantDBs.StoreOrClose(tenantm.Data.ID, tenantDB)
		qq.runTenantDataMigrations(ctx, tenantdatamigration.NewRunner(), tenantDB, tenantm.Data)
	}

	return initialized
}

func (qq *Scheduler) processFiles() {
	// TODO is this to short? how expensive is this in larger instances?
	qq.runPeriodically(5*time.Second, func(ctx context.Context) {
		qq.copyTempFilesToFinalDest(ctx)
		qq.deleteProcessedTempFiles(ctx)
		qq.deleteTempAccountFiles(ctx)
		qq.recoverStaleAccountConversions(ctx)
		qq.recoverStaleTenantUploads(ctx)
		// after copyTempFilesToFinalDest, which may still have copied an object that was queued
		// for removal in the meantime
		qq.removeObjectsOfDeletedFiles(ctx)
		qq.releaseStaleWebDAVAliases(ctx)
		if qq.shouldScanOrphanTemporaryObjects(time.Now()) {
			qq.deleteOrphanTemporaryObjects(ctx)
		}
	})
}

func (qq *Scheduler) recoverStaleTenantUploads(ctx context.Context) {
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		threshold := time.Now().Add(-time.Hour)
		resources, err := tenantDB.ReadOnlyConn.WebDAVResource.Query().
			Where(
				enttenantwebdavresource.StateIn(
					webdavresourcemodel.Uploading,
					webdavresourcemodel.CleanupPending,
				),
				enttenantwebdavresource.LastProgressAtLT(threshold),
			).
			Order(enttenantwebdavresource.ByLastProgressAt(entsql.OrderAsc()), enttenantwebdavresource.ByID()).
			Limit(defaultSchedulerBatchSize).
			All(ctx)
		if err != nil {
			log.Println(err)
			return true
		}
		for _, resource := range resources {
			qq.cleanupStaleWebDAVResource(ctx, tenantDB, resource)
		}

		// Unfinished uploads are never copied, but the redundant condition lets SQLite use the
		// partial index storedfile_copy_pending instead of scanning all stored files.
		files, err := tenantDB.ReadOnlyConn.StoredFile.Query().
			Where(
				storedfile.UploadSucceededAtIsNil(),
				storedfile.UploadLastProgressAtLT(threshold),
				storedfile.CopiedToFinalDestinationAtIsNil(),
				storedfile.DeletedTemporaryFileAtIsNil(),
			).
			Order(storedfile.ByUploadLastProgressAt(entsql.OrderAsc()), storedfile.ByID()).
			Limit(defaultSchedulerBatchSize).
			All(ctxWithIncomplete)
		if err != nil {
			log.Println(err)
			return true
		}
		for _, filex := range files {
			qq.cleanupStaleStoredFile(ctxWithIncomplete, tenantDB, filex, threshold)
		}
		return true
	})
}

func (qq *Scheduler) cleanupStaleWebDAVResource(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	resource *enttenant.WebDAVResource,
) {
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	if resource.State == webdavresourcemodel.Uploading {
		claimed, err := tenantDB.ReadWriteConn.WebDAVResource.Update().
			Where(
				enttenantwebdavresource.ID(resource.ID),
				enttenantwebdavresource.StateEQ(webdavresourcemodel.Uploading),
				enttenantwebdavresource.LastProgressAtLT(time.Now().Add(-time.Hour)),
			).
			SetState(webdavresourcemodel.CleanupPending).
			SetLastProgressAt(time.Now()).
			Save(ctx)
		if err != nil {
			log.Println(err)
			return
		}
		if claimed != 1 {
			return
		}
	}
	if resource.StoredFileID != nil {
		storedFilex, err := tenantDB.ReadOnlyConn.StoredFile.Get(ctxWithIncomplete, *resource.StoredFileID)
		if err == nil && storedFilex.UploadSucceededAt == nil {
			if !qq.cleanupStaleStoredFile(ctxWithIncomplete, tenantDB, storedFilex, time.Now().Add(-time.Hour)) {
				err = tenantDB.ReadWriteConn.WebDAVResource.UpdateOneID(resource.ID).
					SetState(webdavresourcemodel.CleanupPending).
					Exec(ctx)
				if err != nil {
					log.Println(err)
				}
				return
			}
		} else if err != nil && !enttenant.IsNotFound(err) {
			log.Println(err)
			return
		}
	}
	if err := tenantDB.ReadWriteConn.WebDAVResource.DeleteOneID(resource.ID).Exec(ctx); err != nil && !enttenant.IsNotFound(err) {
		log.Println(err)
	}
}

func (qq *Scheduler) cleanupStaleStoredFile(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	filex *enttenant.StoredFile,
	threshold time.Time,
) bool {
	ctx = enttenantschema.WithUnfinishedUploads(ctx)
	if filex.UploadFailedAt == nil {
		claimed, err := tenantDB.ReadWriteConn.StoredFile.Update().
			Where(
				storedfile.ID(filex.ID),
				storedfile.UploadSucceededAtIsNil(),
				storedfile.UploadFailedAtIsNil(),
				storedfile.UploadLastProgressAtLT(threshold),
			).
			SetUploadFailedAt(time.Now()).
			SetUploadLastProgressAt(time.Now()).
			Save(ctx)
		if err != nil {
			log.Println(err)
			return false
		}
		if claimed != 1 {
			return false
		}
	}
	filem := storedfilemodel.NewStoredFile(filex)
	objectName, err := filem.UnsafeTempObjectNameWithPrefix()
	if err != nil {
		log.Println(err)
		return false
	}
	if objectName != "" {
		if !qq.deleteTemporaryObject(ctx, objectName) {
			return false
		}
		err = tenantDB.ReadWriteConn.StoredFile.UpdateOneID(filex.ID).
			SetDeletedTemporaryFileAt(time.Now()).
			Exec(ctx)
		if err != nil {
			// the object is gone, so the cleanup succeeded; a later run just deletes it again
			log.Println(err)
		}
	}
	return true
}

func (qq *Scheduler) releaseStaleWebDAVAliases(ctx context.Context) {
	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		resources, err := tenantDB.ReadOnlyConn.WebDAVResource.Query().
			Where(enttenantwebdavresource.StateEQ(webdavresourcemodel.Active)).
			Order(enttenantwebdavresource.ByID()).
			Limit(defaultSchedulerBatchSize).
			All(ctx)
		if err != nil {
			log.Println(err)
			return true
		}
		for _, resource := range resources {
			if resource.FileID == nil {
				qq.deleteWebDAVResource(ctx, tenantDB, resource.ID)
				continue
			}
			filex, err := tenantDB.ReadOnlyConn.File.Get(ctx, *resource.FileID)
			if err != nil {
				if enttenant.IsNotFound(err) {
					qq.deleteWebDAVResource(ctx, tenantDB, resource.ID)
				} else {
					log.Println(err)
				}
				continue
			}
			if !filex.DeletedAt.IsZero() || !filex.IsInInbox || filex.SpaceID != resource.SpaceID || filex.IsDirectory {
				qq.deleteWebDAVResource(ctx, tenantDB, resource.ID)
			}
		}
		return true
	})
}

func (qq *Scheduler) deleteOrphanTemporaryObjects(ctx context.Context) {
	// An incomplete set of live objects would let the scan delete live objects, so the scan is
	// skipped if any of them cannot be loaded.
	liveObjects, ok := qq.liveTemporaryObjectNames(ctx)
	if !ok {
		return
	}
	prefixes, ok := qq.knownTemporaryObjectPrefixes(ctx)
	if !ok {
		return
	}
	now := time.Now()
	remaining := defaultSchedulerBatchSize
	for _, prefix := range prefixes {
		if remaining <= 0 {
			return
		}
		remaining -= qq.scanOrphanTemporaryPrefix(ctx, prefix, liveObjects, now, remaining)
	}
}

func (qq *Scheduler) shouldScanOrphanTemporaryObjects(now time.Time) bool {
	if qq.lastOrphanObjectScan.IsZero() ||
		!now.Before(qq.lastOrphanObjectScan.Add(orphanTemporaryObjectScanInterval)) {
		qq.lastOrphanObjectScan = now
		return true
	}
	return false
}

// knownTemporaryObjectPrefixes returns the temporary prefixes of all accounts and of the tenants
// whose DB is open. The bool is false if the accounts cannot be loaded; the reason is logged.
func (qq *Scheduler) knownTemporaryObjectPrefixes(ctx context.Context) ([]string, bool) {
	prefixes := make([]string, 0)
	accounts, err := qq.mainDB.ReadOnlyConn.Account.Query().All(ctx)
	if err != nil {
		log.Println(err)
		return nil, false
	}
	for _, accountx := range accounts {
		prefixes = append(prefixes, pathx.S3TemporaryAccountStoragePrefix(accountx.PublicID.String()))
	}

	qq.tenantDBs.Range(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		tenantx, err := qq.mainDB.ReadOnlyConn.Tenant.Get(ctx, tenantID)
		if err != nil {
			if !entmain.IsNotFound(err) {
				log.Println(err)
			}
			return true
		}
		prefixes = append(prefixes, pathx.S3TemporaryStoragePrefix(tenantx.PublicID.String()))
		return true
	})

	return prefixes, true
}

// liveTemporaryObjectNames returns the temporary objects still referenced by an account or a
// tenant. The bool is false if any of them cannot be loaded; the reason is logged.
func (qq *Scheduler) liveTemporaryObjectNames(ctx context.Context) (map[string]struct{}, bool) {
	liveObjects := make(map[string]struct{})
	files, err := qq.mainDB.ReadOnlyConn.TemporaryFile.Query().
		Where(temporaryfile.DeletedAtIsNil(), temporaryfile.ConvertedToStoredFileAtIsNil()).
		All(ctx)
	if err != nil {
		log.Println(err)
		return nil, false
	}
	for _, tmpFile := range files {
		objectName, err := temporaryfilemodel.NewTemporaryFile(tmpFile).ObjectNameWithPrefix()
		if err != nil {
			log.Println(err)
			continue
		}
		liveObjects[objectName] = struct{}{}
	}

	isComplete := true
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	qq.tenantDBs.Range(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		files, err := tenantDB.ReadOnlyConn.StoredFile.Query().
			Where(storedfile.DeletedTemporaryFileAtIsNil()).
			All(ctxWithIncomplete)
		if err != nil {
			log.Println(err)
			isComplete = false
			return false
		}
		for _, filex := range files {
			objectName, err := storedfilemodel.NewStoredFile(filex).UnsafeTempObjectNameWithPrefix()
			if err != nil {
				log.Println(err)
				continue
			}
			liveObjects[objectName] = struct{}{}
		}
		return true
	})
	if !isComplete {
		return nil, false
	}

	return liveObjects, true
}

func (qq *Scheduler) scanOrphanTemporaryPrefix(
	ctx context.Context,
	prefix string,
	liveObjects map[string]struct{},
	now time.Time,
	limit int,
) int {
	if !isKnownTemporaryPrefix(prefix) || limit <= 0 {
		return 0
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	objects := qq.s3Client.ListObjects(ctx, qq.bucketName, minio.ListObjectsOptions{
		Prefix:    prefix + "/",
		Recursive: true,
		MaxKeys:   limit,
	})

	scanned := 0
	for object := range objects {
		if scanned >= limit {
			cancel()
			break
		}
		scanned++
		qq.deleteOrphanTemporaryObject(ctx, object, prefix, liveObjects, now)
	}
	return scanned
}

func (qq *Scheduler) deleteOrphanTemporaryObject(
	ctx context.Context,
	object minio.ObjectInfo,
	prefix string,
	liveObjects map[string]struct{},
	now time.Time,
) {
	if object.Err != nil {
		log.Println(object.Err)
		return
	}
	if !objectNameUnderPrefix(object.Key, prefix) {
		return
	}
	if _, ok := liveObjects[object.Key]; ok {
		return
	}
	if object.LastModified.IsZero() || object.LastModified.After(now.Add(-orphanTemporaryObjectGrace)) {
		return
	}
	if !qq.deleteTemporaryObject(ctx, object.Key) {
		return
	}
}

func (qq *Scheduler) deleteWebDAVResource(ctx context.Context, tenantDB *sqlx.TenantDB, id int64) {
	if err := tenantDB.ReadWriteConn.WebDAVResource.DeleteOneID(id).Exec(ctx); err != nil && !enttenant.IsNotFound(err) {
		log.Println(err)
	}
}

func (qq *Scheduler) recoverStaleAccountConversions(ctx context.Context) {
	now := time.Now()
	tmpFiles, err := qq.staleAccountConversions(ctx, now, defaultSchedulerBatchSize)
	if err != nil {
		log.Println(err)
		return
	}
	for _, tmpFile := range tmpFiles {
		oldToken := ""
		if tmpFile.PersistenceClaimToken != nil {
			oldToken = *tmpFile.PersistenceClaimToken
		}
		if oldToken == "" || tmpFile.PersistenceTenantID == nil {
			continue
		}

		cleanupToken := "scheduler-cleanup-" + tmpFile.PublicID.String()
		staleBefore := now.Add(-time.Hour)
		updated, err := qq.mainDB.ReadWriteConn.TemporaryFile.UpdateOneID(tmpFile.ID).
			Where(
				temporaryfile.PersistenceClaimToken(oldToken),
				temporaryfile.PersistenceLastProgressAtLT(staleBefore),
			).
			SetPersistenceClaimToken(cleanupToken).
			SetPersistenceLastProgressAt(now).
			Save(ctx)
		if err != nil {
			if !entmain.IsNotFound(err) {
				log.Println(err)
			}
			continue
		}

		tenantDB, ok := qq.tenantDBs.Load(*updated.PersistenceTenantID)
		if !ok {
			log.Println("tenant database not found for account conversion", *updated.PersistenceTenantID)
			continue
		}
		qq.recoverStaleAccountConversion(ctx, tenantDB, updated, oldToken, cleanupToken)
	}
}

func (qq *Scheduler) staleAccountConversions(
	ctx context.Context,
	now time.Time,
	maxFilesPerRun int,
) ([]*entmain.TemporaryFile, error) {
	return qq.mainDB.ReadOnlyConn.TemporaryFile.Query().
		Where(
			temporaryfile.ConvertedToStoredFileAtIsNil(),
			temporaryfile.DeletedAtIsNil(),
			temporaryfile.PersistenceClaimTokenNotNil(),
			temporaryfile.PersistenceLastProgressAtLT(now.Add(-time.Hour)),
		).
		Order(temporaryfile.ByPersistenceLastProgressAt(entsql.OrderAsc()), temporaryfile.ByID(entsql.OrderAsc())).
		Limit(maxFilesPerRun).
		All(ctx)
}

func (qq *Scheduler) recoverStaleAccountConversion(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	tmpFile *entmain.TemporaryFile,
	oldToken string,
	cleanupToken string,
) {
	storedFilex, ok := qq.staleAccountConversionStoredFile(ctx, tenantDB, tmpFile, cleanupToken)
	if !ok {
		return
	}

	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	if storedFilex.UploadSucceededAt != nil {
		qq.completeRecoveredAccountConversion(ctx, tmpFile.ID, cleanupToken)
		return
	}
	hasVersions, err := storedFilex.QueryFileVersions().Exist(ctxWithIncomplete)
	if err != nil {
		log.Println(err)
		return
	}
	if hasVersions {
		qq.completeRecoveredAccountConversion(ctx, tmpFile.ID, cleanupToken)
		return
	}

	if storedFilex.SourceConversionClaimToken == nil || *storedFilex.SourceConversionClaimToken != oldToken {
		log.Println("account conversion token changed while recovering", tmpFile.ID)
		return
	}

	qq.cleanupIncompleteAccountConversion(
		ctx,
		ctxWithIncomplete,
		tenantDB,
		storedFilex,
		tmpFile.ID,
		cleanupToken,
	)
}

func (qq *Scheduler) staleAccountConversionStoredFile(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	tmpFile *entmain.TemporaryFile,
	cleanupToken string,
) (*enttenant.StoredFile, bool) {
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	storedFilex, err := tenantDB.ReadOnlyConn.StoredFile.Query().
		Where(storedfile.SourceTemporaryFilePublicID(entx.NewCIText(tmpFile.PublicID.String()))).
		Only(ctxWithIncomplete)
	if err == nil {
		return storedFilex, true
	}
	if enttenant.IsNotFound(err) {
		qq.clearAccountConversionClaim(ctx, tmpFile.ID, cleanupToken)
	} else {
		log.Println(err)
	}
	return nil, false
}

func (qq *Scheduler) cleanupIncompleteAccountConversion(
	ctx context.Context,
	ctxWithIncomplete context.Context,
	tenantDB *sqlx.TenantDB,
	storedFilex *enttenant.StoredFile,
	temporaryFileID int64,
	cleanupToken string,
) {
	filem := storedfilemodel.NewStoredFile(storedFilex)
	objectName, err := filem.UnsafeTempObjectNameWithPrefix()
	if err != nil {
		log.Println(err)
		return
	}
	if !qq.deleteTemporaryObject(ctx, objectName) {
		return
	}

	if err := tenantDB.ReadWriteConn.StoredFile.DeleteOneID(storedFilex.ID).Exec(ctxWithIncomplete); err != nil {
		if !enttenant.IsNotFound(err) {
			log.Println(err)
		}
		return
	}
	qq.clearAccountConversionClaim(ctx, temporaryFileID, cleanupToken)
}

func (qq *Scheduler) completeRecoveredAccountConversion(
	ctx context.Context,
	temporaryFileID int64,
	cleanupToken string,
) {
	err := qq.mainDB.ReadWriteConn.TemporaryFile.UpdateOneID(temporaryFileID).
		Where(temporaryfile.PersistenceClaimToken(cleanupToken)).
		SetConvertedToStoredFileAt(time.Now()).
		ClearPersistenceClaimToken().
		ClearPersistenceTenantID().
		ClearPersistenceLastProgressAt().
		ClearExpiresAt().
		Exec(ctx)
	if err != nil && !entmain.IsNotFound(err) {
		log.Println(err)
	}
}

func (qq *Scheduler) clearAccountConversionClaim(ctx context.Context, temporaryFileID int64, cleanupToken string) {
	err := qq.mainDB.ReadWriteConn.TemporaryFile.UpdateOneID(temporaryFileID).
		Where(temporaryfile.PersistenceClaimToken(cleanupToken)).
		ClearPersistenceClaimToken().
		ClearPersistenceTenantID().
		ClearPersistenceLastProgressAt().
		SetExpiresAt(time.Now().Add(temporaryAccountFileExpiry)).
		Exec(ctx)
	if err != nil && !entmain.IsNotFound(err) {
		log.Println(err)
	}
}

func (qq *Scheduler) copyTempFilesToFinalDest(ctx context.Context) {
	// iterate over all due tenantDBs (or create one scheduler per tenant?)
	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		// TODO
		// use transaction? current approach has problem that fileToCopy might no longer exists
		// at time of processing. Should be a big problem as long as just the scheduler writes
		// these columns... a transaction (especially if all are read at once) could block the
		// database to long and the user might not be able to write to the db...

		filesToCopy, err := qq.tempFilesToCopy(ctx, tenantID, tenantDB, time.Now())
		if err != nil {
			log.Println(err)
			return true
		}
		if len(filesToCopy) == 0 {
			return true
		}

		tenantx, ok := qq.tenantByID(ctx, tenantID)
		if !ok {
			return true
		}

		for _, fileToCopyCandidate := range filesToCopy {
			fileToCopy, err := tenantDB.ReadWriteConn.StoredFile.Get(ctx, fileToCopyCandidate.ID)
			if err != nil {
				if enttenant.IsNotFound(err) {
					continue
				}
				log.Println(err)
				continue
			}

			err = qq.infra.FileSystem().PersistTemporaryTenantFile(
				ctx,
				tenantx.X25519IdentityEncrypted.Identity(),
				fileToCopy,
			)
			if err != nil {
				log.Println(err)
				qq.delayCopyRetry(tenantID, fileToCopy.ID, time.Now())
				continue
			}
		}

		return true
	})
}

func (qq *Scheduler) tempFilesToCopy(
	ctx context.Context,
	tenantID int64,
	tenantDB *sqlx.TenantDB,
	now time.Time,
) ([]*enttenant.StoredFile, error) {
	// Prioritize recent uploads so stale or orphaned rows cannot delay current work.
	return tenantDB.ReadOnlyConn.StoredFile.Query().
		Where(
			storedfile.UploadSucceededAtNotNil(),
			storedfile.CopiedToFinalDestinationAtIsNil(),
			storedfile.DeletedTemporaryFileAtIsNil(), // not necessary, just for safety
			// excluded in the query, so that failing files cannot fill the batch
			storedfile.IDNotIn(qq.copyRetryDelayedIDs(tenantID, now)...),
		).
		Order(storedfile.ByID(entsql.OrderAsc())).
		Limit(defaultSchedulerBatchSize).
		All(ctx)
}

func (qq *Scheduler) delayCopyRetry(tenantID int64, storedFileID int64, now time.Time) {
	if qq.copyRetryNotBefore == nil {
		qq.copyRetryNotBefore = make(map[int64]map[int64]time.Time)
	}
	if qq.copyRetryNotBefore[tenantID] == nil {
		qq.copyRetryNotBefore[tenantID] = make(map[int64]time.Time)
	}
	qq.copyRetryNotBefore[tenantID][storedFileID] = now.Add(failedCopyRetryDelay)
}

// copyRetryDelayedIDs returns the stored files of the tenant whose copy must not be retried yet
// and forgets the others.
func (qq *Scheduler) copyRetryDelayedIDs(tenantID int64, now time.Time) []int64 {
	delayedIDs := make([]int64, 0, len(qq.copyRetryNotBefore[tenantID]))
	for storedFileID, notBefore := range qq.copyRetryNotBefore[tenantID] {
		if now.Before(notBefore) {
			delayedIDs = append(delayedIDs, storedFileID)
			continue
		}
		delete(qq.copyRetryNotBefore[tenantID], storedFileID)
	}
	if len(delayedIDs) == 0 {
		delete(qq.copyRetryNotBefore, tenantID)
	}
	return delayedIDs
}

func (qq *Scheduler) removeObjectsOfDeletedFiles(ctx context.Context) {
	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		nextID, err := qq.infra.FileSystem().PermanentFileDeletion().RemoveQueuedObjectsAfter(
			ctx, tenantDB, qq.objectRemovalCursor[tenantID],
		)
		if nextID == 0 {
			delete(qq.objectRemovalCursor, tenantID)
		} else {
			qq.objectRemovalCursor[tenantID] = nextID
		}
		if err != nil {
			log.Println(err)
		}
		return true
	})
}

func (qq *Scheduler) deleteProcessedTempFiles(ctx context.Context) {
	// some delay between copying and deletion in case someone is reading temp file at the moment;
	// not a problem that high because user can access files anyway and in the meantime
	// newly started reads read from final destination
	deletionThreshold := time.Now().Add(-5 * time.Minute)

	qq.rangeDueTenants(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		filesToDelete, err := qq.processedTempFilesToDelete(
			ctx,
			tenantDB,
			deletionThreshold,
			defaultSchedulerBatchSize,
		)
		if err != nil {
			log.Println(err)
			return true
		}

		for _, fileToDelete := range filesToDelete {
			filem := storedfilemodel.NewStoredFile(fileToDelete)

			tmpObjectName, err := filem.UnsafeTempObjectNameWithPrefix()
			if err != nil {
				log.Println(err)
				continue
			}

			if !qq.deleteTemporaryObject(ctx, tmpObjectName) {
				continue
			}

			err = tenantDB.ReadWriteConn.StoredFile.UpdateOneID(fileToDelete.ID).
				SetDeletedTemporaryFileAt(time.Now()).
				Exec(ctx)
			if err != nil {
				log.Println(err, "we have an orphan db entry now")
				continue
			}
		}

		return true
	})
}

func (qq *Scheduler) processedTempFilesToDelete(
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	deletionThreshold time.Time,
	maxFilesPerRun int,
) ([]*enttenant.StoredFile, error) {
	return tenantDB.ReadOnlyConn.StoredFile.Query().
		Where(
			storedfile.CopiedToFinalDestinationAtLT(deletionThreshold), // already copied with safety margin
			storedfile.DeletedTemporaryFileAtIsNil(),                   // not deleted yet
		).
		Order(
			storedfile.ByCopiedToFinalDestinationAt(entsql.OrderAsc()),
			storedfile.ByID(entsql.OrderAsc()),
		).
		Limit(maxFilesPerRun).
		All(ctx)
}

func (qq *Scheduler) deleteTempAccountFiles(ctx context.Context) {
	expiredTmpFiles, err := qq.tempAccountFilesToDelete(ctx, time.Now(), defaultSchedulerBatchSize)
	if err != nil {
		log.Println(err)
		return
	}

	for _, tmpFile := range expiredTmpFiles {
		tmpFilem := temporaryfilemodel.NewTemporaryFile(tmpFile)

		objectName, err := tmpFilem.ObjectNameWithPrefix()
		if err != nil {
			log.Println(err)
			continue
		}

		if !qq.deleteTemporaryObject(ctx, objectName) {
			continue
		}

		err = qq.mainDB.ReadWriteConn.TemporaryFile.UpdateOneID(tmpFile.ID).
			SetDeletedAt(time.Now()).
			Exec(ctx)
		if err != nil {
			log.Println(err, "we have an orphan db entry now")
			continue
		}
	}

}

func (qq *Scheduler) deleteTemporaryObject(ctx context.Context, objectName string) bool {
	if err := qq.infra.FileSystem().RemoveObjectCompletely(ctx, objectName); err != nil {
		log.Println(err)
		return false
	}
	return true
}

func (qq *Scheduler) tempAccountFilesToDelete(
	ctx context.Context,
	now time.Time,
	maxFilesPerRun int,
) ([]*entmain.TemporaryFile, error) {
	return qq.mainDB.ReadOnlyConn.TemporaryFile.
		Query().
		Where(
			// if not nil, file deletion is handled by procedures for stored files
			temporaryfile.ConvertedToStoredFileAtIsNil(),
			temporaryfile.ExpiresAtLT(now), // TODO is nil ignored?
			temporaryfile.DeletedAtIsNil(),
		).
		Order(temporaryfile.ByCreatedAt(entsql.OrderDesc())).
		Limit(maxFilesPerRun).
		All(entmainschema.WithUnfinishedUploads(ctx))
}

func (qq *Scheduler) sendMails() {
	for {
		time.Sleep(qq.sendPendingMails())
	}
}

// sendPendingMails sends one batch of pending mails and returns the pause before the next pass.
func (qq *Scheduler) sendPendingMails() time.Duration {
	// TODO in transaction or not? if so, don't forget rollback in recovery logic

	// it's fine to send password mail even if tenant is not initialized; because login
	// works without tenant, a message can be shown on dashboard

	// read in every loop to detect possible changes...
	systemConfigx, err := qq.mainDB.ReadOnlyConn.SystemConfig.
		Query().
		Order(systemconfig.ByUpdatedAt(entsql.OrderDesc())).
		First(context.Background())
	if err != nil {
		log.Println(err)
		return sendMailsErrorInterval
	}

	if systemConfigx.MailerHost == "" {
		log.Println("mailer host not set, skipping mail sending")
		return sendMailsErrorInterval
	}

	mailClient, err := mailermodel.NewSMTPClient(&appmodel.MailerConfig{
		MailerHost:               systemConfigx.MailerHost,
		MailerPort:               systemConfigx.MailerPort,
		MailerUsername:           systemConfigx.MailerUsername,
		MailerPassword:           systemConfigx.MailerPassword.String(),
		MailerFrom:               systemConfigx.MailerFrom,
		MailerInsecureSkipVerify: systemConfigx.MailerInsecureSkipVerify,
		MailerUseImplicitSSLTLS:  systemConfigx.MailerUseImplicitSslTLS,
	})
	if err != nil {
		log.Println(err)
		return sendMailsErrorInterval
	}

	ctx := context.Background()
	ctx = privacy.DecisionContext(ctx, privacy.Allow)

	mails, err := qq.mainDB.ReadOnlyConn.Mail.
		Query().
		Where(
			mail.SentAtIsNil(),
			mail.LastTriedAtLT(time.Now().Add(-1*time.Hour)),
			mail.RetryCountLT(3),
		).
		Order(mail.ByLastTriedAt(entsql.OrderDesc())).
		Limit(defaultSchedulerBatchSize).
		All(ctx)
	if err != nil {
		log.Println(err)
		return sendMailsErrorInterval
	}

	for _, mailx := range mails {
		err = qq.mainDB.ReadWriteConn.Mail.UpdateOneID(mailx.ID).
			SetLastTriedAt(time.Now()).
			AddRetryCount(1).
			Exec(ctx)
		if err != nil {
			log.Println(err)
			continue
		}

		message := mailer.NewMsg()

		err := message.From(systemConfigx.MailerFrom)
		if err != nil {
			log.Println(err)
			continue
		}

		receiver, err := mailx.QueryReceiver().Only(ctx)
		if err != nil {
			log.Println(err)
			continue
		}
		err = message.To(receiver.Email.String())
		if err != nil {
			log.Println(err)
			continue
		}

		message.Subject(mailx.Subject)

		// Set plain text as the main body
		message.SetBodyString(mailer.TypeTextPlain, mailx.Body)

		// If HTML body exists, add it as an alternative
		if htmlBody := mailx.HTMLBody; htmlBody != "" {
			message.AddAlternativeString(mailer.TypeTextHTML, htmlBody)
		}

		err = mailClient.DialAndSend(message)
		if err != nil {
			log.Println(err)
			continue
		}

		err = qq.mainDB.ReadWriteConn.Mail.UpdateOneID(mailx.ID).
			SetSentAt(time.Now()).
			Exec(ctx)
		if err != nil {
			log.Println(err)
			continue
		}
	}

	return sendMailsInterval
}

func (qq *Scheduler) runTenantDataMigrationsOnce(
	ctx context.Context,
	runner *tenantdatamigration.Runner,
) {
	qq.tenantDBs.Range(func(tenantID int64, tenantDB *sqlx.TenantDB) bool {
		tenantx, found := qq.tenantByID(ctx, tenantID)
		if !found {
			return true
		}

		qq.runTenantDataMigrations(ctx, runner, tenantDB, tenantx)
		return true
	})
}

func (qq *Scheduler) runTenantDataMigrations(
	ctx context.Context,
	runner *tenantdatamigration.Runner,
	tenantDB *sqlx.TenantDB,
	tenantx *entmain.Tenant,
) {
	migrations := append(
		tenantdatamigration.NewMetadataPublicIDMigrations(),
		filesystem.NewZIPMIMERedetectionMigration(
			qq.infra.FileSystem(),
			tenantx.X25519IdentityEncrypted.Identity(),
		),
	)
	for _, migration := range migrations {
		completed, err := runner.RunToCompletion(ctx, tenantDB, migration)
		if err != nil {
			log.Printf("tenant %d data migration %q failed: %v", tenantx.ID, migration.Key(), err)
			continue
		}
		if completed {
			log.Printf("tenant %d data migration %q status: complete", tenantx.ID, migration.Key())
		}
	}
}
