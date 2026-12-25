package engine

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 256, 192))
	for y := 0; y < 192; y++ {
		for x := 0; x < 256; x++ {
			v := uint8((x*x + y*y + x*y) % 251)
			img.Set(x, y, color.RGBA{v, uint8((x + 2*y) % 256), uint8((3*x + y) % 256), 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// Takeout sidecar JSON supplies the capture date when EXIF is missing,
// and the date guard then downgrades different-date lookalikes.
func TestSidecarDateFallback(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "IMG_1.png")
	b := filepath.Join(dir, "IMG_2.png")
	writePNG(t, a)
	// Near-identical pixels (MD5 differs, similarity ~100), no EXIF.
	img := image.NewRGBA(image.Rect(0, 0, 256, 192))
	for y := 0; y < 192; y++ {
		for x := 0; x < 256; x++ {
			v := uint8((x*x + y*y + x*y) % 251)
			img.Set(x, y, color.RGBA{v + 1, uint8((x + 2*y) % 256), uint8((3*x + y) % 256), 255})
		}
	}
	f, _ := os.Create(b)
	png.Encode(f, img)
	f.Close()
	// Same photoTakenTime for a, one day later for b.
	os.WriteFile(a+".json", []byte(`{"photoTakenTime":{"timestamp":"1735689600"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "IMG_2.json"), []byte(`{"photoTakenTime":{"timestamp":"1735776000"}}`), 0o644)

	pa, err := LoadPhoto(a)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := LoadPhoto(b)
	if err != nil {
		t.Fatal(err)
	}
	if pa.DateSource != "json" || pb.DateSource != "json" {
		t.Fatalf("date sources = %q/%q, want json/json", pa.DateSource, pb.DateSource)
	}
	if pa.Date != "2025:01:01 00:00:00" || pb.Date != "2025:01:02 00:00:00" {
		t.Fatalf("dates = %q/%q", pa.Date, pb.Date)
	}
	tier, reason, _ := ClassifyPhoto(pa, pb)
	if tier != TierSimilar {
		t.Fatalf("different JSON dates: tier=%v reason=%q, want similar (guard downgrade)", tier, reason)
	}

	// Same sidecar date -> duplicate again.
	os.WriteFile(filepath.Join(dir, "IMG_2.json"), []byte(`{"photoTakenTime":{"timestamp":"1735689600"}}`), 0o644)
	pb2, err := LoadPhoto(b)
	if err != nil {
		t.Fatal(err)
	}
	if tier, _, _ := ClassifyPhoto(pa, pb2); tier != TierExact && tier != TierDuplicate {
		t.Fatalf("same JSON date: tier=%v, want exact/duplicate", tier)
	}

	// No sidecar, no EXIF -> empty source (UI shows 無 EXIF).
	c := filepath.Join(dir, "shot.png")
	writePNG(t, c)
	pc, err := LoadPhoto(c)
	if err != nil {
		t.Fatal(err)
	}
	if pc.Date != "" || pc.DateSource != "" {
		t.Fatalf("no-date photo: %q/%q, want empty", pc.Date, pc.DateSource)
	}
}
