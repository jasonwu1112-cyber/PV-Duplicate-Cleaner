//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

// hideWindow makes a child process run without a CMD window.
// Used for every ffmpeg/ffprobe call and for rundll32/explorer helpers.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

var (
	shell32       = syscall.NewLazyDLL("shell32.dll")
	shellExecuteW = shell32.NewProc("ShellExecuteW")
)

// shellOpen opens path via ShellExecuteW ("open" verb, SW_SHOWNORMAL).
// v3.1.5 fix: the old rundll32 url.dll,FileProtocolHandler route failed
// silently for local paths with spaces/Chinese (Start() succeeded,
// rundll32 then exited without opening anything, so the 開啟 button
// looked dead for both photos and videos). ShellExecuteW takes the
// path as a wide string — no quoting/escaping issues — and returns an
// error code we can surface to the UI instead of swallowing it.
func shellOpen(path string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	r, _, _ := shellExecuteW.Call(0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		0, 0, 1 /* SW_SHOWNORMAL */)
	if r <= 32 {
		return fmt.Errorf("開啟失敗（ShellExecute 代碼 %d）：%s", r, path)
	}
	return nil
}

// openWithDefaultApp opens a file with its registered default app.
func openWithDefaultApp(path string) error { return shellOpen(path) }

// openInExplorer opens a folder in Windows Explorer (same ShellExecute
// route; SW_SHOWNORMAL avoids the v2.0.7 invisible-window bug).
func openInExplorer(path string) error { return shellOpen(path) }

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
