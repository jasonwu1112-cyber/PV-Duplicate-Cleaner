package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Google Takeout sidecar JSON: each photo may sit next to a .json file
// holding photoTakenTime / creationTime. Many Takeout files (screenshots,
// AVIF/HEIC conversions, edited copies) have no EXIF date at all, so the
// sidecar date is the fallback capture time for the EXIF guard. Reading
// it is read-only pre-work: originals are never modified, so hashes and
// the Takeout backup stay intact.
//
// Sidecar naming seen in the wild:
//
//	photo.jpg.json                          (classic)
//	photo.json                              (extension replaced)
//	photo.jpg.supplemental-metadata.json    (newer Takeout)
func sidecarDate(photoPath string) string {
	ext := filepath.Ext(photoPath)
	candidates := []string{
		photoPath + ".json",
		strings.TrimSuffix(photoPath, ext) + ".json",
		photoPath + ".supplemental-metadata.json",
	}
	for _, c := range candidates {
		data, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		if d := parseSidecarDate(data); d != "" {
			return d
		}
	}
	return ""
}

func parseSidecarDate(data []byte) string {
	var doc struct {
		PhotoTakenTime *struct {
			Timestamp string `json:"timestamp"`
		} `json:"photoTakenTime"`
		CreationTime *struct {
			Timestamp string `json:"timestamp"`
		} `json:"creationTime"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return ""
	}
	for _, t := range []*struct {
		Timestamp string `json:"timestamp"`
	}{doc.PhotoTakenTime, doc.CreationTime} {
		if t == nil || t.Timestamp == "" {
			continue
		}
		sec, err := strconv.ParseInt(t.Timestamp, 10, 64)
		if err != nil || sec <= 0 {
			continue
		}
		// UTC formatting on both sides keeps guard comparisons exact;
		// the displayed date may differ from local time by the TZ offset.
		return time.Unix(sec, 0).UTC().Format("2006:01:02 15:04:05")
	}
	return ""
}
