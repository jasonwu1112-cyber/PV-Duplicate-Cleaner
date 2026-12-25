package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommonFormatsDetected generates one file per common photo/video
// format with ffmpeg, duplicates each, and verifies the scanner
// detects and groups every format. Formats the local ffmpeg cannot
// encode are skipped (reported), not failed.
func TestCommonFormatsDetected(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available")
	}
	dir := t.TempDir()

	photos := []string{"jpg", "jpeg", "jfif", "png", "gif", "bmp", "webp", "heic", "heif", "tif", "tiff", "avif"}
	videos := []string{"mp4", "mov", "mkv", "avi", "webm", "m4v", "mpg", "mpeg", "wmv", "3gp", "ts", "mts", "m2ts", "flv"}

	gen := func(name string, args ...string) bool {
		cmd := exec.Command(ff, append([]string{"-y", "-v", "error"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("skip %s (encode unsupported): %s", name, strings.TrimSpace(string(out)))
			return false
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(data) == 0 {
			t.Logf("skip %s (no output)", name)
			return false
		}
		// Duplicate with a copy-style name.
		ext := filepath.Ext(name)
		dup := strings.TrimSuffix(name, ext) + " - 複製" + ext
		if err := os.WriteFile(filepath.Join(dir, dup), data, 0o644); err != nil {
			t.Fatal(err)
		}
		return true
	}

	var want []string
	for _, ext := range photos {
		name := "photo_" + ext + "." + ext
		args := []string{"-f", "lavfi", "-i", "testsrc2=s=320x240", "-frames:v", "1"}
		switch ext {
		case "jfif": // JPEG bytes with a .jfif name
			args = append(args, "-f", "image2", "-c:v", "mjpeg")
		case "heic", "heif":
			args = append(args, "-c:v", "libx265", "-tag:v", "hvc1", "-f", "heif")
		}
		args = append(args, filepath.Join(dir, name))
		if gen(name, args...) {
			want = append(want, name)
		}
	}
	for _, ext := range videos {
		name := "video_" + ext + "." + ext
		args := []string{"-f", "lavfi", "-i", "testsrc2=s=320x240:r=10:d=2"}
		switch ext {
		case "mpg", "mpeg":
			args = []string{"-f", "lavfi", "-i", "testsrc2=s=352x288:r=25:d=2", "-c:v", "mpeg2video"}
		case "3gp":
			args = []string{"-f", "lavfi", "-i", "testsrc2=s=352x288:r=10:d=2", "-c:v", "mpeg4"}
		}
		args = append(args, filepath.Join(dir, name))
		if gen(name, args...) {
			want = append(want, name)
		}
	}
	if len(want) == 0 {
		t.Skip("no formats could be generated")
	}

	res, err := ScanFolder(dir, ScanOptions{MinSimilarity: 97, IncludeVideo: true})
	if err != nil {
		t.Fatal(err)
	}
	grouped := map[string]bool{}
	for _, g := range res.Groups {
		grouped[filepath.Base(g.Keep.Path)] = true
		for _, c := range g.Candidates {
			grouped[filepath.Base(c.Path)] = true
		}
	}
	for _, name := range want {
		ext := filepath.Ext(name)
		dup := strings.TrimSuffix(name, ext) + " - 複製" + ext
		if !grouped[name] && !grouped[dup] {
			t.Errorf("format %s not detected/grouped (total=%d groups=%d videoFailed=%d %s)",
				ext, res.Summary.Total, len(res.Groups), res.Summary.VideoFailed, res.Summary.VideoFailedError)
		} else {
			t.Logf("ok %s", ext)
		}
	}
	t.Logf("summary: total=%d groups=%d candidates=%d videoSkipped=%d videoFailed=%d",
		res.Summary.Total, len(res.Groups), res.Summary.Candidates, res.Summary.VideoSkipped, res.Summary.VideoFailed)
}
