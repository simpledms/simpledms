package scheduler

import (
	"encoding/xml"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

// testObjectStore is a minimal S3 bucket for scheduler tests. It lists the objects it holds,
// has no object versions, deletes like S3 (a missing object is no error) and records which
// listings and deletions were requested.
type testObjectStore struct {
	mutex        sync.Mutex
	objects      map[string]time.Time // key -> last modified
	failDelete   func(key string) bool
	listRequests int
	deletedKeys  []string
}

func newTestObjectStore(t *testing.T) (*testObjectStore, *minio.Client) {
	t.Helper()
	store := &testObjectStore{objects: make(map[string]time.Time)}
	return store, newTestS3Client(t, store.serveHTTP)
}

// newTestScheduler builds a scheduler as production does, over the given DBs and an empty stub
// bucket, and without Tika, Xberg and Gotenberg.
func newTestScheduler(
	t *testing.T,
	mainDB *sqlx.MainDB,
	tenantDBs *tenantdbs.TenantDBs,
) *Scheduler {
	t.Helper()
	_, client := newTestObjectStore(t)
	return NewScheduler(newTestInfra(t, client), mainDB, tenantDBs, client, "bucket", nil, nil, nil)
}

// newTestTenantDBs registers tenantDB as the DB of tenant 1.
func newTestTenantDBs(tenantDB *sqlx.TenantDB) *tenantdbs.TenantDBs {
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	return tenantDBs
}

// newEmptyTestObjectStoreInfra returns an Infra on an empty bucket, in which deleting an object
// always succeeds.
func newEmptyTestObjectStoreInfra(t *testing.T) *common.Infra {
	t.Helper()
	_, client := newTestObjectStore(t)
	return newTestInfra(t, client)
}

// newTestInfra returns an Infra whose file system works on the given S3 client, as in
// production.
func newTestInfra(t *testing.T, client *minio.Client) *common.Infra {
	t.Helper()
	fileSystem := filesystem.NewS3FileSystem(
		client,
		"bucket",
		filesystem.NewFileSystem(), //nolint:staticcheck // S3FileSystem requires it.
		false,
		nil,
	)
	return common.NewInfra(nil, t.TempDir(), fileSystem, nil, nil, nil)
}

func (qq *testObjectStore) put(key string, lastModified time.Time) {
	qq.mutex.Lock()
	defer qq.mutex.Unlock()
	qq.objects[key] = lastModified
}

func (qq *testObjectStore) listCount() int {
	qq.mutex.Lock()
	defer qq.mutex.Unlock()
	return qq.listRequests
}

func (qq *testObjectStore) deleted() []string {
	qq.mutex.Lock()
	defer qq.mutex.Unlock()
	deletedKeys := append([]string(nil), qq.deletedKeys...)
	sort.Strings(deletedKeys)
	return deletedKeys
}

func (qq *testObjectStore) serveHTTP(rw http.ResponseWriter, req *http.Request) {
	qq.mutex.Lock()
	defer qq.mutex.Unlock()

	key := strings.TrimPrefix(strings.TrimPrefix(req.URL.Path, "/bucket"), "/")
	query := req.URL.Query()
	switch {
	case req.Method == http.MethodDelete && key != "":
		qq.deletedKeys = append(qq.deletedKeys, key)
		if qq.failDelete != nil && qq.failDelete(key) {
			rw.WriteHeader(http.StatusForbidden)
			return
		}
		delete(qq.objects, key)
		rw.WriteHeader(http.StatusNoContent)
	case req.Method == http.MethodGet && key == "" && query.Has("versions"):
		writeTestXML(rw, testListVersionsResult{Name: "bucket", Prefix: query.Get("prefix")})
	case req.Method == http.MethodGet && key == "" && query.Get("list-type") == "2":
		qq.listRequests++
		writeTestXML(rw, qq.listResult(query.Get("prefix")))
	default:
		rw.WriteHeader(http.StatusNotFound)
	}
}

func (qq *testObjectStore) listResult(prefix string) testListBucketResult {
	result := testListBucketResult{Name: "bucket", Prefix: prefix, MaxKeys: 1000}
	keys := make([]string, 0, len(qq.objects))
	for key := range qq.objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		result.Contents = append(result.Contents, testObject{
			Key:          key,
			LastModified: qq.objects[key].UTC().Format("2006-01-02T15:04:05.000Z"),
			ETag:         `"etag"`,
			Size:         1,
		})
	}
	result.KeyCount = len(result.Contents)
	return result
}

type testListBucketResult struct {
	XMLName     xml.Name     `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name        string       `xml:"Name"`
	Prefix      string       `xml:"Prefix"`
	KeyCount    int          `xml:"KeyCount"`
	MaxKeys     int          `xml:"MaxKeys"`
	IsTruncated bool         `xml:"IsTruncated"`
	Contents    []testObject `xml:"Contents"`
}

type testObject struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
}

type testListVersionsResult struct {
	XMLName     xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListVersionsResult"`
	Name        string   `xml:"Name"`
	Prefix      string   `xml:"Prefix"`
	IsTruncated bool     `xml:"IsTruncated"`
}

func writeTestXML(rw http.ResponseWriter, value any) {
	rw.Header().Set("Content-Type", "application/xml")
	_, _ = rw.Write([]byte(xml.Header))
	_ = xml.NewEncoder(rw).Encode(value)
}
