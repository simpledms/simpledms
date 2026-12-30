package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

func TestTimesOfFilesUseTheTimeZoneOfTheBrowser(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "time-zone")
	location, err := time.LoadLocation("Asia/Kathmandu")
	if err != nil {
		t.Fatal(err)
	}
	var fileID, uploadedAt string
	documentTypeInSpace(t, h, fixture, func(sc *ctxx.SpaceContext) {
		filex := createRegularFileForTest(sc, sc.SpaceRootDir().ID, "letter.pdf").Data
		fileID = filex.PublicID.String()
		uploadedAt = filex.CreatedAt.In(location).Format("2006-01-02, 15:04")
		storedFilex := sc.TTx.StoredFile.Create().
			SetFilename("letter.pdf").
			SetSize(1).
			SetSizeInStorage(1).
			SetStorageType(storagetype.S3).
			SetStoragePath("tenant/final").
			SetStorageFilename("letter.pdf").
			SetTemporaryStoragePath("tenant/tmp").
			SetTemporaryStorageFilename("letter.pdf").
			SetUploadStartedAt(time.Now()).
			SetUploadSucceededAt(time.Now()).
			SaveX(sc)
		sc.TTx.FileVersion.Create().SetFileID(filex.ID).SetStoredFileID(storedFilex.ID).
			SetVersionNumber(1).ExecX(sc)
	})

	form := url.Values{"CurrentDirID": {fixture.rootID}, "FileID": {fileID}}
	req := httptest.NewRequest(
		http.MethodPost,
		h.actions.Browse.FileInfoPartial.Endpoint(),
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", route.Browse(
		fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID,
	))
	req.Header.Set("X-Client-Timezone", location.String())
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
	rr := httptest.NewRecorder()
	h.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body)
	}
	if !strings.Contains(rr.Body.String(), uploadedAt) {
		t.Errorf("response does not contain %q", uploadedAt)
	}
}

// Only HTMX requests can carry the header, so a full page load would show other times than the
// same page after navigating inside the app.
func TestFullPageLoadsUseTheTimeZoneOfTheBrowser(t *testing.T) {
	harness := newActionTestHarness(t)

	for _, tc := range []struct {
		name   string
		header string
		cookie string
		want   string
	}{
		{
			name:   "HTMX request",
			header: "Asia/Tokyo",
			cookie: "Europe/Zurich",
			want:   "Asia/Tokyo",
		},
		{
			name:   "full page load",
			cookie: "Asia/Tokyo",
			want:   "Asia/Tokyo",
		},
		{
			name: "first page load",
			want: time.Local.String(),
		},
		{
			name:   "unknown time zone",
			cookie: "Atlantis/Center",
			want:   time.Local.String(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				req.Header.Set("X-Client-Timezone", tc.header)
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "simpledms_timezone", Value: tc.cookie})
			}
			if got := harness.router.newVisitorContext(req, nil).Location.String(); got != tc.want {
				t.Errorf("time zone = %q, want %q", got, tc.want)
			}
		})
	}
}
