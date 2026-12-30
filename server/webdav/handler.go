package webdav

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/webdav"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/execution"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	mainaccount "github.com/simpledms/simpledms/db/entmain/account"
	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	entmainwebdavcredential "github.com/simpledms/simpledms/db/entmain/webdavcredential"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/predicate"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/space"
	enttenantwebdavresource "github.com/simpledms/simpledms/db/enttenant/webdavresource"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/sso"
	credentialmodel "github.com/simpledms/simpledms/model/main/webdavcredential"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	webdavresourcemodel "github.com/simpledms/simpledms/model/tenant/webdavresource"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/fileutil"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	// Pattern is the WebDAV endpoint route registered on the server mux.
	Pattern             = "/webdav/{tenant_public_id}/{space_public_id}/"
	webDAVAllow         = "OPTIONS, PROPFIND, GET, HEAD, PUT, LOCK, UNLOCK, MOVE"
	webDAVReadOnlyAllow = "OPTIONS, PROPFIND, GET, HEAD"
	webDAVRealm         = `Basic realm="SimpleDMS WebDAV", charset="UTF-8"`
	webDAVMaxXMLBytes   = 64 * 1024
	webDAVMaxStatusBody = 64 * 1024
)

// Handler serves the SimpleDMS WebDAV ingestion endpoint.
type Handler struct {
	mainDB            *sqlx.MainDB
	tenantDBs         *tenantdbs.TenantDBs
	infra             *common.Infra
	devMode           bool
	i18n              *i18n.I18n
	credentialService *credentialmodel.CredentialService
	connectionService *sso.ConnectionService
	limiter           *webDAVRateLimiter
	clientLimiter     *webDAVRateLimiter
	locks             *webDAVLockSystem
	trustedProxies    []netip.Prefix
	// filesFolderNames holds the Files folder name in every supported language.
	filesFolderNames []string
}

// NewHandler creates a WebDAV endpoint handler with bounded auth and lock state.
func NewHandler(config Config) *Handler {
	return &Handler{
		mainDB:            config.MainDB,
		tenantDBs:         config.TenantDBs,
		infra:             config.Infra,
		devMode:           config.DevMode,
		i18n:              config.I18n,
		credentialService: credentialmodel.NewCredentialService(),
		connectionService: sso.NewConnectionService(),
		limiter:           newWebDAVRateLimiter(4096),
		clientLimiter:     newWebDAVClientRateLimiter(4096),
		locks:             newWebDAVLockSystem(),
		trustedProxies:    config.TrustedProxies,
		filesFolderNames:  webDAVFilesFolderNames(config.I18n),
	}
}

func webDAVFilesFolderNames(i18nx *i18n.I18n) []string {
	var names []string
	for _, languagex := range []language.Language{
		language.English,
		language.German,
		language.French,
		language.Italian,
	} {
		// A literal, because gotext would use a constant's name as message ID.
		name := i18nx.Printer(languagex.Tag()).Sprintf("Files")
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// ServeHTTP handles authenticated WebDAV protocol requests.
func (qq *Handler) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	tenantPublicID := req.PathValue("tenant_public_id")
	spacePublicID := req.PathValue("space_public_id")
	endpointPrefix := "/webdav/" + tenantPublicID + "/" + spacePublicID

	if !qq.isSecureWebDAVRequest(req) {
		writeWebDAVText(rw, http.StatusForbidden, "WebDAV requires HTTPS.")
		return
	}

	credentialx, ok := qq.authenticatedWebDAVCredential(rw, req)
	if !ok {
		return
	}
	filesFolderName, ok := qq.authorizeWebDAVEndpoint(rw, req, credentialx, tenantPublicID, spacePublicID)
	if !ok {
		return
	}

	op := &webDAVOperation{method: req.Method}
	ctx := &webDAVRequestContext{
		Context:         req.Context(),
		handler:         qq,
		credential:      credentialx,
		tenantPublicID:  tenantPublicID,
		spacePublicID:   spacePublicID,
		contentLength:   req.ContentLength,
		op:              op,
		filesFolderName: filesFolderName,
	}
	ctx.reader = newWebDAVSpaceReader(ctx)
	req = req.WithContext(context.WithValue(ctx, webDAVContextKey{}, ctx))

	if !qq.prepareWebDAVRequest(rw, req, endpointPrefix, ctx) {
		return
	}

	handler := &webdav.Handler{
		Prefix:     endpointPrefix,
		FileSystem: &webDAVFileSystem{},
		LockSystem: qq.locks.forCredential(credentialx.PublicID),
		Logger: func(_ *http.Request, err error) {
			if err != nil && !errors.Is(err, webdav.ErrConfirmationFailed) {
				log.Println("webdav request failed:", err)
			}
		},
	}
	if req.Method == "PROPFIND" {
		// Listings can exceed the recorder's status-body buffer. Their target was resolved
		// in preflight, so failures already have their status.
		handler.ServeHTTP(rw, req)
		return
	}
	recorder := newWebDAVResponseRecorder(rw)
	handler.ServeHTTP(recorder, req)
	recorder.flush(op)
}

func (qq *Handler) authorizeWebDAVEndpoint(
	rw http.ResponseWriter,
	req *http.Request,
	credentialx *credentialmodel.AuthRecord,
	tenantPublicID string,
	spacePublicID string,
) (string, bool) {
	if credentialx.TenantPublicID != tenantPublicID || credentialx.SpacePublicID != spacePublicID {
		writeWebDAVText(rw, http.StatusNotFound, "Not found")
		return "", false
	}
	filesFolderName, err := qq.authorizeWebDAVRequest(
		req.Context(),
		credentialx,
		tenantPublicID,
		spacePublicID,
	)
	if err != nil {
		status := http.StatusForbidden
		if errors.Is(err, errWebDAVTenantInMaintenance) {
			status = http.StatusServiceUnavailable
		}
		message := http.StatusText(status)
		if errors.Is(err, errWebDAVConfirmationOutdated) {
			message = errWebDAVConfirmationOutdated.msg
		}
		writeWebDAVText(rw, status, message)
		return "", false
	}
	qq.credentialService.TouchLastUsed(
		req.Context(),
		qq.mainDB.ReadWriteConn,
		credentialx.ID,
		credentialx.LastUsedAt,
	)
	return filesFolderName, true
}

func (qq *Handler) prepareWebDAVRequest(
	rw http.ResponseWriter,
	req *http.Request,
	endpointPrefix string,
	requestCtx *webDAVRequestContext,
) bool {
	permissions := requestCtx.credential.Permissions
	pathx, ok := parseWebDAVPath(req, endpointPrefix, qq.filesFolderNames)
	if !ok {
		writeWebDAVError(rw, webDAVInvalidPathError(req.Method, pathx.filename))
		return false
	}
	if req.Method == http.MethodOptions {
		writeWebDAVOptions(rw, permissions)
		return false
	}
	if !webDAVMethodAllowed(req.Method, permissions) {
		writeWebDAVMethodNotAllowed(rw, permissions)
		return false
	}
	if !requestCtx.isVisible(pathx) {
		writeWebDAVText(rw, http.StatusNotFound, "Not found")
		return false
	}
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		qq.serveWebDAVRead(rw, req, requestCtx, pathx)
		return false
	}
	if err := qq.preflightWebDAVRequest(req, endpointPrefix, pathx, requestCtx); err != nil {
		if errors.Is(err, errWebDAVInfiniteDepth) {
			writeWebDAVFiniteDepthRequired(rw)
			return false
		}
		writeWebDAVError(rw, err)
		return false
	}
	if req.Method == http.MethodPut && pathx.isFile && req.ContentLength == 0 {
		rw.WriteHeader(http.StatusCreated)
		return false
	}
	return true
}

func (qq *Handler) authenticatedWebDAVCredential(
	rw http.ResponseWriter,
	req *http.Request,
) (*credentialmodel.AuthRecord, bool) {
	username, secret, ok := req.BasicAuth()
	rateLimitAddr := qq.webDAVRateLimitRemoteAddr(req)
	if !ok || username == "" {
		writeWebDAVChallenge(rw)
		return nil, false
	}
	if wait := qq.limiter.retryAfter(rateLimitAddr, username); wait > 0 {
		rw.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeWebDAVText(rw, http.StatusTooManyRequests, "Too many failed sign-ins. Please wait.")
		return nil, false
	}

	// A client over its failure budget can still use a valid credential, so that one
	// misconfigured device does not lock out the others behind a shared address. Only
	// unknown usernames skip the expensive hash; usernames are random, so the faster
	// refusal reveals nothing useful.
	isClientOverBudget := qq.clientLimiter.retryAfter(rateLimitAddr, "") > 0
	credentialx, ok, err := qq.authenticateWebDAVCredential(req.Context(), username, secret, isClientOverBudget)
	if err != nil {
		log.Println(err)
		qq.recordFailedAttempt(rateLimitAddr, username)
		writeWebDAVChallenge(rw)
		return nil, false
	}
	if !ok || credentialx.RevokedAt != nil {
		qq.recordFailedAttempt(rateLimitAddr, username)
		writeWebDAVChallenge(rw)
		return nil, false
	}
	return credentialx, true
}

func (qq *Handler) recordFailedAttempt(rateLimitAddr string, username string) {
	qq.limiter.recordFailedAttempt(rateLimitAddr, username)
	qq.clientLimiter.recordFailedAttempt(rateLimitAddr, "")
}

func (qq *Handler) authenticateWebDAVCredential(
	ctx context.Context,
	username string,
	secret string,
	skipHashForUnknownUsername bool,
) (*credentialmodel.AuthRecord, bool, error) {
	bootstrapCtx := mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
	record, found, err := qq.credentialService.AuthRecordByUsername(
		bootstrapCtx, qq.mainDB.ReadOnlyConn, username,
	)
	if err != nil {
		return nil, false, err
	}
	if !found && skipHashForUnknownUsername {
		return nil, false, nil
	}
	if !qq.credentialService.VerifySecret(record, secret) || !found {
		return nil, false, nil
	}
	return record, true, nil
}

// authorizeWebDAVRequest returns the Files folder name in the credential owner's language.
func (qq *Handler) authorizeWebDAVRequest(
	ctx context.Context,
	credentialx *credentialmodel.AuthRecord,
	tenantPublicID string,
	spacePublicID string,
) (string, error) {
	mainTx, err := qq.mainDB.Tx(ctx, true)
	if err != nil {
		return "", err
	}
	committedMain := false
	defer rollbackMainTx(mainTx, &committedMain)

	spaceCtx, tenantTx, err := qq.webDAVSpaceContext(
		ctx,
		mainTx,
		true,
		credentialx,
		tenantPublicID,
		spacePublicID,
		true,
		nil,
	)
	if err != nil {
		return "", err
	}
	committedTenant := false
	defer rollbackTenantTx(tenantTx, &committedTenant)

	if _, err := tenantTx.Space.Query().Where(space.ID(spaceCtx.Space.ID)).Only(spaceCtx); err != nil {
		return "", err
	}
	filesFolderName := spaceCtx.MainCtx().Printer.Sprintf("Files")
	if err := mainTx.Commit(); err != nil {
		return "", err
	}
	committedMain = true
	if err := tenantTx.Commit(); err != nil {
		return "", err
	}
	committedTenant = true
	return filesFolderName, nil
}

func (qq *Handler) webDAVSpaceContext(
	ctx context.Context,
	mainTx *entmain.Tx,
	isMainReadOnly bool,
	credentialx *credentialmodel.AuthRecord,
	tenantPublicID string,
	spacePublicID string,
	isTenantReadOnly bool,
	beforeTenantAuth func(context.Context, *enttenant.Tx) error,
) (*ctxx.SpaceContext, *enttenant.Tx, error) {
	// Keep the bypass on bootstrap lookups only; see docs/invariants/privacy_bypass_scope.md.
	bootstrapCtx := mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
	accountx, err := mainTx.Account.Query().
		Where(mainaccount.ID(credentialx.AccountID), mainaccount.DeletedAtIsNil()).
		Only(bootstrapCtx)
	if err != nil {
		return nil, nil, err
	}
	tenantx, err := mainTx.Tenant.Query().
		Where(
			tenant.ID(credentialx.TenantID),
			tenant.PublicID(entx.NewCIText(tenantPublicID)),
			tenant.DeletedAtIsNil(),
		).
		Only(bootstrapCtx)
	if err != nil {
		return nil, nil, err
	}
	if err := webDAVTenantAvailability(tenantx); err != nil {
		return nil, nil, err
	}
	err = qq.connectionService.EnsureCredentialsAllowed(ctx, mainTx, credentialx.AccountID)
	if errors.Is(err, sso.ErrConfirmationOutdated) {
		return nil, nil, errWebDAVConfirmationOutdated
	}
	if err != nil {
		return nil, nil, err
	}
	tenantDB, err := qq.tenantDBs.LoadOrOpen(tenantx)
	if err != nil {
		return nil, nil, err
	}
	tenantTx, err := tenantDB.Tx(ctx, isTenantReadOnly)
	if err != nil {
		return nil, nil, err
	}
	if beforeTenantAuth != nil {
		if err := beforeTenantAuth(ctx, tenantTx); err != nil {
			_ = tenantTx.Rollback()
			return nil, nil, err
		}
	}

	visitorCtx := ctxx.NewVisitorContext(
		ctx,
		mainTx,
		qq.i18n,
		"",
		"",
		false,
		false,
		qq.infra.SystemConfig().CommercialLicenseEnabled(),
	)
	mainCtx := ctxx.NewMainContext(
		visitorCtx,
		accountx,
		qq.i18n,
		qq.mainDB,
		qq.tenantDBs,
		isMainReadOnly,
	)
	// Same tenant assignment, user, and Space checks as browser and MCP requests. beforeTenantAuth
	// still runs first; a failed check rolls back the tenant transaction including its writes.
	resolvedCtx, err := execution.NewScopeResolver().Resolve(
		mainCtx,
		tenantTx,
		tenantx,
		spacePublicID,
		isTenantReadOnly,
	)
	if err != nil {
		_ = tenantTx.Rollback()
		return nil, nil, err
	}

	return resolvedCtx.SpaceCtx(), tenantTx, nil
}

func (qq *Handler) withFinalizationContexts(
	ctx context.Context,
	credentialx *credentialmodel.AuthRecord,
	tenantPublicID string,
	spacePublicID string,
	resourceID int64,
	fn func(*ctxx.SpaceContext) error,
) error {
	mainTx, err := qq.mainDB.Tx(ctx, false)
	if err != nil {
		return err
	}
	committedMain := false
	defer rollbackMainTx(mainTx, &committedMain)

	touched, err := mainTx.WebDAVCredential.Update().
		Where(
			entmainwebdavcredential.ID(credentialx.ID),
			entmainwebdavcredential.RevokedAtIsNil(),
		).
		SetLastUsedAt(time.Now()).
		Save(mainprivacy.DecisionContext(ctx, mainprivacy.Allow))
	if err != nil {
		return err
	}
	if touched != 1 {
		return webDAVStatusError{status: http.StatusForbidden, msg: "This credential is not active."}
	}

	spaceCtx, tenantTx, err := qq.webDAVSpaceContext(
		ctx,
		mainTx,
		false,
		credentialx,
		tenantPublicID,
		spacePublicID,
		false,
		func(ctx context.Context, tenantTx *enttenant.Tx) error {
			ctxWithIncomplete := tenantprivacy.DecisionContext(
				enttenantschema.WithUnfinishedUploads(ctx),
				tenantprivacy.Allow,
			)
			touched, err := tenantTx.WebDAVResource.Update().
				Where(
					enttenantwebdavresource.ID(resourceID),
					enttenantwebdavresource.CredentialPublicID(entx.NewCIText(credentialx.PublicID)),
					enttenantwebdavresource.StateEQ(webdavresourcemodel.Uploading),
				).
				SetLastProgressAt(time.Now()).
				Save(ctxWithIncomplete)
			if err != nil {
				return err
			}
			if touched != 1 {
				return webDAVStatusError{status: http.StatusConflict, msg: webDAVUploadInterrupted}
			}
			return nil
		},
	)
	if err != nil {
		return err
	}
	committedTenant := false
	defer rollbackTenantTx(tenantTx, &committedTenant)

	ctxWithIncomplete := tenantprivacy.DecisionContext(
		enttenantschema.WithUnfinishedUploads(ctx),
		tenantprivacy.Allow,
	)
	active, err := tenantTx.WebDAVResource.Query().
		Where(
			enttenantwebdavresource.ID(resourceID),
			enttenantwebdavresource.CredentialPublicID(entx.NewCIText(credentialx.PublicID)),
			enttenantwebdavresource.SpaceID(spaceCtx.Space.ID),
			enttenantwebdavresource.StateEQ(webdavresourcemodel.Uploading),
		).
		Exist(ctxWithIncomplete)
	if err != nil {
		return err
	}
	if !active {
		return webDAVStatusError{status: http.StatusConflict, msg: webDAVUploadInterrupted}
	}

	if err := fn(spaceCtx); err != nil {
		return err
	}
	// The main write transaction is the lock that serializes revocation and assignment changes
	// against finalization, so it is released only after the tenant finalization commit.
	if err := tenantTx.Commit(); err != nil {
		return err
	}
	committedTenant = true
	// The upload is final now and the main transaction only carries the credential's last-used
	// touch, so a failure must neither fail the request nor clean up the finalized upload.
	if err := mainTx.Commit(); err != nil {
		log.Println(err)
		return nil
	}
	committedMain = true
	return nil
}

func (qq *Handler) cleanupFailedWebDAVUpload(
	ctx context.Context,
	credentialx *credentialmodel.AuthRecord,
	spacePublicID string,
	resourceID int64,
	storedFileID int64,
) error {
	tenantTx, cleanupCtx, err := qq.webDAVCleanupTenantTx(ctx, credentialx)
	if err != nil {
		return err
	}
	committed := false
	defer rollbackTenantTx(tenantTx, &committed)

	deleted, err := tenantTx.WebDAVResource.Delete().
		Where(webDAVUploadResourceScope(credentialx, spacePublicID, resourceID, storedFileID)...).
		Exec(cleanupCtx)
	if err != nil {
		return err
	}
	if deleted == 1 {
		if err := tenantTx.StoredFile.DeleteOneID(storedFileID).Exec(cleanupCtx); err != nil && !enttenant.IsNotFound(err) {
			log.Println(err)
		}
	}
	if err := tenantTx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

// markWebDAVUploadCleanupPending reports whether the reservation was still unfinished and is now
// marked for cleanup. A finalized reservation is never marked. The path goes back to the file that
// had it before, so that the client can send that file again without creating a duplicate.
func (qq *Handler) markWebDAVUploadCleanupPending(
	ctx context.Context,
	credentialx *credentialmodel.AuthRecord,
	spacePublicID string,
	resourceID int64,
	storedFileID int64,
	nilablePreviousAlias *enttenant.WebDAVResource,
) (bool, error) {
	tenantTx, cleanupCtx, err := qq.webDAVCleanupTenantTx(ctx, credentialx)
	if err != nil {
		return false, err
	}
	committed := false
	defer rollbackTenantTx(tenantTx, &committed)

	marked, err := tenantTx.WebDAVResource.Update().
		Where(webDAVUploadResourceScope(credentialx, spacePublicID, resourceID, storedFileID)...).
		SetState(webdavresourcemodel.CleanupPending).
		SetLastProgressAt(time.Now()).
		Save(cleanupCtx)
	if err != nil {
		return false, err
	}
	if marked == 1 && nilablePreviousAlias != nil {
		if err := createAliasAgain(cleanupCtx, tenantTx, nilablePreviousAlias); err != nil {
			return false, err
		}
	}
	if err := tenantTx.Commit(); err != nil {
		return false, err
	}
	committed = true
	return marked == 1, nil
}

func (qq *Handler) webDAVCleanupTenantTx(
	ctx context.Context,
	credentialx *credentialmodel.AuthRecord,
) (*enttenant.Tx, context.Context, error) {
	if credentialx == nil {
		return nil, nil, errors.New("missing WebDAV credential")
	}
	mainCtx := mainprivacy.DecisionContext(ctx, mainprivacy.Allow)
	tenantx, err := qq.mainDB.ReadOnlyConn.Tenant.Get(mainCtx, credentialx.TenantID)
	if err != nil {
		return nil, nil, err
	}
	// Cleanup does not write to a possibly half-migrated database either; the scheduler's
	// stale-upload recovery handles the reservation later.
	if err := webDAVTenantAvailability(tenantx); err != nil {
		return nil, nil, err
	}
	tenantDB, err := qq.tenantDBs.LoadOrOpen(tenantx)
	if err != nil {
		return nil, nil, err
	}
	cleanupCtx := tenantprivacy.DecisionContext(
		enttenantschema.WithUnfinishedUploads(ctx),
		tenantprivacy.Allow,
	)
	tenantTx, err := tenantDB.Tx(cleanupCtx, false)
	if err != nil {
		return nil, nil, err
	}
	return tenantTx, cleanupCtx, nil
}

// errWebDAVTenantInMaintenance refuses a tenant whose database may be half-migrated (see
// Server.migrateTenantDatabases). The condition is temporary, so clients get a retryable 503.
var errWebDAVTenantInMaintenance = webDAVStatusError{
	status: http.StatusServiceUnavailable,
	msg:    "tenant in maintenance mode",
}

// errWebDAVConfirmationOutdated pauses a credential until its user signs in with SSO again. It is
// not a 401, because clients would ask for another password.
var errWebDAVConfirmationOutdated = webDAVStatusError{
	status: http.StatusForbidden,
	msg:    "Please sign in to SimpleDMS with SSO. This credential works again afterwards.",
}

func webDAVTenantAvailability(tenantx *entmain.Tenant) error {
	if tenantx.MaintenanceModeEnabledAt != nil {
		return errWebDAVTenantInMaintenance
	}
	return nil
}

func webDAVUploadResourceScope(
	credentialx *credentialmodel.AuthRecord,
	spacePublicID string,
	resourceID int64,
	storedFileID int64,
) []predicate.WebDAVResource {
	return []predicate.WebDAVResource{
		enttenantwebdavresource.ID(resourceID),
		enttenantwebdavresource.CredentialPublicID(entx.NewCIText(credentialx.PublicID)),
		enttenantwebdavresource.StoredFileID(storedFileID),
		enttenantwebdavresource.StateIn(webdavresourcemodel.Uploading, webdavresourcemodel.CleanupPending),
		enttenantwebdavresource.HasSpaceWith(space.PublicIDEQ(entx.NewCIText(spacePublicID))),
	}
}

// errWebDAVInfiniteDepth refuses walking the unbounded Files tree in one PROPFIND.
var errWebDAVInfiniteDepth = webDAVStatusError{status: http.StatusForbidden, msg: "infinite depth"}

func (qq *Handler) preflightWebDAVRequest(
	req *http.Request,
	endpointPrefix string,
	pathx webDAVPath,
	requestCtx *webDAVRequestContext,
) error {
	if pathx.isFiles && !isWebDAVReadMethod(req.Method) {
		return webDAVStatusError{status: http.StatusForbidden, msg: "The Files folder is read-only."}
	}
	switch req.Method {
	case "PROPFIND":
		req.Body = http.MaxBytesReader(nil, req.Body, webDAVMaxXMLBytes)
		// x/net/webdav treats a missing Depth header as infinity.
		depth := req.Header.Get("Depth")
		isInfinite := depth == "" || strings.EqualFold(depth, "infinity")
		if isInfinite && (pathx.isFiles ||
			(pathx.isRoot && requestCtx.credential.Permissions.CanReadFiles)) {
			return errWebDAVInfiniteDepth
		}
		// Resolve the target and a Depth 1 listing before x/net/webdav writes a multistatus
		// response, which can no longer report a lookup failure.
		permissions := requestCtx.credential.Permissions
		if pathx.isFile && !permissions.CanReadInbox {
			return webDAVStatusError{status: http.StatusNotFound, msg: "Not found"}
		}
		isListing := depth == "1"
		if pathx.isFile || (pathx.isFiles && len(pathx.segments) > 0) {
			entry, err := requestCtx.reader.entry(pathx)
			if err != nil {
				return webDAVReadError(err)
			}
			isListing = isListing && entry.info.isDir
		} else {
			isListing = isListing && (pathx.isFiles || (pathx.isInbox && permissions.CanReadInbox))
		}
		if isListing {
			if _, err := requestCtx.reader.children(pathx); err != nil {
				return webDAVReadError(err)
			}
		}
	case "LOCK":
		req.Body = http.MaxBytesReader(nil, req.Body, webDAVMaxXMLBytes)
	case "PUT":
		if !pathx.isFile {
			return webDAVStatusError{status: http.StatusMethodNotAllowed, msg: webDAVUploadPathRule}
		}
		if maxBytes := qq.infra.SystemConfig().MaxUploadSizeBytes(); maxBytes > 0 && req.ContentLength > maxBytes {
			return webDAVStatusError{
				status: http.StatusRequestEntityTooLarge,
				msg: fmt.Sprintf(
					"Upload is too large. Maximum allowed size is %s.",
					fileutil.FormatSize(maxBytes),
				),
			}
		}
	case "MOVE":
		if !pathx.isFile {
			return webDAVStatusError{status: http.StatusMethodNotAllowed, msg: webDAVRenamePathRule}
		}
		destinationPath, ok := parseWebDAVDestination(req, endpointPrefix, qq.filesFolderNames)
		if !ok || !destinationPath.isFile {
			return webDAVInvalidPathError("MOVE", destinationPath.filename)
		}
	}
	return nil
}

func webDAVFromContext(ctx context.Context) (*webDAVRequestContext, bool) {
	requestCtx, ok := ctx.Value(webDAVContextKey{}).(*webDAVRequestContext)
	return requestCtx, ok
}

func writeWebDAVChallenge(rw http.ResponseWriter) {
	rw.Header().Set("WWW-Authenticate", webDAVRealm)
	writeWebDAVText(rw, http.StatusUnauthorized, "Unauthorized")
}

// serveWebDAVRead answers GET and HEAD. Collections return an empty 200 for client probes;
// files are streamed without a DB transaction and support ranges and conditional requests.
func (qq *Handler) serveWebDAVRead(
	rw http.ResponseWriter,
	req *http.Request,
	requestCtx *webDAVRequestContext,
	pathx webDAVPath,
) {
	if pathx.isRoot || pathx.isInbox {
		rw.WriteHeader(http.StatusOK)
		return
	}
	if pathx.isFile && !requestCtx.credential.Permissions.CanReadInbox {
		writeWebDAVText(rw, http.StatusNotFound, "Not found")
		return
	}
	if pathx.isFiles && len(pathx.segments) == 0 {
		rw.WriteHeader(http.StatusOK)
		return
	}
	entry, err := requestCtx.reader.entry(pathx)
	if err != nil {
		writeWebDAVError(rw, webDAVReadError(err))
		return
	}
	if entry.info.isDir {
		rw.WriteHeader(http.StatusOK)
		return
	}
	readFile := requestCtx.reader.openFile(entry)
	defer func() {
		if err := readFile.Close(); err != nil {
			log.Println(err)
		}
	}()
	rw.Header().Set("Content-Type", entry.info.contentType)
	// Same sandbox as browser downloads: a browser that cached the Basic credentials must not
	// run uploaded HTML or SVG on the application origin.
	httpx.SetDownloadSecurityHeaders(rw.Header(), entry.info.contentType, false)
	rw.Header().Set("ETag", entry.info.etag)
	http.ServeContent(rw, req, entry.info.name, entry.info.ModTime(), readFile)
	if readFile.hasReadError.Load() {
		// The status is already sent. Compression removes the Content-Length, so clients notice
		// the missing rest only if the connection is aborted.
		panic(http.ErrAbortHandler)
	}
}

func webDAVReadError(err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrInvalid) {
		return webDAVStatusError{status: http.StatusNotFound, msg: "Not found"}
	}
	log.Println(err)
	return err
}

// isWebDAVPathVisible reports whether the credential's permissions include pathx. Upload and
// Inbox reading each bring the Inbox collection; only Files reading brings the Files folder.
func isWebDAVPathVisible(pathx webDAVPath, permissions credentialmodel.Permissions) bool {
	switch {
	case pathx.isInbox || pathx.isFile:
		return permissions.HasInbox()
	case pathx.isFiles:
		return permissions.CanReadFiles
	default:
		return true
	}
}

func webDAVAllowFor(permissions credentialmodel.Permissions) string {
	if permissions.IsReadOnly() {
		return webDAVReadOnlyAllow
	}
	return webDAVAllow
}

func writeWebDAVOptions(rw http.ResponseWriter, permissions credentialmodel.Permissions) {
	// Class 2 announces locking, which only uploads use. Without it, clients such as file
	// managers mount the share read-only.
	davClass := "1, 2"
	if permissions.IsReadOnly() {
		davClass = "1"
	}
	rw.Header().Set("DAV", davClass)
	rw.Header().Set("MS-Author-Via", "DAV")
	rw.Header().Set("Allow", webDAVAllowFor(permissions))
	rw.WriteHeader(http.StatusOK)
}

func writeWebDAVMethodNotAllowed(rw http.ResponseWriter, permissions credentialmodel.Permissions) {
	rw.Header().Set("Allow", webDAVAllowFor(permissions))
	writeWebDAVText(rw, http.StatusMethodNotAllowed, "Method not allowed")
}

// writeWebDAVFiniteDepthRequired uses the RFC 4918 precondition element so clients can retry
// with Depth 1.
func writeWebDAVFiniteDepthRequired(rw http.ResponseWriter) {
	rw.Header().Set("Content-Type", "application/xml; charset=utf-8")
	rw.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(
		rw,
		`<?xml version="1.0" encoding="utf-8"?><D:error xmlns:D="DAV:"><D:propfind-finite-depth/></D:error>`,
	)
}

func writeWebDAVText(rw http.ResponseWriter, status int, msg string) {
	if status == http.StatusMethodNotAllowed && rw.Header().Get("Allow") == "" {
		rw.Header().Set("Allow", webDAVAllow)
	}
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rw.WriteHeader(status)
	_, _ = io.WriteString(rw, msg)
}

func writeWebDAVError(rw http.ResponseWriter, err error) {
	writeWebDAVText(rw, webDAVHTTPStatus(err), webDAVErrorText(err))
}

// webDAVErrorText says what the client did wrong, since many devices show the response. Failures of
// the server keep their details to themselves.
func webDAVErrorText(err error) string {
	status := webDAVHTTPStatus(err)
	var statusErr webDAVStatusError
	var httpErr *e.HTTPError
	switch {
	case status >= http.StatusInternalServerError && status != http.StatusInsufficientStorage:
		return http.StatusText(status)
	case errors.As(err, &statusErr):
		return statusErr.msg
	case errors.As(err, &httpErr):
		return httpErr.Message()
	default:
		return http.StatusText(status)
	}
}

func webDAVHTTPStatus(err error) int {
	var statusErr webDAVStatusError
	if errors.As(err, &statusErr) {
		return statusErr.status
	}
	var httpErr *e.HTTPError
	if errors.As(err, &httpErr) {
		if filesystem.IsStorageLimitError(httpErr) {
			return http.StatusInsufficientStorage
		}
		if httpErr.StatusCode() == http.StatusRequestEntityTooLarge {
			return http.StatusRequestEntityTooLarge
		}
		if httpErr.StatusCode() == http.StatusInsufficientStorage {
			return http.StatusInsufficientStorage
		}
		if httpErr.StatusCode() >= 400 && httpErr.StatusCode() < 500 {
			return httpErr.StatusCode()
		}
	}
	return http.StatusInternalServerError
}

// webDAVInvalidPathError states the rule for paths, or what is wrong with the name if the path is
// only refused because of it.
func webDAVInvalidPathError(method, refusedFilename string) error {
	var msg string
	switch method {
	case "PUT", "LOCK", "UNLOCK":
		msg = webDAVUploadPathRule
	case "MOVE":
		msg = webDAVRenamePathRule
	default:
		return webDAVStatusError{status: http.StatusNotFound, msg: "Not found"}
	}
	if refusedFilename != "" {
		msg = filesystem.NewFilenameError(refusedFilename).Message()
	}
	return webDAVStatusError{status: http.StatusConflict, msg: msg}
}

func webDAVMethodAllowed(method string, permissions credentialmodel.Permissions) bool {
	switch method {
	case http.MethodOptions, http.MethodGet, http.MethodHead, "PROPFIND":
		return true
	case "PUT", "LOCK", "UNLOCK", "MOVE":
		return permissions.CanUploadToInbox
	default:
		return false
	}
}

func (qq *Handler) isSecureWebDAVRequest(req *http.Request) bool {
	if qq.devMode || req.TLS != nil {
		return true
	}
	if !strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https") {
		return false
	}
	return qq.isTrustedProxy(req.RemoteAddr)
}

func (qq *Handler) webDAVRateLimitRemoteAddr(req *http.Request) string {
	clientIP, ok := httpx.ClientIPThroughTrustedProxies(req, qq.trustedProxies)
	if !ok {
		return req.RemoteAddr
	}
	return clientIP.String()
}

func (qq *Handler) isTrustedProxy(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return qq.isTrustedProxyAddr(addr)
}

func (qq *Handler) isTrustedProxyAddr(remoteAddr netip.Addr) bool {
	for _, prefix := range qq.trustedProxies {
		if prefix.Contains(remoteAddr) {
			return true
		}
	}
	return false
}

func rollbackMainTx(tx *entmain.Tx, committed *bool) {
	if !*committed {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			log.Println(err)
		}
	}
}

func rollbackTenantTx(tx *enttenant.Tx, committed *bool) {
	if !*committed {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			log.Println(err)
		}
	}
}
