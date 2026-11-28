package webdav

import (
	"net/http/httptest"
	"slices"
	"testing"
)

var testFilesFolderNames = []string{"Files", "Dateien"}

func TestParseWebDAVPath(t *testing.T) {
	for _, tc := range []struct {
		path     string
		ok       bool
		file     bool
		files    bool
		segments []string
	}{
		{path: "/webdav/t/s/", ok: true},
		{path: "/webdav/t/s/Inbox/", ok: true},
		{path: "/webdav/t/s/Inbox/scan.pdf", ok: true, file: true},
		{path: "/webdav/t/s/inbox/scan.pdf"},
		{path: "/webdav/t/s/Inbox/nested/scan.pdf"},
		{path: "/webdav/t/s/Inbox/a%2fb.pdf"},
		{path: "/webdav/t/s/Inbox/a%5Cb.pdf"},
		{path: "/webdav/t/s/Files", ok: true, files: true},
		{path: "/webdav/t/s/Dateien/", ok: true, files: true},
		{
			path:     "/webdav/t/s/Files/Contracts/2026/offer.pdf",
			ok:       true,
			files:    true,
			segments: []string{"Contracts", "2026", "offer.pdf"},
		},
		{path: "/webdav/t/s/Files/Contracts/", ok: true, files: true, segments: []string{"Contracts"}},
		{path: "/webdav/t/s/files/offer.pdf"},
		{path: "/webdav/t/s/Fichiers/offer.pdf"},
		{path: "/webdav/t/s/Files/../Inbox/scan.pdf"},
		{path: "/webdav/t/s/Files/a//b.pdf"},
		{path: "/webdav/t/s/Files/a%2fb.pdf"},
	} {
		req := httptest.NewRequest("PROPFIND", tc.path, nil)
		got, ok := parseWebDAVPath(req, "/webdav/t/s", testFilesFolderNames)
		if ok != tc.ok || got.isFile != tc.file || got.isFiles != tc.files ||
			!slices.Equal(got.segments, tc.segments) {
			t.Fatalf("%s: got ok=%v file=%v files=%v segments=%q",
				tc.path, ok, got.isFile, got.isFiles, got.segments)
		}
	}
}

func TestParseWebDAVPathFilesFolderTranslationsShareCanonicalPath(t *testing.T) {
	english, _ := parseWebDAVSuffix("/Files/Contracts/offer.pdf", testFilesFolderNames)
	german, _ := parseWebDAVSuffix("/Dateien/Contracts/offer.pdf", testFilesFolderNames)
	if english.canonical != german.canonical {
		t.Fatalf("canonical paths differ: %q and %q", english.canonical, german.canonical)
	}
}

func TestParseWebDAVDestinationRejectsNetworkPathOtherHost(t *testing.T) {
	req := httptest.NewRequest("MOVE", "/webdav/t/s/Inbox/old.pdf", nil)
	req.Header.Set("Destination", "//other-host/webdav/t/s/Inbox/new.pdf")

	if _, ok := parseWebDAVDestination(req, "/webdav/t/s", testFilesFolderNames); ok {
		t.Fatal("network-path destination for another host was accepted")
	}
}
