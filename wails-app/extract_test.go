package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	zipPath := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func TestExtractFFmpeg(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"ffmpeg-9.1-essentials_build/bin/ffmpeg.exe":  "FAKE-FFMPEG",
		"ffmpeg-9.1-essentials_build/bin/ffprobe.exe": "FAKE-FFPROBE",
		"ffmpeg-9.1-essentials_build/bin/ffplay.exe":  "FAKE-FFPLAY",
		"ffmpeg-9.1-essentials_build/README.txt":      "readme",
	})
	binDir := t.TempDir()
	if err := extractFFmpeg(zipPath, binDir); err != nil {
		t.Fatalf("extractFFmpeg: %v", err)
	}
	for name, want := range map[string]string{"ffmpeg.exe": "FAKE-FFMPEG", "ffprobe.exe": "FAKE-FFPROBE"} {
		got, err := os.ReadFile(filepath.Join(binDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(binDir, "ffplay.exe")); !os.IsNotExist(err) {
		t.Errorf("ffplay.exe should not be extracted")
	}
}

func TestExtractFFmpegMissingProbe(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"ffmpeg-9.1-essentials_build/bin/ffmpeg.exe": "FAKE-FFMPEG",
	})
	binDir := t.TempDir()
	if err := extractFFmpeg(zipPath, binDir); err == nil {
		t.Fatal("expected error when ffprobe.exe is missing")
	}
	if _, err := os.Stat(filepath.Join(binDir, "ffmpeg.exe")); !os.IsNotExist(err) {
		t.Errorf("partial ffmpeg.exe should be removed on failure")
	}
}
