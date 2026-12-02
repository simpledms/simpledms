package server

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/temporaryfile"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// withMainContext builds an htmx request context, so the command answers with HX-Location.
func TestUploadFilesCmdCreatesTemporaryFilesAndNavigatesToSpaceSelection(t *testing.T) {
	runWithFileEncryptionModes(t, func(t *testing.T, disableEncryption bool) {
		harness := newActionTestHarnessWithS3AndEncryption(t, disableEncryption)

		email := "shared@example.com"
		createAccount(t, harness.mainDB, email, "shared-secret")

		accountx := harness.mainDB.ReadWriteConn.Account.Query().
			Where(account.EmailEQ(entx.NewCIText(email))).
			OnlyX(context.Background())

		var location string
		err := withMainContext(t, harness, accountx, func(_ *entmain.Tx, mainCtx *ctxx.MainContext) error {
			req := newSharedUploadRequest(t, map[string]string{
				"first.txt":  "hello",
				"second.txt": "world",
			})

			rr := httptest.NewRecorder()
			err := harness.actions.OpenFile.UploadFilesCmd.Handler(
				httpx.NewResponseWriter(rr),
				httpx.NewRequest(req),
				mainCtx,
			)
			if err != nil {
				return fmt.Errorf("upload files command: %w", err)
			}

			if rr.Code != http.StatusOK {
				return fmt.Errorf("expected status %d, got %d", http.StatusOK, rr.Code)
			}

			location = rr.Header().Get("HX-Location")
			if !strings.HasPrefix(location, "/open-file/select-space/") {
				return fmt.Errorf("expected navigation to select-space, got %q", location)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("upload files command: %v", err)
		}

		uploadToken := strings.TrimPrefix(location, "/open-file/select-space/")
		if uploadToken == "" {
			t.Fatal("expected upload token in navigation")
		}

		temporaryFiles := harness.mainDB.ReadWriteConn.TemporaryFile.Query().Where(
			temporaryfile.OwnerID(accountx.ID),
			temporaryfile.UploadToken(uploadToken),
		).AllX(context.Background())
		if len(temporaryFiles) != 2 {
			t.Fatalf("expected 2 temporary files, got %d", len(temporaryFiles))
		}
	})
}

// Files opened through the installed app's file handler are uploaded by the page with htmx.
// The client must navigate to the Space selection; a redirect would be followed silently by the
// XHR, so the URL would keep pointing to the wait page without the upload token.
func TestUploadFilesCmdNavigatesHTMXFileHandlerUploadToSpaceSelection(t *testing.T) {
	harness := newActionTestHarnessWithS3AndEncryption(t, false)
	accountx, _ := signUpAccount(t, harness, "file-handler@example.com")
	session := createSessionForAccountForRulesTest(t, harness, accountx.ID)

	req := newSharedUploadRequest(t, map[string]string{"opened.txt": "opened content"})
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session, Path: "/"})
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", "https://example.com/open-file/select-space/")
	rr := httptest.NewRecorder()
	http.NewCrossOriginProtection().Handler(harness.router).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK || rr.Header().Get("Location") != "" {
		t.Fatalf("expected htmx navigation instead of a redirect, got status %d and location %q",
			rr.Code, rr.Header().Get("Location"))
	}
	selectURL := rr.Header().Get("HX-Location")
	uploadToken := strings.TrimPrefix(selectURL, "/open-file/select-space/")
	if uploadToken == "" || uploadToken == selectURL {
		t.Fatalf("expected HX-Location to the Space selection of the upload, got %q", selectURL)
	}
	staged := harness.mainDB.ReadOnlyConn.TemporaryFile.Query().Where(
		temporaryfile.OwnerID(accountx.ID), temporaryfile.UploadToken(uploadToken),
	).AllX(context.Background())
	if len(staged) != 1 {
		t.Fatalf("expected the opened file to be staged for the token, got %d files", len(staged))
	}
}

func TestUploadFilesCmdRejectsNonMultipartRequests(t *testing.T) {
	runWithFileEncryptionModes(t, func(t *testing.T, disableEncryption bool) {
		harness := newActionTestHarnessWithS3AndEncryption(t, disableEncryption)

		email := "shared-invalid@example.com"
		createAccount(t, harness.mainDB, email, "shared-secret")

		accountx := harness.mainDB.ReadWriteConn.Account.Query().
			Where(account.EmailEQ(entx.NewCIText(email))).
			OnlyX(context.Background())

		var handlerErr error
		err := withMainContext(t, harness, accountx, func(_ *entmain.Tx, mainCtx *ctxx.MainContext) error {
			req := httptest.NewRequest(http.MethodPost, "/-/open-file/upload-files-cmd", strings.NewReader("plain"))
			req.Header.Set("Content-Type", "text/plain")

			rr := httptest.NewRecorder()
			handlerErr = harness.actions.OpenFile.UploadFilesCmd.Handler(
				httpx.NewResponseWriter(rr),
				httpx.NewRequest(req),
				mainCtx,
			)
			if handlerErr == nil {
				return fmt.Errorf("expected error")
			}

			return nil
		})
		if err != nil {
			t.Fatalf("setup failed: %v", err)
		}

		httpErr, ok := handlerErr.(*e.HTTPError)
		if !ok {
			t.Fatalf("expected HTTPError, got %T", handlerErr)
		}
		if httpErr.StatusCode() != http.StatusBadRequest {
			t.Fatalf("expected status %d, got %d", http.StatusBadRequest, httpErr.StatusCode())
		}
	})
}

func TestUploadFilesCmdRejectsTooManyFiles(t *testing.T) {
	runWithFileEncryptionModes(t, func(t *testing.T, disableEncryption bool) {
		harness := newActionTestHarnessWithS3AndEncryption(t, disableEncryption)
		email := fmt.Sprintf("shared-count-%t@example.com", disableEncryption)
		createAccount(t, harness.mainDB, email, "shared-secret")
		accountx := harness.mainDB.ReadWriteConn.Account.Query().
			Where(account.EmailEQ(entx.NewCIText(email))).
			OnlyX(context.Background())

		var handlerErr error
		err := withMainContext(
			t,
			harness,
			accountx,
			func(_ *entmain.Tx, mainCtx *ctxx.MainContext) error {
				files := make(map[string]string, 17)
				for i := range 17 {
					files[fmt.Sprintf("file-%d.txt", i)] = "x"
				}
				req := newSharedUploadRequest(t, files)
				handlerErr = harness.actions.OpenFile.UploadFilesCmd.Handler(
					httpx.NewResponseWriter(httptest.NewRecorder()),
					httpx.NewRequest(req),
					mainCtx,
				)
				return nil
			},
		)
		if err != nil {
			t.Fatalf("setup failed: %v", err)
		}

		httpErr, ok := handlerErr.(*e.HTTPError)
		if !ok {
			t.Fatalf("expected HTTPError, got %T", handlerErr)
		}
		if httpErr.StatusCode() != http.StatusBadRequest {
			t.Fatalf("expected status %d, got %d", http.StatusBadRequest, httpErr.StatusCode())
		}
	})
}

func TestUploadFilesCmdRejectsAggregateBodyOverflow(t *testing.T) {
	runWithFileEncryptionModes(t, func(t *testing.T, disableEncryption bool) {
		harness := newActionTestHarnessWithS3AndEncryption(t, disableEncryption)
		email := fmt.Sprintf("shared-aggregate-%t@example.com", disableEncryption)
		createAccount(t, harness.mainDB, email, "shared-secret")
		harness.mainDB.ReadWriteConn.SystemConfig.Update().
			SetMaxUploadSizeMib(1).
			ExecX(context.Background())
		accountx := harness.mainDB.ReadWriteConn.Account.Query().
			Where(account.EmailEQ(entx.NewCIText(email))).
			OnlyX(context.Background())

		var handlerErr error
		err := withMainContext(
			t,
			harness,
			accountx,
			func(_ *entmain.Tx, mainCtx *ctxx.MainContext) error {
				req := newSharedUploadRequestWithField(t, 18*1024*1024)
				handlerErr = harness.actions.OpenFile.UploadFilesCmd.Handler(
					httpx.NewResponseWriter(httptest.NewRecorder()),
					httpx.NewRequest(req),
					mainCtx,
				)
				return nil
			},
		)
		if err != nil {
			t.Fatalf("setup failed: %v", err)
		}

		httpErr, ok := handlerErr.(*e.HTTPError)
		if !ok {
			t.Fatalf("expected HTTPError, got %T", handlerErr)
		}
		if httpErr.StatusCode() != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, httpErr.StatusCode())
		}
	})
}

func newSharedUploadRequest(t *testing.T, files map[string]string) *http.Request {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	for filename, content := range files {
		fileWriter, err := writer.CreateFormFile("file", filename)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fileWriter.Write([]byte(content)); err != nil {
			t.Fatalf("write form file: %v", err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/-/open-file/upload-files-cmd", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func newSharedUploadRequestWithField(t *testing.T, size int) *http.Request {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fieldWriter, err := writer.CreateFormField("ignored")
	if err != nil {
		t.Fatalf("create form field: %v", err)
	}
	if _, err := fieldWriter.Write(bytes.Repeat([]byte("x"), size)); err != nil {
		t.Fatalf("write form field: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/-/open-file/upload-files-cmd", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}
