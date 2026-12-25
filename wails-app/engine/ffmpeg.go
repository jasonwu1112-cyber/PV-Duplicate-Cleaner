package engine

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Running ffmpeg/ffprobe
// ---------------------------------------------------------------------------

// ffmpegTimeout is the per-invocation timeout, matching Python's
// timeout=60 for frame extraction (30 for probe/self-test steps).
const ffmpegTimeout = 60 * time.Second

// cappedBuffer keeps at most cap bytes; extra output is discarded so a
// runaway ffmpeg (verbose stderr, endless pipe output) can neither fill
// memory nor block on a full pipe (v3.1.3).
type cappedBuffer struct {
	buf bytes.Buffer
	cap int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.cap - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

// runCapture runs a command with stdout/stderr captured and returns both
// plus the error. Stdin is fed from stdinData when non-nil, otherwise it
// is the null device and ffmpeg additionally gets -nostdin so it can
// never block waiting for terminal input. On Windows the child runs
// hidden at below-normal priority (the UI process stays normal).
func runCapture(args []string, stdinData []byte, timeout time.Duration) (stdout, stderr []byte, err error) {
	return runCaptureStop(args, stdinData, timeout, nil)
}

// runCaptureStop is runCapture with a stop channel: closing stop kills
// the child immediately (context cancel), so the Stop button works even
// mid-ffmpeg (v3.1.3). WaitDelay bounds the wait for pipe EOF after the
// kill — a grandchild inheriting the pipe must not hang the scan.
func runCaptureStop(args []string, stdinData []byte, timeout time.Duration, stop <-chan struct{}) (stdout, stderr []byte, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if stop != nil {
		go func() {
			select {
			case <-stop:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	if stdinData == nil && isFFmpegName(args[0]) {
		args = append([]string{args[0], "-nostdin"}, args[1:]...)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	if stdinData != nil {
		cmd.Stdin = bytes.NewReader(stdinData)
	}
	outBuf := &cappedBuffer{cap: 32 << 20}
	errBuf := &cappedBuffer{cap: 64 << 10}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = hideWindowAttr()
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		// Distinguish timeout / stop-cancel from a plain exit error.
		err = ctx.Err()
	}
	return outBuf.buf.Bytes(), errBuf.buf.Bytes(), err
}

func isFFmpegName(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return base == "ffmpeg" || base == "ffmpeg.exe"
}

// lastErrText returns the last 300 characters of stderr (or the error
// itself when stderr is empty), matching Python's frame_error handling:
// the real ffmpeg error, truncated so a warning dialog stays readable.
func lastErrText(stderr []byte, err error) string {
	s := strings.TrimSpace(string(stderr))
	if s == "" && err != nil {
		s = err.Error()
	}
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return s
}

// ---------------------------------------------------------------------------
// Resolving ffmpeg / ffprobe
// ---------------------------------------------------------------------------
//
// The Python v1.7 lesson: detection must resolve the ABSOLUTE path once
// and every subprocess call must use it. Calling bare "ffmpeg" relies on
// PATH, but winget-installed Gyan.FFmpeg is often not on PATH even though
// detection (which searches the winget package directories) says it is
// installed — then every extraction silently fails with FileNotFoundError.
//
// Resolution order (same as Python's _find_ffmpeg):
//  1. <exe dir>/bin/ffmpeg
//  2. <exe dir>/ffmpeg
//  3. PATH (exec.LookPath)
//  4. Common install locations (Program Files\ffmpeg\bin, winget package
//     dirs, WindowsApps) — Windows only
//  5. `where ffmpeg` — Windows only
//
// ffprobe: PATH first, else the ffprobe sitting next to the resolved
// ffmpeg. A successful resolution is cached; a failed one is NOT —
// FindFFmpeg/FindFFprobe re-resolve on every call while nothing was
// found, so an ffmpeg installed after the app started (install button)
// is picked up without restarting the app (v2.0 lesson: sync.Once
// cached the empty result and 自我檢測 kept saying 找不到 ffmpeg).

var (
	ffmpegMu        sync.Mutex
	ffmpegResolved  string
	ffprobeMu       sync.Mutex
	ffprobeResolved string
)

// FindFFmpeg returns the resolved absolute ffmpeg path, or "" if none was
// found. Once found, the result is cached for the process lifetime.
func FindFFmpeg() string {
	ffmpegMu.Lock()
	defer ffmpegMu.Unlock()
	if ffmpegResolved == "" {
		ffmpegResolved = resolveFFmpeg()
	}
	return ffmpegResolved
}

// FindFFprobe returns the resolved absolute ffprobe path, or "".
func FindFFprobe() string {
	ffprobeMu.Lock()
	defer ffprobeMu.Unlock()
	if ffprobeResolved == "" {
		ffprobeResolved = resolveFFprobe()
	}
	return ffprobeResolved
}

// ResetFFmpegCache clears the cached resolutions so the next Find call
// re-resolves from scratch. Used after the in-app ffmpeg download
// installs fresh binaries into bin/ beside the exe (v2.0.2), so a
// previously cached broken path cannot shadow the new install.
func ResetFFmpegCache() {
	ffmpegMu.Lock()
	ffmpegResolved = ""
	ffmpegMu.Unlock()
	ffprobeMu.Lock()
	ffprobeResolved = ""
	ffprobeMu.Unlock()
}

// FFmpegAvailable reports whether both ffmpeg and ffprobe were resolved,
// matching Python's _ffmpeg_available().
func FFmpegAvailable() bool {
	return FindFFmpeg() != "" && FindFFprobe() != ""
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func resolveFFmpeg() string {
	// 1-2. Beside the executable: <exe>/bin/ffmpeg, <exe>/ffmpeg.
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		for _, cand := range []string{
			filepath.Join(exeDir, "bin", exeName("ffmpeg")),
			filepath.Join(exeDir, exeName("ffmpeg")),
		} {
			if fileExists(cand) {
				return cand
			}
		}
	}
	// 3. PATH.
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		// 4. Common install locations.
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		pf86 := os.Getenv("ProgramFiles(x86)")
		if pf86 == "" {
			pf86 = `C:\Program Files (x86)`
		}
		local := os.Getenv("LOCALAPPDATA")
		cands := []string{
			filepath.Join(pf, "ffmpeg", "bin", "ffmpeg.exe"),
			filepath.Join(pf86, "ffmpeg", "bin", "ffmpeg.exe"),
			filepath.Join(local, "Microsoft", "WindowsApps", "ffmpeg.exe"),
			filepath.Join(local, "Microsoft", "WinGet", "Links", "ffmpeg.exe"),
		}
		for _, c := range cands {
			if fileExists(c) {
				return c
			}
		}
		// Winget package directories:
		// %LOCALAPPDATA%\Microsoft\WinGet\Packages\Gyan.FFmpeg_*\ffmpeg-*\bin\ffmpeg.exe
		// and ...\Gyan.FFmpeg_*\bin\ffmpeg.exe
		for _, pattern := range []string{
			filepath.Join(local, "Microsoft", "WinGet", "Packages", "Gyan.FFmpeg_*", "ffmpeg-*", "bin", "ffmpeg.exe"),
			filepath.Join(local, "Microsoft", "WinGet", "Packages", "Gyan.FFmpeg_*", "bin", "ffmpeg.exe"),
		} {
			if matches, _ := filepath.Glob(pattern); matches != nil {
				for _, m := range matches {
					if fileExists(m) {
						return m
					}
				}
			}
		}
		// 5. `where ffmpeg`.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "where", "ffmpeg")
		cmd.SysProcAttr = hideWindowAttr()
		if out, err := cmd.Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if line != "" && fileExists(line) {
					return line
				}
			}
		}
	}
	return ""
}

func resolveFFprobe() string {
	// PATH first.
	if p, err := exec.LookPath("ffprobe"); err == nil {
		return p
	}
	// Sibling of the resolved ffmpeg.
	if ff := FindFFmpeg(); ff != "" {
		dir := filepath.Dir(ff)
		for _, name := range []string{exeName("ffprobe")} {
			if cand := filepath.Join(dir, name); fileExists(cand) {
				return cand
			}
		}
	}
	return ""
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// ---------------------------------------------------------------------------
// Status and self-test
// ---------------------------------------------------------------------------

// FFmpegStatus describes what was found, for the UI to display.
type FFmpegStatus struct {
	FFmpegOK    bool
	FFprobeOK   bool
	FFmpegPath  string
	FFprobePath string
	Version     string // first line of `ffmpeg -version`, "" if unknown
}

// FFmpegStatusCheck resolves ffmpeg/ffprobe and reports what was found.
func FFmpegStatusCheck() FFmpegStatus {
	ff := FindFFmpeg()
	fp := FindFFprobe()
	st := FFmpegStatus{
		FFmpegOK:    ff != "",
		FFprobeOK:   fp != "",
		FFmpegPath:  ff,
		FFprobePath: fp,
	}
	if ff != "" {
		out, _, err := runCapture([]string{ff, "-version"}, nil, 10*time.Second)
		if err == nil {
			if line, _, ok := strings.Cut(string(out), "\n"); ok {
				st.Version = strings.TrimSpace(line)
			} else {
				st.Version = strings.TrimSpace(string(out))
			}
		}
	}
	return st
}

// FFmpegSelfTest checks that ffmpeg can really decode video, not just
// print a version string: it generates a 1-second test video with ffmpeg
// (fragmented MP4, written to stdout — no temp file) and extracts one
// frame from it through image2pipe. It returns (ok, message), mirroring
// Python's ffmpeg_self_test().
func FFmpegSelfTest() (bool, string) {
	ff := FindFFmpeg()
	if ff == "" {
		return false, "找不到 ffmpeg"
	}
	// Step 1: generate a 1s test video, MP4 bytes to stdout.
	mp4, stderr, err := runCapture([]string{
		ff, "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=duration=1:size=320x180:rate=10",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-f", "mp4", "-movflags", "frag_keyframe+empty_moov", "-",
	}, nil, 30*time.Second)
	if err != nil || len(mp4) == 0 {
		return false, "ffmpeg 無法產生測試影片：" + lastErrText(stderr, err)
	}
	// Step 2: extract one frame from those bytes via image2pipe.
	jpg, stderr2, err2 := runCapture([]string{
		ff, "-y", "-v", "error",
		"-i", "pipe:0",
		"-vframes", "1", "-f", "image2pipe", "-vcodec", "mjpeg", "-",
	}, mp4, 30*time.Second)
	if err2 != nil || len(jpg) == 0 {
		return false, "ffmpeg 無法從影片抽格：" + lastErrText(stderr2, err2)
	}
	return true, "ffmpeg 自我檢測通過：可以產生和解碼影片"
}
