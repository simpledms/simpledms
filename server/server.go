package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"filippo.io/age"
	securejoin "github.com/cyphar/filepath-securejoin"
	"github.com/marcobeierer/go-tika"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/crypto/acme/autocert"

	"github.com/simpledms/simpledms/action"
	"github.com/simpledms/simpledms/action/download"
	trashaction "github.com/simpledms/simpledms/action/trash"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	ui2 "github.com/simpledms/simpledms/core/ui"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/migrate"
	"github.com/simpledms/simpledms/db/entmain/systemconfig"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	migrate2 "github.com/simpledms/simpledms/db/enttenant/migrate"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/encryptor"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/internal/gotenberg"
	"github.com/simpledms/simpledms/internal/xberg"
	appmodel "github.com/simpledms/simpledms/model/main/app"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	signupmodel "github.com/simpledms/simpledms/model/main/signup"
	systemconfigmodel "github.com/simpledms/simpledms/model/main/systemconfig"
	"github.com/simpledms/simpledms/model/main/systemstatus"
	tenant2 "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/pluginx"
	"github.com/simpledms/simpledms/scheduler"
	"github.com/simpledms/simpledms/server/webdav"
	"github.com/simpledms/simpledms/ui"
	"github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/ocrutil"
	"github.com/simpledms/simpledms/util/recoverx"
)

// TODO move to own package in cmd?
type Server struct {
	metaPath                 string
	devMode                  bool
	unsafePort               int // unsafe because it can be 0, use qq.port()
	assetsFS                 fs.FS
	assetVersions            *ui.AssetVersions
	migrationsMainFS         fs.FS
	migrationsTenantFS       fs.FS
	isSaaSModeEnabled        bool
	commercialLicenseEnabled bool
}

type listenMode int

const (
	listenModeHTTP listenMode = iota
	listenModeTLSFiles
	listenModeTLSAutocert
)

const (
	maintenanceStateLocked = iota
	maintenanceStateUnlocking
	maintenanceStateStarting
)

func shouldUseAutocert(enableAutocert, devMode bool) bool {
	return enableAutocert && !devMode
}

func resolveListenMode(useAutocert bool, tlsCertFilepath, tlsPrivateKeyFilepath string) listenMode {
	// only if reverse proxy is used
	if useAutocert {
		return listenModeTLSAutocert
	}
	if tlsCertFilepath == "" || tlsPrivateKeyFilepath == "" {
		return listenModeHTTP
	}
	return listenModeTLSFiles
}

func newMaintenanceModeHandler(
	mainDB *sqlx.MainDB,
	assetsFS fs.FS,
	devMode bool,
	i18nx *i18n.I18n,
	renderer *ui.Renderer,
	encryptedIdentity []byte,
	trustedProxies []netip.Prefix,
	commercialLicenseEnabled bool,
	onUnlock func(),
) http.Handler {
	mux := http.NewServeMux()
	pwaManifestHandler := NewPWAManifestHandler(assetsFS, devMode)
	unlockRateLimiter := newMaintenanceUnlockRateLimiter(trustedProxies)
	var maintenanceState atomic.Int32

	assetHandler := NewAssetHandler(assetsFS, ui.NewAssetVersions(assetsFS))
	mux.HandleFunc("GET /assets/manifest.json", pwaManifestHandler.Handler)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", assetHandler))
	mux.Handle("GET /favicon.ico", newFaviconHandler(assetHandler))
	mux.HandleFunc("/mcp", func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		rw.WriteHeader(http.StatusServiceUnavailable)
	})

	mux.HandleFunc("/-/unlock-cmd", func(rw http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			rw.Header().Set("Allow", http.MethodPost)
			rw.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if maintenanceState.Load() != maintenanceStateLocked {
			rw.WriteHeader(http.StatusConflict)
			return
		}
		req.Body = http.MaxBytesReader(rw, req.Body, 64*1024)
		defer func() {
			if err := req.Body.Close(); err != nil {
				log.Println(err)
			}
		}()

		var reqBody struct {
			Passphrase string `json:"passphrase"`
		}

		payload, err := io.ReadAll(req.Body)
		if err == nil {
			err = json.Unmarshal(payload, &reqBody)
		}
		if err != nil {
			log.Printf("maintenance unlock payload rejected: %T", err)
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				rw.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = rw.Write([]byte("Request payload is too large"))
				return
			}
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = rw.Write([]byte("Invalid request payload"))
			return
		}

		passphrase := reqBody.Passphrase
		if passphrase == "" {
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = rw.Write([]byte("Passphrase is required"))
			return
		}
		retryAfter, isAllowed := unlockRateLimiter.allow(req, time.Now())
		if !isAllowed {
			rw.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			rw.WriteHeader(http.StatusTooManyRequests)
			_, _ = rw.Write([]byte("Too many unlock attempts. Please try again in a minute."))
			return
		}

		// Claim unlock only after reading the body so a slow upload cannot block it.
		if !maintenanceState.CompareAndSwap(maintenanceStateLocked, maintenanceStateUnlocking) {
			rw.WriteHeader(http.StatusConflict)
			return
		}
		defer func() {
			// Failed attempts can be retried; success keeps maintenance locked to
			// further attempts until startup hands the listener over to the app.
			maintenanceState.CompareAndSwap(maintenanceStateUnlocking, maintenanceStateLocked)
		}()

		identity, err := systemconfigmodel.DecryptMainIdentity(encryptedIdentity, passphrase)
		if err != nil {
			log.Println(err)
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = rw.Write([]byte("Invalid passphrase"))
			return
		}

		encryptor.NilableX25519MainIdentity = identity
		maintenanceState.Store(maintenanceStateStarting)

		rw.WriteHeader(http.StatusOK)
		if onUnlock != nil {
			go onUnlock()
		}
	})

	mux.HandleFunc("/", newMaintenancePageHandler(
		mainDB, i18nx, renderer, commercialLicenseEnabled, maintenanceState.Load,
	))
	protectedHandler := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/-/unlock-cmd" {
			rw.Header().Set("Cache-Control", "no-store")
			rw.Header().Set("Pragma", "no-cache")
		}
		protectedHandler.ServeHTTP(rw, req)
	})
}

func newMaintenancePageHandler(
	mainDB *sqlx.MainDB,
	i18nx *i18n.I18n,
	renderer *ui.Renderer,
	commercialLicenseEnabled bool,
	maintenanceState func() int32,
) http.HandlerFunc {
	// TODO recovery handler
	// TODO status code?
	return func(rw http.ResponseWriter, req *http.Request) {
		state := maintenanceState()
		isUnlockFormVisible := req.URL.Query().Has("unlock") && state == maintenanceStateLocked
		rw.Header().Set("X-SimpleDMS-Maintenance", "true")
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("Pragma", "no-cache")

		mainTx, err := mainDB.Tx(req.Context(), true)
		if err != nil {
			log.Println(err)
			rw.WriteHeader(http.StatusInternalServerError)
			return
		}
		defer func() {
			err = mainTx.Commit()
			if err != nil {
				log.Println(err)
			}
		}()

		visitorCtx := ctxx.NewVisitorContext(
			req.Context(),
			mainTx,
			i18nx,
			req.Header.Get("Accept-Language"),
			false,
			// Maintenance mode does not execute app navigation/HTMX flows, so there is no
			// meaningful TWA signal to propagate to this context.
			false,
			commercialLicenseEnabled,
		)

		titlex := widget.Tuf("%s | SimpleDMS", widget.T("Maintenance mode").String(visitorCtx))
		statusMessage := widget.T("The app is locked until an administrator enters the passphrase.")
		switch state {
		case maintenanceStateUnlocking:
			statusMessage = widget.T("Unlocking application. Please wait.")
		case maintenanceStateStarting:
			statusMessage = widget.T("Application unlocked. Starting up.")
		}
		children := []widget.IWidget{
			widget.H(widget.HeadingTypeHeadlineMd, widget.T("Maintenance mode")),
			statusMessage.SetWrap(),
			// wx.T("This page automatically refreshes every 60 seconds.").SetWrap(),
		}
		if isUnlockFormVisible {
			children = append(children, widget.NewMaintenanceUnlockForm())
		}
		viewx := partial.NewBase(
			titlex,
			&widget.MainLayout{
				Content: &widget.NarrowLayout{
					Content: &widget.Column{
						GapYSize:         widget.Gap4,
						NoOverflowHidden: true,
						Children:         children,
					},
				},
			},
		)
		viewx.ShouldRefreshEvery60Seconds = !isUnlockFormVisible

		rwx := httpx.NewResponseWriter(rw)
		// set explicitly because the compress handler detects the type only on the first
		// write, which is too late after WriteHeader; with nosniff, browsers would show the
		// HTML as plain text
		rwx.Header().Set("Content-Type", "text/html; charset=utf-8")
		rwx.WriteHeader(http.StatusServiceUnavailable) // must be before render

		err = renderer.Render(rwx, visitorCtx, viewx)
		if err != nil {
			rw.WriteHeader(http.StatusInternalServerError)
			log.Println(err)
			return
		}
	}
}

func stopMaintenanceModeServer(server *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Println(err)
		if closeErr := server.Close(); closeErr != nil {
			log.Println(closeErr)
		}
	}
}

func NewServer(
	metaPath string,
	devMode bool,
	unsafePort int,
	assetsFS fs.FS,
	isSaaSModeEnabled bool,
	commercialLicenseEnabled bool,
) *Server {
	pwd, err := os.Getwd()
	if err != nil {
		log.Println(err)
		panic(err)
	}
	metaPath, err = resolveMetaPath(pwd, metaPath)
	if err != nil {
		log.Fatalln(err)
	}
	err = os.MkdirAll(metaPath, 0o700)
	if err != nil {
		log.Fatalln(err)
	}

	migrationsMainFS, err := migrate.NewMigrationsMainFS()
	if err != nil {
		log.Fatalln(err)
	}
	migrationsTenantFS, err := migrate2.NewMigrationsTenantFS()
	if err != nil {
		log.Fatalln(err)
	}

	return &Server{
		metaPath:                 metaPath,
		devMode:                  devMode,
		unsafePort:               unsafePort,
		assetsFS:                 assetsFS,
		assetVersions:            ui.NewAssetVersions(assetsFS),
		migrationsMainFS:         migrationsMainFS,
		migrationsTenantFS:       migrationsTenantFS,
		isSaaSModeEnabled:        isSaaSModeEnabled,
		commercialLicenseEnabled: commercialLicenseEnabled,
	}
}

// resolveMetaPath returns the data directory for the -meta path. An absolute path is used as it
// is. A relative path is resolved in the working directory and cannot leave it.
//
// Earlier versions joined absolute paths to the working directory too. To not start with an
// empty data directory after an upgrade, it fails if the data is still at that old location.
func resolveMetaPath(workingDir, metaPath string) (string, error) {
	oldMetaPath, err := securejoin.SecureJoin(workingDir, metaPath)
	if !filepath.IsAbs(metaPath) {
		if err != nil {
			return "", err
		}
		metaPath = oldMetaPath
	} else {
		metaPath = filepath.Clean(metaPath)
	}
	if hasMainDB(metaPath) {
		return metaPath, nil
	}
	if err == nil && oldMetaPath != metaPath && hasMainDB(oldMetaPath) {
		return "", fmt.Errorf(
			"the data directory %s has no data, but %s has; earlier versions stored the data "+
				"of an absolute -meta path within the working directory; move the data to %s or "+
				"pass -meta %s",
			metaPath, oldMetaPath, metaPath, oldMetaPath,
		)
	}
	// Previously the database path was appended to file: without escaping it.
	// SQLite stopped at ? or # and decoded percent escapes in the remaining path.
	dbPath := filepath.Join(metaPath, "main.sqlite3")
	legacyPath := dbPath
	if i := strings.IndexAny(legacyPath, "?#"); i >= 0 {
		legacyPath = legacyPath[:i]
	}
	if decoded, err := url.PathUnescape(legacyPath); err == nil {
		legacyPath = decoded
	}
	if legacyPath != dbPath {
		if info, err := os.Stat(legacyPath); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return "", fmt.Errorf("earlier versions may have stored the database at %s, check it before starting with %s",
				legacyPath, metaPath)
		}
	}
	return metaPath, nil
}

func hasMainDB(metaPath string) bool {
	_, err := os.Stat(filepath.Join(metaPath, "main.sqlite3"))
	return err == nil
}

// Prepare initializes runtime dependencies and routes. When locked, it serves
// maintenance responses until Start activates the application handler.
// Wrapping applications can use the returned PreparedServer to register additional
// handlers on Router before calling PreparedServer.Start.
// TODO way to long, needs refactoring
func (qq *Server) Prepare() (*PreparedServer, error) {
	// TODO close all clients
	trustedProxies, err := webdav.ParseTrustedProxyCIDRs(
		os.Getenv("SIMPLEDMS_TRUSTED_PROXY_CIDRS"),
	)
	if err != nil {
		return nil, err
	}
	if err := validateTrustedProxyPublicOrigin(
		len(trustedProxies) > 0,
		os.Getenv("SIMPLEDMS_PUBLIC_ORIGIN"),
	); err != nil {
		return nil, err
	}
	mainDB := dbMigrationsMainDB(qq.devMode, qq.metaPath, qq.migrationsMainFS)
	var startup *startupServer
	var tenantDBs *tenantdbs.TenantDBs
	isPrepared := false
	defer func() {
		if !isPrepared {
			if startup != nil {
				stopMaintenanceModeServer(startup.server)
			}
			closePreparedResources(mainDB, tenantDBs)
		}
	}()
	ctx := context.Background()
	overrideDBConfig := os.Getenv("SIMPLEDMS_OVERRIDE_DB_CONFIG") == "true"

	qq.initializeMainConfig(ctx, mainDB, overrideDBConfig)

	renderer, i18nx := qq.newRendererAndI18n()
	bootstrapConfig := qq.loadBootstrapSystemConfig(ctx, mainDB)
	manager, useAutocert := qq.startAutocertIfRequired(bootstrapConfig)
	startup, err = qq.ensureMainIdentity(
		mainDB,
		i18nx,
		renderer,
		bootstrapConfig,
		trustedProxies,
		useAutocert,
		manager,
	)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	qq.applyOverrideDBConfigAfterIdentity(ctx, mainDB, overrideDBConfig)

	rawSystemConfig, systemConfig := qq.loadRuntimeSystemConfig(ctx, mainDB)
	tenantDBs = dbMigrationsTenantDBs(mainDB, qq.devMode, qq.metaPath)

	infra, minioClient, err := qq.newInfra(renderer, systemConfig)
	if err != nil {
		return nil, err
	}
	tlsConfig := systemConfig.TLS()
	runtimeStatus := systemstatus.NewRuntimeStatus(
		qq.port(
			tlsConfig.TLSEnableAutocert && !qq.devMode,
			tlsConfig.TLSCertFilepath,
			tlsConfig.TLSPrivateKeyFilepath,
		),
		qq.metaPath,
		trustedProxies,
	)
	systemStatusChecker := systemstatus.NewSystemStatusChecker(
		systemConfig,
		minioClient,
		qq.devMode,
		infra.FileSystem().IsFileEncryptionDisabled(),
		overrideDBConfig,
		runtimeStatus,
	)
	router := NewRouter(
		mainDB,
		tenantDBs,
		infra,
		qq.devMode,
		i18nx,
		trustedProxies,
	)
	actions := action.NewActions(infra, tenantDBs, qq.devMode, systemStatusChecker)
	downloadHandler := download.NewDownload(infra)
	previewDownloadHandler := download.NewPreview(infra)
	trashDownloadHandler := trashaction.NewDownload(infra)

	qq.registerCoreRoutes(router, actions, downloadHandler, previewDownloadHandler, trashDownloadHandler)

	pwaManifestHandler := NewPWAManifestHandler(qq.assetsFS, qq.devMode)
	router.HandleFunc("GET /assets/manifest.json", pwaManifestHandler.Handler)
	// router.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("./webapp/assets"))))
	// slash suffix is necessary to match all paths with the prefix
	assetHandler := NewAssetHandler(qq.assetsFS, qq.assetVersions)
	router.Handle("GET /assets/", http.StripPrefix("/assets/", assetHandler))
	router.Handle("GET /favicon.ico", newFaviconHandler(assetHandler))

	qq.migrateTenantDatabases(ctx, mainDB, tenantDBs)
	qq.startScheduler(infra, mainDB, tenantDBs, minioClient, systemConfig, rawSystemConfig)

	// see https://words.filippo.io/csrf/ for implementation details
	handlerChain := newPublicHandler(http.NewCrossOriginProtection().Handler(router))

	isPrepared = true
	return &PreparedServer{
		server:               qq,
		mainDB:               mainDB,
		tenantDBs:            tenantDBs,
		router:               router,
		actions:              actions,
		handler:              handlerChain,
		systemConfig:         systemConfig,
		autocertManager:      manager,
		nilableStartupServer: startup,
	}, nil
}

func validateTrustedProxyPublicOrigin(hasTrustedProxies bool, publicOrigin string) error {
	if !hasTrustedProxies {
		return nil
	}
	originURL, err := url.Parse(strings.TrimSpace(publicOrigin))
	if err != nil || !strings.EqualFold(originURL.Scheme, "https") || originURL.Host == "" {
		return fmt.Errorf(
			"SIMPLEDMS_PUBLIC_ORIGIN must be an absolute HTTPS URL when trusted proxies are configured",
		)
	}
	return nil
}

func (qq *Server) initializeMainConfig(ctx context.Context, mainDB *sqlx.MainDB, overrideDBConfig bool) {
	configCount := mainDB.ReadOnlyConn.SystemConfig.Query().CountX(ctx)
	if configCount == 0 {
		mailerPort, err := parseMailerPort(os.Getenv("SIMPLEDMS_MAILER_PORT"))
		if err != nil {
			log.Fatalln(err)
		}

		maxUploadSizeMibStr := os.Getenv("SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB")
		maxUploadSizeMib, err := parseMaxUploadSizeMib(maxUploadSizeMibStr)
		if err != nil {
			log.Fatalln(err)
		}

		initAppTx, err := mainDB.Tx(ctx, false)
		if err != nil {
			log.Fatalln(err)
		}

		err = appmodel.InitAppWithoutCustomContext(
			ctx,
			initAppTx,
			// true,
			"",
			true,
			appmodel.S3Config{
				S3Endpoint:        os.Getenv("SIMPLEDMS_S3_ENDPOINT"),
				S3AccessKeyID:     os.Getenv("SIMPLEDMS_S3_ACCESS_KEY_ID"),
				S3SecretAccessKey: os.Getenv("SIMPLEDMS_S3_SECRET_ACCESS_KEY"),
				S3BucketName:      os.Getenv("SIMPLEDMS_S3_BUCKET_NAME"),
				S3UseSSL:          os.Getenv("SIMPLEDMS_S3_USE_SSL") == "true",
			},
			appmodel.TLSConfig{
				TLSEnableAutocert:     os.Getenv("SIMPLEDMS_TLS_ENABLE_AUTOCERT") == "true",
				TLSCertFilepath:       os.Getenv("SIMPLEDMS_TLS_CERT_FILEPATH"),
				TLSPrivateKeyFilepath: os.Getenv("SIMPLEDMS_TLS_PRIVATE_KEY_FILEPATH"),
				TLSAutocertEmail:      os.Getenv("SIMPLEDMS_TLS_AUTOCERT_EMAIL"),
				TLSAutocertHosts:      splitAutocertHosts(os.Getenv("SIMPLEDMS_TLS_AUTOCERT_HOSTS")),
			},
			appmodel.MailerConfig{
				MailerHost:               os.Getenv("SIMPLEDMS_MAILER_HOST"),
				MailerPort:               mailerPort,
				MailerUsername:           os.Getenv("SIMPLEDMS_MAILER_USERNAME"),
				MailerPassword:           os.Getenv("SIMPLEDMS_MAILER_PASSWORD"),
				MailerFrom:               os.Getenv("SIMPLEDMS_MAILER_FROM"),
				MailerInsecureSkipVerify: os.Getenv("SIMPLEDMS_MAILER_INSECURE_SKIP_VERIFY") == "true",
				MailerUseImplicitSSLTLS:  os.Getenv("SIMPLEDMS_MAILER_USE_IMPLICIT_SSL_TLS") == "true",
			},
			appmodel.OCRConfig{
				TikaURL:        os.Getenv("SIMPLEDMS_OCR_TIKA_URL"),
				XbergURL:       os.Getenv("SIMPLEDMS_OCR_XBERG_URL"),
				GotenbergURL:   os.Getenv("SIMPLEDMS_GOTENBERG_URL"),
				MaxFileSizeMiB: ocrutil.MaxFileSizeMiB(),
			},
			appmodel.TurnstileConfig{
				TurnstileSiteKey: os.Getenv("SIMPLEDMS_TURNSTILE_SITE_KEY"),
				TurnstileSecret:  os.Getenv("SIMPLEDMS_TURNSTILE_SECRET"),
			},
		)
		if err == nil {
			// stored here, in the same transaction, because InitAppWithoutCustomContext, which
			// many tests also call, has no upload limit parameter
			err = initAppTx.SystemConfig.Update().SetMaxUploadSizeMib(maxUploadSizeMib).Exec(ctx)
		}
		if err != nil {
			erry := initAppTx.Rollback()
			if erry != nil {
				log.Println(erry)
			}
			log.Fatalln(err)
		}

		err = initAppTx.Commit()
		if err != nil {
			log.Fatalln(err)
		}
	} else if overrideDBConfig {
		qq.overrideTLSConfig(ctx, mainDB)
	}

	qq.initializeInitialUserIfRequired(ctx, mainDB)
}

// defaultMailerPort is stored when SIMPLEDMS_MAILER_PORT is unset or blank.
const defaultMailerPort = 25

// parseMailerPort parses SIMPLEDMS_MAILER_PORT. A blank value means the default port, on first
// boot as well as on override, where a blank variable clears the stored value.
func parseMailerPort(value string) (int, error) {
	if value == "" {
		return defaultMailerPort, nil
	}
	return strconv.Atoi(value)
}

// defaultMaxUploadSizeMib (unlimited) is stored when SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB is unset
// or blank.
const defaultMaxUploadSizeMib = 0

// parseMaxUploadSizeMib parses SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB, where 0 means unlimited. A
// blank value means the default, on first boot as well as on override, where a blank variable
// clears the stored value.
func parseMaxUploadSizeMib(value string) (int64, error) {
	if value == "" {
		return defaultMaxUploadSizeMib, nil
	}
	maxUploadSizeMib, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}
	if maxUploadSizeMib < 0 {
		return 0, errors.New(
			"SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB must be greater than or equal to 0",
		)
	}
	return maxUploadSizeMib, nil
}

// splitAutocertHosts splits SIMPLEDMS_TLS_AUTOCERT_HOSTS at commas and drops empty entries, so
// that an unset or blank variable yields an empty list. Other entries are kept as given.
func splitAutocertHosts(value string) []string {
	hosts := make([]string, 0)
	for host := range strings.SplitSeq(value, ",") {
		if host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func (qq *Server) overrideTLSConfig(ctx context.Context, mainDB *sqlx.MainDB) {
	// IMPORTANT
	// only TLS is overridden here because all encrypted fields can just
	// be overridden when encryptor.NilableX25519MainIdentity is set;
	// TLS config is read before that is the case
	//
	// it is necessary to read just FirstID() and not First() because
	// the latter would read the complete row and try to decrypt all
	// decrypted values. this would fail/panic.
	// END IMPORTANT
	systemConfigID := mainDB.ReadWriteConn.SystemConfig.Query().FirstIDX(ctx)
	updateQuery := mainDB.ReadWriteConn.SystemConfig.Update().
		Where(systemconfig.ID(systemConfigID))

	if val, set := os.LookupEnv("SIMPLEDMS_TLS_ENABLE_AUTOCERT"); set {
		updateQuery.SetTLSEnableAutocert(val == "true")
	}
	if val, set := os.LookupEnv("SIMPLEDMS_TLS_CERT_FILEPATH"); set {
		updateQuery.SetTLSCertFilepath(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_TLS_PRIVATE_KEY_FILEPATH"); set {
		updateQuery.SetTLSPrivateKeyFilepath(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_TLS_AUTOCERT_EMAIL"); set {
		updateQuery.SetTLSAutocertEmail(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_TLS_AUTOCERT_HOSTS"); set {
		updateQuery.SetTLSAutocertHosts(splitAutocertHosts(val))
	}
	updateQuery.SaveX(ctx)
}

func (qq *Server) initializeInitialUserIfRequired(ctx context.Context, mainDB *sqlx.MainDB) {
	initialAccountEmail := os.Getenv("SIMPLEDMS_INITIAL_ACCOUNT_EMAIL")
	initialTemporaryPassword := os.Getenv("SIMPLEDMS_INITIAL_TEMPORARY_PASSWORD")
	initialTenantName := os.Getenv("SIMPLEDMS_INITIAL_TENANT_NAME")
	if initialAccountEmail == "" || initialTenantName == "" {
		return
	}

	if mainDB.ReadOnlyConn.Account.Query().CountX(ctx) > 0 {
		log.Println("an account already exists, skipping creation of initial account")
		return
	}

	err := qq.initInitialUser(
		ctx,
		mainDB,
		initialAccountEmail,
		initialTemporaryPassword,
		initialTenantName,
	)
	if err != nil {
		log.Fatalln(err)
	}
}

func (qq *Server) newRendererAndI18n() (*ui.Renderer, *i18n.I18n) {
	// TODO are there any naming conflicts?
	templates := template.New("app")
	templates.Funcs(ui.TemplateFuncMap(templates, qq.assetVersions))

	templatesx, err := templates.ParseFS(ui2.WidgetFS, "widget/*.gohtml")
	if err != nil {
		log.Fatal(err)
	}
	templatesx, err = templatesx.ParseFS(partial.TemplateFS, "*.gohtml")
	if err != nil {
		log.Fatal(err)
	}

	/*assetsFS, err := fs.Sub(qq.assetsFS, "ui/web/assets")
	if err != nil {
		log.Fatal(err)
	}*/

	return ui.NewRenderer(templatesx), i18n.NewI18n()
}

func (qq *Server) loadBootstrapSystemConfig(ctx context.Context, mainDB *sqlx.MainDB) *entmain.SystemConfig {
	// partial request because encrypted fields cannot be decrypted before
	// encryptor.NilableX25519MainIdentity is set
	// TODO FirstX okay?
	return mainDB.ReadOnlyConn.SystemConfig.Query().
		Select(
			systemconfig.FieldX25519Identity,
			systemconfig.FieldIsIdentityEncryptedWithPassphrase,
			systemconfig.FieldTLSEnableAutocert,
			systemconfig.FieldTLSCertFilepath,
			systemconfig.FieldTLSPrivateKeyFilepath,
			systemconfig.FieldTLSAutocertEmail,
			systemconfig.FieldTLSAutocertHosts,
		).
		FirstX(ctx)
}

func (qq *Server) startAutocertIfRequired(systemConfigx *entmain.SystemConfig) (*autocert.Manager, bool) {
	useAutocert := shouldUseAutocert(systemConfigx.TLSEnableAutocert, qq.devMode)
	if !useAutocert {
		return nil, false
	}

	// autocert server runs always, in maintenance mode and normal mode
	manager := &autocert.Manager{
		Cache:      autocert.DirCache(qq.metaPath + "/autocert"),
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(systemConfigx.TLSAutocertHosts...),
		Email:      systemConfigx.TLSAutocertEmail,
	}

	go func() {
		defer recoverx.Recover("autocert server")

		err := newHTTPServer(":http", manager.HTTPHandler(nil)).ListenAndServe()
		if err != nil {
			log.Println(err)
		}
	}()

	return manager, true
}

func (qq *Server) ensureMainIdentity(
	mainDB *sqlx.MainDB,
	i18nx *i18n.I18n,
	renderer *ui.Renderer,
	systemConfigx *entmain.SystemConfig,
	trustedProxies []netip.Prefix,
	useAutocert bool,
	manager *autocert.Manager,
) (*startupServer, error) {
	if systemConfigx.IsIdentityEncryptedWithPassphrase {
		unlocked := make(chan struct{})
		maintenanceMux := newMaintenanceModeHandler(
			mainDB,
			qq.assetsFS,
			qq.devMode,
			i18nx,
			renderer,
			systemConfigx.X25519Identity,
			trustedProxies,
			qq.commercialLicenseEnabled,
			func() {
				close(unlocked)
			},
		)

		startup := newStartupServer(fmt.Sprintf(":%d", qq.port(
			useAutocert,
			systemConfigx.TLSCertFilepath,
			systemConfigx.TLSPrivateKeyFilepath,
		)), newPublicHandler(maintenanceMux))
		startup.start(
			resolveListenMode(
				useAutocert,
				systemConfigx.TLSCertFilepath,
				systemConfigx.TLSPrivateKeyFilepath,
			),
			systemConfigx.TLSCertFilepath,
			systemConfigx.TLSPrivateKeyFilepath,
			manager,
		)

		select {
		case <-unlocked:
			// Keep serving maintenance during initialization and wrapper route registration.
			return startup, nil
		case err := <-startup.done:
			return startup, fmt.Errorf("maintenance server stopped before unlock: %w", err)
		}
	}

	identityBytes := systemConfigx.X25519Identity
	if len(identityBytes) == 0 {
		// TODO init or maintenance mode?
		log.Fatalln("no identity")
	}

	x25519Identity, err := age.ParseX25519Identity(string(identityBytes))
	if err != nil {
		log.Fatalln(err, "could not parse identity")
	}

	encryptor.NilableX25519MainIdentity = x25519Identity
	return nil, nil
}

func (qq *Server) applyOverrideDBConfigAfterIdentity(ctx context.Context, mainDB *sqlx.MainDB, overrideDBConfig bool) {
	if !overrideDBConfig {
		return
	}

	// TLS config is processed above because required earlier;
	// It's important that this is after encryptor.NilableX25519MainIdentity
	// is set

	updateQuery := mainDB.ReadWriteConn.SystemConfig.Query().FirstX(ctx).Update()

	if val, set := os.LookupEnv("SIMPLEDMS_S3_ENDPOINT"); set {
		updateQuery.SetS3Endpoint(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_S3_ACCESS_KEY_ID"); set {
		updateQuery.SetS3AccessKeyID(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_S3_SECRET_ACCESS_KEY"); set {
		updateQuery.SetS3SecretAccessKey(entx.NewEncryptedString(val))
	}
	if val, set := os.LookupEnv("SIMPLEDMS_S3_BUCKET_NAME"); set {
		updateQuery.SetS3BucketName(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_S3_USE_SSL"); set {
		updateQuery.SetS3UseSsl(val == "true")
	}

	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_HOST"); set {
		updateQuery.SetMailerHost(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_PORT"); set {
		mailerPort, err := parseMailerPort(val)
		if err != nil {
			log.Fatalln(err)
		}
		updateQuery.SetMailerPort(mailerPort)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_USERNAME"); set {
		updateQuery.SetMailerUsername(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_PASSWORD"); set {
		updateQuery.SetMailerPassword(entx.NewEncryptedString(val))
	}
	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_FROM"); set {
		updateQuery.SetMailerFrom(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_INSECURE_SKIP_VERIFY"); set {
		updateQuery.SetMailerInsecureSkipVerify(val == "true")
	}
	if val, set := os.LookupEnv("SIMPLEDMS_MAILER_USE_IMPLICIT_SSL_TLS"); set {
		updateQuery.SetMailerUseImplicitSslTLS(val == "true")
	}

	if val, set := os.LookupEnv("SIMPLEDMS_TURNSTILE_SITE_KEY"); set {
		updateQuery.SetTurnstileSiteKey(strings.TrimSpace(val))
	}
	if val, set := os.LookupEnv("SIMPLEDMS_TURNSTILE_SECRET"); set {
		updateQuery.SetTurnstileSecret(entx.NewEncryptedString(strings.TrimSpace(val)))
	}

	if val, set := os.LookupEnv("SIMPLEDMS_OCR_TIKA_URL"); set {
		updateQuery.SetOcrTikaURL(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_OCR_XBERG_URL"); set {
		updateQuery.SetOcrXbergURL(val)
	}
	if val, set := os.LookupEnv("SIMPLEDMS_GOTENBERG_URL"); set {
		updateQuery.SetGotenbergURL(val)
	}

	if val, set := os.LookupEnv("SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB"); set {
		maxUploadSizeMib, err := parseMaxUploadSizeMib(val)
		if err != nil {
			log.Fatalln(err)
		}

		updateQuery.SetMaxUploadSizeMib(maxUploadSizeMib)
	}

	if val, set := os.LookupEnv(ocrutil.MaxFileSizeMiBEnvVar); set {
		limit := ocrutil.DefaultMaxFileSizeMiB
		parsed, err := strconv.ParseInt(val, 10, 64)
		if err != nil || parsed <= 0 {
			log.Println("invalid OCR max file size MiB env var, using default")
		} else {
			limit = parsed
		}
		updateQuery.SetOcrMaxFileSizeMib(limit)
	}

	updateQuery.SaveX(ctx)
}

func (qq *Server) loadRuntimeSystemConfig(ctx context.Context, mainDB *sqlx.MainDB) (*entmain.SystemConfig, *systemconfigmodel.SystemConfig) {
	allowInsecureCookies := false
	allowInsecureCookiesStr := os.Getenv("SIMPLEDMS_ALLOW_INSECURE_COOKIES")
	if allowInsecureCookiesStr != "" {
		allowInsecureCookiesx, err := strconv.ParseBool(allowInsecureCookiesStr)
		if err != nil {
			log.Fatalln(err)
		}
		allowInsecureCookies = allowInsecureCookiesx
	}

	publicOrigin := strings.TrimSpace(os.Getenv("SIMPLEDMS_PUBLIC_ORIGIN"))
	webauthnRPID := strings.TrimSpace(os.Getenv("SIMPLEDMS_WEBAUTHN_RP_ID"))
	webauthnRPName := strings.TrimSpace(os.Getenv("SIMPLEDMS_WEBAUTHN_RP_NAME"))

	// TODO FirstX okay?
	systemConfigx := mainDB.ReadOnlyConn.SystemConfig.Query().FirstX(ctx)
	ocrutil.SetMaxFileSizeMiB(systemConfigx.OcrMaxFileSizeMib)

	systemConfig := systemconfigmodel.NewSystemConfig(
		systemConfigx,
		qq.isSaaSModeEnabled,
		qq.commercialLicenseEnabled,
		allowInsecureCookies,
		publicOrigin,
		webauthnRPID,
		webauthnRPName,
	)

	return systemConfigx, systemConfig
}

func (qq *Server) newInfra(
	renderer *ui.Renderer,
	systemConfig *systemconfigmodel.SystemConfig,
) (*common.Infra, *minio.Client, error) {
	fileRepo := common.NewFileRepository()
	minioClient, err := qq.newMinioClient(systemConfig.S3())
	if err != nil {
		return nil, nil, err
	}
	fileSystem := filesystem.NewFileSystem() //nolint:staticcheck // S3FileSystem requires the folder adapter.

	/*
		indexer := internal.NewFileIndexer(client, infra)
		go func() {
			pwd, err := os.Getwd()
			if err != nil {
				log.Fatalln(err)
			}
			indexer.Index(context.Background(), pwd)
		}()
	*/

	disableFileEncryption := false
	disableFileEncryptionStr := os.Getenv("SIMPLEDMS_DISABLE_FILE_ENCRYPTION")
	if disableFileEncryptionStr != "" {
		disableFileEncryptionx, err := strconv.ParseBool(disableFileEncryptionStr)
		if err != nil {
			log.Fatalln(err)
		}
		disableFileEncryption = disableFileEncryptionx
	}

	infra := common.NewInfra(
		renderer,
		qq.metaPath,
		filesystem.NewS3FileSystem(
			minioClient,
			systemConfig.S3().S3BucketName,
			fileSystem,
			disableFileEncryption,
			filesystem.NewStorageQuota(qq.isSaaSModeEnabled),
		),
		fileRepo,
		pluginx.NewRegistry(),
		systemConfig,
	)

	return infra, minioClient, nil
}

func (qq *Server) registerCoreRoutes(
	router *Router,
	actions *action.Actions,
	downloadHandler *download.Download,
	previewDownloadHandler *download.Preview,
	trashDownloadHandler *trashaction.Download,
) {
	// concept:
	// rpc style API;
	// use GET for all read requests and POST for all write requests?
	// restful for default CRUD on main resource? falls apart quickly, see AddConsumption

	router.registerSignInPage(actions.Auth.SignInPage.Handler)
	router.RegisterOrganizationSignInPage(
		route2.OrganizationSignInPageRoute(),
		actions.Auth.OrganizationSignInPage.Handler,
	)

	// TODO find a better way to handle paths
	// TODO in TTx or not necessary because read only?
	router.RegisterPage(route2.DashboardRoute(), actions.Dashboard.DashboardPage.Handler)
	router.RegisterPage(route2.AccountRoute(), actions.Dashboard.AccountPage.Handler)
	router.RegisterPage(route2.MCPCredentialsRoute(), actions.Dashboard.MCPCredentialsPage.Handler)
	router.RegisterPage(
		route2.WebDAVCredentialsRoute(),
		actions.Dashboard.WebDAVCredentialsPage.Handler,
	)
	router.RegisterPage(route2.SystemRoute(), actions.Dashboard.SystemStatusPage.Handler)
	router.RegisterPage(route2.SystemSettingsRoute(), actions.Dashboard.SystemSettingsPage.Handler)
	router.RegisterPage(route2.OrganizationSettingsRoute(), actions.Dashboard.OrganizationSettingsPage.Handler)
	router.RegisterPage(route2.OrganizationUsageRoute(), actions.Dashboard.OrganizationUsagePage.Handler)
	router.RegisterPage(route2.StaticPageRoute(), actions.StaticPage.StaticPage.Handler)
	// StaticPageRoute has a wildcard; only the about page is public
	router.allowPublicPath(route2.AboutPage())

	router.RegisterPage(route2.BrowseRoute(false), actions.Browse.BrowsePage.Handler)
	router.RegisterPage(route2.BrowseRoute(true), actions.Browse.BrowsePage.Handler)
	router.RegisterPage(route2.BrowseRouteWithSelection(), actions.Browse.BrowseWithSelectionPage.Handler)
	// router.RegisterPage(route.BrowseRouteWithSelection(false), pages.BrowseWithSelection.Handler)

	router.RegisterPage(route2.InboxRoute(false, false), actions.Inbox.InboxRootPage.Handler)
	router.RegisterPage(route2.InboxRoute(true, false), actions.Inbox.InboxWithSelectionPage.Handler)
	// for use with PWA share target
	// router.RegisterPage(route.InboxRoute(false, true), pages.Inbox.Handler)

	router.RegisterPage(route2.TrashRoute(), actions.Trash.TrashRootPage.Handler)
	router.RegisterPage(route2.TrashRouteWithSelection(), actions.Trash.TrashWithSelectionPage.Handler)

	router.RegisterPage(route2.SpacesRoute(), actions.Dashboard.OrganizationPage.Handler)

	router.RegisterPage(route2.ManageDocumentTypesRoute(), actions.DocumentType.ManageDocumentTypesPage.Handler)
	router.RegisterPage(route2.ManageDocumentTypesRouteWithSelection(), actions.DocumentType.ManageDocumentTypesPage.Handler)

	router.RegisterPage(route2.ManageTagsRoute(), actions.ManageTags.ManageTagsPage.Handler)
	// router.RegisterPage(route.ManageTagsRouteWithSelection(), actions.Tagging.ManageTagsPage.Handler)

	router.RegisterPage(route2.PropertiesRoute(), actions.Property.PropertiesPage.Handler)
	router.RegisterPage(route2.ManageUsersOfSpaceRoute(), actions.ManageSpaceUsers.ManageUsersOfSpacePage.Handler)
	router.RegisterPage(route2.ManageUsersOfTenantRoute(), actions.ManageTenantUsers.ManageUsersOfTenantPage.Handler)

	router.RegisterPage(route2.SelectSpaceRoute(false), actions.OpenFile.SelectSpacePage.Handler)
	router.RegisterPage(route2.SelectSpaceRoute(true), actions.OpenFile.SelectSpacePage.Handler)
	router.RegisterPage(route2.FromURLRoute(), actions.OpenFile.UploadFromURLPage.Handler)

	// router.RegisterPage(route.FindRoute(false), actions.Find.Page.Handler)
	// router.RegisterPage(route.FindRoute(true), actions.Find.PageWithSelection.Handler)

	router.RegisterPage(route2.DownloadRoute(), downloadHandler.Handler)
	router.RegisterPage(route2.PreviewPDFRoute(), previewDownloadHandler.PDFInlineHandler)
	router.RegisterPage(route2.PreviewPDFDownloadRoute(), previewDownloadHandler.PDFDownloadHandler)
	router.RegisterPage(route2.OriginalSourceRoute(), previewDownloadHandler.OriginalSourceHandler)
	router.RegisterPage(route2.TrashDownloadRoute(), trashDownloadHandler.Handler)

	router.RegisterActions(actions)
}

func (qq *Server) migrateTenantDatabases(ctx context.Context, mainDB *sqlx.MainDB, tenantDBs *tenantdbs.TenantDBs) {
	tenantsInMaintenanceMode := mainDB.ReadOnlyConn.Tenant.Query().Where(
		tenant.DeletedAtIsNil(),
		tenant.InitializedAtNotNil(),
		tenant.MaintenanceModeEnabledAtNotNil(),
	).CountX(ctx)
	if tenantsInMaintenanceMode > 0 {
		// TODO abort??
		msg := `

WARNING 
there are tenants in maintenance mode;
the database migrations won't run for them; 
this must be fixed manually;
END WARNING
`
		if qq.devMode {
			log.Fatalln(msg)
		}
		log.Println(msg)
	}

	// migrate all existing tenants to the newest db version
	tenantsToMigrate := mainDB.ReadWriteConn.Tenant.Query().Where(
		tenant.DeletedAtIsNil(),
		tenant.InitializedAtNotNil(),
		tenant.MaintenanceModeEnabledAtIsNil(),
	).AllX(ctx)

	for _, tenantx := range tenantsToMigrate {
		tenantm := tenant2.NewTenant(tenantx)
		tenantDB, found := tenantDBs.Load(tenantm.Data.ID)
		if !found {
			log.Println("tenant DB not found, skipping tenant database migration")
			continue
		}

		// FIXME enable only if migration is required... version can be read with migx.Version()
		tenantx.Update().SetMaintenanceModeEnabledAt(time.Now()).ExecX(ctx)

		err := tenantm.ExecuteDBMigrations(qq.devMode, qq.metaPath, qq.migrationsTenantFS, tenantDB)
		if err != nil {
			// TODO make this more robust, maybe continue and deactivate tenant till restart or fixed
			log.Println(err, "; tenant is in maintenance mode now, must be fixed manually")
			continue
		}

		tenantx.Update().ClearMaintenanceModeEnabledAt().ExecX(ctx)
	}
}

func (qq *Server) startScheduler(
	infra *common.Infra,
	mainDB *sqlx.MainDB,
	tenantDBs *tenantdbs.TenantDBs,
	minioClient *minio.Client,
	systemConfig *systemconfigmodel.SystemConfig,
	rawSystemConfig *entmain.SystemConfig,
) {
	var tikaClientNilable *tika.Client
	if rawSystemConfig.OcrTikaURL != "" {
		tikaClientNilable = tika.NewDefaultClient(rawSystemConfig.OcrTikaURL)
	}

	var xbergClientNilable *xberg.XbergClient
	var err error
	xbergURL := strings.TrimSpace(rawSystemConfig.OcrXbergURL)
	if xbergURL != "" {
		xbergClientNilable, err = xberg.NewXbergClient(xbergURL)
		if err != nil {
			log.Println(err, "; Xberg OCR disabled")
			xbergClientNilable = nil
		}
	}

	var gotenbergClientNilable *gotenberg.GotenbergClient
	gotenbergURL := strings.TrimSpace(rawSystemConfig.GotenbergURL)
	if gotenbergURL == "" {
		log.Println("Gotenberg URL is not configured; PDF preview conversion disabled")
	} else {
		gotenbergClientNilable, err = gotenberg.NewGotenbergClient(gotenbergURL)
		if err != nil {
			log.Println(err, "; PDF preview conversion disabled")
			gotenbergClientNilable = nil
		}
	}

	schedulerx := scheduler.NewScheduler(
		infra,
		mainDB,
		tenantDBs,
		minioClient,
		systemConfig.S3().S3BucketName,
		tikaClientNilable,
		xbergClientNilable,
		gotenbergClientNilable,
	)
	schedulerx.Run(qq.devMode, qq.metaPath, qq.migrationsTenantFS)
}

// newMinioClient connects to the S3 storage, the only storage backend, and creates the
// bucket if it does not exist yet.
func (qq *Server) newMinioClient(config *appmodel.S3Config) (*minio.Client, error) {
	if config.S3Endpoint == "" {
		// the endpoint is copied from SIMPLEDMS_S3_ENDPOINT on first boot and later read
		// from the database
		return nil, errors.New("no storage endpoint configured: S3 storage is required, " +
			"set SIMPLEDMS_S3_ENDPOINT (with SIMPLEDMS_OVERRIDE_DB_CONFIG=true after first boot)")
	}

	client, err := minio.New(
		config.S3Endpoint,
		&minio.Options{
			Creds: credentials.NewStaticV4(
				config.S3AccessKeyID,
				config.S3SecretAccessKey,
				"",
			),
			Secure: config.S3UseSSL,
			// TODO add region?
		})
	if err != nil {
		return nil, fmt.Errorf("create storage client: %w", err)
	}

	if config.S3BucketName == "" {
		return nil, errors.New("no storage bucket configured")
	}

	exists, err := client.BucketExists(context.Background(), config.S3BucketName)
	if err != nil {
		return nil, fmt.Errorf("check storage bucket: %w", err)
	}
	if exists {
		return client, nil
	}

	err = client.MakeBucket(context.Background(), config.S3BucketName, minio.MakeBucketOptions{})
	if err != nil {
		return nil, fmt.Errorf("create storage bucket: %w", err)
	}

	return client, nil
}

func (qq *Server) initInitialUser(
	ctx context.Context,
	mainDB *sqlx.MainDB,
	initialAccountEmail string,
	initialTemporaryPassword string,
	initialTenantName string,
) error {
	createInitialUserTx, err := mainDB.Tx(ctx, false)
	if err != nil {
		log.Println(err)
		return err
	}
	defer func() {
		if err != nil {
			log.Println(err)
			erry := createInitialUserTx.Rollback()
			if erry != nil {
				log.Fatalln(erry)
			}
		}
	}()

	visitorCtx := ctxx.NewVisitorContext(
		ctx,
		createInitialUserTx,
		i18n.NewI18n(),
		// TODO are there better defaults? or provide config?
		"en",
		false,
		false,
		qq.commercialLicenseEnabled,
	)

	skipSendingMail := initialTemporaryPassword != ""
	initialSignInURL := strings.TrimSpace(os.Getenv("SIMPLEDMS_PUBLIC_ORIGIN"))
	if initialSignInURL != "" {
		initialSignInURL = strings.TrimRight(initialSignInURL, "/") + "/"
	}

	initialAccount, err := signupmodel.NewSignUpService().SignUp(
		visitorCtx,
		initialAccountEmail,
		initialTenantName,
		"",
		"",
		country.Unknown,
		language.Unknown,
		false,
		skipSendingMail,
		initialSignInURL,
	)
	if err != nil {
		log.Println(err)
		return err
	}

	err = initialAccount.Data.Update().SetRole(mainrole.Admin).Exec(ctx)
	if err != nil {
		log.Println(err)
		return err
	}

	if initialTemporaryPassword != "" {
		_, err = initialAccount.SetTemporaryPassword(visitorCtx, initialTemporaryPassword)
		if err != nil {
			log.Println(err)
			return err
		}
		log.Println("the initial temporary password you provided was set")
	} else {
		log.Println("the initial temporary password was generated and sent to the provided mail address")
	}

	err = createInitialUserTx.Commit()
	if err != nil {
		log.Println(err)
		return err
	}

	return nil
}

func (qq *Server) port(useAutocert bool, tlsCertFilepath, tlsPrivateKeyFilepath string) int {
	if qq.unsafePort > 0 {
		return qq.unsafePort
	}
	if useAutocert || (tlsCertFilepath != "" && tlsPrivateKeyFilepath != "") {
		return 443
	}
	return 80
}
