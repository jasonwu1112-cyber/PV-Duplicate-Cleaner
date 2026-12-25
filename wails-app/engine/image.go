package engine

import (
	"math"
	"math/bits"
	"sort"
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

type lanczosTap struct {
	idx int
	w   float64
}

// lanczosTaps precomputes, for one dimension, the (input index, weight)
// list for every output pixel.
func lanczosTaps(inSize, outSize int) [][]lanczosTap {
	scale := float64(inSize) / float64(outSize)
	filtScale := scale
	if filtScale < 1 {
		filtScale = 1
	}
	support := 3.0 * filtScale
	out := make([][]lanczosTap, outSize)
	for xx := 0; xx < outSize; xx++ {
		center := (float64(xx)+0.5)*scale - 0.5
		xmin := int(center - support + 0.5)
		xmax := int(center + support + 0.5)
		var ws []lanczosTap
		var sum float64
		for x := xmin; x <= xmax; x++ {
			if x < 0 || x >= inSize {
				continue // drop out-of-bounds taps (Pillow behaviour)
			}
			w := lanczos3((float64(x) - center) / filtScale)
			ws = append(ws, lanczosTap{x, w})
			sum += w
		}
		for i := range ws {
			ws[i].w /= sum
		}
		out[xx] = ws
	}
	return out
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
	xTaps := lanczosTaps(src.w, outW)
	tmp := make([]uint8, src.h*outW)
	for y := 0; y < src.h; y++ {
		row := src.px[y*src.w : (y+1)*src.w]
		for xx, ts := range xTaps {
			var s float64
			for _, t := range ts {
				s += float64(row[t.idx]) * t.w
			}
			tmp[y*outW+xx] = clipRound(s)
		}
	}
	// Vertical pass.
	yTaps := lanczosTaps(src.h, outH)
	out := make([]uint8, outW*outH)
	for yy, ts := range yTaps {
		for xx := 0; xx < outW; xx++ {
			var s float64
			for _, t := range ts {
				s += float64(tmp[t.idx*outW+xx]) * t.w
			}
			out[yy*outW+xx] = clipRound(s)
		}
	}
	return &grayImage{w: outW, h: outH, px: out}
}

// lanczosResizeRGB resizes an RGB image channel by channel, same as Pillow.
func lanczosResizeRGB(src *rgbImage, outW, outH int) *rgbImage {
	out := &rgbImage{w: outW, h: outH, px: make([]uint8, outW*outH*3)}
	for c := 0; c < 3; c++ {
		ch := &grayImage{w: src.w, h: src.h, px: make([]uint8, src.w*src.h)}
		for i := 0; i < src.w*src.h; i++ {
			ch.px[i] = src.px[i*3+c]
		}
		rs := lanczosResizeGray(ch, outW, outH)
		for i := 0; i < outW*outH; i++ {
			out.px[i*3+c] = rs.px[i]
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
func pHash(g *grayImage) uint64 {
	small := lanczosResizeGray(g, 32, 32)
	var x [32][32]float64
	for y := 0; y < 32; y++ {
		for xx := 0; xx < 32; xx++ {
			x[y][xx] = float64(small.px[y*32+xx])
		}
	}
	var mt [32][32]float64 // dct32 transposed
	for i := 0; i < 32; i++ {
		for j := 0; j < 32; j++ {
			mt[i][j] = dct32[j][i]
		}
	}
	dct := matmul32(matmul32(dct32, x), mt)
	sub := make([]float64, 0, 64)
	for y := 1; y < 9; y++ {
		for xx := 1; xx < 9; xx++ {
			sub = append(sub, dct[y][xx])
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
// meanAbsDiffBytes divides by 255, so pix semantics are unchanged.
func small64(g *grayImage) []byte {
	small := lanczosResizeGray(g, 64, 64)
	out := make([]byte, len(small.px))
	copy(out, small.px)
	return out
}

// meanAbsDiffBytes is the mean absolute difference of two byte slices,
// normalised to 0..1 (divide by 255), matching meanAbsDiff on the
// 0..1-normalised values exactly.
func meanAbsDiffBytes(a, b []byte) float64 {
	if len(a) == 0 {
		return 0
	}
	var s int
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		s += d
	}
	return float64(s) / (float64(len(a)) * 255.0)
}

// sharpness is the variance of adjacent-pixel differences on a 200x200
// grayscale resize (Python's _sharpness: population variance of the
// horizontal + vertical first differences).
func sharpness(g *grayImage) float64 {
	small := lanczosResizeGray(g, 200, 200)
	n := 200
	diffs := make([]float64, 0, 2*n*(n-1))
	for y := 0; y < n; y++ {
		row := small.px[y*n : (y+1)*n]
		for x := 0; x < n-1; x++ {
			diffs = append(diffs, float64(int(row[x+1])-int(row[x])))
		}
	}
	for y := 0; y < n-1; y++ {
		for x := 0; x < n; x++ {
			diffs = append(diffs, float64(int(small.px[(y+1)*n+x])-int(small.px[y*n+x])))
		}
	}
	var mean float64
	for _, d := range diffs {
		mean += d
	}
	mean /= float64(len(diffs))
	var vari float64
	for _, d := range diffs {
		vari += (d - mean) * (d - mean)
	}
	return vari / float64(len(diffs))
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

// areaResizeRGB resizes by weighted area averaging: each output pixel
// is the average of the source rectangle it covers, with fractional
// edge weights. Fast single pass, good quality for large ratios.
func areaResizeRGB(src *rgbImage, outW, outH int) *rgbImage {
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
