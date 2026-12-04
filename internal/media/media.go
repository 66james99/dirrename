// Package media discovers media files and reads their capture date.
package media

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/evanoberholster/imagemeta"
)

// DefaultExtensions is the set of file extensions treated as media.
func DefaultExtensions() []string {
	return []string{
		"jpg", "jpeg", "png", "gif", "bmp", "webp",
		"heic", "heif", "avif", "tif", "tiff",
		"dng", "cr2", "cr3", "nef", "arw", "raf", "orf", "rw2", "srw", "pef",
		"mp4", "mov", "m4v", "avi", "mkv", "webm",
	}
}

// NormalizeExtensions cleans, de-duplicates and sorts an extension list.
func NormalizeExtensions(in []string) ([]string, error) {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		ext := strings.ToLower(strings.TrimSpace(raw))
		ext = strings.TrimPrefix(ext, ".")
		if ext == "" {
			continue
		}
		if strings.ContainsAny(ext, `/\:*?"<>| `) {
			return nil, fmt.Errorf("invalid media extension %q", raw)
		}
		if _, ok := seen[ext]; ok {
			continue
		}
		seen[ext] = struct{}{}
		out = append(out, ext)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one media extension is required")
	}
	sort.Strings(out)
	return out, nil
}

// ExtensionSet turns a normalized extension list into a lookup set.
func ExtensionSet(exts []string) map[string]bool {
	set := make(map[string]bool, len(exts))
	for _, ext := range exts {
		set[strings.ToLower(strings.TrimPrefix(ext, "."))] = true
	}
	return set
}

// IsMedia reports whether path has one of the configured extensions.
func IsMedia(path string, set map[string]bool) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	return set[ext]
}

// CaptureTime reads the preferred EXIF capture date. It returns ok=false when
// the file has no usable date; such files are ignored by the planner. Decode
// failures are treated as "no date" rather than fatal errors.
func CaptureTime(path string) (time.Time, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false, err
	}
	defer f.Close()

	ex, err := imagemeta.Decode(f)
	if err != nil {
		return time.Time{}, false, nil
	}
	t := ex.SelectedDate()
	if t.IsZero() {
		return time.Time{}, false, nil
	}
	if t.Year() < 1826 || t.Year() > 2200 {
		return time.Time{}, false, nil
	}
	// EXIF timestamps are wall-clock values with no reliable zone. Keeping
	// them in UTC avoids DST jumps and makes date arithmetic deterministic.
	wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
	return wall, true, nil
}
