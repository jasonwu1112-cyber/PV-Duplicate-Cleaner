# PV Duplicate Cleaner v3.1.4

Photo & video duplicate cleaner for Windows 11 x86_64 (Go + Wails, single exe, zero %TEMP%).
Never deletes: candidates move to a review folder, every group keeps at least one file.

## Changes
- v3.1.4: Part 3 clip-detection performance (cores-2 workers, 600s fingerprint cap,
  MD5-shared extraction, clip features cached immediately, memoised visual confirm, ETA),
  app icon + exe VersionInfo (Jason Wu).
- v3.1.3: Part 3 hang fix (pair pruning, per-file timeout), responsive Stop.
- v3.1.2: copy-name `(1)` deleted first, slim scan cache, filter counts.
- v3.1.1: dynamic eco mode, Part 1/2/3 stage display.
- v3.1: BLAKE3, EXIF GPS grouping, screenshot filter, broken-file report, partial-clip detection.

## Asset
`PV-Duplicate-Cleaner-v3.1.4-plain.7z`
SHA-256 `dd8fc7e07c68c3fb3e27c0f657820ae56a48a17577e6c3501d74d7135e369a79`

Requires Windows 11 x86_64 + WebView2 runtime. ffmpeg auto-installs in-app
(`install-ffmpeg.exe` is a standalone fallback).
