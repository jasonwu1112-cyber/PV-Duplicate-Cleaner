package main

import (
	"embed"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend
var assets embed.FS

func main() {
	// --license prints the embedded MIT license and exits (no GUI).
	for _, arg := range os.Args[1:] {
		if arg == "--license" {
			println(licenseText)
			return
		}
	}

	// Create an instance of the app structure
	app := NewApp()

	// WebView2 user data is runtime cache: it lives in the shared
	// %LOCALAPPDATA%\PV Duplicate Cleaner\WebView2 (all versions/copies
	// share one folder), falling back to webview2-data beside the exe
	// when LOCALAPPDATA is unavailable. Portable data (settings, scan
	// cache, ignore list, checkpoints) stays beside the exe. The old
	// beside-exe webview2-data folder is cleaned up best-effort; a
	// failure never blocks startup (design.md §10.1, v2.8.1).
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	webviewData := webviewUserDataPath(os.Getenv("LOCALAPPDATA"), exeDir)
	if webviewData != "" {
		if err := os.MkdirAll(webviewData, 0o755); err != nil && exeDir != "" {
			webviewData = filepath.Join(exeDir, legacyWebviewDirName)
		}
	}
	_ = cleanupLegacyWebviewData(exeDir, webviewData)

	// Create application with options
	err := wails.Run(&options.App{
		Title:     "PV Duplicate Cleaner v3.2 — By Jason Wu",
		Width:     1280,
		Height:    820,
		MinWidth:  1100,
		MinHeight: 700,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 0x0F, G: 0x11, B: 0x15, A: 1},
		OnStartup:        app.startup,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewUserDataPath: webviewData,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
