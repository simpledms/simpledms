package filesystem

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/privacy"
	"filippo.io/age"
	_ "github.com/mattn/go-sqlite3"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	entmaintest "github.com/simpledms/simpledms/db/entmain/enttest"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenanttest "github.com/simpledms/simpledms/db/enttenant/enttest"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/encryptor"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/util/e"
)

func TestS3FileSystemEnsureUploadSizeLimitWithGlobalLimit(t *testing.T) {
	fileSystemx, mainCtx, cleanup := newS3FileSystemMainContext(t, 1)
	defer cleanup()

	err := fileSystemx.EnsureUploadSizeLimit(mainCtx, bytesPerMiB)
	if err != nil {
		t.Fatalf("expected no error at exact limit, got %v", err)
	}

	err = fileSystemx.EnsureUploadSizeLimit(mainCtx, 2*bytesPerMiB)
	httpErr := requireHTTPErrorStatus(t, err, http.StatusRequestEntityTooLarge)
	if !strings.Contains(httpErr.Message(), "Maximum allowed size") {
		t.Fatalf("expected max size message, got %q", httpErr.Message())
	}
}

func TestS3FileSystemEnsureUploadSizeLimitWithTenantOverride(t *testing.T) {
	fileSystemx, mainCtx, cleanup := newS3FileSystemMainContext(t, 10)
	defer cleanup()

	overrideMib := int64(1)
	tenantCtx := &ctxx.TenantContext{
		Context:     mainCtx,
		MainContext: mainCtx,
		Tenant: &entmain.Tenant{
			MaxUploadSizeMibOverride: &overrideMib,
		},
	}

	err := fileSystemx.EnsureUploadSizeLimit(tenantCtx, 2*bytesPerMiB)
	_ = requireHTTPErrorStatus(t, err, http.StatusRequestEntityTooLarge)
}

func TestS3FileSystemEnsureUploadSizeLimitWithUnlimitedTenantOverride(t *testing.T) {
	fileSystemx, mainCtx, cleanup := newS3FileSystemMainContext(t, 1)
	defer cleanup()

	overrideMib := int64(0)
	tenantCtx := &ctxx.TenantContext{
		Context:     mainCtx,
		MainContext: mainCtx,
		Tenant: &entmain.Tenant{
			MaxUploadSizeMibOverride: &overrideMib,
		},
	}

	err := fileSystemx.EnsureUploadSizeLimit(tenantCtx, 2*bytesPerMiB)
	if err != nil {
		t.Fatalf("expected no error for unlimited tenant override, got %v", err)
	}
}

func TestS3FileSystemUploadTooLargeErrorWithoutMaximum(t *testing.T) {
	fileSystemx := &S3FileSystem{}

	err := fileSystemx.uploadTooLargeError(0)
	httpErr := requireHTTPErrorStatus(t, err, http.StatusRequestEntityTooLarge)
	if httpErr.Message() != "Upload is too large." {
		t.Fatalf("unexpected message: %q", httpErr.Message())
	}
}

func TestFinalizePreparedTemporaryAccountUploadStoresMimeType(t *testing.T) {
	fileSystemx, mainCtx, cleanup := newS3FileSystemMainContext(t, 10)
	defer cleanup()

	account := mainCtx.MainTx.Account.Create().
		SetEmail(entx.NewCIText("mime-test@example.com")).
		SetFirstName("Mime").
		SetLastName("Test").
		SetLanguage(language.Unknown).
		SetRole(mainrole.User).
		SaveX(mainCtx)
	temporaryFile := mainCtx.MainTx.TemporaryFile.Create().
		SetOwnerID(account.ID).
		SetFilename("notes.txt").
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetStoragePath("account/tmp").
		SetStorageFilename("notes.txt").
		SetUploadToken("mime-test").
		SaveX(mainCtx)
	prepared := &PreparedAccountUpload{
		TemporaryFileID: temporaryFile.ID,
	}
	result := &PreparedUploadResult{
		FileInfo: &minio.UploadInfo{
			Size:           4,
			ChecksumSHA256: "sha256",
		},
		FileSize:      4,
		ContentSHA256: "content-sha256",
		StorageCRC32C: "crc32c",
		MimeType:      "text/plain; charset=utf-8",
	}

	if err := fileSystemx.FinalizePreparedTemporaryAccountUpload(
		mainCtx,
		mainCtx.MainTx,
		prepared,
		result,
	); err != nil {
		t.Fatalf("finalize temporary account upload: %v", err)
	}

	temporaryFile = mainCtx.MainTx.TemporaryFile.GetX(mainCtx, temporaryFile.ID)
	if temporaryFile.MimeType != result.MimeType {
		t.Fatalf("MIME type = %q, want %q", temporaryFile.MimeType, result.MimeType)
	}
}

func TestEncryptedStorageRejectsMissingIdentity(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	var object bytes.Buffer
	writer, err := age.Encrypt(&object, identity.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.Method != http.MethodGet {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		rw.Header().Set("Content-Length", strconv.Itoa(object.Len()))
		_, _ = rw.Write(object.Bytes())
	}))
	defer server.Close()
	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	fs := &S3FileSystem{client: client, bucketName: "bucket"}
	file := storedfilemodel.NewStoredFile(&enttenant.StoredFile{
		TemporaryStoragePath:     "tenants/test/tmp",
		TemporaryStorageFilename: "object.txt.gz.age",
	})
	reader, err := fs.UnsafeOpenFile(t.Context(), nil, file)
	if err == nil {
		defer reader.Close()
		done := make(chan error, 1)
		go func() {
			_, err := io.ReadAll(reader)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Error("encrypted read succeeded without an identity")
			}
		case <-time.After(2 * time.Second):
			t.Error("read blocked after the decryptor stopped")
		}
	}
	err = fs.UnsafeUploadBlobToStorageLocation(t.Context(), nil, strings.NewReader("data"),
		"test.txt", "tenants/test/files", "object.txt.gz.age")
	if err == nil || requests.Load() != 0 {
		t.Errorf("missing identity must fail before storage I/O, got %d requests", requests.Load())
	}
}

func TestS3FileSystemVerifyObjectUsesSHA256(t *testing.T) {
	const contents = "data"
	checksum := sha256.Sum256([]byte(contents))
	storageSHA256 := hex.EncodeToString(checksum[:])

	for _, tc := range []struct {
		name     string
		expected string
		wantErr  bool
	}{
		{name: "matching contents", expected: storageSHA256},
		{name: "mismatching contents", expected: "wrong", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var getRequests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				rw.Header().Set("Content-Length", "4")
				rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
				rw.Header().Set("X-Amz-Checksum-Crc32c", "crc32c")
				rw.Header().Set("X-Amz-Checksum-Type", minio.ChecksumFullObjectMode.String())
				if req.Method == http.MethodGet {
					getRequests.Add(1)
					_, _ = io.WriteString(rw, contents)
				}
			}))
			defer server.Close()

			client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
				Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
				Region: "us-east-1",
			})
			if err != nil {
				t.Fatalf("create S3 client: %v", err)
			}
			fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}

			err = fileSystemx.verifyObject(context.Background(), "object", 4, tc.expected)
			if (err != nil) != tc.wantErr {
				t.Fatalf("verify object error = %v, want error %v", err, tc.wantErr)
			}
			if getRequests.Load() == 0 {
				t.Fatal("expected object contents to be verified")
			}
		})
	}
}

func TestS3FileSystemRemoveObjectCompletelyDeletesRetainedVersions(t *testing.T) {
	var mu sync.Mutex
	var deletedVersions []string
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && req.URL.Query().Has("versions"):
			_, _ = io.WriteString(rw, `<?xml version="1.0" encoding="UTF-8"?>
<ListVersionsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>bucket</Name><Prefix>object</Prefix><MaxKeys>1000</MaxKeys><IsTruncated>false</IsTruncated>
  <Version><Key>object</Key><VersionId>v1</VersionId><IsLatest>false</IsLatest>
    <LastModified>2026-08-28T08:00:00.000Z</LastModified><ETag>"etag"</ETag>
    <Size>4</Size><StorageClass>STANDARD</StorageClass>
  </Version>
  <DeleteMarker><Key>object</Key><VersionId>marker1</VersionId><IsLatest>true</IsLatest>
    <LastModified>2026-08-28T09:00:00.000Z</LastModified>
  </DeleteMarker>
</ListVersionsResult>`)
		case req.Method == http.MethodDelete:
			if versionID := req.URL.Query().Get("versionId"); versionID != "" {
				mu.Lock()
				deletedVersions = append(deletedVersions, versionID)
				mu.Unlock()
			}
			rw.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected S3 request: %s %s", req.Method, req.URL.String())
			rw.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("create S3 client: %v", err)
	}
	fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}

	if err := fileSystemx.RemoveObjectCompletely(context.Background(), "object"); err != nil {
		t.Fatalf("remove object completely: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(deletedVersions) != "[v1 marker1]" {
		t.Fatalf("expected retained versions to be deleted, got %v", deletedVersions)
	}
}

func TestS3FileSystemRemovesAllObjectsOfATenant(t *testing.T) {
	const (
		object   = `<Contents><Key>tenants/a/files/kept</Key></Contents>`
		versions = `<Version><Key>tenants/a/files/kept</Key><VersionId>v1</VersionId></Version>
<DeleteMarker><Key>tenants/a/files/kept</Key><VersionId>marker1</VersionId></DeleteMarker>`
	)
	for _, tc := range []struct {
		name               string
		supportsVersioning bool
		deleteResult       string
		ignoresDeletion    bool
		keepsVersions      bool
		wantDeleted        []string
		wantErr            bool
	}{
		{
			name: "with versions", supportsVersioning: true,
			wantDeleted: []string{
				"tenants/a/files/kept ", "tenants/a/files/kept v1", "tenants/a/files/kept marker1",
			},
		},
		{
			name: "kept versions", supportsVersioning: true,
			deleteResult:  `<Error><Key>tenants/a/files/kept</Key><Code>InvalidArgument</Code></Error>`,
			keepsVersions: true,
			wantDeleted: []string{
				"tenants/a/files/kept ", "tenants/a/files/kept v1", "tenants/a/files/kept marker1",
			},
			wantErr: true,
		},
		{
			name:        "storage without versioning",
			wantDeleted: []string{"tenants/a/files/kept "},
		},
		{
			name:         "refused deletion",
			deleteResult: `<Error><Key>tenants/a/files/kept</Key><Code>AccessDenied</Code></Error>`,
			wantDeleted:  []string{"tenants/a/files/kept "},
			wantErr:      true,
		},
		{
			name:            "ignored deletion",
			deleteResult:    `<Error><Key>tenants/a/files/kept</Key><Code>NoSuchVersion</Code></Error>`,
			ignoresDeletion: true,
			wantDeleted:     []string{"tenants/a/files/kept "},
			wantErr:         true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deleted []string
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				query := req.URL.Query()
				switch {
				case req.Method == http.MethodPost && query.Has("delete"):
					var body struct {
						Object []struct{ Key, VersionId string }
					}
					if err := xml.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					for _, objectx := range body.Object {
						deleted = append(deleted, objectx.Key+" "+objectx.VersionId)
					}
					_, _ = fmt.Fprintf(rw, "<DeleteResult>%s</DeleteResult>", tc.deleteResult)
				case req.Method != http.MethodGet || query.Get("prefix") != "tenants/a/":
					t.Errorf("unexpected S3 request: %s %s", req.Method, req.URL)
					rw.WriteHeader(http.StatusBadRequest)
				case !query.Has("versions"):
					contents := object
					if len(deleted) > 0 && !tc.ignoresDeletion {
						contents = ""
					}
					_, _ = fmt.Fprintf(rw, "<ListBucketResult>%s</ListBucketResult>", contents)
				case tc.supportsVersioning:
					contents := versions
					if len(deleted) > 1 && !tc.keepsVersions {
						contents = ""
					}
					_, _ = fmt.Fprintf(rw, "<ListVersionsResult>%s</ListVersionsResult>", contents)
				default:
					rw.WriteHeader(http.StatusNotImplemented)
					_, _ = io.WriteString(rw, "<Error><Code>NotImplemented</Code></Error>")
				}
			}))
			defer server.Close()
			client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
				Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
				Region: "us-east-1",
			})
			if err != nil {
				t.Fatalf("create S3 client: %v", err)
			}
			fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}

			err = fileSystemx.UnsafeRemoveTenantObjects(t.Context(), "a")
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v, want error %t", err, tc.wantErr)
			}
			if !slices.Equal(deleted, tc.wantDeleted) {
				t.Fatalf("deleted %q, want %q", deleted, tc.wantDeleted)
			}
		})
	}
}

// An empty ID would be the prefix of the objects of all tenants.
func TestS3FileSystemRemovesNoObjectsWithoutAnID(t *testing.T) {
	fileSystemx := &S3FileSystem{}
	if err := fileSystemx.UnsafeRemoveTenantObjects(t.Context(), ""); err == nil {
		t.Error("expected an error for a tenant without an ID")
	}
	if err := fileSystemx.UnsafeRemoveAccountObjects(t.Context(), ""); err == nil {
		t.Error("expected an error for an account without an ID")
	}
}

func TestS3FileSystemUnsafeObjectSizesListsAllPagesBelowPrefix(t *testing.T) {
	pages := map[string]string{
		"":     `<Contents><Key>tenants/a/files/first.gz.age</Key><Size>3</Size></Contents><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken>`,
		"next": `<Contents><Key>tenants/a/files/second.gz.age</Key><Size>5</Size></Contents><IsTruncated>false</IsTruncated>`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		query := req.URL.Query()
		if req.Method != http.MethodGet || query.Get("list-type") != "2" || query.Get("prefix") != "tenants/a/files/" {
			t.Errorf("unexpected S3 request: %s %s", req.Method, req.URL.String())
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprintf(rw, `<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>bucket</Name><Prefix>tenants/a/files/</Prefix><MaxKeys>1</MaxKeys>%s
</ListBucketResult>`, pages[query.Get("continuation-token")])
	}))
	defer server.Close()

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("create S3 client: %v", err)
	}
	fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}

	sizesByObjectName, err := fileSystemx.UnsafeObjectSizes(context.Background(), "tenants/a/files/")
	if err != nil {
		t.Fatalf("object sizes: %v", err)
	}

	expected := map[string]int64{
		"tenants/a/files/first.gz.age":  3,
		"tenants/a/files/second.gz.age": 5,
	}
	if !maps.Equal(sizesByObjectName, expected) {
		t.Fatalf("expected %v, got %v", expected, sizesByObjectName)
	}
}

func TestS3FileSystemCopyFallsBackToStreamedPut(t *testing.T) {
	const contents = "data"
	checksum := sha256.Sum256([]byte(contents))
	storageSHA256 := hex.EncodeToString(checksum[:])
	objects := map[string][]byte{"/bucket/source": []byte(contents)}
	var objectsMu sync.RWMutex
	var copyRequests atomic.Int32
	var putRequests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPut && req.Header.Get("X-Amz-Copy-Source") != "" {
			copyRequests.Add(1)
			rw.Header().Set("Content-Type", "application/xml")
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(rw, `<Error><Code>InvalidRequest</Code><Message>copy unavailable</Message></Error>`)
			return
		}

		switch req.Method {
		case http.MethodHead:
			objectsMu.RLock()
			contents, ok := objects[req.URL.Path]
			objectsMu.RUnlock()
			if !ok {
				rw.WriteHeader(http.StatusNotFound)
				return
			}
			rw.Header().Set("Content-Length", fmt.Sprint(len(contents)))
			rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		case http.MethodGet:
			objectsMu.RLock()
			contents, ok := objects[req.URL.Path]
			objectsMu.RUnlock()
			if !ok {
				rw.WriteHeader(http.StatusNotFound)
				return
			}
			rw.Header().Set("Content-Length", fmt.Sprint(len(contents)))
			rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
			_, _ = rw.Write(contents)
		case http.MethodPut:
			contents, err := io.ReadAll(req.Body)
			if err != nil {
				t.Errorf("read put body: %v", err)
				rw.WriteHeader(http.StatusInternalServerError)
				return
			}
			if req.Header.Get("Content-Encoding") == "aws-chunked" {
				lineEnd := bytes.Index(contents, []byte("\r\n"))
				if lineEnd < 0 {
					t.Error("invalid aws-chunked body")
					rw.WriteHeader(http.StatusInternalServerError)
					return
				}
				chunkHeader := strings.SplitN(string(contents[:lineEnd]), ";", 2)[0]
				chunkSize, err := strconv.ParseInt(chunkHeader, 16, 64)
				if err != nil {
					t.Errorf("parse aws chunk size: %v", err)
					rw.WriteHeader(http.StatusInternalServerError)
					return
				}
				contents = contents[lineEnd+2 : lineEnd+2+int(chunkSize)]
			}
			putRequests.Add(1)
			objectsMu.Lock()
			objects[req.URL.Path] = contents
			objectsMu.Unlock()
			rw.Header().Set("ETag", `"etag"`)
		default:
			t.Errorf("unexpected S3 request: %s %s", req.Method, req.URL.String())
			rw.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("create S3 client: %v", err)
	}
	fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}
	storedFile := &enttenant.StoredFile{SizeInStorage: 4, Sha256: storageSHA256}

	if err := fileSystemx.copyVerifiedTemporaryTenantObject(
		context.Background(),
		storedFile,
		"source",
		"destination",
	); err != nil {
		t.Fatalf("copy with streamed fallback: %v", err)
	}
	if copyRequests.Load() != 1 || putRequests.Load() != 1 {
		t.Fatalf("expected one copy and one streamed put, got copy=%d put=%d", copyRequests.Load(), putRequests.Load())
	}
	objectsMu.RLock()
	destinationContents := string(objects["/bucket/destination"])
	objectsMu.RUnlock()
	if destinationContents != contents {
		t.Fatalf("unexpected destination contents: %q", destinationContents)
	}
}

func TestPersistTemporaryTenantFilePreservesDestinationOnVerificationFailure(t *testing.T) {
	checksum := sha256.Sum256([]byte("data"))
	for _, tc := range []struct {
		name        string
		firstStatus int
		wantCopies  int32
	}{
		{"destination unreadable", http.StatusForbidden, 0},
		{"copy cannot be read back", http.StatusNotFound, 1},
		{"destination corrupt and source unreadable", http.StatusOK, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var copies, otherWrites atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
				switch {
				case req.Method == http.MethodPut && req.Header.Get("X-Amz-Copy-Source") != "":
					copies.Add(1)
					_, _ = io.WriteString(rw, `<CopyObjectResult><LastModified>2006-01-02T15:04:05Z</LastModified><ETag>"etag"</ETag></CopyObjectResult>`)
					return
				case req.Method != http.MethodGet && req.Method != http.MethodHead:
					otherWrites.Add(1)
				case req.URL.Path == "/bucket/tenants/final/object" && copies.Load() == 0:
					switch tc.firstStatus {
					case http.StatusNotFound:
						rw.WriteHeader(http.StatusNotFound)
						_, _ = io.WriteString(rw, `<Error><Code>NoSuchKey</Code></Error>`)
						return
					case http.StatusOK:
						rw.Header().Set("Content-Length", "4")
						rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
						_, _ = io.WriteString(rw, "oops")
						return
					}
				}
				rw.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(rw, `<Error><Code>AccessDenied</Code></Error>`)
			}))
			defer server.Close()

			client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
				Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
				Region: "us-east-1",
			})
			if err != nil {
				t.Fatal(err)
			}
			fs := &S3FileSystem{client: client, bucketName: "bucket"}
			storedFile := &enttenant.StoredFile{
				SizeInStorage: 4, Sha256: hex.EncodeToString(checksum[:]),
				StoragePath: "tenants/final", StorageFilename: "object",
				TemporaryStoragePath: "tenants/tmp", TemporaryStorageFilename: "object",
			}
			if err := fs.PersistTemporaryTenantFile(context.Background(), nil, storedFile); err == nil {
				t.Fatal("expected a retryable verification error")
			}
			if copies.Load() != tc.wantCopies || otherWrites.Load() != 0 {
				t.Fatalf("copy attempts = %d, want %d, other writes or deletions = %d, want 0",
					copies.Load(), tc.wantCopies, otherWrites.Load())
			}
		})
	}
}

type panickingUploadReader struct{}

func (panickingUploadReader) Read([]byte) (int, error) {
	panic("private upload contents")
}

func newFileSystemRejectingUploads(t *testing.T, onUpload func()) *S3FileSystem {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPost {
			if onUpload != nil {
				onUpload()
			}
			rw.WriteHeader(http.StatusForbidden)
			return
		}
		rw.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	return &S3FileSystem{client: client, bucketName: "bucket", disableFileEncryption: true}
}

func TestUploadRetainsReadErrorWhenStorageAlsoFails(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	// Fail the input as the server rejects the multipart upload.
	fs := newFileSystemRejectingUploads(t, func() {
		if err := writer.CloseWithError(io.ErrUnexpectedEOF); err != nil {
			t.Error(err)
		}
	})
	err := fs.UnsafeUploadBlobToStorageLocation(t.Context(), nil, reader,
		"test.txt", "tenants/test/files", "object.txt.gz.age")
	requireHTTPErrorStatus(t, err, http.StatusBadRequest)
}

func TestUploadKeepsPanicValuesOutOfLogsAndErrors(t *testing.T) {
	fs := newFileSystemRejectingUploads(t, nil)
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	err := fs.UnsafeUploadBlobToStorageLocation(t.Context(), nil, panickingUploadReader{},
		"test.txt", "tenants/test/files", "object.txt.gz.age")
	if err == nil || strings.Contains(err.Error(), "private upload contents") ||
		strings.Contains(output.String(), "private upload contents") {
		t.Error("failed upload must not expose the panic value")
	}
	if !strings.Contains(output.String(), "panic_type=string") {
		t.Error("missing upload panic type")
	}
}

func TestS3FileSystemEstablishesMissingStoredSHA256(t *testing.T) {
	const contents = "data"
	checksum := sha256.Sum256([]byte(contents))
	storageSHA256 := hex.EncodeToString(checksum[:])
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Length", "4")
		rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		_, _ = io.WriteString(rw, contents)
	}))
	defer server.Close()

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("create S3 client: %v", err)
	}
	tenantClient := enttenanttest.Open(t, "sqlite3", "file:missing-stored-sha?mode=memory&cache=shared&_fk=1")
	defer func() {
		if err := tenantClient.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	storedFile := tenantClient.StoredFile.Create().
		SetFilename("document.pdf").
		SetSize(4).
		SetSizeInStorage(4).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("object").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("object").
		SetUploadSucceededAt(time.Now()).
		SaveX(ctx)
	fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}

	updated, err := fileSystemx.ensureStoredFileSHA256(ctx, storedFile, "object")
	if err != nil {
		t.Fatalf("establish missing stored SHA-256: %v", err)
	}
	if updated.Sha256 != storageSHA256 {
		t.Fatalf("expected SHA-256 %q, got %q", storageSHA256, updated.Sha256)
	}
	if reloaded := tenantClient.StoredFile.GetX(ctx, storedFile.ID); reloaded.Sha256 != storageSHA256 {
		t.Fatalf("expected persisted SHA-256 %q, got %q", storageSHA256, reloaded.Sha256)
	}
}

func TestS3FileSystemVerifyObjectDoesNotRequireChecksumHead(t *testing.T) {
	const contents = "data"
	checksum := sha256.Sum256([]byte(contents))
	storageSHA256 := hex.EncodeToString(checksum[:])

	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodHead && req.Header.Get("X-Amz-Checksum-Mode") != "" {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		rw.Header().Set("Content-Length", "4")
		rw.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		if req.Method == http.MethodGet {
			_, _ = io.WriteString(rw, contents)
		}
	}))
	defer server.Close()

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("create S3 client: %v", err)
	}
	fileSystemx := &S3FileSystem{client: client, bucketName: "bucket"}

	if err := fileSystemx.verifyObject(context.Background(), "object", 4, storageSHA256); err != nil {
		t.Fatalf("verify object without checksum HEAD support: %v", err)
	}
}

func TestMaxBytesReaderAcceptsExactLimitAndRejectsFirstExtraByte(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		max     int64
		want    string
		wantErr error
	}{
		{name: "below", body: "ab", max: 3, want: "ab"},
		{name: "exact", body: "abc", max: 3, want: "abc"},
		{name: "over", body: "abcd", max: 3, want: "abc", wantErr: errUploadTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &maxBytesReader{r: strings.NewReader(tc.body), max: tc.max}
			got, err := io.ReadAll(reader)
			if string(got) != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, string(got))
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got %v", tc.wantErr, err)
			}
		})
	}
}

func newS3FileSystemMainContext(t *testing.T, globalLimitMib int64) (*S3FileSystem, *ctxx.MainContext, func()) {
	t.Helper()

	oldIdentity := encryptor.NilableX25519MainIdentity
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("generate test identity: %v", err)
	}
	encryptor.NilableX25519MainIdentity = identity

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared&_fk=1", strings.ReplaceAll(t.Name(), "/", "_"))
	mainDB := entmaintest.Open(t, "sqlite3", dsn)

	mainDB.SystemConfig.Create().
		SetX25519Identity([]byte("identity")).
		SetIsIdentityEncryptedWithPassphrase(false).
		SetS3Endpoint("http://localhost").
		SetS3AccessKeyID("access-key").
		SetS3SecretAccessKey(entx.NewEncryptedString("secret")).
		SetS3BucketName("bucket").
		SetTLSEnableAutocert(false).
		SetTLSCertFilepath("").
		SetTLSPrivateKeyFilepath("").
		SetTLSAutocertEmail("").
		SetTLSAutocertHosts([]string{}).
		SetMaxUploadSizeMib(globalLimitMib).
		SaveX(context.Background())

	mainTx, err := mainDB.Tx(context.Background())
	if err != nil {
		t.Fatalf("start main transaction: %v", err)
	}

	mainCtx := &ctxx.MainContext{
		Context: context.Background(),
		VisitorContext: &ctxx.VisitorContext{
			Context: context.Background(),
			MainTx:  mainTx,
		},
	}

	fileSystemx := &S3FileSystem{}

	cleanup := func() {
		if err := mainTx.Rollback(); err != nil {
			t.Fatalf("rollback main transaction: %v", err)
		}
		if err := mainDB.Close(); err != nil {
			t.Fatalf("close main db: %v", err)
		}
		encryptor.NilableX25519MainIdentity = oldIdentity
	}

	return fileSystemx, mainCtx, cleanup
}

func requireHTTPErrorStatus(t *testing.T, err error, expectedStatus int) *e.HTTPError {
	t.Helper()

	if err == nil {
		t.Fatalf("expected error with status %d", expectedStatus)
	}

	httpErr, ok := err.(*e.HTTPError)
	if !ok {
		t.Fatalf("expected HTTPError, got %T", err)
	}
	if httpErr.StatusCode() != expectedStatus {
		t.Fatalf("expected status %d, got %d", expectedStatus, httpErr.StatusCode())
	}

	return httpErr
}
