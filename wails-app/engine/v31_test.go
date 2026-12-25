package engine

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeJPEG(t *testing.T, path string, seed int, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			bx, by := x*8/w, y*8/h
			img.Set(x, y, color.RGBA{uint8((bx*37 + seed*60) % 256), uint8((by*53 + seed*20) % 256), uint8(((bx+by)*29 + seed*90) % 256), 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
}

// withExifGPS inserts a minimal EXIF APP1 (date + GPS) after JPEG SOI.
func withExifGPS(t *testing.T, path, date string, lat, lon float64) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// TIFF little-endian: IFD0{0x0132 date, 0x8825 gpsPtr}, GPS IFD{1,2,3,4}
	rat := func(v float64) [][2]uint32 {
		d := uint32(v)
		mf := (v - float64(d)) * 60
		m := uint32(mf)
		s := uint32((mf - float64(m)) * 60 * 100)
		return [][2]uint32{{d, 1}, {m, 1}, {s, 100}}
	}
	latR, lonR := rat(lat), rat(lon)
	// Layout offsets from TIFF start:
	// 0 header(8) | 8 IFD0(2+24+4=30) | 38 GPS IFD(2+48+4=54) | 92 date(20) | 112 lat rats(24) | 136 lon rats(24)
	tiff := &bytes.Buffer{}
	le := binary.LittleEndian
	w16 := func(v uint16) { binary.Write(tiff, le, v) }
	w32 := func(v uint32) { binary.Write(tiff, le, v) }
	tiff.WriteString("II")
	w16(42)
	w32(8)
	w16(2)
	w16(0x0132)
	w16(2)
	w32(20)
	w32(92)
	w16(0x8825)
	w16(4)
	w32(1)
	w32(38)
	w32(0)
	w16(4)
	entry := func(tag uint16, typ uint16, cnt uint32, val uint32) {
		w16(tag)
		w16(typ)
		w32(cnt)
		w32(val)
	}
	// latRef "N\0" inline, lat rationals at 112, lonRef "E\0", lon at 136
	w16(1)
	w16(2)
	w32(2)
	tiff.Write([]byte{'N', 0, 0, 0})
	entry(2, 5, 3, 112)
	w16(3)
	w16(2)
	w32(2)
	tiff.Write([]byte{'E', 0, 0, 0})
	entry(4, 5, 3, 136)
	w32(0)
	d := append([]byte(date), 0)
	for len(d) < 20 {
		d = append(d, 0)
	}
	tiff.Write(d[:20])
	for _, r := range append(latR, lonR...) {
		w32(r[0])
		w32(r[1])
	}
	app1 := &bytes.Buffer{}
	app1.Write([]byte{0xFF, 0xE1})
	segLen := 2 + 6 + tiff.Len()
	app1.Write([]byte{byte(segLen >> 8), byte(segLen)})
	app1.WriteString("Exif\x00\x00")
	app1.Write(tiff.Bytes())
	out := append([]byte{0xFF, 0xD8}, app1.Bytes()...)
	out = append(out, data[2:]...)
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBlake3ExactGrouping(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jpg")
	b := filepath.Join(dir, "b.jpg")
	writeJPEG(t, a, 1, 64, 64)
	data, _ := os.ReadFile(a)
	os.WriteFile(b, data, 0o644)
	pa, err := LoadPhoto(a)
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := LoadPhoto(b)
	if pa.Blake3 == "" || pa.Blake3 != pb.Blake3 {
		t.Fatalf("blake3 mismatch %q %q", pa.Blake3, pb.Blake3)
	}
	if tier, _, sim := ClassifyPhoto(pa, pb); tier != TierExact || sim != 100 {
		t.Fatalf("exact grouping changed: %s %.1f", tier, sim)
	}
	// Golden: BLAKE3 of empty input is a known constant.
	if got := blake3Hex(nil); got != "af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262" {
		t.Fatalf("blake3 empty = %s", got)
	}
}

func TestSamePlaceGrouping(t *testing.T) {
	dir := t.TempDir()
	orig := filepath.Join(dir, "orig.jpg")
	share := filepath.Join(dir, "share.jpg")
	far := filepath.Join(dir, "far.jpg")
	burst := filepath.Join(dir, "burst.jpg")
	writeJPEG(t, orig, 2, 320, 240)
	writeJPEG(t, share, 2, 160, 120) // same pattern, smaller
	writeJPEG(t, far, 2, 160, 120)
	writeJPEG(t, burst, 9, 320, 240) // different scene, same time+place
	withExifGPS(t, orig, "2026:12:25 10:00:00", 25.033, 121.565)
	withExifGPS(t, share, "2026:12:25 10:00:01", 25.0331, 121.5651)
	withExifGPS(t, far, "2026:12:25 10:00:01", 24.0, 121.0)
	withExifGPS(t, burst, "2026:12:25 10:00:00", 25.033, 121.565)
	po, _ := LoadPhoto(orig)
	ps, _ := LoadPhoto(share)
	pf, _ := LoadPhoto(far)
	pb, _ := LoadPhoto(burst)
	if !po.HasGPS {
		t.Fatal("GPS not parsed")
	}
	if ok, _ := samePlaceMatch(po, ps); !ok {
		t.Fatal("same time+place should match")
	}
	if ok, _ := samePlaceMatch(po, pf); ok {
		t.Fatal("far GPS must not match")
	}
	if ok, _ := samePlaceMatch(po, pb); ok {
		t.Fatal("burst different scene must not match (phash gate)")
	}
}

func TestScreenshotAndBrokenReport(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "Screenshot_20261225.png")
	img := image.NewRGBA(image.Rect(0, 0, 1170, 2532))
	f, _ := os.Create(shot)
	// PNG encode via jpeg helper path is wrong format; use stdlib png
	f.Close()
	writePNGv31(t, shot, img)
	os.WriteFile(filepath.Join(dir, "empty.jpg"), nil, 0o644)
	os.WriteFile(filepath.Join(dir, "broken.jpg"), []byte("not a jpeg at all"), 0o644)
	// bad extension: PNG content named .jpg
	bad := filepath.Join(dir, "badext.jpg")
	writePNGv31(t, bad, image.NewRGBA(image.Rect(0, 0, 32, 32)))
	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97, PartialClipDisabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.ScreenshotCount < 1 {
		t.Fatalf("screenshot not counted: %+v", res.Summary)
	}
	kinds := map[string]bool{}
	for _, b := range res.BrokenFiles {
		kinds[b.Kind] = true
	}
	if !kinds["decode"] || !kinds["badext"] {
		t.Fatalf("broken kinds missing: %v (%+v)", kinds, res.BrokenFiles)
	}
}

func writePNGv31(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestPartialClipDetection(t *testing.T) {
	ff := FindFFmpeg()
	if ff == "" {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	long := filepath.Join(dir, "long.mp4")
	clip := filepath.Join(dir, "clip.mp4")
	other := filepath.Join(dir, "other.mp4")
	// 30s: moving test pattern + frequency-swept tone (distinctive audio)
	run := func(args ...string) {
		cmd := exec.Command(ff, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg %v: %v %s", args, err, out)
		}
	}
	run("-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=10:duration=30",
		"-f", "lavfi", "-i", "aevalsrc=sin(2*PI*(200+30*t)*t):s=44100:d=30",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", long)
	run("-y", "-v", "error", "-ss", "10", "-i", long, "-t", "10",
		"-vf", "scale=160:120", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", clip)
	run("-y", "-v", "error",
		"-f", "lavfi", "-i", "smptebars=size=320x240:rate=10:duration=12",
		"-f", "lavfi", "-i", "sine=frequency=1500:duration=12",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", other)
	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IncludeVideo: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range res.Groups {
		if !g.PartialClip {
			continue
		}
		for _, c := range g.Candidates {
			if filepath.Base(c.Path) == "clip.mp4" {
				found = true
				if !c.HasClip || c.ClipOffset < 8 || c.ClipOffset > 12 {
					t.Fatalf("clip offset off: %.1f (want ~10)", c.ClipOffset)
				}
				fmt.Printf("partial clip offset %.1f sim %.1f\n", c.ClipOffset, c.Similarity)
			}
			if filepath.Base(c.Path) == "other.mp4" {
				t.Fatal("unrelated video grouped as clip")
			}
		}
	}
	if !found {
		t.Fatalf("clip not detected; groups=%+v summary=%+v", res.Groups, res.Summary)
	}
}

func TestMatchFingerprint(t *testing.T) {
	long := make([]uint32, 100)
	for i := range long {
		long[i] = uint32(i*2654435761 + 12345)
	}
	short := append([]uint32(nil), long[40:60]...)
	off, sim := matchFingerprint(long, short)
	if off != 40 || sim != 1.0 {
		t.Fatalf("match = %d %.3f", off, sim)
	}
}
