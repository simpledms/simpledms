package openfile

import (
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"time"

	gonanoid "github.com/matoous/go-nanoid"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/txx"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/fileutil"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/namex"
	"github.com/simpledms/simpledms/util/uploadx"
)

const (
	maxSharedUploadFiles = 16
	// time to select a Space, afterwards the files are deleted
	sharedUploadLifetime = 15 * time.Minute
)

type UploadFilesCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewUploadFilesCmd(infra *common.Infra, actions *Actions) *UploadFilesCmd {
	config := actionx.NewConfig(
		actions.Route("upload-files-cmd"),
		false,
	).EnableManualTxManagement()
	return &UploadFilesCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *UploadFilesCmd) Data() *UploadFilesCmdData {
	return &UploadFilesCmdData{}
}

func (qq *UploadFilesCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	// don't use autil.FormData to parse form, would load all files into memory, we use
	// multipart reader instead

	nilableUploadLimitBytes, err := qq.infra.FileSystem().NilableEffectiveUploadSizeLimitBytes(ctx)
	if err != nil {
		return err
	}
	if nilableUploadLimitBytes != nil {
		aggregateLimitBytes := int64(math.MaxInt64)
		if *nilableUploadLimitBytes <= math.MaxInt64/maxSharedUploadFiles {
			aggregateLimitBytes = *nilableUploadLimitBytes * maxSharedUploadFiles
		}
		uploadx.LimitMultipartBody(rw, req.Request, &aggregateLimitBytes)
	}

	// share target api on mobile
	uploadToken, err := qq.processSharedFiles(rw, req, ctx)
	if err != nil {
		log.Println(err)

		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return sharedMultipartReadError(err)
		}

		var httpErr *e.HTTPError
		if errors.As(err, &httpErr) {
			return err
		}

		return e.NewHTTPErrorf(http.StatusInternalServerError, "Processing of shared files failed.")
	}

	destination := route.SelectSpace(uploadToken)
	// A native share target POSTs as a top-level navigation and needs a real redirect.
	// Files opened through the file handler are uploaded by the page with htmx; its XHR
	// would follow a redirect silently, leaving the URL without the upload token.
	if !ctx.VisitorCtx().IsHTMXRequest {
		http.Redirect(rw, req.Request, destination, http.StatusFound)
		return nil
	}
	rw.Header().Set("HX-Location", destination)
	rw.AddRenderables(wx.NewSnackbarf("Files uploaded, please select a Space."))

	return nil
}

func (qq *UploadFilesCmd) processSharedFiles(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) (string, error) {
	reader, err := req.MultipartReader()
	if err != nil {
		log.Println(err)
		return "", sharedMultipartReadError(err)
	}

	// just small letters for safety on case insensitive file systems
	// can be relatively short because we check account ID when reading files
	// used identifies an upload of an user
	uploadToken, err := gonanoid.Generate("0123456789abcdefghijklmnopqrstuvwxyz_", 16)
	if err != nil {
		log.Println(err)
		return "", err
	}

	qi := 0
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break // no more parts
		}
		if err != nil {
			log.Println(err)
			return "", sharedMultipartReadError(err)
		}

		if part.FormName() != "file" {
			if err := part.Close(); err != nil {
				log.Println(err)
				return "", sharedMultipartReadError(err)
			}
			continue
		}

		if qi >= maxSharedUploadFiles {
			_ = part.Close()
			return "", e.NewHTTPErrorf(
				http.StatusBadRequest,
				"You can share at most %d files at once.",
				maxSharedUploadFiles,
			)
		}

		// don't use len(files) in case a file goes wrong and there are some incomplete leftovers...
		qi++

		expiresAt := time.Now().Add(sharedUploadLifetime)

		prepared, err := txx.WithMainWriteTx(ctx, func(writeTx *entmain.Tx) (*filesystem.PreparedAccountUpload, error) {
			return qq.infra.FileSystem().PrepareTemporaryAccountUpload(
				ctx,
				writeTx,
				namex.Clean(uploadx.Filename(part)),
				uploadToken,
				qi,
				expiresAt,
			)
		})
		if err != nil {
			_ = part.Close()
			return "", err
		}

		uploadResult, err := qq.infra.FileSystem().UploadPreparedTemporaryAccountFile(ctx, part, prepared)
		_ = part.Close()
		if err != nil {
			qq.infra.FileSystem().HandlePreparedAccountUploadFailure(ctx, prepared, err, true)
			return "", err
		}

		_, err = txx.WithMainWriteTx(ctx, func(writeTx *entmain.Tx) (*struct{}, error) {
			return nil, qq.infra.FileSystem().FinalizePreparedTemporaryAccountUpload(ctx, writeTx, prepared, uploadResult)
		})
		if err != nil {
			qq.infra.FileSystem().HandlePreparedAccountUploadFailure(ctx, prepared, err, true)
			return "", err
		}
	}

	// qq.cache.Set(uploadToken, files, cache.DefaultExpiration)
	return uploadToken, nil
}

func sharedMultipartReadError(err error) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return e.NewHTTPErrorf(
			http.StatusRequestEntityTooLarge,
			"The files are larger than %s in total.",
			fileutil.FormatSize(maxBytesErr.Limit),
		)
	}
	return e.NewHTTPErrorf(http.StatusBadRequest, "Malformed upload body.")
}
