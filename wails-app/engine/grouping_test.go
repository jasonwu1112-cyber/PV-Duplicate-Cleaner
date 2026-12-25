package engine

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// syntheticPhoto builds a photo with random hashes/signatures only (no
// real image), mirroring the retained feature footprint of a loaded
// photo: 7 variants, each with a 64x64 byte Small signature.
func syntheticPhoto(rng *rand.Rand, path string) *Photo {
	p := &Photo{Path: path, MD5: fmt.Sprintf("md5-%s", path), Size: 1000, Width: 4000, Height: 3000, Ext: ".jpg"}
	for v := 0; v < 7; v++ {
		var pv PhotoVariant
		pv.PHash = rng.Uint64()
		pv.DHash = rng.Uint64()
		pv.AHash = rng.Uint64()
		for i := range pv.Color {
			pv.Color[i] = rng.Float64()
		}
		pv.Small = make([]byte, 64*64)
		rng.Read(pv.Small)
		p.Variants = append(p.Variants, pv)
	}
	return p
}

// TestGroupingLargeLibrary is the v2.6 regression test for the
// "stuck at 100%" stall: 3349 photos (the size from the field report)
// must group in well under 10 seconds. Before the hash pre-filter this
// was ~5.6M ClassifyPhoto calls each doing 49 variant pairs of
// colour+4096-cell pixel diffs, single-threaded with no progress.
func TestGroupingLargeLibrary(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	const n = 3349
	photos := make([]*Photo, 0, n)
	for i := 0; i < n; i++ {
		photos = append(photos, syntheticPhoto(rng, fmt.Sprintf("IMG_%04d.jpg", i)))
	}
	// Plant 10 exact-feature duplicates of the first 10 photos (different
	// path/MD5, identical variants) — these must form 10 groups.
	for i := 0; i < 10; i++ {
		dup := *photos[i]
		dup.Path = fmt.Sprintf("IMG_%04d_copy.jpg", i)
		dup.MD5 = fmt.Sprintf("md5-copy-%d", i)
		photos[n-10+i] = &dup
	}
	// Retained-memory sanity: Small must be bytes, not float64.
	if got := len(photos[0].Variants[0].Small); got != 4096 {
		t.Fatalf("Small len = %d, want 4096 bytes", got)
	}
	retainedMB := float64(n*7*4096) / (1024 * 1024)
	t.Logf("retained Small signatures for %d photos: %.1f MB (was ~%.0f MB as float64)",
		n, retainedMB, retainedMB*8)

	var lastDone, lastTotal, progressCalls int
	start := time.Now()
	groups, _ := groupPhotos(photos, 97, nil, func(done, total int) {
		lastDone, lastTotal = done, total
		progressCalls++
	}, nil)
	elapsed := time.Since(start)
	t.Logf("groupPhotos(%d photos) took %v, %d groups, %d progress calls", n, elapsed, len(groups), progressCalls)
	if elapsed > 10*time.Second {
		t.Errorf("grouping %d photos took %v, want < 10s", n, elapsed)
	}
	if len(groups) != 10 {
		t.Errorf("groups = %d, want 10 planted duplicate groups", len(groups))
	}
	if progressCalls == 0 || lastDone != n || lastTotal != n {
		t.Errorf("progress calls=%d last=%d/%d, want final %d/%d", progressCalls, lastDone, lastTotal, n, n)
	}
}

// TestClassifyPrefilterExactness guards the hash pre-filter gate: the
// p<=5 && ah<=6 duplicate path must still fire when d > 14 (a naive
// "d > 14 means none" gate would change classification here).
func TestClassifyPrefilterExactness(t *testing.T) {
	mk := func(p, d, ah uint64) *Photo {
		small := make([]byte, 64*64)
		for i := range small {
			small[i] = 128
		}
		return &Photo{Path: "x.jpg", MD5: fmt.Sprintf("m-%d-%d-%d", p, d, ah),
			Variants: []PhotoVariant{{PHash: p, DHash: d, AHash: ah, Small: small}}}
	}
	a := mk(0, 0, 0)
	// p=3 bits, d=20 bits, ah=3 bits, identical colour/pixels.
	b := mk(0b111, (1<<20)-1, 0b111)
	if tier, _, _ := ClassifyPhoto(a, b); tier != TierDuplicate {
		t.Errorf("p<=5,ah<=6,d>14 tier = %q, want duplicate", tier)
	}
	// p far apart: must be none without pixel work.
	c := mk((1<<20)-1, 0, 0)
	if tier, _, sim := ClassifyPhoto(a, c); tier != TierNone || sim != 0 {
		t.Errorf("p>10 tier = %q sim=%v, want none/0", tier, sim)
	}
}

// TestGroupingStopReturnsPartial: closing stop during grouping returns
// promptly with the groups formed so far instead of running to the end.
func TestGroupingStopReturnsPartial(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	photos := make([]*Photo, 0, 2000)
	for i := 0; i < 2000; i++ {
		photos = append(photos, syntheticPhoto(rng, fmt.Sprintf("P%04d.jpg", i)))
	}
	stop := make(chan struct{})
	close(stop)
	start := time.Now()
	groups, _ := groupPhotos(photos, 97, stop, nil, nil)
	if time.Since(start) > 5*time.Second {
		t.Errorf("stopped grouping took %v, want prompt return", time.Since(start))
	}
	if len(groups) != 0 {
		t.Errorf("groups = %d, want 0 (stopped before any grouping)", len(groups))
	}
}
