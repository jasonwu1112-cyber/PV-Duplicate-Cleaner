package engine

import (
	"encoding/binary"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Minimal JPEG EXIF parser (pure Go, no external library).
//
// Reads DateTimeOriginal (tag 0x9003, ExifIFD) and Orientation (tag 0x0112,
// IFD0) from a JPEG's APP1 segment. DateTime (tag 0x0132, IFD0) is the
// fallback, matching Python's _exif_date which accepts either name.
// PNG eXIf chunks are not parsed (the Python engine's EXIF guard is
// effectively JPEG-only in practice: phone photos are JPEG/HEIC).
// ---------------------------------------------------------------------------

// exifInfo is what we need from a JPEG's EXIF data.
type exifInfo struct {
	date        string // DateTimeOriginal, or DateTime fallback, "" if none
	orientation int    // 1 if missing
	gpsLat      float64
	gpsLon      float64
	hasGPS      bool
	// score counts EXIF tags present (IFD0 + ExifIFD + GPS IFD):
	// the keep-choice EXIF-completeness measure (v3.1.2). A copy whose
	// EXIF is more complete than the original's may still be kept.
	score int
}

// parseExif extracts EXIF info from raw JPEG bytes. It never fails loudly:
// any malformed structure just yields an empty result.
func parseExif(data []byte) exifInfo {
	out := exifInfo{orientation: 1}
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return out
	}
	// Walk JPEG segments looking for APP1 ("Exif\x00\x00").
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return out
		}
		marker := data[pos+1]
		segLen := int(data[pos+2])<<8 | int(data[pos+3])
		if segLen < 2 || pos+2+segLen > len(data) {
			return out
		}
		if marker == 0xE1 { // APP1
			seg := data[pos+4 : pos+2+segLen]
			if len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
				return parseTIFF(seg[6:])
			}
		}
		if marker == 0xDA { // SOS: image data starts, no more metadata
			return out
		}
		pos += 2 + segLen
	}
	return out
}

// parseTIFF parses the TIFF structure inside an EXIF APP1 segment.
//
// It mirrors Pillow's getexif() iteration order: IFD0 entries first (in
// file order), then the ExifIFD entries (in file order). The first tag
// named DateTimeOriginal (0x9003) or DateTime (0x0132) wins, matching
// Python's _exif_date. (Some writers, including Pillow itself, store
// 0x9003 directly in IFD0 with no 0x8769 pointer at all.)
func parseTIFF(t []byte) exifInfo {
	out := exifInfo{orientation: 1}
	if len(t) < 8 {
		return out
	}
	var order binary.ByteOrder
	switch {
	case t[0] == 'I' && t[1] == 'I':
		order = binary.LittleEndian
	case t[0] == 'M' && t[1] == 'M':
		order = binary.BigEndian
	default:
		return out
	}
	if order.Uint16(t[2:4]) != 42 {
		return out
	}
	ifd0Off := int(order.Uint32(t[4:8]))
	ifd0 := readIFD(t, order, ifd0Off)
	if ifd0 == nil {
		return out
	}
	out.score += len(ifd0)
	exifOff := -1
	gpsOff := -1
	for _, e := range ifd0 {
		switch e.tag {
		case 0x0112: // Orientation (SHORT) in IFD0
			if len(e.raw) >= 2 {
				out.orientation = int(order.Uint16(e.raw[:2]))
			}
		case 0x8825: // GPS IFD pointer (v3.1)
			if len(e.raw) >= 4 {
				gpsOff = int(order.Uint32(e.raw[:4]))
			}
		case 0x8769: // ExifIFD pointer (LONG) in IFD0
			if len(e.raw) >= 4 {
				exifOff = int(order.Uint32(e.raw[:4]))
			}
		case 0x9003, 0x0132: // DateTimeOriginal / DateTime
			if out.date == "" {
				out.date = asciiString(e.raw)
			}
		}
	}
	if gpsOff >= 0 {
		if gpsIFD := readIFD(t, order, gpsOff); gpsIFD != nil {
			out.score += len(gpsIFD)
			var latRef, lonRef string
			var lat, lon float64
			var latOK, lonOK bool
			for _, e := range gpsIFD {
				switch e.tag {
				case 1:
					latRef = asciiString(e.raw)
				case 2:
					lat, latOK = gpsCoord(e.raw, order)
				case 3:
					lonRef = asciiString(e.raw)
				case 4:
					lon, lonOK = gpsCoord(e.raw, order)
				}
			}
			if latOK && lonOK {
				if latRef == "S" {
					lat = -lat
				}
				if lonRef == "W" {
					lon = -lon
				}
				out.gpsLat, out.gpsLon, out.hasGPS = lat, lon, true
			}
		}
	}
	// ExifIFD entries come after IFD0; the first date tag still wins.
	if exifOff >= 0 {
		if exifIFD := readIFD(t, order, exifOff); exifIFD != nil {
			out.score += len(exifIFD)
			for _, e := range exifIFD {
				if (e.tag == 0x9003 || e.tag == 0x0132) && out.date == "" {
					out.date = asciiString(e.raw)
				}
			}
		}
	}
	return out
}

// ifdEntry is one parsed IFD entry, kept in file order, with its value
// bytes resolved (inline values and offset values alike).
type ifdEntry struct {
	tag uint16
	raw []byte
}

func readIFD(t []byte, order binary.ByteOrder, off int) []ifdEntry {
	if off < 0 || off+2 > len(t) {
		return nil
	}
	count := int(order.Uint16(t[off : off+2]))
	if off+2+count*12 > len(t) {
		return nil
	}
	// Bytes per component for each TIFF field type.
	typeSize := map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8}
	entries := make([]ifdEntry, 0, count)
	for i := 0; i < count; i++ {
		e := t[off+2+i*12 : off+2+(i+1)*12]
		tag := order.Uint16(e[0:2])
		typ := order.Uint16(e[2:4])
		cnt := int(order.Uint32(e[4:8]))
		size, ok := typeSize[typ]
		if !ok {
			continue
		}
		total := size * cnt
		var raw []byte
		if total <= 4 {
			raw = e[8 : 8+total]
		} else {
			vOff := int(order.Uint32(e[8:12]))
			if vOff < 0 || vOff+total > len(t) {
				continue
			}
			raw = t[vOff : vOff+total]
		}
		entries = append(entries, ifdEntry{tag: tag, raw: raw})
	}
	return entries
}

func asciiString(b []byte) string {
	s := string(b)
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// parseExifDate parses "YYYY:MM:DD HH:MM:SS" (EXIF style) or
// "YYYY-MM-DD HH:MM:SS", matching Python's _parse_exif_date.
// It returns the zero time and false when the string is empty or invalid.
func parseExifDate(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2006:01:02 15:04:05", "2006-01-02 15:04:05",
		time.RFC3339Nano, time.RFC3339, // video container creation_time
		"2006-01-02T15:04:05", "2006-01-02",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// dateQuality ranks how trustworthy a capture timestamp is for the keep
// choice (v2.7, Jason 2026-12-14: most-correct timestamp wins over size /
// resolution, because earlier backups may have been compressed and that
// quality loss is irreversible, while a wrong date breaks archiving).
// Photo EXIF and video container creation_time are top tier, Takeout
// sidecar JSON next, anything unparseable counts as no date.
func dateQuality(date, source string) (quality int, unix int64) {
	return dateQualityParsed(func() (time.Time, bool) { return parseExifDate(date) }, source)
}

// dateQualityParsed is dateQuality with the parse supplied by the
// caller (Photo.parsedDate caches it across grouping comparisons).
func dateQualityParsed(parse func() (time.Time, bool), source string) (quality int, unix int64) {
	t, ok := parse()
	if !ok {
		return 0, 0
	}
	switch source {
	case "exif", "container":
		return 3, t.Unix()
	case "json":
		return 2, t.Unix()
	default:
		return 1, t.Unix()
	}
}

// compareDateScore orders two (quality, unix) date scores: higher quality
// wins; within a tier the earlier timestamp wins (an edited copy is
// usually stamped later than the original). Returns >0 when a wins.
func compareDateScore(aq int, aUnix int64, bq int, bUnix int64) int {
	if aq != bq {
		if aq < bq {
			return -1
		}
		return 1
	}
	if aq == 0 || aUnix == bUnix {
		return 0
	}
	if aUnix < bUnix {
		return 1
	}
	return -1
}

// gpsCoord converts 3 rationals (deg, min, sec) to decimal degrees.
func gpsCoord(raw []byte, order binary.ByteOrder) (float64, bool) {
	if len(raw) < 24 {
		return 0, false
	}
	rat := func(i int) (float64, bool) {
		num := order.Uint32(raw[i*8 : i*8+4])
		den := order.Uint32(raw[i*8+4 : i*8+8])
		if den == 0 {
			return 0, false
		}
		return float64(num) / float64(den), true
	}
	d, ok1 := rat(0)
	m, ok2 := rat(1)
	sec, ok3 := rat(2)
	if !ok1 || !ok2 || !ok3 {
		return 0, false
	}
	return d + m/60 + sec/3600, true
}
