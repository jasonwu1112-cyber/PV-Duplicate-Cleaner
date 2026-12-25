# PV Duplicate Cleaner v3.2 — By Jason Wu

[繁體中文](#繁體中文) ｜ [English](#english)

GitHub：https://github.com/jasonwu1112-cyber/PV-Duplicate-Cleaner

---

## 繁體中文

找出重複的照片與影片，安全地整理。**永遠不直接刪除**——只把你勾選的檔案移動到「待刪除」資料夾，確認沒問題後再由你自己刪。

系統需求：Windows 11（x86_64），免安裝、免管理員權限、不開瀏覽器。需要 WebView2 Runtime（Windows 11 內建）。

### 功能

- **照片與影片去重**：感知雜湊比對，重新壓縮、縮放、旋轉、調亮的副本也找得到；完全相同的檔案以 BLAKE3 雜湊判定。
- **相似度分級**：**100%** 完全相同；**97–99%** 幾乎相同；**90–97%** 高度相似，可能是連拍或同場景，**只能手動看，不要整批勾**；90% 以下不列出。
- **保留判定**：每組左邊是建議保留（綠色），其餘是候選刪除，預設只勾候選、保留不勾。判定順序：**時間戳記正確性第一**（EXIF／影片拍攝時間 ＞ Takeout JSON 日期 ＞ 無日期），同級比 EXIF 完整度、非複製檔名、日期較早、解析度、檔案大小。理由：日期錯會破壞歸檔，被壓縮過的備份畫質救不回來。
- **保留可改選**：保留只是建議，每張都有勾選框，可改勾保留那張、取消候選（例如已編輯版比較好看想留原圖，反之亦然）。**每組至少留一張**，全勾會擋下；保留被移走後第一候選自動遞補。
- **誤複製副本優先刪**：檔名像 `IMAG0176(1).jpg`、`- 複製`、`- Copy`、`副本` 的優先列為候選，保留原始檔名那份；除非副本的 EXIF 明顯更完整（原檔被剝掉資訊），才改保留副本。
- **EXIF 時間保護**：拍攝時間不同的照片不直接判重複（連拍很像，但不是同一張）。無 EXIF 的照片自動讀旁邊的 Takeout JSON 日期（photoTakenTime，唯讀不改原檔）當拍攝時間；兩者都沒有標「無 EXIF」。保留與候選日期不同時標「日期不同，需人工確認」且預設不勾，要刪請逐張確認。
- **同時同地成組**：拍攝時間差 ≤2 秒、GPS 距離 ≤50 公尺、畫面夠像的照片成組（原圖與 LINE／FB 分享壓縮版），標「同時同地」徽章。
- **影片片段偵測**：找「一支影片是另一支的片段」的組（音訊指紋＋視覺確認，標示片段在原片的位置 offset）。片段組預設**不勾**，確認真的不要短版再勾。
- **截圖分類**：自動標「截圖」，可只看截圖組；不影響分組與勾選預設。
- **損壞檔報告**：損壞、空檔、錯誤副檔名的檔案只列報告，永不移動。
- **保護資料夾（Reference）**：把封存原件／相簿資料夾加入保護，裡面的檔案永遠保留、不能勾、永不被移動。適合「備份庫 vs 待整理區」比對：只刪待整理區那份。
- **忽略此組**：不想再看到的組按「忽略此組」，之後重掃自動隱藏；檔案內容變了會自動重新出現。
- **快取加速重掃**：分析特徵存在程式旁的 `scan-cache.bin`（約每張 2KB），檔案沒變就直接用，第二次掃同一資料夾快很多。可在畫面上關閉或清除快取；快取格式升級時自動重建，首次重掃較慢屬正常。
- **篩選與排序**：篩選按鈕每個都顯示待處理組數——全部、100%、97–99%、90–97%、只看照片、只看影片、建議優先處理（可省空間大、把握高）、只看無 EXIF、只看截圖、片段組、已忽略。排序可選相似度、可省空間、組內張數、檔名；左側欄開始掃描（總覽）／照片／影片與篩選連動。
- **介面**：深／淺色與中／EN 切換（右上角），支援 100% 與 200% DPI 不裁切。
- **支援格式**：照片 JPG/JPEG/JFIF/PNG/GIF/BMP/WebP/HEIC/HEIF/TIFF/AVIF；影片 MP4/MOV/MKV/AVI/WebM/M4V/MPG/MPEG/WMV/3GP/TS/MTS/M2TS/FLV。HEIC/TIFF/AVIF 與影片分析需要 ffmpeg（見快速開始）。

### 快速開始（3 步）

1. 解壓 7z，雙擊 `PV Duplicate Cleaner.exe`。
   - 首次執行若出現 SmartScreen 提示，選「仍要執行」（未簽章程式的正常提示）。
   - 第一次開啟若問要不要安裝 ffmpeg，選「是」：自動下載約 110MB 到程式旁邊的 `bin` 資料夾，裝完狀態變綠即可。ffmpeg 是影片與 HEIC/TIFF/AVIF 分析需要的，沒有它照片照常掃、影片會跳過並在掃完時列出警告。
2. 選資料夾 → 按「開始 AI 掃描」→ 逐組審核勾選（預設已勾好建議刪除的候選，保留的那張不勾）。掃描範圍可選全部（照片＋影片）／只掃照片／只掃影片，最低相似度可調（預設 97%）。
3. 按「移動到待刪除資料夾」。檔案只被**移動**到掃描資料夾旁邊的「待刪除_日期_名稱」資料夾；確認無誤後再自行清空。移錯了按「還原上一動作」搬回。

常見情境：手機備份去重——把手機匯出的照片和電腦既有備份放一起掃，或把既有備份設為保護資料夾、只掃新匯入區，重複的只會刪新區那份，備份庫永遠不動。副本 (1) 用「100%」篩選整批確認即可。手機剪輯產生的「原片＋短片段」在片段組逐組確認，不確定就忽略此組。

### 掃描三階段

掃描進度依序顯示三個階段，右邊固定顯示已用時間：

| 階段 | 做什麼 |
|---|---|
| Part 1/3 特徵掃描 | 逐檔讀取照片／影片特徵（雜湊、EXIF 時間、GPS、尺寸）。大照片先縮圖再比對，速度快且分組結果不變。 |
| Part 2/3 分組比對 | 把相似的檔案分組，判定每組保留哪一張。 |
| Part 3/3 片段偵測 | 找影片片段組（音訊指紋＋視覺確認）。進度顯示目前檔名；單檔逾時會跳過並列入報告，不會卡住整體。指紋只解碼前 600 秒音訊並寫入快取，重掃免重算；600 秒之後的片段音訊比對找不到（視覺備援不受影響）。 |

- **停止**：隨時可按，立即生效；已完成的部分結果照常顯示。檔案很多時自動分批並寫檢查點，中途停止或關閉後重掃同一資料夾自動續跑。
- **全速／省資源模式**：預設全速（用全部 CPU 核心，但優先權調低，不拖慢系統操作）。掃描中可隨時勾「省資源模式」限流，取消即回全速，進度不中斷。邊用電腦邊掃、或筆電怕熱怕吵時用省資源。
- **完成後動作**：保持喚醒（預設）／睡眠（完成後 30 秒倒數，可取消；按停止或出錯不會睡）／不動作。掃描與移動進行中自動阻止系統睡眠。

### 安全保證

- **永不直接刪除**：唯一動作是移動到「待刪除」資料夾，可還原上一批；同名檔案自動改名（`檔名_1.jpg`）不覆蓋。
- 每組至少保留一張；保護資料夾內檔案永不移動（介面停用勾選＋後端再擋一次）。
- 移動前逐檔再驗證（存在／大小／修改時間），掃描後被改過或不見的跳過並列出；每次移動自動產生 CSV 操作清單（manifest，含原路徑／新路徑／保留者／相似度）可稽核。
- 損壞／空檔／錯誤副檔名只報告、永不移動；90–97% 與片段組、日期衝突組預設不勾，不自動裁決。
- 不上傳任何檔案、不連 Google 帳號、不寫 `%TEMP%`。設定、快取、忽略清單都在 exe 旁邊；WebView2 快取在 `%LOCALAPPDATA%\PV Duplicate Cleaner\WebView2`（所有版本共用一份）。

### Google Takeout SOP（5 步）

原則：**不需要先加工或合併**，反而不要合併、不要改名、不要刪 JSON。Takeout 裡的 JSON 是每張照片的日期（photoTakenTime）、地點、說明來源，還原時靠它；相簿資料夾與年份資料夾（20XX 年的相片）裡同一張照片會重複出現，那是 Takeout 結構，不是真重複。唯一需要加工的情境是「重新上傳還原」時，先把 JSON 日期寫回 EXIF（步驟 5）。

1. **備份原封不動**：[Google Takeout](https://takeout.google.com) 只選 Google 相簿匯出、解壓，整包留著當備份——不合併資料夾、不改檔名、不刪 .json、不刪相簿資料夾。刪完並驗證前不清除，建議留一個月。
2. **掃描**：PV Duplicate Cleaner 選「Google 相簿」根目錄一次掃完（遞迴含子資料夾）。無 EXIF 的照片會自動讀旁邊的 JSON 日期當拍攝時間，不改原檔。影片需 ffmpeg，沒裝按「是」自動安裝。
3. **審核並移動**：順序 100% → 97–99% → 90–97%（手動看圖，不批次）。三種組特別處理：
   - **相簿副本組**：100% 組裡路徑一邊是相簿資料夾、一邊是年份資料夾 → 同一張的相簿副本，不勾、不動。
   - **編輯版組**：檔名 `-edited` 與原圖同組 → 手動決定留哪張。
   - **Live Photo**：同名 HEIC + MOV 是一組，不只刪一半。
   勾選候選後「移動到待刪除資料夾」（只移動不刪除，移錯用「還原上一動作」）；JSON 留在原地不動。
4. **在 Google 相簿刪除**：photos.google.com 用「檔名＋拍攝日期」對照，一次刪一組；保留那張時間錯的話先修時間再刪另一張。不重新上傳保留組（會變新照片、日期跑掉），不用「釋出空間 / Free up space」清重複。
5. **驗證與還原注意**：抽查保留照片的日期、位置、解析度；垃圾桶至少留 **7 天**確認無誤刪再清空（約 30 天自動永久刪除）。若未來要把 Takeout 還原上傳：先用工具（如 Google Photos Takeout Helper 或 ExifTool）把 JSON 的 photoTakenTime 寫回檔案 EXIF 再上傳，否則 Google 讀不到 JSON，照片日期會全變上傳日、時間軸全亂。

### FAQ

**ffmpeg 裝不起來？**
先用 App 內的自動安裝（雙來源下載、各重試 3 次、顯示速度）。仍失敗就雙擊套件裡的 `install-ffmpeg.exe`（獨立備援，行為相同：下載到 `bin` 資料夾並驗證版本與 chromaprint）。再不行可用 winget：`winget install Gyan.FFmpeg`。裝完回 App 按「自我檢測」確認。沒有 ffmpeg 時影片跳過、照片不受影響。

**掃描卡住或太慢？**
進度會顯示目前階段與檔名；單檔處理逾時自動跳過並列入報告。想中斷直接按「停止」，立即生效。檔案很多（>5000）自動分批＋檢查點，停了重掃會續跑。邊用電腦邊掃可勾「省資源模式」。

**快取檔可以刪嗎？**
可以，`scan-cache.bin` 在 exe 旁邊，刪掉或按「清除快取」即可，下次掃描自動重建（較慢一次）。

**移動後反悔？**
按「還原上一動作」把上一批搬回原位置（不覆蓋）。「開啟待刪除資料夾」可直接查看待刪除內容。

**報告在哪？**
掃描報告可匯出 CSV（exe 旁 `duplicate-report-*.csv`）；每次移動的 manifest CSV 在待刪除資料夾旁。損壞／空檔／逾時檔在掃描結果的報告區列出（只報告、不移動）。

**顯示比例與語言？**
支援 100% 與 200% DPI，介面跟著縮放不裁切。右上角可切深／淺色與中／EN。

### 套件內容

- `PV Duplicate Cleaner.exe`：主程式
- `install-ffmpeg.exe`：ffmpeg 手動安裝備援（正常用 App 內自動安裝即可）
- `README.md`：本檔（使用說明）
- `design.md`：維護準則（開發者文件，僅在 GitHub repo，不含在發行套件）

### 授權

MIT License，Copyright (c) 2026 Jason Wu。完整條文內嵌於 exe（執行 `PV Duplicate Cleaner.exe --license` 查看），repo 根目錄亦有 `LICENSE`。

---

## English

Finds duplicate photos and videos and organizes them safely. **Never deletes directly** — ticked files are only moved to a review ("待刪除") folder; you delete them yourself after verifying.

Requirements: Windows 11 (x86_64), no installation, no admin rights, no browser. Requires the WebView2 Runtime (built into Windows 11).

### Features

- **Photo & video dedup**: perceptual-hash matching finds copies that were recompressed, resized, rotated, or brightened; byte-identical files are detected by BLAKE3 hash.
- **Similarity tiers**: **100%** identical; **97–99%** near-identical; **90–97%** highly similar — possibly burst shots or the same scene, **review manually, never tick in bulk**; below 90% is not listed.
- **Keeper selection**: the suggested keeper is on the left of each group (green); the rest are delete candidates, pre-ticked, while the keeper is not. Ranking: **most-correct timestamp first** (EXIF / video capture time > Takeout JSON date > no date), then EXIF completeness, non-copy filename, earlier date, resolution, file size. Reason: a wrong date breaks archiving, and quality lost to compression cannot be recovered.
- **Keeper is only a suggestion**: every file has a checkbox — tick the keeper and untick a candidate if you prefer (e.g. keep the original over a higher-rated edit, or vice versa). **At least one file per group must stay**; ticking all is blocked. If the keeper is moved away, the first candidate is promoted.
- **Accidental copies go first**: names like `IMAG0176(1).jpg`, `- 複製`, `- Copy`, `副本` are delete candidates first, keeping the original filename — unless the copy's EXIF is clearly more complete (the original was stripped), in which case the copy is kept.
- **EXIF time protection**: photos taken at different times are not judged duplicates directly (burst shots look alike but are not the same photo). Photos without EXIF automatically use the neighboring Takeout JSON date (photoTakenTime, read-only) as capture time; with neither, they are marked "No EXIF". If keeper and candidate dates differ, the group is marked "different dates, manual check" and starts unticked — confirm each file before deleting.
- **Same time, same place grouping**: photos within ≤2 seconds, ≤50 m GPS distance, and visually similar are grouped (original vs. LINE/Facebook share-compressed copy), with a "same time & place" badge.
- **Partial-clip detection**: finds groups where one video is a clip of another (audio fingerprint + visual confirmation, showing the clip offset in the original). Clip groups start **unticked**; tick only after confirming the short version is not needed.
- **Screenshot classification**: screenshots are auto-tagged and can be filtered; grouping and tick defaults are unaffected.
- **Broken-file report**: broken, empty, or wrong-extension files are only reported, never moved.
- **Protected folders (Reference)**: add archive/album folders as protected — their files are always kept, cannot be ticked, and are never moved. Ideal for "backup library vs. inbox" comparisons: only the inbox copy is deleted.
- **Ignore group**: hide a group from future scans; it reappears automatically if any file's content changes.
- **Cache-accelerated re-scans**: analysis features are stored in `scan-cache.bin` beside the exe (about 2KB per photo); unchanged files are reused, so re-scanning the same folder is much faster. The cache can be disabled or cleared in the UI; format upgrades rebuild it automatically (first re-scan is slower).
- **Filters & sorting**: every filter button shows its pending group count — All, 100%, 97–99%, 90–97%, Photos only, Videos only, Priority (large savings, high confidence), No EXIF, Screenshots, Clips, Ignored. Sort by similarity, space saved, group size, or filename; the sidebar Start Scan (overview)/Photos/Videos stays in sync with filters.
- **Interface**: dark/light theme and 中文/EN switch (top right); 100% and 200% DPI without clipping.
- **Supported formats**: photos JPG/JPEG/JFIF/PNG/GIF/BMP/WebP/HEIC/HEIF/TIFF/AVIF; videos MP4/MOV/MKV/AVI/WebM/M4V/MPG/MPEG/WMV/3GP/TS/MTS/M2TS/FLV. HEIC/TIFF/AVIF and video analysis need ffmpeg (see Quick Start).

### Quick Start (3 steps)

1. Extract the 7z and run `PV Duplicate Cleaner.exe`.
   - If SmartScreen appears on first run, choose "Run anyway" (normal for an unsigned program).
   - If asked to install ffmpeg on first launch, choose Yes: about 110MB downloads automatically into the `bin` folder beside the exe; wait for the status to turn green. ffmpeg is needed for video and HEIC/TIFF/AVIF analysis; without it, photos still scan and videos are skipped with a warning after the scan.
2. Pick a folder → Start AI Scan → review groups (candidates pre-ticked, keeper not). Scope: All (photos + videos) / Photos only / Videos only; minimum similarity is adjustable (default 97%).
3. Click "Move to review folder". Files are only **moved** to a "待刪除_date_name" folder beside the scanned folder; verify, then delete them yourself. Moved the wrong batch? "Undo last action" moves it back.

Common scenarios: phone-backup dedup — scan phone exports together with your existing backup, or set the backup as a protected folder and scan only the new imports, so only the new copy is deleted and the library is never touched. Accidental `(1)` copies: confirm in bulk with the 100% filter. "Original + short clip" pairs from phone editing: confirm clip groups one by one, or ignore the group if unsure.

### Scan Stages (Part 1/2/3)

Progress shows three stages in order, with elapsed time fixed on the right:

| Stage | What it does |
|---|---|
| Part 1/3 Feature scan | Reads each photo/video's features (hashes, EXIF time, GPS, dimensions). Large photos are downscaled before comparison — faster, same grouping. |
| Part 2/3 Grouping | Groups similar files and picks each group's keeper. |
| Part 3/3 Clip detection | Finds partial-clip groups (audio fingerprint + visual confirmation). Shows the current filename; a per-file timeout skips and reports the file instead of stalling. Fingerprints decode only the first 600 seconds of audio and are cached, so re-scans skip recomputation; clips starting after 600s are not found by audio matching (the visual fallback is unaffected). |

- **Stop**: works immediately at any time; partial results are shown. Very large sets are scanned in batches with checkpoints — stopping or closing and re-scanning the same folder resumes automatically.
- **Full speed / Eco mode**: full speed by default (all CPU cores at lowered priority, so the system stays responsive). Toggle "Eco mode" mid-scan to throttle; untick to return to full speed without interrupting progress. Use eco mode while working, or on a laptop to reduce heat and noise.
- **After completion**: Keep awake (default) / Sleep (30-second cancellable countdown; never sleeps after Stop or an error) / Do nothing. System sleep is blocked while scanning or moving.

### Safety Guarantees

- **Never deletes directly**: the only action is moving to the review folder, with undo for the last batch; same-name files are auto-renamed (`name_1.jpg`), never overwritten.
- At least one keeper per group; protected-folder files are never moved (checkbox disabled in the UI and blocked again in the backend).
- Every file is re-verified before moving (exists / size / modified time); changed or missing files are skipped and listed. Each move writes a CSV manifest (original path / new path / keeper / similarity) for auditing.
- Broken/empty/wrong-extension files are report-only, never moved; 90–97%, clip, and date-conflict groups start unticked — no automatic verdicts.
- Nothing is uploaded, no Google account is connected, and `%TEMP%` is never written. Settings, cache, and the ignore list live beside the exe; the WebView2 cache is at `%LOCALAPPDATA%\PV Duplicate Cleaner\WebView2` (one copy shared by all versions).

### Google Takeout SOP (5 steps)

Principle: **no preprocessing or merging needed** — in fact, do not merge, rename, or delete the JSON files. The JSON sidecars hold each photo's date (photoTakenTime), location, and description, and restoration depends on them; the same photo appearing in both an album folder and a year folder ("Photos from 20XX") is Takeout structure, not a true duplicate. The only preprocessing case is restoring by re-upload: write the JSON date back into EXIF first (step 5).

1. **Keep the backup untouched**: export only Google Photos from [Google Takeout](https://takeout.google.com), extract, and keep the whole package as a backup — do not merge folders, rename files, delete .json files, or delete album folders. Keep it until deletion is verified; one month is recommended.
2. **Scan**: point PV Duplicate Cleaner at the "Google Photos" root folder and scan once (recursive). Photos without EXIF automatically use the neighboring JSON date as capture time, without modifying originals. Videos need ffmpeg; accept the auto-install prompt if asked.
3. **Review and move**: in order 100% → 97–99% → 90–97% (view manually, no bulk ticking). Handle three group types specially:
   - **Album-copy groups**: a 100% group with one path in an album folder and the other in a year folder is the same photo's album copy — do not tick, do not move.
   - **Edited versions**: `-edited` grouped with the original — decide manually which to keep.
   - **Live Photos**: same-name HEIC + MOV are one unit — never delete only half.
   Tick candidates and "Move to review folder" (move only, never delete; undo if wrong); JSON files stay in place.
4. **Delete in Google Photos**: at photos.google.com, match by "filename + capture date" and delete one group at a time; if the keeper's time is wrong, fix the time before deleting the other copy. Do not re-upload keepers (they become new photos with wrong dates), and do not use "Free up space" to clear duplicates.
5. **Verify and restore notes**: spot-check keepers' dates, locations, and resolution; keep the trash for at least **7 days** before emptying (auto-permanent-delete at about 30 days). To restore a Takeout by re-uploading later: first write each JSON's photoTakenTime back into the file's EXIF with a tool such as Google Photos Takeout Helper or ExifTool, otherwise Google cannot read the JSON and every photo's date becomes the upload date, wrecking the timeline.

### FAQ

**ffmpeg won't install?**
Use the in-app auto-install first (dual-source download, 3 retries each, speed shown). If that still fails, run `install-ffmpeg.exe` from the package (standalone fallback, same behavior: downloads into `bin` and verifies version and chromaprint). Last resort: `winget install Gyan.FFmpeg`. Then click "Self-test" in the app to confirm. Without ffmpeg, videos are skipped and photos are unaffected.

**Scan stuck or slow?**
Progress shows the current stage and filename; per-file timeouts skip and report automatically. Press Stop to interrupt immediately. Very large sets (>5000 files) use batches + checkpoints and resume on re-scan. Tick "Eco mode" to keep the computer usable while scanning.

**Can I delete the cache file?**
Yes — `scan-cache.bin` beside the exe can be deleted or cleared via "Clear cache"; the next scan rebuilds it (slower once).

**Regret a move?**
"Undo last action" moves the last batch back to its original locations (never overwriting). "Open review folder" shows what is waiting for deletion.

**Where are the reports?**
The scan report exports to CSV (`duplicate-report-*.csv` beside the exe); each move's manifest CSV sits beside the review folder. Broken/empty/timed-out files are listed in the results report area (report-only, never moved).

**Display scaling and language?**
100% and 200% DPI are supported without clipping. Dark/light theme and 中文/EN switch at the top right.

### Package Contents

- `PV Duplicate Cleaner.exe`: main program
- `install-ffmpeg.exe`: manual ffmpeg install fallback (the in-app auto-install normally suffices)
- `README.md`: this file (user guide)
- `design.md`: maintenance rules (developer document, GitHub repo only, not in the release package)

### License

MIT License, Copyright (c) 2026 Jason Wu. The full text is embedded in the exe (run `PV Duplicate Cleaner.exe --license`); the repo root also carries `LICENSE`.
