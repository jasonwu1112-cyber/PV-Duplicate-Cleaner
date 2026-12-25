package engine

// v3.1 additions: BLAKE3 exact hash, EXIF GPS same-place grouping,
// screenshot classification, broken-file report helpers.
// Safety order (spec §10): these only add groups/labels/reports;
// deletion semantics are unchanged.

import (
	"crypto/md5"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"lukechampine.com/blake3"
)

func blake3Hex(data []byte) string {
	return fmt.Sprintf("%x", blake3.Sum256(data))
}

var hashBufPool = sync.Pool{New: func() any {
	b := make([]byte, 1<<20)
	return &b
}}

// fileHashes computes MD5 (dual-write compat) and BLAKE3 (exact hash)
// in one streaming pass.
func fileHashes(path string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	mh := md5.New()
	bh := blake3.New(32, nil)
	// 1MiB pooled buffer (v3.2): io.Copy's 32KiB default meant a
	// syscall + two hash Writes per 32KiB of video; hashes are
	// identical regardless of chunking.
	buf := hashBufPool.Get().(*[]byte)
	defer hashBufPool.Put(buf)
	if _, err := io.CopyBuffer(io.MultiWriter(mh, bh), f, *buf); err != nil {
		return "", "", err
	}
	return fmt.Sprintf("%x", mh.Sum(nil)), fmt.Sprintf("%x", bh.Sum(nil)), nil
}

// exactHashEqual: BLAKE3 is authoritative when both sides have it;
// MD5 is the fallback for pre-v3.1 cached features.
func exactHashEqual(aB3, bB3, aMD5, bMD5 string) bool {
	if aB3 != "" && bB3 != "" {
		return aB3 == bB3
	}
	return aMD5 != "" && aMD5 == bMD5
}

// samePlaceMatch implements spec §2.2: capture time within 2s, GPS
// within 50m, phash distance ≤16. Returns the phash-based similarity.
func samePlaceMatch(a, b *Photo) (bool, float64) {
	return samePlaceMatchH(a, b, hashesOf(a), hashesOf(b))
}

func samePlaceMatchH(a, b *Photo, ha, hb variantHashes) (bool, float64) {
	if !a.HasGPS || !b.HasGPS {
		return false, 0
	}
	da, okA := a.parsedDate()
	db, okB := b.parsedDate()
	if !okA || !okB {
		return false, 0
	}
	if math.Abs(da.Sub(db).Seconds()) > 2 {
		return false, 0
	}
	if haversineM(a.GPSLat, a.GPSLon, b.GPSLat, b.GPSLon) > 50 {
		return false, 0
	}
	p, d, ah := hashDistancesH(ha, hb)
	if p > 16 {
		return false, 0
	}
	color, pix := bestColorPix(a, b)
	return true, SimilarityPct(p, d, ah, color, pix)
}

func haversineM(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371000.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp := (lat2 - lat1) * math.Pi / 180
	dl := (lon2 - lon1) * math.Pi / 180
	h := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * R * math.Asin(math.Sqrt(h))
}

var screenResolutions = map[[2]int]bool{
	{1170, 2532}: true, {1179, 2556}: true, {1206, 2622}: true,
	{1284, 2778}: true, {1290, 2796}: true, {1320, 2868}: true,
	{1080, 1920}: true, {1080, 2340}: true, {1080, 2400}: true,
	{1440, 2560}: true, {1440, 3120}: true, {750, 1334}: true,
	{828, 1792}: true, {1125, 2436}: true, {1242, 2688}: true,
	{1920, 1080}: true, {2560, 1440}: true, {3840, 2160}: true,
	{1366, 768}: true, {1536, 864}: true, {2048, 2732}: true,
	{1668, 2388}: true, {1640, 2360}: true,
}

// isScreenshot: spec §3, any two of (no capture date, screenshot-like
// name at a screen resolution, PNG without camera EXIF date).
func isScreenshot(path, ext string, w, h int, dateSource string) bool {
	score := 0
	if dateSource == "" {
		score++
	}
	base := strings.ToLower(filepath.Base(path))
	nameLike := strings.Contains(base, "screenshot") || strings.Contains(base, "截圖") ||
		strings.Contains(base, "screen_shot") || strings.HasPrefix(base, "img_")
	if nameLike && (screenResolutions[[2]int{w, h}] || screenResolutions[[2]int{h, w}]) {
		score++
	}
	if ext == ".png" && dateSource != "exif" {
		score++
	}
	return score >= 2
}

// magicMismatch returns the detected format when magic bytes disagree
// with the extension family, else "".
func magicMismatch(data []byte, ext string) string {
	detected := ""
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		detected = "jpeg"
	case len(data) >= 8 && string(data[1:4]) == "PNG":
		detected = "png"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		detected = "gif"
	case len(data) >= 2 && string(data[:2]) == "BM":
		detected = "bmp"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		detected = "webp"
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		detected = "mp4-family"
	}
	if detected == "" {
		return ""
	}
	family := map[string]string{
		".jpg": "jpeg", ".jpeg": "jpeg", ".jfif": "jpeg",
		".png": "png", ".gif": "gif", ".bmp": "bmp", ".webp": "webp",
		".heic": "mp4-family", ".heif": "mp4-family", ".avif": "mp4-family",
	}
	if want, ok := family[ext]; ok && want != detected {
		return detected
	}
	return ""
}

// BrokenFile is one report-only entry (spec §4): never grouped, never
// moved, never counted as savable space.
type BrokenFile struct {
	Path  string
	Kind  string // "empty" | "decode" | "badext"
	Error string
}

func isSamePlaceReason(reason string) bool {
	return strings.HasPrefix(reason, "同時同地")
}

func groupHasSamePlace(cands []Item) bool {
	for _, c := range cands {
		if isSamePlaceReason(c.Reason) {
			return true
		}
	}
	return false
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	m, err := io.ReadFull(f, buf)
	return buf[:m], err
}
