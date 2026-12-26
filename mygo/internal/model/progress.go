package model

import "fmt"

// DownloadProgress reports incremental download bytes and smoothed throughput
// for app self-updates and plugin package downloads.
type DownloadProgress struct {
	Downloaded  int64
	Total       int64 // <= 0 when Content-Length is unknown
	BytesPerSec float64
	Done        bool // true once the download finished and install/extract begins
}

// FormatSpeed formats a byte-per-second throughput for logs and UI status.
func FormatSpeed(bytesPerSec float64) string {
	switch {
	case bytesPerSec <= 0:
		return "0 B/s"
	case bytesPerSec >= 1<<20:
		return fmt.Sprintf("%.1f MB/s", bytesPerSec/(1<<20))
	case bytesPerSec >= 1<<10:
		return fmt.Sprintf("%.0f KB/s", bytesPerSec/(1<<10))
	default:
		return fmt.Sprintf("%.0f B/s", bytesPerSec)
	}
}
