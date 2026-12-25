# PV Duplicate Cleaner v3.1.5

## Changes
- v3.1.5: fix 開啟 (Open) button silently failing for photos and videos — replaced rundll32 FileProtocolHandler with ShellExecuteW (handles spaces/Chinese paths, errors now shown in UI instead of swallowed). Open-folder uses the same route.
- v3.1.4: Part 3 clip-detection performance (cores-2 workers, 600s fingerprint cap, MD5-shared extraction, clip features cached immediately, memoised visual confirm, ETA), app icon + exe VersionInfo (Jason Wu).
- v3.1.3: Part 3 hang fix (pair pruning, per-file timeout), responsive Stop.
- v3.1.2: copy-name (1) deleted first, slim scan cache, filter counts.
- v3.1.1: dynamic eco mode, Part 1/2/3 stage display.
- v3.1: BLAKE3, EXIF GPS grouping, screenshot filter, broken-file report, partial-clip detection.

## Asset
`PV-Duplicate-Cleaner-v3.1.5-plain.7z`
SHA-256 `b28e3ddaf2e11114b5d7cd4c477dabdb7fb024624db140a6307ed62f076aaccf`

Package contents: `PV Duplicate Cleaner.exe`, `install-ffmpeg.exe`, `README.md`
(design docs live in this repo only, not in the release package).
Requires Windows 11 x86_64 + WebView2 runtime. ffmpeg auto-installs in-app
(`install-ffmpeg.exe` is a standalone fallback).
