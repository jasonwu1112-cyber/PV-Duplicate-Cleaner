package engine

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// Batched scanning (v2.5)
//
// Very large libraries are split into batches so a scan always makes
// progress and can finish: >5000 files → 3 batches, >20000 → 5 batches.
// Files are sorted by full path (subfolder, then filename) and cut into
// contiguous, balanced chunks. Each batch is hashed/extracted on its
// own, its features are checkpointed beside the exe, and decode buffers
// are released between batches. Grouping still runs globally over every
// batch's retained features at the end, so duplicates that land in
// different batches are grouped exactly as in a single-pass scan.
// ---------------------------------------------------------------------------

// BatchCount returns how many batches a scan of total files is split
// into: 1 up to 5000 files, 3 above that, 5 above 20000.
func BatchCount(total int) int {
	switch {
	case total > 20000:
		return 5
	case total > 5000:
		return 3
	default:
		return 1
	}
}

// planBatches cuts sorted files into n contiguous, balanced chunks
// (sizes differ by at most one). n is clamped to [1, len(files)].
func planBatches(files []string, n int) [][]string {
	if len(files) == 0 {
		return nil
	}
	if n < 1 {
		n = 1
	}
	if n > len(files) {
		n = len(files)
	}
	batches := make([][]string, 0, n)
	base := len(files) / n
	extra := len(files) % n
	start := 0
	for i := 0; i < n; i++ {
		size := base
		if i < extra {
			size++
		}
		batches = append(batches, files[start:start+size])
		start += size
	}
	return batches
}

// ---------------------------------------------------------------------------
// Checkpoint (exe 同層 scan-checkpoint/)
//
// After each batch finishes, its features are written to
// batch-<n>.gob.gz and meta.json records which batches are done. If the
// app is closed, crashes, or the scan is stopped, the next scan of the
// same folder with the same options and the same file list resumes from
// the first unfinished batch instead of starting over. A checkpoint
// that does not match (different folder/options/file list) is discarded
// and the scan starts fresh. A fully completed scan deletes the
// checkpoint. Nothing is written to %TEMP%.
// ---------------------------------------------------------------------------

const checkpointVersion = 6 // v6: v3.1.4 adds cached clip samples; v5: v3.1.2 slim codec; old checkpoints rescan, never crash

type checkpointMeta struct {
	Version      int     `json:"version"`
	Folder       string  `json:"folder"`
	MinSim       float64 `json:"minSim"`
	IncludeVideo bool    `json:"includeVideo"`
	VideoOnly    bool    `json:"videoOnly"`
	Total        int     `json:"total"`
	Batches      int     `json:"batches"`
	Fingerprint  string  `json:"fingerprint"`
	DoneBatches  []int   `json:"doneBatches"` // 0-based batch indices
}

// checkpointBatch is one batch's retained features. Codec v5
// (v3.1.2) slims the on-disk form: each variant's 64x64 Small is
// stored as a 32x32 box-average, 4-bit packed (512B instead of
// 4096B), and Color signatures as 48 raw bytes (lossless: values are
// k/255). Decoded Small is reconstructed to 64x64 by 2x2 replication;
// the pixel-difference error vs the full signature is ~0.005, far
// below the 0.08 classification gates. This cut Jason's 3349-photo
// scan-cache.bin from 75MB to single-digit MB.
type checkpointBatch struct {
	Photos           []checkpointPhoto
	Videos           []checkpointVideo
	FailedFiles      []string
	VideoSkipped     int
	VideoFailedFiles []string
	VideoFailedError string
}

type checkpointPhoto struct {
	Path       string
	MD5        string
	Blake3     string
	GPSLat     float64
	GPSLon     float64
	HasGPS     bool
	Screenshot bool
	BadExt     string
	ExifScore  int
	Size       int64
	Ext        string
	Width      int
	Height     int
	Date       string
	DateSource string
	Sharp      float64
	ModTime    int64
	Color      [48]float64
	Variants   []checkpointVariant
}

type checkpointVariant struct {
	PHash uint64
	DHash uint64
	AHash uint64
	Color [48]float64
	Small []byte // quantised 0..255
}

type checkpointVideo struct {
	Path         string
	MD5          string
	Blake3       string
	AudioFP      []uint32
	AudioChecked bool
	ClipSamples  []ClipSample
	ClipChecked  bool
	Size         int64
	Ext          string
	Duration     float64
	Width        int
	Height       int
	Codec        string
	Creation     string
	Date         string
	DateSource   string
	FrameHashes  [][3]uint64
	FrameError   string
	ModTime      int64
}

func (p *Photo) toCheckpoint() checkpointPhoto {
	cp := checkpointPhoto{
		Path: p.Path, MD5: p.MD5, Blake3: p.Blake3, GPSLat: p.GPSLat, GPSLon: p.GPSLon, HasGPS: p.HasGPS, Screenshot: p.Screenshot, BadExt: p.BadExt, ExifScore: p.ExifScore, Size: p.Size, Ext: p.Ext,
		Width: p.Width, Height: p.Height, Date: p.Date,
		DateSource: p.DateSource, Sharp: p.Sharp, ModTime: p.ModTime, Color: p.Color,
	}
	for _, v := range p.Variants {
		cv := checkpointVariant{PHash: v.PHash, DHash: v.DHash, AHash: v.AHash, Color: v.Color}
		cv.Small = append([]byte(nil), v.Small...)
		cp.Variants = append(cp.Variants, cv)
	}
	return cp
}

func (cp checkpointPhoto) toPhoto() *Photo {
	p := &Photo{
		Path: cp.Path, MD5: cp.MD5, Blake3: cp.Blake3, GPSLat: cp.GPSLat, GPSLon: cp.GPSLon, HasGPS: cp.HasGPS, Screenshot: cp.Screenshot, BadExt: cp.BadExt, ExifScore: cp.ExifScore, Size: cp.Size, Ext: cp.Ext,
		Width: cp.Width, Height: cp.Height, Date: cp.Date,
		DateSource: cp.DateSource, Sharp: cp.Sharp, ModTime: cp.ModTime, Color: cp.Color,
	}
	for _, cv := range cp.Variants {
		v := PhotoVariant{PHash: cv.PHash, DHash: cv.DHash, AHash: cv.AHash, Color: cv.Color}
		v.Small = append([]byte(nil), cv.Small...)
		p.Variants = append(p.Variants, v)
	}
	return p
}

func (v *Video) toCheckpoint() checkpointVideo {
	return checkpointVideo{
		Path: v.Path, MD5: v.MD5, Blake3: v.Blake3, AudioFP: v.AudioFP, AudioChecked: v.AudioChecked, ClipSamples: v.ClipSamples, ClipChecked: v.ClipChecked, Size: v.Size, Ext: v.Ext,
		Duration: v.Duration, Width: v.Width, Height: v.Height,
		Codec: v.Codec, Creation: v.Creation,
		Date: v.Date, DateSource: v.DateSource,
		FrameHashes: v.FrameHashes, FrameError: v.FrameError, ModTime: v.ModTime,
	}
}

func (cv checkpointVideo) toVideo() *Video {
	return &Video{
		Path: cv.Path, MD5: cv.MD5, Blake3: cv.Blake3, AudioFP: cv.AudioFP, AudioChecked: cv.AudioChecked, ClipSamples: cv.ClipSamples, ClipChecked: cv.ClipChecked, Size: cv.Size, Ext: cv.Ext,
		Duration: cv.Duration, Width: cv.Width, Height: cv.Height,
		Codec: cv.Codec, Creation: cv.Creation,
		Date: cv.Date, DateSource: cv.DateSource,
		FrameHashes: cv.FrameHashes, FrameError: cv.FrameError, ModTime: cv.ModTime,
		framesLoaded: true, // extraction already ran (or failed) pre-checkpoint
	}
}

// fileListFingerprint identifies one exact scan input: the sorted file
// list. Any file added/removed/renamed changes it and invalidates the
// checkpoint, so resumed features can never be mixed with a different
// library state.
func fileListFingerprint(files []string) string {
	// FNV-1a 64: this only detects "the file list changed", it is not
	// a security boundary, and it keeps crypto/sha256 out of the exe.
	h := fnv.New64a()
	for _, f := range files {
		h.Write([]byte(f))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

type checkpointer struct {
	dir  string
	meta checkpointMeta
	done map[int]bool
}

// openCheckpointer loads an existing checkpoint in dir when it matches
// this scan exactly; otherwise it starts a fresh one (discarding any
// stale checkpoint). A nil checkpointer (dir == "") disables
// checkpointing. Errors are returned but the caller treats them as
// non-fatal: the scan still runs, just without resume.
func openCheckpointer(dir string, meta checkpointMeta) (*checkpointer, error) {
	if dir == "" {
		return nil, nil
	}
	meta.Version = checkpointVersion
	c := &checkpointer{dir: dir, meta: meta, done: map[int]bool{}}
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err == nil {
		var old checkpointMeta
		if json.Unmarshal(b, &old) == nil &&
			old.Version == checkpointVersion &&
			old.Folder == meta.Folder &&
			old.MinSim == meta.MinSim &&
			old.IncludeVideo == meta.IncludeVideo &&
			old.VideoOnly == meta.VideoOnly &&
			old.Total == meta.Total &&
			old.Batches == meta.Batches &&
			old.Fingerprint == meta.Fingerprint {
			c.meta.DoneBatches = old.DoneBatches
			for _, i := range old.DoneBatches {
				if i >= 0 && i < meta.Batches {
					c.done[i] = true
				}
			}
			return c, nil
		}
		// Stale checkpoint from a different scan: discard it so its
		// features can never leak into this scan.
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return c, c.writeMeta()
}

func (c *checkpointer) writeMeta() error {
	done := make([]int, 0, len(c.done))
	for i := range c.done {
		done = append(done, i)
	}
	sort.Ints(done)
	c.meta.DoneBatches = done
	b, err := json.MarshalIndent(c.meta, "", "  ")
	if err != nil {
		return err
	}
	// Write-then-rename so a crash mid-write cannot corrupt meta.json.
	tmp := filepath.Join(c.dir, "meta.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(c.dir, "meta.json"))
}

func (c *checkpointer) batchPath(i int) string {
	return filepath.Join(c.dir, fmt.Sprintf("batch-%d.ckpt.gz", i+1))
}

// saveBatch persists one finished batch and marks it done in meta.json.
func (c *checkpointer) saveBatch(i int, batch checkpointBatch) error {
	tmp := c.batchPath(i) + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	gz, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	bw := bufio.NewWriter(gz)
	encErr := encodeCheckpointBatch(bw, batch)
	flushErr := bw.Flush()
	gzErr := gz.Close()
	closeErr := f.Close()
	if encErr != nil || flushErr != nil || gzErr != nil || closeErr != nil {
		os.Remove(tmp)
		return fmt.Errorf("checkpoint batch %d: %v %v %v %v", i+1, encErr, flushErr, gzErr, closeErr)
	}
	if err := os.Rename(tmp, c.batchPath(i)); err != nil {
		return err
	}
	c.done[i] = true
	return c.writeMeta()
}

// loadBatch reads a previously checkpointed batch. A corrupt or missing
// batch file reports an error and the caller re-runs that batch.
func (c *checkpointer) loadBatch(i int) (checkpointBatch, error) {
	var batch checkpointBatch
	f, err := os.Open(c.batchPath(i))
	if err != nil {
		return batch, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return batch, err
	}
	defer gz.Close()
	return decodeCheckpointBatch(bufio.NewReader(gz))
}

// ---------------------------------------------------------------------------
// Checkpoint binary codec (manual, no encoding/gob: gob's reflection
// machinery would push the exe past its ~10.6MB cap). All integers are
// uvarints (signed values zig-zag via binary.PutVarint), floats are
// IEEE-754 bits, strings/byte slices are length-prefixed.
// ---------------------------------------------------------------------------

type ckWriter struct {
	w   io.Writer
	err error
	buf [binary.MaxVarintLen64]byte
}

func (c *ckWriter) uvarint(v uint64) {
	if c.err != nil {
		return
	}
	n := binary.PutUvarint(c.buf[:], v)
	_, c.err = c.w.Write(c.buf[:n])
}
func (c *ckWriter) varint(v int64) {
	if c.err != nil {
		return
	}
	n := binary.PutVarint(c.buf[:], v)
	_, c.err = c.w.Write(c.buf[:n])
}
func (c *ckWriter) f64(v float64) { c.uvarint(math.Float64bits(v)) }
func (c *ckWriter) str(s string) {
	c.uvarint(uint64(len(s)))
	if c.err == nil {
		_, c.err = io.WriteString(c.w, s)
	}
}
func (c *ckWriter) bytes(b []byte) {
	c.uvarint(uint64(len(b)))
	if c.err == nil {
		_, c.err = c.w.Write(b)
	}
}
func (c *ckWriter) color(col [48]float64) {
	b := make([]byte, 48)
	for i, v := range col {
		n := int(v*255 + 0.5)
		if n < 0 {
			n = 0
		}
		if n > 255 {
			n = 255
		}
		b[i] = byte(n)
	}
	c.bytes(b)
}

type ckReader struct {
	r   io.ByteReader
	raw io.Reader
	err error
}

func (c *ckReader) uvarint() uint64 {
	if c.err != nil {
		return 0
	}
	v, err := binary.ReadUvarint(c.r)
	if err != nil {
		c.err = err
	}
	return v
}
func (c *ckReader) varint() int64 {
	if c.err != nil {
		return 0
	}
	v, err := binary.ReadVarint(c.r)
	if err != nil {
		c.err = err
	}
	return v
}
func (c *ckReader) f64() float64 { return math.Float64frombits(c.uvarint()) }
func (c *ckReader) bytes() []byte {
	n := c.uvarint()
	if c.err != nil {
		return nil
	}
	if n > 1<<31 {
		c.err = fmt.Errorf("checkpoint: implausible length %d", n)
		return nil
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(c.raw, b); err != nil {
		c.err = err
		return nil
	}
	return b
}
func (c *ckReader) str() string { return string(c.bytes()) }
func (c *ckReader) color() [48]float64 {
	var col [48]float64
	b := c.bytes()
	for i := range col {
		if i < len(b) {
			col[i] = float64(b[i]) / 255.0
		}
	}
	return col
}

// packSmall32 stores a 64x64 Small signature as 32x32 box-average,
// 4-bit packed (512 bytes). unpackSmall32 reconstructs 64x64 by 2x2
// replication of the dequantised cells. Non-64x64 input (should not
// happen) is stored raw behind a zero-length marker handled by caller
// length check: pack returns nil and the raw bytes ride instead.
func packSmall32(small []byte) []byte {
	if len(small) != 64*64 {
		return nil
	}
	out := make([]byte, 512)
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			sum := int(small[2*y*64+2*x]) + int(small[2*y*64+2*x+1]) +
				int(small[(2*y+1)*64+2*x]) + int(small[(2*y+1)*64+2*x+1])
			q := byte(sum / 4 >> 4)
			i := y*32 + x
			if i%2 == 0 {
				out[i/2] = q << 4
			} else {
				out[i/2] |= q
			}
		}
	}
	return out
}

func unpackSmall32(packed []byte) []byte {
	if len(packed) != 512 {
		return packed // raw fallback, unchanged
	}
	out := make([]byte, 64*64)
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			i := y*32 + x
			q := packed[i/2]
			if i%2 == 0 {
				q >>= 4
			} else {
				q &= 0x0F
			}
			v := q<<4 | 8
			out[2*y*64+2*x] = v
			out[2*y*64+2*x+1] = v
			out[(2*y+1)*64+2*x] = v
			out[(2*y+1)*64+2*x+1] = v
		}
	}
	return out
}

func encodeCheckpointBatch(w io.Writer, b checkpointBatch) error {
	c := &ckWriter{w: w}
	c.uvarint(uint64(len(b.Photos)))
	for _, p := range b.Photos {
		c.str(p.Path)
		c.str(p.MD5)
		c.varint(p.Size)
		c.str(p.Ext)
		c.varint(int64(p.Width))
		c.varint(int64(p.Height))
		c.str(p.Date)
		c.str(p.DateSource)
		c.f64(p.Sharp)
		c.varint(p.ModTime)
		c.color(p.Color)
		c.uvarint(uint64(len(p.Variants)))
		for _, v := range p.Variants {
			c.uvarint(v.PHash)
			c.uvarint(v.DHash)
			c.uvarint(v.AHash)
			c.color(v.Color)
			if packed := packSmall32(v.Small); packed != nil {
				c.bytes(packed)
			} else {
				c.bytes(v.Small)
			}
		}
		c.str(p.Blake3)
		c.f64(p.GPSLat)
		c.f64(p.GPSLon)
		c.uvarint(boolU(p.HasGPS))
		c.uvarint(boolU(p.Screenshot))
		c.str(p.BadExt)
		c.varint(int64(p.ExifScore))
	}
	c.uvarint(uint64(len(b.Videos)))
	for _, v := range b.Videos {
		c.str(v.Path)
		c.str(v.MD5)
		c.varint(v.Size)
		c.str(v.Ext)
		c.f64(v.Duration)
		c.varint(int64(v.Width))
		c.varint(int64(v.Height))
		c.str(v.Codec)
		c.str(v.Creation)
		c.str(v.Date)
		c.str(v.DateSource)
		c.uvarint(uint64(len(v.FrameHashes)))
		for _, fh := range v.FrameHashes {
			c.uvarint(fh[0])
			c.uvarint(fh[1])
			c.uvarint(fh[2])
		}
		c.str(v.FrameError)
		c.varint(v.ModTime)
		c.str(v.Blake3)
		c.uvarint(uint64(len(v.AudioFP)))
		for _, fp := range v.AudioFP {
			c.uvarint(uint64(fp))
		}
		c.uvarint(boolU(v.AudioChecked))
		c.uvarint(uint64(len(v.ClipSamples)))
		for _, s := range v.ClipSamples {
			c.f64(s.T)
			c.uvarint(s.Hash[0])
			c.uvarint(s.Hash[1])
			c.uvarint(s.Hash[2])
		}
		c.uvarint(boolU(v.ClipChecked))
	}
	c.uvarint(uint64(len(b.FailedFiles)))
	for _, f := range b.FailedFiles {
		c.str(f)
	}
	c.varint(int64(b.VideoSkipped))
	c.uvarint(uint64(len(b.VideoFailedFiles)))
	for _, f := range b.VideoFailedFiles {
		c.str(f)
	}
	c.str(b.VideoFailedError)
	return c.err
}

func decodeCheckpointBatch(r *bufio.Reader) (checkpointBatch, error) {
	c := &ckReader{r: r, raw: r}
	var b checkpointBatch
	n := c.uvarint()
	for i := uint64(0); i < n && c.err == nil; i++ {
		var p checkpointPhoto
		p.Path = c.str()
		p.MD5 = c.str()
		p.Size = c.varint()
		p.Ext = c.str()
		p.Width = int(c.varint())
		p.Height = int(c.varint())
		p.Date = c.str()
		p.DateSource = c.str()
		p.Sharp = c.f64()
		p.ModTime = c.varint()
		p.Color = c.color()
		nv := c.uvarint()
		for j := uint64(0); j < nv && c.err == nil; j++ {
			var v checkpointVariant
			v.PHash = c.uvarint()
			v.DHash = c.uvarint()
			v.AHash = c.uvarint()
			v.Color = c.color()
			v.Small = unpackSmall32(c.bytes())
			p.Variants = append(p.Variants, v)
		}
		p.Blake3 = c.str()
		p.GPSLat = c.f64()
		p.GPSLon = c.f64()
		p.HasGPS = c.uvarint() != 0
		p.Screenshot = c.uvarint() != 0
		p.BadExt = c.str()
		p.ExifScore = int(c.varint())
		b.Photos = append(b.Photos, p)
	}
	n = c.uvarint()
	for i := uint64(0); i < n && c.err == nil; i++ {
		var v checkpointVideo
		v.Path = c.str()
		v.MD5 = c.str()
		v.Size = c.varint()
		v.Ext = c.str()
		v.Duration = c.f64()
		v.Width = int(c.varint())
		v.Height = int(c.varint())
		v.Codec = c.str()
		v.Creation = c.str()
		v.Date = c.str()
		v.DateSource = c.str()
		nf := c.uvarint()
		for j := uint64(0); j < nf && c.err == nil; j++ {
			v.FrameHashes = append(v.FrameHashes, [3]uint64{c.uvarint(), c.uvarint(), c.uvarint()})
		}
		v.FrameError = c.str()
		v.ModTime = c.varint()
		v.Blake3 = c.str()
		nfp := c.uvarint()
		for j := uint64(0); j < nfp && c.err == nil; j++ {
			v.AudioFP = append(v.AudioFP, uint32(c.uvarint()))
		}
		v.AudioChecked = c.uvarint() != 0
		ns := c.uvarint()
		for j := uint64(0); j < ns && c.err == nil; j++ {
			v.ClipSamples = append(v.ClipSamples, ClipSample{c.f64(), [3]uint64{c.uvarint(), c.uvarint(), c.uvarint()}})
		}
		v.ClipChecked = c.uvarint() != 0
		b.Videos = append(b.Videos, v)
	}
	n = c.uvarint()
	for i := uint64(0); i < n && c.err == nil; i++ {
		b.FailedFiles = append(b.FailedFiles, c.str())
	}
	b.VideoSkipped = int(c.varint())
	n = c.uvarint()
	for i := uint64(0); i < n && c.err == nil; i++ {
		b.VideoFailedFiles = append(b.VideoFailedFiles, c.str())
	}
	b.VideoFailedError = c.str()
	return b, c.err
}

// clear removes the whole checkpoint after a fully completed scan.
func (c *checkpointer) clear() {
	if c != nil {
		os.RemoveAll(c.dir)
	}
}

// isCheckpointPath reports whether a path is inside a checkpoint folder
// (never scanned as media, like 待刪除_* review folders).
func isCheckpointDir(name string) bool {
	return strings.EqualFold(name, "scan-checkpoint")
}

func boolU(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
