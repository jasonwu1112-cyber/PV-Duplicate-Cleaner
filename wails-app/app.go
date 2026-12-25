// PV Duplicate Cleaner v3.2 — Wails backend (Go).
// Adapter between the frontend (frontend/main.js) and the pure-Go engine
// (package engine). No temp files are written anywhere: thumbnails are
// decoded/resized in memory and video frames come from ffmpeg image2pipe
// on stdout. Settings live beside the exe (settings.json).
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"photocleaner/engine"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---------------------------------------------------------------------------
// Settings (persisted beside the exe)
// ---------------------------------------------------------------------------

// Settings mirrors the frontend settings object (lower-camel JSON keys).
type Settings struct {
	Folder       string  `json:"folder"`
	MinSim       float64 `json:"minSim"`
	IncludeVideo bool    `json:"includeVideo"` // legacy, migrated to ScanMode
	ScanMode     string  `json:"scanMode"`     // "all" | "photo" | "video"
	Eco          bool    `json:"eco"`
	// AfterAction: what happens when a batch finishes — "awake"
	// (default: prevent sleep while working, then release back to the
	// idle power plan), "sleep" (prevent sleep while working, then
	// suspend after a cancellable countdown), or "none" (no power
	// management at all).
	AfterAction string `json:"afterAction"`
	Theme       string `json:"theme"`
	Lang        string `json:"lang"`
	// CacheDisabled turns off the hash cache (v2.8). Inverted so old
	// settings files without the field default to cache ON.
	CacheDisabled bool `json:"cacheDisabled"`
	// ReferenceDirs are protected folders: files inside are always
	// keepers and are never moved (v2.8).
	ReferenceDirs []string `json:"referenceDirs"`
	// PartialClipDisabled turns off partial-clip detection (v3.1).
	// Inverted so old settings default to ON.
	PartialClipDisabled bool `json:"partialClipDisabled"`
}

func defaultSettings() Settings {
	return Settings{Folder: "", MinSim: 97, IncludeVideo: true, ScanMode: "all", Eco: false, AfterAction: "awake", Theme: "dark", Lang: "zh"}
}

// ---------------------------------------------------------------------------
// App
// ---------------------------------------------------------------------------

// App is the Wails-bound backend.
type App struct {
	ctx         context.Context
	mu          sync.Mutex
	settings    Settings
	scanning    bool
	stopCh      chan struct{}
	ecoCtl      *engine.EcoController // live eco toggle for the running scan (v3.1.2)
	lastFolder  string
	lastGroups  []engine.Group
	lastSummary engine.Summary
	lastBroken  []engine.BrokenFile
	hasScan     bool
	// lastMove maps original path -> review-folder path for the most
	// recent move batch, so it can be undone. lastReviewFolder is that
	// batch's 待刪除 folder.
	lastMove         map[string]string
	lastReviewFolder string
	// sleepGen identifies the current sleep countdown; bumping it
	// cancels any countdown still running.
	sleepGen int
	// Thumbnail cache (v3.2): filter/sort re-renders re-request every
	// thumbnail; without this each one re-decodes the full photo.
	// Keyed by path+size+mtime so a replaced file misses. Bounded:
	// cleared wholesale at the cap (simple, no LRU bookkeeping).
	thumbMu    sync.Mutex
	thumbCache map[string]string
}

// NewApp creates a new App application struct.
func NewApp() *App {
	return &App{settings: defaultSettings()}
}

// startup is called when the app starts. The context is saved so we can
// call the runtime methods.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if s, ok := loadSettings(); ok {
		a.mu.Lock()
		a.settings = s
		a.mu.Unlock()
	}
}

// exeDir returns the directory containing the running exe.
func exeDir() string {
	p, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(p)
}

func settingsPath() string {
	return filepath.Join(exeDir(), "settings.json")
}

func loadSettings() (Settings, bool) {
	b, err := os.ReadFile(settingsPath())
	if err != nil {
		return Settings{}, false
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, false
	}
	if s.MinSim <= 0 || s.MinSim > 100 {
		s.MinSim = 97
	}
	if s.Theme != "light" && s.Theme != "dark" {
		s.Theme = "dark"
	}
	if s.Lang != "en" && s.Lang != "zh" {
		s.Lang = "zh"
	}
	if s.AfterAction != "awake" && s.AfterAction != "sleep" && s.AfterAction != "none" {
		s.AfterAction = "awake"
	}
	return s, true
}

func saveSettingsFile(s Settings) {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	// Tolerate write failure (e.g. exe in a protected location).
	_ = os.WriteFile(settingsPath(), b, 0o644)
}

// ignorePath is the ignore-list file beside the exe (v2.8): group
// keys the user reviewed and dismissed.
func ignorePath() string { return filepath.Join(exeDir(), "ignore-groups.json") }

func loadIgnoreKeys() map[string]bool {
	keys := map[string]bool{}
	b, err := os.ReadFile(ignorePath())
	if err != nil {
		return keys
	}
	var list []string
	if json.Unmarshal(b, &list) == nil {
		for _, k := range list {
			keys[k] = true
		}
	}
	return keys
}

func saveIgnoreKeys(keys map[string]bool) error {
	list := make([]string, 0, len(keys))
	for k := range keys {
		list = append(list, k)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ignorePath(), b, 0o644)
}

// IgnoreGroup dismisses a reviewed group; it stays hidden on future
// scans until its content changes (v2.8).
func (a *App) IgnoreGroup(key string) error {
	keys := loadIgnoreKeys()
	keys[key] = true
	if err := saveIgnoreKeys(keys); err != nil {
		return err
	}
	a.mu.Lock()
	for i := range a.lastGroups {
		if a.lastGroups[i].Key == key {
			a.lastGroups[i].Ignored = true
		}
	}
	a.mu.Unlock()
	return nil
}

// UnignoreGroup brings a dismissed group back.
func (a *App) UnignoreGroup(key string) error {
	keys := loadIgnoreKeys()
	delete(keys, key)
	if err := saveIgnoreKeys(keys); err != nil {
		return err
	}
	a.mu.Lock()
	for i := range a.lastGroups {
		if a.lastGroups[i].Key == key {
			a.lastGroups[i].Ignored = false
		}
	}
	a.mu.Unlock()
	return nil
}

// ClearCache deletes the hash cache file beside the exe (v2.8).
func (a *App) ClearCache() error {
	return engine.ClearCacheFile(filepath.Join(exeDir(), "scan-cache.bin"))
}

// GetSettings returns the current settings for the frontend.
func (a *App) GetSettings() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// SaveSettings persists the frontend settings beside the exe.
func (a *App) SaveSettings(s Settings) {
	if s.MinSim <= 0 || s.MinSim > 100 {
		s.MinSim = 97
	}
	if s.Theme != "light" && s.Theme != "dark" {
		s.Theme = "dark"
	}
	if s.Lang != "en" && s.Lang != "zh" {
		s.Lang = "zh"
	}
	if s.AfterAction != "awake" && s.AfterAction != "sleep" && s.AfterAction != "none" {
		s.AfterAction = "awake"
	}
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	saveSettingsFile(s)
}

// ---------------------------------------------------------------------------
// ffmpeg
// ---------------------------------------------------------------------------

// FFmpegInfo is what CheckFFmpeg returns to the frontend.
type FFmpegInfo struct {
	Available   bool   `json:"available"`
	FFmpegPath  string `json:"ffmpegPath"`
	FFprobePath string `json:"ffprobePath"`
	Message     string `json:"message"`
}

// CheckFFmpeg reports the resolved ffmpeg/ffprobe status.
func (a *App) CheckFFmpeg() FFmpegInfo {
	st := engine.FFmpegStatusCheck()
	info := FFmpegInfo{
		Available:   engine.FFmpegAvailable(),
		FFmpegPath:  st.FFmpegPath,
		FFprobePath: st.FFprobePath,
	}
	if info.Available {
		info.Message = st.Version
		if info.Message == "" {
			info.Message = "ffmpeg：已安裝"
		}
	} else if st.FFmpegPath == "" {
		info.Message = "ffmpeg：未安裝，影片無法分析"
	} else {
		info.Message = "ffprobe：未安裝，影片無法分析"
	}
	return info
}

// SelfTestResult is what FFmpegSelfTest returns to the frontend.
type SelfTestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// FFmpegSelfTest runs the engine self-test (generate + decode a test video).
func (a *App) FFmpegSelfTest() SelfTestResult {
	ok, msg := engine.FFmpegSelfTest()
	return SelfTestResult{OK: ok, Message: msg}
}

// ffmpegDownloadURLs are the in-app install sources, tried in order.
// The install downloads the zip and extracts ffmpeg.exe + ffprobe.exe
// into bin/ beside the exe — fully automatic, no PowerShell, no
// execution policy, no admin rights (v2.0.2: the user's machine blocks
// .ps1 scripts and manual steps kept failing). Two independent sources
// plus retries because a single source can transiently fail: gyan.dev
// returned HTTP 503 on the user's machine in v2.0.2 while working fine
// elsewhere. Both zips share the */bin/ffmpeg.exe layout, so the same
// extraction works for either.
var ffmpegDownloadURLs = []string{
	"https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip",
	"https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip",
}

var ffmpegInstalling atomic.Bool

// InstallFFmpeg downloads and installs ffmpeg in the background and
// returns immediately. Progress is reported via "ffmpeg:install" events
// ({stage: downloading|extracting|done|error, pct, message}). Only if
// every download source fails is a visible PowerShell running winget
// opened as a last-resort fallback.
func (a *App) InstallFFmpeg() error {
	if !ffmpegInstalling.CompareAndSwap(false, true) {
		return nil // an install is already running
	}
	go func() {
		defer ffmpegInstalling.Store(false)
		if err := a.downloadFFmpeg(); err != nil {
			a.emitInstall("error", 0, err.Error())
			_ = launchVisiblePowerShell("-NoProfile", "-ExecutionPolicy", "Bypass", "-NoExit", "-Command",
				"winget install --id Gyan.FFmpeg -e --accept-source-agreements --accept-package-agreements")
			return
		}
		a.emitInstall("done", 100, "")
	}()
	return nil
}

func (a *App) emitInstall(stage string, pct int, message string) {
	a.emitInstallSpeed(stage, pct, message, 0)
}

func (a *App) emitInstallSpeed(stage string, pct int, message string, speedMBs float64) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "ffmpeg:install", map[string]any{
		"stage": stage, "pct": pct, "message": message, "speed": speedMBs,
	})
}

// downloadFFmpeg tries each source in turn: download the zip into bin/
// beside the exe (never %TEMP%), extract the two binaries, delete the
// zip, verify with the engine self-test. Download failures retry the
// same source (transient 503s); extract/verify failures move straight
// to the next source. Any failure removes partial files (fail-closed).
func (a *App) downloadFFmpeg() error {
	binDir := filepath.Join(exeDir(), "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return fmt.Errorf("無法建立 bin 資料夾：%v", err)
	}
	zipPath := filepath.Join(binDir, ".ffmpeg-download.zip")

	var errs []string
	for _, url := range ffmpegDownloadURLs {
		if err := a.downloadZip(url, zipPath); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		a.emitInstall("extracting", 100, "")
		err := extractFFmpeg(zipPath, binDir)
		os.Remove(zipPath)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		engine.ResetFFmpegCache()
		if engine.FindFFmpeg() == "" {
			errs = append(errs, "解壓完成，但仍找不到 ffmpeg")
			continue
		}
		if ok, msg := engine.FFmpegSelfTest(); !ok {
			errs = append(errs, "ffmpeg 自我檢測失敗："+msg)
			continue
		}
		return nil
	}
	return fmt.Errorf("自動下載失敗（已試 %d 個來源）：%s", len(ffmpegDownloadURLs), strings.Join(errs, "；"))
}

// downloadZip downloads url to zipPath with up to 3 attempts, backing
// off between them; progress resets to 0 on each retry.
func (a *App) downloadZip(url, zipPath string) error {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			time.Sleep(time.Duration(attempt*3) * time.Second)
			a.emitInstall("downloading", 0, "")
		}
		if lastErr = a.downloadZipOnce(url, zipPath); lastErr == nil {
			return nil
		}
	}
	return lastErr
}

func (a *App) downloadZipOnce(url, zipPath string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("下載失敗：%v", err)
	}
	// Browser-like UA: some CDNs throttle or reject Go's default UA.
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("下載失敗（網路）：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下載失敗：HTTP %d", resp.StatusCode)
	}

	f, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("無法寫入下載檔：%v", err)
	}
	total := resp.ContentLength
	var done int64
	lastPct := -1
	start := time.Now()
	lastEmit := time.Time{}
	buf := make([]byte, 256*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(zipPath)
				return fmt.Errorf("寫入下載檔失敗：%v", werr)
			}
			done += int64(n)
			if total > 0 {
				pct := int(done * 100 / total)
				// Emit on percent change, and at least once a second
				// so the speed readout stays live on slow links.
				if pct != lastPct || time.Since(lastEmit) >= time.Second {
					lastPct = pct
					lastEmit = time.Now()
					speed := float64(done) / time.Since(start).Seconds() / (1024 * 1024)
					a.emitInstallSpeed("downloading", pct, "", speed)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(zipPath)
			return fmt.Errorf("下載中斷：%v", rerr)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(zipPath)
		return fmt.Errorf("寫入下載檔失敗：%v", err)
	}
	return nil
}

// extractFFmpeg pulls bin/ffmpeg.exe and bin/ffprobe.exe out of the
// Gyan essentials zip into binDir. Both must be present; on any failure
// partial outputs are removed.
func extractFFmpeg(zipPath, binDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("解壓失敗（zip 損壞？）：%v", err)
	}
	defer r.Close()

	found := map[string]bool{}
	for _, zf := range r.File {
		base := path.Base(zf.Name)
		if base != "ffmpeg.exe" && base != "ffprobe.exe" {
			continue
		}
		if !strings.HasSuffix(zf.Name, "/bin/"+base) {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			removePartialFFmpeg(binDir)
			return fmt.Errorf("解壓失敗：%v", err)
		}
		out, err := os.Create(filepath.Join(binDir, base))
		if err != nil {
			rc.Close()
			removePartialFFmpeg(binDir)
			return fmt.Errorf("無法寫入 %s：%v", base, err)
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			removePartialFFmpeg(binDir)
			return fmt.Errorf("寫入 %s 失敗", base)
		}
		found[base] = true
	}
	if !found["ffmpeg.exe"] || !found["ffprobe.exe"] {
		removePartialFFmpeg(binDir)
		return fmt.Errorf("下載檔裡找不到 ffmpeg.exe / ffprobe.exe")
	}
	return nil
}

func removePartialFFmpeg(binDir string) {
	os.Remove(filepath.Join(binDir, "ffmpeg.exe"))
	os.Remove(filepath.Join(binDir, "ffprobe.exe"))
}

func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// ---------------------------------------------------------------------------
// Folder dialog
// ---------------------------------------------------------------------------

// existingDirOrFallback returns dir if it exists, else walks up to the
// nearest existing ancestor. If nothing exists (moved folder, removed
// drive), falls back to the user's home directory, then "" (Wails then
// uses its own default). v3.1.6: Wails errors out with "default directory
// ... does not exist" and never shows the picker when DefaultDirectory
// was moved/deleted, so every dialog must resolve through here first.
func existingDirOrFallback(dir string) string {
	for dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if home, err := os.UserHomeDir(); err == nil {
		if fi, err := os.Stat(home); err == nil && fi.IsDir() {
			return home
		}
	}
	return ""
}

// SelectFolder opens the native directory picker; "" when cancelled.
// Used for both the scan folder and protected folders.
func (a *App) SelectFolder() (string, error) {
	a.mu.Lock()
	defDir := a.settings.Folder
	a.mu.Unlock()
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "選擇要掃描的資料夾",
		DefaultDirectory: existingDirOrFallback(defDir),
	})
}

// ---------------------------------------------------------------------------
// Scan
// ---------------------------------------------------------------------------

// scanProgress is the payload of the scan:progress event.
type scanProgress struct {
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Name    string `json:"name"`
	Stage   string `json:"stage"`   // "photo", "video", "grouping" or "partial-clip"
	Eco     bool   `json:"eco"`     // current eco mode (live, v3.1.2)
	Batch   int    `json:"batch"`   // current batch, 1-based
	Batches int    `json:"batches"` // total batches (1 = not batched)
}

func isVideoName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range engine.VideoExts {
		if ext == e {
			return true
		}
	}
	return false
}

// StartScan starts a scan in a goroutine and returns immediately;
// progress and completion arrive as runtime events.
func (a *App) StartScan(folder string, minSim float64, scanMode string, eco bool) error {
	fi, err := os.Stat(folder)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("資料夾不存在或無法開啟：%s", folder)
	}
	if minSim <= 0 || minSim > 100 {
		minSim = 97
	}
	a.mu.Lock()
	if a.scanning {
		a.mu.Unlock()
		return fmt.Errorf("掃描進行中，請先按停止")
	}
	a.scanning = true
	stopCh := make(chan struct{})
	a.stopCh = stopCh
	a.ecoCtl = engine.NewEcoController(eco)
	a.lastFolder = folder
	a.mu.Unlock()
	go a.runScan(folder, minSim, scanMode, eco, stopCh)
	return nil
}

// StopScan signals the running scan to stop; the scan still emits
// scan:done with its partial results.
func (a *App) StopScan() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopCh != nil {
		close(a.stopCh)
		a.stopCh = nil
	}
	return nil
}

// SetEcoMode switches eco mode immediately, including mid-scan
// (v3.1.2): the running scan's concurrency gate converges to the new
// limit without interrupting progress. Also persists the setting.
func (a *App) SetEcoMode(eco bool) {
	a.mu.Lock()
	ctl := a.ecoCtl
	scanning := a.scanning
	a.settings.Eco = eco
	s := a.settings
	a.mu.Unlock()
	if ctl != nil {
		ctl.SetEco(eco)
	}
	saveSettingsFile(s)
	if scanning && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "scan:eco", map[string]any{"eco": eco})
	}
}

func (a *App) runScan(folder string, minSim float64, scanMode string, eco bool, stopCh chan struct{}) {
	// Panic boundary (v3.0): never let a scan panic kill the app or
	// leave the frontend stuck on "scanning".
	defer func() {
		if r := recover(); r != nil {
			runtime.EventsEmit(a.ctx, "scan:error", map[string]any{"message": fmt.Sprintf("%v", r)})
			runtime.EventsEmit(a.ctx, "scan:done", scanDonePayload(nil, engine.Summary{}, 0))
		}
	}()
	defer func() {
		a.mu.Lock()
		a.scanning = false
		if a.stopCh == stopCh {
			a.stopCh = nil
		}
		a.mu.Unlock()
	}()

	// Prevent system sleep for the whole scan (unless the user chose
	// "do nothing"). A power failure is reported but never blocks the
	// scan. Released when the scan ends, whatever the outcome.
	afterAction := a.afterAction()
	var guard *powerGuard
	if afterAction != "none" {
		g, err := acquirePowerGuard()
		if err != nil {
			runtime.EventsEmit(a.ctx, "power:error", map[string]any{"message": err.Error()})
		} else {
			guard = g
		}
	}

	var curBatch, numBatches atomic.Int32
	numBatches.Store(1)
	// Progress event throttle (v3.2): the engine ticks per file, and
	// a cache-hit rescan of thousands of files would otherwise flood
	// the WebView with thousands of events/DOM updates per second.
	// Cap at ~20/s; stage changes and the final tick always emit.
	var progMu sync.Mutex
	var progLast time.Time
	var progStage string
	emitProgress := func(p scanProgress) {
		progMu.Lock()
		now := time.Now()
		if p.Done < p.Total && p.Stage == progStage && now.Sub(progLast) < 50*time.Millisecond {
			progMu.Unlock()
			return
		}
		progLast, progStage = now, p.Stage
		progMu.Unlock()
		runtime.EventsEmit(a.ctx, "scan:progress", p)
	}
	opts := engine.ScanOptions{
		MinSimilarity: minSim,
		IncludeVideo:  scanMode != "photo",
		VideoOnly:     scanMode == "video",
		Eco:           eco,
		EcoControl:    a.ecoCtl,
		Stop:          stopCh,
		// Per-batch checkpoints beside the exe (never %TEMP%): a
		// stopped/crashed multi-batch scan resumes instead of
		// restarting. Deleted automatically on full completion.
		CheckpointDir: filepath.Join(exeDir(), "scan-checkpoint"),
		// Hash cache + reference protection + ignore list (v2.8).
		ReferenceDirs:       a.referenceDirs(),
		IgnoreKeys:          loadIgnoreKeys(),
		PartialClipDisabled: a.partialClipDisabled(),
		BatchProgress: func(current, batches int) {
			curBatch.Store(int32(current))
			numBatches.Store(int32(batches))
		},
		PhaseProgress: func(phase string, done, total int, detail string) {
			// Final grouping phase: report its own done/total so the UI
			// shows "grouping" progress instead of sitting at hashing
			// 100% looking hung (v2.6).
			emitProgress(scanProgress{
				Done: done, Total: total, Name: detail, Stage: phase, Eco: a.ecoCtl.Eco(),
				Batch: int(curBatch.Load()), Batches: int(numBatches.Load()),
			})
		},
		Progress: func(done, total int, name string) {
			stage := "photo"
			if isVideoName(name) {
				stage = "video"
			}
			emitProgress(scanProgress{
				Done: done, Total: total, Name: name, Stage: stage, Eco: a.ecoCtl.Eco(),
				Batch: int(curBatch.Load()), Batches: int(numBatches.Load()),
			})
		},
	}
	if !a.cacheDisabled() {
		opts.CachePath = filepath.Join(exeDir(), "scan-cache.bin")
	}
	start := time.Now()
	res, err := engine.ScanFolder(folder, opts)
	elapsedSec := time.Since(start).Seconds()
	// Release keep-awake BEFORE any sleep countdown: the guard request
	// would otherwise fight the suspend. With "awake" this simply
	// hands control back to the idle power plan.
	guard.Release()
	if err != nil {
		// No partial result: still emit scan:done so the frontend
		// re-enables its buttons instead of hanging on "scanning".
		runtime.EventsEmit(a.ctx, "scan:done", scanDonePayload(nil, engine.Summary{Total: 0, Done: 0}, elapsedSec))
		return
	}
	a.mu.Lock()
	a.lastGroups = res.Groups
	a.lastSummary = res.Summary
	a.lastBroken = res.BrokenFiles
	a.hasScan = true
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "scan:done", scanDonePayload(res.Groups, res.Summary, elapsedSec, res.BrokenFiles))
	// Sleep only after a scan that ran to completion — never after a
	// user stop or an error.
	if afterAction == "sleep" && !res.Summary.Stopped {
		a.startSleepCountdown()
	}
}

func (a *App) referenceDirs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.settings.ReferenceDirs...)
}

func (a *App) partialClipDisabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.PartialClipDisabled
}

func (a *App) cacheDisabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.CacheDisabled
}

// afterAction returns the persisted completion action, defaulting to
// "awake" for any unknown value.
func (a *App) afterAction() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch a.settings.AfterAction {
	case "sleep", "none":
		return a.settings.AfterAction
	default:
		return "awake"
	}
}

// sleepCountdownSec is how long the user has to cancel the automatic
// sleep after a batch finishes.
const sleepCountdownSec = 30

// startSleepCountdown emits power:sleep-countdown {seconds} once a
// second and suspends the system at zero unless CancelSleep (or a new
// countdown) supersedes it. The frontend shows a dialog with
// "sleep now" / "cancel" so the machine never sleeps by surprise.
func (a *App) startSleepCountdown() {
	a.mu.Lock()
	a.sleepGen++
	gen := a.sleepGen
	a.mu.Unlock()
	go func() {
		for sec := sleepCountdownSec; sec >= 0; sec-- {
			a.mu.Lock()
			cancelled := a.sleepGen != gen
			a.mu.Unlock()
			if cancelled {
				return
			}
			runtime.EventsEmit(a.ctx, "power:sleep-countdown", map[string]any{"seconds": sec})
			if sec == 0 {
				if err := suspendSystem(); err != nil {
					runtime.EventsEmit(a.ctx, "power:error", map[string]any{"message": err.Error()})
				}
				return
			}
			time.Sleep(time.Second)
		}
	}()
}

// CancelSleep cancels a running sleep countdown.
func (a *App) CancelSleep() {
	a.mu.Lock()
	a.sleepGen++
	a.mu.Unlock()
}

// SleepNow suspends immediately, cancelling any countdown.
func (a *App) SleepNow() error {
	a.CancelSleep()
	return suspendSystem()
}

// ---------------------------------------------------------------------------
// JSON conversion for the frontend
// ---------------------------------------------------------------------------

func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%dB", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.0fKB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1fMB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2fGB", float64(n)/(1024*1024*1024))
	}
}

func parseResolution(res string) (int, int) {
	parts := strings.Split(res, "x")
	if len(parts) != 2 {
		return 0, 0
	}
	w, _ := strconv.Atoi(parts[0])
	h, _ := strconv.Atoi(parts[1])
	return w, h
}

func itemJSON(it engine.Item, selected bool) map[string]interface{} {
	w, h := parseResolution(it.Resolution)
	return map[string]interface{}{
		"path":       it.Path,
		"name":       filepath.Base(it.Path),
		"width":      w,
		"height":     h,
		"size":       it.Size,
		"sizeText":   formatBytes(it.Size),
		"similarity": it.Similarity,
		"reason":     it.Reason,
		"selected":   selected,
		"isVideo":    it.IsVideo,
		"date":       it.Date,
		"dateSource": it.DateSource,
		"md5":        it.MD5,
		"blake3":     it.Blake3,
		"screenshot": it.Screenshot,
		"clipOffset": it.ClipOffset,
		"hasClip":    it.HasClip,
		"modTime":    it.ModTime,
		"reference":  it.Reference,
	}
}

func groupJSON(g engine.Group, id int) map[string]interface{} {
	var saved int64
	maxSim := 0.0
	cands := make([]map[string]interface{}, 0, len(g.Candidates))
	for _, c := range g.Candidates {
		saved += c.Size
		if c.Similarity > maxSim {
			maxSim = c.Similarity
		}
		// Date-conflict and partial-clip groups start unchecked;
		// same-place below 97% is manual review too (v2.8/v3.1).
		sel := !g.DateConflict && !g.PartialClip && !(g.SamePlace && c.Similarity < 97)
		cands = append(cands, itemJSON(c, sel))
	}
	extraKeeps := make([]map[string]interface{}, 0, len(g.ExtraKeeps))
	for _, k := range g.ExtraKeeps {
		extraKeeps = append(extraKeeps, itemJSON(k, false))
	}
	return map[string]interface{}{
		"id":           id,
		"kind":         g.Kind,
		"similarity":   maxSim,
		"keep":         itemJSON(g.Keep, true),
		"extraKeeps":   extraKeeps,
		"candidates":   cands,
		"savedBytes":   saved,
		"savedText":    formatBytes(saved),
		"key":          g.Key,
		"ignored":      g.Ignored,
		"dateConflict": g.DateConflict,
		"protected":    g.Protected,
		"partialClip":  g.PartialClip,
		"samePlace":    g.SamePlace,
	}
}

func scanDonePayload(groups []engine.Group, s engine.Summary, elapsedSec float64, broken ...[]engine.BrokenFile) map[string]interface{} {
	gs := make([]map[string]interface{}, 0, len(groups))
	for i, g := range groups {
		gs = append(gs, groupJSON(g, i))
	}
	var brokenList []map[string]interface{}
	if len(broken) > 0 {
		for _, b := range broken[0] {
			brokenList = append(brokenList, map[string]interface{}{"path": b.Path, "kind": b.Kind, "error": b.Error})
		}
	}
	return map[string]interface{}{
		"groups": gs,
		"broken": brokenList,
		"summary": map[string]interface{}{
			"total":            s.Total,
			"groups":           len(groups),
			"candidates":       s.Candidates,
			"savedText":        formatBytes(s.SavedBytes),
			"videoSkipped":     s.VideoSkipped,
			"videoFailed":      s.VideoFailed,
			"videoFailedFiles": s.VideoFailedFiles,
			"videoFailedError": s.VideoFailedError,
			"stopped":          s.Stopped,
			"done":             s.Done,
			"batches":          s.Batches,
			"resumedBatches":   s.ResumedBatches,
			"cacheHits":        s.CacheHits,
			"cacheTotal":       s.CacheTotal,
			"cacheRebuilt":     s.CacheRebuilt,
			"ignoredGroups":    s.IgnoredGroups,
			"screenshotCount":  s.ScreenshotCount,
			"screenshotBytes":  s.ScreenshotBytes,
			"brokenCount":      s.BrokenCount,
			"noAudioClips":     s.NoAudioClips,
			"elapsedSec":       elapsedSec,
		},
	}
}

// ---------------------------------------------------------------------------
// Move to review
// ---------------------------------------------------------------------------

// MoveResult is what MoveToReview returns to the frontend. `moved`
// contains the ORIGINAL selected paths (the frontend filters displayed
// candidates by comparing against these), never the new paths.
// `skipped` lists files revalidation refused (changed, missing, or
// reference-protected) with reasons; `manifestPath` is the CSV audit
// log written beside the review folder (v2.8).
type MoveResult struct {
	ReviewFolder string   `json:"reviewFolder"`
	Moved        []string `json:"moved"`
	Failed       []string `json:"failed"`
	Skipped      []string `json:"skipped"`
	ManifestPath string   `json:"manifestPath"`
	Message      string   `json:"message"`
}

// reviewFolderPath replicates the engine's review-folder naming:
// <parent>/待刪除_YYYYMMDD_<foldername> beside the scanned folder.
func reviewFolderPath(folder string) string {
	trimmed := strings.TrimRight(folder, `/\`)
	parent := filepath.Dir(trimmed)
	name := filepath.Base(trimmed)
	if name == "" || name == "." || name == "/" {
		name = "Photos"
	}
	date := time.Now().Format("20060102")
	if parent == "" || parent == "." {
		return filepath.Join(folder, "待刪除_"+date)
	}
	return filepath.Join(parent, fmt.Sprintf("待刪除_%s_%s", date, name))
}

// MoveToReview moves the selected candidates into the review folder,
// revalidating each file against its scan-time size/mtime first and
// writing a CSV manifest beside the review folder (v2.8). Reference
// files are refused here too, as double insurance.
func (a *App) MoveToReview(paths []string) (MoveResult, error) {
	if len(paths) == 0 {
		return MoveResult{}, fmt.Errorf("沒有選擇要移動的檔案")
	}
	a.mu.Lock()
	folder := a.lastFolder
	groups := a.lastGroups
	a.mu.Unlock()
	if folder == "" {
		folder = filepath.Dir(paths[0])
	}
	// Build revalidation items from the stored scan result.
	byPath := map[string]engine.MoveItem{}
	for _, g := range groups {
		for _, c := range g.Candidates {
			byPath[c.Path] = engine.MoveItem{
				Path: c.Path, Size: c.Size, ModTime: c.ModTime, MD5: c.MD5, Blake3: c.Blake3,
				Date: c.Date, DateSource: c.DateSource, KeepPath: g.Keep.Path,
				Similarity: c.Similarity, Reason: c.Reason,
			}
		}
		// The keeper itself can be selected (user keeps a candidate
		// instead); it revalidates the same way.
		byPath[g.Keep.Path] = engine.MoveItem{
			Path: g.Keep.Path, Size: g.Keep.Size, ModTime: g.Keep.ModTime,
			MD5: g.Keep.MD5, Blake3: g.Keep.Blake3, Date: g.Keep.Date, DateSource: g.Keep.DateSource,
			KeepPath: g.Keep.Path, Similarity: 100,
		}
	}
	items := make([]engine.MoveItem, 0, len(paths))
	for _, p := range paths {
		if it, ok := byPath[p]; ok {
			items = append(items, it)
		} else if fi, err := os.Stat(p); err == nil {
			// Not in the stored result (should not happen from the UI):
			// still revalidate existence/size, reference check applies.
			items = append(items, engine.MoveItem{Path: p, Size: fi.Size(), ModTime: fi.ModTime().UnixNano()})
		} else {
			items = append(items, engine.MoveItem{Path: p, Size: -1})
		}
	}
	// A batch move must not be interrupted by system sleep either
	// (unless the user chose "do nothing"). No sleep afterwards:
	// the user still has to review the result.
	var guard *powerGuard
	if a.afterAction() != "none" {
		guard, _ = acquirePowerGuard()
	}
	outcome, err := engine.MoveToReviewChecked(folder, items, a.referenceDirs())
	guard.Release()
	if len(outcome.Moved) > 0 {
		a.mu.Lock()
		a.lastMove = outcome.Moved
		a.lastReviewFolder = outcome.ReviewFolder
		a.mu.Unlock()
	}
	res := MoveResult{
		ReviewFolder: outcome.ReviewFolder,
		Moved:        []string{},
		Failed:       []string{},
		Skipped:      []string{},
		ManifestPath: outcome.ManifestPath,
	}
	for _, p := range paths {
		if _, ok := outcome.Moved[p]; ok {
			res.Moved = append(res.Moved, p)
		} else {
			res.Failed = append(res.Failed, p)
		}
	}
	for _, sk := range outcome.Skipped {
		res.Skipped = append(res.Skipped, sk.Path+"（"+sk.Reason+"）")
	}
	if err != nil {
		res.Message = err.Error()
	}
	// Keep the stored scan result consistent with what the frontend
	// shows (it removes moved candidates itself, promoting the first
	// candidate when the keeper was moved).
	if len(res.Moved) > 0 {
		movedSet := make(map[string]bool, len(res.Moved))
		for _, p := range res.Moved {
			movedSet[p] = true
		}
		a.mu.Lock()
		var kept []engine.Group
		for _, g := range a.lastGroups {
			var cands []engine.Item
			for _, c := range g.Candidates {
				if !movedSet[c.Path] {
					cands = append(cands, c)
				}
			}
			if movedSet[g.Keep.Path] {
				if len(cands) == 0 {
					continue
				}
				g.Keep, cands = cands[0], cands[1:]
			}
			if len(cands) > 0 || len(g.ExtraKeeps) > 0 {
				g.Candidates = cands
				kept = append(kept, g)
			}
		}
		a.lastGroups = kept
		a.lastSummary.Candidates = 0
		for _, g := range kept {
			if !g.Ignored {
				a.lastSummary.Candidates += len(g.Candidates)
			}
		}
		a.mu.Unlock()
	}
	return res, nil
}

// ---------------------------------------------------------------------------
// Open file / folder
// ---------------------------------------------------------------------------

// OpenFile opens a file with its default app.
func (a *App) OpenFile(path string) error {
	if !fileExists(path) {
		return fmt.Errorf("檔案不存在：%s", path)
	}
	return openWithDefaultApp(path)
}

// OpenFolder opens a folder in Explorer (or the file's parent folder).
func (a *App) OpenFolder(path string) error {
	if !fileExists(path) {
		if fi, err := os.Stat(path); err == nil && fi.IsDir() {
			return openInExplorer(path)
		}
		return fmt.Errorf("路徑不存在：%s", path)
	}
	return openInExplorer(filepath.Dir(path))
}

// OpenReviewFolder opens the 待刪除 review folder in Explorer: the one
// from the last move if known, otherwise the newest 待刪除_* folder
// beside the last scanned folder.
func (a *App) OpenReviewFolder() error {
	a.mu.Lock()
	review, folder := a.lastReviewFolder, a.lastFolder
	a.mu.Unlock()
	if review != "" {
		if fi, err := os.Stat(review); err == nil && fi.IsDir() {
			return openInExplorer(review)
		}
	}
	if folder != "" {
		trimmed := strings.TrimRight(folder, `/\`)
		parent, name := filepath.Dir(trimmed), filepath.Base(trimmed)
		entries, err := os.ReadDir(parent)
		if err == nil {
			var best string
			var bestTime time.Time
			for _, e := range entries {
				if !e.IsDir() || !strings.HasPrefix(e.Name(), "待刪除_") ||
					!strings.HasSuffix(e.Name(), "_"+name) {
					continue
				}
				if fi, err := e.Info(); err == nil && (best == "" || fi.ModTime().After(bestTime)) {
					best, bestTime = filepath.Join(parent, e.Name()), fi.ModTime()
				}
			}
			if best != "" {
				return openInExplorer(best)
			}
		}
	}
	return fmt.Errorf("尚無待刪除資料夾，請先移動候選檔案")
}

// UndoResult is returned by UndoLastMove.
type UndoResult struct {
	Restored     int      `json:"restored"`
	Failed       []string `json:"failed"`
	ReviewFolder string   `json:"reviewFolder"`
}

// UndoLastMove moves the most recent move batch back to its original
// paths. Never overwrites: if the original path exists again, that
// file stays in the review folder and is reported as failed (and kept
// in the undo record so it can be retried). The review folder is
// removed when it becomes empty.
func (a *App) UndoLastMove() (UndoResult, error) {
	a.mu.Lock()
	move, review := a.lastMove, a.lastReviewFolder
	a.mu.Unlock()
	if len(move) == 0 {
		return UndoResult{}, fmt.Errorf("沒有可還原的動作")
	}
	res := UndoResult{Failed: []string{}, ReviewFolder: review}
	remaining := map[string]string{}
	for orig, moved := range move {
		if _, err := os.Stat(moved); err != nil {
			res.Failed = append(res.Failed, orig)
			remaining[orig] = moved
			continue
		}
		if _, err := os.Stat(orig); err == nil {
			res.Failed = append(res.Failed, orig)
			remaining[orig] = moved
			continue
		}
		if err := os.MkdirAll(filepath.Dir(orig), 0o755); err != nil {
			res.Failed = append(res.Failed, orig)
			remaining[orig] = moved
			continue
		}
		if err := os.Rename(moved, orig); err != nil {
			if err := copyFile(moved, orig); err != nil {
				res.Failed = append(res.Failed, orig)
				remaining[orig] = moved
				continue
			}
			os.Remove(moved)
		}
		res.Restored++
	}
	a.mu.Lock()
	a.lastMove = remaining
	a.mu.Unlock()
	if review != "" {
		if entries, err := os.ReadDir(review); err == nil && len(entries) == 0 {
			os.Remove(review)
		}
	}
	return res, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ---------------------------------------------------------------------------
// Export CSV
// ---------------------------------------------------------------------------

// ExportCSV writes the current scan result to a CSV beside the exe and
// returns its path. The frontend accepts either a string or {path}.
func (a *App) ExportCSV() (string, error) {
	a.mu.Lock()
	groups := a.lastGroups
	broken := a.lastBroken
	hasScan := a.hasScan
	a.mu.Unlock()
	if !hasScan || (len(groups) == 0 && len(broken) == 0) {
		return "", fmt.Errorf("尚未掃描出重複群組，請先掃描")
	}
	name := fmt.Sprintf("duplicate-report-%s.csv", time.Now().Format("20060102-150405"))
	outPath := filepath.Join(exeDir(), name)
	f, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	// UTF-8 BOM so Excel on Traditional Chinese Windows reads it correctly.
	_, _ = f.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(f)
	defer w.Flush()
	// Scan-report CSV (all groups, before any move). The per-move
	// audit log is the manifest written by MoveToReviewChecked.
	_ = w.Write([]string{"Group", "Kind", "Similarity(%)", "Role", "Name", "Path", "Resolution", "Size(bytes)", "Date", "DateSource", "Reference", "Ignored", "DateConflict", "Reason"})
	for i, g := range groups {
		writeRow := func(role string, it engine.Item, sim string) {
			_ = w.Write([]string{
				strconv.Itoa(i + 1), g.Kind, sim,
				role, filepath.Base(it.Path), it.Path,
				it.Resolution, strconv.FormatInt(it.Size, 10),
				it.Date, it.DateSource,
				strconv.FormatBool(it.Reference), strconv.FormatBool(g.Ignored),
				strconv.FormatBool(g.DateConflict), it.Reason,
			})
		}
		writeRow("Keep", g.Keep, "")
		for _, k := range g.ExtraKeeps {
			writeRow("Keep", k, "")
		}
		for _, c := range g.Candidates {
			writeRow("Candidate", c, fmt.Sprintf("%.1f", c.Similarity))
		}
	}
	// Broken/empty/bad-extension report section (v3.1, report-only).
	if len(broken) > 0 {
		_ = w.Write([]string{})
		_ = w.Write([]string{"BrokenReport", "Kind", "Path", "Error"})
		for _, b := range broken {
			_ = w.Write([]string{"", b.Kind, b.Path, b.Error})
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return outPath, nil
}

// ---------------------------------------------------------------------------
// Thumbnails (in-memory only, never temp files)
// ---------------------------------------------------------------------------

// Thumbnail returns a JPEG data URI for a photo or video frame, or ""
// when no thumbnail can be produced.
func (a *App) Thumbnail(path string, isVideo bool) string {
	video := isVideo || isVideoName(path)
	key := ""
	if fi, err := os.Stat(path); err == nil {
		key = fmt.Sprintf("%s|%d|%d|%v", path, fi.Size(), fi.ModTime().UnixNano(), video)
		a.thumbMu.Lock()
		uri := a.thumbCache[key]
		a.thumbMu.Unlock()
		if uri != "" {
			return uri
		}
	}
	uri := ""
	if video {
		uri = videoThumbnail(path)
	} else if uri = photoThumbnail(path); uri == "" {
		// Photo decode failed (BMP/WebP/HEIC or corrupt): try ffmpeg.
		uri = videoThumbnail(path)
	}
	if uri != "" && key != "" {
		a.thumbMu.Lock()
		if a.thumbCache == nil || len(a.thumbCache) >= 512 {
			a.thumbCache = map[string]string{}
		}
		a.thumbCache[key] = uri
		a.thumbMu.Unlock()
	}
	return uri
}

func photoThumbnail(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return ""
	}
	return encodeThumbJPEG(resizeImage(img, 320))
}

// resizeImage downscales to maxW (keeping aspect) with block averaging.
// Images already smaller than maxW are returned as-is.
//
// v3.2: the block loop previously called src.At(x, y).RGBA() for every
// source pixel — an interface call plus bounds checks on all 12M
// pixels of a phone photo (~440ms measured). Concrete-type getters
// read Pix directly and produce the identical 16-bit channel values
// (same color.*.RGBA() conversions At would have used), so thumbnail
// bytes are unchanged.
func resizeImage(src image.Image, maxW int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW {
		return src
	}
	switch im := src.(type) {
	case *image.YCbCr:
		return resizeBlocks(w, h, maxW, ycbcrGetter{im})
	case *image.RGBA:
		return resizeBlocks(w, h, maxW, rgbaGetter{im})
	case *image.NRGBA:
		return resizeBlocks(w, h, maxW, nrgbaGetter{im})
	case *image.Gray:
		return resizeBlocks(w, h, maxW, grayGetter{im})
	default:
		return resizeBlocks(w, h, maxW, genericGetter{src})
	}
}

type pixelGetter interface {
	rgba(x, y int) (r, g, b, a uint32)
}

type ycbcrGetter struct{ im *image.YCbCr }

func (g ycbcrGetter) rgba(x, y int) (uint32, uint32, uint32, uint32) {
	im := g.im
	yi := im.YOffset(im.Rect.Min.X+x, im.Rect.Min.Y+y)
	ci := im.COffset(im.Rect.Min.X+x, im.Rect.Min.Y+y)
	return color.YCbCr{Y: im.Y[yi], Cb: im.Cb[ci], Cr: im.Cr[ci]}.RGBA()
}

type rgbaGetter struct{ im *image.RGBA }

func (g rgbaGetter) rgba(x, y int) (uint32, uint32, uint32, uint32) {
	im := g.im
	i := im.PixOffset(im.Rect.Min.X+x, im.Rect.Min.Y+y)
	return color.RGBA{im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3]}.RGBA()
}

type nrgbaGetter struct{ im *image.NRGBA }

func (g nrgbaGetter) rgba(x, y int) (uint32, uint32, uint32, uint32) {
	im := g.im
	i := im.PixOffset(im.Rect.Min.X+x, im.Rect.Min.Y+y)
	return color.NRGBA{im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3]}.RGBA()
}

type grayGetter struct{ im *image.Gray }

func (g grayGetter) rgba(x, y int) (uint32, uint32, uint32, uint32) {
	im := g.im
	return color.Gray{im.Pix[im.PixOffset(im.Rect.Min.X+x, im.Rect.Min.Y+y)]}.RGBA()
}

type genericGetter struct{ im image.Image }

func (g genericGetter) rgba(x, y int) (uint32, uint32, uint32, uint32) {
	b := g.im.Bounds()
	return g.im.At(b.Min.X+x, b.Min.Y+y).RGBA()
}

func resizeBlocks[G pixelGetter](w, h, maxW int, get G) image.Image {
	dw := maxW
	dh := h * maxW / w
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := y * h / dh
		y1 := (y + 1) * h / dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0 := x * w / dw
			x1 := (x + 1) * w / dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a uint64
			var n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := get.rgba(sx, sy)
					r += uint64(cr)
					g += uint64(cg)
					bl += uint64(cb)
					a += uint64(ca)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(bl / n >> 8), A: uint8(a / n >> 8)})
		}
	}
	return dst
}

func encodeThumbJPEG(img image.Image) string {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// videoThumbnail extracts one frame with the resolved ffmpeg path via
// image2pipe (stdout, no temp file) and returns it as a JPEG data URI.
func videoThumbnail(path string) string {
	ff := engine.FindFFmpeg()
	if ff == "" {
		return ""
	}
	// Try 1s first, then the first frame.
	for _, seek := range []string{"1", "0"} {
		if jpg, err := ffmpegFrame(ff, path, seek); err == nil && len(jpg) > 0 {
			return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)
		}
	}
	return ""
}

// ffmpegFrame extracts a single 320px-wide JPEG frame to memory.
func ffmpegFrame(ff, input, seek string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{"-v", "error", "-threads", "1", "-filter_threads", "1",
		"-ss", seek, "-i", input,
		"-frames:v", "1", "-vf", "scale=320:-2",
		"-f", "image2pipe", "-vcodec", "mjpeg", "-"}
	cmd := exec.CommandContext(ctx, ff, args...)
	hideWindow(cmd)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg 抽格失敗：%v", err)
	}
	if out.Len() == 0 {
		return nil, fmt.Errorf("ffmpeg 沒有輸出任何影格")
	}
	return out.Bytes(), nil
}
