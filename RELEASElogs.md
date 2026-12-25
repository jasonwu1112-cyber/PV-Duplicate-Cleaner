# PV Duplicate Cleaner v3.1.6

## Changes
- v3.1.6: fix 選擇資料夾 (Select Folder) failing when the previous folder was moved/deleted — Wails errored with "default directory ... does not exist" and never showed the picker. Now falls back to the nearest existing parent folder (or home), picker always opens. Applies to scan and protected-folder selection.
- v3.1.5: fix 開啟 (Open) button silently failing for photos and videos — replaced rundll32 FileProtocolHandler with ShellExecuteW (handles spaces/Chinese paths, errors now shown in UI instead of swallowed). Open-folder uses the same route.
- v3.1.4: Part 3 clip-detection performance (cores-2 workers, 600s fingerprint cap, MD5-shared extraction, clip features cached immediately, memoised visual confirm, ETA), app icon + exe VersionInfo (Jason Wu).
- v3.1.3: Part 3 hang fix (pair pruning, per-file timeout), responsive Stop.
- v3.1.2: copy-name (1) deleted first, slim scan cache, filter counts.
- v3.1.1: dynamic eco mode, Part 1/2/3 stage display.
- v3.1: BLAKE3, EXIF GPS grouping, screenshot filter, broken-file report, partial-clip detection.

## Asset
`PV-Duplicate-Cleaner-v3.1.6-plain.7z`
SHA-256 `21f19f554aee6b58085a3e38d606602f654afcc368724e126ebfd9a4238e1789`

Package contents: `PV Duplicate Cleaner.exe`, `install-ffmpeg.exe`, `README.md`
(design docs live in this repo only, not in the release package).
Requires Windows 11 x86_64 + WebView2 runtime. ffmpeg auto-installs in-app
(`install-ffmpeg.exe` is a standalone fallback).
