package server

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
)

func TestMCPFiltersFiledDocumentsByFileType(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	server := httptest.NewServer(f.h.router)
	t.Cleanup(server.Close)
	client := f.connect(t, server.URL+"/mcp")
	f.inSpace(func(sc *ctxx.SpaceContext) {
		for _, name := range []string{"scan.PDF", "table.xlsx", "README", "pdf"} {
			createRegularFileForTest(sc, sc.SpaceRootDir().ID, name)
		}
	})

	var fileTypes []string
	for _, fileType := range callMCP(t, client, "list_file_types", nil)["file_types"].([]any) {
		fileTypes = append(fileTypes, fileType.(string))
	}
	if want := []string{".pdf", ".txt", ".xlsx", "none"}; !slices.Equal(fileTypes, want) {
		t.Errorf("file types = %v, want %v", fileTypes, want)
	}

	for _, test := range []struct {
		fileTypes []string
		want      string
	}{
		{[]string{".pdf"}, "kept.pdf, scan.PDF"},
		{[]string{".PDF", ".xlsx"}, "kept.pdf, scan.PDF, table.xlsx"},
		{[]string{"none"}, "README, pdf"},
		{[]string{".txt"}, ""}, // only in the Inbox
		{[]string{".%"}, ""},
	} {
		t.Run(strings.Join(test.fileTypes, " "), func(t *testing.T) {
			var names []string
			found := callMCP(t, client, "search_files", map[string]any{"file_types": test.fileTypes})
			for _, filex := range found["files"].([]any) {
				names = append(names, filex.(map[string]any)["name"].(string))
			}
			slices.Sort(names)
			if got := strings.Join(names, ", "); got != test.want {
				t.Errorf("found %q, want %q", got, test.want)
			}
		})
	}

	for _, invalid := range [][]string{
		{"pdf"}, {""}, {"."}, {"." + strings.Repeat("a", 255)}, slices.Repeat([]string{".pdf"}, 33),
	} {
		assertMCPToolErrorCode(
			t, client, "search_files", map[string]any{"file_types": invalid},
			"invalid_input", "Filter by at most 32 file types",
		)
	}
}
