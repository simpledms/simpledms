package fileutil

import (
	"fmt"
)

// FormatSize formats the given size in bytes to a human-readable string
// with appropriate unit suffix (B, KiB, MiB, GiB, TiB)
func FormatSize(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}

	size := float64(bytes) / 1024
	unit := "KiB"
	for _, nextUnit := range []string{"MiB", "GiB", "TiB"} {
		// From here on, one decimal place would round up to 1024.0.
		if size < 1023.95 {
			break
		}
		size /= 1024
		unit = nextUnit
	}
	return fmt.Sprintf("%.1f %s", size, unit)
}
