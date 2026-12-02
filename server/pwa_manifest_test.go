package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/simpledms/simpledms/ui/uix"
)

func TestPWAManifestHandlerMarksManifestNoIndex(t *testing.T) {
	rw := httptest.NewRecorder()
	NewPWAManifestHandler(testManifestFS(), false).Handler(
		rw,
		httptest.NewRequest(http.MethodGet, "/assets/manifest.json", nil),
	)

	if rw.Code != http.StatusOK {
		t.Fatalf("status %d", rw.Code)
	}
	if robotsTag := rw.Header().Get("X-Robots-Tag"); robotsTag != "noindex" {
		t.Fatalf("X-Robots-Tag = %q, want noindex", robotsTag)
	}
}

func TestPWAManifestBytesUsesDevNameOverrideInDevMode(t *testing.T) {
	t.Setenv(devPWANameEnvVar, "SimpleDMS Local")

	pwaManifestHandler := NewPWAManifestHandler(testManifestFS(), true)
	manifestBytes, err := pwaManifestHandler.manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}

	manifestData := parseManifestData(t, manifestBytes)
	if manifestData.Name != "SimpleDMS Local" {
		t.Fatalf("expected name %q, got %q", "SimpleDMS Local", manifestData.Name)
	}
	if manifestData.ShortName != "SimpleDMS Local" {
		t.Fatalf("expected short_name %q, got %q", "SimpleDMS Local", manifestData.ShortName)
	}
}

func TestPWAManifestBytesDoesNotOverrideOutsideDevMode(t *testing.T) {
	t.Setenv(devPWANameEnvVar, "SimpleDMS Local")

	pwaManifestHandler := NewPWAManifestHandler(testManifestFS(), false)
	manifestBytes, err := pwaManifestHandler.manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}

	manifestData := parseManifestData(t, manifestBytes)
	if manifestData.Name != "SimpleDMS" {
		t.Fatalf("expected name %q, got %q", "SimpleDMS", manifestData.Name)
	}
	if manifestData.ShortName != "SimpleDMS" {
		t.Fatalf("expected short_name %q, got %q", "SimpleDMS", manifestData.ShortName)
	}
}

func TestPWAManifestBytesDoesNotOverrideWhenEnvIsEmpty(t *testing.T) {
	t.Setenv(devPWANameEnvVar, "   ")

	pwaManifestHandler := NewPWAManifestHandler(testManifestFS(), true)
	manifestBytes, err := pwaManifestHandler.manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}

	manifestData := parseManifestData(t, manifestBytes)
	if manifestData.Name != "SimpleDMS" {
		t.Fatalf("expected name %q, got %q", "SimpleDMS", manifestData.Name)
	}
	if manifestData.ShortName != "SimpleDMS" {
		t.Fatalf("expected short_name %q, got %q", "SimpleDMS", manifestData.ShortName)
	}
}

func TestPWAManifestBytesRemovesInternalCommentKey(t *testing.T) {
	pwaManifestHandler := NewPWAManifestHandler(testManifestFS(), false)
	manifestBytes, err := pwaManifestHandler.manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}

	manifestData := map[string]any{}
	err = json.Unmarshal(manifestBytes, &manifestData)
	if err != nil {
		t.Fatalf("unmarshal manifest map: %v", err)
	}

	if _, found := manifestData[pwaManifestInternalCommentKey]; found {
		t.Fatalf("expected %q to be removed from served manifest", pwaManifestInternalCommentKey)
	}
}

func TestPWAManifestBytesCachesResult(t *testing.T) {
	t.Setenv(devPWANameEnvVar, "First Name")

	pwaManifestHandler := NewPWAManifestHandler(testManifestFS(), true)
	manifestBytes, err := pwaManifestHandler.manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}

	manifestData := parseManifestData(t, manifestBytes)
	if manifestData.Name != "First Name" {
		t.Fatalf("expected name %q, got %q", "First Name", manifestData.Name)
	}

	t.Setenv(devPWANameEnvVar, "Second Name")
	manifestBytes, err = pwaManifestHandler.manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}

	manifestData = parseManifestData(t, manifestBytes)
	if manifestData.Name != "First Name" {
		t.Fatalf("expected cached name %q, got %q", "First Name", manifestData.Name)
	}
}

// Chrome on Linux writes file handler MIME types into the user's shared MIME
// database, so a wildcard such as "application/*" would become the system-wide
// type of every listed extension.
func TestPWAManifestFileHandlersDeclareOnlyConcreteMIMETypes(t *testing.T) {
	assetsFS, err := uix.NewAssetsFS()
	if err != nil {
		t.Fatalf("assets fs: %v", err)
	}

	rw := httptest.NewRecorder()
	NewPWAManifestHandler(assetsFS, false).Handler(
		rw,
		httptest.NewRequest(http.MethodGet, "/assets/manifest.json", nil),
	)
	if rw.Code != http.StatusOK {
		t.Fatalf("status %d", rw.Code)
	}

	manifest := struct {
		FileHandlers []struct {
			Accept map[string][]string `json:"accept"`
		} `json:"file_handlers"`
	}{}
	err = json.Unmarshal(rw.Body.Bytes(), &manifest)
	if err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(manifest.FileHandlers) == 0 {
		t.Fatal("expected file handlers in manifest")
	}

	for _, fileHandler := range manifest.FileHandlers {
		for mimeType := range fileHandler.Accept {
			mediaType, subtype, found := strings.Cut(mimeType, "/")
			if !found || mediaType == "" || subtype == "" || strings.Contains(mimeType, "*") {
				t.Errorf("file handler accepts %q, want a concrete MIME type", mimeType)
			}
		}
	}
}

// Manifest icon paths are resolved by the browser against /assets/manifest.json, so a renamed
// asset only shows up as a missing icon on installed apps.
func TestPWAManifestIconsAreEmbeddedPNGs(t *testing.T) {
	assetsFS, err := uix.NewAssetsFS()
	if err != nil {
		t.Fatalf("assets fs: %v", err)
	}

	manifestBytes, err := NewPWAManifestHandler(assetsFS, false).manifestBytes()
	if err != nil {
		t.Fatalf("pwa manifest bytes: %v", err)
	}
	manifest := struct {
		Icons []struct {
			Src  string `json:"src"`
			Type string `json:"type"`
		} `json:"icons"`
	}{}
	err = json.Unmarshal(manifestBytes, &manifest)
	if err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(manifest.Icons) == 0 {
		t.Fatal("expected icons in manifest")
	}

	for _, icon := range manifest.Icons {
		iconBytes, err := fs.ReadFile(assetsFS, icon.Src)
		if err != nil {
			t.Errorf("icon %q: %v", icon.Src, err)
			continue
		}
		if contentType := http.DetectContentType(iconBytes); contentType != "image/png" || icon.Type != contentType {
			t.Errorf("icon %q declares type %q and contains %q, want image/png", icon.Src, icon.Type, contentType)
		}
	}
}

func testManifestFS() fstest.MapFS {
	return fstest.MapFS{
		"manifest.json": &fstest.MapFile{Data: []byte(`{"name":"SimpleDMS","short_name":"SimpleDMS","id":"/","x_simpledms_comment":"This file is processed by PWAManifestHandler before serving."}`)},
	}
}

type pwaManifestData struct {
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
}

func parseManifestData(t *testing.T, manifestBytes []byte) pwaManifestData {
	t.Helper()

	manifestData := pwaManifestData{}
	err := json.Unmarshal(manifestBytes, &manifestData)
	if err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}

	return manifestData
}
