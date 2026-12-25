package engine

// Partial-clip detection (v3.1, spec §1): a second pass after whole
// video grouping. Audio fingerprint (ffmpeg chromaprint muxer) finds
// candidate alignments; frame comparison at the offset confirms.
// Groups formed here are never pre-checked and select-all skips them:
// a clip may be an intentional edit. When the ffmpeg build lacks the
// chromaprint muxer, a visual-offset fallback runs instead.
//
// v3.1.3 fail-safe rewrite (real-machine hang: Part 3 stuck at 1/554,
// Stop unresponsive):
//   - Every ffmpeg call has a hard timeout (scaled by duration, capped
//     120s) and is killed instantly when Stop closes; a timed-out file
//     is report-only and detection moves on — never a whole-scan hang.
//   - Pair matching is pruned: a coarse sampled slide rejects almost
//     all pairs before the exact slide, and the visual fallback
//     precomputes per-video frame samples ONCE instead of re-extracting
//     frames for every pair (the old O(n²) ffmpeg storm).
//   - Fingerprinting, sampling and pairing all run on a bounded worker
//     pool (≤4 ffmpeg processes, eco gate still applies) with a 1s
//     progress heartbeat naming the current file.
//
// v3.1.4 performance (real machine: 28/554 at 13m41s vs v3.1 whole scan
// <10m): the 4-process cap + full-length audio decode + per-pair visual
// re-extraction + cache saved only at scan end made Part 3 crawl.
//   - Worker pool = cores-2 (cap 16, eco gate still applies), leaving
//     2 cores for the UI; ffmpeg children stay below-normal.
//   - Fingerprint decode capped at the first 600s, first audio stream,
//     mono 11025Hz (chromaprint's native rate): long videos no longer
//     pay full-length decode. Clips sourced beyond 600s are not found
//     by audio (documented limit, visual fallback unaffected).
//   - MD5-identical videos share one fingerprint/sample extraction.
//   - Fingerprints + visual samples persist to scan-cache right after
//     Phase A (OnClipFeatures), so even a stopped scan reuses them.
//   - Visual-confirm frame hashes are memoised per (file, time) across
//     pairs; the ±1s offset retry only runs on borderline similarity.
//   - Clips already candidates in an existing group skip Phase B.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// clipFingerprintTimeout scales with duration, capped at 120s. A var so
// tests can shrink it to exercise the timeout path.
var clipFingerprintTimeout = func(duration float64) time.Duration {
	sec := duration / 10
	if sec < 30 {
		sec = 30
	}
	if sec > 120 {
		sec = 120
	}
	return time.Duration(sec * float64(time.Second))
}

// clipFrameTimeout bounds one frame extraction in clip confirmation.
var clipFrameTimeout = 20 * time.Second

// chromaprintAvailable probes the muxer once per scan.
func chromaprintAvailable(ff string, stop <-chan struct{}) bool {
	out, _, err := runCaptureStop([]string{ff, "-hide_banner", "-muxers"}, nil, 15*time.Second, stop)
	return err == nil && strings.Contains(string(out), "chromaprint")
}

// audioFingerprint extracts the raw chromaprint fingerprint.
// Empty fp + failed=false means: no audio track. failed=true means the
// extraction timed out (report-only; the file is skipped, not grouped).
func audioFingerprint(v *Video, stop <-chan struct{}) (fp []uint32, failed bool) {
	if v.AudioChecked {
		return v.AudioFP, false
	}
	v.AudioChecked = true
	ff := FindFFmpeg()
	if ff == "" {
		return nil, false
	}
	out, _, err := runCaptureStop([]string{
		ff, "-y", "-v", "error", "-i", v.Path,
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", "11025",
		"-t", "600", "-f", "chromaprint", "-fp_format", "raw", "-",
	}, nil, clipFingerprintTimeout(min(v.Duration, 600)), stop)
	if err != nil {
		return nil, errors.Is(err, context.DeadlineExceeded)
	}
	if len(out) < 4 {
		return nil, false
	}
	fp = make([]uint32, len(out)/4)
	for i := range fp {
		fp[i] = binary.LittleEndian.Uint32(out[i*4:])
	}
	v.AudioFP = fp
	return fp, false
}

// matchFingerprint slides short over long and returns the best
// alignment (index into long) and mean bit similarity 0..1. Ties keep
// the first offset (strict >), as before. (A branch-and-bound prune
// was measured slower in v3.2 — the best alignment is usually found
// late, so the bound rarely bites and the per-item branch costs more
// than the popcounts it saves; the exhaustive slide stays.)
func matchFingerprint(long, short []uint32) (int, float64) {
	if len(short) == 0 || len(long) < len(short) {
		return -1, 0
	}
	bestOff, bestSame := -1, 0
	for off := 0; off+len(short) <= len(long); off++ {
		same := 0
		win := long[off : off+len(short)]
		for i, sv := range short {
			same += 32 - bits.OnesCount32(win[i]^sv)
		}
		if same > bestSame {
			bestOff, bestSame = off, same
		}
	}
	if bestOff < 0 {
		return -1, 0
	}
	return bestOff, float64(bestSame) / float64(len(short)*32)
}

// fingerprintCandidate is the cheap pair prune (v3.1.3): slide in steps
// of 2 items comparing only 24 sampled items of short. A true clip
// alignment (within 1 item of a sampled offset) keeps high bit
// similarity; unrelated audio sits near 0.50. Only candidates pay for
// the exact slide + visual confirmation. Without this, 554 videos meant
// ~150k exact slides and Part 3 looked hung at clip 1.
//
// v3.2: sample indices live in a stack array (the old code allocated
// an index slice for every one of the ~150k pairs) and the 0.75/0.80
// thresholds collapse to one exact integer comparison (sim >= 0.75
// iff same >= 24*n; the old 0.80 early-exit was only a shortcut to
// the same boolean). Result identical, ~5% faster measured.
func fingerprintCandidate(long, short []uint32) bool {
	if len(short) == 0 || len(long) < len(short) {
		return false
	}
	const samples = 24
	n := min(len(short), samples)
	var idx [samples]int
	for k := 0; k < n; k++ {
		idx[k] = k
		if len(short) > samples {
			idx[k] = k * (len(short) - 1) / (samples - 1)
		}
	}
	need := 24 * n // same >= need  <=>  sim >= 0.75
	for off := 0; off+len(short) <= len(long); off += 2 {
		same := 0
		for k := 0; k < n; k++ {
			i := idx[k]
			same += 32 - bits.OnesCount32(long[off+i]^short[i])
		}
		if same >= need {
			return true
		}
	}
	return false
}

// frameHashAt extracts one frame hash at time t (seconds).
func frameHashAt(path string, t float64, stop <-chan struct{}) ([3]uint64, bool) {
	ff := FindFFmpeg()
	if ff == "" {
		return [3]uint64{}, false
	}
	out, _, err := runCaptureStop([]string{
		ff, "-y", "-v", "error", "-threads", "1", "-filter_threads", "1",
		"-ss", strconv.FormatFloat(t, 'f', 3, 64),
		"-i", path, "-vf", "scale=320:-2", "-vframes", "1",
		"-f", "image2pipe", "-vcodec", "mjpeg", "-",
	}, nil, clipFrameTimeout, stop)
	if err != nil || len(out) == 0 {
		return [3]uint64{}, false
	}
	rgb, derr := decodeFrame(out, true)
	if derr != nil {
		return [3]uint64{}, false
	}
	ph, dh, ah := hashesForImage(toGray(rgb))
	return [3]uint64{ph, dh, ah}, true
}

// frameHashCache memoises frame hashes per (file, 0.5s bucket) across
// pair confirmations (v3.1.4): the same source frame was previously
// re-extracted by ffmpeg for every candidate pair.
type frameHashCache struct {
	mu sync.Mutex
	m  map[string]frameSample
}

func (c *frameHashCache) at(path string, t float64, stop <-chan struct{}) ([3]uint64, bool) {
	key := path + "|" + strconv.Itoa(int(t*2+0.5))
	c.mu.Lock()
	if s, ok := c.m[key]; ok {
		c.mu.Unlock()
		return s.hash, s.t >= 0
	}
	c.mu.Unlock()
	h, ok := frameHashAt(path, t, stop)
	c.mu.Lock()
	if ok {
		c.m[key] = frameSample{t, h}
	} else {
		c.m[key] = frameSample{-1, h}
	}
	c.mu.Unlock()
	return h, ok
}

// visualConfirm compares clip frames at 25/50/75% against the long
// video at offset+same points. Returns mean similarity %.
func visualConfirm(long, clip *Video, offset float64, stop <-chan struct{}, fc *frameHashCache) float64 {
	var sims []float64
	for _, frac := range []float64{0.25, 0.5, 0.75} {
		ct := clip.Duration * frac
		ch, ok1 := fc.at(clip.Path, ct, stop)
		lh, ok2 := fc.at(long.Path, offset+ct, stop)
		if !ok1 || !ok2 {
			continue
		}
		sims = append(sims, SimilarityPct(Hamming(ch[0], lh[0]), Hamming(ch[1], lh[1]), 0, 0, 0))
	}
	if len(sims) == 0 {
		return 0
	}
	return round1(meanFloat(sims))
}

type frameSample struct {
	t    float64
	hash [3]uint64
}

// visualSamples extracts a video's frame samples ONCE (v3.1.3): every
// ~2s, capped at 24. The old fallback re-extracted these for every
// pair, which is what froze Part 3 when chromaprint was unavailable.
func visualSamples(v *Video, stop <-chan struct{}) []ClipSample {
	if v.ClipChecked {
		return v.ClipSamples
	}
	v.ClipChecked = true
	if v.Duration <= 0 {
		return nil
	}
	step := 2.0
	if v.Duration/step > 24 {
		step = v.Duration / 24
	}
	for t := step / 2; t < v.Duration; t += step {
		if h, ok := frameHashAt(v.Path, t, stop); ok {
			v.ClipSamples = append(v.ClipSamples, ClipSample{t, h})
		}
	}
	return v.ClipSamples
}

// visualOffsetMatch is the no-chromaprint fallback (spec §1.3), now on
// precomputed samples: find where the clip's 3 frames land in the long
// video with a consistent offset (≥2 hits, offset spread ≤2s).
func visualOffsetMatch(long, clip *Video, longSamples []ClipSample, stop <-chan struct{}, fc *frameHashCache) (float64, float64, bool) {
	if len(longSamples) == 0 {
		return 0, 0, false
	}
	var offsets []float64
	for _, frac := range []float64{0.25, 0.5, 0.75} {
		ct := clip.Duration * frac
		ch, ok := fc.at(clip.Path, ct, stop)
		if !ok {
			continue
		}
		bestSim, bestT := 0.0, -1.0
		for _, s := range longSamples {
			sim := SimilarityPct(Hamming(ch[0], s.Hash[0]), Hamming(ch[1], s.Hash[1]), 0, 0, 0)
			if sim > bestSim {
				bestSim, bestT = sim, s.T
			}
		}
		if bestSim >= 85 && bestT >= 0 {
			offsets = append(offsets, bestT-ct)
		}
	}
	if len(offsets) < 2 {
		return 0, 0, false
	}
	sort.Float64s(offsets)
	if offsets[len(offsets)-1]-offsets[0] > 2.0 {
		return 0, 0, false
	}
	offset := offsets[len(offsets)/2]
	if offset < 0 {
		offset = 0
	}
	return offset, visualConfirm(long, clip, offset, stop, fc), true
}

// clipHeartbeat emits Part-3 progress with the current file name, and
// re-emits every second while a file takes >10s so the UI visibly
// lives ("處理中：檔名（Xs）", v3.1.3).
type clipHeartbeat struct {
	opts    ScanOptions
	total   int
	done    atomic.Int64
	mu      sync.Mutex
	current string
	since   time.Time
	started time.Time // phase start, for ETA (v3.1.4)
	stopHB  chan struct{}
}

func (h *clipHeartbeat) emit() {
	if h.opts.PhaseProgress == nil {
		return
	}
	h.mu.Lock()
	detail := h.current
	if detail != "" && time.Since(h.since) > 10*time.Second {
		detail = fmt.Sprintf("處理中：%s（%ds）", detail, int(time.Since(h.since).Seconds()))
	}
	// ETA from this phase's completion rate (v3.1.4).
	if done := h.done.Load(); done >= 5 && int(done) < h.total && !h.started.IsZero() {
		rate := time.Since(h.started).Seconds() / float64(done)
		eta := time.Duration(rate*float64(h.total-int(done))) * time.Second
		detail += fmt.Sprintf("・預估剩餘約 %s", eta.Round(time.Second))
	}
	h.mu.Unlock()
	h.opts.PhaseProgress("partial-clip", int(h.done.Load()), h.total, detail)
}

func (h *clipHeartbeat) setCurrent(path string) {
	h.mu.Lock()
	h.current = filepath.Base(path)
	h.since = time.Now()
	h.mu.Unlock()
	h.emit()
}

func (h *clipHeartbeat) advance() { h.advanceN(1) }

func (h *clipHeartbeat) advanceN(n int) {
	h.done.Add(int64(n))
	h.emit()
}

// resetPhase restarts progress + ETA clock for Phase B.
func (h *clipHeartbeat) resetPhase() {
	h.done.Store(0)
	h.mu.Lock()
	h.started = time.Now()
	h.current = ""
	h.mu.Unlock()
	h.emit()
}

func (h *clipHeartbeat) run() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-h.stopHB:
			return
		case <-t.C:
			h.mu.Lock()
			slow := h.current != "" && time.Since(h.since) > 10*time.Second
			h.mu.Unlock()
			if slow {
				h.emit()
			}
		}
	}
}

// detectPartialClips runs the second pass. Only videos not already
// grouped together are paired; each clip joins at most one group,
// grouped under its longest matching source. Timed-out files come back
// as report-only failures.
func detectPartialClips(videos []*Video, existing []Group, opts ScanOptions, normRefs []string, workers int, gate *ecoGate) ([]Group, int, []BrokenFile) {
	ff := FindFFmpeg()
	if ff == "" || len(videos) < 2 {
		return nil, 0, nil
	}
	if workers < 1 {
		workers = 1
	}
	if workers > 16 {
		workers = 16 // cap concurrent ffmpeg processes (v3.1.4: was 4, too slow)
	}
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
	useAudio := chromaprintAvailable(ff, opts.Stop)
	// Pairs already in one group need no clip check.
	grouped := map[[2]string]bool{}
	for _, g := range existing {
		paths := []string{g.Keep.Path}
		for _, c := range g.Candidates {
			paths = append(paths, c.Path)
		}
		for _, a := range paths {
			for _, b := range paths {
				grouped[[2]string{a, b}] = true
			}
		}
	}

	// Clips already candidates in an existing group are already
	// actionable; Phase B skips them (v3.1.4 prune).
	alreadyCandidate := map[string]bool{}
	for _, g := range existing {
		for _, c := range g.Candidates {
			alreadyCandidate[c.Path] = true
		}
	}
	hb := &clipHeartbeat{opts: opts, total: len(videos), started: time.Now(), stopHB: make(chan struct{})}
	go hb.run()
	defer close(hb.stopHB)
	hb.emit()

	var failures []BrokenFile
	var failMu sync.Mutex
	noAudio := 0

	// Phase A: fingerprint (audio) or frame-sample (visual fallback)
	// every candidate video once, in parallel, with per-file progress.
	samples := map[*Video][]ClipSample{}
	// MD5-identical videos share one extraction (v3.1.4): only the
	// representative runs ffmpeg, copies inherit its features.
	type repJob struct {
		rep    *Video
		copies []*Video
	}
	var repJobs []repJob
	{
		byMD5 := map[string]int{}
		for _, v := range videos {
			if v.MD5 != "" {
				if i, ok := byMD5[v.MD5]; ok {
					repJobs[i].copies = append(repJobs[i].copies, v)
					continue
				}
				byMD5[v.MD5] = len(repJobs)
			}
			repJobs = append(repJobs, repJob{rep: v})
		}
	}
	{
		jobs := make(chan repJob)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range jobs {
					v := job.rep
					n := 1 + len(job.copies)
					if stopped() {
						hb.advanceN(n)
						continue
					}
					if !gate.acquire(opts.Stop) {
						hb.advanceN(n)
						continue
					}
					hb.setCurrent(v.Path)
					if useAudio {
						fp, failed := audioFingerprint(v, opts.Stop)
						if failed {
							failMu.Lock()
							failures = append(failures, BrokenFile{
								Path: v.Path, Kind: "片段偵測逾時",
								Error: "片段偵測逾時/失敗，只報告不勾選（不影響其他檔案）",
							})
							failMu.Unlock()
						} else if len(fp) == 0 {
							failMu.Lock()
							noAudio++
							failMu.Unlock()
						}
					} else {
						visualSamples(v, opts.Stop)
					}
					// Copies inherit the representative's features.
					for _, c := range job.copies {
						c.AudioFP, c.AudioChecked = v.AudioFP, v.AudioChecked
						c.ClipSamples, c.ClipChecked = v.ClipSamples, v.ClipChecked
					}
					gate.release()
					hb.advanceN(n)
				}
			}()
		}
		for _, job := range repJobs {
			jobs <- job
		}
		close(jobs)
		wg.Wait()
	}
	for _, v := range videos {
		samples[v] = v.ClipSamples
	}
	// Persist fingerprints/samples immediately (v3.1.4): a scan stopped
	// in Phase B still reuses them next time instead of re-decoding.
	if opts.OnClipFeatures != nil {
		opts.OnClipFeatures()
	}
	if stopped() {
		return nil, noAudio, failures
	}

	// Phase B: pair matching, parallel over clips. Progress restarts
	// from 0 so the bar moves again instead of sitting at 100%.
	hb.resetPhase()
	fc := &frameHashCache{m: map[string]frameSample{}}
	type hit struct {
		long   *Video
		offset float64
		sim    float64
	}
	best := map[*Video]hit{}
	var bestMu sync.Mutex
	// Longest-first candidate order (v3.2): a clip joins its LONGEST
	// matching source, ties broken by original list order (the old
	// loop replaced clipBest only on a strictly longer hit). Scanning
	// sources in stable duration-descending order therefore makes
	// the FIRST confirmed hit the final keeper — every later source
	// is no longer and could never replace it — so Phase B stops
	// there instead of fingerprint-sliding and visually confirming
	// (ffmpeg frames) against every remaining source. Keeper choice,
	// offset and similarity are identical.
	sortedLongs := append([]*Video(nil), videos...)
	sort.SliceStable(sortedLongs, func(i, j int) bool {
		return sortedLongs[i].Duration > sortedLongs[j].Duration
	})
	{
		jobs := make(chan *Video)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for clip := range jobs {
					if stopped() || clip.Duration <= 0 || alreadyCandidate[clip.Path] {
						hb.advance()
						continue
					}
					if !gate.acquire(opts.Stop) {
						hb.advance()
						continue
					}
					hb.setCurrent(clip.Path)
					var clipBest *hit
					// Skip sources too long for the ratio window
					// (ratio < 0.10) by binary search; the bound is a
					// superset and the exact ratio check below still
					// runs, so eligibility is unchanged.
					start := sort.Search(len(sortedLongs), func(i int) bool {
						return sortedLongs[i].Duration <= clip.Duration*10*(1+1e-9)
					})
					for _, long := range sortedLongs[start:] {
						if stopped() {
							break
						}
						if long.Duration <= clip.Duration+1 {
							break // descending: nothing later qualifies
						}
						if long == clip {
							continue
						}
						ratio := clip.Duration / long.Duration
						if ratio > 0.95 {
							break // descending: ratio only grows
						}
						if ratio < 0.10 {
							continue
						}
						if grouped[[2]string{clip.Path, long.Path}] {
							continue
						}
						var offset, sim float64
						var ok bool
						if useAudio {
							lfp, cfp := long.AudioFP, clip.AudioFP
							if len(lfp) == 0 || len(cfp) == 0 {
								continue
							}
							if !fingerprintCandidate(lfp, cfp) {
								continue
							}
							idx, asim := matchFingerprint(lfp, cfp)
							if idx < 0 || asim < 0.80 {
								continue
							}
							// Chromaprint item interval is nominally
							// 1365/11025 s; calibrating from duration/len
							// drifts ~1s because the first item is delayed.
							offset = float64(idx) * 1365.0 / 11025.0
							sim = visualConfirm(long, clip, offset, opts.Stop, fc)
							// ±1s retry only when borderline (v3.1.4):
							// clear hits/misses don't pay 12 more frames.
							if sim >= 70 && sim < 85 {
								for _, d := range []float64{-1, 1} {
									if s2 := visualConfirm(long, clip, offset+d, opts.Stop, fc); s2 > sim {
										sim, offset = s2, offset+d
									}
								}
							}
							if offset < 0 {
								offset = 0
							}
							ok = sim >= 85
						} else {
							offset, sim, ok = visualOffsetMatch(long, clip, samples[long], opts.Stop, fc)
							ok = ok && sim >= 85
						}
						if !ok {
							continue
						}
						h := hit{long, offset, sim}
						clipBest = &h
						break // first hit in longest-first order is final
					}
					gate.release()
					if clipBest != nil {
						bestMu.Lock()
						best[clip] = *clipBest
						bestMu.Unlock()
					}
					hb.advance()
				}
			}()
		}
		for _, v := range videos {
			jobs <- v
		}
		close(jobs)
		wg.Wait()
	}

	// Build groups: keeper = longest source (reference files keep
	// their protection: a reference clip is never a candidate).
	byLong := map[*Video][]*Video{}
	for clip, h := range best {
		if isReferencePath(clip.Path, normRefs) {
			continue
		}
		byLong[h.long] = append(byLong[h.long], clip)
	}
	var groups []Group
	for long, clips := range byLong {
		sort.Slice(clips, func(i, j int) bool { return clips[i].Path < clips[j].Path })
		g := Group{
			Kind: "video", PartialClip: true,
			Keep: Item{Path: long.Path, Resolution: long.Resolution(), Size: long.Size,
				IsVideo: true, Date: long.Date, DateSource: long.DateSource,
				MD5: long.MD5, Blake3: long.Blake3, ModTime: long.ModTime,
				Reference: isReferencePath(long.Path, normRefs), ClipOffset: -1},
		}
		for _, clip := range clips {
			h := best[clip]
			g.Candidates = append(g.Candidates, Item{
				Path: clip.Path, Resolution: clip.Resolution(), Size: clip.Size,
				IsVideo: true, Date: clip.Date, DateSource: clip.DateSource,
				MD5: clip.MD5, Blake3: clip.Blake3, ModTime: clip.ModTime,
				Reference:  isReferencePath(clip.Path, normRefs),
				Similarity: h.sim, ClipOffset: round1(h.offset), HasClip: true,
				Reason: fmt.Sprintf("片段（原片 %.1f 秒處，視覺確認相似度 %s%%）", h.offset, formatFloat1(h.sim)),
			})
		}
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Keep.Path < groups[j].Keep.Path })
	sort.Slice(failures, func(i, j int) bool { return failures[i].Path < failures[j].Path })
	return groups, noAudio, failures
}
