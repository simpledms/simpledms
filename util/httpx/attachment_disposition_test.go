package httpx

import (
	"mime"
	"testing"
)

func TestAttachmentDispositionKeepsFilename(t *testing.T) {
	for _, filename := range []string{
		"Contract 2026.pdf",
		"Offerte Müller & Söhne.pdf",
		`Quote "final" 100%.pdf`,
		"a+b.pdf",
	} {
		disposition, params, err := mime.ParseMediaType(AttachmentDisposition(filename))
		if err != nil {
			t.Errorf("%q: %v", filename, err)
			continue
		}
		if disposition != "attachment" || params["filename"] != filename {
			t.Errorf("got %q with filename %q, want attachment with %q",
				disposition, params["filename"], filename)
		}
	}
}
