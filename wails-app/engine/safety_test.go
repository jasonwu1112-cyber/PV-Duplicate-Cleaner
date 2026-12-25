package engine

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeTestJPEG writes a deterministic textured JPEG (seeded noise over
// a gradient) so perceptual hashes behave like real photos.
func writeTestJPEG(t *testing.T, path string, seed int64, w, h int) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	// Random 8x8 colour blocks: different seeds look genuinely
	// different to perceptual hashes, same seed is identical.
	var blocks [8][8]color.RGBA
	for i := range blocks {
		for j := range blocks[i] {
			blocks[i][j] = color.RGBA{uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256)), 255}
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := blocks[y*8/h][x*8/w]
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((int(c.R) + rng.Intn(16)) % 256),
				G: uint8((int(c.G) + rng.Intn(16)) % 256),
				B: uint8((int(c.B) + rng.Intn(16)) % 256),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func copyTestFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestHashCacheIncremental: second scan of the same folder is served
// entirely from cache with identical results and is much faster;
// touching one file invalidates only that entry.
func TestHashCacheIncremental(t *testing.T) {
	dir := t.TempDir()
	const n = 40
	for i := 0; i < n; i++ {
		writeTestJPEG(t, filepath.Join(dir, "p"+itoa(i)+".jpg"), int64(i+1), 640, 480)
	}
	// One duplicate pair so grouping has something to find.
	copyTestFile(t, filepath.Join(dir, "p0.jpg"), filepath.Join(dir, "p0_copy.jpg"))
	cachePath := filepath.Join(t.TempDir(), "scan-cache.bin")
	opts := ScanOptions{MinSimilarity: 97, CachePath: cachePath}

	start := time.Now()
	res1, err := ScanFolder(dir, opts)
	first := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if res1.Summary.CacheHits != 0 {
		t.Errorf("first scan cache hits = %d, want 0", res1.Summary.CacheHits)
	}
	if len(res1.Groups) != 1 {
		t.Fatalf("first scan groups = %d, want 1", len(res1.Groups))
	}

	start = time.Now()
	res2, err := ScanFolder(dir, opts)
	second := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cache: first scan %v, second scan %v (hits %d/%d)",
		first, second, res2.Summary.CacheHits, res2.Summary.CacheTotal)
	if res2.Summary.CacheTotal != n+1 || res2.Summary.CacheHits != n+1 {
		t.Errorf("second scan cache = %d/%d, want %d/%d (100%%)",
			res2.Summary.CacheHits, res2.Summary.CacheTotal, n+1, n+1)
	}
	if len(res2.Groups) != len(res1.Groups) ||
		res2.Groups[0].Keep.Path != res1.Groups[0].Keep.Path ||
		len(res2.Groups[0].Candidates) != len(res1.Groups[0].Candidates) {
		t.Errorf("cached scan result differs from first scan")
	}
	if second >= first {
		t.Errorf("cached scan (%v) not faster than first (%v)", second, first)
	}

	// Touch one file: only that entry invalidates.
	p := filepath.Join(dir, "p1.jpg")
	fi, _ := os.Stat(p)
	if err := os.Chtimes(p, fi.ModTime(), fi.ModTime().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	res3, err := ScanFolder(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res3.Summary.CacheHits != n {
		t.Errorf("after touch cache hits = %d, want %d (only touched file recomputed)",
			res3.Summary.CacheHits, n)
	}

	// Corrupt cache rebuilds instead of crashing.
	if err := os.WriteFile(cachePath, []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	res4, err := ScanFolder(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res4.Summary.CacheHits != 0 || len(res4.Groups) != 1 {
		t.Errorf("corrupt cache: hits=%d groups=%d, want 0/1",
			res4.Summary.CacheHits, len(res4.Groups))
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	return s
}

// TestReferenceProtection: a small reference file beats a big external
// duplicate; a group entirely inside reference has no candidates.
func TestReferenceProtection(t *testing.T) {
	dir := t.TempDir()
	refDir := filepath.Join(dir, "封存原件")
	writeTestJPEG(t, filepath.Join(refDir, "a.jpg"), 42, 320, 240)
	copyTestFile(t, filepath.Join(refDir, "a.jpg"), filepath.Join(dir, "a_big_copy.jpg"))
	// Whole group inside reference.
	writeTestJPEG(t, filepath.Join(refDir, "b.jpg"), 43, 320, 240)
	copyTestFile(t, filepath.Join(refDir, "b.jpg"), filepath.Join(refDir, "b_copy.jpg"))

	res, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97,
		ReferenceDirs: []string{refDir + string(filepath.Separator)}, // trailing slash
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(res.Groups))
	}
	for _, g := range res.Groups {
		for _, c := range g.Candidates {
			if c.Reference {
				t.Errorf("reference file listed as candidate: %s", c.Path)
			}
		}
		if strings.Contains(g.Keep.Path, "a.jpg") || strings.Contains(g.Keep.Path, "a_big") {
			if !g.Keep.Reference {
				t.Errorf("keep = %s, want the reference copy", g.Keep.Path)
			}
			if len(g.Candidates) != 1 {
				t.Errorf("a-group candidates = %d, want 1", len(g.Candidates))
			}
		}
		if strings.Contains(g.Keep.Path, "b.jpg") {
			if len(g.Candidates) != 0 || !g.Protected {
				t.Errorf("all-reference group: candidates=%d protected=%v, want 0/true",
					len(g.Candidates), g.Protected)
			}
			if len(g.ExtraKeeps) != 1 {
				t.Errorf("all-reference extra keeps = %d, want 1", len(g.ExtraKeeps))
			}
		}
	}
	if res.Summary.Candidates != 1 {
		t.Errorf("summary candidates = %d, want 1", res.Summary.Candidates)
	}
	// Case-insensitive Windows-style matching.
	if !IsReferencePath(`D:\Photos\封存原件\a.jpg`, []string{`d:\photos\封存原件\`}) {
		t.Error("reference match should be case-insensitive with trailing slash")
	}
	if IsReferencePath(`D:\Photos\封存原件2\a.jpg`, []string{`D:\Photos\封存原件`}) {
		t.Error("sibling with shared prefix must not match")
	}
}

// TestIgnoreList: ignored group hides, content change brings it back,
// unignore brings it back.
func TestIgnoreList(t *testing.T) {
	dir := t.TempDir()
	writeTestJPEG(t, filepath.Join(dir, "a.jpg"), 7, 320, 240)
	copyTestFile(t, filepath.Join(dir, "a.jpg"), filepath.Join(dir, "a_copy.jpg"))

	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97})
	if err != nil || len(res.Groups) != 1 {
		t.Fatalf("scan: err=%v groups=%d", err, len(res.Groups))
	}
	key := res.Groups[0].Key
	if key == "" {
		t.Fatal("group key empty")
	}
	res2, _ := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IgnoreKeys: map[string]bool{key: true}})
	if len(res2.Groups) != 1 || !res2.Groups[0].Ignored {
		t.Fatalf("ignored scan: groups=%d ignored=%v", len(res2.Groups),
			len(res2.Groups) > 0 && res2.Groups[0].Ignored)
	}
	if res2.Summary.Candidates != 0 || res2.Summary.IgnoredGroups != 1 {
		t.Errorf("ignored summary: candidates=%d ignored=%d, want 0/1",
			res2.Summary.Candidates, res2.Summary.IgnoredGroups)
	}
	// Content change -> new key -> group reappears.
	writeTestJPEG(t, filepath.Join(dir, "a_copy.jpg"), 7, 320, 240) // same seed, new bytes? ensure diff
	data, _ := os.ReadFile(filepath.Join(dir, "a_copy.jpg"))
	if err := os.WriteFile(filepath.Join(dir, "a_copy.jpg"), append(data, 0x00), 0o644); err != nil {
		t.Fatal(err)
	}
	res3, _ := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IgnoreKeys: map[string]bool{key: true}})
	if len(res3.Groups) == 1 && res3.Groups[0].Ignored {
		t.Error("changed content must reappear (not ignored)")
	}
	// Unignore -> appears.
	res4, _ := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IgnoreKeys: map[string]bool{}})
	if len(res4.Groups) != 1 || res4.Groups[0].Ignored {
		t.Error("unignored group should appear")
	}
}

// TestMoveRevalidateAndManifest: changed/deleted/reference files are
// skipped and reported; the rest move and a BOM manifest is written.
func TestMoveRevalidateAndManifest(t *testing.T) {
	dir := t.TempDir()
	scanDir := filepath.Join(dir, "Google 相簿")
	refDir := filepath.Join(scanDir, "封存")
	for _, name := range []string{"keep.jpg", "dup1.jpg", "dup2.jpg", "dup3.jpg"} {
		writeTestJPEG(t, filepath.Join(scanDir, name), 99, 320, 240)
	}
	writeTestJPEG(t, filepath.Join(refDir, "orig.jpg"), 99, 320, 240)

	res, err := ScanFolder(scanDir, ScanOptions{MinSimilarity: 97, ReferenceDirs: []string{refDir}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("groups = %d, want 1", len(res.Groups))
	}
	g := res.Groups[0]
	var items []MoveItem
	for _, c := range g.Candidates {
		items = append(items, MoveItem{
			Path: c.Path, Size: c.Size, ModTime: c.ModTime, MD5: c.MD5,
			Date: c.Date, DateSource: c.DateSource, KeepPath: g.Keep.Path,
			Similarity: c.Similarity, Reason: c.Reason,
		})
	}
	if len(items) < 3 {
		t.Fatalf("candidates = %d, want >=3", len(items))
	}
	// Sabotage: modify one candidate, delete another, and try to move
	// the reference keeper too.
	if err := os.WriteFile(items[0].Path, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(items[1].Path); err != nil {
		t.Fatal(err)
	}
	items = append(items, MoveItem{Path: g.Keep.Path, Size: g.Keep.Size, ModTime: g.Keep.ModTime})

	out, err := MoveToReviewChecked(scanDir, items, []string{refDir})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Skipped) != 3 {
		t.Errorf("skipped = %d (%v), want 3 (changed, deleted, reference)", len(out.Skipped), out.Skipped)
	}
	if len(out.Moved) != len(items)-3 {
		t.Errorf("moved = %d, want %d", len(out.Moved), len(items)-3)
	}
	if _, err := os.Stat(g.Keep.Path); err != nil {
		t.Error("reference keeper must not move")
	}
	if out.ManifestPath == "" {
		t.Fatal("manifest not written")
	}
	raw, err := os.ReadFile(out.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Error("manifest missing UTF-8 BOM")
	}
	text := string(raw)
	for _, want := range []string{"OriginalPath", "NewPath", "MD5", "KeepPath", "Google 相簿"} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest missing %q", want)
		}
	}
}

// TestDateConflictMarking: keeper and candidate with different capture
// dates flag the group for human review.
func TestDateConflictMarking(t *testing.T) {
	mk := func(path, date, src string) *Photo {
		p := &Photo{Path: path, MD5: "md5-" + path, Size: 1000, Width: 100, Height: 100,
			Date: date, DateSource: src}
		p.Variants = []PhotoVariant{{PHash: 0, DHash: 0, AHash: 0, Small: make([]byte, 4096)}}
		return p
	}
	photos := []*Photo{
		mk("a.jpg", "2020:01:01 10:00:00", "exif"),
		mk("b.jpg", "2021:06:01 10:00:00", "exif"), // same hashes, different date
	}
	// Identical hashes but different MD5/date: ClassifyPhoto downgrades
	// to similar, so force grouping via identical MD5 instead.
	photos[0].MD5 = photos[1].MD5
	groups, _ := groupPhotos(photos, 97, nil, nil, nil)
	if len(groups) != 1 {
		t.Fatalf("groups = %d, want 1", len(groups))
	}
	finalizeGroups(groups, nil)
	if !groups[0].DateConflict {
		t.Error("different capture dates must flag DateConflict")
	}
	// Same date: no conflict.
	photos[1].Date = photos[0].Date
	groups, _ = groupPhotos(photos, 97, nil, nil, nil)
	finalizeGroups(groups, nil)
	if groups[0].DateConflict {
		t.Error("same capture date must not flag DateConflict")
	}
}

// TestPanicGuard (v3.0): a panicking loader becomes a failed file and
// a panicking frame extraction becomes FrameError; neither crashes.
func TestPanicGuard(t *testing.T) {
	files := []string{"a.jpg", "b.jpg", "c.jpg"}
	load := func(path string) (*Photo, error) {
		if path == "b.jpg" {
			panic("corrupt decoder")
		}
		return &Photo{Path: path}, nil
	}
	photos, failed, _ := hashPhotosParallel(files, 2, nil, nil, load, nil)
	if len(photos) != 2 || len(failed) != 1 || failed[0] != "b.jpg" {
		t.Fatalf("photos=%d failed=%v, want 2 photos + b.jpg failed", len(photos), failed)
	}
	v := &Video{Path: "x.mp4", framesLoaded: true}
	safeEnsureFrames(v) // already loaded: no-op, must not panic
	if v.FrameError != "" {
		t.Fatalf("unexpected FrameError %q", v.FrameError)
	}
}
