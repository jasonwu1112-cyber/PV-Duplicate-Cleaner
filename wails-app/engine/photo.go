package engine

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// Similarity
// ---------------------------------------------------------------------------

// round1 rounds to 1 decimal with round-half-even, matching Python's
// round(x, 1).
func round1(x float64) float64 {
	return math.RoundToEven(x*10) / 10
}

// formatFloat1 formats a 1-decimal-rounded float the way Python's str()
// does, e.g. 100.0 -> "100.0", 98.9 -> "98.9".
func formatFloat1(x float64) string {
	return strconv.FormatFloat(round1(x), 'f', 1, 64)
}

// SimilarityPct converts hash distances into a 0-100% similarity,
// exactly like Python's similarity_pct:
//
//	hash_dist = (p*2 + d*1 + ah*0.5) / 3.5
//	score = 100 - hash_dist/64*100 - color*10 - pix*10
//
// pHash counts double, dHash single, aHash half; colour and pixel
// differences subtract up to 10 points each.
func SimilarityPct(p, d, ah int, color, pix float64) float64 {
	hashDist := (float64(p)*2.0 + float64(d)*1.0 + float64(ah)*0.5) / 3.5
	score := 100.0 - (hashDist / 64.0 * 100.0)
	score -= color * 10.0
	score -= pix * 10.0
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return round1(score)
}

// ---------------------------------------------------------------------------
// Photo
// ---------------------------------------------------------------------------

// PhotoVariant is one transformed view of a photo (original, rotations,
// flips, centre crops), with its hashes and signatures. Python's
// `variants` entries are (ph, dh, ah, color_sig, small).
type PhotoVariant struct {
	PHash uint64
	DHash uint64
	AHash uint64
	Color [48]float64
	Small []byte // 64x64 grayscale, raw 0..255 (pix diff divides by 255)
}

// Photo is a loaded photo with all its comparison data.
type Photo struct {
	Path       string
	MD5        string
	Blake3     string // exact hash (v3.1); MD5 kept for ignore/manifest dual-write
	GPSLat     float64
	GPSLon     float64
	HasGPS     bool
	ExifScore  int // EXIF tag count (completeness, v3.1.2 keep choice)
	Screenshot bool
	BadExt     string // magic-bytes format when it disagrees with extension, else ""
	Size       int64
	Ext        string
	Width      int
	Height     int
	// Date is the capture time: EXIF DateTimeOriginal (or DateTime
	// fallback), else the Google Takeout sidecar JSON photoTakenTime,
	// "" if neither exists. DateSource is "exif", "json" or "".
	Date       string
	DateSource string
	Sharp      float64
	// ModTime is the file mtime (UnixNano) at scan time, for cache
	// invalidation and move-time revalidation (v2.8).
	ModTime  int64
	Variants []PhotoVariant
	// Color is the base image's colour signature.
	Color [48]float64
}

// KeepScore orders photos for the "keep" choice. Order (v3.1.2, Jason
// 2026-12-25): timestamp correctness tier first (EXIF/creation > JSON >
// none), then EXIF completeness (a copy with more complete EXIF than
// the original may still be kept), then original filename over an
// accidental-copy name ("(1)", "- 複製", "- Copy" — copies are deleted
// first), then earlier date, resolution, size, sharpness, format bonus.
// Compared lexicographically.
type KeepScore struct {
	DateQuality int
	ExifScore   int
	CopyName    bool
	DateUnix    int64
	Resolution  int64
	Size        int64
	Sharp       float64
	Bonus       int
}

// Compare orders two keep scores like a Python tuple comparison.
func (k KeepScore) Compare(o KeepScore) int {
	if k.DateQuality != o.DateQuality {
		if k.DateQuality < o.DateQuality {
			return -1
		}
		return 1
	}
	if k.ExifScore != o.ExifScore {
		if k.ExifScore < o.ExifScore {
			return -1
		}
		return 1
	}
	if k.CopyName != o.CopyName {
		if k.CopyName {
			return -1
		}
		return 1
	}
	if c := compareDateScore(k.DateQuality, k.DateUnix, o.DateQuality, o.DateUnix); c != 0 {
		return c
	}
	if k.Resolution != o.Resolution {
		if k.Resolution < o.Resolution {
			return -1
		}
		return 1
	}
	if k.Size != o.Size {
		if k.Size < o.Size {
			return -1
		}
		return 1
	}
	if k.Sharp != o.Sharp {
		if k.Sharp < o.Sharp {
			return -1
		}
		return 1
	}
	if k.Bonus != o.Bonus {
		if k.Bonus < o.Bonus {
			return -1
		}
		return 1
	}
	return 0
}

// exifCompleteness is the keep-choice EXIF measure: the parsed tag
// count when known, else a coarse fallback from date source + GPS
// (manually built or pre-v3.1.2 features).
func (p *Photo) exifCompleteness() int {
	if p.ExifScore > 0 {
		return p.ExifScore
	}
	n := 0
	if p.DateSource == "exif" {
		n += 10
	}
	if p.HasGPS {
		n += 5
	}
	return n
}

// KeepScore returns this photo's keep score.
func (p *Photo) KeepScore() KeepScore {
	var fmtBonus int
	switch p.Ext {
	case ".heic", ".heif":
		fmtBonus = 30
	case ".png", ".tif", ".tiff":
		fmtBonus = 20
	}
	dq, dUnix := dateQuality(p.Date, p.DateSource)
	return KeepScore{
		DateQuality: dq,
		ExifScore:   p.exifCompleteness(),
		CopyName:    isCopyName(p.Path),
		DateUnix:    dUnix,
		Resolution:  int64(p.Width) * int64(p.Height),
		Size:        p.Size,
		Sharp:       p.Sharp,
		Bonus:       fmtBonus,
	}
}

// Resolution returns "WxH" for display.
func (p *Photo) Resolution() string {
	return fmt.Sprintf("%dx%d", p.Width, p.Height)
}

// hashVariant computes the hashes/signatures for one RGB view of the photo.
func hashVariant(rgb *rgbImage) PhotoVariant {
	g := toGray(rgb)
	ph, dh, ah := hashesForImage(g)
	return PhotoVariant{
		PHash: ph,
		DHash: dh,
		AHash: ah,
		Color: colorSig(rgb),
		Small: small64(g),
	}
}

// LoadPhoto loads a photo from disk and computes all its variants.
// It returns an error when the file cannot be read or decoded; callers
// record such files as failed instead of silently skipping them.
func LoadPhoto(path string) (*Photo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	p := &Photo{
		Path:    path,
		MD5:     fmt.Sprintf("%x", md5.Sum(data)),
		Blake3:  blake3Hex(data),
		Size:    fi.Size(),
		Ext:     strings.ToLower(filepath.Ext(path)),
		ModTime: fi.ModTime().UnixNano(),
	}
	rgb, err := decodePhoto(data, p.Ext, path)
	if err != nil {
		return nil, fmt.Errorf("cannot decode %s: %w", path, err)
	}
	// EXIF: orientation (transpose first, like Pillow's exif_transpose)
	// and capture time. JPEG only; other formats have no EXIF here.
	p.BadExt = magicMismatch(data, p.Ext)
	if p.Ext == ".jpg" || p.Ext == ".jpeg" || p.Ext == ".jfif" {
		ex := parseExif(data)
		p.Date = ex.date
		p.GPSLat, p.GPSLon, p.HasGPS = ex.gpsLat, ex.gpsLon, ex.hasGPS
		p.ExifScore = ex.score
		if p.Date != "" {
			p.DateSource = "exif"
		}
		if ex.orientation != 1 {
			rgb = applyOrientation(rgb, ex.orientation)
		}
	}
	if p.Date == "" {
		// No EXIF date (screenshot, AVIF/HEIC, edited copy): fall back
		// to the Takeout sidecar JSON so the date guard still works.
		if d := sidecarDate(path); d != "" {
			p.Date, p.DateSource = d, "json"
		}
	}
	p.Width, p.Height = rgb.w, rgb.h
	p.Screenshot = isScreenshot(path, p.Ext, p.Width, p.Height, p.DateSource)
	// Hash on a ≤768px intermediate (see hashMaxDim in image.go);
	// Width/Height above keep the original dimensions so keep-score
	// resolution ranking still uses the real size.
	rgb = downscaleToFit(rgb, hashMaxDim)
	p.Color = colorSig(rgb)
	gray := toGray(rgb)
	p.Sharp = sharpness(gray)

	// Variants: original + 3 rotations + mirror, then 2 centre crops
	// (5% and 7.5% margins), exactly like the Python engine. Pillow's
	// rotate(90) is counter-clockwise, so Python's rotate(90) is this
	// code's rotate270CW and its rotate(270) is rotate90CW; the order
	// below matches Python's variant list index for index.
	views := []*rgbImage{
		rgb,
		rotate270CW(rgb),
		rotate180(rgb),
		rotate90CW(rgb),
		mirror(rgb),
	}
	for _, frac := range []float64{0.05, 0.075} {
		x0 := int(float64(rgb.w) * frac)
		y0 := int(float64(rgb.h) * frac)
		x1 := int(float64(rgb.w) * (1 - frac))
		y1 := int(float64(rgb.h) * (1 - frac))
		if x1 > x0 && y1 > y0 {
			views = append(views, crop(rgb, x0, y0, x1, y1))
		}
	}
	p.Variants = make([]PhotoVariant, 0, len(views))
	for _, v := range views {
		p.Variants = append(p.Variants, hashVariant(v))
	}
	return p, nil
}

// decodePhoto decodes image bytes into an RGB buffer. JPEG/PNG/GIF use
// the standard library; BMP uses the minimal built-in decoder;
// WebP/HEIC/HEIF are decoded through ffmpeg (image2pipe -> PNG) because
// Go's standard library cannot decode them. If ffmpeg cannot decode the
// file either, an error is returned.
func decodePhoto(data []byte, ext, path string) (*rgbImage, error) {
	switch ext {
	case ".jpg", ".jpeg", ".jfif":
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return imageToRGB(img), nil
	case ".png":
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return imageToRGB(img), nil
	case ".gif":
		img, err := gif.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return imageToRGB(img), nil
	case ".bmp":
		if rgb, err := decodeBMP(data); err == nil {
			return rgb, nil
		}
		// Fall through to ffmpeg for unusual BMPs.
		return decodePhotoViaFFmpeg(path)
	case ".webp", ".heic", ".heif", ".tif", ".tiff", ".avif":
		return decodePhotoViaFFmpeg(path)
	default:
		// Try the standard decoders by sniffing the content.
		if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			return imageToRGB(img), nil
		}
		return decodePhotoViaFFmpeg(path)
	}
}

// decodePhotoViaFFmpeg decodes any image file with ffmpeg, reading a PNG
// from stdout (image2pipe). No temp files are involved.
func decodePhotoViaFFmpeg(path string) (*rgbImage, error) {
	ff := FindFFmpeg()
	if ff == "" {
		return nil, fmt.Errorf("ffmpeg not found, cannot decode %s", path)
	}
	out, stderr, err := runCapture([]string{
		ff, "-y", "-v", "error",
		"-i", path,
		"-vframes", "1", "-f", "image2pipe", "-vcodec", "png", "-",
	}, nil, ffmpegTimeout)
	if err != nil {
		return nil, fmt.Errorf("ffmpeg decode failed for %s: %s", path, lastErrText(stderr, err))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ffmpeg produced no image for %s", path)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		return nil, fmt.Errorf("ffmpeg output for %s is not a PNG: %w", path, err)
	}
	return imageToRGB(img), nil
}

// imageToRGB converts any decoded image.Image into an RGB buffer.
// It handles the common concrete types directly (fast path) and falls
// back to the generic color conversion for the rest.
func imageToRGB(img image.Image) *rgbImage {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := &rgbImage{w: w, h: h, px: make([]uint8, w*h*3)}
	switch im := img.(type) {
	case *image.RGBA:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				si := im.PixOffset(b.Min.X+x, b.Min.Y+y)
				di := (y*w + x) * 3
				out.px[di], out.px[di+1], out.px[di+2] = im.Pix[si], im.Pix[si+1], im.Pix[si+2]
			}
		}
		return out
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				si := im.PixOffset(b.Min.X+x, b.Min.Y+y)
				di := (y*w + x) * 3
				out.px[di], out.px[di+1], out.px[di+2] = im.Pix[si], im.Pix[si+1], im.Pix[si+2]
			}
		}
		return out
	case *image.Gray:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := im.Pix[im.PixOffset(b.Min.X+x, b.Min.Y+y)]
				di := (y*w + x) * 3
				out.px[di], out.px[di+1], out.px[di+2] = v, v, v
			}
		}
		return out
	case *image.YCbCr:
		return ycbcrToRGB(im)
	}
	// Generic path (paletted, CMYK, ...).
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			di := (y*w + x) * 3
			out.px[di] = uint8(r >> 8)
			out.px[di+1] = uint8(g >> 8)
			out.px[di+2] = uint8(bl >> 8)
		}
	}
	return out
}

// ycbcrToRGB converts a YCbCr image (the type image/jpeg produces) to RGB
// using Go's own integer YCbCr->RGB formula. Crucially, it upsamples the
// subsampled chroma planes with libjpeg's "fancy" triangle filter (3/4 +
// 1/4 weights) instead of nearest-neighbour: Go's YCbCr.At() picks the
// nearest chroma sample, but libjpeg (which Pillow uses) blends the two
// neighbours, and nearest-neighbour chroma differs from libjpeg's RGB by
// up to 80 levels at colour edges — enough to flip hash bits. With fancy
// upsampling the decoded pixels match libjpeg to IDCT rounding (±1).
func ycbcrToRGB(im *image.YCbCr) *rgbImage {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	cb := fancyUpsample(im.Cb, im.CStride, im.SubsampleRatio, w, h)
	cr := fancyUpsample(im.Cr, im.CStride, im.SubsampleRatio, w, h)
	out := &rgbImage{w: w, h: h, px: make([]uint8, w*h*3)}
	for y := 0; y < h; y++ {
		yi := im.YOffset(b.Min.X, b.Min.Y+y)
		for x := 0; x < w; x++ {
			ci := y*w + x
			yy := int32(im.Y[yi+x])
			cb1 := int32(cb[ci]) - 128
			cr1 := int32(cr[ci]) - 128
			yy1 := yy * 0x10101
			r := (yy1 + 91881*cr1) >> 16
			g := (yy1 - 22554*cb1 - 46802*cr1) >> 16
			bl := (yy1 + 116130*cb1) >> 16
			di := ci * 3
			out.px[di] = clamp8(r)
			out.px[di+1] = clamp8(g)
			out.px[di+2] = clamp8(bl)
		}
	}
	return out
}

// fancyUpsample upsamples one chroma plane (Cb or Cr) to full Y
// resolution with libjpeg's fancy (triangle) filter: each output sample
// is a 3/4 + 1/4 blend of its two nearest input samples, with the edge
// samples copied. 4:2:0 upsamples both ways, 4:2:2 horizontally only,
// 4:4:0 vertically only, 4:4:4 not at all. The plane is CStride-strided
// with cw x ch samples (cw/ch derived from the ratio and the full size).
func fancyUpsample(plane []uint8, cStride int, ratio image.YCbCrSubsampleRatio, fullW, fullH int) []uint8 {
	h2 := ratio == image.YCbCrSubsampleRatio420 || ratio == image.YCbCrSubsampleRatio422
	v2 := ratio == image.YCbCrSubsampleRatio420 || ratio == image.YCbCrSubsampleRatio440
	if !h2 && !v2 {
		// 4:4:4: already full resolution.
		out := make([]uint8, fullW*fullH)
		for y := 0; y < fullH; y++ {
			copy(out[y*fullW:(y+1)*fullW], plane[y*cStride:y*cStride+fullW])
		}
		return out
	}
	cw := fullW
	if h2 {
		cw = (fullW + 1) / 2
	}
	ch := fullH
	if v2 {
		ch = (fullH + 1) / 2
	}
	// Vertical pass first (libjpeg's h2v2 does the vertical filter first):
	// ch rows -> fullH rows, each cw wide.
	tmp := make([]uint8, fullH*cw)
	if !v2 {
		for y := 0; y < ch; y++ {
			copy(tmp[y*cw:(y+1)*cw], plane[y*cStride:y*cStride+cw])
		}
	} else {
		copy(tmp[0*cw:1*cw], plane[0*cStride:0*cStride+cw])
		for j := 0; j < ch-1; j++ {
			top := plane[j*cStride : j*cStride+cw]
			bot := plane[(j+1)*cStride : (j+1)*cStride+cw]
			for x := 0; x < cw; x++ {
				tmp[(2*j+1)*cw+x] = uint8((3*int(top[x]) + int(bot[x]) + 2) >> 2)
				tmp[(2*j+2)*cw+x] = uint8((int(top[x]) + 3*int(bot[x]) + 2) >> 2)
			}
		}
		if fullH == 2*ch {
			copy(tmp[(2*ch-1)*cw:2*ch*cw], plane[(ch-1)*cStride:(ch-1)*cStride+cw])
		}
	}
	if !h2 {
		return tmp
	}
	// Horizontal pass: each row cw -> fullW.
	out := make([]uint8, fullW*fullH)
	for y := 0; y < fullH; y++ {
		row := tmp[y*cw : (y+1)*cw]
		dst := out[y*fullW : (y+1)*fullW]
		dst[0] = row[0]
		for i := 0; i < cw-1; i++ {
			dst[2*i+1] = uint8((3*int(row[i]) + int(row[i+1]) + 2) >> 2)
			dst[2*i+2] = uint8((int(row[i]) + 3*int(row[i+1]) + 2) >> 2)
		}
		if fullW == 2*cw {
			dst[2*cw-1] = row[cw-1]
		}
	}
	return out
}

func clamp8(v int32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// ---------------------------------------------------------------------------
// Classification
// ---------------------------------------------------------------------------

// hashDistances returns only the minimum pHash/dHash/aHash distances
// over all variant pairs (no colour/pixel work). ClassifyPhoto uses it
// as an exact pre-filter before paying for BestDistances.
func hashDistances(a, b *Photo) (p, d, ah int) {
	p, d, ah = 64, 64, 64
	for _, v1 := range a.Variants {
		for _, v2 := range b.Variants {
			if n := Hamming(v1.PHash, v2.PHash); n < p {
				p = n
			}
			if n := Hamming(v1.DHash, v2.DHash); n < d {
				d = n
			}
			if n := Hamming(v1.AHash, v2.AHash); n < ah {
				ah = n
			}
		}
	}
	return p, d, ah
}

// BestDistances returns the minimum pHash / dHash / aHash distances, colour
// distance and pixel difference over all variant pairs, exactly like
// Python's best_distances.
func BestDistances(a, b *Photo) (p, d, ah int, color, pix float64) {
	bestP, bestD, bestA := 64, 64, 64
	bestColor, bestPix := 1.0, 1.0
	for _, v1 := range a.Variants {
		for _, v2 := range b.Variants {
			if n := Hamming(v1.PHash, v2.PHash); n < bestP {
				bestP = n
			}
			if n := Hamming(v1.DHash, v2.DHash); n < bestD {
				bestD = n
			}
			if n := Hamming(v1.AHash, v2.AHash); n < bestA {
				bestA = n
			}
			if c := meanAbsDiff(v1.Color[:], v2.Color[:]); c < bestColor {
				bestColor = c
			}
			if px := meanAbsDiffBytes(v1.Small, v2.Small); px < bestPix {
				bestPix = px
			}
		}
	}
	return bestP, bestD, bestA, bestColor, bestPix
}

// Tier constants, same as the Python engine.
const (
	TierExact     = "exact"
	TierDuplicate = "duplicate"
	TierSimilar   = "similar"
	TierNone      = "none"
)

// ClassifyPhoto compares two photos and returns (tier, reason, similarity),
// mirroring Python's classify(). The EXIF time guard applies: when both
// photos have EXIF capture times and they differ, a duplicate is
// downgraded to similar (burst shots are not the same photo).
func ClassifyPhoto(a, b *Photo) (tier, reason string, sim float64) {
	if exactHashEqual(a.Blake3, b.Blake3, a.MD5, b.MD5) {
		return TierExact, "檔案完全相同（相似度 100%）", 100.0
	}
	// Same-place path (v3.1): same instant (±2s) + GPS ≤50m + phash ≤16
	// groups originals with share-compressed copies the hash gates miss.
	// Burst protection is the phash gate; similarity still decides
	// pre-checking in the UI (90–97 manual review).
	if ok, sim := samePlaceMatch(a, b); ok {
		return TierDuplicate, fmt.Sprintf("同時同地（EXIF 時間差≤2秒、GPS≤50m，相似度 %s%%）", formatFloat1(sim)), sim
	}
	// Hash pre-filter (v2.6): every duplicate/similar path below needs
	// p <= 10, and d <= 14 except the p<=5 && ah<=6 path. When the hash
	// gates cannot pass, skip the colour/pixel work entirely — that work
	// (49 variant pairs x 4096 cells) is what made grouping 3349 photos
	// stall at 100% for minutes. The gate is exact: pairs that pass it
	// still go through the full BestDistances, so classification results
	// are identical to the unfiltered version.
	bp, bd, bah := hashDistances(a, b)
	if bp > 10 || (bd > 14 && !(bp <= 5 && bah <= 6)) {
		return TierNone, "", 0
	}
	p, d, ah, color, pix := BestDistances(a, b)
	sim = SimilarityPct(p, d, ah, color, pix)
	da, daOK := parseExifDate(a.Date)
	db, dbOK := parseExifDate(b.Date)
	timeDiffers := daOK && dbOK && !da.Equal(db)
	dup := func(r string) (string, string, float64) {
		if timeDiffers {
			return TierSimilar,
				fmt.Sprintf("高度相似，但拍攝時間不同（%s vs %s），可能是連拍，需人工確認（相似度 %s%%）",
					a.Date, b.Date, formatFloat1(sim)), sim
		}
		return TierDuplicate, fmt.Sprintf("%s（相似度 %s%%）", r, formatFloat1(sim)), sim
	}
	// Same photo: hashes nearly identical and pixel difference small.
	if p <= 2 && d <= 4 && pix <= 0.10 {
		return dup(fmt.Sprintf("同一張（pHash %d，dHash %d，像素差 %.2f）", p, d, pix))
	}
	// Same photo: pHash close, dHash or aHash close, colour close.
	if p <= 5 && (d <= 6 || ah <= 6) && color <= 0.10 && pix <= 0.08 {
		return dup(fmt.Sprintf("同一張（pHash %d，dHash %d，像素差 %.2f）", p, d, pix))
	}
	// Slight crop: dHash almost unchanged, pHash drifts a little.
	if d <= 3 && ah <= 4 && p <= 10 && color <= 0.20 && pix <= 0.12 {
		return dup(fmt.Sprintf("同一張，疑似輕微裁切（pHash %d，dHash %d，像素差 %.2f）", p, d, pix))
	}
	// Highly similar: burst / same scene, but not the same photo.
	if p <= 10 && d <= 14 && color <= 0.18 && pix <= 0.20 {
		return TierSimilar,
			fmt.Sprintf("高度相似，可能是連拍（pHash %d，dHash %d，像素差 %.2f，相似度 %s%%）",
				p, d, pix, formatFloat1(sim)), sim
	}
	return TierNone, "", 0
}

// sortPhotosByPath sorts photos deterministically by path (the Python
// engine's parallel hashing returns completion order; the Go engine keeps
// scan results deterministic instead).
func sortPhotosByPath(photos []*Photo) {
	sort.Slice(photos, func(i, j int) bool { return photos[i].Path < photos[j].Path })
}
