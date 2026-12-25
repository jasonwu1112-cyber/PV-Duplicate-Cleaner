//go:build !windows

package engine

import "syscall"

// hideWindowAttr is a no-op off Windows: there is no console window to
// hide, and syscall.SysProcAttr has no HideWindow field there.
func hideWindowAttr() *syscall.SysProcAttr {
	return nil
}
