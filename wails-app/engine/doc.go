// Package engine is the photo/video duplicate-detection engine for
// Photo & Video Duplicate Cleaner (Go + Wails rebuild).
//
// It is a port of the Python engine (dedup_v3.py, v1.6) to pure Go with
// only the standard library: no CGO, no external modules, no temp files.
// Frame extraction, thumbnails and the ffmpeg self-test all work through
// stdout pipes / in-memory buffers, never through %TEMP%.
//
// Behaviour intentionally mirrors the Python engine so the two can be
// diffed against each other:
//
//   - Photos: pHash (32x32 DCT), dHash (9x8), aHash (8x8), 4x4 colour
//     signature, sharpness, 64x64 pixel difference. Similarity is the same
//     weighted formula (pHash 40%, dHash 35%, aHash 15%, colour 10%, with a
//     pixel-difference adjustment). Tiers: 100% identical, 97-99% almost
//     identical, 90-97% highly similar (manual review), below 90% not listed.
//     EXIF DateTimeOriginal guard: if both photos have EXIF times and they
//     differ, a duplicate is downgraded to similar.
//   - Videos: ffprobe JSON probe, ffmpeg frame extraction with the same
//     4-method fallback chain as Python v1.6, sequential frame matching
//     first, best-match fallback when the sequential average is below 97%.
//   - Grouping is representative (each item is compared only against the
//     representative of existing groups), never transitive union.
//   - Nothing is ever deleted; MoveToReview only moves user-selected files
//     into a review folder beside the scanned folder.
package engine
