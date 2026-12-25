package engine

// ---------------------------------------------------------------------------
// Hash cache (v2.8): incremental scanning
//
// Decoded photo features and extracted video frame hashes are cached in
// one file beside the exe (never %TEMP%, never inside the scanned
// folder), keyed by absolute path and validated by file size + mtime.
// A hit skips decode/extraction entirely, so re-scanning the same
// library drops from minutes to seconds. A changed size or mtime
// invalidates that entry; a corrupt or version-mismatched cache file
// is discarded and rebuilt; cache write failures never block a scan.
//
// The on-disk payload reuses the checkpoint binary codec
// (checkpointBatch) behind a magic header, gzip compressed.
// Codec v5 stores Small as 32x32 4-bit (512B/variant) and Color as
// raw bytes, so a 3349-photo cache is single-digit MB (v3.1.2;
// v3.1.1 wrote 75MB with full 64x64 signatures at BestSpeed).
// ---------------------------------------------------------------------------

import (
	"bufio"
	"compress/gzip"
	"os"
	"path/filepath"
	"sync"
)

const cacheMagic = "PVCACHE4\n" // v3.1.4 codec v6 (clip samples); old cache rebuilds once

type scanCache struct {
	path    string
	mu      sync.Mutex
	photos  map[string]checkpointPhoto
	videos  map[string]checkpointVideo
	hits    int
	total   int
	dirty   bool
	rebuilt bool // an old-format/corrupt cache file was discarded
}

// openScanCache loads the cache at path. Any problem (missing, corrupt,
// wrong version) yields an empty cache, never an error: the scan must
// proceed and the cache rebuilds itself.
func openScanCache(path string) *scanCache {
	c := &scanCache{
		path:   path,
		photos: map[string]checkpointPhoto{},
		videos: map[string]checkpointVideo{},
	}
	f, err := os.Open(path)
	if err != nil {
		return c
	}
	defer f.Close()
	br := bufio.NewReader(f)
	magic := make([]byte, len(cacheMagic))
	if _, err := br.Read(magic); err != nil || string(magic) != cacheMagic {
		c.rebuilt = true // old codec (e.g. v3.1.1 75MB cache): rescan rebuilds slim
		return c
	}
	gz, err := gzip.NewReader(br)
	if err != nil {
		return c
	}
	defer gz.Close()
	batch, err := decodeCheckpointBatch(bufio.NewReader(gz))
	if err != nil {
		return c
	}
	for _, p := range batch.Photos {
		c.photos[p.Path] = p
	}
	for _, v := range batch.Videos {
		c.videos[v.Path] = v
	}
	return c
}

// lookupPhoto returns the cached photo when path+size+mtime all match.
// The feature copy (toPhoto, ~28KB of Small signatures) happens
// outside the mutex (v3.2): parallel photo workers previously
// serialised on it. Stored entries are never mutated in place
// (store replaces the whole entry), so the grabbed value stays valid.
func (c *scanCache) lookupPhoto(path string, size, modTime int64) (*Photo, bool) {
	c.mu.Lock()
	c.total++
	cp, ok := c.photos[path]
	if !ok || cp.Size != size || cp.ModTime != modTime {
		c.mu.Unlock()
		return nil, false
	}
	c.hits++
	c.mu.Unlock()
	return cp.toPhoto(), true
}

func (c *scanCache) storePhoto(p *Photo) {
	cp := p.toCheckpoint() // copy outside the mutex (v3.2)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.photos[p.Path] = cp
	c.dirty = true
}

// lookupVideo returns the cached video (frames already extracted) when
// path+size+mtime all match.
func (c *scanCache) lookupVideo(path string, size, modTime int64) (*Video, bool) {
	c.mu.Lock()
	c.total++
	cv, ok := c.videos[path]
	if !ok || cv.Size != size || cv.ModTime != modTime {
		c.mu.Unlock()
		return nil, false
	}
	c.hits++
	c.mu.Unlock()
	v := cv.toVideo()
	v.fromCache = true
	return v, true
}

// storeVideo caches a video only when extraction actually ran (frames
// present, or a recorded extraction error). MD5-duplicate videos that
// skipped extraction are not cached: if the original later disappears,
// a cached frameless copy would look like an extraction failure.
func (c *scanCache) storeVideo(v *Video) {
	if len(v.FrameHashes) == 0 && v.FrameError == "" && !v.AudioChecked && !v.ClipChecked {
		return
	}
	cv := v.toCheckpoint() // copy outside the mutex (v3.2)
	c.mu.Lock()
	defer c.mu.Unlock()
	// Part 3 stores every checked video twice (Phase A persist +
	// scan-end persist); an unchanged entry must not re-dirty the
	// cache and force a second full rewrite (v3.2).
	if old, ok := c.videos[v.Path]; ok && equalCheckpointVideo(old, cv) {
		return
	}
	c.videos[v.Path] = cv
	c.dirty = true
}

// equalCheckpointVideo reports whether two cached video entries are
// field-identical (slices element-wise).
func equalCheckpointVideo(a, b checkpointVideo) bool {
	if a.Path != b.Path || a.MD5 != b.MD5 || a.Blake3 != b.Blake3 ||
		a.AudioChecked != b.AudioChecked || a.ClipChecked != b.ClipChecked ||
		a.Size != b.Size || a.Ext != b.Ext || a.Duration != b.Duration ||
		a.Width != b.Width || a.Height != b.Height || a.Codec != b.Codec ||
		a.Creation != b.Creation || a.Date != b.Date ||
		a.DateSource != b.DateSource || a.FrameError != b.FrameError ||
		a.ModTime != b.ModTime {
		return false
	}
	if len(a.AudioFP) != len(b.AudioFP) || len(a.ClipSamples) != len(b.ClipSamples) ||
		len(a.FrameHashes) != len(b.FrameHashes) {
		return false
	}
	for i := range a.AudioFP {
		if a.AudioFP[i] != b.AudioFP[i] {
			return false
		}
	}
	for i := range a.ClipSamples {
		if a.ClipSamples[i] != b.ClipSamples[i] {
			return false
		}
	}
	for i := range a.FrameHashes {
		if a.FrameHashes[i] != b.FrameHashes[i] {
			return false
		}
	}
	return true
}

func (c *scanCache) stats() (hits, total int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.total
}

// save persists the merged cache atomically (write-then-rename beside
// the exe). Failures are returned but callers treat them as non-fatal.
func (c *scanCache) save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return nil
	}
	batch := checkpointBatch{}
	for _, p := range c.photos {
		batch.Photos = append(batch.Photos, p)
	}
	for _, v := range c.videos {
		batch.Videos = append(batch.Videos, v)
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(f)
	if _, err := bw.WriteString(cacheMagic); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	// DefaultCompression, not BestCompression (v3.2): measured on
	// 3349 smooth signatures, BestCompression encode took 4.03s vs
	// 0.87s at Default for +0.36% file size — and the cache is saved
	// mid-scan (Part 3 Phase A persist) as well as at scan end.
	gz, _ := gzip.NewWriterLevel(bw, gzip.DefaultCompression)
	// Buffer between the codec and gzip (v3.2): the codec writes
	// thousands of tiny uvarints, and feeding them straight into the
	// compressor was the dominant cost of saving a large cache.
	enc := bufio.NewWriter(gz)
	encErr := encodeCheckpointBatch(enc, batch)
	if encErr == nil {
		encErr = enc.Flush()
	}
	gzErr := gz.Close()
	flushErr := bw.Flush()
	closeErr := f.Close()
	if encErr != nil || gzErr != nil || flushErr != nil || closeErr != nil {
		os.Remove(tmp)
		return encErr
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return err
	}
	c.dirty = false // a second save with no changes is a no-op (v3.2)
	return nil
}

// ClearCacheFile removes the cache file (missing file is not an error).
func ClearCacheFile(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
