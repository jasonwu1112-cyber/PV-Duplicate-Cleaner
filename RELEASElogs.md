# PV Duplicate Cleaner v3.2

## Changes
- 文件合併定版：規格併入 `design.md`、Takeout SOP 併入 `README.md`（繁中／English 雙語對等），新增 MIT `LICENSE`；文件只留現行版說明。
- 效能改善：照片載入約 -23%、分組約 -69%（3349 張合成）、縮圖約 -38%、快取寫入約 -78%、影片載入平行化、Part 3 首命中即停；判定語意凍結不變（永不直接刪除、保留排序、相似度分級、預設勾選），加速前後結果以對照測試證明一致。
- `release.cmd` 自動讀取本檔標題版號作為預設版本。
- 側欄「總覽」與「開始掃描」合併為「開始掃描」一項（上方掃描設定、下方總覽統計，篩選雙向連動不變）；側欄底部新增可收合「關於」簡介（功能、安全保證、版號、MIT 授權、GitHub 連結）。

## Asset
`PV-Duplicate-Cleaner-v3.2-plain.7z`
SHA-256 `4ecb438ba6d5286337a0086d5389a274569d29f5cdbdd30ab991bc6a77fd2bbc`

Package contents: `PV Duplicate Cleaner.exe`, `install-ffmpeg.exe`, `README.md`
(MIT LICENSE text is embedded in both exes — run with `--license` to view;
design docs and `LICENSE` live in this repo only, not in the release package).
Requires Windows 11 x86_64 + WebView2 runtime. ffmpeg auto-installs in-app
(`install-ffmpeg.exe` is a standalone fallback).
