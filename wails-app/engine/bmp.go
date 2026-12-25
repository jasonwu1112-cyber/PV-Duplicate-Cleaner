package engine

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// ---------------------------------------------------------------------------
// Minimal BMP decoder (pure Go).
//
// Go's standard library cannot decode BMP, and the Python engine (Pillow)
// can. This decoder handles the common cases: uncompressed (BI_RGB)
// 24-bit and 32-bit BMPs, bottom-up or top-down rows. Anything else
// (RLE, paletted, 16-bit, ...) returns an error and the caller falls back
// to decoding the file with ffmpeg.
// ---------------------------------------------------------------------------

// decodeBMP decodes BMP bytes into an RGB image.
func decodeBMP(data []byte) (*rgbImage, error) {
	if len(data) < 54 || data[0] != 'B' || data[1] != 'M' {
		return nil, errors.New("not a BMP file")
	}
	dataOff := int(binary.LittleEndian.Uint32(data[10:14]))
	headerSize := int(binary.LittleEndian.Uint32(data[14:18]))
	if headerSize < 40 {
		return nil, fmt.Errorf("unsupported BMP header size %d", headerSize)
	}
	width := int(int32(binary.LittleEndian.Uint32(data[18:22])))
	height := int(int32(binary.LittleEndian.Uint32(data[22:26])))
	planes := binary.LittleEndian.Uint16(data[26:28])
	bitCount := binary.LittleEndian.Uint16(data[28:30])
	compression := binary.LittleEndian.Uint32(data[30:34])
	if planes != 1 {
		return nil, fmt.Errorf("unsupported BMP planes %d", planes)
	}
	if compression != 0 {
		return nil, fmt.Errorf("unsupported BMP compression %d", compression)
	}
	if bitCount != 24 && bitCount != 32 {
		return nil, fmt.Errorf("unsupported BMP bit depth %d", bitCount)
	}
	if width <= 0 || height == 0 {
		return nil, errors.New("invalid BMP dimensions")
	}
	topDown := false
	if height < 0 {
		height = -height
		topDown = true
	}
	bytesPerPixel := int(bitCount) / 8
	// Rows are padded to a multiple of 4 bytes.
	stride := (width*bytesPerPixel + 3) &^ 3
	if dataOff+stride*height > len(data) {
		return nil, errors.New("BMP data truncated")
	}
	out := &rgbImage{w: width, h: height, px: make([]uint8, width*height*3)}
	for y := 0; y < height; y++ {
		srcY := y
		if !topDown {
			srcY = height - 1 - y
		}
		row := data[dataOff+srcY*stride:]
		for x := 0; x < width; x++ {
			di := (y*width + x) * 3
			si := x * bytesPerPixel
			out.px[di] = row[si+2]   // R
			out.px[di+1] = row[si+1] // G
			out.px[di+2] = row[si]   // B
		}
	}
	return out, nil
}
