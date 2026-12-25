package main

import (
	"os"
	"path/filepath"
	"strings"
)

// WebView2 user data is runtime cache, not portable app data: it lives in
// %LOCALAPPDATA%\PV Duplicate Cleaner\WebView2 so every extracted copy /
// version shares one folder instead of leaving a webview2-data folder
// beside each exe (v2.8.1). Settings, scan cache, ignore list and
// checkpoints stay beside the exe. design.md §10.1.
const legacyWebviewDirName = "webview2-data"

// webviewUserDataPath resolves the WebView2 user data folder. With a
// LOCALAPPDATA it returns the shared per-user location; without one it
// falls back to webview2-data beside the exe. Empty exeDir + no
// LOCALAPPDATA returns "" (Wails then falls back to %APPDATA%).
func webviewUserDataPath(localAppData, exeDir string) string {
	if strings.TrimSpace(localAppData) != "" {
		return filepath.Join(localAppData, "PV Duplicate Cleaner", "WebView2")
	}
	if exeDir == "" {
		return ""
	}
	return filepath.Join(exeDir, legacyWebviewDirName)
}

// cleanupLegacyWebviewData removes the pre-v2.8.1 webview2-data folder
// beside the exe. It only ever deletes that exact folder name, only when
// it is a real directory (not a file or symlink), and never when it is
// the folder currently in use (LOCALAPPDATA fallback). Best effort:
// errors are returned for logging/tests but must not block startup.
func cleanupLegacyWebviewData(exeDir, currentPath string) error {
	if exeDir == "" {
		return nil
	}
	legacy := filepath.Join(exeDir, legacyWebviewDirName)
	if filepath.Base(legacy) != legacyWebviewDirName {
		return nil
	}
	if currentPath != "" {
		absLegacy, err1 := filepath.Abs(legacy)
		absCurrent, err2 := filepath.Abs(currentPath)
		if err1 == nil && err2 == nil && strings.EqualFold(absLegacy, absCurrent) {
			return nil
		}
	}
	info, err := os.Lstat(legacy)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return os.RemoveAll(legacy)
}
