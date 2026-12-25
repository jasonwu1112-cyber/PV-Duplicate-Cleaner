//go:build windows

package engine

import "syscall"

// belowNormalPriorityClass: ffmpeg/ffprobe children run below normal so
// a full-load scan saturates idle CPU without starving the UI. The app
// process itself stays NORMAL priority (v3.1.3: lowering the whole
// process also lowered the UI thread, and with every core busy the
// window — including the Stop button — stopped responding).
const belowNormalPriorityClass = 0x00004000

// hideWindowAttr makes child processes (ffmpeg/ffprobe) run without a
// flashing CMD window on Windows, at below-normal priority.
func hideWindowAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: belowNormalPriorityClass,
	}
}
