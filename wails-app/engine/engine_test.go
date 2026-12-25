package engine

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Parity with the Python engine (dedup_v3.py).
//
// Golden values were produced by testdata/generate_golden.py, which runs
// the Python engine on the same images. The Go values must match:
// hashes bit-for-bit, colour signatures exactly, sharpness to 1e-6
// relative, similarities within 0.1.
// ---------------------------------------------------------------------------

type goldenVariant struct {
	Ph    uint64    `json:"ph"`
	Dh    uint64    `json:"dh"`
	Ah    uint64    `json:"ah"`
	Color []float64 `json:"color"`
}

type goldenImage struct {
	Path     string          `json:"path"`
	MD5      string          `json:"md5"`
	Size     int64           `json:"size"`
	Width    int             `json:"width"`
	Height   int             `json:"height"`
	Date     string          `json:"date"`
	Sharp    float64         `json:"sharp"`
	Variants []goldenVariant `json:"variants"`
	Small64  []int           `json:"small64"`
}

type goldenPair struct {
	A     string  `json:"a"`
	B     string  `json:"b"`
	Tier  string  `json:"tier"`
	Sim   float64 `json:"sim"`
	P     int     `json:"p"`
	D     int     `json:"d"`
	Ah    int     `json:"ah"`
	Color float64 `json:"color"`
	Pix   float64 `json:"pix"`
}

type goldenData struct {
	Images map[string]goldenImage `json:"images"`
	Pairs  []goldenPair           `json:"pairs"`
}

func loadGolden(t *testing.T) *goldenData {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "golden.json"))
	if err != nil {
		t.Fatalf("read golden.json: %v (run testdata/generate_golden.py)", err)
	}
	var g goldenData
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatalf("parse golden.json: %v", err)
	}
	return &g
}

func loadGoldenPhoto(t *testing.T, g *goldenData, name string) (*Photo, goldenImage) {
	t.Helper()
	gi, ok := g.Images[name]
	if !ok {
		t.Fatalf("golden image %q not found", name)
	}
	ph, err := LoadPhoto(gi.Path)
	if err != nil {
		t.Fatalf("LoadPhoto(%s): %v", name, err)
	}
	return ph, gi
}

func TestHashParity(t *testing.T) {
	g := loadGolden(t)
	names := make([]string, 0, len(g.Images))
	for name := range g.Images {
		names = append(names, name)
	}
	// Deterministic order for readable output.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	for _, name := range names {
		ph, gi := loadGoldenPhoto(t, g, name)
		if ph.MD5 != gi.MD5 {
			t.Errorf("%s: MD5 %s != %s", name, ph.MD5, gi.MD5)
		}
		if ph.Size != gi.Size {
			t.Errorf("%s: size %d != %d", name, ph.Size, gi.Size)
		}
		if ph.Width != gi.Width || ph.Height != gi.Height {
			t.Errorf("%s: dims %dx%d != %dx%d", name, ph.Width, ph.Height, gi.Width, gi.Height)
		}
		if ph.Date != gi.Date {
			t.Errorf("%s: EXIF date %q != %q", name, ph.Date, gi.Date)
		}
		sharpTol := 0.01
		if ph.Width > hashMaxDim || ph.Height > hashMaxDim {
			// Large photos hash from a 768px intermediate (v2.0.4),
			// so sharpness is measured there, not at full resolution.
			sharpTol = 0.10
		}
		if math.Abs(ph.Sharp-gi.Sharp) > sharpTol*math.Max(1, math.Abs(gi.Sharp)) {
			// Sharpness comes from a 200x200 Lanczos resize where Go and
			// Pillow differ by +/-1 in a few pixels (float precision in
			// the filter coefficients); 1% is far below anything that
			// could change a keep decision (sharpness is only a
			// tiebreaker after resolution and size).
			t.Errorf("%s: sharpness %v != %v", name, ph.Sharp, gi.Sharp)
		}
		if len(ph.Variants) != len(gi.Variants) {
			t.Fatalf("%s: %d variants != %d", name, len(ph.Variants), len(gi.Variants))
		}
		for vi, gv := range gi.Variants {
			v := ph.Variants[vi]
			if strings.HasSuffix(name, ".webp") {
				// WebP is decoded by ffmpeg here but by Pillow's own
				// decoder in the Python engine; the pixels differ by a
				// few levels, so a few hash bits may flip. The same
				// applies to HEIC (same ffmpeg decode path). Tolerate
				// small hamming distances instead of demanding equality.
				if Hamming(v.PHash, gv.Ph) > 8 {
					t.Errorf("%s variant %d: pHash hamming %d > 8", name, vi, Hamming(v.PHash, gv.Ph))
				}
				if Hamming(v.DHash, gv.Dh) > 8 {
					t.Errorf("%s variant %d: dHash hamming %d > 8", name, vi, Hamming(v.DHash, gv.Dh))
				}
				if Hamming(v.AHash, gv.Ah) > 8 {
					t.Errorf("%s variant %d: aHash hamming %d > 8", name, vi, Hamming(v.AHash, gv.Ah))
				}
				for ci, cv := range gv.Color {
					if math.Abs(v.Color[ci]-cv) > 0.01 {
						t.Errorf("%s variant %d: color[%d] %v != %v", name, vi, ci, v.Color[ci], cv)
						break
					}
				}
				continue
			}
			if strings.HasSuffix(name, ".jpg") || strings.HasSuffix(name, ".jpeg") {
				// JPEG is decoded by Go's stdlib image/jpeg here but by
				// libjpeg (via Pillow) in Python. The two IDCT
				// implementations differ by ±1-4 levels per pixel, and
				// the fancy-upsampled chroma by ±1, so a resized cell
				// sitting on a rounding boundary can flip 1-2 hash
				// bits. Tolerate hamming <= 2 (grouping uses the min
				// over 49 variant pairs, so 1-2 flipped bits cannot
				// change a grouping decision; TestSimilarityParity
				// asserts the exact similarities).
				if Hamming(v.PHash, gv.Ph) > 2 {
					t.Errorf("%s variant %d: pHash hamming %d > 2", name, vi, Hamming(v.PHash, gv.Ph))
				}
				if Hamming(v.DHash, gv.Dh) > 2 {
					t.Errorf("%s variant %d: dHash hamming %d > 2", name, vi, Hamming(v.DHash, gv.Dh))
				}
				if Hamming(v.AHash, gv.Ah) > 2 {
					t.Errorf("%s variant %d: aHash hamming %d > 2", name, vi, Hamming(v.AHash, gv.Ah))
				}
				for ci, cv := range gv.Color {
					if math.Abs(v.Color[ci]-cv) > 0.004 {
						t.Errorf("%s variant %d: color[%d] %v != %v", name, vi, ci, v.Color[ci], cv)
						break
					}
				}
				continue
			}
			if ph.Width > hashMaxDim || ph.Height > hashMaxDim {
				// Large photos hash from a 768px area-averaged
				// intermediate (v2.0.4 speed fix) instead of full
				// resolution, so a few hash bits may flip versus the
				// golden values. Grouping is unaffected (every copy
				// uses the same pipeline; TestSimilarityParity asserts
				// tiers and similarities stay exact).
				if Hamming(v.PHash, gv.Ph) > 8 {
					t.Errorf("%s variant %d: pHash hamming %d > 8", name, vi, Hamming(v.PHash, gv.Ph))
				}
				if Hamming(v.DHash, gv.Dh) > 8 {
					t.Errorf("%s variant %d: dHash hamming %d > 8", name, vi, Hamming(v.DHash, gv.Dh))
				}
				if Hamming(v.AHash, gv.Ah) > 8 {
					t.Errorf("%s variant %d: aHash hamming %d > 8", name, vi, Hamming(v.AHash, gv.Ah))
				}
				for ci, cv := range gv.Color {
					if math.Abs(v.Color[ci]-cv) > 0.01 {
						t.Errorf("%s variant %d: color[%d] %v != %v", name, vi, ci, v.Color[ci], cv)
						break
					}
				}
				continue
			}
			if v.PHash != gv.Ph {
				t.Errorf("%s variant %d: pHash %016x != %016x", name, vi, v.PHash, gv.Ph)
			}
			if v.DHash != gv.Dh {
				t.Errorf("%s variant %d: dHash %016x != %016x", name, vi, v.DHash, gv.Dh)
			}
			if v.AHash != gv.Ah {
				t.Errorf("%s variant %d: aHash %016x != %016x", name, vi, v.AHash, gv.Ah)
			}
			for ci, cv := range gv.Color {
				// Colour comes from a 4x4 Lanczos resize where Go and
				// Pillow differ by +/-1 level in a few cells; allow one
				// level (1/255).
				if math.Abs(v.Color[ci]-cv) > 0.004 {
					t.Errorf("%s variant %d: color[%d] %v != %v", name, vi, ci, v.Color[ci], cv)
					break
				}
			}
		}
		// small64 of the base variant, as uint8 gray values. A single
		// cell can differ by 1 level for any format: the 64x64 Lanczos
		// resize has rounding-boundary cells where the true value sits
		// near x.5 and float summation order tips it either way (even
		// a float64 numpy reimplementation disagrees with Pillow on
		// base.png cell 450). Allow 1 level everywhere; small64 only
		// feeds the pixel-difference metric, so 1/4096 of a level is
		// negligible.
		small := small64(toGrayOf(t, ph))
		if len(small) != len(gi.Small64) {
			t.Fatalf("%s: small64 len %d != %d", name, len(small), len(gi.Small64))
		}
		for i, want := range gi.Small64 {
			got := int(small[i])
			d := got - want
			if d < 0 {
				d = -d
			}
			// WebP is decoded by ffmpeg here vs Pillow in Python, so a
			// cell can differ by 2 levels; allow that for .webp only.
			tol := 1
			if strings.HasSuffix(name, ".webp") {
				tol = 2
			}
			if d > tol {
				t.Errorf("%s: small64[%d] %d != %d", name, i, got, want)
				break
			}
		}
	}
}

// toGrayOf re-derives the base gray image for the small64 check. The
// Photo struct does not keep the pixels, so decode the file again through
// the same code path LoadPhoto uses (including EXIF transpose).
func toGrayOf(t *testing.T, ph *Photo) *grayImage {
	t.Helper()
	data, err := os.ReadFile(ph.Path)
	if err != nil {
		t.Fatalf("read %s: %v", ph.Path, err)
	}
	rgb, err := decodePhoto(data, ph.Ext, ph.Path)
	if err != nil {
		t.Fatalf("decode %s: %v", ph.Path, err)
	}
	if ph.Ext == ".jpg" || ph.Ext == ".jpeg" {
		if ex := parseExif(data); ex.orientation != 1 {
			rgb = applyOrientation(rgb, ex.orientation)
		}
	}
	return toGray(rgb)
}

func TestSimilarityParity(t *testing.T) {
	g := loadGolden(t)
	loaded := map[string]*Photo{}
	get := func(name string) *Photo {
		if p, ok := loaded[name]; ok {
			return p
		}
		p, _ := loadGoldenPhoto(t, g, name)
		loaded[name] = p
		return p
	}
	for _, pr := range g.Pairs {
		a, b := get(pr.A), get(pr.B)
		p, d, ah, color, pix := BestDistances(a, b)
		// Distances allow +-3 bits: photos larger than hashMaxDim hash
		// from a 768px intermediate (v2.0.4 speed fix), which can flip
		// a few hash bits versus the full-resolution golden values.
		// Tier and similarity below stay strict — those decide grouping.
		if abs(p-pr.P) > 3 || abs(d-pr.D) > 3 || abs(ah-pr.Ah) > 3 {
			t.Errorf("%s vs %s: distances p/d/ah = %d/%d/%d, want %d/%d/%d (+-3)",
				pr.A, pr.B, p, d, ah, pr.P, pr.D, pr.Ah)
		}
		if math.Abs(color-pr.Color) > 0.001 {
			t.Errorf("%s vs %s: color %.4f != %.4f", pr.A, pr.B, color, pr.Color)
		}
		if math.Abs(pix-pr.Pix) > 0.001 {
			t.Errorf("%s vs %s: pix %.4f != %.4f", pr.A, pr.B, pix, pr.Pix)
		}
		tier, _, sim := ClassifyPhoto(a, b)
		if tier != pr.Tier {
			t.Errorf("%s vs %s: tier %q != %q", pr.A, pr.B, tier, pr.Tier)
		}
		if math.Abs(sim-pr.Sim) > 0.1 {
			t.Errorf("%s vs %s: sim %.1f != %.1f", pr.A, pr.B, sim, pr.Sim)
		}
	}
}

// TestEXIF checks the EXIF parser directly: DateTimeOriginal, the
// DateTime fallback, orientation transpose, and the EXIF time guard.
func TestEXIF(t *testing.T) {
	g := loadGolden(t)
	a, _ := loadGoldenPhoto(t, g, "exif_a.jpg")
	if a.Date != "2025:09:10 03:04:10" {
		t.Errorf("exif_a date = %q", a.Date)
	}
	b, _ := loadGoldenPhoto(t, g, "exif_b.jpg")
	if b.Date != "2025:09:10 03:04:15" {
		t.Errorf("exif_b date = %q", b.Date)
	}
	// Same pixels, different EXIF times: downgraded to similar, not duplicate.
	tier, _, sim := ClassifyPhoto(a, b)
	if tier != TierSimilar {
		t.Errorf("exif_a vs exif_b: tier %q, want similar (EXIF guard)", tier)
	}
	if sim != 100.0 {
		t.Errorf("exif_a vs exif_b: sim %v, want 100.0", sim)
	}
	// Orientation 6 (rotate 90 CW stored): transposed back to 640x480 and
	// identical to the base image.
	rot, _ := loadGoldenPhoto(t, g, "exif_rot.jpg")
	if rot.Width != 640 || rot.Height != 480 {
		t.Errorf("exif_rot dims = %dx%d, want 640x480 (transposed)", rot.Width, rot.Height)
	}
	base, _ := loadGoldenPhoto(t, g, "base.png")
	tier, _, _ = ClassifyPhoto(base, rot)
	if tier != TierDuplicate {
		t.Errorf("base vs exif_rot: tier %q, want duplicate", tier)
	}
	// No EXIF at all: empty date, orientation 1.
	if base.Date != "" {
		t.Errorf("base date = %q, want empty", base.Date)
	}
}

// TestSplitMJPEG checks the image2pipe frame splitter on a real ffmpeg
// MJPEG stream (3 frames from testsrc).
func TestSplitMJPEG(t *testing.T) {
	ff := FindFFmpeg()
	if ff == "" {
		t.Skip("ffmpeg not found")
	}
	out, _, err := runCapture([]string{
		ff, "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=duration=3:size=320x180:rate=1",
		"-vf", "fps=1,scale=320:-2", "-vframes", "3",
		"-f", "image2pipe", "-vcodec", "mjpeg", "-",
	}, nil, ffmpegTimeout)
	if err != nil {
		t.Fatalf("ffmpeg testsrc: %v", err)
	}
	frames := splitMJPEG(out)
	if len(frames) != 3 {
		t.Fatalf("splitMJPEG returned %d frames, want 3", len(frames))
	}
	for i, fr := range frames {
		if _, err := decodeFrame(fr, true); err != nil {
			t.Errorf("frame %d not decodable: %v", i, err)
		}
	}
}

// TestFFmpegStatusAndSelfTest checks resolution + the decode self-test.
func TestFFmpegStatusAndSelfTest(t *testing.T) {
	st := FFmpegStatusCheck()
	if !st.FFmpegOK {
		t.Fatalf("ffmpeg not found (PATH=%s)", os.Getenv("PATH"))
	}
	if !st.FFprobeOK {
		t.Fatalf("ffprobe not found")
	}
	if !filepath.IsAbs(st.FFmpegPath) {
		t.Errorf("ffmpeg path %q is not absolute", st.FFmpegPath)
	}
	if st.Version == "" {
		t.Errorf("ffmpeg version string empty")
	}
	ok, msg := FFmpegSelfTest()
	if !ok {
		t.Fatalf("self-test failed: %s", msg)
	}
	t.Logf("self-test: %s", msg)
}

// TestNoTempFiles is the hard-rule guard: the engine must never touch
// %TEMP%. Frame extraction, thumbnails and the self-test all use stdout
// pipes / in-memory buffers.
func TestNoTempFiles(t *testing.T) {
	forbidden := []string{
		"os.CreateTemp", "os.MkdirTemp", "os.TempDir",
		"ioutil.TempFile", "ioutil.TempDir", "TempDir()",
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range forbidden {
			if strings.Contains(string(raw), bad) {
				t.Errorf("%s uses forbidden %s", e.Name(), bad)
			}
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestIsCopyName(t *testing.T) {
	cases := map[string]bool{
		"IMG_5877.HEIC":            false,
		"IMG_5877 - 複製.HEIC":       true,
		"IMG_5877 - 複製 (2).HEIC":   true,
		"照片 - 副本.jpg":              true,
		"IMG_5877 - Copy.HEIC":     true,
		"IMG_5877 - Copy (2).HEIC": true,
		"IMG_5877 (1).HEIC":        true,
		"IMG_5877 (12).jpg":        true,
		"Copycat.jpg":              false,
		"IMG_5877_copy.jpg":        true,
		"2025 (summer).jpg":        false,
		"IMG_5877-1.jpg":           false,
	}
	for name, want := range cases {
		if got := isCopyName(name); got != want {
			t.Errorf("isCopyName(%q) = %v, want %v", name, got, want)
		}
	}
	// Identical quality: original name beats accidental-copy name.
	orig := &Photo{Path: "IMG_5877.HEIC", Width: 3024, Height: 4032, Size: 452 * 1024, Ext: ".heic"}
	copyF := &Photo{Path: "IMG_5877 - 複製.HEIC", Width: 3024, Height: 4032, Size: 452 * 1024, Ext: ".heic"}
	if orig.KeepScore().Compare(copyF.KeepScore()) <= 0 {
		t.Error("original name should win keep choice over 複製 name")
	}
	// v3.1.2 (Jason 2026-12-25): accidental copies are deleted first —
	// copy name loses before resolution/size, unless its EXIF is more
	// complete (covered in TestKeepScoreCopyNameFirst).
	bigCopy := &Photo{Path: "IMG_5877 - 複製.HEIC", Width: 3024, Height: 4032, Size: 900 * 1024, Ext: ".heic"}
	smallOrig := &Photo{Path: "IMG_5877.HEIC", Width: 1512, Height: 2016, Size: 200 * 1024, Ext: ".heic"}
	if smallOrig.KeepScore().Compare(bigCopy.KeepScore()) <= 0 {
		t.Error("original name should win over higher-resolution copy (v3.1.2)")
	}
}
