package main

// v3.2 thumbnail acceleration: equivalence vs the pre-v3.2 resizeImage
// (verbatim copy below) + synthetic benchmark.

import (
	"bytes"
	"image"
	"image/color"
	"math/rand"
	"testing"
)

func refResizeImage(src image.Image, maxW int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW {
		return src
	}
	dw := maxW
	dh := h * maxW / w
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := y * h / dh
		y1 := (y + 1) * h / dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0 := x * w / dw
			x1 := (x + 1) * w / dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a uint64
			var n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r += uint64(cr)
					g += uint64(cg)
					bl += uint64(cb)
					a += uint64(ca)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(bl / n >> 8), A: uint8(a / n >> 8)})
		}
	}
	return dst
}

func TestAccelResizeImageExact(t *testing.T) {
	rng := rand.New(rand.NewSource(9))
	mkYCbCr := func(w, h int, ratio image.YCbCrSubsampleRatio) *image.YCbCr {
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
	rgba := image.NewRGBA(image.Rect(0, 0, 801, 601))
	rng.Read(rgba.Pix)
	nrgba := image.NewNRGBA(image.Rect(0, 0, 801, 601))
	rng.Read(nrgba.Pix)
	gray := image.NewGray(image.Rect(0, 0, 801, 601))
	rng.Read(gray.Pix)
	imgs := []image.Image{
		mkYCbCr(801, 601, image.YCbCrSubsampleRatio420),
		mkYCbCr(801, 601, image.YCbCrSubsampleRatio422),
		mkYCbCr(801, 601, image.YCbCrSubsampleRatio444),
		mkYCbCr(801, 601, image.YCbCrSubsampleRatio440),
		mkYCbCr(4000, 3000, image.YCbCrSubsampleRatio420),
		rgba, nrgba, gray,
	}
	for i, img := range imgs {
		got := resizeImage(img, 320).(*image.RGBA)
		want := refResizeImage(img, 320).(*image.RGBA)
		if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("img %d (%T): thumbnail bytes differ", i, img)
		}
	}
}

func BenchmarkAccelResizeThumb12MP(b *testing.B) {
	rng := rand.New(rand.NewSource(9))
	w, h := 4000, 3000
	img := &image.YCbCr{Rect: image.Rect(0, 0, w, h),
		SubsampleRatio: image.YCbCrSubsampleRatio420, YStride: w, CStride: w / 2}
	img.Y = make([]uint8, w*h)
	rng.Read(img.Y)
	img.Cb = make([]uint8, w/2*h/2)
	img.Cr = make([]uint8, w/2*h/2)
	rng.Read(img.Cb)
	rng.Read(img.Cr)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = resizeImage(img, 320)
	}
}
