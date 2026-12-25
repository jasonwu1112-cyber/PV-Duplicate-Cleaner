package engine

import (
	"math"
	"math/bits"
	"sort"
	"sync"
)

// ---------------------------------------------------------------------------
// Pixel buffers
// ---------------------------------------------------------------------------

// rgbImage is an RGB image: 3 bytes per pixel, row-major, no alpha.
// It is the common in-memory form for hashing, matching Pillow's RGB mode.
type rgbImage struct {
	w, h int
	px   []uint8 // length w*h*3: R, G, B, R, G, B, ...
}

func (im *rgbImage) at(x, y int) (r, g, b uint8) {
	i := (y*im.w + x) * 3
	return im.px[i], im.px[i+1], im.px[i+2]
}

// grayImage is a single-channel image, row-major.
type grayImage struct {
	w, h int
	px   []uint8 // length w*h
}

func (im *grayImage) at(x, y int) uint8 { return im.px[y*im.w+x] }

// toGray converts an RGB image to grayscale with the exact formula Pillow's
// convert("L") uses (ITU-R 601-2 luma, fixed-point rounding):
//
//	L = (R*19595 + G*38470 + B*7471 + 0x8000) >> 16
//
// Verified against Pillow 10.2: 0 mismatches on 20000 random colours.
func toGray(rgb *rgbImage) *grayImage {
	g := &grayImage{w: rgb.w, h: rgb.h, px: make([]uint8, rgb.w*rgb.h)}
	for i := 0; i < rgb.w*rgb.h; i++ {
		r := uint32(rgb.px[i*3])
		gg := uint32(rgb.px[i*3+1])
		b := uint32(rgb.px[i*3+2])
		g.px[i] = uint8((r*19595 + gg*38470 + b*7471 + 0x8000) >> 16)
	}
	return g
}

// ---------------------------------------------------------------------------
// Lanczos-3 resize, matching Pillow's Image.resize(..., Image.LANCZOS)
// ---------------------------------------------------------------------------
//
// Pillow's algorithm, reverse-engineered and verified bit-for-bit against
// Pillow 10.2 on random images (0 differing pixels on 32x32 / 9x8 / 8x8 /
// 4x4 / 64x64; a handful of +/-1 pixels on 200x200 out of 40000):
//
//   - Separable two-pass (horizontal, then vertical). The horizontal pass
//     output is rounded to uint8 (floor(v+0.5), clipped) before the vertical
//     pass; the final output is rounded the same way.
//   - Lanczos-3 kernel: sinc(x) * sinc(x/3), support 3 * scale for
//     downscaling (scale = in/out), 3 for upscaling.
//   - Output pixel centre: (xx + 0.5) * scale - 0.5.
//   - Tap window: xmin = int(center - support + 0.5), xmax = int(center +
//     support + 0.5) (C-style truncation toward zero).
//   - Out-of-bounds taps are DROPPED (not clamped into the edge pixel) and
//     the remaining weights are renormalised to sum to 1.
//   - Final rounding is floor(v + 0.5), clipped to [0, 255].
//
// Staged downscaling to an intermediate size changes pHash by up to
// 8 bits and dHash by up to 5 bits versus direct full-resolution
// resize, so images at or below hashMaxDim are always resized directly
// from native resolution. Larger photos hash from a <=768px
// area-averaged intermediate for speed (v2.0.4: full-res hashing of a
// 12MP photo took ~6s; grouping is unaffected because every copy goes
// through the same pipeline).

func lanczos3(x float64) float64 {
	if x < -3.0 || x > 3.0 {
		return 0.0
	}
	if x == 0.0 {
		return 1.0
	}
	px := math.Pi * x
	return math.Sin(px) / px * math.Sin(px/3.0) / (px / 3.0)
}

// lanczosAxis holds, for one dimension, the tap window of every output
// pixel as (start index, weights). Tap indices are contiguous
// (xmin..xmax clipped to the input), so storing start+weights instead
// of (idx, weight) pairs makes the inner loop a sequential scan.
// Axes are cached by (inSize, outSize): a photo scan reuses the same
// handful of axes (768->64/32/9/8/4/200 and rotations) for every
// variant of every photo, and recomputing them meant ~100k sin() calls
// per photo (v3.2). Cached weights are the identical float64 values
// the uncached computation produced, so results are bit-identical.
type lanczosAxis struct {
	starts  []int
	weights [][]float64
}

var (
	lanczosCacheMu sync.RWMutex
	lanczosCache   = map[[2]int]*lanczosAxis{}
)

func lanczosTaps(inSize, outSize int) *lanczosAxis {
	key := [2]int{inSize, outSize}
	lanczosCacheMu.RLock()
	ax := lanczosCache[key]
	lanczosCacheMu.RUnlock()
	if ax != nil {
		return ax
	}
	scale := float64(inSize) / float64(outSize)
	filtScale := scale
	if filtScale < 1 {
		filtScale = 1
	}
	support := 3.0 * filtScale
	ax = &lanczosAxis{
		starts:  make([]int, outSize),
		weights: make([][]float64, outSize),
	}
	for xx := 0; xx < outSize; xx++ {
		center := (float64(xx)+0.5)*scale - 0.5
		xmin := int(center - support + 0.5)
		xmax := int(center + support + 0.5)
		start := max(xmin, 0)
		end := min(xmax, inSize-1)
		ws := make([]float64, 0, end-start+1)
		var sum float64
		for x := start; x <= end; x++ {
			w := lanczos3((float64(x) - center) / filtScale)
			ws = append(ws, w)
			sum += w
		}
		for i := range ws {
			ws[i] /= sum
		}
		ax.starts[xx] = start
		ax.weights[xx] = ws
	}
	lanczosCacheMu.Lock()
	if len(lanczosCache) >= 512 {
		lanczosCache = map[[2]int]*lanczosAxis{} // bound memory on odd sizes
	}
	lanczosCache[key] = ax
	lanczosCacheMu.Unlock()
	return ax
}

func clipRound(v float64) uint8 {
	r := math.Floor(v + 0.5)
	if r < 0 {
		return 0
	}
	if r > 255 {
		return 255
	}
	return uint8(r)
}

// lanczosResizeGray resizes a grayscale image with Pillow-compatible LANCZOS.
func lanczosResizeGray(src *grayImage, outW, outH int) *grayImage {
	if src.w == outW && src.h == outH {
		out := &grayImage{w: outW, h: outH, px: make([]uint8, len(src.px))}
		copy(out.px, src.px)
		return out
	}
	// Horizontal pass into a uint8 intermediate (Pillow rounds here).
	xAxis := lanczosTaps(src.w, outW)
	tmp := make([]uint8, src.h*outW)
	for y := 0; y < src.h; y++ {
		row := src.px[y*src.w : (y+1)*src.w]
		dst := tmp[y*outW : (y+1)*outW]
		for xx, ws := range xAxis.weights {
			seg := row[xAxis.starts[xx]:]
			var sum float64
			for i, w := range ws {
				sum += float64(seg[i]) * w
			}
			dst[xx] = clipRound(sum)
		}
	}
	// Vertical pass. Accumulating whole rows (tap-major) keeps the
	// per-output summation order identical to the naive yy/xx/tap loop
	// (taps ascending) while streaming tmp rows sequentially (v3.2).
	yAxis := lanczosTaps(src.h, outH)
	out := make([]uint8, outW*outH)
	acc := make([]float64, outW)
	for yy, ws := range yAxis.weights {
		clear(acc)
		start := yAxis.starts[yy]
		for i, w := range ws {
			row := tmp[(start+i)*outW : (start+i+1)*outW]
			for xx, v := range row {
				acc[xx] += float64(v) * w
			}
		}
		dst := out[yy*outW : (yy+1)*outW]
		for xx, v := range acc {
			dst[xx] = clipRound(v)
		}
	}
	return &grayImage{w: outW, h: outH, px: out}
}

// lanczosResizeRGB resizes an RGB image channel by channel, same as
// Pillow. The three channels share one pass (v3.2): per-channel
// arithmetic and summation order are unchanged, so output bytes are
// identical to resizing each channel separately, without extracting
// three channel planes first.
func lanczosResizeRGB(src *rgbImage, outW, outH int) *rgbImage {
	out := &rgbImage{w: outW, h: outH, px: make([]uint8, outW*outH*3)}
	if src.w == outW && src.h == outH {
		copy(out.px, src.px)
		return out
	}
	xAxis := lanczosTaps(src.w, outW)
	tmp := make([]uint8, src.h*outW*3)
	for y := 0; y < src.h; y++ {
		row := src.px[y*src.w*3 : (y+1)*src.w*3]
		dst := tmp[y*outW*3 : (y+1)*outW*3]
		for xx, ws := range xAxis.weights {
			seg := row[xAxis.starts[xx]*3:]
			var sr, sg, sb float64
			for i, w := range ws {
				sr += float64(seg[i*3]) * w
				sg += float64(seg[i*3+1]) * w
				sb += float64(seg[i*3+2]) * w
			}
			dst[xx*3] = clipRound(sr)
			dst[xx*3+1] = clipRound(sg)
			dst[xx*3+2] = clipRound(sb)
		}
	}
	yAxis := lanczosTaps(src.h, outH)
	acc := make([]float64, outW*3)
	for yy, ws := range yAxis.weights {
		clear(acc)
		start := yAxis.starts[yy]
		for i, w := range ws {
			row := tmp[(start+i)*outW*3 : (start+i+1)*outW*3]
			for xx, v := range row {
				acc[xx] += float64(v) * w
			}
		}
		dst := out.px[yy*outW*3 : (yy+1)*outW*3]
		for xx, v := range acc {
			dst[xx] = clipRound(v)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Image transforms (for the variant set)
// ---------------------------------------------------------------------------

// rotate90CW rotates 90 degrees clockwise. The Python engine uses
// Pillow rotate(90) (counter-clockwise); the variant SET {90, 180, 270}
// is identical either way, and best_distances takes the minimum over all
// variants, so the direction does not change any result.
func rotate90CW(src *rgbImage) *rgbImage {
	out := &rgbImage{w: src.h, h: src.w, px: make([]uint8, len(src.px))}
	for y := 0; y < src.h; y++ {
		for x := 0; x < src.w; x++ {
			si := (y*src.w + x) * 3
			// Source (x, y) moves to new (H-1-y, x); new width is H.
			di := (x*src.h + (src.h - 1 - y)) * 3
			out.px[di], out.px[di+1], out.px[di+2] = src.px[si], src.px[si+1], src.px[si+2]
		}
	}
	return out
}

func rotate180(src *rgbImage) *rgbImage {
	out := &rgbImage{w: src.w, h: src.h, px: make([]uint8, len(src.px))}
	for y := 0; y < src.h; y++ {
		for x := 0; x < src.w; x++ {
			si := (y*src.w + x) * 3
			di := ((src.h-1-y)*src.w + (src.w - 1 - x)) * 3
			out.px[di], out.px[di+1], out.px[di+2] = src.px[si], src.px[si+1], src.px[si+2]
		}
	}
	return out
}

func rotate270CW(src *rgbImage) *rgbImage {
	out := &rgbImage{w: src.h, h: src.w, px: make([]uint8, len(src.px))}
	for y := 0; y < src.h; y++ {
		for x := 0; x < src.w; x++ {
			si := (y*src.w + x) * 3
			// Source (x, y) moves to new (y, W-1-x); new width is H.
			di := ((src.w-1-x)*src.h + y) * 3
			out.px[di], out.px[di+1], out.px[di+2] = src.px[si], src.px[si+1], src.px[si+2]
		}
	}
	return out
}

// mirror flips left-right (Pillow ImageOps.mirror).
func mirror(src *rgbImage) *rgbImage {
	out := &rgbImage{w: src.w, h: src.h, px: make([]uint8, len(src.px))}
	for y := 0; y < src.h; y++ {
		for x := 0; x < src.w; x++ {
			si := (y*src.w + x) * 3
			di := (y*src.w + (src.w - 1 - x)) * 3
			out.px[di], out.px[di+1], out.px[di+2] = src.px[si], src.px[si+1], src.px[si+2]
		}
	}
	return out
}

// crop returns the sub-image [x0, x1) x [y0, y1), like Pillow's crop().
func crop(src *rgbImage, x0, y0, x1, y1 int) *rgbImage {
	w, h := x1-x0, y1-y0
	out := &rgbImage{w: w, h: h, px: make([]uint8, w*h*3)}
	for y := 0; y < h; y++ {
		si := ((y0+y)*src.w + x0) * 3
		di := y * w * 3
		copy(out.px[di:di+w*3], src.px[si:si+w*3])
	}
	return out
}

// applyOrientation applies an EXIF orientation tag (1-8) to an RGB image,
// exactly like Pillow's ImageOps.exif_transpose. Orientation 1 is a no-op.
func applyOrientation(src *rgbImage, orientation int) *rgbImage {
	switch orientation {
	case 2: // mirror horizontal
		return mirror(src)
	case 3: // rotate 180
		return rotate180(src)
	case 4: // mirror vertical: flip top-bottom
		out := &rgbImage{w: src.w, h: src.h, px: make([]uint8, len(src.px))}
		for y := 0; y < src.h; y++ {
			si := y * src.w * 3
			di := (src.h - 1 - y) * src.w * 3
			copy(out.px[di:di+src.w*3], src.px[si:si+src.w*3])
		}
		return out
	case 5: // mirror horizontal + rotate 270 CW
		return rotate270CW(mirror(src))
	case 6: // rotate 90 CW
		return rotate90CW(src)
	case 7: // mirror horizontal + rotate 90 CW
		return rotate90CW(mirror(src))
	case 8: // rotate 270 CW
		return rotate270CW(src)
	default: // 1 or unknown: no change
		return src
	}
}

// ---------------------------------------------------------------------------
// Perceptual hashes
// ---------------------------------------------------------------------------

// dct32 is the 32x32 DCT matrix, matching Python's _dct_matrix(32):
// M[k][i] = cos((2i+1) * k * pi / 64), row 0 scaled by sqrt(1/32),
// rows 1.. scaled by sqrt(2/32).
var dct32 [32][32]float64
var dct32T [32][32]float64 // transpose, precomputed once (v3.2)

func init() {
	for k := 0; k < 32; k++ {
		for i := 0; i < 32; i++ {
			dct32[k][i] = math.Cos(float64(2*i+1) * float64(k) * math.Pi / 64.0)
		}
	}
	s0 := math.Sqrt(1.0 / 32)
	s1 := math.Sqrt(2.0 / 32)
	for i := 0; i < 32; i++ {
		dct32[0][i] *= s0
	}
	for k := 1; k < 32; k++ {
		for i := 0; i < 32; i++ {
			dct32[k][i] *= s1
		}
	}
	for i := 0; i < 32; i++ {
		for j := 0; j < 32; j++ {
			dct32T[i][j] = dct32[j][i]
		}
	}
}

// matmul32 multiplies two 32x32 matrices with the same summation order as
// Python's pure-Python _matmul_py (k ascending), so results match the
// Python engine bit-for-bit in practice (numpy's BLAS order differs but
// the Python project verified both paths give identical hashes).
func matmul32(a, b [32][32]float64) [32][32]float64 {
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

// pHash: 32x32 grayscale -> 2D DCT -> 8x8 low-frequency block (rows/cols
// 1..8, skipping DC) -> median threshold -> 64-bit hash, row-major, first
// value is the most significant bit. The median is NumPy's even-count
// median: the average of the two middle values.
//
// Only rows/cols 1..8 of the DCT are ever read, so only that submatrix
// is computed (v3.2): Y = dct32[1:9] * X, sub = Y * dct32T[:,1:9].
// Each element keeps the original k-ascending summation order, so the
// values (and therefore the hash) are bit-identical to the full
// 32x32 matmul version at ~1/6 the multiplies.
func pHash(g *grayImage) uint64 {
	small := lanczosResizeGray(g, 32, 32)
	var x [32][32]float64
	for y := 0; y < 32; y++ {
		for xx := 0; xx < 32; xx++ {
			x[y][xx] = float64(small.px[y*32+xx])
		}
	}
	var yv [8][32]float64
	for i := 0; i < 8; i++ {
		for j := 0; j < 32; j++ {
			var sum float64
			for k := 0; k < 32; k++ {
				sum += dct32[i+1][k] * x[k][j]
			}
			yv[i][j] = sum
		}
	}
	sub := make([]float64, 0, 64)
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			var sum float64
			for k := 0; k < 32; k++ {
				sum += yv[i][k] * dct32T[k][j+1]
			}
			sub = append(sub, sum)
		}
	}
	sorted := append([]float64(nil), sub...)
	sort.Float64s(sorted)
	med := (sorted[31] + sorted[32]) / 2
	var bits uint64
	for _, v := range sub {
		bits <<= 1
		if v > med {
			bits |= 1
		}
	}
	return bits
}

// dHash: 9x8 grayscale, one bit per horizontal neighbour pair.
func dHash(g *grayImage) uint64 {
	small := lanczosResizeGray(g, 9, 8)
	var bits uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			bits <<= 1
			if small.px[y*9+x] > small.px[y*9+x+1] {
				bits |= 1
			}
		}
	}
	return bits
}

// aHash: 8x8 grayscale, one bit per pixel vs the mean.
func aHash(g *grayImage) uint64 {
	small := lanczosResizeGray(g, 8, 8)
	var sum float64
	for _, v := range small.px {
		sum += float64(v)
	}
	avg := sum / float64(len(small.px))
	var bits uint64
	for _, v := range small.px {
		bits <<= 1
		if float64(v) > avg {
			bits |= 1
		}
	}
	return bits
}

// hashesForImage returns (pHash, dHash, aHash) for a grayscale image,
// matching Python's _hashes_for_image.
func hashesForImage(g *grayImage) (ph, dh, ah uint64) {
	return pHash(g), dHash(g), aHash(g)
}

// colorSig returns the 4x4 colour-layout signature: each cell's average
// RGB, normalised to 0..1 (48 floats), matching Python's _color_sig.
func colorSig(rgb *rgbImage) [48]float64 {
	small := lanczosResizeRGB(rgb, 4, 4)
	var sig [48]float64
	for i := 0; i < 16; i++ {
		sig[i*3] = float64(small.px[i*3]) / 255.0
		sig[i*3+1] = float64(small.px[i*3+1]) / 255.0
		sig[i*3+2] = float64(small.px[i*3+2]) / 255.0
	}
	return sig
}

// small64 returns the 64x64 grayscale image as raw bytes (0..255), used
// for the pixel-difference check (Python's `small` in each variant,
// normalised to 0..1 there). Storing bytes instead of float64 cuts the
// retained feature memory 8x: 7 variants x 4096 cells is ~28KB per photo
// instead of ~224KB, which is the difference between ~94MB and ~750MB
// retained on a 3349-photo library (v2.6 fix for the grouping stall).
func small64(g *grayImage) []byte {
	// lanczosResizeGray returns a fresh buffer; no extra copy (v3.2).
	return lanczosResizeGray(g, 64, 64).px
}

// meanAbsDiffBytes is the mean absolute difference of two byte slices,
// normalised to 0..1 (divide by 255), matching meanAbsDiff on the
// 0..1-normalised values exactly. The sum is integer, so unrolled
// accumulators cannot change the result (v3.2).
func meanAbsDiffBytes(a, b []byte) float64 {
	if len(a) == 0 {
		return 0
	}
	return float64(absDiffSumBytes(a, b)) / (float64(len(a)) * 255.0)
}

func absDiffSumBytes(a, b []byte) int {
	var s0, s1, s2, s3 int
	i := 0
	for ; i+4 <= len(a); i += 4 {
		s0 += absInt(int(a[i]) - int(b[i]))
		s1 += absInt(int(a[i+1]) - int(b[i+1]))
		s2 += absInt(int(a[i+2]) - int(b[i+2]))
		s3 += absInt(int(a[i+3]) - int(b[i+3]))
	}
	for ; i < len(a); i++ {
		s0 += absInt(int(a[i]) - int(b[i]))
	}
	return s0 + s1 + s2 + s3
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// meanAbsDiffBytesCapped is meanAbsDiffBytes with an exact prune: when
// the partial sum already exceeds cap, the true mean cannot beat cap,
// so it returns cap+1 (a value the caller will not select as a new
// minimum) without scanning the rest. When it completes, the result
// is the exact mean. BestDistances uses it against the running best
// pixel difference; the returned minimum is unchanged (v3.2).
func meanAbsDiffBytesCapped(a, b []byte, cap float64) float64 {
	if len(a) == 0 {
		return 0
	}
	limit := cap * float64(len(a)) * 255.0
	sum := 0
	for i := 0; i < len(a); i += 256 {
		end := min(i+256, len(a))
		sum += absDiffSumBytes(a[i:end], b[i:end])
		if float64(sum) > limit {
			return cap + 1
		}
	}
	return float64(sum) / (float64(len(a)) * 255.0)
}

// meanAbsDiffCapped is the float64 analogue for colour signatures:
// partial sums are monotone (terms >= 0) and keep the original
// summation order, so exceeding cap*len proves the mean cannot beat
// cap (v3.2).
func meanAbsDiffCapped(a, b []float64, cap float64) float64 {
	if len(a) == 0 {
		return 0
	}
	limit := cap * float64(len(a))
	var sum float64
	for i := range a {
		d := a[i] - b[i]
		if d < 0 {
			d = -d
		}
		sum += d
		if sum > limit {
			return cap + 1
		}
	}
	return sum / float64(len(a))
}

// sharpness is the variance of adjacent-pixel differences on a 200x200
// grayscale resize (Python's _sharpness: population variance of the
// horizontal + vertical first differences). Two passes over the pixels
// in the original diff order (horizontal row-major, then vertical)
// give the identical float64 result without materialising the diff
// slice (v3.2).
func sharpness(g *grayImage) float64 {
	small := lanczosResizeGray(g, 200, 200)
	n := 200
	count := float64(2 * n * (n - 1))
	var sum float64
	for y := 0; y < n; y++ {
		row := small.px[y*n : (y+1)*n]
		for x := 0; x < n-1; x++ {
			sum += float64(int(row[x+1]) - int(row[x]))
		}
	}
	for y := 0; y < n-1; y++ {
		for x := 0; x < n; x++ {
			sum += float64(int(small.px[(y+1)*n+x]) - int(small.px[y*n+x]))
		}
	}
	mean := sum / count
	var vari float64
	for y := 0; y < n; y++ {
		row := small.px[y*n : (y+1)*n]
		for x := 0; x < n-1; x++ {
			d := float64(int(row[x+1])-int(row[x])) - mean
			vari += d * d
		}
	}
	for y := 0; y < n-1; y++ {
		for x := 0; x < n; x++ {
			d := float64(int(small.px[(y+1)*n+x])-int(small.px[y*n+x])) - mean
			vari += d * d
		}
	}
	return vari / count
}

// meanAbsDiff is the mean absolute difference of two float slices
// (Python's _mean_abs_diff).
func meanAbsDiff(a, b []float64) float64 {
	if len(a) == 0 {
		return 0
	}
	var s float64
	for i := range a {
		d := a[i] - b[i]
		if d < 0 {
			d = -d
		}
		s += d
	}
	return s / float64(len(a))
}

// Hamming returns the number of differing bits between two 64-bit hashes.
func Hamming(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

// ---------------------------------------------------------------------------
// Area-average downscale to a hashing intermediate
// ---------------------------------------------------------------------------

// hashMaxDim caps the longest side of the image the hashing pipeline
// works on. Full-resolution hashing of a 12MP photo needs 35 Lanczos
// resizes from 4000px (~6s single-threaded, measured); from a 768px
// intermediate the same 7 variants take a fraction of a second.
// Duplicate grouping is unaffected: every copy of a photo goes through
// the same pipeline, so relative distances stay small. Images at or
// below the cap are hashed at native resolution, unchanged.
var hashMaxDim = 768

// downscaleToFit returns an area-averaged copy of rgb scaled so its
// longest side is at most maxDim, or rgb itself when already within
// bounds.
func downscaleToFit(rgb *rgbImage, maxDim int) *rgbImage {
	if rgb.w <= maxDim && rgb.h <= maxDim {
		return rgb
	}
	scale := float64(maxDim) / float64(max(rgb.w, rgb.h))
	outW := max(1, int(float64(rgb.w)*scale+0.5))
	outH := max(1, int(float64(rgb.h)*scale+0.5))
	return areaResizeRGB(rgb, outW, outH)
}

// areaAxis precomputes, for one dimension of an area-average resize,
// each output pixel's source start index and fractional edge weights.
// The weight values are computed with the identical float64 formula
// the per-pixel loop used, and accumulation order is unchanged, so
// output bytes are bit-identical (v3.2) without per-source-pixel
// Min/Max recomputation.
type areaAxis struct {
	starts  []int
	weights [][]float64
}

func makeAreaAxis(inSize, outSize int) areaAxis {
	scale := float64(inSize) / float64(outSize)
	ax := areaAxis{starts: make([]int, outSize), weights: make([][]float64, outSize)}
	for o := 0; o < outSize; o++ {
		o0 := float64(o) * scale
		o1 := o0 + scale
		s0 := int(o0)
		s1 := min(inSize, int(math.Ceil(o1)))
		ws := make([]float64, 0, s1-s0)
		for si := s0; si < s1; si++ {
			ws = append(ws, math.Min(o1, float64(si+1))-math.Max(o0, float64(si)))
		}
		ax.starts[o] = s0
		ax.weights[o] = ws
	}
	return ax
}

// areaResizeRGB resizes by weighted area averaging: each output pixel
// is the average of the source rectangle it covers, with fractional
// edge weights. Fast single pass, good quality for large ratios.
func areaResizeRGB(src *rgbImage, outW, outH int) *rgbImage {
	out := &rgbImage{w: outW, h: outH, px: make([]uint8, outW*outH*3)}
	xAxis := makeAreaAxis(src.w, outW)
	yAxis := makeAreaAxis(src.h, outH)
	for oy := 0; oy < outH; oy++ {
		yStart := yAxis.starts[oy]
		for ox := 0; ox < outW; ox++ {
			xStart := xAxis.starts[ox]
			var rSum, gSum, bSum, wSum float64
			for yi, wy := range yAxis.weights[oy] {
				row := (yStart + yi) * src.w * 3
				seg := src.px[row+xStart*3:]
				for xi, wx := range xAxis.weights[ox] {
					w := wx * wy
					i := xi * 3
					rSum += float64(seg[i]) * w
					gSum += float64(seg[i+1]) * w
					bSum += float64(seg[i+2]) * w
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
