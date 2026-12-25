package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Video
// ---------------------------------------------------------------------------

// Video is a probed video file with its extracted frame hashes.
type Video struct {
	Path         string
	MD5          string
	Blake3       string
	AudioFP      []uint32     // chromaprint raw fingerprint (v3.1 partial-clip)
	AudioChecked bool         // fingerprint extraction attempted (empty FP = no audio)
	ClipSamples  []ClipSample // visual-fallback frame samples (v3.1.4, cached)
	ClipChecked  bool         // visual samples extracted (v3.1.4)
	Size         int64
	Ext          string
	// Duration in seconds (0 when probing failed).
	Duration float64
	Width    int
	Height   int
	Codec    string
	Creation string
	// Date is the capture time: container creation_time (source
	// "container"), else the Takeout sidecar JSON (source "json"),
	// "" if neither. Mirrors Photo.Date/DateSource.
	Date       string
	DateSource string
	// FrameHashes holds (pHash, dHash, aHash) per extracted frame.
	// Only pHash/dHash are used for comparison (like Python, which stores
	// the full triple but unpacks p1, d1 and ignores aHash).
	FrameHashes [][3]uint64
	// FrameError holds ffmpeg's real stderr (last 300 chars) when every
	// extraction method failed, so the UI can say WHY instead of guessing.
	FrameError string
	// ModTime is the file mtime (UnixNano) at scan time (v2.8).
	ModTime      int64
	fromCache    bool // features came from the hash cache (v2.8)
	framesLoaded bool
}

// ClipSample is one visual-fallback frame sample (time + hashes),
// cached in scan-cache so re-scans skip ffmpeg (v3.1.4).
type ClipSample struct {
	T    float64
	Hash [3]uint64
}

// VideoKeepScore orders videos for the "keep" choice: timestamp
// correctness tier first, then original filename over an
// accidental-copy name (copies deleted first, v3.1.2), then earlier
// date, resolution, duration, size.
type VideoKeepScore struct {
	DateQuality int
	DateUnix    int64
	Resolution  int64
	Duration    float64
	Size        int64
	CopyName    bool
}

// Compare orders two video keep scores like a Python tuple comparison.
func (k VideoKeepScore) Compare(o VideoKeepScore) int {
	if k.DateQuality != o.DateQuality {
		if k.DateQuality < o.DateQuality {
			return -1
		}
		return 1
	}
	if k.CopyName != o.CopyName {
		if k.CopyName {
			return -1
		}
		return 1
	}
	if c := compareDateScore(k.DateQuality, k.DateUnix, o.DateQuality, o.DateUnix); c != 0 {
		return c
	}
	if k.Resolution != o.Resolution {
		if k.Resolution < o.Resolution {
			return -1
		}
		return 1
	}
	if k.Duration != o.Duration {
		if k.Duration < o.Duration {
			return -1
		}
		return 1
	}
	if k.Size != o.Size {
		if k.Size < o.Size {
			return -1
		}
		return 1
	}
	return 0
}

// KeepScore returns this video's keep score.
func (v *Video) KeepScore() VideoKeepScore {
	dq, dUnix := dateQuality(v.Date, v.DateSource)
	return VideoKeepScore{
		DateQuality: dq,
		DateUnix:    dUnix,
		Resolution:  int64(v.Width) * int64(v.Height),
		Duration:    v.Duration,
		Size:        v.Size,
		CopyName:    isCopyName(v.Path),
	}
}

// Resolution returns "WxH" for display.
func (v *Video) Resolution() string {
	return fmt.Sprintf("%dx%d", v.Width, v.Height)
}

// LoadVideo probes a video file (ffprobe) and computes its MD5. Frames
// are NOT extracted yet; call EnsureFrames for that. This mirrors
// Python's Video(path, load_frames=False).
func LoadVideo(path string) (*Video, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	v := &Video{
		Path:    path,
		Size:    fi.Size(),
		Ext:     strings.ToLower(filepath.Ext(path)),
		ModTime: fi.ModTime().UnixNano(),
	}
	if md5sum, b3, err := fileHashes(path); err == nil {
		v.MD5, v.Blake3 = md5sum, b3
	}
	info := probeVideo(path)
	v.Duration = info.Duration
	v.Width = info.Width
	v.Height = info.Height
	v.Codec = info.Codec
	v.Creation = info.Creation
	if v.Creation != "" {
		v.Date, v.DateSource = v.Creation, "container"
	} else if d := sidecarDate(path); d != "" {
		// No container timestamp (re-encoded / Takeout copy): fall
		// back to the sidecar JSON, same as photos.
		v.Date, v.DateSource = d, "json"
	}
	return v, nil
}

func fileMD5(path string) (string, error) {
	m, _, err := fileHashes(path)
	return m, err
}

// EnsureFrames extracts frame hashes, once. It is safe to call repeatedly.
func (v *Video) EnsureFrames() {
	if v.framesLoaded {
		return
	}
	v.framesLoaded = true
	v.loadFrames()
}

// ---------------------------------------------------------------------------
// Probing (ffprobe JSON)
// ---------------------------------------------------------------------------

type probeInfo struct {
	Duration float64
	Width    int
	Height   int
	Codec    string
	Creation string
}

type ffprobeOutput struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		CodecName string `json:"codec_name"`
		CodecType string `json:"codec_type"`
		Duration  string `json:"duration"`
	} `json:"streams"`
}

// probeVideo runs ffprobe and parses duration / size / codec / creation
// time. Any failure yields a zero probe (the Python engine does the same:
// it still tries frame extraction with duration 0).
func probeVideo(path string) probeInfo {
	fp := FindFFprobe()
	if fp == "" {
		return probeInfo{}
	}
	out, _, err := runCapture([]string{
		fp, "-v", "error",
		"-show_entries", "format=duration,size",
		"-show_entries", "stream=width,height,codec_name,codec_type,duration",
		"-show_entries", "format_tags=creation_time",
		"-of", "json", path,
	}, nil, 30*time.Second)
	if err != nil {
		return probeInfo{}
	}
	var data ffprobeOutput
	if err := json.Unmarshal(out, &data); err != nil {
		return probeInfo{}
	}
	info := probeInfo{}
	for _, s := range data.Streams {
		if s.CodecType == "video" {
			info.Width = s.Width
			info.Height = s.Height
			info.Codec = s.CodecName
			if d, err := strconv.ParseFloat(s.Duration, 64); err == nil {
				info.Duration = d
			}
			break
		}
	}
	// format.duration wins over the stream duration, like Python's
	// `fmt.get("duration") or v.get("duration")`.
	if d, err := strconv.ParseFloat(data.Format.Duration, 64); err == nil {
		info.Duration = d
	}
	if data.Format.Tags != nil {
		info.Creation = data.Format.Tags["creation_time"]
	}
	return info
}

// ---------------------------------------------------------------------------
// Frame extraction (ffmpeg image2pipe — no temp files)
// ---------------------------------------------------------------------------

// loadFrames tries the same 4 extraction methods as Python v1.6, in
// order, stopping at the first one that yields at least one frame:
//
//	M1: one frame per second, max 4 frames, scaled to 320 wide (scale
//	    320:-2 keeps the height even, so the mjpeg encoder never fails
//	    on odd heights), JPEG via image2pipe.
//	M2: single frame at 1s, scaled, JPEG (drops the fps filter).
//	M3: single frame at 1s, unscaled, PNG (drops the scaler and the mjpeg
//	    encoder as well).
//	M4: fast seek (-ss before -i), middle frame, PNG.
//
// Every method reads its frames from ffmpeg's stdout. A method that
// fails records ffmpeg's stderr in FrameError; if all methods fail,
// FrameError holds the last real error.
func (v *Video) loadFrames() {
	ff := FindFFmpeg()
	if ff == "" {
		v.FrameError = "找不到 ffmpeg"
		return
	}
	mid := "0.5"
	if v.Duration > 0 {
		mid = strconv.FormatFloat(v.Duration/2, 'f', -1, 64)
	}
	// -threads 1 -filter_threads 1 (v3.2): extraction already runs
	// up to 8 ffmpeg processes in parallel; each spawning a thread
	// pool per core only thrashes. Output frames are byte-identical.
	methods := [][]string{
		// M1
		{ff, "-y", "-v", "error", "-threads", "1", "-filter_threads", "1", "-i", v.Path,
			"-vf", "fps=1,scale=320:-2", "-vframes", "4",
			"-f", "image2pipe", "-vcodec", "mjpeg", "-"},
		// M2
		{ff, "-y", "-v", "error", "-threads", "1", "-filter_threads", "1", "-ss", "1", "-i", v.Path,
			"-vf", "scale=320:-2", "-vframes", "1",
			"-f", "image2pipe", "-vcodec", "mjpeg", "-"},
		// M3
		{ff, "-y", "-v", "error", "-threads", "1", "-filter_threads", "1", "-ss", "1", "-i", v.Path,
			"-vframes", "1",
			"-f", "image2pipe", "-vcodec", "png", "-"},
		// M4
		{ff, "-y", "-v", "error", "-threads", "1", "-filter_threads", "1", "-ss", mid, "-i", v.Path,
			"-vframes", "1",
			"-f", "image2pipe", "-vcodec", "png", "-"},
	}
	for i, cmd := range methods {
		if len(v.FrameHashes) > 0 {
			break
		}
		out, stderr, err := runCapture(cmd, nil, ffmpegTimeout)
		if err != nil {
			v.FrameError = lastErrText(stderr, err)
			continue
		}
		if len(out) == 0 {
			if s := strings.TrimSpace(string(stderr)); s != "" {
				v.FrameError = lastErrText(stderr, nil)
			}
			continue
		}
		var frames [][]byte
		if i < 2 {
			frames = splitMJPEG(out) // JPEG stream: possibly several frames
		} else {
			frames = [][]byte{out} // single PNG
		}
		for _, fr := range frames {
			if len(fr) == 0 {
				continue
			}
			rgb, derr := decodeFrame(fr, i < 2)
			if derr != nil {
				continue
			}
			g := toGray(rgb)
			ph, dh, ah := hashesForImage(g)
			v.FrameHashes = append(v.FrameHashes, [3]uint64{ph, dh, ah})
		}
	}
}

// decodeFrame decodes one extracted frame (JPEG for methods 1-2, PNG for
// methods 3-4) into an RGB buffer.
func decodeFrame(data []byte, isJPEG bool) (*rgbImage, error) {
	if isJPEG {
		j, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return imageToRGB(j), nil
	}
	p, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return imageToRGB(p), nil
}

// splitMJPEG splits a concatenated JPEG stream (ffmpeg image2pipe output
// with several frames) into individual JPEG byte slices. JPEG entropy
// data escapes 0xFF as 0xFF00, so a bare 0xFFD8 only ever starts an image
// and a bare 0xFFD9 only ever ends one.
func splitMJPEG(data []byte) [][]byte {
	var frames [][]byte
	for i := 0; i+1 < len(data); {
		if data[i] != 0xFF || data[i+1] != 0xD8 {
			i++
			continue
		}
		end := -1
		for j := i + 2; j+1 < len(data); j++ {
			if data[j] == 0xFF && data[j+1] == 0xD9 {
				end = j + 2
				break
			}
		}
		if end < 0 {
			break
		}
		frames = append(frames, data[i:end])
		i = end
	}
	return frames
}

// ---------------------------------------------------------------------------
// Video comparison
// ---------------------------------------------------------------------------

// VideoSimilarity returns (similarity, reason), mirroring Python's
// video_similarity: MD5-identical files are 100%; videos without frames
// cannot be compared (0). Sequential frame matching runs first (fast,
// O(n)); only when the sequential average is below 97% does it fall back
// to best-match (O(n*m), e.g. for trimmed versions).
func VideoSimilarity(a, b *Video) (float64, string) {
	if exactHashEqual(a.Blake3, b.Blake3, a.MD5, b.MD5) {
		return 100.0, "檔案完全相同"
	}
	if len(a.FrameHashes) == 0 || len(b.FrameHashes) == 0 {
		return 0.0, "無法抽格比對"
	}
	n := len(a.FrameHashes)
	if len(b.FrameHashes) < n {
		n = len(b.FrameHashes)
	}
	score := func(i, j int) float64 {
		p1, d1 := a.FrameHashes[i][0], a.FrameHashes[i][1]
		p2, d2 := b.FrameHashes[j][0], b.FrameHashes[j][1]
		return SimilarityPct(Hamming(p1, p2), Hamming(d1, d2), 0, 0, 0)
	}
	seq := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		seq = append(seq, score(i, i))
	}
	avg := round1(meanFloat(seq))
	if avg < 97.0 {
		best := make([]float64, 0, n)
		for i := 0; i < n; i++ {
			m := 0.0
			for j := 0; j < len(b.FrameHashes); j++ {
				if s := score(i, j); s > m {
					m = s
				}
			}
			best = append(best, m)
		}
		avg = round1(meanFloat(best))
	}
	durDiff := math.Abs(a.Duration - b.Duration)
	return avg, fmt.Sprintf("影格平均相似度 %s%%，長度差 %.1f 秒", formatFloat1(avg), durDiff)
}

func meanFloat(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var s float64
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// ClassifyVideo compares two videos and returns (tier, similarity,
// reason), mirroring Python's classify_video.
func ClassifyVideo(a, b *Video) (tier string, sim float64, reason string) {
	sim, rsn := VideoSimilarity(a, b)
	durDiff := math.Abs(a.Duration - b.Duration)
	if sim >= 99.0 && durDiff <= 0.5 {
		return TierDuplicate, sim, fmt.Sprintf("同一支影片（%s）", rsn)
	}
	if sim >= 97.0 && durDiff <= 1.0 {
		return TierDuplicate, sim, fmt.Sprintf("同一支影片，疑似重新壓縮/縮圖（%s）", rsn)
	}
	if sim >= 90.0 {
		if durDiff > 1.0 {
			return TierSimilar, sim, fmt.Sprintf("高度相似，疑似裁剪版（%s）", rsn)
		}
		return TierSimilar, sim, fmt.Sprintf("高度相似，同場景不同版本（%s）", rsn)
	}
	return TierNone, sim, ""
}
