package engine

import (
	"math/rand"
	"testing"
	"time"
)

// Synthetic 554-video Part 3 Phase B estimate (v3.1.4 measurement).
func TestBench554PairPrune(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	fps := make([][]uint32, 554)
	for i := range fps {
		fps[i] = make([]uint32, 485) // ~60s audio
		for j := range fps[i] {
			fps[i][j] = r.Uint32()
		}
	}
	start := time.Now()
	cand := 0
	for a := 0; a < 554; a++ {
		for b := 0; b < 554; b++ {
			if a != b && fingerprintCandidate(fps[a], fps[b]) {
				cand++
			}
		}
	}
	t.Logf("554x553 prune pairs: %v, candidates=%d", time.Since(start), cand)
}
