package common

import (
	"bufio"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ctxx"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/mimetypex"
)

// encodingSampleSize is how much of a text is read to detect its encoding.
const encodingSampleSize = 64 << 10

func StreamDownload(
	infra *common.Infra,
	ctx ctxx.Context,
	rw httpx.ResponseWriter,
	req *httpx.Request,
	filex *filemodel.File,
	filename string,
	version *storedfilemodel.StoredFile,
) error {
	if filex.Data.IsDirectory {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Folders cannot be downloaded.")
	}

	return StreamStoredFile(infra, ctx, rw, version, func(header http.Header) {
		isInline := req.URL.Query().Get("inline") == "1"
		if isInline {
			header.Set("Content-Disposition", "inline")
		} else {
			header.Set("Content-Disposition", httpx.AttachmentDisposition(filename))
		}

		mimeType := mimetypex.Resolve(version.Data.MimeType, version.Data.Filename)
		header.Set("Content-Type", mimeType)
		httpx.SetDownloadSecurityHeaders(header, mimeType, isInline)
	})
}

// StreamStoredFile sends the content of storedFile. It ends the transactions of ctx, so nothing can
// be read from the database afterwards. setHeaders is only called if the content can be read, so
// that an error page does not get the headers of the file.
func StreamStoredFile(
	infra *common.Infra,
	ctx ctxx.Context,
	rw httpx.ResponseWriter,
	storedFile *storedfilemodel.StoredFile,
	setHeaders func(header http.Header),
) error {
	openedFile, err := infra.FileSystem().OpenFile(ctx, storedFile)
	if err != nil {
		log.Println(err)
		return err
	}
	defer func() {
		if err := openedFile.Close(); err != nil {
			log.Println(err)
		}
	}()

	// Opening succeeds even if the object is missing; only reading shows it.
	content := bufio.NewReaderSize(openedFile, encodingSampleSize)
	sample, err := content.Peek(encodingSampleSize)
	if err != nil && !errors.Is(err, io.EOF) {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not read file.")
	}

	// A slow client can take hours, and other requests need the database connections.
	if err := ctx.TenantCtx().TTx.Rollback(); err != nil {
		log.Println(err)
		return err
	}
	if err := ctx.MainCtx().MainTx.Rollback(); err != nil {
		log.Println(err)
		return err
	}

	setHeaders(rw.Header())
	// http.DetectContentType calls every text without a byte order mark UTF-8. Older Windows
	// programs write Windows-1252.
	mimeType, isText := strings.CutSuffix(rw.Header().Get("Content-Type"), "; charset=utf-8")
	if isText && !isUTF8(sample, len(sample) == encodingSampleSize) {
		rw.Header().Set("Content-Type", mimeType+"; charset=windows-1252")
	}
	rw.WriteHeader(http.StatusOK)
	if _, err := io.Copy(rw, content); err != nil {
		log.Println(err)
		// Returning the error would append an error page to the partial file, which browsers
		// save as if it were complete. Aborting makes them report a failed download.
		panic(http.ErrAbortHandler)
	}

	return nil
}
