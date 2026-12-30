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
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

func TestTimesOfFilesUseTheOrganizationTimeZone(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "time-zone")
	location, err := time.LoadLocation("Asia/Kathmandu")
	if err != nil {
		t.Fatal(err)
	}
	cmd := h.actions.Dashboard.SetTimeZoneCmd
	settings := route.OrganizationSettings(fixture.tenant.PublicID.String())
	response := fixture.browserAt(settings, cmd.Endpoint(), url.Values{"TimeZone": {location.String()}})
	if response.Code != http.StatusOK {
		t.Fatalf("change time zone: %d %s", response.Code, response.Body)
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
	req.Header.Set("X-Client-Timezone", "America/Toronto")
	req.AddCookie(&http.Cookie{Name: "simpledms_timezone", Value: "Europe/Zurich"})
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

func TestOnlyOwnersCanChangeTheOrganizationTimeZone(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage(
		route.OrganizationSettingsRoute(), h.actions.Dashboard.OrganizationSettingsPage.Handler,
	)
	f := newMCPFixtureWithWrites(t, h, "zone-settings")
	settings := route.OrganizationSettings(f.tenant.PublicID.String())
	cmd := h.actions.Dashboard.SetTimeZoneCmd
	page := f.get(settings)
	assertContains(t, page, "Europe/Zurich")
	if strings.Contains(page, "simpledms_timezone") || strings.Contains(page, "X-Client-Timezone") {
		t.Error("settings page still sends a browser time zone")
	}
	formURL := cmd.FormEndpoint() + "?wrapper=dialog"
	assertContains(t, page, formURL)
	dialog := f.browserAt(settings, formURL, nil)
	if dialog.Code != http.StatusOK {
		t.Fatalf("open time zone dialog: %d %s", dialog.Code, dialog.Body)
	}
	assertContains(t, dialog.Body.String(), `value="" selected>Use country default</option>`)
	set := func(zone string) int {
		return f.browserAt(settings, cmd.Endpoint(), url.Values{"TimeZone": {zone}}).Code
	}
	if code := set("Pacific/Auckland"); code != http.StatusOK {
		t.Fatalf("change zone: %d", code)
	}
	for _, zone := range []string{"Local", "Atlantis/Center"} {
		if code := set(zone); code != http.StatusBadRequest {
			t.Errorf("invalid zone %q: got %d, want 400", zone, code)
		}
	}
	assertContains(t, f.get(settings), "Pacific/Auckland")
	dialog = f.browserAt(settings, formURL, nil)
	assertContains(t, dialog.Body.String(), `value="Pacific/Auckland" selected`)
	if code := set(""); code != http.StatusOK {
		t.Fatalf("restore country default: %d", code)
	}
	assertContains(t, f.get(settings), "Europe/Zurich")
	dialog = f.browserAt(settings, formURL, nil)
	assertContains(t, dialog.Body.String(), `value="" selected>Use country default</option>`)
	documentTypeInSpace(t, h, f, func(sc *ctxx.SpaceContext) {
		sc.User.Update().SetRole(tenantrole.User).ExecX(sc)
	})
	if code := set("UTC"); code != http.StatusForbidden {
		t.Errorf("non-owner changed time zone: %d", code)
	}
	if code := f.browserAt(settings, cmd.FormEndpoint(), nil).Code; code != http.StatusForbidden {
		t.Errorf("non-owner opened form: %d", code)
	}
}

func TestPagesOutsideOrganizationsAlwaysUseUTC(t *testing.T) {
	h := newActionTestHarness(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Client-Timezone", "Asia/Tokyo")
	req.AddCookie(&http.Cookie{Name: "simpledms_timezone", Value: "Europe/Zurich"})
	if got := h.router.newVisitorContext(req, nil).Location(); got != time.UTC {
		t.Fatalf("visitor location = %v, want UTC", got)
	}
}

func TestOnlyOwnersCanChangeCountryAndOnlyTheDefaultZoneFollows(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage(
		route.OrganizationSettingsRoute(), h.actions.Dashboard.OrganizationSettingsPage.Handler,
	)
	f := newMCPFixtureWithWrites(t, h, "country-settings")
	settings := route.OrganizationSettings(f.tenant.PublicID.String())
	cmd := h.actions.Dashboard.SetCountryCmd
	formURL := cmd.FormEndpoint() + "?wrapper=dialog"
	assertContains(t, f.get(settings), formURL)
	dialog := f.browserAt(settings, formURL, nil)
	assertContains(t, dialog.Body.String(), `value="Switzerland" selected`)
	setCountry := func(value string, want int) {
		t.Helper()
		rr := f.browserAt(settings, cmd.Endpoint(), url.Values{"Country": {value}})
		if rr.Code != want {
			t.Fatalf("country %q: got %d, want %d", value, rr.Code, want)
		}
		if want == http.StatusOK && rr.Header().Get("HX-Trigger") != "organizationUpdated" {
			t.Error("country change did not refresh settings")
		}
	}
	setZone := func(zone string) {
		t.Helper()
		rr := f.browserAt(settings, h.actions.Dashboard.SetTimeZoneCmd.Endpoint(),
			url.Values{"TimeZone": {zone}})
		if rr.Code != http.StatusOK {
			t.Fatalf("time zone %q: got %d", zone, rr.Code)
		}
	}
	setCountry("Portugal", http.StatusOK)
	for _, invalid := range []string{"", "Unknown", "Atlantis"} {
		setCountry(invalid, http.StatusBadRequest)
	}
	page := f.get(settings)
	assertContains(t, page, "Portugal")
	assertContains(t, page, "Europe/Lisbon")
	setZone("Asia/Tokyo")
	setCountry("Germany", http.StatusOK)
	assertContains(t, f.get(settings), "Asia/Tokyo")
	setZone("")
	assertContains(t, f.get(settings), "Europe/Berlin")
	documentTypeInSpace(t, h, f, func(sc *ctxx.SpaceContext) {
		sc.User.Update().SetRole(tenantrole.User).ExecX(sc)
	})
	setCountry("Switzerland", http.StatusForbidden)
	if code := f.browserAt(settings, formURL, nil).Code; code != http.StatusForbidden {
		t.Errorf("non-owner opened form: %d", code)
	}
}
