package engine

import (
	"sync"
	"sync/atomic"
	"time"
)

// EcoController makes eco (省資源) mode switchable DURING a scan
// (v3.1.1). Previously Eco was read once at scan start to size the
// worker pools, so toggling the checkbox mid-scan did nothing and the
// CPU stayed saturated. Now pools always spawn at full size and every
// job passes through a gate whose concurrency limit follows the
// controller: eco on → at most ecoLimit jobs run at once (the rest
// wait, holding their job — nothing is dropped or reprocessed);
// eco off → full limit restored immediately.
type EcoController struct {
	eco   atomic.Bool
	mu    sync.Mutex
	gates []*ecoGate
}

// NewEcoController creates a controller with the initial eco state.
func NewEcoController(eco bool) *EcoController {
	c := &EcoController{}
	c.eco.Store(eco)
	return c
}

// Eco reports the current mode.
func (c *EcoController) Eco() bool { return c != nil && c.eco.Load() }

// SetEco switches mode immediately; running jobs finish, queued jobs
// converge to the new limit within one job completion.
func (c *EcoController) SetEco(eco bool) {
	if c == nil {
		return
	}
	c.eco.Store(eco)
	c.mu.Lock()
	gates := append([]*ecoGate(nil), c.gates...)
	c.mu.Unlock()
	for _, g := range gates {
		g.apply(eco)
	}
}

// gate registers a pool limit pair (full-speed limit, eco limit).
func (c *EcoController) gate(full, ecoLimit int) *ecoGate {
	g := &ecoGate{full: full, ecoLimit: ecoLimit}
	g.apply(c.Eco())
	if c != nil {
		c.mu.Lock()
		c.gates = append(c.gates, g)
		c.mu.Unlock()
	}
	return g
}

// ecoGate is a dynamically-resizable semaphore. Polling with a short
// sleep keeps stop handling trivial and costs nothing measurable next
// to per-file decode/ffmpeg work.
type ecoGate struct {
	full     int
	ecoLimit int
	limit    atomic.Int32
	inUse    atomic.Int32
}

func (g *ecoGate) apply(eco bool) {
	lim := g.full
	if eco && g.ecoLimit < lim {
		lim = g.ecoLimit
	}
	if lim < 1 {
		lim = 1
	}
	g.limit.Store(int32(lim))
}

// acquire blocks until a slot is free or stop closes. Returns false
// when stopped (caller must not run the job).
func (g *ecoGate) acquire(stop <-chan struct{}) bool {
	if g == nil {
		return true
	}
	for {
		lim := g.limit.Load()
		cur := g.inUse.Load()
		if cur < lim && g.inUse.CompareAndSwap(cur, cur+1) {
			return true
		}
		if stop != nil {
			select {
			case <-stop:
				return false
			case <-time.After(5 * time.Millisecond):
			}
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func (g *ecoGate) release() {
	if g != nil {
		g.inUse.Add(-1)
	}
}
