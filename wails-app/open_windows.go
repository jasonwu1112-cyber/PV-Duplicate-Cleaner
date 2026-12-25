//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
)

// hideWindow makes a child process run without a CMD window.
// Used for every ffmpeg/ffprobe call and for rundll32/explorer helpers.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// openWithDefaultApp opens a file with its registered default app
// (rundll32 url.dll,FileProtocolHandler). No HideWindow: SW_HIDE would
// be inherited by the opened app's window (v2.0.7 bug: the review
// folder opened invisibly and the button looked dead). rundll32 and
// explorer.exe are GUI processes; neither shows a console window.
func openWithDefaultApp(path string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	return cmd.Start()
}

// openInExplorer opens a folder in Windows Explorer. Must NOT use
// HideWindow — Explorer inherits SW_HIDE and opens an invisible
// window (v2.0.7 "開啟待刪除資料夾沒有反應" bug).
func openInExplorer(path string) error {
	cmd := exec.Command("explorer.exe", path)
	return cmd.Start()
}

// launchVisiblePowerShell opens a VISIBLE PowerShell window and returns
// immediately. It goes through `cmd /c start` on purpose: spawning
// powershell.exe directly from Go connects the child's stdio to the
// null device (Go's default when Stdout/Stderr are nil), so even with
// CREATE_NEW_CONSOLE the Terminal window stays black and no output
// ever renders (v2.0 and v2.0.2 bug on the user's NPU machine: the
// install window was completely black both times). `start` creates
// the new console itself and gives PowerShell proper console handles.
// The cmd.exe launcher itself is hidden and exits at once.
func launchVisiblePowerShell(args ...string) error {
	startArgs := append([]string{"/c", "start", "Install ffmpeg", "powershell.exe"}, args...)
	cmd := exec.Command("cmd.exe", startArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("無法開啟 PowerShell：%v", err)
	}
	return nil
}
