package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWebviewUserDataPath(t *testing.T) {
	local := filepath.Join("C:", "Users", "Jason", "AppData", "Local")
	exeDir := filepath.Join("D:", "Tools", "PV")

	got := webviewUserDataPath(local, exeDir)
	want := filepath.Join(local, "PV Duplicate Cleaner", "WebView2")
	if got != want {
		t.Errorf("with LOCALAPPDATA: got %q want %q", got, want)
	}

	got = webviewUserDataPath("", exeDir)
	want = filepath.Join(exeDir, "webview2-data")
	if got != want {
		t.Errorf("fallback: got %q want %q", got, want)
	}

	if got := webviewUserDataPath("  ", exeDir); got != want {
		t.Errorf("blank LOCALAPPDATA should fall back: got %q want %q", got, want)
	}

	if got := webviewUserDataPath("", ""); got != "" {
		t.Errorf("no LOCALAPPDATA and no exeDir: got %q want empty", got)
	}
}

func TestCleanupLegacyWebviewData(t *testing.T) {
	exeDir := t.TempDir()
	legacy := filepath.Join(exeDir, "webview2-data")
	if err := os.MkdirAll(filepath.Join(legacy, "EBWebView", "Default"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "EBWebView", "Default", "Cache"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Neighbours that must survive: similar names and portable app data.
	keep := []string{"webview2-data-old", "webview2", "scan-checkpoint", "bin"}
	for _, name := range keep {
		if err := os.MkdirAll(filepath.Join(exeDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(exeDir, "settings.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	current := filepath.Join(t.TempDir(), "PV Duplicate Cleaner", "WebView2")
	if err := cleanupLegacyWebviewData(exeDir, current); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy webview2-data still exists (stat err=%v)", err)
	}
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(exeDir, name)); err != nil {
			t.Errorf("neighbour %q was removed: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(exeDir, "settings.json")); err != nil {
		t.Errorf("settings.json was removed: %v", err)
	}

	// Second run with nothing to clean is a no-op.
	if err := cleanupLegacyWebviewData(exeDir, current); err != nil {
		t.Errorf("cleanup with no legacy folder: %v", err)
	}
}

func TestCleanupLegacyWebviewDataKeepsCurrentAndFiles(t *testing.T) {
	exeDir := t.TempDir()
	legacy := filepath.Join(exeDir, "webview2-data")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	// Fallback mode: the legacy folder IS the current data path.
	if err := cleanupLegacyWebviewData(exeDir, legacy); err != nil {
		t.Fatalf("cleanup current: %v", err)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Errorf("current webview2-data was removed: %v", err)
	}

	// A regular file with that name is not ours to delete.
	exeDir2 := t.TempDir()
	file := filepath.Join(exeDir2, "webview2-data")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cleanupLegacyWebviewData(exeDir2, filepath.Join(t.TempDir(), "WebView2")); err != nil {
		t.Fatalf("cleanup file: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("webview2-data file was removed: %v", err)
	}
}
