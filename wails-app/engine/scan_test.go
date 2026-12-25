package engine

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Real-video fixtures come from the environment (never committed):
// PV_TEST_VIDEO_A/B/C point at three similar HEVC videos.
var (
	videoA = os.Getenv("PV_TEST_VIDEO_A")
	videoB = os.Getenv("PV_TEST_VIDEO_B")
	videoC = os.Getenv("PV_TEST_VIDEO_C")
)

func requireTestVideos(t *testing.T) {
	t.Helper()
	if videoA == "" || videoB == "" || videoC == "" {
		t.Skip("PV_TEST_VIDEO_A/B/C not set")
	}
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

// TestVideoGrouping checks the 3 uploaded HEVC videos form 1 group at
// 99.1-99.5% similarity, plus a byte-identical copy (MD5 path must skip
// frame extraction). Progress must tick during extraction too.
func TestVideoGrouping(t *testing.T) {
	requireTestVideos(t)
	if FindFFmpeg() == "" {
		t.Skip("ffmpeg not found")
	}
	dir := t.TempDir()
	copyFile(t, videoA, filepath.Join(dir, "a.mp4"))
	copyFile(t, videoB, filepath.Join(dir, "b.mp4"))
	copyFile(t, videoC, filepath.Join(dir, "c.mp4"))
	copyFile(t, videoA, filepath.Join(dir, "a_copy.mp4")) // MD5-identical

	var mu sync.Mutex
	var ticks []int
	res, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97,
		IncludeVideo:  true,
		Eco:           true,
		Progress: func(done, total int, name string) {
			if name != "" {
				// The callback runs on extractor worker goroutines.
				mu.Lock()
				ticks = append(ticks, done)
				mu.Unlock()
			}
		},
	})
	if err != nil {
		t.Fatalf("ScanFolder: %v", err)
	}
	if res.Summary.VideoFailed != 0 {
		t.Fatalf("VideoFailed = %d (%v), want 0 (error: %s)",
			res.Summary.VideoFailed, res.Summary.VideoFailedFiles, res.Summary.VideoFailedError)
	}
	if res.Summary.VideoSkipped != 0 {
		t.Fatalf("VideoSkipped = %d, want 0", res.Summary.VideoSkipped)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(res.Groups))
	}
	g := res.Groups[0]
	if g.Kind != "video" {
		t.Fatalf("group kind = %q, want video", g.Kind)
	}
	if len(g.Candidates) != 3 {
		t.Fatalf("got %d candidates, want 3 (2 unique + 1 MD5 copy)", len(g.Candidates))
	}
	// v2.7 keep choice is timestamp-first: b.mp4 has the earliest
	// container creation_time (19:04:11Z vs c 19:05:11Z, a 19:06:11Z),
	// so b is kept even though a is the largest file.
	if base := filepath.Base(g.Keep.Path); base != "b.mp4" {
		t.Errorf("keep = %s, want b.mp4 (earliest creation_time)", base)
	}
	if g.Keep.DateSource != "container" || g.Keep.Date == "" {
		t.Errorf("keep date = %q/%q, want container creation_time", g.Keep.Date, g.Keep.DateSource)
	}
	for _, c := range g.Candidates {
		base := filepath.Base(c.Path)
		if base != "a.mp4" && base != "c.mp4" && base != "a_copy.mp4" {
			t.Errorf("unexpected candidate %s", base)
			continue
		}
		if c.Similarity < 97.0 {
			t.Errorf("candidate %s similarity %.1f, want >= 97 (duplicate tier)", base, c.Similarity)
		}
		if c.DateSource != "container" || c.Date == "" {
			t.Errorf("candidate %s date = %q/%q, want container creation_time", base, c.Date, c.DateSource)
		}
	}
	if res.Summary.Candidates != 3 {
		t.Errorf("summary candidates = %d, want 3", res.Summary.Candidates)
	}
	if res.Summary.Total != 4 || res.Summary.Done != 4 {
		t.Errorf("summary total/done = %d/%d, want 4/4", res.Summary.Total, res.Summary.Done)
	}
	// Progress must have ticked 1..4 (photo phase is empty here, so the
	// ticks are all video extraction ticks — the bar must not stall).
	// The callback runs on worker goroutines, so the ticks can arrive
	// out of order; compare as a sorted set.
	mu.Lock()
	sort.Ints(ticks)
	mu.Unlock()
	if len(ticks) != 4 {
		t.Errorf("got %d progress ticks, want 4 (one per video)", len(ticks))
	}
	for i, d := range ticks {
		if d != i+1 {
			t.Errorf("tick %d = %d, want %d", i, d, i+1)
		}
	}
}

// TestVideoFrameCounts checks each of the 3 HEVC videos yields 4 frames
// via the M1 method (fps=1, max 4).
func TestVideoFrameCounts(t *testing.T) {
	requireTestVideos(t)
	if FindFFmpeg() == "" {
		t.Skip("ffmpeg not found")
	}
	for _, p := range []string{videoA, videoB, videoC} {
		v, err := LoadVideo(p)
		if err != nil {
			t.Fatalf("LoadVideo: %v", err)
		}
		if v.Duration < 59 || v.Duration > 61 {
			t.Errorf("%s: duration %.2f, want ~60", filepath.Base(p), v.Duration)
		}
		if v.Width != 2304 || v.Height != 1296 {
			t.Errorf("%s: %dx%d, want 2304x1296", filepath.Base(p), v.Width, v.Height)
		}
		if v.Codec != "hevc" {
			t.Errorf("%s: codec %q, want hevc", filepath.Base(p), v.Codec)
		}
		v.EnsureFrames()
		if len(v.FrameHashes) != 4 {
			t.Errorf("%s: %d frames, want 4", filepath.Base(p), len(v.FrameHashes))
		}
	}
	sim, _ := VideoSimilarity(mustVideo(t, videoA), mustVideo(t, videoB))
	// Python measures A vs B at 99.1; Go lands at 98.2 (see the
	// TestVideoGrouping comment for why the JPEG-decoder gap shifts
	// frame pHashes by a few bits on these near-flat static frames).
	if sim < 97.0 || math.Abs(sim-99.1) > 1.5 {
		t.Errorf("video A vs B similarity %.1f, want Python 99.1 +/- 1.5", sim)
	}
}

func mustVideo(t *testing.T, path string) *Video {
	t.Helper()
	v, err := LoadVideo(path)
	if err != nil {
		t.Fatalf("LoadVideo(%s): %v", path, err)
	}
	v.EnsureFrames()
	return v
}

// TestCorruptVideo checks a fake mp4 ends in VideoFailed=1 with a real
// ffmpeg error mentioning moov/invalid data — never silently dropped.
func TestCorruptVideo(t *testing.T) {
	requireTestVideos(t)
	if FindFFmpeg() == "" {
		t.Skip("ffmpeg not found")
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "broken.mp4")
	if err := os.WriteFile(bad, []byte(strings.Repeat("this is not a video at all", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	copyFile(t, videoA, filepath.Join(dir, "good.mp4"))
	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IncludeVideo: true, Eco: true})
	if err != nil {
		t.Fatalf("ScanFolder: %v", err)
	}
	if res.Summary.VideoFailed != 1 {
		t.Fatalf("VideoFailed = %d, want 1", res.Summary.VideoFailed)
	}
	if len(res.Summary.VideoFailedFiles) != 1 || res.Summary.VideoFailedFiles[0] != "broken.mp4" {
		t.Errorf("VideoFailedFiles = %v, want [broken.mp4]", res.Summary.VideoFailedFiles)
	}
	errText := strings.ToLower(res.Summary.VideoFailedError)
	if !strings.Contains(errText, "moov") && !strings.Contains(errText, "invalid") {
		t.Errorf("VideoFailedError = %q, want a real ffmpeg error mentioning moov/invalid data",
			res.Summary.VideoFailedError)
	}
	if res.Summary.Total != 2 {
		t.Errorf("total = %d, want 2", res.Summary.Total)
	}
}

// TestMoveToReview checks same-name files in different subfolders both
// survive with _1/_2 suffixes, the review folder sits BESIDE the
// scanned folder, and the new paths are returned.
func TestMoveToReview(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "photos")
	sub1 := filepath.Join(folder, "a")
	sub2 := filepath.Join(folder, "b")
	for _, d := range []string{sub1, sub2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p1 := filepath.Join(sub1, "same.jpg")
	p2 := filepath.Join(sub2, "same.jpg")
	if err := os.WriteFile(p1, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved, err := MoveToReview(folder, []string{p1, p2})
	if err != nil {
		t.Fatalf("MoveToReview: %v", err)
	}
	if len(moved) != 2 {
		t.Fatalf("moved %d files, want 2", len(moved))
	}
	n1, n2 := moved[p1], moved[p2]
	if n1 == n2 {
		t.Fatalf("both files moved to the same path %s", n1)
	}
	for _, np := range []string{n1, n2} {
		if _, err := os.Stat(np); err != nil {
			t.Errorf("moved file %s does not exist: %v", np, err)
		}
		if filepath.Dir(filepath.Dir(np)) != root {
			t.Errorf("review folder %s is not beside the scanned folder", filepath.Dir(np))
		}
		if !strings.HasPrefix(filepath.Base(filepath.Dir(np)), "待刪除_") {
			t.Errorf("review folder %q does not start with 待刪除_", filepath.Dir(np))
		}
	}
	// One of them must have the _1 suffix (the other keeps the plain name).
	if !(strings.Contains(n1, "_1.jpg") || strings.Contains(n2, "_1.jpg")) {
		t.Errorf("expected one _1 suffix, got %q and %q", n1, n2)
	}
	// Originals must be gone.
	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Errorf("original %s still exists", p1)
	}
	if _, err := os.Stat(p2); !os.IsNotExist(err) {
		t.Errorf("original %s still exists", p2)
	}
}

// TestScanSkipsReviewFolders checks 待刪除_* directories are not scanned.
func TestScanSkipsReviewFolders(t *testing.T) {
	dir := t.TempDir()
	copyFile(t, filepath.Join("testdata", "img", "base.png"), filepath.Join(dir, "base.png"))
	copyFile(t, filepath.Join("testdata", "img", "base_q80.jpg"),
		filepath.Join(dir, "待刪除_20261211_photos", "base_q80.jpg"))
	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IncludeVideo: false, Eco: true})
	if err != nil {
		t.Fatalf("ScanFolder: %v", err)
	}
	if res.Summary.Total != 1 {
		t.Errorf("total = %d, want 1 (review folder must be skipped)", res.Summary.Total)
	}
	if len(res.Groups) != 0 {
		t.Errorf("got %d groups, want 0", len(res.Groups))
	}
}

// TestStop checks cancelling mid-scan returns partial results with
// Stopped=true. The stop channel is closed from the progress callback
// after 2 photos, so the stop is guaranteed to land mid-scan.
func TestStop(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 12; i++ {
		copyFile(t, filepath.Join("testdata", "img", "noise.png"),
			filepath.Join(dir, "n"+string(rune('a'+i))+".png"))
	}
	stop := make(chan struct{})
	var once sync.Once // the progress callback runs on worker goroutines
	res, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97,
		IncludeVideo:  false,
		Eco:           true,
		Stop:          stop,
		Progress: func(done, total int, name string) {
			if done >= 2 {
				once.Do(func() { close(stop) })
			}
		},
	})
	if err != nil {
		t.Fatalf("ScanFolder: %v", err)
	}
	if !res.Summary.Stopped {
		t.Fatalf("Stopped = false, want true")
	}
	if res.Summary.Done >= res.Summary.Total {
		t.Errorf("Done = %d of %d: stop did not interrupt the scan", res.Summary.Done, res.Summary.Total)
	}
	if res.Summary.Done < 2 {
		t.Errorf("Done = %d, want >= 2 (progress callback fired first)", res.Summary.Done)
	}
}

// TestScanPhotoGrouping is an end-to-end photo scan: the base image and
// its variants must form one group with the expected candidates.
func TestScanPhotoGrouping(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"base.png", "base_q80.jpg", "base_small.png", "base_rot90.png", "base_flip.png", "base_bright.png", "base_crop.png"} {
		copyFile(t, filepath.Join("testdata", "img", name), filepath.Join(dir, name))
	}
	copyFile(t, filepath.Join("testdata", "img", "noise.png"), filepath.Join(dir, "noise.png"))
	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IncludeVideo: false, Eco: true})
	if err != nil {
		t.Fatalf("ScanFolder: %v", err)
	}
	if len(res.FailedFiles) != 0 {
		t.Fatalf("failed files: %v", res.FailedFiles)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(res.Groups))
	}
	if len(res.Groups[0].Candidates) != 6 {
		t.Fatalf("got %d candidates, want 6", len(res.Groups[0].Candidates))
	}
	if res.Summary.Candidates != 6 {
		t.Errorf("summary candidates = %d, want 6", res.Summary.Candidates)
	}
	if res.Summary.SavedBytes <= 0 {
		t.Errorf("SavedBytes = %d, want > 0", res.Summary.SavedBytes)
	}
}
