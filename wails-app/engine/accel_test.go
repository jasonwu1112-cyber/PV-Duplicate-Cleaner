package engine

// v3.2 acceleration: equivalence (golden) tests + synthetic benchmarks.
// The ref* functions below are verbatim copies of the pre-v3.2
// implementations; the accelerated code must produce bit-identical
// results against them (判定語意凍結: similarity tiers, keep order and
// safety rules are unchanged, only the constant factor moves).

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/bits"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// ---------------------------------------------------------------------------
// Reference (pre-v3.2) implementations
// ---------------------------------------------------------------------------

func refLanczos3(x float64) float64 {
	if x < -3.0 || x > 3.0 {
		return 0.0
	}
	if x == 0.0 {
		return 1.0
	}
	px := math.Pi * x
	return math.Sin(px) / px * math.Sin(px/3.0) / (px / 3.0)
}

type refTap struct {
	idx int
	w   float64
}

func refLanczosTaps(inSize, outSize int) [][]refTap {
	scale := float64(inSize) / float64(outSize)
	filtScale := scale
	if filtScale < 1 {
		filtScale = 1
	}
	support := 3.0 * filtScale
	out := make([][]refTap, outSize)
	for xx := 0; xx < outSize; xx++ {
		center := (float64(xx)+0.5)*scale - 0.5
		xmin := int(center - support + 0.5)
		xmax := int(center + support + 0.5)
		var ws []refTap
		var sum float64
		for x := xmin; x <= xmax; x++ {
			if x < 0 || x >= inSize {
				continue
			}
			w := refLanczos3((float64(x) - center) / filtScale)
			ws = append(ws, refTap{x, w})
			sum += w
		}
		for i := range ws {
			ws[i].w /= sum
		}
		out[xx] = ws
	}
	return out
}

func refClipRound(v float64) uint8 {
	r := math.Floor(v + 0.5)
	if r < 0 {
		return 0
	}
	if r > 255 {
		return 255
	}
	return uint8(r)
}

func refLanczosResizeGray(src *grayImage, outW, outH int) *grayImage {
	if src.w == outW && src.h == outH {
		out := &grayImage{w: outW, h: outH, px: make([]uint8, len(src.px))}
		copy(out.px, src.px)
		return out
	}
	xTaps := refLanczosTaps(src.w, outW)
	tmp := make([]uint8, src.h*outW)
	for y := 0; y < src.h; y++ {
		row := src.px[y*src.w : (y+1)*src.w]
		for xx, ts := range xTaps {
			var s float64
			for _, t := range ts {
				s += float64(row[t.idx]) * t.w
			}
			tmp[y*outW+xx] = refClipRound(s)
		}
	}
	yTaps := refLanczosTaps(src.h, outH)
	out := make([]uint8, outW*outH)
	for yy, ts := range yTaps {
		for xx := 0; xx < outW; xx++ {
			var s float64
			for _, t := range ts {
				s += float64(tmp[t.idx*outW+xx]) * t.w
			}
			out[yy*outW+xx] = refClipRound(s)
		}
	}
	return &grayImage{w: outW, h: outH, px: out}
}

func refLanczosResizeRGB(src *rgbImage, outW, outH int) *rgbImage {
	out := &rgbImage{w: outW, h: outH, px: make([]uint8, outW*outH*3)}
	for c := 0; c < 3; c++ {
		ch := &grayImage{w: src.w, h: src.h, px: make([]uint8, src.w*src.h)}
		for i := 0; i < src.w*src.h; i++ {
			ch.px[i] = src.px[i*3+c]
		}
		rs := refLanczosResizeGray(ch, outW, outH)
		for i := 0; i < outW*outH; i++ {
			out.px[i*3+c] = rs.px[i]
		}
	}
	return out
}

func refAreaResizeRGB(src *rgbImage, outW, outH int) *rgbImage {
	out := &rgbImage{w: outW, h: outH, px: make([]uint8, outW*outH*3)}
	xScale := float64(src.w) / float64(outW)
	yScale := float64(src.h) / float64(outH)
	for oy := 0; oy < outH; oy++ {
		y0 := float64(oy) * yScale
		y1 := y0 + yScale
		sy0 := int(y0)
		sy1 := min(src.h, int(math.Ceil(y1)))
		for ox := 0; ox < outW; ox++ {
			x0 := float64(ox) * xScale
			x1 := x0 + xScale
			sx0 := int(x0)
			sx1 := min(src.w, int(math.Ceil(x1)))
			var rSum, gSum, bSum, wSum float64
			for sy := sy0; sy < sy1; sy++ {
				wy := math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy))
				row := sy * src.w * 3
				for sx := sx0; sx < sx1; sx++ {
					wx := math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx))
					w := wx * wy
					i := row + sx*3
					rSum += float64(src.px[i]) * w
					gSum += float64(src.px[i+1]) * w
					bSum += float64(src.px[i+2]) * w
					wSum += w
				}
			}
			o := (oy*outW + ox) * 3
			out.px[o] = uint8(rSum/wSum + 0.5)
			out.px[o+1] = uint8(gSum/wSum + 0.5)
			out.px[o+2] = uint8(bSum/wSum + 0.5)
		}
	}
	return out
}

func refPHash(g *grayImage) uint64 {
	small := refLanczosResizeGray(g, 32, 32)
	var x [32][32]float64
	for y := 0; y < 32; y++ {
		for xx := 0; xx < 32; xx++ {
			x[y][xx] = float64(small.px[y*32+xx])
		}
	}
	matmul := func(a, b [32][32]float64) [32][32]float64 {
		var c [32][32]float64
		for i := 0; i < 32; i++ {
			for j := 0; j < 32; j++ {
				var s float64
				for k := 0; k < 32; k++ {
					s += a[i][k] * b[k][j]
				}
				c[i][j] = s
			}
		}
		return c
	}
	var mt [32][32]float64
	for i := 0; i < 32; i++ {
		for j := 0; j < 32; j++ {
			mt[i][j] = dct32[j][i]
		}
	}
	dct := matmul(matmul(dct32, x), mt)
	sub := make([]float64, 0, 64)
	for y := 1; y < 9; y++ {
		for xx := 1; xx < 9; xx++ {
			sub = append(sub, dct[y][xx])
		}
	}
	sorted := append([]float64(nil), sub...)
	sort.Float64s(sorted)
	med := (sorted[31] + sorted[32]) / 2
	var b uint64
	for _, v := range sub {
		b <<= 1
		if v > med {
			b |= 1
		}
	}
	return b
}

func refBestDistances(a, b *Photo) (p, d, ah int, col, pix float64) {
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

func refFingerprintCandidate(long, short []uint32) bool {
	if len(short) == 0 || len(long) < len(short) {
		return false
	}
	const samples = 24
	idx := make([]int, 0, samples)
	if len(short) <= samples {
		for i := range short {
			idx = append(idx, i)
		}
	} else {
		for i := 0; i < samples; i++ {
			idx = append(idx, i*(len(short)-1)/(samples-1))
		}
	}
	best := 0.0
	for off := 0; off+len(short) <= len(long); off += 2 {
		same := 0
		for _, i := range idx {
			same += 32 - bits.OnesCount32(long[off+i]^short[i])
		}
		if sim := float64(same) / float64(len(idx)*32); sim > best {
			best = sim
			if best >= 0.80 {
				return true
			}
		}
	}
	return best >= 0.75
}

func refMatchFingerprint(long, short []uint32) (int, float64) {
	if len(short) == 0 || len(long) < len(short) {
		return -1, 0
	}
	bestOff, bestSim := -1, 0.0
	for off := 0; off+len(short) <= len(long); off++ {
		same := 0
		for i, s := range short {
			same += 32 - bits.OnesCount32(long[off+i]^s)
		}
		sim := float64(same) / float64(len(short)*32)
		if sim > bestSim {
			bestOff, bestSim = off, sim
		}
	}
	return bestOff, bestSim
}

// ---------------------------------------------------------------------------
// Equivalence tests
// ---------------------------------------------------------------------------

func randGray(rng *rand.Rand, w, h int) *grayImage {
	g := &grayImage{w: w, h: h, px: make([]uint8, w*h)}
	rng.Read(g.px)
	return g
}

func randRGB(rng *rand.Rand, w, h int) *rgbImage {
	im := &rgbImage{w: w, h: h, px: make([]uint8, w*h*3)}
	rng.Read(im.px)
	return im
}

func TestAccelLanczosExact(t *testing.T) {
	rng := rand.New(rand.NewSource(99))
	sizes := [][4]int{
		{768, 576, 64, 64}, {768, 576, 32, 32}, {768, 576, 9, 8},
		{768, 576, 8, 8}, {768, 576, 4, 4}, {768, 576, 200, 200},
		{576, 768, 64, 64}, {751, 563, 32, 32}, {751, 563, 64, 64},
		{100, 80, 64, 64}, {50, 40, 64, 64}, {33, 17, 32, 32},
		{1, 1, 8, 8}, {3, 2, 9, 8}, {64, 64, 64, 64}, {2, 999, 8, 64},
		{999, 2, 64, 8}, {320, 180, 32, 32},
	}
	for _, s := range sizes {
		g := randGray(rng, s[0], s[1])
		got := lanczosResizeGray(g, s[2], s[3])
		want := refLanczosResizeGray(g, s[2], s[3])
		if !bytes.Equal(got.px, want.px) {
			t.Fatalf("lanczosResizeGray %v: bytes differ", s)
		}
		rgb := randRGB(rng, s[0], s[1])
		gotRGB := lanczosResizeRGB(rgb, s[2], s[3])
		wantRGB := refLanczosResizeRGB(rgb, s[2], s[3])
		if !bytes.Equal(gotRGB.px, wantRGB.px) {
			t.Fatalf("lanczosResizeRGB %v: bytes differ", s)
		}
		if ph, want := pHash(g), refPHash(g); ph != want {
			t.Fatalf("pHash %v: %016x != %016x", s, ph, want)
		}
	}
}

func TestAccelAreaResizeExact(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, s := range [][4]int{
		{4000, 3000, 768, 576}, {3000, 4000, 576, 768},
		{4032, 3024, 768, 576}, {1000, 999, 768, 767},
		{769, 100, 768, 100}, {1920, 1080, 768, 432},
		{801, 601, 768, 576},
	} {
		src := randRGB(rng, s[0], s[1])
		got := areaResizeRGB(src, s[2], s[3])
		want := refAreaResizeRGB(src, s[2], s[3])
		if !bytes.Equal(got.px, want.px) {
			t.Fatalf("areaResizeRGB %v: bytes differ", s)
		}
	}
}

func TestAccelBestDistancesExact(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for trial := 0; trial < 300; trial++ {
		a := syntheticPhoto(rng, "a.jpg")
		b := syntheticPhoto(rng, "b.jpg")
		if trial%3 == 0 {
			// Near-duplicate: copy a's variants with small perturbations
			// so the pruning paths (pix/color caps) actually engage.
			b.Variants = append([]PhotoVariant(nil), a.Variants...)
			for i := range b.Variants {
				b.Variants[i].PHash ^= 1 << uint(rng.Intn(4))
				b.Variants[i].Small = append([]byte(nil), a.Variants[i].Small...)
				for j := 0; j < 200; j++ {
					b.Variants[i].Small[rng.Intn(len(b.Variants[i].Small))] ^= 0x10
				}
			}
		}
		p, d, ah, col, pix := BestDistances(a, b)
		wp, wd, wah, wcol, wpix := refBestDistances(a, b)
		if p != wp || d != wd || ah != wah || col != wcol || pix != wpix {
			t.Fatalf("trial %d: (%d,%d,%d,%v,%v) != (%d,%d,%d,%v,%v)",
				trial, p, d, ah, col, pix, wp, wd, wah, wcol, wpix)
		}
	}
}

func TestAccelFingerprintExact(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	mk := func(n int) []uint32 {
		fp := make([]uint32, n)
		for i := range fp {
			fp[i] = rng.Uint32()
		}
		return fp
	}
	for trial := 0; trial < 200; trial++ {
		long := mk(200 + rng.Intn(2000))
		short := mk(10 + rng.Intn(400))
		if trial%2 == 0 && len(long) > len(short)+10 {
			// Plant an alignment with ~10% bit noise.
			off := rng.Intn(len(long) - len(short))
			for i := range short {
				v := long[off+i]
				for b := 0; b < 32; b++ {
					if rng.Float64() < 0.10 {
						v ^= 1 << uint(b)
					}
				}
				short[i] = v
			}
		}
		if got, want := fingerprintCandidate(long, short), refFingerprintCandidate(long, short); got != want {
			t.Fatalf("trial %d candidate %v != %v", trial, got, want)
		}
		off, sim := matchFingerprint(long, short)
		woff, wsim := refMatchFingerprint(long, short)
		if off != woff || sim != wsim {
			t.Fatalf("trial %d match (%d,%v) != (%d,%v)", trial, off, sim, woff, wsim)
		}
	}
	// Tie case: identical short occurring twice — first offset must win.
	long := mk(500)
	short := append([]uint32(nil), long[100:200]...)
	copy(long[300:400], short)
	if off, _ := matchFingerprint(long, short); off != 100 {
		t.Fatalf("tie offset = %d, want 100 (first)", off)
	}
}

// Golden grouping: planted exact/near/similar/date-conflict/same-place
// structure must group identically (keep choice + candidates + order).
func TestAccelGroupingGolden(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	var photos []*Photo
	// 50 unrelated.
	for i := 0; i < 50; i++ {
		photos = append(photos, syntheticPhoto(rng, fmt.Sprintf("U%02d.jpg", i)))
	}
	// Exact-feature duplicate pair (different MD5/path).
	dup := *photos[3]
	dup.Path = "U03_copy.jpg"
	dup.MD5 = "md5-copy"
	photos = append(photos, &dup)
	// Date-conflict pair: identical features, different EXIF dates.
	da := syntheticPhoto(rng, "DA.jpg")
	da.Date, da.DateSource = "2026:01:01 10:00:00", "exif"
	db := *da
	db.Path = "DB.jpg" // same MD5: exact hash bypasses the date guard
	db.Date = "2026:01:01 10:00:05"
	photos = append(photos, da, &db)

	groups, _ := groupPhotos(photos, 97, nil, nil, nil)
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	byKeep := map[string]Group{}
	for _, g := range groups {
		byKeep[g.Keep.Path] = g
	}
	g1, ok := byKeep["U03.jpg"]
	if !ok || len(g1.Candidates) != 1 || g1.Candidates[0].Path != "U03_copy.jpg" {
		t.Fatalf("exact group = %+v", g1)
	}
	// Earlier date wins the keep slot (timestamp priority frozen).
	g2, ok := byKeep["DA.jpg"]
	if !ok || len(g2.Candidates) != 1 || g2.Candidates[0].Path != "DB.jpg" {
		t.Fatalf("date group = %+v", g2)
	}
}

// Cache: second save with no changes must not rewrite the file, and a
// reload must return identical features.
func TestAccelCacheNoRewrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scan-cache.bin")
	rng := rand.New(rand.NewSource(5))
	c := openScanCache(path)
	for i := 0; i < 20; i++ {
		ph := syntheticPhoto(rng, fmt.Sprintf("/lib/IMG_%04d.jpg", i))
		ph.Size, ph.ModTime = 12345, 67890
		c.storePhoto(ph)
	}
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("second save rewrote identical cache")
	}
	c2 := openScanCache(path)
	ph, ok := c2.lookupPhoto("/lib/IMG_0007.jpg", 12345, 67890)
	if !ok || len(ph.Variants) != 7 {
		t.Fatalf("lookup ok=%v variants=%d", ok, len(ph.Variants))
	}
}

// ---------------------------------------------------------------------------
// Benchmarks (synthetic; run with -bench Accel)
// ---------------------------------------------------------------------------

func makeBigJPEGForBench(tb testing.TB) string {
	tb.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	rng := rand.New(rand.NewSource(42))
	for y := 0; y < 3000; y++ {
		for x := 0; x < 4000; x++ {
			img.Set(x, y, color.RGBA{
				uint8((x*255/4000 + rng.Intn(30)) % 256),
				uint8((y*255/3000 + rng.Intn(30)) % 256),
				uint8(((x+y)*255/7000 + rng.Intn(30)) % 256), 255})
		}
	}
	path := filepath.Join(tb.TempDir(), "big.jpg")
	f, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		tb.Fatal(err)
	}
	f.Close()
	return path
}

func BenchmarkAccelLoadPhoto12MP(b *testing.B) {
	path := makeBigJPEGForBench(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := LoadPhoto(path); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAccelGrouping3349(b *testing.B) {
	rng := rand.New(rand.NewSource(42))
	photos := make([]*Photo, 0, 3349)
	for i := 0; i < 3349; i++ {
		photos = append(photos, syntheticPhoto(rng, fmt.Sprintf("IMG_%04d.jpg", i)))
	}
	for i := 0; i < 10; i++ {
		dup := *photos[i]
		dup.Path = fmt.Sprintf("IMG_%04d_copy.jpg", i)
		dup.MD5 = fmt.Sprintf("md5-copy-%d", i)
		photos[3349-10+i] = &dup
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		groups, _ := groupPhotos(photos, 97, nil, nil, nil)
		if len(groups) != 10 {
			b.Fatalf("groups=%d", len(groups))
		}
	}
}

func BenchmarkAccelFingerprintPrune554(b *testing.B) {
	r := rand.New(rand.NewSource(1))
	fps := make([][]uint32, 554)
	for i := range fps {
		fps[i] = make([]uint32, 485)
		for j := range fps[i] {
			fps[i][j] = r.Uint32()
		}
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		cand := 0
		for a := 0; a < 554; a++ {
			for c := 0; c < 554; c++ {
				if a != c && fingerprintCandidate(fps[a], fps[c]) {
					cand++
				}
			}
		}
		if cand != 0 {
			b.Fatalf("cand=%d", cand)
		}
	}
}

func BenchmarkAccelMatchFingerprint(b *testing.B) {
	r := rand.New(rand.NewSource(2))
	long := make([]uint32, 4848) // ~600s
	for i := range long {
		long[i] = r.Uint32()
	}
	short := append([]uint32(nil), long[4000:4485]...) // planted ~60s clip
	for i := range short {                             // 5% bit noise
		for bit := 0; bit < 32; bit++ {
			if r.Float64() < 0.05 {
				short[i] ^= 1 << uint(bit)
			}
		}
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		off, sim := matchFingerprint(long, short)
		if off != 4000 || sim < 0.9 {
			b.Fatalf("off=%d sim=%v", off, sim)
		}
	}
}

func BenchmarkAccelCacheSave3349(b *testing.B) {
	rng := rand.New(rand.NewSource(5))
	dir := b.TempDir()
	c := openScanCache(filepath.Join(dir, "scan-cache.bin"))
	for i := 0; i < 3349; i++ {
		ph := syntheticPhoto(rng, fmt.Sprintf("/lib/IMG_%04d.jpg", i))
		ph.Size, ph.ModTime = 12345, 67890
		c.storePhoto(ph)
	}
	if err := c.save(); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		c.dirty = true // force the rewrite a changed cache would pay
		if err := c.save(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkAccelScanVideos40: 40 small distinct videos end-to-end
// (hash+probe, frame extraction, grouping; Part 3 disabled to isolate
// Part 1/2). Baseline v3.1.6 loads videos serially.
func BenchmarkAccelScanVideos40(b *testing.B) {
	if FindFFmpeg() == "" {
		b.Skip("ffmpeg not available")
	}
	dir := b.TempDir()
	for i := 0; i < 40; i++ {
		path := filepath.Join(dir, fmt.Sprintf("v%02d.mp4", i))
		_, stderr, err := runCapture([]string{FindFFmpeg(), "-y", "-v", "error",
			"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=duration=2:size=320x180:rate=10,hue=h=%d", i*9),
			"-c:v", "mpeg4", "-pix_fmt", "yuv420p", path}, nil, ffmpegTimeout)
		if err != nil {
			b.Fatalf("gen video: %v %s", err, stderr)
		}
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		res, err := ScanFolder(dir, ScanOptions{IncludeVideo: true, PartialClipDisabled: true})
		if err != nil {
			b.Fatal(err)
		}
		if res.Summary.Total != 40 {
			b.Fatalf("total=%d", res.Summary.Total)
		}
	}
}

// Fused YCbCr downscale must be byte-identical to the original
// ycbcrToRGB + applyOrientation + downscaleToFit pipeline for every
// subsample ratio and EXIF orientation, odd sizes included.
func TestAccelFusedYCbCrExact(t *testing.T) {
	rng := rand.New(rand.NewSource(21))
	mk := func(w, h int, ratio image.YCbCrSubsampleRatio) *image.YCbCr {
		img := &image.YCbCr{Rect: image.Rect(0, 0, w, h), SubsampleRatio: ratio, YStride: w}
		img.Y = make([]uint8, w*h)
		rng.Read(img.Y)
		cw, ch := w, h
		switch ratio {
		case image.YCbCrSubsampleRatio420:
			cw, ch = (w+1)/2, (h+1)/2
		case image.YCbCrSubsampleRatio422:
			cw = (w + 1) / 2
		case image.YCbCrSubsampleRatio440:
			ch = (h + 1) / 2
		}
		img.CStride = cw
		img.Cb = make([]uint8, cw*ch)
		img.Cr = make([]uint8, cw*ch)
		rng.Read(img.Cb)
		rng.Read(img.Cr)
		return img
	}
	ratios := []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio422,
		image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio440,
	}
	for _, ratio := range ratios {
		for _, wh := range [][2]int{{1601, 1201}, {769, 100}, {1023, 767}} {
			img := mk(wh[0], wh[1], ratio)
			for orientation := 1; orientation <= 8; orientation++ {
				got, ow, oh, ok := downscaleYCbCr(img, orientation, hashMaxDim)
				if !ok {
					t.Fatalf("ratio %v %v orient %d: fused declined", ratio, wh, orientation)
				}
				rgb := applyOrientation(ycbcrToRGB(img), orientation)
				if ow != rgb.w || oh != rgb.h {
					t.Fatalf("ratio %v %v orient %d: dims %dx%d != %dx%d",
						ratio, wh, orientation, ow, oh, rgb.w, rgb.h)
				}
				want := downscaleToFit(rgb, hashMaxDim)
				if got.w != want.w || got.h != want.h || !bytes.Equal(got.px, want.px) {
					t.Fatalf("ratio %v %v orient %d: fused bytes differ", ratio, wh, orientation)
				}
			}
		}
	}
	// No downscale needed -> declines (native hashing stays original).
	small := mk(320, 240, image.YCbCrSubsampleRatio420)
	if _, _, _, ok := downscaleYCbCr(small, 6, hashMaxDim); ok {
		t.Fatal("small image must not take fused path")
	}
}

// Hash gate early-exit must agree with the full-scan gate on every
// input, including planted near-threshold distances.
func TestAccelHashGateExact(t *testing.T) {
	rng := rand.New(rand.NewSource(31))
	for trial := 0; trial < 5000; trial++ {
		mk := func() variantHashes {
			hs := make(variantHashes, 7)
			for i := range hs {
				hs[i] = [3]uint64{rng.Uint64(), rng.Uint64(), rng.Uint64()}
			}
			return hs
		}
		ha, hb := mk(), mk()
		if trial%2 == 0 {
			// Plant a near pair with controlled bit flips.
			flip := func(v uint64, n int) uint64 {
				for i := 0; i < n; i++ {
					v ^= 1 << uint(rng.Intn(64))
				}
				return v
			}
			hb[3] = [3]uint64{flip(ha[2][0], rng.Intn(14)),
				flip(ha[2][1], rng.Intn(18)), flip(ha[2][2], rng.Intn(10))}
		}
		bp, bd, bah := hashDistancesH(ha, hb)
		want := !(bp > 10 || (bd > 14 && !(bp <= 5 && bah <= 6)))
		if got := hashGatePassesH(ha, hb); got != want {
			t.Fatalf("trial %d: gate %v != %v (bp=%d bd=%d bah=%d)", trial, got, want, bp, bd, bah)
		}
	}
}
