// install-ffmpeg: standalone fallback installer for PV Duplicate Cleaner.
//
// The app itself can download ffmpeg automatically (bin/ beside the exe);
// this tool is the manual backup for when that fails or the user prefers
// to install first. Behaviour matches the in-app installer: two download
// sources (gyan.dev essentials, then BtbN win64 gpl), 3 retries each,
// progress with MB/s, extract ffmpeg.exe + ffprobe.exe into bin/ beside
// this exe, delete the zip, then verify version and chromaprint muxer
// (needed for partial-clip audio fingerprinting). Zero %TEMP% writes,
// no admin rights, no PowerShell. Replaces install-ffmpeg.bat/.ps1
// (2026-12-25, Jason: single exe).
package main

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

var downloadURLs = []string{
	"https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip",
	"https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip",
}

func main() {
	// --license prints the embedded MIT license and exits.
	for _, arg := range os.Args[1:] {
		if arg == "--license" {
			fmt.Print(licenseText)
			return
		}
	}

	fmt.Println("PV Duplicate Cleaner — ffmpeg 安裝器（備援）")
	fmt.Println("正常情況 App 內會自動安裝；此工具供自動安裝失敗時手動使用。")
	fmt.Println()

	exe, err := os.Executable()
	if err != nil {
		fail("無法取得程式位置：%v", err)
	}
	binDir := filepath.Join(filepath.Dir(exe), "bin")
	ffmpeg := filepath.Join(binDir, "ffmpeg.exe")

	if fileExists(ffmpeg) && fileExists(filepath.Join(binDir, "ffprobe.exe")) {
		fmt.Println("bin 資料夾已有 ffmpeg，先驗證：")
		if verify(ffmpeg) {
			done("ffmpeg 已安裝且可用，不需重裝。回 App 按「自我檢測」確認即可。")
			return
		}
		fmt.Println("現有 ffmpeg 驗證失敗，重新下載安裝。")
		fmt.Println()
	}

	if err := os.MkdirAll(binDir, 0755); err != nil {
		fail("無法建立 bin 資料夾：%v", err)
	}
	zipPath := filepath.Join(binDir, ".ffmpeg-download.zip")

	var errs []string
	for i, url := range downloadURLs {
		fmt.Printf("來源 %d/%d：%s\n", i+1, len(downloadURLs), url)
		if err := downloadZip(url, zipPath); err != nil {
			errs = append(errs, err.Error())
			fmt.Println("下載失敗，換下一個來源。")
			continue
		}
		fmt.Println("解壓中…")
		err := extractFFmpeg(zipPath, binDir)
		os.Remove(zipPath)
		if err != nil {
			errs = append(errs, err.Error())
			fmt.Println("解壓失敗，換下一個來源。")
			continue
		}
		if verify(ffmpeg) {
			done("ffmpeg 安裝完成。回 App 按「自我檢測」確認，狀態變綠就能分析影片。")
			return
		}
		errs = append(errs, "安裝後驗證失敗")
	}
	fail("自動下載失敗（已試 %d 個來源）：%s\n可改用 winget 手動安裝：winget install Gyan.FFmpeg",
		len(downloadURLs), strings.Join(errs, "；"))
}

// downloadZip retries the same source up to 3 times (transient 503s),
// backing off between attempts — same policy as the in-app installer.
func downloadZip(url, zipPath string) error {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			fmt.Printf("重試 %d/3…\n", attempt)
			time.Sleep(time.Duration(attempt*3) * time.Second)
		}
		if lastErr = downloadZipOnce(url, zipPath); lastErr == nil {
			return nil
		}
		fmt.Println(" ", lastErr)
	}
	return lastErr
}

func downloadZipOnce(url, zipPath string) error {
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
	var doneBytes int64
	start := time.Now()
	lastPrint := time.Time{}
	buf := make([]byte, 256*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(zipPath)
				return fmt.Errorf("寫入下載檔失敗：%v", werr)
			}
			doneBytes += int64(n)
			if time.Since(lastPrint) >= 500*time.Millisecond {
				lastPrint = time.Now()
				speed := float64(doneBytes) / time.Since(start).Seconds() / (1024 * 1024)
				if total > 0 {
					fmt.Printf("\r下載中 %d%%（%.1f / %.1f MB，%.1f MB/s）   ",
						doneBytes*100/total, float64(doneBytes)/(1024*1024),
						float64(total)/(1024*1024), speed)
				} else {
					fmt.Printf("\r下載中 %.1f MB（%.1f MB/s）   ",
						float64(doneBytes)/(1024*1024), speed)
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
	fmt.Printf("\r下載完成（%.1f MB）                    \n", float64(doneBytes)/(1024*1024))
	return nil
}

// extractFFmpeg pulls bin/ffmpeg.exe and bin/ffprobe.exe out of the zip
// into binDir. Both must be present; on failure partial outputs are
// removed (fail-closed, same as the in-app installer).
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
			removePartial(binDir)
			return fmt.Errorf("解壓失敗：%v", err)
		}
		out, err := os.Create(filepath.Join(binDir, base))
		if err != nil {
			rc.Close()
			removePartial(binDir)
			return fmt.Errorf("無法寫入 %s：%v", base, err)
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			removePartial(binDir)
			return fmt.Errorf("寫入 %s 失敗", base)
		}
		found[base] = true
	}
	if !found["ffmpeg.exe"] || !found["ffprobe.exe"] {
		removePartial(binDir)
		return fmt.Errorf("下載檔裡找不到 ffmpeg.exe / ffprobe.exe")
	}
	return nil
}

func removePartial(binDir string) {
	os.Remove(filepath.Join(binDir, "ffmpeg.exe"))
	os.Remove(filepath.Join(binDir, "ffprobe.exe"))
}

// verify runs ffmpeg -version and checks the chromaprint muxer exists
// (partial-clip detection uses it; without it the app falls back to
// visual-only matching, which is reported, not fatal).
func verify(ffmpeg string) bool {
	out, err := exec.Command(ffmpeg, "-version").Output()
	if err != nil {
		fmt.Println("驗證失敗：ffmpeg -version 無法執行：", err)
		return false
	}
	first := strings.SplitN(string(out), "\n", 2)[0]
	fmt.Println("版本：", strings.TrimSpace(first))

	muxers, err := exec.Command(ffmpeg, "-hide_banner", "-muxers").Output()
	if err == nil && strings.Contains(string(muxers), "chromaprint") {
		fmt.Println("chromaprint：有（片段偵測音訊指紋可用）")
	} else {
		fmt.Println("chromaprint：無（片段偵測將改用視覺比對備援，其餘功能不受影響）")
	}
	return true
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func done(msg string) {
	fmt.Println()
	fmt.Println(msg)
	pause()
}

func fail(format string, args ...any) {
	fmt.Println()
	fmt.Println("錯誤：", fmt.Sprintf(format, args...))
	pause()
	os.Exit(1)
}

// pause keeps the console open on double-click so the result is readable.
func pause() {
	fmt.Print("\n按 Enter 關閉…")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
