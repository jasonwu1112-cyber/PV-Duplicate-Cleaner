# PV Duplicate Cleaner v3.1.5 — By Jason Wu

找出重複的照片與影片，安全地整理。**永遠不直接刪除**——只把你勾選的檔案移動到「待刪除」資料夾，確認沒問題後再由你自己刪。

系統需求：Windows 11（x86_64），免安裝、免管理員權限、不開瀏覽器。

---

## 快速開始（3 步）

1. 解壓 7z，雙擊 `PV Duplicate Cleaner.exe`。
   - 首次執行若出現 SmartScreen 提示，選「仍要執行」（未簽章程式的正常提示）。
   - 第一次開啟若問要不要安裝 ffmpeg，選「是」：自動下載約 110MB 到程式旁邊的 `bin` 資料夾，裝完狀態變綠即可。ffmpeg 是影片與 HEIC/TIFF/AVIF 分析需要的，沒有它照片照常掃、影片會跳過並在掃完時列出警告。
2. 選資料夾 → 按「開始 AI 掃描」→ 逐組審核勾選（預設已幫你勾好建議刪除的候選，保留的那張不勾）。
3. 按「移動到待刪除資料夾」。檔案只被**移動**到掃描資料夾旁邊的「待刪除_日期_名稱」資料夾；確認無誤後再自行清空。移錯了按「還原上一動作」搬回。

---

## 掃描流程（三階段）

掃描進度會依序顯示三個階段，右邊固定顯示已用時間：

| 階段 | 做什麼 |
|---|---|
| Part 1/3 特徵掃描 | 逐檔讀取照片/影片特徵（雜湊、EXIF 時間、GPS、尺寸）。大照片先縮圖再比對，速度快且分組結果不變。 |
| Part 2/3 分組比對 | 把相似的檔案分組，判定每組保留哪一張。 |
| Part 3/3 片段偵測 | 找「一支影片是另一支的片段」的組（音訊指紋＋視覺確認）。進度顯示目前檔名；單檔逾時會跳過並列入報告，不會卡住整體。 |

- **停止**：隨時可按，立即生效；已完成的部分結果照常顯示。檔案很多時會自動分批並寫檢查點，中途停止或關閉後重掃同一資料夾會自動續跑。
- **全速／省資源模式**：預設全速（用全部 CPU 核心，但優先權調低，不拖慢系統操作）。掃描中可隨時勾「省資源模式」限流（徽章顯示「省資源模式（限流中）」），取消即回全速，進度不中斷。邊用電腦邊掃、或筆電怕熱怕吵時用省資源。
- **完成後**：可選保持喚醒（預設）／睡眠（完成後 30 秒倒數，可取消；按停止或出錯不會睡）／不動作。掃描與移動進行中自動阻止系統睡眠。
- **掃描範圍**：全部（照片＋影片）／只掃照片／只掃影片；最低相似度可調（預設 97%）。

## 審核：保留與勾選規則

- 每組左邊是建議**保留**（綠色），其餘是候選刪除。預設只勾候選、保留不勾。
- 保留的判定順序：**時間戳記正確性第一**（EXIF／影片拍攝時間 ＞ Takeout JSON 日期 ＞ 無日期），同級比 EXIF 完整度、非複製檔名、日期較早、解析度、檔案大小。理由：日期錯會破壞歸檔，被壓縮過的備份畫質救不回來。
- 保留只是建議：每張都有勾選框，可改勾保留那張、取消候選（例如已編輯版比較好看想留原圖，反之亦然）。**每組至少留一張**，全勾會擋下。
- 相似度分級：**100%** 完全相同；**97–99%** 幾乎相同（重新壓縮、縮放、旋轉、調亮）；**90–97%** 高度相似，可能是連拍或同場景，**只能手動看，不要整批勾**。
- 連拍照片拍攝時間不同，不會直接判重複。保留與候選日期不同時標「日期不同，需人工確認」且預設不勾，要刪請逐張確認。
- **片段組**（一支是另一支的片段）預設**不勾**，確認真的不要短版再勾；組內標示片段在原片的位置（offset）。
- **損壞/空檔/錯誤副檔名**只列報告，永不移動。
- 不想再看到的組按「忽略此組」，之後重掃自動隱藏；檔案內容變了會自動重新出現。
- **保護資料夾（Reference）**：把封存原件/相簿資料夾加入保護，裡面的檔案永遠保留、不能勾、永不被移動。適合「備份庫 vs 待整理區」比對：只刪待整理區那份。

## 篩選按鈕（每個都顯示待處理組數）

| 按鈕 | 用途 |
|---|---|
| 全部 | 所有重複組 |
| 100% / 97–99% / 90–97% | 依相似度分級，先處理 100% 最安全 |
| 只看照片 / 只看影片 | 依媒體類型 |
| 建議優先處理 | 可省空間大、把握高的組，先清這些 |
| 只看無 EXIF | 沒有拍攝時間的照片（截圖、編輯版等），需人工判斷日期 |
| 只看截圖 | 自動分類的截圖組 |
| 片段組 | 影片片段偵測結果，預設不勾 |
| 已忽略 | 查看/取消之前忽略的組 |

排序可選相似度、可省空間、組內張數、檔名。左側欄總覽/照片/影片與篩選連動。

## 常見情境

### Google Takeout 整理
1. [Google Takeout](https://takeout.google.com) 只選 Google 相簿匯出，解壓。**Takeout 原檔先留著當備份，不要刪。**
2. 掃描解壓後的資料夾。無 EXIF 的照片會自動讀旁邊的 JSON 日期（photoTakenTime）當拍攝時間，不改原檔；相簿副本組預設不勾，先確認再處理。
3. 移動到待刪除後，去 Google 相簿用檔名＋拍攝日期對照刪除同一批。至少等 **7 天**確認沒刪錯，再清空垃圾桶（垃圾桶約保留 30 天）。

### 手機備份去重
把手機匯出的照片和電腦既有備份放一起掃，或把既有備份設為保護資料夾、只掃新匯入區——重複的只會刪新區那份，備份庫永遠不動。

### 副本 (1) 處理
檔名像誤複製的（`IMAG0176(1).jpg`、`- 複製`、`- Copy`、`副本`）會優先列為候選刪除，保留原始檔名那份；除非副本的 EXIF 明顯更完整（原檔被剝掉資訊），才會改保留副本。掃完用「100%」篩選整批確認即可。

### 片段組
手機剪輯或自動精華常產生「原片＋短片段」。片段組預設不勾，逐組確認短版真的不需要再勾；不確定就忽略此組，下次掃描不再出現。

### 快取重掃
第二次掃同一資料夾會快很多：分析特徵存在程式旁的 `scan-cache.bin`（約每張 2KB，3349 張約 7MB），檔案沒變就直接用。可在畫面上關閉「快取加速重掃」或按「清除快取」。快取格式升級時會自動重建，首次重掃較慢屬正常。

---

- 片段偵測效能（v3.1.4）：指紋只解碼前 600 秒音訊並寫入快取，重掃免重算；600 秒之後的片段音訊比對找不到（視覺備援不受影響）。

## 安全保證

- **永不直接刪除**：唯一動作是移動到「待刪除」資料夾，可還原上一批；同名檔案自動改名（`檔名_1.jpg`）不覆蓋。
- 每組至少保留一張；保護資料夾內檔案永不移動（介面停用勾選＋後端再擋一次）。
- 移動前逐檔再驗證（存在/大小/修改時間），掃描後被改過或不見的跳過並列出；每次移動自動產生 CSV 操作清單（manifest，含原路徑/新路徑/保留者/相似度）可稽核。
- 不上傳任何檔案、不連 Google 帳號、不寫 `%TEMP%`。設定、快取、忽略清單都在 exe 旁邊；WebView2 快取在 `%LOCALAPPDATA%\PV Duplicate Cleaner\WebView2`（所有版本共用一份）。

## FAQ

**ffmpeg 裝不起來？**
先用 App 內的自動安裝（雙來源下載、各重試 3 次、顯示速度）。仍失敗就雙擊套件裡的 `install-ffmpeg.exe`（獨立備援，行為相同：下載到 `bin` 資料夾並驗證版本與 chromaprint）。再不行可用 winget：`winget install Gyan.FFmpeg`。裝完回 App 按「自我檢測」確認。沒有 ffmpeg 時影片跳過、照片不受影響。

**支援哪些格式？**
照片 JPG/JPEG/JFIF/PNG/GIF/BMP/WebP/HEIC/HEIF/TIFF/AVIF；影片 MP4/MOV/MKV/AVI/WebM/M4V/MPG/MPEG/WMV/3GP/TS/MTS/M2TS/FLV。HEIC/TIFF/AVIF 與影片分析需要 ffmpeg。

**掃描卡住或太慢？**
進度會顯示目前階段與檔名；單檔處理逾時會自動跳過並列入報告。想中斷直接按「停止」，立即生效。檔案很多（>5000）自動分批＋檢查點，停了重掃會續跑。

**快取檔可以刪嗎？**
可以，`scan-cache.bin` 在 exe 旁邊，刪掉或按「清除快取」即可，下次掃描自動重建（較慢一次）。

**移動後反悔？**
按「還原上一動作」把上一批搬回原位置（不覆蓋）。「開啟待刪除資料夾」可直接查看待刪除內容。

**報告在哪？**
掃描報告可匯出 CSV（exe 旁 `duplicate-report-*.csv`）；每次移動的 manifest CSV 在待刪除資料夾旁。損壞/空檔/逾時檔在掃描結果的報告區列出（只報告、不移動）。

**顯示比例？**
支援 100% 與 200% DPI，介面跟著縮放不裁切。右上角可切深/淺色與中/EN。

## 套件內容

- `PV Duplicate Cleaner.exe`：主程式
- `install-ffmpeg.exe`：ffmpeg 手動安裝備援（正常用 App 內自動安裝即可）
- `README.md`：本檔（使用說明）
- `design.md`：維護準則（開發者文件，僅在 GitHub repo，不含在發行套件）

---

# PV Duplicate Cleaner v3.1.5 — By Jason Wu (English summary)

Finds duplicate photos/videos and moves ticked files to a review folder — **never deletes directly**. Windows 11 x86_64, no install, no admin rights.

1. Extract the 7z, run `PV Duplicate Cleaner.exe` (SmartScreen: "Run anyway"). Accept the ffmpeg auto-install prompt (about 110MB into `bin/` beside the exe) for video and HEIC/TIFF/AVIF analysis; photos work without it.
2. Pick a folder → Start AI Scan (Part 1 feature scan → Part 2 grouping → Part 3 partial-clip detection; Stop works immediately, eco mode can be toggled mid-scan) → review groups (keeper chosen by most-correct timestamp first; candidates pre-ticked, keeper not; at least one keeper per group; 90–97% and clip groups need manual review and start unticked).
3. Move to review folder, verify, then delete yourself. Undo restores the last batch; every move writes a CSV manifest; protected (Reference) folders are never moved.

Filters show pending group counts (All / 100% / 97–99% / 90–97% / Photos / Videos / Priority / No EXIF / Screenshots / Clips / Ignored). Accidental copies (`(1)`, `- Copy`) are delete candidates first unless their EXIF is more complete. Re-scans are fast via `scan-cache.bin` beside the exe. Manual ffmpeg fallback: `install-ffmpeg.exe` in this package.
