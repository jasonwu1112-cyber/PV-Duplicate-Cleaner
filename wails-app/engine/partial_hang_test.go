package engine

// v3.1.3 regression tests: Part 3 must never hang on one bad file and
// Stop must kill in-flight ffmpeg immediately (real-machine report:
// stuck at 1/554 for ~7 minutes, Stop unresponsive).

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeSleepFFmpeg installs a fake ffmpeg that advertises chromaprint
// but sleeps forever on any real work. Returns a restore func.
func fakeSleepFFmpeg(t *testing.T) func() {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake ffmpeg is unix-only")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "ffmpeg")
	body := "#!/bin/sh\nfor a in \"$@\"; do if [ \"$a\" = \"-muxers\" ]; then echo ' E chromaprint Chromaprint'; exit 0; fi; done\nsleep 60\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	ffmpegMu.Lock()
	old := ffmpegResolved
	ffmpegResolved = script
	ffmpegMu.Unlock()
	return func() {
		ffmpegMu.Lock()
		ffmpegResolved = old
		ffmpegMu.Unlock()
	}
}

func hangVideos(n int) []*Video {
	videos := make([]*Video, n)
	for i := range videos {
		videos[i] = &Video{
			Path:     fmt.Sprintf("/nonexistent/v%03d.mp4", i),
			Duration: 60 + float64(i),
		}
	}
	return videos
}

// A sleeping ffmpeg per file: each file times out, is reported, and
// detection finishes for all files instead of hanging on the first.
func TestPartialClipTimeoutSkipsAndReports(t *testing.T) {
	defer fakeSleepFFmpeg(t)()
	oldTimeout := clipFingerprintTimeout
	clipFingerprintTimeout = func(float64) time.Duration { return 300 * time.Millisecond }
	defer func() { clipFingerprintTimeout = oldTimeout }()

	gate := NewEcoController(false).gate(4, 2)
	start := time.Now()
	groups, _, failures := detectPartialClips(hangVideos(8), nil, ScanOptions{}, nil, 4, gate)
	elapsed := time.Since(start)
	if elapsed > 10*time.Second {
		t.Fatalf("detect took %v; timeout path not bounding ffmpeg", elapsed)
	}
	if len(groups) != 0 {
		t.Fatalf("groups = %d, want 0", len(groups))
	}
	if len(failures) != 8 {
		t.Fatalf("failures = %d, want 8 report-only timeouts", len(failures))
	}
}

// Stop during a hung ffmpeg: detection returns within 2 seconds.
func TestPartialClipStopKillsFFmpeg(t *testing.T) {
	defer fakeSleepFFmpeg(t)()
	stop := make(chan struct{})
	gate := NewEcoController(false).gate(4, 2)
	done := make(chan struct{})
	go func() {
		defer close(done)
		detectPartialClips(hangVideos(8), nil, ScanOptions{Stop: stop}, nil, 4, gate)
	}()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	close(stop)
	select {
	case <-done:
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("stop took %v, want < 2s", d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("detect did not return after stop")
	}
}

// The coarse prune must accept a true alignment (even shifted by one
// item) and reject unrelated audio, and stay fast at 554-video scale.
func TestFingerprintCandidatePrune(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	mk := func(n int) []uint32 {
		fp := make([]uint32, n)
		for i := range fp {
			fp[i] = rng.Uint32()
		}
		return fp
	}
	long := mk(800)
	clip := append([]uint32(nil), long[300:500]...)
	// Corrupt ~10% of bits, like a re-encode.
	for i := range clip {
		if i%10 == 0 {
			clip[i] ^= 0x0000FFFF
		}
	}
	if !fingerprintCandidate(long, clip) {
		t.Fatal("true clip rejected by prune")
	}
	if fingerprintCandidate(long, mk(200)) {
		t.Fatal("unrelated audio accepted by prune")
	}

	// Scale sanity: 554 videos, all-pairs prune must be seconds, not
	// the old exact-slide minutes.
	videos := make([][]uint32, 554)
	for i := range videos {
		videos[i] = mk(400 + rng.Intn(600))
	}
	start := time.Now()
	pairs := 0
	for i := range videos {
		for j := range videos {
			if i != j && len(videos[j]) > len(videos[i]) {
				fingerprintCandidate(videos[j], videos[i])
				pairs++
			}
		}
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("all-pairs prune over %d pairs took %v", pairs, d)
	} else {
		t.Logf("all-pairs prune: %d pairs in %v", pairs, d)
	}
}
