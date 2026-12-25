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
// (checkpointBatch) behind a magic header, gzip BestCompression.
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
func (c *scanCache) lookupPhoto(path string, size, modTime int64) (*Photo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total++
	cp, ok := c.photos[path]
	if !ok || cp.Size != size || cp.ModTime != modTime {
		return nil, false
	}
	c.hits++
	return cp.toPhoto(), true
}

func (c *scanCache) storePhoto(p *Photo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.photos[p.Path] = p.toCheckpoint()
	c.dirty = true
}

// lookupVideo returns the cached video (frames already extracted) when
// path+size+mtime all match.
func (c *scanCache) lookupVideo(path string, size, modTime int64) (*Video, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total++
	cv, ok := c.videos[path]
	if !ok || cv.Size != size || cv.ModTime != modTime {
		return nil, false
	}
	c.hits++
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
	c.mu.Lock()
	defer c.mu.Unlock()
	c.videos[v.Path] = v.toCheckpoint()
	c.dirty = true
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
	gz, _ := gzip.NewWriterLevel(bw, gzip.BestCompression)
	encErr := encodeCheckpointBatch(gz, batch)
	gzErr := gz.Close()
	flushErr := bw.Flush()
	closeErr := f.Close()
	if encErr != nil || gzErr != nil || flushErr != nil || closeErr != nil {
		os.Remove(tmp)
		return encErr
	}
	return os.Rename(tmp, c.path)
}

// ClearCacheFile removes the cache file (missing file is not an error).
func ClearCacheFile(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
