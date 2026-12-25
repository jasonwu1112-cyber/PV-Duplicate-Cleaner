package engine

import (
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeBigJPEG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	rng := rand.New(rand.NewSource(42))
	for y := 0; y < 3000; y++ {
		for x := 0; x < 4000; x++ {
			img.Set(x, y, color.RGBA{
				uint8((x*255/4000 + rng.Intn(30)) % 256),
				uint8((y*255/3000 + rng.Intn(30)) % 256),
				uint8(((x+y)*255/7000 + rng.Intn(30)) % 256),
				255,
			})
		}
	}
	path := filepath.Join(t.TempDir(), "big.jpg")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return path
}

func TestBenchLoadPhoto(t *testing.T) {
	path := makeBigJPEG(t)
	start := time.Now()
	p, err := LoadPhoto(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("LoadPhoto 4000x3000: %v, variants=%d", time.Since(start), len(p.Variants))
}
