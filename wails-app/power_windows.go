//go:build windows

package main

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
)

// Keep-awake / sleep support (v2.5). During a scan or a batch move the
// system must not sleep halfway; after the batch the user chooses
// "stay awake" (release back to the normal idle power plan), "sleep"
// (suspend after a cancellable countdown), or "do nothing" (no power
// management at all). See app.go for the policy; this file is only the
// Win32 calls, via syscall/NewLazyDLL like the rest of the app
// (design.md §10.1: no CGO).

const (
	esContinuous     = 0x80000000 // ES_CONTINUOUS
	esSystemRequired = 0x00000001 // ES_SYSTEM_REQUIRED
)

var (
	powerKernel32               = syscall.NewLazyDLL("kernel32.dll")
	procSetThreadExecutionState = powerKernel32.NewProc("SetThreadExecutionState")
	powrprof                    = syscall.NewLazyDLL("powrprof.dll")
	procSetSuspendState         = powrprof.NewProc("SetSuspendState")
)

// powerGuard holds ES_CONTINUOUS|ES_SYSTEM_REQUIRED on a dedicated OS
// thread. SetThreadExecutionState is per-thread state: the request
// lives only as long as the calling thread keeps it, so acquire and
// release must happen on the same locked thread, which then stays
// parked until release. Releasing (ES_CONTINUOUS alone) hands control
// back to the system's idle power plan.
type powerGuard struct {
	releaseOnce sync.Once
	releaseCh   chan struct{}
	doneCh      chan struct{}
}

// acquirePowerGuard prevents system sleep until Release is called.
// A failure (missing DLL/proc, call rejected) is returned with the
// Win32 error; the caller records it and keeps scanning — a power
// failure must never block the analysis itself.
func acquirePowerGuard() (*powerGuard, error) {
	if err := procSetThreadExecutionState.Find(); err != nil {
		return nil, fmt.Errorf("kernel32.dll SetThreadExecutionState 載入失敗：%v", err)
	}
	g := &powerGuard{releaseCh: make(chan struct{}), doneCh: make(chan struct{})}
	acquired := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(g.doneCh)
		r, _, errno := procSetThreadExecutionState.Call(esContinuous | esSystemRequired)
		if r == 0 {
			acquired <- fmt.Errorf("SetThreadExecutionState 失敗（Win32 error %d）", errno)
			return
		}
		acquired <- nil
		<-g.releaseCh
		// ES_CONTINUOUS alone clears the request: back to idle policy.
		procSetThreadExecutionState.Call(esContinuous)
	}()
	if err := <-acquired; err != nil {
		return nil, err
	}
	return g, nil
}

// Release drops the keep-awake request and waits for the guard thread
// to hand control back to the idle power plan. Safe to call twice.
func (g *powerGuard) Release() {
	if g == nil {
		return
	}
	g.releaseOnce.Do(func() {
		close(g.releaseCh)
		<-g.doneCh
	})
}

// suspendSystem puts the machine to sleep (S3/modern standby, not
// hibernate) via powrprof SetSuspendState(FALSE, FALSE, FALSE):
// not hibernate, not forced (apps may veto), wake events enabled.
// The keep-awake guard must be released first or the request would
// fight the suspend.
func suspendSystem() error {
	if err := procSetSuspendState.Find(); err != nil {
		return fmt.Errorf("powrprof.dll SetSuspendState 載入失敗：%v", err)
	}
	r, _, errno := procSetSuspendState.Call(0, 0, 0)
	if r == 0 {
		return fmt.Errorf("SetSuspendState 失敗（Win32 error %d）", errno)
	}
	return nil
}
