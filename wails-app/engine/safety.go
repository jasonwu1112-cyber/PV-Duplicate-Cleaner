package engine

// ---------------------------------------------------------------------------
// Safety layer (v2.8): reference-folder protection, ignore list keys,
// date-conflict marking, move-time revalidation and the move manifest.
//
// Design goal (Jason 2026-12-14): originals never move, every step is
// reversible and auditable. Reference folders are the archive zone —
// files inside are always keepers and can never be moved. Ignored
// groups stay ignored until their content changes. A move revalidates
// every file against its scan-time size/mtime and writes a CSV
// manifest next to the review folder.
// ---------------------------------------------------------------------------

import (
	"crypto/md5"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// normalizePathForCompare canonicalises a path for reference-folder
// matching: cleaned, forward slashes, lower-cased (Windows paths are
// case-insensitive), no trailing slash.
func normalizePathForCompare(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	prefix := ""
	if strings.HasPrefix(p, "/") {
		prefix = "/"
	}
	var out []string
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." {
			continue
		}
		out = append(out, part)
	}
	return strings.ToLower(prefix + strings.Join(out, "/"))
}

// normalizeRefDirs canonicalises the reference folder list once.
func normalizeRefDirs(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		if n := normalizePathForCompare(d); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// isReferencePath reports whether path is inside one of the (already
// normalised) reference folders. The folder itself and everything
// under it counts; a sibling with a shared name prefix does not.
func isReferencePath(path string, normDirs []string) bool {
	if len(normDirs) == 0 {
		return false
	}
	np := normalizePathForCompare(path)
	for _, d := range normDirs {
		if np == d || strings.HasPrefix(np, d+"/") {
			return true
		}
	}
	return false
}

// IsReferencePath is the exported form for the app layer (move-time
// double insurance): dirs are raw user paths.
func IsReferencePath(path string, dirs []string) bool {
	return isReferencePath(path, normalizeRefDirs(dirs))
}

// GroupKey identifies a group by the sorted set of member MD5s. The
// ignore list stores these keys: if any file's content changes, the
// key changes and the group reappears for review.
func GroupKey(md5s []string) string {
	sorted := append([]string(nil), md5s...)
	sort.Strings(sorted)
	return fmt.Sprintf("%x", md5.Sum([]byte(strings.Join(sorted, ","))))
}

// finalizeGroups stamps each group with its ignore key, ignored flag
// and date-conflict flag. Date conflict: keeper and a candidate both
// have parseable capture dates and they differ — timestamp priority
// must not silently arbitrate those; the UI leaves them unchecked.
func finalizeGroups(groups []Group, ignoreKeys map[string]bool) {
	for i := range groups {
		g := &groups[i]
		md5s := []string{g.Keep.MD5}
		for _, k := range g.ExtraKeeps {
			md5s = append(md5s, k.MD5)
		}
		for _, c := range g.Candidates {
			md5s = append(md5s, c.MD5)
		}
		g.Key = GroupKey(md5s)
		// v3.1 dual-write: also honour ignore keys stored from the
		// BLAKE3 member set, and vice versa for pre-v3.1 keys.
		b3s := []string{g.Keep.Blake3}
		for _, k := range g.ExtraKeeps {
			b3s = append(b3s, k.Blake3)
		}
		for _, c := range g.Candidates {
			b3s = append(b3s, c.Blake3)
		}
		g.Ignored = ignoreKeys[g.Key] || ignoreKeys[GroupKey(b3s)]
		keepDate, keepOK := parseExifDate(g.Keep.Date)
		if keepOK {
			for _, c := range g.Candidates {
				if cd, ok := parseExifDate(c.Date); ok && !cd.Equal(keepDate) {
					g.DateConflict = true
					break
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Move with revalidation + manifest
// ---------------------------------------------------------------------------

// MoveItem is one file selected for moving, with its scan-time facts
// for revalidation and the manifest.
type MoveItem struct {
	Path       string
	Size       int64
	ModTime    int64 // UnixNano at scan time; 0 = unknown (skip mtime check)
	MD5        string
	Blake3     string
	Date       string
	DateSource string
	KeepPath   string
	Similarity float64
	Reason     string
}

// SkippedFile is a file that revalidation refused to move.
type SkippedFile struct {
	Path   string
	Reason string
}

// MoveOutcome is the result of MoveToReviewChecked.
type MoveOutcome struct {
	Moved        map[string]string // original -> review-folder path
	Skipped      []SkippedFile
	ReviewFolder string
	ManifestPath string
}

// reviewDestDir computes the 待刪除 folder beside the scanned folder.
func reviewDestDir(folder string) string {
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
	if parent != "" {
		return filepath.Join(parent, fmt.Sprintf("待刪除_%s_%s", date, folderName))
	}
	return filepath.Join(folder, fmt.Sprintf("待刪除_%s", date))
}

// MoveToReviewChecked moves items into the review folder beside the
// scanned folder, revalidating each file first: it must still exist
// with the scan-time size (and mtime when known), and must not be in
// a reference folder. Refused files are skipped and reported, never
// moved, and never block the rest. A CSV manifest (UTF-8 BOM) is
// written beside the review folder recording every moved file.
// Same-name files get _1, _2, ... suffixes and are never overwritten.
func MoveToReviewChecked(folder string, items []MoveItem, referenceDirs []string) (MoveOutcome, error) {
	dest := reviewDestDir(folder)
	out := MoveOutcome{Moved: map[string]string{}, ReviewFolder: dest}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return out, err
	}
	normRefs := normalizeRefDirs(referenceDirs)
	var rows []movedRow
	for _, it := range items {
		if isReferencePath(it.Path, normRefs) {
			out.Skipped = append(out.Skipped, SkippedFile{it.Path, "Reference 保護資料夾，永不移動"})
			continue
		}
		fi, err := os.Stat(it.Path)
		if err != nil {
			out.Skipped = append(out.Skipped, SkippedFile{it.Path, "檔案不存在或無法讀取"})
			continue
		}
		if fi.Size() != it.Size {
			out.Skipped = append(out.Skipped, SkippedFile{it.Path,
				fmt.Sprintf("大小已變更（掃描時 %d，現在 %d）", it.Size, fi.Size())})
			continue
		}
		if it.ModTime != 0 && fi.ModTime().UnixNano() != it.ModTime {
			out.Skipped = append(out.Skipped, SkippedFile{it.Path, "修改時間已變更（掃描後被改過）"})
			continue
		}
		newPath := uniqueDestPath(dest, filepath.Base(it.Path))
		if err := moveFile(it.Path, newPath); err != nil {
			out.Skipped = append(out.Skipped, SkippedFile{it.Path, "移動失敗：" + err.Error()})
			continue
		}
		out.Moved[it.Path] = newPath
		rows = append(rows, movedRow{it, newPath})
	}
	if len(rows) > 0 {
		manifest := filepath.Join(filepath.Dir(dest),
			filepath.Base(dest)+"_manifest-"+time.Now().Format("20060102-150405")+".csv")
		if err := writeManifest(manifest, rows); err == nil {
			out.ManifestPath = manifest
		}
		// Manifest failure never undoes a completed move; the caller
		// reports ManifestPath == "" so the user knows.
	}
	return out, nil
}

type movedRow struct {
	item    MoveItem
	newPath string
}

func writeManifest(path string, rows []movedRow) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// UTF-8 BOM so Excel on Traditional Chinese Windows reads it correctly.
	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{"Time", "OriginalPath", "NewPath", "Size(bytes)", "MD5", "BLAKE3",
		"Date", "DateSource", "KeepPath", "Similarity(%)", "Reason"})
	now := time.Now().Format("2006-01-02 15:04:05")
	for _, r := range rows {
		_ = w.Write([]string{
			now, r.item.Path, r.newPath,
			strconv.FormatInt(r.item.Size, 10), r.item.MD5, r.item.Blake3,
			r.item.Date, r.item.DateSource, r.item.KeepPath,
			fmt.Sprintf("%.1f", r.item.Similarity), r.item.Reason,
		})
	}
	w.Flush()
	return w.Error()
}
