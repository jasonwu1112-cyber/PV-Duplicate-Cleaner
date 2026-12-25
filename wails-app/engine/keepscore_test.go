package engine

import "testing"

// v2.7 keep choice: most-correct timestamp first (Jason 2026-12-14).
func TestKeepScoreTimestampFirst(t *testing.T) {
	// (a) Small photo with EXIF beats big photo without any date.
	smallExif := &Photo{Path: "a.jpg", Width: 1512, Height: 2016, Size: 200 << 10, Ext: ".jpg",
		Date: "2016:05:01 10:00:00", DateSource: "exif"}
	bigNoDate := &Photo{Path: "b.jpg", Width: 3024, Height: 4032, Size: 5 << 20, Ext: ".jpg"}
	if smallExif.KeepScore().Compare(bigNoDate.KeepScore()) <= 0 {
		t.Error("(a) small EXIF photo should win over big no-date photo")
	}

	// (b) Small video with container creation_time beats big no-date video.
	smallVid := &Video{Path: "a.mov", Width: 1080, Height: 1920, Size: 60 << 20, Duration: 30,
		Date: "2016-05-01T02:00:00.000000Z", DateSource: "container"}
	bigVid := &Video{Path: "b.mov", Width: 1080, Height: 1920, Size: 78 << 20, Duration: 30}
	if smallVid.KeepScore().Compare(bigVid.KeepScore()) <= 0 {
		t.Error("(b) small dated video should win over big no-date video")
	}

	// (c) Both dated, same tier: earlier timestamp wins (edited copy later).
	orig := &Photo{Path: "a.jpg", Width: 100, Height: 100, Size: 100, Ext: ".jpg",
		Date: "2016:05:01 10:00:00", DateSource: "exif"}
	edited := &Photo{Path: "b.jpg", Width: 4000, Height: 3000, Size: 9 << 20, Ext: ".jpg",
		Date: "2020:01:01 10:00:00", DateSource: "exif"}
	if orig.KeepScore().Compare(edited.KeepScore()) <= 0 {
		t.Error("(c) earlier EXIF date should win")
	}
	// Same for videos, RFC3339 with timezone offsets compared as instants.
	vOrig := &Video{Path: "a.mov", Width: 100, Height: 100, Size: 100, Duration: 10,
		Date: "2016-05-01T10:00:00+08:00", DateSource: "container"}
	vEdited := &Video{Path: "b.mov", Width: 1920, Height: 1080, Size: 9 << 20, Duration: 10,
		Date: "2016-05-01T03:00:00Z", DateSource: "container"} // 11:00+08, later
	if vOrig.KeepScore().Compare(vEdited.KeepScore()) <= 0 {
		t.Error("(c) earlier container date should win across timezones")
	}

	// (d) Neither dated: old resolution/size behaviour.
	big := &Photo{Path: "a.jpg", Width: 3024, Height: 4032, Size: 5 << 20, Ext: ".jpg"}
	small := &Photo{Path: "b.jpg", Width: 1512, Height: 2016, Size: 200 << 10, Ext: ".jpg"}
	if big.KeepScore().Compare(small.KeepScore()) <= 0 {
		t.Error("(d) no dates: higher resolution should win")
	}
	bigV := &Video{Path: "a.mov", Width: 1920, Height: 1080, Size: 78 << 20, Duration: 30}
	smallV := &Video{Path: "b.mov", Width: 1920, Height: 1080, Size: 60 << 20, Duration: 30}
	if bigV.KeepScore().Compare(smallV.KeepScore()) <= 0 {
		t.Error("(d) no dates: bigger video should win")
	}

	// (e) EXIF beats sidecar JSON even when the JSON date is earlier.
	exifPhoto := &Photo{Path: "a.jpg", Width: 100, Height: 100, Size: 100, Ext: ".jpg",
		Date: "2020:01:01 10:00:00", DateSource: "exif"}
	jsonPhoto := &Photo{Path: "b.jpg", Width: 4000, Height: 3000, Size: 9 << 20, Ext: ".jpg",
		Date: "2016:05:01 10:00:00", DateSource: "json"}
	if exifPhoto.KeepScore().Compare(jsonPhoto.KeepScore()) <= 0 {
		t.Error("(e) EXIF should beat JSON date")
	}
	// Container creation_time is EXIF tier: beats JSON too.
	contVid := &Video{Path: "a.mov", Width: 100, Height: 100, Size: 100, Duration: 10,
		Date: "2020-01-01T00:00:00Z", DateSource: "container"}
	jsonVid := &Video{Path: "b.mov", Width: 1920, Height: 1080, Size: 9 << 20, Duration: 10,
		Date: "2016:05:01 10:00:00", DateSource: "json"}
	if contVid.KeepScore().Compare(jsonVid.KeepScore()) <= 0 {
		t.Error("(e) container date should beat JSON date")
	}

	// Unparseable date counts as no date, never crashes.
	garbage := &Photo{Path: "a.jpg", Width: 4000, Height: 3000, Size: 9 << 20, Ext: ".jpg",
		Date: "not-a-date", DateSource: "exif"}
	if smallExif.KeepScore().Compare(garbage.KeepScore()) <= 0 {
		t.Error("unparseable date should count as no date")
	}
}

// v3.1.2: accidental copies "(1)" are deleted first (Jason 2026-12-25
// screenshot: IMAG0176(1).jpg was kept over IMAG0176.jpg).
func TestKeepScoreCopyNameFirst(t *testing.T) {
	orig := &Photo{Path: "IMAG0176.jpg", Width: 1520, Height: 2688, Size: 395 << 10, Ext: ".jpg",
		Date: "2015:12:28 10:00:00", DateSource: "exif", ExifScore: 20}
	copy1 := &Photo{Path: "IMAG0176(1).jpg", Width: 1520, Height: 2688, Size: 395 << 10, Ext: ".jpg",
		Date: "2015:12:28 10:00:00", DateSource: "exif", ExifScore: 20}
	if orig.KeepScore().Compare(copy1.KeepScore()) <= 0 {
		t.Error("IMAG0176.jpg should be kept over IMAG0176(1).jpg")
	}
	// Copy slightly larger (IMAG0119 case: 466KB copy vs 462KB orig):
	// copy name still loses before size is considered.
	bigCopy := &Photo{Path: "IMAG0119(1).jpg", Width: 2688, Height: 1520, Size: 466 << 10, Ext: ".jpg",
		Date: "2015:12:17 10:00:00", DateSource: "exif", ExifScore: 20}
	smallOrig := &Photo{Path: "IMAG0119.jpg", Width: 2688, Height: 1520, Size: 462 << 10, Ext: ".jpg",
		Date: "2015:12:17 10:00:00", DateSource: "exif", ExifScore: 20}
	if smallOrig.KeepScore().Compare(bigCopy.KeepScore()) <= 0 {
		t.Error("original should win over larger (1) copy")
	}
	// But a copy whose EXIF is more complete is kept (Jason's exception).
	richCopy := &Photo{Path: "IMAG0176(1).jpg", Width: 1520, Height: 2688, Size: 395 << 10, Ext: ".jpg",
		Date: "2015:12:28 10:00:00", DateSource: "exif", ExifScore: 35, HasGPS: true}
	poorOrig := &Photo{Path: "IMAG0176.jpg", Width: 1520, Height: 2688, Size: 395 << 10, Ext: ".jpg",
		Date: "2015:12:28 10:00:00", DateSource: "exif", ExifScore: 8}
	if richCopy.KeepScore().Compare(poorOrig.KeepScore()) <= 0 {
		t.Error("copy with more complete EXIF should be kept")
	}
	// Timestamp tier still beats everything: no-date original loses to
	// EXIF copy.
	noDateOrig := &Photo{Path: "IMAG0176.jpg", Width: 1520, Height: 2688, Size: 395 << 10, Ext: ".jpg"}
	if copy1.KeepScore().Compare(noDateOrig.KeepScore()) <= 0 {
		t.Error("EXIF copy should beat no-date original")
	}
}

func TestIsCopyNameForms(t *testing.T) {
	copies := []string{"IMAG0176(1).jpg", "IMG_5877 (1).jpg", "a(2).png", "a（3）.jpg",
		"photo - 複製.jpg", "photo - 複製 (2).jpg", "photo副本.jpg", "photo - Copy.jpg",
		"photo_copy.jpg", "photo copy (2).jpg"}
	for _, n := range copies {
		if !isCopyName(n) {
			t.Errorf("isCopyName(%q) = false, want true", n)
		}
	}
	notCopies := []string{"IMAG0176.jpg", "IMG(2024).jpg", "party(2)final.jpg",
		"(1).jpg", "IMG_5877.jpg", "copycat.jpg"}
	for _, n := range notCopies {
		if isCopyName(n) {
			t.Errorf("isCopyName(%q) = true, want false", n)
		}
	}
}
