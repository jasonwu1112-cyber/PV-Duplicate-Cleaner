package engine

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// v3.1.2 slim codec: 3349-photo cache must be single-digit MB
// (v3.1.1 wrote 75MB). Synthetic photos with smooth+noise Small
// signatures, 7 variants each, like a real library.
func TestCacheSlimSize(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	cachePath := filepath.Join(t.TempDir(), "scan-cache.bin")
	c := openScanCache(cachePath)
	const n = 3349
	for i := 0; i < n; i++ {
		p := &Photo{Path: filepath.Join("lib", "IMG"+itoa(i)+".jpg"),
			MD5: "0123456789abcdef0123456789abcdef", Blake3: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			Size: 400 << 10, Ext: ".jpg", Width: 1520, Height: 2688,
			Date: "2015:12:28 10:00:00", DateSource: "exif", ExifScore: 20, ModTime: 12345}
		base := make([]byte, 4096)
		fx, fy, ph := rng.Float64()*6+1, rng.Float64()*6+1, rng.Float64()*6
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				v := 128 + 70*math.Sin(float64(x)/64*fx+ph)*math.Cos(float64(y)/64*fy) + rng.NormFloat64()*6
				if v < 0 {
					v = 0
				}
				if v > 255 {
					v = 255
				}
				base[y*64+x] = byte(v)
			}
		}
		for k := 0; k < 7; k++ {
			v := PhotoVariant{PHash: rng.Uint64(), DHash: rng.Uint64(), AHash: rng.Uint64()}
			for j := range v.Color {
				v.Color[j] = float64(rng.Intn(256)) / 255
			}
			small := make([]byte, 4096)
			for j, cell := range base {
				small[(j*7+k*131)%4096] = cell
			}
			v.Small = small
			p.Variants = append(p.Variants, v)
		}
		c.storePhoto(p)
	}
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cache for %d photos: %.2f MB (%.0f B/photo)", n, float64(fi.Size())/1e6, float64(fi.Size())/n)
	if fi.Size() > 10<<20 {
		t.Errorf("cache = %d bytes, want < 10MB for %d photos", fi.Size(), n)
	}
	// Round-trip: hits work, Small reconstructed to 64x64, ExifScore kept.
	c2 := openScanCache(cachePath)
	if c2.rebuilt {
		t.Error("fresh slim cache should not be marked rebuilt")
	}
	got, ok := c2.lookupPhoto(filepath.Join("lib", "IMG7.jpg"), 400<<10, 12345)
	if !ok {
		t.Fatal("cache lookup miss after round-trip")
	}
	if len(got.Variants) != 7 || len(got.Variants[0].Small) != 4096 {
		t.Errorf("variants/Small wrong: %d variants, Small %d", len(got.Variants), len(got.Variants[0].Small))
	}
	if got.ExifScore != 20 {
		t.Errorf("ExifScore = %d, want 20", got.ExifScore)
	}
	// Key mismatch still misses (path+size+mtime unchanged).
	if _, ok := c2.lookupPhoto(filepath.Join("lib", "IMG7.jpg"), 999, 12345); ok {
		t.Error("size mismatch should miss")
	}
}

// Old-format cache (PVCACHE2) is discarded and flagged rebuilt.
func TestCacheOldFormatRebuilt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "scan-cache.bin")
	if err := os.WriteFile(p, []byte("PVCACHE2\noldpayload"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := openScanCache(p)
	if !c.rebuilt {
		t.Error("old-format cache should set rebuilt")
	}
	if len(c.photos) != 0 {
		t.Error("old-format cache entries must be discarded")
	}
}
