//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"runtime"
)

// hideWindow is a no-op outside Windows.
func hideWindow(cmd *exec.Cmd) {}

// openWithDefaultApp opens a file with its default app (dev-platform
// fallback; the shipped app targets Windows).
func openWithDefaultApp(path string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", path)
	} else {
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

// openInExplorer opens a folder with the system file manager.
func openInExplorer(path string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", path)
	} else {
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

// launchVisiblePowerShell is Windows-only; ffmpeg install on other
// platforms is out of scope for this app.
func launchVisiblePowerShell(args ...string) error {
	return fmt.Errorf("安裝 ffmpeg 僅支援 Windows")
}
