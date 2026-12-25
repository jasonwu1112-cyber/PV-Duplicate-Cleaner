package engine

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Toggling eco mid-flight must converge concurrency to the eco limit,
// and toggling back must restore full concurrency — no job lost.
func TestEcoGateDynamicLimit(t *testing.T) {
	ctl := NewEcoController(false)
	gate := ctl.gate(8, 2)
	var cur, peakFull, peakEco, done atomic.Int32
	var phase atomic.Int32 // 0 full, 1 eco, 2 full again
	run := func(n int) {
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if !gate.acquire(nil) {
					return
				}
				c := cur.Add(1)
				for {
					p := &peakFull
					if phase.Load() == 1 {
						p = &peakEco
					}
					old := p.Load()
					if c <= old || p.CompareAndSwap(old, c) {
						break
					}
				}
				time.Sleep(30 * time.Millisecond)
				cur.Add(-1)
				gate.release()
				done.Add(1)
			}()
		}
		wg.Wait()
	}
	run(16)
	if peakFull.Load() <= 2 {
		t.Fatalf("full mode peak = %d, want > 2", peakFull.Load())
	}
	phase.Store(1)
	ctl.SetEco(true)
	run(16)
	if peakEco.Load() > 2 {
		t.Fatalf("eco mode peak = %d, want <= 2", peakEco.Load())
	}
	phase.Store(2)
	ctl.SetEco(false)
	peakFull.Store(0)
	run(16)
	if peakFull.Load() <= 2 {
		t.Fatalf("restored full peak = %d, want > 2", peakFull.Load())
	}
	if done.Load() != 48 {
		t.Fatalf("done = %d, want 48 (no job lost)", done.Load())
	}
}

// Switching while jobs are queued: queued jobs wait for the eco limit,
// then all complete after switching back.
func TestEcoGateSwitchWhileQueued(t *testing.T) {
	ctl := NewEcoController(true)
	gate := ctl.gate(6, 1)
	var cur, peak, done atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !gate.acquire(nil) {
				return
			}
			c := cur.Add(1)
			for {
				old := peak.Load()
				if c <= old || peak.CompareAndSwap(old, c) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			cur.Add(-1)
			gate.release()
			done.Add(1)
		}()
	}
	time.Sleep(50 * time.Millisecond) // some done, rest queued at limit 1
	if peak.Load() > 1 {
		t.Fatalf("eco peak before switch = %d, want <= 1", peak.Load())
	}
	ctl.SetEco(false)
	wg.Wait()
	if done.Load() != 12 {
		t.Fatalf("done = %d, want 12", done.Load())
	}
}

// acquire must unblock on stop instead of hanging queued workers.
func TestEcoGateStopUnblocks(t *testing.T) {
	ctl := NewEcoController(true)
	gate := ctl.gate(4, 1)
	if !gate.acquire(nil) {
		t.Fatal("first acquire failed")
	}
	stop := make(chan struct{})
	got := make(chan bool, 1)
	go func() { got <- gate.acquire(stop) }()
	time.Sleep(30 * time.Millisecond)
	close(stop)
	select {
	case ok := <-got:
		if ok {
			t.Fatal("acquire succeeded despite stop")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("acquire hung after stop")
	}
	gate.release()
}
