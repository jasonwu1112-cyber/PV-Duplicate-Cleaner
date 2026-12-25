package engine

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Scan results
// ---------------------------------------------------------------------------

// Item is one file in a group: the kept file or a delete candidate.
type Item struct {
	Path       string
	Resolution string // "WxH"
	Size       int64
	Reason     string
	Similarity float64
	IsVideo    bool
	Date       string // capture time (EXIF or Takeout JSON), "" if none
	DateSource string // "exif", "json", "container" or ""
	MD5        string
	Blake3     string
	ModTime    int64   // file mtime (UnixNano) at scan time (v2.8)
	Reference  bool    // inside a protected reference folder (v2.8)
	Screenshot bool    // v3.1 classification label only
	ClipOffset float64 // partial-clip: seconds into keeper, -1 = n/a
	HasClip    bool
}

// Group is one duplicate group: the file to keep plus its candidates.
// Grouping is representative (each item is compared only against the
// representative of existing groups), never transitive union — same as
// the Python engine.
type Group struct {
	Kind string // "photo" or "video"
	Keep Item
	// ExtraKeeps holds additional reference-folder members: every
	// reference file is a keeper, never a candidate (v2.8).
	ExtraKeeps []Item
	Candidates []Item
	// Key is the ignore-list identity (sorted member MD5 set hash).
	Key string
	// Ignored groups were reviewed and dismissed by the user; they
	// stay hidden until their content changes (v2.8).
	Ignored bool
	// DateConflict: keeper and a candidate both have capture dates
	// and they differ — needs human review, candidates start
	// unchecked (v2.8).
	DateConflict bool
	// Protected: the whole group is inside reference folders, so
	// there is nothing deletable.
	Protected   bool
	PartialClip bool // v3.1: candidates are clips of the keeper; never pre-checked
	SamePlace   bool // v3.1: formed via EXIF time+GPS path
}

// Summary mirrors the Python scan_folder summary dict.
// Summary mirrors the Python scan_folder summary dict.
type Summary struct {
	Total            int
	Candidates       int
	SavedBytes       int64
	VideoSkipped     int
	VideoFailed      int
	VideoFailedFiles []string // basenames, max 5
	VideoFailedError string   // first real ffmpeg error, if any
	Stopped          bool
	Done             int
	// Batches is how many batches the scan was split into (1 for a
	// normal scan, 3 above 5000 files, 5 above 20000). ResumedBatches
	// counts batches restored from a checkpoint instead of re-scanned.
	Batches        int
	ResumedBatches int
	// CacheHits/CacheTotal: files served from the hash cache vs files
	// checked against it (v2.8). IgnoredGroups counts groups hidden
	// by the ignore list; Candidates/SavedBytes exclude them.
	CacheHits       int
	CacheTotal      int
	CacheRebuilt    bool // old-format cache discarded; this scan rebuilt it (v3.1.2)
	IgnoredGroups   int
	ScreenshotCount int
	ScreenshotBytes int64
	BrokenCount     int
	NoAudioClips    int // videos skipped by partial-clip (no audio track)
}

// ScanResult is everything a scan produces.
type ScanResult struct {
	Groups  []Group
	Summary Summary
	// FailedFiles lists full paths of photos that could not be loaded
	// (unreadable, or undecodable, e.g. a HEIC ffmpeg could not decode).
	// They are recorded, never silently skipped.
	FailedFiles []string
	BrokenFiles []BrokenFile // v3.1 report-only
}

// ScanOptions controls a scan.
type ScanOptions struct {
	// MinSimilarity is the minimum similarity for grouping (default 97,
	// like the GUI). 0 means "use the default".
	MinSimilarity float64
	// IncludeVideo enables video scanning (default true when unset?
	// no: the caller sets it explicitly; zero value false means skip).
	IncludeVideo bool
	// VideoOnly scans videos only, skipping photos entirely.
	VideoOnly bool
	// Eco limits concurrent jobs to 2. Otherwise (the default) photos
	// use all CPU cores (capped at 32) and video extraction up to 8,
	// at below-normal process priority so the system stays responsive
	// while the scan saturates idle CPU.
	Eco bool
	// EcoControl, when non-nil, overrides Eco and can be toggled
	// DURING the scan (v3.1.1): pools spawn full-size and a gate
	// limits concurrency, so switching takes effect immediately
	// without interrupting or reprocessing.
	EcoControl *EcoController
	// Stop, when non-nil, is closed to stop the scan. Partial results
	// are returned with Summary.Stopped set; completed batches stay
	// checkpointed so the next scan resumes where this one left off.
	Stop <-chan struct{}
	// Progress is called as (done, total, basename) as files are hashed
	// and as video frames are extracted. It is always called once at the
	// end with (total, total, "").
	Progress func(done, total int, name string)
	// BatchProgress is called at the start of each batch as
	// (current, batches), 1-based. Only meaningful when batches > 1.
	BatchProgress func(current, batches int)
	// PhaseProgress is called during the final grouping phase as
	// (phase, done, total, detail) with phase "grouping" or
	// "partial-clip"; detail names the file currently being worked
	// on (heartbeat, v3.1.3). done/total count the
	// photos+videos already compared against group representatives.
	// Grouping used to be silent, so the UI sat at 100% hashing progress
	// for minutes on large libraries and looked hung (v2.6).
	PhaseProgress func(phase string, done, total int, detail string)
	// CheckpointDir, when non-empty, enables per-batch checkpoints in
	// that folder (beside the exe, never %TEMP%) for multi-batch scans:
	// finished batches survive a stop/crash and are resumed, not
	// re-scanned. A fully completed scan deletes the checkpoint.
	CheckpointDir string
	// ForceBatches overrides the automatic batch count when > 0
	// (tests use it to exercise batching on small libraries).
	ForceBatches int
	// CachePath, when non-empty, enables the hash cache at that file
	// (beside the exe, never %TEMP%): unchanged files (same size +
	// mtime) skip decode/extraction on re-scan (v2.8).
	CachePath string
	// ReferenceDirs are protected folders: files inside are always
	// keepers, never candidates, never moved (v2.8).
	ReferenceDirs []string
	// IgnoreKeys holds group keys (see GroupKey) the user reviewed
	// and dismissed; matching groups are flagged Ignored (v2.8).
	IgnoreKeys map[string]bool
	// PartialClipDisabled turns off v3.1 partial-clip detection
	// (inverted so zero value = enabled, the expert default).
	PartialClipDisabled bool
	// OnClipFeatures, when set, is called right after Part 3 Phase A
	// fingerprinting/sampling so the caller can persist those features
	// to the hash cache immediately (v3.1.4).
	OnClipFeatures func()
}

var PhotoExts = []string{".jpg", ".jpeg", ".jfif", ".png", ".gif", ".bmp", ".webp", ".heic", ".heif", ".tif", ".tiff", ".avif"}

// VideoExts are the video extensions the scanner collects.
var VideoExts = []string{".mp4", ".mov", ".mkv", ".avi", ".webm", ".m4v", ".mpg", ".mpeg", ".wmv", ".3gp", ".ts", ".mts", ".m2ts", ".flv"}

func extSet(exts []string) map[string]bool {
	m := make(map[string]bool, len(exts))
	for _, e := range exts {
		m[e] = true
	}
	return m
}

var photoExtSet = extSet(PhotoExts)
var videoExtSet = extSet(VideoExts)

// ScanFolder scans a folder recursively for duplicate / highly similar
// photos and videos, mirroring the Python GUI's scan_folder.
//
//   - Directories named 待刪除_* are skipped (review folders from earlier
//     runs must not be re-scanned), as is the scan-checkpoint folder.
//   - Large libraries are split into batches (>5000 files → 3,
//     >20000 → 5; see batch.go): each batch is hashed/extracted and
//     checkpointed on its own, memory is released between batches, and
//     grouping runs globally over all batches' features at the end, so
//     cross-batch duplicates group exactly as in a single-pass scan.
//     A stopped/crashed multi-batch scan resumes from its checkpoint.
//   - Photos are hashed in parallel (2 workers in eco mode; otherwise
//     all CPU cores capped at 32, video extraction up to 8, process
//     priority below normal so the desktop stays responsive).
//   - Videos: MD5-identical files are grouped without frame extraction;
//     the rest are extracted in parallel, and progress ticks as each
//     video's frames finish, so the bar moves during extraction instead
//     of stalling at 50%.
//   - When ffmpeg is missing, videos are counted in VideoSkipped.
//   - Videos whose frames cannot be extracted are counted in
//     VideoFailed, listed by basename (max 5), with the first real
//     ffmpeg error in VideoFailedError.
//   - Closing opts.Stop returns the partial groups with Stopped=true;
//     already-finished batches stay checkpointed for resume.
func ScanFolder(folder string, opts ScanOptions) (result *ScanResult, err error) {
	// Panic boundary (v3.0): a decoder panic on one corrupt file must
	// surface as a scan error, never crash the app mid-batch.
	defer func() {
		if r := recover(); r != nil {
			result, err = nil, fmt.Errorf("掃描內部錯誤（已攔截，未損壞檔案）：%v", r)
		}
	}()
	// Keep the UI responsive at full load (v3.1.3): the process stays
	// NORMAL priority (only ffmpeg children run below-normal, see
	// procattr_windows.go) and in-process workers leave cores free
	// for the UI thread / OS, so Stop stays clickable. Lowering the
	// whole process (v3.1.2) starved the window when every core was
	// busy in Part 3.
	if n := runtime.NumCPU(); n > 4 {
		prev := runtime.GOMAXPROCS(max(2, n-2))
		defer runtime.GOMAXPROCS(prev)
	}
	minSim := opts.MinSimilarity
	if minSim <= 0 {
		minSim = 97
	}
	photoWorkers := min(runtime.NumCPU(), 32)
	videoWorkers := min(runtime.NumCPU(), 8)
	ecoCtl := opts.EcoControl
	if ecoCtl == nil {
		ecoCtl = NewEcoController(opts.Eco)
	}
	photoGate := ecoCtl.gate(photoWorkers, 2)
	videoGate := ecoCtl.gate(videoWorkers, 2)
	// Part 3 clip detection is ffmpeg-bound: cores-2 workers (cap 16)
	// leave 2 cores for the UI (v3.1.4; the old 4-process cap made
	// 554 videos crawl). Eco gate still limits to 2 when toggled.
	clipWorkers := min(max(runtime.NumCPU()-2, 2), 16)
	clipGate := ecoCtl.gate(clipWorkers, 2)
	stopped := func() bool {
		if opts.Stop == nil {
			return false
		}
		select {
		case <-opts.Stop:
			return true
		default:
			return false
		}
	}

	// Collect files, skipping review/checkpoint folders. One combined
	// path-sorted list (subfolder, then filename) is cut into batches,
	// so a batch is a contiguous slice of the library.
	var allFiles []string
	err = filepath.WalkDir(folder, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry: skip it, keep scanning
		}
		if d.IsDir() {
			if path != folder && (strings.HasPrefix(d.Name(), "待刪除_") || isCheckpointDir(d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if !opts.VideoOnly && photoExtSet[ext] {
			allFiles = append(allFiles, path)
		} else if opts.IncludeVideo && videoExtSet[ext] {
			allFiles = append(allFiles, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(allFiles)
	total := len(allFiles)

	batchN := BatchCount(total)
	if opts.ForceBatches > 0 {
		batchN = opts.ForceBatches
	}
	batches := planBatches(allFiles, batchN)
	if len(batches) == 0 {
		batches = [][]string{{}}
	}
	batchN = len(batches)

	// Checkpointing only pays off for multi-batch scans; a single batch
	// either finishes or it does not, so normal scans write nothing.
	var cp *checkpointer
	if batchN > 1 && opts.CheckpointDir != "" {
		// A checkpoint failure (read-only exe folder, …) must not block
		// the scan: run without resume instead of failing.
		cp, _ = openCheckpointer(opts.CheckpointDir, checkpointMeta{
			Folder: folder, MinSim: minSim,
			IncludeVideo: opts.IncludeVideo, VideoOnly: opts.VideoOnly,
			Total: total, Batches: batchN,
			Fingerprint: fileListFingerprint(allFiles),
		})
	}

	var mu sync.Mutex
	done := 0
	tick := func(name string) {
		mu.Lock()
		done++
		d, t := done, total
		mu.Unlock()
		if opts.Progress != nil {
			opts.Progress(d, t, name)
		}
	}

	// Hash cache (v2.8): unchanged files skip decode/extraction.
	var cache *scanCache
	if opts.CachePath != "" {
		cache = openScanCache(opts.CachePath)
	}
	normRefs := normalizeRefDirs(opts.ReferenceDirs)

	// Global feature stores: only hashes/signatures are retained across
	// batches (never decoded images), and grouping compares across the
	// whole library, so batching cannot lose a cross-batch group.
	var photos []*Photo
	var videos []*Video
	var failedFiles []string
	var broken []BrokenFile
	videoSkipped := 0
	var videoFailedFiles []string
	videoFailedError := ""
	md5Seen := map[string]bool{} // video MD5s already extracted (any batch)
	resumed := 0
	completedBatches := 0

	for bi, batchFiles := range batches {
		if opts.BatchProgress != nil {
			opts.BatchProgress(bi+1, batchN)
		}
		if stopped() {
			break
		}

		// Resume: restore this batch's features from the checkpoint.
		if cp != nil && cp.done[bi] {
			if saved, err := cp.loadBatch(bi); err == nil {
				for _, cph := range saved.Photos {
					photos = append(photos, cph.toPhoto())
				}
				for _, cv := range saved.Videos {
					v := cv.toVideo()
					videos = append(videos, v)
					if v.MD5 != "" {
						md5Seen[v.MD5] = true
					}
				}
				failedFiles = append(failedFiles, saved.FailedFiles...)
				videoSkipped += saved.VideoSkipped
				videoFailedFiles = append(videoFailedFiles, saved.VideoFailedFiles...)
				if videoFailedError == "" {
					videoFailedError = saved.VideoFailedError
				}
				mu.Lock()
				done += len(batchFiles)
				d := done
				mu.Unlock()
				if opts.Progress != nil {
					opts.Progress(d, total, "")
				}
				resumed++
				completedBatches++
				continue
			}
			// Corrupt checkpoint batch: fall through and re-scan it.
			delete(cp.done, bi)
		}

		var batchPhotoFiles, batchVideoFiles []string
		for _, p := range batchFiles {
			if videoExtSet[strings.ToLower(filepath.Ext(p))] {
				batchVideoFiles = append(batchVideoFiles, p)
			} else {
				batchPhotoFiles = append(batchPhotoFiles, p)
			}
		}

		// ---- Photos in this batch: parallel hashing ----
		loadPhoto := LoadPhoto
		if cache != nil {
			loadPhoto = func(path string) (*Photo, error) {
				if fi, err := os.Stat(path); err == nil {
					if ph, ok := cache.lookupPhoto(path, fi.Size(), fi.ModTime().UnixNano()); ok {
						return ph, nil
					}
				}
				ph, err := LoadPhoto(path)
				if err == nil {
					cache.storePhoto(ph)
				}
				return ph, err
			}
		}
		batchPhotos, batchFailed, batchFailedErrs := hashPhotosParallel(batchPhotoFiles, photoWorkers, photoGate, opts.Stop, loadPhoto, func(_ int, name string) {
			tick(name)
		})
		sortPhotosByPath(batchPhotos)
		photos = append(photos, batchPhotos...)
		failedFiles = append(failedFiles, batchFailed...)
		for _, fp := range batchFailed {
			kind, msg := "decode", batchFailedErrs[fp]
			if fi, err := os.Stat(fp); err == nil && fi.Size() == 0 {
				kind, msg = "empty", "0 byte 空檔"
			} else if head, err := readHead(fp, 16); err == nil {
				if bad := magicMismatch(head, strings.ToLower(filepath.Ext(fp))); bad != "" {
					kind = "badext"
					msg = "副檔名與內容不符（內容為 " + bad + "）；" + msg
				}
			}
			broken = append(broken, BrokenFile{Path: fp, Kind: kind, Error: msg})
		}
		for _, ph := range batchPhotos {
			if ph.BadExt != "" {
				broken = append(broken, BrokenFile{Path: ph.Path, Kind: "badext", Error: "副檔名與內容不符（內容為 " + ph.BadExt + "）"})
			}
			if ph.Size == 0 {
				broken = append(broken, BrokenFile{Path: ph.Path, Kind: "empty", Error: "0 byte 空檔"})
			}
		}

		// ---- Videos in this batch ----
		batchSkipped := 0
		var batchVideos []*Video
		var batchVideoFailed []string
		batchVideoFailedError := ""
		for _, p := range batchVideoFiles {
			if fi, err := os.Stat(p); err == nil && fi.Size() == 0 {
				broken = append(broken, BrokenFile{Path: p, Kind: "empty", Error: "0 byte 空檔"})
			}
		}
		if len(batchVideoFiles) > 0 && !stopped() {
			if !FFmpegAvailable() {
				batchSkipped = len(batchVideoFiles)
				for _, p := range batchVideoFiles {
					tick(filepath.Base(p))
				}
			} else {
				// Load (hash + ffprobe) in parallel (v3.2): this loop
				// was serial, so 554 videos paid MD5+BLAKE3 over every
				// byte plus one ffprobe spawn each on a single core
				// while photo hashing and frame extraction were
				// parallel. Hashing is CPU work like photo hashing, so
				// it uses the photo pool size/gate (eco still limits
				// to 2); frame extraction keeps its own cap below.
				// Results land in index slots so batchVideos order —
				// and therefore grouping representative order — is
				// identical to the serial version.
				loaded := make([]*Video, len(batchVideoFiles))
				{
					jobs := make(chan int)
					var wg sync.WaitGroup
					for i := 0; i < photoWorkers; i++ {
						wg.Add(1)
						go func() {
							defer wg.Done()
							for idx := range jobs {
								if stopped() {
									continue
								}
								p := batchVideoFiles[idx]
								if cache != nil {
									if fi, err := os.Stat(p); err == nil {
										if v, ok := cache.lookupVideo(p, fi.Size(), fi.ModTime().UnixNano()); ok {
											loaded[idx] = v
											tick(filepath.Base(p))
											continue
										}
									}
								}
								if !photoGate.acquire(opts.Stop) {
									continue
								}
								v, err := func() (v *Video, err error) {
									defer func() {
										if r := recover(); r != nil {
											v, err = nil, fmt.Errorf("load video panic: %v", r)
										}
									}()
									return LoadVideo(p)
								}()
								photoGate.release()
								if err != nil {
									tick(filepath.Base(p))
									continue
								}
								loaded[idx] = v
							}
						}()
					}
				sendLoad:
					for idx := range batchVideoFiles {
						if opts.Stop != nil {
							select {
							case <-opts.Stop:
								break sendLoad
							case jobs <- idx:
							}
						} else {
							jobs <- idx
						}
					}
					close(jobs)
					wg.Wait()
				}
				for _, v := range loaded {
					if v != nil {
						batchVideos = append(batchVideos, v)
					}
				}
				// MD5-identical videos (in any earlier batch too) skip
				// frame extraction and tick now.
				var toExtract []*Video
				for _, v := range batchVideos {
					if v.fromCache {
						// Already ticked at cache lookup; frames (or
						// the recorded error) came with the cache.
						if v.MD5 != "" {
							md5Seen[v.MD5] = true
						}
						if len(v.FrameHashes) == 0 && v.FrameError != "" && !stopped() {
							batchVideoFailed = append(batchVideoFailed, filepath.Base(v.Path))
							if batchVideoFailedError == "" {
								batchVideoFailedError = v.FrameError
							}
						}
						continue
					}
					if v.MD5 != "" && md5Seen[v.MD5] {
						tick(filepath.Base(v.Path))
						continue
					}
					md5Seen[v.MD5] = true
					toExtract = append(toExtract, v)
				}
				extractVideosParallel(toExtract, videoWorkers, videoGate, opts.Stop, func(v *Video) {
					tick(filepath.Base(v.Path))
				})
				if cache != nil && !stopped() {
					for _, v := range toExtract {
						cache.storeVideo(v)
					}
				}
				for _, v := range toExtract {
					if len(v.FrameHashes) == 0 && !stopped() {
						batchVideoFailed = append(batchVideoFailed, filepath.Base(v.Path))
						if batchVideoFailedError == "" && v.FrameError != "" {
							batchVideoFailedError = v.FrameError
						}
					}
				}
			}
		}
		videos = append(videos, batchVideos...)
		videoSkipped += batchSkipped
		videoFailedFiles = append(videoFailedFiles, batchVideoFailed...)
		if videoFailedError == "" {
			videoFailedError = batchVideoFailedError
		}

		if stopped() {
			// Partial batch: its features still count toward the
			// partial result, but it is NOT checkpointed — resuming
			// must re-run it so no file is silently skipped.
			break
		}
		completedBatches++
		if cp != nil {
			saved := checkpointBatch{
				FailedFiles: batchFailed, VideoSkipped: batchSkipped,
				VideoFailedFiles: batchVideoFailed, VideoFailedError: batchVideoFailedError,
			}
			for _, ph := range batchPhotos {
				saved.Photos = append(saved.Photos, ph.toCheckpoint())
			}
			for _, v := range batchVideos {
				saved.Videos = append(saved.Videos, v.toCheckpoint())
			}
			// Checkpoint write failure is non-fatal (scan continues;
			// only resume is lost).
			_ = cp.saveBatch(bi, saved)
		}
		if bi < batchN-1 {
			// Release decode buffers between batches; only the
			// retained features above survive.
			runtime.GC()
			debug.FreeOSMemory()
		}
	}

	// ---- Global grouping over every batch's features ----
	sortPhotosByPath(photos)
	groupTotal := len(photos) + len(videos)
	groupProgress := func(offset int) func(done, total int) {
		if opts.PhaseProgress == nil {
			return nil
		}
		return func(done, _ int) { opts.PhaseProgress("grouping", offset+done, groupTotal, "") }
	}
	groups, _ := groupPhotos(photos, minSim, opts.Stop, groupProgress(0), normRefs)
	videoGroups, _ := groupVideos(videos, minSim, opts.Stop, groupProgress(len(photos)), normRefs)
	groups = append(groups, videoGroups...)
	noAudioClips := 0
	if !opts.PartialClipDisabled && opts.IncludeVideo && !stopped() {
		var clipGroups []Group
		var clipFailures []BrokenFile
		if cache != nil {
			opts.OnClipFeatures = func() {
				for _, v := range videos {
					if v.AudioChecked || v.ClipChecked {
						cache.storeVideo(v)
					}
				}
				_ = cache.save()
			}
		}
		clipGroups, noAudioClips, clipFailures = detectPartialClips(videos, groups, opts, normRefs, clipWorkers, clipGate)
		broken = append(broken, clipFailures...)
		groups = append(groups, clipGroups...)
		if cache != nil {
			for _, v := range videos {
				if v.AudioChecked || v.ClipChecked {
					cache.storeVideo(v)
				}
			}
		}
	}
	finalizeGroups(groups, opts.IgnoreKeys)
	// Actionable totals exclude ignored groups (reviewed and
	// dismissed) and protected groups (no candidates by construction).
	var totalBytes int64
	ignoredGroups := 0
	for _, g := range groups {
		if g.Ignored {
			ignoredGroups++
			continue
		}
		for _, c := range g.Candidates {
			totalBytes += c.Size
		}
	}
	if cache != nil {
		_ = cache.save() // write failure never blocks the scan result
	}

	if videoFailedError == "" && len(videoFailedFiles) > 0 {
		videoFailedError = "（沒有錯誤訊息，ffmpeg 直接結束）"
	}
	videoFailed := len(videoFailedFiles)
	if len(videoFailedFiles) > 5 {
		videoFailedFiles = videoFailedFiles[:5]
	}
	mu.Lock()
	finalDone := done
	mu.Unlock()
	if !stopped() && completedBatches == batchN {
		cp.clear() // fully done: no resume needed anymore
	}
	cacheHits, cacheTotal := 0, 0
	cacheRebuilt := false
	if cache != nil {
		cacheHits, cacheTotal = cache.stats()
		cacheRebuilt = cache.rebuilt
	}
	shotCount, varShotBytes := 0, int64(0)
	for _, ph := range photos {
		if ph.Screenshot {
			shotCount++
			varShotBytes += ph.Size
		}
	}
	result = &ScanResult{
		Groups:      groups,
		FailedFiles: failedFiles,
		BrokenFiles: broken,
		Summary: Summary{
			Total:            total,
			Candidates:       countActionableCandidates(groups),
			CacheHits:        cacheHits,
			CacheTotal:       cacheTotal,
			CacheRebuilt:     cacheRebuilt,
			IgnoredGroups:    ignoredGroups,
			ScreenshotCount:  shotCount,
			ScreenshotBytes:  varShotBytes,
			BrokenCount:      len(broken),
			NoAudioClips:     noAudioClips,
			SavedBytes:       totalBytes,
			VideoSkipped:     videoSkipped,
			VideoFailed:      videoFailed,
			VideoFailedFiles: videoFailedFiles,
			VideoFailedError: videoFailedError,
			Stopped:          stopped(),
			Done:             finalDone,
			Batches:          batchN,
			ResumedBatches:   resumed,
		},
	}
	if opts.Progress != nil {
		opts.Progress(total, total, "")
	}
	return result, nil
}

// groupPhotos groups photos by representative comparison (each photo is
// compared only against the representative of existing groups, never
// transitive union — same as the Python engine).
// progress (when non-nil) is called periodically as (done, total);
// closing stop interrupts grouping and returns the groups formed so far
// (partial result, never a hang).
func groupPhotos(photos []*Photo, minSim float64, stop <-chan struct{}, progress func(done, total int), normRefs []string) ([]Group, int64) {
	var groups []Group
	var totalBytes int64
	type photoMember struct {
		ph     *Photo
		tier   string
		reason string
		sim    float64
	}
	var seen []struct {
		rep     *Photo
		hashes  variantHashes // compact rep hashes, reused per comparison (v3.2)
		members []photoMember
	}
groupLoop:
	for idx, ph := range photos {
		if idx%64 == 0 {
			if progress != nil {
				progress(idx, len(photos))
			}
			if stop != nil {
				select {
				case <-stop:
					break groupLoop
				default:
				}
			}
		}
		phHashes := hashesOf(ph)
		placed := false
		for i := range seen {
			tier, reason, sim := classifyPhotoH(seen[i].rep, ph, seen[i].hashes, phHashes)
			if (tier == TierExact || tier == TierDuplicate) && (sim >= minSim || isSamePlaceReason(reason)) {
				seen[i].members = append(seen[i].members, photoMember{ph, tier, reason, sim})
				placed = true
				break
			}
		}
		if !placed {
			seen = append(seen, struct {
				rep     *Photo
				hashes  variantHashes
				members []photoMember
			}{ph, phHashes, []photoMember{{ph, "keep", "", 100.0}}})
		}
	}
	if progress != nil {
		progress(len(photos), len(photos))
	}
	for _, g := range seen {
		if len(g.members) <= 1 {
			continue
		}
		// KeepScore precomputed once per member (v3.2): the comparator
		// previously recomputed it O(m log m) times, date parse and
		// copy-name check included. Same scores, same ordering.
		type scoredMember struct {
			m     photoMember
			score KeepScore
		}
		scored := make([]scoredMember, len(g.members))
		for i, m := range g.members {
			scored[i] = scoredMember{m, m.ph.KeepScore()}
		}
		sort.Slice(scored, func(i, j int) bool {
			return scored[i].score.Compare(scored[j].score) > 0
		})
		members := make([]photoMember, len(scored))
		for i := range scored {
			members[i] = scored[i].m
		}
		// Reference members are always keepers (v2.8): the best-scored
		// reference file is the Keep, other reference files are
		// ExtraKeeps, and only non-reference files can be candidates.
		// With no reference member the best-scored file keeps, as before.
		anyReference := false
		for _, m := range members {
			if isReferencePath(m.ph.Path, normRefs) {
				anyReference = true
				break
			}
		}
		var keep *Photo
		var extraKeeps []Item
		var cands []Item
		for _, m := range members {
			ref := isReferencePath(m.ph.Path, normRefs)
			item := Item{
				Path: m.ph.Path, Resolution: m.ph.Resolution(), Size: m.ph.Size,
				Date: m.ph.Date, DateSource: m.ph.DateSource,
				MD5: m.ph.MD5, Blake3: m.ph.Blake3, ModTime: m.ph.ModTime, Reference: ref,
				Screenshot: m.ph.Screenshot, ClipOffset: -1,
			}
			switch {
			case ref && keep == nil:
				keep = m.ph
			case ref:
				extraKeeps = append(extraKeeps, item)
			case keep == nil && !anyReference:
				keep = m.ph
			default:
				reason, sim := m.reason, m.sim
				cands = append(cands, item)
				cands[len(cands)-1].Reason = reason
				cands[len(cands)-1].Similarity = sim
			}
		}
		if keep == nil {
			keep = members[0].ph // unreachable safety net
		}
		// Re-classify candidates against the keep file (which may not be
		// the group representative) and use that result when it is a
		// duplicate, like the Python GUI does.
		byPath := map[string]*Photo{}
		for _, m := range members {
			byPath[m.ph.Path] = m.ph
		}
		for i := range cands {
			tier2, reason2, sim2 := ClassifyPhoto(keep, byPath[cands[i].Path])
			if tier2 == TierExact || tier2 == TierDuplicate || cands[i].Reason == "keep" {
				// "keep" is the representative placeholder: when a
				// reference file took the keep slot, the former
				// representative needs its real reason/similarity.
				cands[i].Reason, cands[i].Similarity = reason2, sim2
			}
			totalBytes += cands[i].Size
		}
		groups = append(groups, Group{
			Kind: "photo",
			Keep: Item{Path: keep.Path, Resolution: keep.Resolution(), Size: keep.Size,
				Date: keep.Date, DateSource: keep.DateSource,
				MD5: keep.MD5, Blake3: keep.Blake3, ModTime: keep.ModTime,
				Reference:  isReferencePath(keep.Path, normRefs),
				Screenshot: keep.Screenshot, ClipOffset: -1},
			ExtraKeeps: extraKeeps,
			Candidates: cands,
			Protected:  len(cands) == 0,
			SamePlace:  groupHasSamePlace(cands),
		})
	}
	return groups, totalBytes
}

// groupVideos groups videos by representative comparison.
func groupVideos(videos []*Video, minSim float64, stop <-chan struct{}, progress func(done, total int), normRefs []string) ([]Group, int64) {
	var groups []Group
	var totalBytes int64
	type videoMember struct {
		v      *Video
		tier   string
		reason string
		sim    float64
	}
	var vseen []struct {
		rep     *Video
		members []videoMember
	}
groupLoop:
	for idx, v := range videos {
		if idx%64 == 0 {
			if progress != nil {
				progress(idx, len(videos))
			}
			if stop != nil {
				select {
				case <-stop:
					break groupLoop
				default:
				}
			}
		}
		placed := false
		for i := range vseen {
			tier, sim, reason := ClassifyVideo(vseen[i].rep, v)
			if (tier == TierExact || tier == TierDuplicate) && sim >= minSim {
				vseen[i].members = append(vseen[i].members, videoMember{v, tier, reason, sim})
				placed = true
				break
			}
		}
		if !placed {
			vseen = append(vseen, struct {
				rep     *Video
				members []videoMember
			}{v, []videoMember{{v, "keep", "", 100.0}}})
		}
	}
	if progress != nil {
		progress(len(videos), len(videos))
	}
	for _, g := range vseen {
		if len(g.members) <= 1 {
			continue
		}
		type scoredMember struct {
			m     videoMember
			score VideoKeepScore
		}
		scored := make([]scoredMember, len(g.members))
		for i, m := range g.members {
			scored[i] = scoredMember{m, m.v.KeepScore()}
		}
		sort.Slice(scored, func(i, j int) bool {
			return scored[i].score.Compare(scored[j].score) > 0
		})
		members := make([]videoMember, len(scored))
		for i := range scored {
			members[i] = scored[i].m
		}
		anyReference := false
		for _, m := range members {
			if isReferencePath(m.v.Path, normRefs) {
				anyReference = true
				break
			}
		}
		var keep *Video
		var extraKeeps []Item
		var cands []Item
		for _, m := range members {
			ref := isReferencePath(m.v.Path, normRefs)
			item := Item{
				Path: m.v.Path, Resolution: m.v.Resolution(), Size: m.v.Size,
				IsVideo: true, Date: m.v.Date, DateSource: m.v.DateSource,
				MD5: m.v.MD5, Blake3: m.v.Blake3, ModTime: m.v.ModTime, Reference: ref, ClipOffset: -1,
			}
			switch {
			case ref && keep == nil:
				keep = m.v
			case ref:
				extraKeeps = append(extraKeeps, item)
			case keep == nil && !anyReference:
				keep = m.v
			default:
				item.Reason, item.Similarity = m.reason, m.sim
				totalBytes += m.v.Size
				cands = append(cands, item)
			}
		}
		if keep == nil {
			keep = members[0].v // unreachable safety net
		}
		groups = append(groups, Group{
			Kind: "video",
			Keep: Item{Path: keep.Path, Resolution: keep.Resolution(), Size: keep.Size,
				IsVideo: true, Date: keep.Date, DateSource: keep.DateSource,
				MD5: keep.MD5, Blake3: keep.Blake3, ModTime: keep.ModTime,
				Reference: isReferencePath(keep.Path, normRefs), ClipOffset: -1},
			ExtraKeeps: extraKeeps,
			Candidates: cands,
			Protected:  len(cands) == 0,
		})
	}
	return groups, totalBytes
}

func countActionableCandidates(groups []Group) int {
	n := 0
	for _, g := range groups {
		if !g.Ignored {
			n += len(g.Candidates)
		}
	}
	return n
}

// safeLoadPhoto runs a photo loader behind a panic boundary: one
// corrupt file becomes a failed file, not a crashed scan (v3.0).
func safeLoadPhoto(load func(string) (*Photo, error), path string) (ph *Photo, err error) {
	defer func() {
		if r := recover(); r != nil {
			ph, err = nil, fmt.Errorf("decode panic: %v", r)
		}
	}()
	return load(path)
}

// safeEnsureFrames is the video equivalent: a panic during frame
// extraction is recorded as the video's FrameError (v3.0).
func safeEnsureFrames(v *Video) {
	defer func() {
		if r := recover(); r != nil {
			v.FrameHashes = nil
			v.FrameError = fmt.Sprintf("frame extraction panic: %v", r)
		}
	}()
	v.EnsureFrames()
}

// hashPhotosParallel loads photos with a worker pool, calling progress
// with (done, total, basename) for every file, including failed ones
// (their done count still advances, like Python's hash_photos_parallel).
// It returns the loaded photos and the paths that failed to load.
func hashPhotosParallel(files []string, workers int, gate *ecoGate, stop <-chan struct{}, load func(string) (*Photo, error), progress func(done int, name string)) ([]*Photo, []string, map[string]string) {
	if workers < 1 {
		workers = 1
	}
	var mu sync.Mutex
	var photos []*Photo
	var failed []string
	failedErrs := map[string]string{}
	done := 0
	jobs := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				if !gate.acquire(stop) {
					continue
				}
				ph, err := safeLoadPhoto(load, path)
				gate.release()
				mu.Lock()
				if err == nil {
					photos = append(photos, ph)
				} else {
					failed = append(failed, path)
					failedErrs[path] = err.Error()
				}
				done++
				d := done
				mu.Unlock()
				if progress != nil {
					progress(d, filepath.Base(path))
				}
			}
		}()
	}
sendLoop:
	for _, f := range files {
		// Select on stop while sending: if workers are stuck (e.g. a
		// hung decode), the sender must not block forever (v2.6).
		if stop != nil {
			select {
			case <-stop:
				break sendLoop
			case jobs <- f:
			}
		} else {
			jobs <- f
		}
	}
	close(jobs)
	wg.Wait()
	return photos, failed, failedErrs
}

// extractVideosParallel extracts frames for the given videos with a
// worker pool, calling onDone after each video's frames are extracted.
func extractVideosParallel(videos []*Video, workers int, gate *ecoGate, stop <-chan struct{}, onDone func(*Video)) {
	if workers < 1 {
		workers = 1
	}
	jobs := make(chan *Video)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for v := range jobs {
				if stop != nil {
					select {
					case <-stop:
						continue
					default:
					}
				}
				if !gate.acquire(stop) {
					continue
				}
				safeEnsureFrames(v)
				gate.release()
				if onDone != nil {
					onDone(v)
				}
			}
		}()
	}
sendLoop:
	for _, v := range videos {
		if stop != nil {
			select {
			case <-stop:
				break sendLoop
			case jobs <- v:
			}
		} else {
			jobs <- v
		}
	}
	close(jobs)
	wg.Wait()
}

// ---------------------------------------------------------------------------
// Move to review
// ---------------------------------------------------------------------------

// MoveToReview moves the given files into a review folder BESIDE the
// scanned folder (never inside it), named 待刪除_YYYYMMDD_<foldername>,
// exactly like the Python GUI's move_selected. Same-name files get _1,
// _2, ... suffixes and are never overwritten. It returns a map from the
// original path to the new path for every file moved successfully, plus
// an error listing the files that failed (if any).
func MoveToReview(folder string, paths []string) (map[string]string, error) {
	trimmed := strings.TrimRight(folder, `/\`)
	parent := filepath.Dir(trimmed)
	if parent == "." {
		parent = ""
	}
	folderName := filepath.Base(trimmed)
	if folderName == "" || folderName == "." || folderName == "/" {
		folderName = "Photos"
	}
	date := time.Now().Format("20060102")
	var dest string
	if parent != "" {
		dest = filepath.Join(parent, fmt.Sprintf("待刪除_%s_%s", date, folderName))
	} else {
		dest = filepath.Join(folder, fmt.Sprintf("待刪除_%s", date))
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	moved := make(map[string]string, len(paths))
	var failures []string
	for _, p := range paths {
		newPath := uniqueDestPath(dest, filepath.Base(p))
		if err := moveFile(p, newPath); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		moved[p] = newPath
	}
	if len(failures) > 0 {
		return moved, fmt.Errorf("%d file(s) failed to move:\n%s", len(failures), strings.Join(failures, "\n"))
	}
	return moved, nil
}

// uniqueDestPath returns dest/filename, or dest/base_N.ext when the name
// is already taken, mirroring Python's unique_dest_path.
func uniqueDestPath(destDir, filename string) string {
	candidate := filepath.Join(destDir, filename)
	if !fileExists(candidate) {
		return candidate
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 1; ; i++ {
		candidate = filepath.Join(destDir, fmt.Sprintf("%s_%d%s", base, i, ext))
		if !fileExists(candidate) {
			return candidate
		}
	}
}

// moveFile renames src to dst, falling back to copy+delete when the
// rename fails (e.g. across filesystems).
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

// isCopyName reports whether a filename looks like an accidental copy
// made by the OS file manager or a sync/export tool: Windows zh-TW
// "name - 複製" / "name - 複製 (2)", zh-CN "副本", English
// "name - Copy" / "name - Copy (2)", or a trailing "(N)" numbering
// with or without a space ("IMG_5877 (1)", "IMAG0176(1)" — the
// no-space form is what Google Takeout exports produce, v3.1.2).
// Full-width "（N）" counts too. False-positive guard: only a 1-3
// digit number at the very end of the stem counts, so a year or a
// mid-name parenthesis ("IMG(2024)", "party(2)final") does not.
func isCopyName(path string) bool {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.Contains(stem, "複製") || strings.Contains(stem, "副本") {
		return true
	}
	lower := strings.ToLower(stem)
	if strings.Contains(lower, " - copy") || strings.HasSuffix(lower, " copy") ||
		strings.HasSuffix(lower, "_copy") || strings.Contains(lower, " copy (") {
		return true
	}
	// Trailing "(N)" / "（N）" numbering, space optional.
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}} {
		if !strings.HasSuffix(stem, pair[1]) {
			continue
		}
		i := strings.LastIndex(stem, pair[0])
		if i <= 0 {
			continue // "(1).jpg" alone is not a copy suffix
		}
		num := strings.TrimSpace(stem[i+len(pair[0]) : len(stem)-len(pair[1])])
		if len(num) == 0 || len(num) > 3 {
			continue
		}
		allDigits := true
		for _, r := range num {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return true
		}
	}
	return false
}
