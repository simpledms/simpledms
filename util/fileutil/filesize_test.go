package fileutil

import "testing"

// Sizes use binary units like the upload limits, so both show the same number for a file.
func TestFormatSizeUsesBinaryUnits(t *testing.T) {
	for bytes, want := range map[int64]string{
		0:                      "0 B",
		1023:                   "1023 B",
		58239:                  "56.9 KiB",
		100 * 1024 * 1024:      "100.0 MiB",
		5 * 1024 * 1024 * 1024: "5.0 GiB",
		1 << 40:                "1.0 TiB",

		// A value that rounds up to the next unit is shown in that unit.
		1<<20 - 1: "1.0 MiB",
		1<<30 - 1: "1.0 GiB",
		1<<40 - 1: "1.0 TiB",
	} {
		if got := FormatSize(bytes); got != want {
			t.Errorf("FormatSize(%d) = %q, want %q", bytes, got, want)
		}
	}
}
