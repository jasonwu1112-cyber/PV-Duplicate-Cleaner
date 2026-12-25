package engine

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestBatchCount pins the batching thresholds: >5000 files → 3 batches,
// >20000 → 5 batches, otherwise a single pass.
func TestBatchCount(t *testing.T) {
	for _, tc := range []struct{ total, want int }{
		{0, 1}, {1, 1}, {5000, 1}, {5001, 3}, {20000, 3}, {20001, 5}, {100000, 5},
	} {
		if got := BatchCount(tc.total); got != tc.want {
			t.Errorf("BatchCount(%d) = %d, want %d", tc.total, got, tc.want)
		}
	}
}

// TestPlanBatches checks contiguous, balanced chunks in sorted order.
func TestPlanBatches(t *testing.T) {
	files := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	batches := planBatches(files, 3)
	if len(batches) != 3 {
		t.Fatalf("got %d batches, want 3", len(batches))
	}
	wantSizes := []int{4, 3, 3}
	var joined []string
	for i, b := range batches {
		if len(b) != wantSizes[i] {
			t.Errorf("batch %d size = %d, want %d", i, len(b), wantSizes[i])
		}
		joined = append(joined, b...)
	}
	for i := range files {
		if joined[i] != files[i] {
			t.Errorf("joined[%d] = %s, want %s (order must be preserved)", i, joined[i], files[i])
		}
	}
	if got := planBatches(files, 50); len(got) != len(files) {
		t.Errorf("planBatches(files, 50) = %d batches, want %d (clamped)", len(got), len(files))
	}
	if got := planBatches(nil, 3); got != nil {
		t.Errorf("planBatches(nil, 3) = %v, want nil", got)
	}
}

// batchedFixture lays out 9 photos whose duplicates sit in different
// batches when forced into 3 batches of 3 (sorted by path):
//
//	batch 1: a_base.png, b_noise.png, c_blocks.png
//	batch 2: d_gradient.png, e_base_q80.jpg, f_real.png
//	batch 3: g_base_small.png, h_exif.jpg, i_base_flip.png
//
// The five base variants (exif_a is also base-derived) must form ONE
// group across all three batches.
func batchedFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	layout := map[string]string{
		"a_base.png":       "base.png",
		"b_noise.png":      "noise.png",
		"c_blocks.png":     "blocks.png",
		"d_gradient.png":   "gradient.png",
		"e_base_q80.jpg":   "base_q80.jpg",
		"f_real.png":       "real_small.png",
		"g_base_small.png": "base_small.png",
		"h_exif.jpg":       "exif_a.jpg",
		"i_base_flip.png":  "base_flip.png",
	}
	for dst, src := range layout {
		copyFile(t, filepath.Join("testdata", "img", src), filepath.Join(dir, dst))
	}
	return dir
}

func checkBatchedResult(t *testing.T, res *ScanResult) {
	t.Helper()
	if res.Summary.Total != 9 || res.Summary.Done != 9 {
		t.Errorf("total/done = %d/%d, want 9/9", res.Summary.Total, res.Summary.Done)
	}
	if res.Summary.Batches != 3 {
		t.Errorf("Batches = %d, want 3", res.Summary.Batches)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("got %d groups, want 1 (cross-batch duplicates must group together)", len(res.Groups))
	}
	if len(res.Groups[0].Candidates) != 4 {
		t.Errorf("got %d candidates, want 4 (5 base variants across 3 batches)", len(res.Groups[0].Candidates))
	}
}

// TestBatchedScanCrossBatchGrouping: duplicates spread over different
// batches still form one group, and BatchProgress fires per batch.
func TestBatchedScanCrossBatchGrouping(t *testing.T) {
	dir := batchedFixture(t)
	var batchCalls [][2]int
	res, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97, IncludeVideo: false, Eco: true,
		ForceBatches:  3,
		BatchProgress: func(cur, n int) { batchCalls = append(batchCalls, [2]int{cur, n}) },
	})
	if err != nil {
		t.Fatalf("ScanFolder: %v", err)
	}
	checkBatchedResult(t, res)
	if len(batchCalls) != 3 || batchCalls[0] != [2]int{1, 3} || batchCalls[2] != [2]int{3, 3} {
		t.Errorf("BatchProgress calls = %v, want [1 3]..[3 3]", batchCalls)
	}
}

// TestCheckpointResume: stop after batch 1, then re-scan the same folder
// — batch 1 must come from the checkpoint (ResumedBatches=1), the result
// must equal a full scan, and the checkpoint must be deleted on success.
func TestCheckpointResume(t *testing.T) {
	dir := batchedFixture(t)
	cpDir := filepath.Join(t.TempDir(), "scan-checkpoint")

	stop := make(chan struct{})
	var once sync.Once
	res, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97, IncludeVideo: false, Eco: true,
		ForceBatches: 3, CheckpointDir: cpDir, Stop: stop,
		BatchProgress: func(cur, n int) {
			if cur == 2 { // batch 1 finished and checkpointed; stop now
				once.Do(func() { close(stop) })
			}
		},
	})
	if err != nil {
		t.Fatalf("first ScanFolder: %v", err)
	}
	if !res.Summary.Stopped {
		t.Fatalf("first scan Stopped = false, want true")
	}
	if _, err := os.Stat(filepath.Join(cpDir, "meta.json")); err != nil {
		t.Fatalf("checkpoint meta missing after stop: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cpDir, "batch-1.ckpt.gz")); err != nil {
		t.Fatalf("checkpoint batch-1 missing after stop: %v", err)
	}

	res2, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97, IncludeVideo: false, Eco: true,
		ForceBatches: 3, CheckpointDir: cpDir,
	})
	if err != nil {
		t.Fatalf("resume ScanFolder: %v", err)
	}
	checkBatchedResult(t, res2)
	if res2.Summary.ResumedBatches != 1 {
		t.Errorf("ResumedBatches = %d, want 1", res2.Summary.ResumedBatches)
	}
	if _, err := os.Stat(cpDir); !os.IsNotExist(err) {
		t.Errorf("checkpoint dir still exists after completed scan (err=%v)", err)
	}
}

// TestCheckpointMismatchDiscarded: a checkpoint from a different file
// list must never be resumed into a new scan.
func TestCheckpointMismatchDiscarded(t *testing.T) {
	dir := batchedFixture(t)
	cpDir := filepath.Join(t.TempDir(), "scan-checkpoint")

	stop := make(chan struct{})
	var once sync.Once
	_, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97, IncludeVideo: false, Eco: true,
		ForceBatches: 3, CheckpointDir: cpDir, Stop: stop,
		BatchProgress: func(cur, n int) {
			if cur == 2 {
				once.Do(func() { close(stop) })
			}
		},
	})
	if err != nil {
		t.Fatalf("first ScanFolder: %v", err)
	}
	// Change the library: the fingerprint no longer matches.
	copyFile(t, filepath.Join("testdata", "img", "noise.png"), filepath.Join(dir, "j_extra.png"))

	res, err := ScanFolder(dir, ScanOptions{
		MinSimilarity: 97, IncludeVideo: false, Eco: true,
		ForceBatches: 3, CheckpointDir: cpDir,
	})
	if err != nil {
		t.Fatalf("second ScanFolder: %v", err)
	}
	if res.Summary.ResumedBatches != 0 {
		t.Errorf("ResumedBatches = %d, want 0 (stale checkpoint must be discarded)", res.Summary.ResumedBatches)
	}
	if res.Summary.Total != 10 || res.Summary.Done != 10 {
		t.Errorf("total/done = %d/%d, want 10/10", res.Summary.Total, res.Summary.Done)
	}
	// Base group (4 candidates) + the added noise copy grouping with
	// b_noise.png (1 candidate).
	if len(res.Groups) != 2 || res.Summary.Candidates != 5 {
		t.Errorf("groups/candidates = %d/%d, want 2/5", len(res.Groups), res.Summary.Candidates)
	}
}
