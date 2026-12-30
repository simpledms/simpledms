package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/marcobeierer/structs"
	"github.com/mattn/go-sqlite3"

	"github.com/simpledms/simpledms/action/auth"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/execution"
	"github.com/simpledms/simpledms/common/tenantdbs"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/model/main/sso"
	tenantaccessmodel "github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/server/mcp"
	"github.com/simpledms/simpledms/server/webdav"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type (
	handlerFn  func(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error
	Actionable interface {
		Route() string
		Endpoint() string
		FormRoute() string
		TxPolicy() actionx.TxPolicy
		AllowInSetupSession() bool
		IsPublic() bool
		// Handler(httpx.ResponseWriter, *httpx.Request, *ent.Tx) error
		Handler(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error
	}
)

type FormActionable interface {
	// not always implemented
	//
	// usually you don't want to overwrite the default implementation in util.FormHelper
	// and create a separate form action instead
	FormHandler(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error
}

var (
	tenantIDRegex = regexp.MustCompile(`/org/(?P<id>[a-z0-9]+)`)
	spaceIDRegex  = regexp.MustCompile(`/space/(?P<id>[a-z0-9]+)`)
)

const unexpectedErrorMessage = "Something went wrong. Please try again."

const missingItemMessage = "This item does not exist or was deleted."

// signOutPath works even if the identity provider does not confirm the session.
const signOutPath = "/-/auth/sign-out-cmd"

type Router struct {
	*http.ServeMux
	mainDB *sqlx.MainDB
	// TODO if performance problems are observed, dbs can be closed when not needed for some time
	//		should be implementable with go-cache
	tenantDBs                *tenantdbs.TenantDBs
	infra                    *common.Infra
	setupSessionAllowedPaths map[string]bool
	// exact paths reachable without being signed in
	publicPaths map[string]bool
	// public paths for visitors only; signed-in users are redirected to the dashboard
	visitorOnlyPaths map[string]bool
	// like visitorOnlyPaths, but for whole patterns, because paths with wildcards have no exact match
	visitorOnlyPatterns map[string]bool
	i18n                *i18n.I18n
	trustedProxies      []netip.Prefix
}

func NewRouter(
	mainDB *sqlx.MainDB,
	tenantDBs *tenantdbs.TenantDBs,
	infra *common.Infra,
	devMode bool,
	i18n *i18n.I18n,
	trustedProxies []netip.Prefix,
) *Router {
	router := &Router{
		ServeMux:                 http.NewServeMux(),
		mainDB:                   mainDB,
		tenantDBs:                tenantDBs,
		infra:                    infra,
		setupSessionAllowedPaths: map[string]bool{},
		publicPaths:              map[string]bool{},
		visitorOnlyPaths:         map[string]bool{},
		visitorOnlyPatterns:      map[string]bool{},
		i18n:                     i18n,
		trustedProxies:           trustedProxies,
	}

	if path := os.Getenv("SIMPLEDMS_PPROF_PATH"); path != "" {
		handler, err := NewPprofHandler(router, path)
		if err != nil {
			log.Println(err)
		} else {
			router.Handle("/"+path+"/debug/pprof/", handler)
		}
	}

	router.Handle(webdav.Pattern, webdav.NewHandler(webdav.Config{
		MainDB:         mainDB,
		TenantDBs:      tenantDBs,
		Infra:          infra,
		DevMode:        devMode,
		I18n:           i18n,
		TrustedProxies: trustedProxies,
	}))
	newSSOHandler(router).register()
	router.allowSetupSessionPath(route2.Dashboard())
	router.Handle("/mcp", mcp.NewHandler(mcp.Config{
		MainDB:         mainDB,
		TenantDBs:      tenantDBs,
		Infra:          infra,
		I18n:           i18n,
		DevMode:        devMode,
		TrustedProxies: trustedProxies,
	}))

	return router
}

func (qq *Router) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	isHTTPS := req.TLS != nil
	if strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https") &&
		qq.isTrustedProxy(req.RemoteAddr) {
		req = req.Clone(req.Context())
		req.URL.Scheme = "https"
		isHTTPS = true
	}
	if isHTTPS {
		// Browsers ignore HSTS over plain HTTP, so it is only sent when the browser's
		// connection is HTTPS: terminated here or reported by a trusted proxy.
		rw.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	// Rate limits keyed on a reverse proxy address would be shared by all clients.
	if clientIP, ok := httpx.ClientIPThroughTrustedProxies(req, qq.trustedProxies); ok {
		req = httpx.WithClientIP(req, clientIP)
	}
	qq.ServeMux.ServeHTTP(rw, req)
}

func (qq *Router) isTrustedProxy(remoteAddr string) bool {
	addrPort, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return false
	}
	for _, prefix := range qq.trustedProxies {
		if prefix.Contains(addrPort.Addr()) {
			return true
		}
	}
	return false
}

func (qq *Router) RegisterPage(pattern string, handlerFn handlerFn) {
	qq.HandleFunc(pattern, qq.wrapTx(handlerFn, true))
}

// registerSignInPage registers the sign-in page at `/` for signed-out visitors.
func (qq *Router) registerSignInPage(handlerFn handlerFn) {
	qq.allowVisitorOnlyPath("/")
	// workaround to prevent route conflict between `GET /` and `/webdav/`
	qq.HandleFunc("/", func(rw http.ResponseWriter, req *http.Request) {
		if req.Method == "GET" && req.URL.Path == "/" {
			qq.wrapTx(handlerFn, true)(rw, req)
			return
		}
		qq.handleNotFound(rw, req)
	})
}

func (qq *Router) handleNotFound(rw http.ResponseWriter, req *http.Request) {
	if !isPageVisit(req) {
		rw.WriteHeader(http.StatusNotFound)
		return
	}
	mainTx, err := qq.mainDB.Tx(req.Context(), true)
	if err != nil {
		log.Println(err)
		rw.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer rollbackResponseTransaction(mainTx)
	qq.renderError(
		httpx.NewResponseWriter(rw),
		httpx.NewRequest(req),
		qq.newVisitorContext(req, mainTx),
		http.StatusNotFound,
		"Page not found.",
	)
}

// RegisterPublicPage registers a page that is reachable with and without being signed in.
func (qq *Router) RegisterPublicPage(pattern string, handlerFn handlerFn) {
	qq.allowPublicPath(pathFromPattern(pattern))
	qq.RegisterPage(pattern, handlerFn)
}

// RegisterVisitorOnlyPage registers a page for signed-out visitors, for example a sign-up page.
// Signed-in users are redirected to the dashboard.
func (qq *Router) RegisterVisitorOnlyPage(pattern string, handlerFn handlerFn) {
	qq.allowVisitorOnlyPath(pathFromPattern(pattern))
	qq.RegisterPage(pattern, handlerFn)
}

// RegisterOrganizationSignInPage registers the sign-in page of organizations with SSO. The server
// of simpledms-saas replaces the core's page with a pattern that names the method, thus is more
// specific.
func (qq *Router) RegisterOrganizationSignInPage(pattern string, handlerFn handlerFn) {
	qq.visitorOnlyPatterns[pattern] = true
	qq.RegisterPage(pattern, handlerFn)
}

func (qq *Router) RegisterActions(actions any) {
	for _, field := range structs.Fields(actions) {
		if actionx, ok := field.Value().(Actionable); ok {
			qq.RegisterAction(actionx)
			log.Println("Registered action", field.Name())
		} else if field.Tag("actions") != "" {
			qq.RegisterActions(field.Value())
		} else {
			// could for example be ListDir, which is just used as partial
			// TODO should that be refactored?
			log.Println("Field is not Actionable", field.Name())
		}
	}
}

func (qq *Router) RegisterAction(
	action Actionable,
) {
	// wrapCommand is also necessary when readOnly because there are read only commands that
	// just manipulate the state, for example ToggleDocumentTypeFilter
	if action.TxPolicy() == actionx.TxPolicyManual {
		qq.HandleFunc(action.Route(), qq.wrapManualTx(qq.wrapCommand(action.Handler)))
	} else if cmd, ok := action.(autil.WritePreparer); ok && action.TxPolicy() == actionx.TxPolicyReadWrite {
		qq.HandleFunc(action.Route(), qq.wrapRequest(nil, false, cmd))
	} else {
		isReadOnly := action.TxPolicy() == actionx.TxPolicyReadOnly
		qq.HandleFunc(action.Route(), qq.wrapTx(qq.wrapCommand(action.Handler), isReadOnly))
	}

	if action.AllowInSetupSession() {
		qq.allowSetupSessionPath(action.Endpoint())
		if action.FormRoute() != "" {
			qq.allowSetupSessionPath(setupSessionPathFromRoute(action.FormRoute()))
		}
	}
	if action.IsPublic() {
		qq.allowPublicPath(action.Endpoint())
	}

	if actionWithForm, ok := action.(FormActionable); ok {
		if action.FormRoute() == "" {
			panic("form route is required, main route was " + action.Route())
		}
		qq.HandleFunc(action.FormRoute(), qq.wrapTx(actionWithForm.FormHandler, true))
		if action.IsPublic() {
			qq.allowPublicPath(pathFromPattern(action.FormRoute()))
		}
	}
}

func (qq *Router) wrapCommand(handlerFn handlerFn) handlerFn {
	return func(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
		err := handlerFn(rw, req, ctx)
		if err != nil {
			return err
		}
		// Explicit query/one-time-result responses have already consumed their feedback.
		// Rendering an empty queue would overwrite their swap mode.
		if rw.HasDataWritten() {
			return nil
		}
		err = qq.infra.Renderer().Render(rw, ctx)
		if err != nil {
			log.Println(err)
			return err
		}
		return nil
	}
}

// wrapTx streams read-only responses. Write responses are buffered until both transactions are
// committed, so a rollback or commit failure never releases success events or feedback.
//
// TODO is this the best place?
func (qq *Router) wrapTx(handlerFn handlerFn, isReadOnly bool) http.HandlerFunc {
	return qq.wrapRequest(handlerFn, isReadOnly, nil)
}

func (qq *Router) wrapRequest(handler handlerFn, isReadOnly bool, prepare autil.WritePreparer) http.HandlerFunc {
	return func(rw http.ResponseWriter, req *http.Request) {
		handlerFn := handler
		readPhase := isReadOnly || prepare != nil
		/*
			//redirect doesn't make sense, should be resposibility of admin to configure domains correctly
			if redirectURL, shouldRedirect := qq.canonicalRedirectURL(req); shouldRedirect {
				http.Redirect(rw, req, redirectURL, http.StatusTemporaryRedirect)
				return
			}
		*/

		// There is only one write transaction for all organizations. Waiting for a slow or broken
		// connection while holding it would block everybody. Uploads manage their own transactions.
		if !bufferRequestBody(rw, req) {
			return
		}

		mainTx, err := qq.mainDB.Tx(req.Context(), readPhase)
		if err != nil {
			log.Println(err)
			rw.WriteHeader(http.StatusInternalServerError)
			return
		}

		var nilableTenantTx *enttenant.Tx

		response := http.ResponseWriter(rw)
		var buffered *transactionResponse
		if !isReadOnly {
			buffered = newTransactionResponse()
			response = buffered
			defer func() {
				rollbackRequestTransactions(mainTx, nilableTenantTx)
			}()
		}
		rwx := httpx.NewResponseWriter(response)
		errorRW := rwx
		if buffered != nil {
			errorRW = httpx.NewResponseWriter(rw)
		}
		reqx := httpx.NewRequest(req)
		visitorCtx := qq.newVisitorContext(req, mainTx)

		defer func() {
			// tested and works
			if r := recover(); r != nil {
				if r == http.ErrAbortHandler {
					// Streaming handlers abort after the response has started, so that clients
					// discard it instead of receiving an appended error page; see recoveryHandler.
					rollbackRequestTransactions(mainTx, nilableTenantTx)
					panic(r)
				}
				qq.logRecoveredPanic(reqx.Request, r)

				// cannot use errors.As because r is `any` not `error`
				// TODO added on 2 April 2025, not sure if it makes sense...
				if err, isErr := r.(error); isErr {
					qq.handleError(
						errorRW,
						reqx,
						visitorCtx,
						err,
						mainTx,
						nilableTenantTx,
					)
					return
				}

				qq.handleError(
					errorRW,
					reqx,
					visitorCtx,
					errors.New("internal error, please contact support"),
					mainTx,
					nilableTenantTx,
				)
				return
			}
		}()

		// Assigns the nilableTenantTx declared above (same scope), so the deferred rollback and
		// panic handler see it.
		ctx, nilableTenantTx, isRedirected, err := qq.context(rwx, reqx, mainTx, visitorCtx, readPhase, isReadOnly)
		if prepare != nil && err == nil && !isRedirected {
			write, prepareErr := prepare.PrepareWrite(rwx, reqx, ctx)
			if prepareErr != nil {
				qq.handleError(errorRW, reqx, ctx, prepareErr, mainTx, nilableTenantTx)
				return
			}
			if !qq.commitRequestTransactions(errorRW, mainTx, nilableTenantTx) {
				return
			}
			nilableTenantTx = nil
			tx, beginErr := qq.mainDB.Tx(req.Context(), false)
			if beginErr != nil {
				log.Println(beginErr)
				rw.WriteHeader(http.StatusInternalServerError)
				return
			}
			mainTx = tx
			// Discard any cookies from the read snapshot. Only the final authorization counts.
			buffered = newTransactionResponse()
			rwx = httpx.NewResponseWriter(buffered)
			visitorCtx = qq.newVisitorContext(req, mainTx)
			ctx, nilableTenantTx, isRedirected, err = qq.context(rwx, reqx, mainTx, visitorCtx, false, false)
			handlerFn = qq.wrapCommand(write)
		}
		if err != nil {
			log.Println(err)
			qq.handleError(errorRW, reqx, visitorCtx, err, mainTx, nilableTenantTx)
			return
		}
		if isRedirected {
			rollbackRequestTransactions(mainTx, nilableTenantTx)
			if buffered != nil {
				buffered.flush(rw)
			}
			return
		}

		err = handlerFn(rwx, reqx, ctx)
		if err != nil {
			log.Println(err)
			qq.handleError(errorRW, reqx, ctx, err, mainTx, nilableTenantTx)
			return
		}

		/*
			seems not to work, also difficult to find best location
			may not be necessary on errors, but status header is already written when reaching this location...

			if reqx.Header.Get("X-Refresh-Page") != "" {
				rwx.Header().Set("HX-Refresh", "true")
			}
		*/

		if buffered == nil {
			// There is nothing to commit. A handler can end the transactions itself, so that a long
			// download does not keep a database connection from other requests.
			rollbackRequestTransactions(mainTx, nilableTenantTx)
			return
		}
		if !qq.commitRequestTransactions(errorRW, mainTx, nilableTenantTx) {
			return
		}
		buffered.flush(rw)
	}
}

func (qq *Router) wrapManualTx(handlerFn handlerFn) http.HandlerFunc {
	return func(rw http.ResponseWriter, req *http.Request) {
		mainTx, err := qq.mainDB.Tx(req.Context(), true)
		if err != nil {
			log.Println(err)
			rw.WriteHeader(http.StatusInternalServerError)
			return
		}

		var nilableTenantTx *enttenant.Tx
		rwx := httpx.NewResponseWriter(rw)
		reqx := httpx.NewRequest(req)
		visitorCtx := qq.newVisitorContext(req, mainTx)
		transactionsOpen := true
		errorRW := rwx

		defer func() {
			qq.handleManualTxPanic(
				errorRW,
				reqx,
				visitorCtx,
				mainTx,
				nilableTenantTx,
				transactionsOpen,
				recover(),
			)
		}()

		// Assigns the nilableTenantTx declared above (same scope) for the deferred panic handler.
		ctx, nilableTenantTx, isRedirected, err := qq.context(rwx, reqx, mainTx, visitorCtx, true, false)
		if err != nil {
			log.Println(err)
			qq.handleError(rwx, reqx, visitorCtx, err, mainTx, nilableTenantTx)
			return
		}
		if isRedirected {
			rollbackRequestTransactions(mainTx, nilableTenantTx)
			return
		}

		if !qq.commitRequestTransactions(rwx, mainTx, nilableTenantTx) {
			return
		}
		transactionsOpen = false
		// Manual handlers commit their own writes. Buffer their bounded result too:
		// an error after queuing feedback must discard it, not announce success.
		buffered := newTransactionResponse()
		rwx = httpx.NewResponseWriter(buffered)

		if err := handlerFn(rwx, reqx, ctx); err != nil {
			log.Println(err)
			// Persistence may finish after the client disconnects. Authorization
			// transactions are already closed; there is no response left to render.
			if requestErr := req.Context().Err(); requestErr != nil && errors.Is(err, requestErr) {
				return
			}
			qq.handleManualError(errorRW, reqx, ctx, err)
			return
		}
		buffered.flush(rw)
	}
}

func (qq *Router) newVisitorContext(req *http.Request, mainTx *entmain.Tx) *ctxx.VisitorContext {
	visitorCtx := ctxx.NewVisitorContext(
		req.Context(),
		mainTx,
		qq.i18n,
		req.Header.Get("Accept-Language"),
		clientTimeZone(req),
		req.Header.Get("HX-Request") != "",
		isTWARequest(req),
		qq.infra.SystemConfig().CommercialLicenseEnabled(),
	)
	visitorCtx.HTMXTriggerID = req.Header.Get("HX-Trigger")
	visitorCtx.HTMXTargetID = req.Header.Get("HX-Target")
	return visitorCtx
}

func rollbackRequestTransactions(mainTx *entmain.Tx, nilableTenantTx *enttenant.Tx) {
	rollbackResponseTransaction(mainTx)
	if nilableTenantTx != nil {
		rollbackResponseTransaction(nilableTenantTx)
	}
}

func (qq *Router) commitRequestTransactions(
	rw httpx.ResponseWriter,
	mainTx *entmain.Tx,
	nilableTenantTx *enttenant.Tx,
) bool {
	if err := mainTx.Commit(); err != nil {
		log.Println(err)
		rw.WriteHeader(http.StatusInternalServerError)
		return false
	}
	if nilableTenantTx != nil {
		if err := nilableTenantTx.Commit(); err != nil {
			log.Println(err)
			rw.WriteHeader(http.StatusInternalServerError)
			return false
		}
	}
	return true
}

func (qq *Router) handleManualTxPanic(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	mainTx *entmain.Tx,
	nilableTenantTx *enttenant.Tx,
	transactionsOpen bool,
	recovered any,
) {
	if recovered == nil {
		return
	}
	qq.logRecoveredPanic(req.Request, recovered)
	err, ok := recovered.(error)
	if !ok {
		err = errors.New("internal error, please contact support")
	}
	if transactionsOpen {
		qq.handleError(rw, req, ctx, err, mainTx, nilableTenantTx)
		return
	}
	qq.handleManualError(rw, req, ctx, err)
}

func (qq *Router) handleManualError(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	err error,
) {
	var httpErr *e.HTTPError
	if errors.As(err, &httpErr) {
		qq.renderError(
			rw, req, ctx, httpErr.StatusCode(), httpErr.MessageFormat(), httpErr.MessageArgs()...,
		)
	} else if isMissingItemError(err) {
		qq.renderError(rw, req, ctx, http.StatusNotFound, missingItemMessage)
	} else {
		log.Printf("request failed: %T", err)
		qq.renderError(rw, req, ctx, http.StatusInternalServerError, unexpectedErrorMessage)
	}
}

// isMissingItemError reports whether a query found nothing, for example because somebody deleted
// the item while a page with it was still open.
func isMissingItemError(err error) bool {
	return entmain.IsNotFound(err) || enttenant.IsNotFound(err)
}

// renderError shows the message as snackbar on the current page, or as a page of its own if the
// browser opens the URL directly and has no page that could show a snackbar.
func (qq *Router) renderError(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	statusCode int,
	messageFormat string,
	messageArgs ...any,
) {
	if isPageVisit(req.Request) {
		// Set explicitly because the header is written before the content type can be detected.
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.WriteHeader(statusCode)
		page := newErrorPage(ctx, wx.Tf(messageFormat, messageArgs...))
		if err := qq.infra.Renderer().Render(rw, ctx, page); err != nil {
			log.Println(err)
		}
		return
	}

	rw.WriteHeader(statusCode)
	rw.AddRenderables(wx.NewSnackbarf(messageFormat, messageArgs...).SetIsError(true))
	if err := qq.infra.Renderer().Render(rw, ctx); err != nil {
		log.Println(err)
	}
}

func isPageVisit(req *http.Request) bool {
	destination := req.Header.Get("Sec-Fetch-Dest")
	// Files shared from another app arrive as a form that the browser sends without a page.
	return (destination == "document" || (destination == "" && req.Method == http.MethodGet)) &&
		req.Header.Get("HX-Request") == "" &&
		strings.Contains(req.Header.Get("Accept"), "text/html")
}

func isTWARequest(req *http.Request) bool {
	if req == nil {
		return false
	}

	headerValue := strings.ToLower(strings.TrimSpace(req.Header.Get("X-Is-TWA")))
	if headerValue == "true" || headerValue == "1" {
		return true
	}

	referer := strings.ToLower(strings.TrimSpace(req.Header.Get("Referer")))
	return strings.HasPrefix(referer, "android-app://")
}

func (qq *Router) logRecoveredPanic(req *http.Request, recovered any) {
	if req == nil {
		log.Printf("recovered panic with nil request; panic_type=%T stack=%s", recovered, debug.Stack())
		return
	}

	log.Printf(
		"recovered panic; method=%s path=%q panic_type=%T stack=%s",
		req.Method,
		req.URL.Path,
		recovered,
		debug.Stack(),
	)

	log.Println("trying to recover and rollback transaction")
}

func (qq *Router) handleError(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	err error,
	mainTx *entmain.Tx,
	nilableTenantTx *enttenant.Tx,
) {
	var httpErr *e.HTTPError
	isHTTPErr := errors.As(err, &httpErr)

	if !isHTTPErr {
		// check if db foreign key or unique violation
		// TODO handle other ent errors too?

		var entErr *e.HTTPError

		var entMainCErr *entmain.ConstraintError
		var entTenantCErr *enttenant.ConstraintError
		// errors.Is doesn't work for some reason...
		isEntMainCErr := errors.As(err, &entMainCErr)
		isEntTenantCErr := errors.As(err, &entTenantCErr)
		if isEntMainCErr || isEntTenantCErr {
			var errx error
			if isEntMainCErr {
				errx = entMainCErr.Unwrap()
			} else {
				errx = entTenantCErr.Unwrap()
			}
			var sqlErr sqlite3.Error // a value, the driver doesn't return a pointer
			if errors.As(errx, &sqlErr) {
				switch sqlErr.ExtendedCode { // has Code and ExtendedCode
				// case sqlitelib.SQLITE_CONSTRAINT_UNIQUE:
				case sqlite3.ErrConstraintUnique:
					entErr = e.NewHTTPErrorf(
						http.StatusBadRequest,
						"An entry with this name already exists.",
					)
				// case sqlitelib.SQLITE_CONSTRAINT_FOREIGNKEY:
				case sqlite3.ErrConstraintForeignKey:
					entErr = e.NewHTTPErrorf(
						http.StatusBadRequest,
						"This entry is still in use and cannot be deleted.",
					)
				}
				/*
					const SQLITE_CONSTRAINT_CHECK = 275
					const SQLITE_CONSTRAINT_COMMITHOOK = 531
					const SQLITE_CONSTRAINT_DATATYPE = 3091
					const SQLITE_CONSTRAINT_FOREIGNKEY = 787
					const SQLITE_CONSTRAINT_FUNCTION = 1043
					const SQLITE_CONSTRAINT_NOTNULL = 1299
					const SQLITE_CONSTRAINT_PINNED = 2835
					const SQLITE_CONSTRAINT_PRIMARYKEY = 1555
					const SQLITE_CONSTRAINT_ROWID = 2579
					const SQLITE_CONSTRAINT_TRIGGER = 1811
					const SQLITE_CONSTRAINT_UNIQUE = 2067
					const SQLITE_CONSTRAINT_VTAB = 2323
				*/
			}
			if entErr == nil {
				log.Printf("unhandled database constraint: %T", errx)
				entErr = e.NewHTTPErrorf(
					http.StatusInternalServerError,
					"The changes could not be saved. Please contact support.",
				)
			}
		}
		var entMValErr *entmain.ValidationError
		var entTValErr *enttenant.ValidationError
		// errors.Is doesn't work for some reason...
		isEntMValErr := errors.As(err, &entMValErr)
		isEntTValErr := errors.As(err, &entTValErr)
		if isEntMValErr || isEntTValErr {
			// logged because I currently don't know if this is triggered in simpledms
			// and if so, if handling can be improved
			log.Printf("database validation failed: %T", err)

			// TODO error message?
			entErr = e.NewHTTPErrorf(http.StatusBadRequest, "Data validation failed.")
		}
		if isMissingItemError(err) {
			entErr = e.NewHTTPErrorf(http.StatusNotFound, missingItemMessage)
		}
		if entErr != nil {
			isHTTPErr = true
			httpErr = entErr
		}
	}

	if strings.Contains(req.Header.Get("Accept"), "application/json") {
		statusCode := http.StatusInternalServerError
		message := unexpectedErrorMessage
		localizedMessage := wx.T(unexpectedErrorMessage)
		if isHTTPErr {
			statusCode = httpErr.StatusCode()
			message = httpErr.Message()
			localizedMessage = wx.Tf(httpErr.MessageFormat(), httpErr.MessageArgs()...)
		} else {
			log.Printf("request failed: %T", err)
		}

		// message stays English for API clients, localizedMessage is for scripts of the user
		// interface, such as passkey.js
		data, err := json.Marshal(struct {
			Message          string `json:"message"`
			LocalizedMessage string `json:"localizedMessage"`
		}{
			Message:          message,
			LocalizedMessage: localizedMessage.String(ctx),
		})
		if err != nil {
			log.Println(err)
		}
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteData(data, statusCode)
	} else if isHTTPErr {
		qq.renderError(
			rw, req, ctx, httpErr.StatusCode(), httpErr.MessageFormat(), httpErr.MessageArgs()...,
		)
	} else {
		log.Printf("request failed: %T", err)
		qq.renderError(rw, req, ctx, http.StatusInternalServerError, unexpectedErrorMessage)
	}

	rollbackRequestTransactions(mainTx, nilableTenantTx)
}

// bool is isRedirected
// TODO better name, does more than just context
func (qq *Router) context(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	mainTx *entmain.Tx,
	visitorCtx *ctxx.VisitorContext,
	isReadOnly bool,
	isQuery bool,
) (ctxx.Context, *enttenant.Tx, bool, error) {
	accountm, isAuthenticated, nilableSession, err := qq.authenticateAccount(rw, req, mainTx, isReadOnly)
	visitorCtx.IsTemporarySession = nilableSession != nil && nilableSession.IsTemporarySession
	visitorCtx.IsSSOSession = nilableSession != nil && nilableSession.IsSSOSession
	if err != nil {
		log.Println(err)
		if errors.Is(err, ErrSessionNotFound) {
			if qq.visitorOnlyPatterns[req.Pattern] {
				// The cookie is gone, so the bookmarked page opens now.
				http.Redirect(rw, req.Request, req.URL.RequestURI(), http.StatusSeeOther)
				return visitorCtx, nil, true, nil
			}
			if qq.publicPaths[req.URL.Path] {
				// Signing in again from an older tab works like without a cookie.
				removeSessionCookie(req)
				return visitorCtx, nil, false, nil
			}
			isRedirected, err := redirectToSignIn(rw, req)
			return visitorCtx, nil, isRedirected, err
		}
		return visitorCtx, nil, false, err
	}
	// TODO is "/" robust enough? should also work if URL is `/?test=123`
	if !isAuthenticated {
		if qq.publicPaths[req.URL.Path] || qq.isVisitorOnly(req.Request) {
			return visitorCtx, nil, false, nil
		} else {
			// no cookie set
			isRedirected, err := redirectToSignIn(rw, req)
			return visitorCtx, nil, isRedirected, err
		}
	}
	if qq.isVisitorOnly(req.Request) {
		// authenticated, but accessing login page
		target := auth.PassOnSSONotice(req, route2.Dashboard())
		http.Redirect(rw, req.Request, target, http.StatusSeeOther)
		return visitorCtx, nil, true, nil
	}

	if nilableSession != nil && nilableSession.IsSSOSession && !qq.publicPaths[req.URL.Path] {
		isRedirected, err := qq.redirectToSSOSessionCheck(rw, req, mainTx, nilableSession, isQuery)
		if err != nil || isRedirected {
			return visitorCtx, nil, isRedirected, err
		}
	}

	tenantID := req.PathValue("tenant_id")
	spaceID := req.PathValue("space_id")

	// GET check necessary for links to pages via HxGet, for example to switch between spaces in main menu;
	// hx-current-url is old url in these cases
	if req.Header.Get("HX-Request") != "" && req.Method != http.MethodGet {
		currentURLStr := req.Header.Get("HX-Current-URL")
		currentURL, err := url.Parse(currentURLStr)
		if err != nil {
			log.Println(err)
			return visitorCtx, nil, false, e.NewHTTPErrorf(http.StatusBadRequest, "Could not parse url.")
		}

		matchesOrg := tenantIDRegex.FindStringSubmatch(currentURL.Path)
		if tenantID == "" && len(matchesOrg) > 1 {
			// TODO is it also possible to get value by group name?
			tenantID = matchesOrg[1]
		}
		// not found, can be a valid request

		matches := spaceIDRegex.FindStringSubmatch(currentURL.Path)
		if spaceID == "" && len(matches) > 1 {
			// TODO is it also possible to get value by group name?
			spaceID = matches[1]
		}
		// not found, can be a valid request
	}

	mainCtx := ctxx.NewMainContext(visitorCtx, accountm.Data, qq.i18n, qq.mainDB, qq.tenantDBs, isReadOnly)
	isPasskeyEnrollmentRequired, err := accountm.IsTenantPasskeyEnrollmentRequired(mainCtx)
	if err != nil {
		log.Println(err)
		return mainCtx, nil, false, err
	}
	// Commands for visitors stay closed, because they can do more for signed-in accounts.
	isPublicPage := req.Method == http.MethodGet && qq.publicPaths[req.URL.Path]
	if isPasskeyEnrollmentRequired && !qq.isSetupSessionPathAllowed(req.URL.Path) && !isPublicPage {
		if req.Header.Get("HX-Request") != "" {
			rw.Header().Set("HX-Redirect", route2.Dashboard())
			return mainCtx, nil, true, nil
		}

		http.Redirect(rw, req.Request, route2.Dashboard(), http.StatusSeeOther)
		return mainCtx, nil, true, nil
	}
	if tenantID == "" { // spaceID doesn't have to be checked, can only be set if Tenant is set
		return mainCtx, nil, false, nil
	}

	tenantx, err := mainTx.Tenant.Query().
		Where(tenant.PublicID(entx.NewCIText(tenantID))).
		Only(mainCtx)
	if err != nil {
		log.Println(err)
		if entmain.IsNotFound(err) {
			return mainCtx, nil, false, e.NewHTTPErrorf(
				http.StatusForbidden,
				"You are not allowed to access this organization.",
			)
		}
		return mainCtx, nil, false, err
	}
	// IMPORTANT only open, don't initialize here because this could trigger concurrency issues...
	tenantClient, err := qq.tenantDBs.LoadOrOpen(tenantx)
	if err != nil {
		log.Println(err)
		return mainCtx, nil, false, err
	}

	tenantTx, err := tenantClient.Tx(mainCtx, isReadOnly)
	if err != nil {
		log.Println(err)
		return mainCtx, nil, false, err
	}

	// Verify tenant membership and construct the user/Space context with the same
	// resolver used by non-browser callers. Space.Policy enforces Space access.
	ctx, err := execution.NewScopeResolver().Resolve(mainCtx, tenantTx, tenantx, spaceID, isReadOnly)
	return ctx, tenantTx, false, err
}

func removeSessionCookie(req *httpx.Request) {
	cookies := req.Cookies()
	req.Header.Del("Cookie")
	for _, cookie := range cookies {
		if cookie.Name != cookiex.SessionCookieName() {
			req.AddCookie(cookie)
		}
	}
}

// redirectToSignIn handles a request without a valid Session. HTMX and the scripts of the user
// interface follow a redirect without telling the user, so a form would close as if it had been
// saved; they get an error instead, which keeps what the user entered.
func redirectToSignIn(rw httpx.ResponseWriter, req *httpx.Request) (bool, error) {
	isScriptRequest := strings.Contains(req.Header.Get("Accept"), "application/json")
	if req.Header.Get("HX-Request") == "" && !isScriptRequest {
		http.Redirect(rw, req.Request, "/", http.StatusSeeOther)
		return true, nil
	}
	if req.Method == http.MethodGet {
		rw.Header().Set("HX-Redirect", "/")
		return true, nil
	}
	return false, e.NewHTTPErrorf(
		http.StatusUnauthorized,
		"Your session has expired. Please reload the page and sign in again.",
	)
}

// redirectToSSOSessionCheck lets the provider confirm the user of an SSO session regularly, so
// that users who were disabled there lose access. A due check waits for the next page visit; an
// overdue one blocks every request.
func (qq *Router) redirectToSSOSessionCheck(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	mainTx *entmain.Tx,
	sessionx *entmain.Session,
	isQuery bool,
) (bool, error) {
	check := sso.NewSessionCheck(sessionx)
	if !check.IsDue() || req.URL.Path == signOutPath {
		return false, nil
	}

	isHTMX := req.Header.Get("HX-Request") != ""
	isAction := strings.HasPrefix(req.URL.Path, "/-/")
	// Images, previews in frames and requests of scripts cannot pass through the provider.
	destination := req.Header.Get("Sec-Fetch-Dest")
	isDocument := req.Method == http.MethodGet && (destination == "" || destination == "document")
	isPageVisit := isDocument || (req.Method == http.MethodGet && isHTMX)
	if (!isPageVisit || isAction) && !check.IsOverdue() {
		return false, nil
	}

	organizationID, err := sso.NewConnectionService().OrganizationIDByAccount(
		req.Context(),
		mainTx,
		sessionx.AccountID,
		qq.infra.SystemConfig().IsSaaSModeEnabled(),
	)
	if errors.Is(err, sso.ErrNotConfigured) {
		// An owner who is changing the connection stays signed in.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !isPageVisit && (!isHTMX || !isQuery) {
		// A redirect would discard what the user entered.
		return false, e.NewHTTPErrorf(
			http.StatusUnauthorized,
			"Your identity provider has to confirm your sign-in. Please reload the page and try again.",
		)
	}

	returnPath := req.URL.RequestURI()
	if isHTMX && isAction {
		returnPath = route2.Dashboard()
		if currentURL, err := url.Parse(req.Header.Get("HX-Current-URL")); err == nil {
			returnPath = currentURL.RequestURI()
		}
	}
	if sso.LocalPath(returnPath) == "" {
		// A long query, such as many filters, does not fit into the sign-in attempt.
		returnPath, _, _ = strings.Cut(returnPath, "?")
	}
	target := route2.SSOSessionCheck(organizationID, returnPath)
	if isHTMX {
		rw.Header().Set("HX-Redirect", target)
	} else {
		http.Redirect(rw, req.Request, target, http.StatusSeeOther)
	}
	return true, nil
}

func (qq *Router) isSetupSessionPathAllowed(path string) bool {
	return qq.setupSessionAllowedPaths[normalizeSetupSessionPath(path)]
}

func (qq *Router) allowSetupSessionPath(path string) {
	qq.setupSessionAllowedPaths[normalizeSetupSessionPath(path)] = true
}

func (qq *Router) allowPublicPath(path string) {
	qq.publicPaths[path] = true
}

func (qq *Router) allowVisitorOnlyPath(path string) {
	qq.visitorOnlyPaths[path] = true
}

func (qq *Router) isVisitorOnly(req *http.Request) bool {
	return qq.visitorOnlyPaths[req.URL.Path] || qq.visitorOnlyPatterns[req.Pattern]
}

// pathFromPattern strips the method from a ServeMux pattern such as `GET /register/`. Public
// paths are matched exactly, thus patterns with wildcards are rejected.
func pathFromPattern(pattern string) string {
	path := setupSessionPathFromRoute(pattern)
	if strings.Contains(path, "{") {
		panic("pattern with wildcards cannot be matched exactly: " + pattern)
	}
	return path
}

func setupSessionPathFromRoute(route string) string {
	parts := strings.SplitN(route, " ", 2)
	if len(parts) == 2 {
		return parts[1]
	}

	return route
}

func normalizeSetupSessionPath(path string) string {
	trimmedPath := strings.TrimSpace(path)
	if trimmedPath == "" || trimmedPath == "/" {
		return "/"
	}

	return strings.TrimSuffix(trimmedPath, "/")
}

var ErrSessionNotFound = errors.New("session not found")

func (qq *Router) authenticateAccount(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	mainTx *entmain.Tx,
	isReadOnly bool,
) (*account.Account, bool, *entmain.Session, error) {
	// reads only the value, all other fields have zero value
	// this is the correct behavior, as only the name and value are send via HTTP
	cookie, err := req.Cookie(cookiex.SessionCookieName())
	if err != nil {
		if errors.Is(err, http.ErrNoCookie) {
			return nil, false, nil, nil
		}
		return nil, false, nil, e.NewHTTPErrorf(http.StatusBadRequest, "Could not read cookie.")
	}

	// doesn't do much because we only read the value...
	if err = cookie.Valid(); err != nil {
		cookiex.InvalidateSessionCookie(rw, qq.infra.SystemConfig().AllowInsecureCookies())
		qq.writableSessionClient(mainTx, isReadOnly).Delete().
			Where(session.Value(sessionmodel.HashValue(cookie.Value))).
			ExecX(req.Context())
		return nil, false, nil, e.NewHTTPErrorf(http.StatusBadRequest, "Cookie set but not valid.")
	}
	if cookie.Value == "" {
		// not sure if also checked with cookie.Valid()
		return nil, false, nil, e.NewHTTPErrorf(http.StatusBadRequest, "Cookie set but empty.")
	}

	sessionx, err := mainTx.Session.
		Query().
		Where(
			session.Value(sessionmodel.HashValue(cookie.Value)),
			session.Or(
				session.And(
					session.IsTemporarySession(true),
					session.DeletableAtGT(time.Now()),
				),
				session.And(
					session.IsTemporarySession(false),
					session.ExpiresAtGT(time.Now()),
				),
			),
		).
		Only(req.Context())
	if err != nil {
		log.Println(err)
		if !entmain.IsNotFound(err) {
			return nil, false, nil, err
		}
		cookiex.InvalidateSessionCookie(
			rw,
			qq.infra.SystemConfig().AllowInsecureCookies(),
		)
		// no need to delete in db, because wasn't found...

		// TODO show message to user
		return nil, false, nil, ErrSessionNotFound
	}

	accountx := sessionx.QueryAccount().OnlyX(req.Context())
	accountm := account.NewAccount(accountx)

	// TODO is this efficient enough to do on every request? or is there a better way to invalidate sessions
	//		on tenant deletion?
	isSaaS := qq.infra.SystemConfig().IsSaaSModeEnabled()
	if isSaaS && accountx.Role == mainrole.User && !sessionx.IsSSOSession {
		hasActiveTenantAssignment, err := tenantaccessmodel.NewTenantAccessService().HasActiveTenantAssignment(
			req.Context(),
			mainTx,
			accountx.ID,
		)
		if err != nil {
			log.Println(err)
			return nil, false, nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Could not verify organization access.")
		}

		if !hasActiveTenantAssignment {
			cookiex.InvalidateSessionCookie(
				rw,
				qq.infra.SystemConfig().AllowInsecureCookies(),
			)
			qq.writableSessionClient(mainTx, isReadOnly).Delete().
				Where(session.AccountID(accountx.ID)).
				ExecX(req.Context())
			return nil, false, nil, ErrSessionNotFound
		}
	}

	if sessionx.IsSSOSession {
		allowed, err := sso.NewConnectionService().AllowsSession(req.Context(), mainTx, accountx.ID, isSaaS)
		if err != nil {
			return nil, false, nil, err
		}
		if !allowed || !auth.CanUseSSO(accountx, isSaaS) {
			// The plan or account role may have changed since sign-in.
			cookiex.InvalidateSessionCookie(rw, qq.infra.SystemConfig().AllowInsecureCookies())
			if _, err := qq.writableSessionClient(mainTx, isReadOnly).Delete().Where(session.ID(sessionx.ID)).Exec(req.Context()); err != nil {
				return nil, false, nil, err
			}
			return nil, false, nil, ErrSessionNotFound
		}
		// Not renewed, so that the identity provider is asked again after it expires.
		cookiex.RefreshSessionCookie(
			rw,
			cookie.Value,
			sessionx.ExpiresAt,
			qq.infra.SystemConfig().AllowInsecureCookies(),
		)
		return accountm, true, sessionx, nil
	}

	cookie, isRenewed := cookiex.RenewSessionCookie(
		rw,
		cookie.Value,
		sessionx.ExpiresAt,
		qq.infra.SystemConfig().AllowInsecureCookies(),
	)
	if isRenewed {
		qq.writableSessionClient(mainTx, isReadOnly).Update().
			SetDeletableAt(cookiex.DeletableAt(cookie)).
			SetExpiresAt(cookie.Expires).
			Where(session.Value(sessionmodel.HashValue(cookie.Value))).
			ExecX(req.Context())
	}

	return accountm, true, sessionx, nil
}

// writableSessionClient returns a session client that can write while authenticating a request.
// A write request's mainTx holds the only read-write connection, so writes must use it;
// ReadWriteConn would wait for that connection forever. A read-only mainTx cannot write.
func (qq *Router) writableSessionClient(mainTx *entmain.Tx, isReadOnly bool) *entmain.SessionClient {
	if isReadOnly {
		return qq.mainDB.ReadWriteConn.Session
	}
	return mainTx.Session
}
