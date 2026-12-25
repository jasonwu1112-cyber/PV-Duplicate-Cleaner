# Design.md — PV Duplicate Cleaner 維護準則

> 唯一準則語言：繁體中文。本檔只收程式維護規則（含 §11 v3.1 功能規格，已實作）；使用者操作說明與 Google Takeout SOP 在 README.md。
> 原則：規則與教訓只寫一次，過時敘述直接刪，不留矛盾版本。本檔僅在 GitHub repo，不含發行套件。

## 1. 實作現況

- 主力：**Go + Wails v2**（v2.0 起，v3.0 2026-12-14 全面稽核定版，現行 **v3.2**，2026-12-25 文件合併定版＋效能改善，核心行為凍結不變；前版 v3.1.6），原生視窗，exe 約 11.9MB（Wails GUI 上限 13MB）、冷啟動 <1 秒、零 `%TEMP%` 寫入、不開瀏覽器。v3.0 核心行為凍結（相似度分級、時間戳記優先、永不直接刪除、Reference/Ignore/再驗證/manifest、快取、WebView2 LocalAppData 共用不改語意），僅做稽核缺口修復：panic 防護（engine worker/ScanFolder/app goroutine 三層 recover，單檔損壞不拖垮整批）、manifest 寫入失敗可見、掃描 ETA（真實速率推估）、鍵盤 focus-visible、ffmpeg 檢查中標籤 i18n 化。
- v3.1（2026-12-25，Jason 核准 P1+P2，規格見 §11，目標安全＞簡潔＞快速、錯誤影響封頂只列組／只報告／預設不勾）：BLAKE3＋MD5 雙寫 exact hash、EXIF 時間＋GPS 同組（≤2s＋≤50m＋phash）、截圖分類篩選、損壞/空檔/錯誤副檔名報告（只報告不移動）、影片片段偵測（chromaprint 音訊指紋＋視覺確認 ≥85%、Clip Offset、預設不勾＋全選不勾；無 chromaprint 自動視覺備援）。AI 語意比對不做（同類工具對照 Czkawka/dupeGuru/VDF 後裁決）。
- v3.1.1：省資源掃描中動態切換（原只在 StartScan 讀一次）、保持喚醒縮小、Part x/y 階段顯示（Part 1 特徵掃描／Part 2 分組比對／Part 3 片段偵測）。
- v3.1.2：副本 (1) 優先刪除（見 §2.2）、快取瘦身 codec v5（Small 32×32 4-bit packed、Color 48 raw bytes、gzip BestCompression、magic `PVCACHE3` 舊快取自動重建並 UI 提示；合成 3349 張 75MB→7.44MB）、篩選按鈕顯示組數（11 鈕與可見清單共用 predicate，0 組淡化不隱藏）。
- v3.1.3：Part 3 卡死修復（配對剪枝粗掃先淘汰、視覺樣本每支只預抽一次 ≤24 幀、每檔硬 timeout 逾時 kill 只報告跳過、ffmpeg 上限 4 程序、逐檔進度＋檔名心跳）與停止無反應修復（停止獨立非同步、立即「停止中…」、cancel kill 進行中 ffmpeg、主程序保持 normal 優先權只降 ffmpeg 子程序、留 2 核給 UI；原整程序 below-normal 餓死 UI）。
- 系統需求：Windows 11 x86_64/AMD64（arm64 自行編譯）、WebView2 Runtime（Win11 內建）；磁碟 exe 約 12MB＋ffmpeg 約 110MB（選用，`bin/` 可跨版本複製）＋掃描快取。未簽章 exe 首次可能 SmartScreen 提示選「仍要執行」（plain 無混淆不觸發 Chrome 誤判）；本工具不連 Google 帳號，相簿端刪除人工對照。
- v3.1.4：Part 3 效能修復（真機 28/554 已 13 分 41 秒，v3.1 全程 <10 分）：worker 核心數-2（上限 16，留 2 核 UI，省資源 gate 照常，原上限 4 太低）、指紋解碼上限前 600 秒＋首音軌 mono 11025Hz（600 秒後片段音訊找不到，文件明示）、MD5 相同影片共享一次指紋/樣本、指紋與視覺樣本 Phase A 後立即寫入 scan-cache（codec v6/PVCACHE4，舊快取重建一次）、視覺確認幀 hash 跨配對 memoise、±1 秒重試只在邊界相似度、已是候選的片段跳過 Phase B、進度加 ETA。icon（重疊卡片＋照片＋播放鈕，16–256 ICO）與 VersionInfo（ProductName/FileVersion 3.1.4/CompanyName Jason Wu/Copyright）以 goversioninfo 嵌入主程式與 install-ffmpeg.exe（resource_windows_amd64.syso，go:generate 可重產）。
- v3.1.5：「開啟」按鈕照片/影片靜默失敗修復——rundll32 url.dll,FileProtocolHandler 對含空格/中文路徑失效且錯誤被吞，改 ShellExecuteW（寬字串路徑、錯誤碼回 UI 明示），開啟資料夾同路徑；VersionInfo 同步 3.1.5。
- v3.1.6：「選擇資料夾」上次路徑已移動不存在時，Wails OpenDirectoryDialog 因 DefaultDirectory 不存在直接報錯、選取視窗不跳出；修法開 dialog 前 `existingDirOrFallback` 逐層往上找存在父目錄、全不存在退家目錄，掃描/保護資料夾共用同一 SelectFolder；VersionInfo 同步 3.1.6。
- v3.2：文件合併定版（功能規格併入本檔 §11、Takeout SOP 併入 README.md 雙語對等、新增 MIT LICENSE）＋效能改善；核心行為凍結不變。
- 版本歷程摘要：v1.x Python（退役）→ v2.0 Go+Wails → v2.2 Takeout JSON 日期 → v2.3 保留可改選 → v2.5 防睡眠/分批檢查點 → v2.6 分組效能 → v2.7 時間戳記優先 → v2.8 穩健保存 → v2.8.1 WebView2 快取共用 → v3.0 正式版 → v3.1 片段/GPS/截圖/損壞報告/BLAKE3 → v3.1.1 省資源動態/階段顯示 → v3.1.2 副本優先/快取瘦身/篩選組數 → v3.1.3 Part 3 timeout/停止修復 → v3.1.4 Part 3 效能/icon/版本資訊 → v3.1.5 開啟按鈕 ShellExecuteW 修復 → v3.1.6 選擇資料夾不存在路徑 fallback → v3.2 文件合併定版/效能改善。
- 過渡版：Python v1.7.1（tkinter），功能完整但違反準則 10.1（onefile 解壓 `%TEMP%`、35MB、啟動 2–3 秒），不再以 Python 路線追求瘦身或啟動速度；語意比對（NPU）僅此版可用。
- 舊 Go 備用版（`go-app/`，127.0.0.1 瀏覽器介面）已退役，違反禁瀏覽器規則。

## 2. 核心規則（絕對不能破）

### 2.1 永遠不直接刪除
程式絕對不能直接刪除任何照片或影片；唯一允許的動作是把使用者勾選的檔案**移動**到「待刪除」資料夾。

### 2.2 保留規則：最正確時間戳記優先（v2.7，Jason 2026-12-14 決策）
- 理由：以前備份可能開啟壓縮，畫質損失不可逆；日期正確性優先於解析度與檔案大小，錯日期會破壞歸檔。
- 照片與影片統一排序（v3.1.2 修訂，Jason 2026-12-25「(1)(2) 都是不小心複製的副本優先刪除，除非 EXIF 真的是副本才完整」）：日期品質 → **EXIF 完整度**（tag 計數，副本 EXIF 更完整才保留副本）→ **非複製檔名** → 日期值（較早者優先）→ 解析度 →（影片時長）→ 檔案大小 → 清晰度 → 格式加分。日期品質：照片 EXIF／影片 container creation_time 最高、Takeout JSON sidecar 次之、無日期或無法解析最低。影片無 container 時間時讀 sidecar JSON（與照片相同）。
- 複製尾綴偵測（engine `isCopyName`）：`(1)(2)` 無/有空格、`（N）`、`- 複製`、`副本`、`- Copy`、`_copy`；僅尾綴 1–3 位數字，`IMG(2024)` 與中段括號不算（v3.1.2 前只認 ` (1)` 有空格，Takeout `IMAG0176(1)` 漏偵測且檔名品質排大小之後，466KB 副本贏 462KB 原檔，真機截圖證據）。
- 保留只是建議：組內每一張（含左邊保留）都有勾選框，使用者可改勾保留那張、取消候選，改保留右邊（例：已編輯版評分較高但想留原圖）；每組至少留一張，全勾會擋下提示；保留被移走後第一候選自動遞補為保留（v2.3）；預設只勾候選、保留不預勾，標籤顏色跟勾選狀態（勾=紅候選刪除、保留=綠、未勾候選=灰）；側欄開始掃描（總覽）/照片/影片與篩選全部/只看照片/只看影片雙向連動（v2.4，v3.2 總覽與開始掃描合併一項）。

### 2.3 相似度分級（不要改數字）
- 100%：完全相同（檔案雜湊或感知雜湊一致）。
- 97–99%：幾乎相同，通常是重新壓縮、縮放、旋轉、調亮。
- 90–97%：高度相似，可能是連拍或同場景，**只能手動審核**，不自動建議刪除。
- 90% 以下：不列出。

### 2.4 EXIF 時間保護
兩張照片拍攝時間不同時不直接判重複，降級為「相似」讓使用者自己看。連拍很像，但不是同一張，不能誤刪。日期來源：EXIF 優先，無 EXIF（截圖、AVIF/HEIC、編輯版）自動讀 Takeout 旁邊的 JSON（photoTakenTime，含 .supplemental-metadata.json 命名）當拍攝時間，唯讀不改原檔；兩者都沒有時 UI 標「無 EXIF」，篩選有「只看無 EXIF」。位元組完全相同（MD5）不受日期守門影響，仍判 100%。

### 2.5 同名不覆蓋、移動後路徑更新
- 移動時待刪除資料夾已有同名檔案，自動改 `檔名_1.jpg`、`檔名_2.jpg`；覆蓋等於靜悄悄刪照片，絕對不允許。
- 移動完程式內每張照片路徑立刻更新成新位置，「開啟檔案」必須開新位置（2026-12-10 曾出此 bug）。

### 2.6 待刪除資料夾與操作
- 位置：掃描資料夾**旁邊**（如 `待刪除_20261210_Pictures`），不在裡面；掃描時跳過所有 `待刪除_*`，否則下次又掃回來。
- 「開啟待刪除資料夾」：開上一批的待刪除資料夾，找不到時找掃描資料夾旁最新的 `待刪除_*`；移動完成後跳 confirm 詢問是否開啟查看。
- 「還原上一動作」：上一批移動搬回原位置，永不覆蓋、失敗的留在還原紀錄可重試、資料夾空了自動移除，前端還原移動前的群組畫面。

## 3. 掃描與效能

- 掃描範圍：全部（照片＋影片）／只掃照片／只掃影片，設定存 `scanMode`（舊 `includeVideo` 自動遷移）。
- 進度：0–100% 進度條 + 已掃/總數 + 目前檔名與階段（照片比對 / 影片抽格比對），可隱藏；已用時間固定在進度列最右邊、每秒更新一次（獨立元素防閃爍），完成後摘要卡與狀態列顯示分析時間（後端計時 `elapsedSec`）。停止按鈕隨時可中斷，中斷後顯示已比對部分，總數寫「已比對幾張 / 總共幾張」。
- 照片速度：大照片先 area-average 縮到最長邊 768px 再算 7 種 variant hash（12MP 實測 6.3s → 0.94s/張）；≤768px 維持原生解析度、hash 與 Python 版一致。分組不受影響（每份拷貝走同一管線）；golden 測試對大圖放寬 hash 距離容忍，分級與相似度仍嚴格斷言。
- 預設全速模式（省資源為選用、預設關閉）：照片全部 CPU 核心平行（上限 32）、影片抽格上限 8，掃描期間程序優先權 below-normal，CPU 可跑滿 95–99% 又不拖慢系統；省資源模式 2 個 worker。GPU 加速不做：DirectML 需 CGO、WebGPU 要把引擎搬進前端，都違反輕量原生準則。
- 防睡眠與完成後動作（v2.5）：掃描與批次移動進行中以 `SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED)` 阻止系統睡眠（專用鎖定 OS thread 持有、syscall/NewLazyDLL；失敗記錄並提示但不擋掃描；非 Windows no-op）。「完成後」選項存 settings `afterAction`：保持喚醒（預設，完成釋放回 idle 電源計畫）／睡眠（完成後釋放防睡眠、跳 30 秒倒數對話框可取消或立即睡眠，`SetSuspendState` 非強制睡眠；使用者停止或掃描錯誤不睡）／不動作（不防睡眠）。移動批次只防睡眠、不自動睡眠（使用者還要審核結果）。
- 分組階段效能（v2.6，修 3349 張卡 100% 10 分鐘）：分組是 representative O(n²)，每對 ClassifyPhoto 必須先做 hash 預篩（p>10、或 d>14 且非 p≤5&&ah≤6 路徑 → 直接 none，不算 color/pix），通過才算完整 BestDistances，分類結果與舊版完全一致；Small 特徵存 []byte（28KB/張，3349 張約 92MB；舊 []float64 約 733MB 與使用者截圖 753MB 吻合）。分組階段必須回報進度（PhaseProgress → scan:progress Stage="grouping"，前端顯示「分組比對中 done/total」），停止按鈕在分組階段可中斷並回部分結果；worker pool 送 jobs 一律 select stop。迴歸測試 `engine/grouping_test.go` 合成 3349 張隨機 hash 照片斷言 <10 秒（實測約 3.9 秒）。
- 大量檔案分批分析（v2.5）：檔案數 >5000 自動拆 3 批、>20000 拆 5 批（全路徑排序、連續均分），逐批掃描、進度顯示第 N/M 批與整體進度，批間 `GC + FreeOSMemory` 釋放解碼緩衝、只保留 hash/特徵；分組在全部批次完成後全域進行，跨批重複不漏組。每批完成寫檢查點到 exe 同層 `scan-checkpoint/`（meta.json + batch-N.ckpt.gz，照片 Small 特徵量化 1 byte/格；不寫 %TEMP%），停止/當機/關閉後重掃同資料夾同選項同檔案清單自動續跑未完成批次，檔案清單或選項改變則檢查點作廢重掃；全部完成自動刪除檢查點。停止按鈕保留已完成批次的結果（部分分組照常顯示）。
- Hash 快取增量掃描（v2.8）：快取檔 `scan-cache.bin` 放 exe 同層（不寫 %TEMP%、不寫掃描資料夾），key=絕對路徑+檔案大小+mtime，存照片特徵（7 variant hash/color/Small byte/日期/尺寸/MD5）與影片特徵（MD5/duration/尺寸/frame hashes/日期），複用檢查點 binary codec（checkpointVersion 3，含 ModTime；舊檢查點自動作廢重掃）。命中跳過解碼/抽格，未命中計算後寫入；大小或 mtime 變了自動失效；快取損壞/版本不符自動重建不 crash；寫入失敗不擋掃描（原子寫入 .tmp 後 rename）。MD5 相同而未抽格的影片不入快取（原件消失後不能讓無 frame 拷貝假裝抽格失敗）；抽格失敗的影片有快取且重掃仍列 video_failed。設定 `cacheDisabled`（反向欄位，舊設定檔預設開），UI 可開關（預設開）、清除快取，完成訊息顯示「快取命中 x/y」。合成測試 41 張：首掃 4.85s、快取重掃 19ms、命中 41/41（`engine/safety_test.go`）。
- Reference 保護資料夾（v2.8）：設定 `referenceDirs` 持久化（可多個）。Reference 內檔案照常納入比對，但永遠是保留者（勾選框停用、標「保護區」）、永不成為候選、永不被移動（移動時後端再擋一次，雙重保險）；組內多個 Reference 全部保留（ExtraKeeps），只列非 Reference 候選；整組 Reference 列出但無候選、標「受保護」。路徑比對大小寫不敏感、處理尾斜線，同前綴的兄弟資料夾不誤判（engine `IsReferencePath`）。
- Ignore 清單（v2.8）：每組「忽略此組」以組內檔案 MD5 集合（排序後 hash）為 key 存 exe 同層 `ignore-groups.json`；之後掃描同組自動隱藏（「已忽略」篩選可查看/取消忽略），不計入候選數與可省空間；任一檔案內容變了（MD5 集合不同）自動重新出現。
- 移動前再驗證 + 操作清單（v2.8）：掃描記錄每檔 mtime；按移動時逐檔重查存在、大小、mtime，不一致/不存在/Reference 一律跳過並在結果明確列出（路徑+原因），其餘照常移動、不 crash。每次移動自動在**待刪除資料夾旁**（不在裡面，還原清空待刪除資料夾時 manifest 仍在）產出 CSV manifest `<待刪除資料夾>_manifest-YYYYMMDD-HHMMSS.csv`：時間、原路徑、新路徑、大小、MD5、日期/日期來源、保留者路徑、相似度、理由；UTF-8 BOM。與既有「匯出 CSV」（掃描報告，exe 同層 `duplicate-report-*.csv`，含全部組別）區分：manifest 是單次移動的稽核紀錄。
- 日期衝突標記（v2.8）：保留者與任一候選都有日期且日期不同（不同瞬間）時，該組標「日期不同，需人工確認」，候選預設不勾選、「全選候選」也不勾（避免時間戳記優先自動裁決誤刪；人工仍可逐張勾）。
- 支援格式（全格式實測，`engine/formats_test.go` 用 ffmpeg 產生每種格式驗證分組）：照片 jpg/jpeg/jfif/png/gif/bmp/webp/heic/heif/tif/tiff/avif（jfif 走 JPEG 解碼+EXIF，tiff/avif/heic 走 ffmpeg；HEIC 本機 ffmpeg 無 heif muxer 無法產生，已由使用者 Windows 實測分組成功）；影片 mp4/mov/mkv/avi/webm/m4v/mpg/mpeg/wmv/3gp/ts/mts/m2ts/flv。

## 4. ffmpeg

### 4.1 偵測與呼叫
- 偵測不能只看 PATH：winget 裝完 PATH 要重開視窗才生效。順序：exe 同層 `bin/` → exe 同層 → 登錄檔 Machine + User Path → 常見安裝位置（`Program Files\ffmpeg\bin`、winget 安裝包目錄、WinGet\Links）→ `where ffmpeg`。重新檢查時先刷新 PATH 再偵測；winget 說「已安裝」不代表 App 找得到。
- 偵測結果只快取「找到」；「找不到」不快取，每次重新偵測（教訓：`sync.Once` 快取空結果，裝完按自我檢測還是說找不到，非重開 App 不可）。
- 所有 ffmpeg/ffprobe 呼叫用偵測到的**完整路徑**，不叫裸名稱（教訓：v1.6 偵測說已安裝，抽格/probe/自測/縮圖叫裸名稱，60 支小米攝影機影片全數抽格失敗）。
- console 子程序（ffmpeg/ffprobe）一律不跳 CMD 黑窗：Go `SysProcAttr{HideWindow: true}`，**GUI 影片縮圖也不例外**（v1.7.1 教訓：縮圖漏帶，切換視圖每張縮圖跳一次黑窗）。**例外：explorer.exe / rundll32 禁止 HideWindow**——SW_HIDE 被 Explorer 繼承，資料夾開成隱形視窗、按鈕看似沒反應（v2.0.8 教訓）；它們是 GUI 程序，不加也不會有 CMD 視窗。

### 4.2 安裝：App 內自動下載為主
- 開 App 直接檢查 ffmpeg；缺了問要不要裝。選「是」由 App 自己下載到 exe 同層 `bin/`、解出 ffmpeg.exe + ffprobe.exe、刪 zip、自動自我檢測，進度（`ffmpeg:install` 事件）顯示在狀態列，含 MB/s（整體平均、每秒至少更新一次）。選「否」只分析照片，不再一直問。不要叫使用者手動跑 script：直接跑 `.ps1` 會被 Windows 執行原則擋下；手動備援是雙擊套件內的 `install-ffmpeg.exe`（Go 小工具，`wails-app/cmd/install-ffmpeg/`，2026-12-25 取代 bat+ps1 雙檔，Jason 指示單一 exe；行為與 App 內安裝一致：雙來源各重試 3 次、進度 MB/s、解壓到 exe 同層 `bin/`、驗證版本＋chromaprint muxer 並明示、零 %TEMP%、plain 無混淆、console 視窗停留按 Enter 關閉；已有可用 ffmpeg 先驗證不重裝）。舊 bat/ps1 移 `archive/` 保留，不再打包。
- 多來源 + 重試：依序試 gyan.dev essentials 與 BtbN GitHub win64 gpl，每來源失敗重試 3 次（間隔遞增）、帶瀏覽器 UA，全部失敗才開 winget 備援視窗；錯誤訊息寫明試了幾個來源與各自錯誤（教訓：gyan.dev 在使用者那台回 HTTP 503，單一來源直接宣告失敗）。
- 開看得見的 console 視窗用 `cmd /c start "標題" powershell.exe ...`，不要直接 spawn powershell.exe（教訓：Go `exec.Cmd` Stdout/Stderr 為 nil 時子程序 stdio 接 null device，帶 CREATE_NEW_CONSOLE 視窗仍全黑無輸出，實測兩次）；launcher 本身 HideWindow，start 自己建 console 給正確 handles。備援 PowerShell 帶 `-NoExit`，失敗時視窗不消失。
- ffmpeg 不打包進 7z：bin 約 93MB（7z 後）會讓安裝包從 3.5MB 變約 97MB 且需內建 7z 解壓；維持 App 內下載（約 110MB 一次），`bin/` 可跨版本複製。

### 4.3 影片抽格與失敗透明化
- 影片一定要能分析；沒裝 ffmpeg 時 GUI 顯示狀態（已安裝/未安裝），掃描完有影片被跳過要跳警告講清楚，**絕對不能靜悄悄跳過**。
- 抽格輪流試多種方法，全部失敗才放棄：M1 每秒一格（scale 用 -2 保證偶數高，避免 mjpeg 奇數高報錯）、M2 第 1 秒單格（不用 fps 濾鏡）、M3 第 1 秒單格不縮放存 PNG（不經 scaler 與 mjpeg 編碼器）、M4 快速 seek 中間一格 PNG。Wails 版用 `image2pipe` 輸出到 stdout 解碼，**不寫暫存檔**。
- 比對效率：MD5 相同不用抽格；抽格最多 4 格、縮到 320 寬；先順序比對，順序平均 <97% 才逐格最佳匹配。抽格平行做，每抽完一支 tick 一次進度（MD5 相同的直接 tick），進度條才會在抽格階段跟著走，不會卡 50% 突然跳 100%。
- 失敗要講清楚：記下抽格失敗影片（`video_failed` + `video_failed_files`，最多列 5 個檔名 + ffmpeg 真正的 stderr 錯誤），掃完跳警告；抽不到格不能變成 0% 相似自己一組讓使用者不知道沒比對到。
- 「自我檢測」按鈕：用 ffmpeg 產生 1 秒測試影片再抽一格，確認真的能解碼（只看 `ffmpeg -version` 不夠，有些裝了卻解不開影片）；失敗講清楚並建議重裝。
- 測試基準：3 支 60 秒 HEVC 同場景影片分成一組（相似度 99.1–99.5%）；損壞假 mp4 進 `video_failed`，錯誤是 ffmpeg 真正錯誤（如 moov atom not found）。

## 5. 語意比對（NPU，Python 版；Wails 暫緩）

- 可選、預設關閉；絕不自動下載模型、不在安裝流程自動裝 onnxruntime。只有 onnxruntime 已安裝且使用者自行放入 `models/clip-vision.onnx` 時可用，否則選項停用並說明原因，退回 dHash。DirectML 同時支援 AMD 與 Intel，不分兩套。
- Wails 暫緩原因：ONNX Runtime Go binding 需要 CGO，與準則 10.1 免 CGO 衝突；Wails UI 不出現語意比對字眼。
- Python 版流程：開 App 與開說明時背景偵測 NPU（PnP 裝置 AI Boost / Ryzen AI / Hexagon / NPU / Neural，CPU 型號 Core Ultra / Ryzen AI / Snapdragon X），結果顯示在設定面板與說明對話框；沒 NPU 也可裝，但先警告會用 GPU（DirectML）或 CPU、速度較慢，按「繼續」才裝。一鍵安裝：NPU 檢查 → 裝 onnxruntime（PowerShell，裝完按「繼續」再檢查）→ 下載模型（85MB，帶進度、可停止，先到暫存檔）→ 搬進 `models/clip-vision.onnx` → 驗證（大小 + onnxruntime 能載入）→ 重新檢查啟用。下載或驗證失敗刪不完整檔案並講清楚原因。

## 6. 介面設計

- Eclipse 風格：左側側欄（寬 264px）+ 圓角卡片 + 深色為主。深色：背景 `#0F1115`、側欄 `#171A21`、卡片 `#1C1F27`、邊框 `#2A2E3A`、文字 `#E8EAF0`、次要文字 `#9AA0B0`、重點橘 `#FF8A00`。淺色同版面：背景 `#F5F5F7`、側欄/卡片 `#FFFFFF`、邊框 `#E5E5EA`、文字 `#1D1D1F`、次要文字 `#6E6E73`、重點橘 `#FF7A00`。
- 右上角亮/暗切換 + 中文/EN 切換；切換後掃描結果不清空。按鈕圓角 12、扁平、無邊框；主按鈕橘色白字，次按鈕卡片色深色字。文字對比：深色背景主要文字用白色，次要文字不要太淺的灰（教訓：`#86868B` 在深青 `#007979` 上對比 1.45:1，看不清楚）。
- 側欄項目：開始掃描（總覽合併頁：上方掃描設定、下方總覽統計）、照片、影片（點照片只看照片組，點影片只看影片組）。參數常駐側欄底部（標題「參數」/ Parameters：主題、最低相似度、掃描範圍、省資源模式、完成後、ffmpeg、語言），值用短字串一行顯示、中英皆不換行，靜態列 + `textContent` 即時更新，不用點開設定頁。
- 排序：相似度高→低、可省空間大→小、組內張數多→少、檔名 A→Z。篩選（v3.1.2 起每鈕顯示「N 組」、與可見清單共用 predicate、0 組淡化不隱藏）：全部、100%、97–99%、90–97%、只看照片、只看影片、建議優先處理、只看無 EXIF、只看截圖、片段組、已忽略。
- 高 DPI：WebView2 處理縮放；視窗預設 1280x820、最小 1100x700，內容可捲動，不寫死固定像素寬度。

## 7. 打包與版號

- 目前版本：**v3.2（Wails）— By Jason Wu**。App 名稱統一 **PV Duplicate Cleaner**；視窗標題、側欄、README、exe 檔名、7z 檔名、裡面資料夾名一起改，不只改一個。
- 打包格式 **7z**（LZMA2 最高壓縮，約 3.6MB，比 zip 小約 22%），現行交付檔 `PV-Duplicate-Cleaner-v3.2-plain.7z`，內容：`PV Duplicate Cleaner.exe`、`install-ffmpeg.exe`（手動備援）、`README.md`（使用者使用步驟與情境）；MIT `LICENSE` 全文內嵌兩支 exe（`--license` 查看）、檔案只進 GitHub repo，`design.md`（本檔）同樣只進 repo、不進發行套件（Jason 2026-12-25 拍板）。舊版移入 `archive/`，專案根目錄只留現行版。
- 編譯（PowerShell，Windows；需求 Go 1.26+、Wails CLI v2.17.2）：`cd wails-app; wails build -platform windows/amd64 -clean -ldflags "-s -w" -trimpath`，成品 `build/bin/PV Duplicate Cleaner.exe`；arm64 改 `-platform windows/arm64`。安裝器：`go build -trimpath -ldflags "-s -w" -o install-ffmpeg.exe ./cmd/install-ffmpeg/`（Linux 交叉編譯 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` 亦可）。
- 建置：**無混淆 plain build**（2026-12-14 定案）：garble 混淆版未簽章 exe 被 Chrome 誤判病毒擋下（zip/7z 皆擋），改 plain 後使用者確認可下載；之後交付預設 plain 7z，不再用 `-obfuscated`/garble。plain exe 11,832,320 bytes（約 11.28 MiB），大於原約 10.6MB 上限，使用者已接受此交付。**不用 UPX、不用 PyInstaller**。Windows exe 只能在 Windows 實測視窗；Linux 只能編譯、驗證 PE 與大小、跑引擎測試。

## 8. 語言

維護文件、UI、README：繁體中文為主，英文在下方輔助。檔名、路徑、程式碼、錯誤訊息專有名詞保持原樣，不翻譯。

## 9. 改版前測試

- 靜態檢查：`go vet ./...`（Linux＋windows/amd64）、`go test ./...`、`gofmt -l` 乾淨、前端 `node --check frontend/main.js`、arm64 交叉編譯、7z 完整性。
- 雜湊一致性：Go 版 dHash/aHash/pHash/顏色/清晰度與 Python 版相同，同一對照片相似度誤差 < 0.1；BLAKE3 exact 分組與舊版逐組一致（golden 對照）。
- 掃描迴歸：3 支 60 秒 HEVC 影片一組（99.1–99.5%）；損壞假 mp4 進 `video_failed` 且錯誤為 ffmpeg 真實錯誤；全格式分組（`formats_test.go`）；3349 張分組 <10 秒、快取重掃命中率不退步；Reference/Ignore/日期衝突行為不變。
- v3.1 功能（§11）：合成 60 秒影片＋10 秒裁段（重編碼、改解析度）成組且 offset 誤差 ≤1 秒、不同內容同長度不成組、無音訊計數正確；同 EXIF 時間＋GPS 不同壓縮成組、同時間不同 GPS 不成組、連拍 5 張同秒同地畫面不同不誤組、無 GPS 行為與舊版一致；截圖分類、損壞報告。
- 移動：同名檔案不同子資料夾移動後都留下來（`_1`、`_2`）不覆蓋；移動後「開啟檔案」開新位置；還原不覆蓋、失敗可重試。
- 版號同步：視窗標題、側欄、README、exe、7z 檔名、裡面資料夾名。
- Wails QA：掃描前後 `%TEMP%` 無 App 殘留、關窗後工作管理員無背景行程、plain build 不混淆（避免 Chrome/Defender 誤判）、exe 約 12MB（Wails GUI 上限 13MB）、冷啟動 <1 秒（Windows 實測）、100%/200% DPI 最小視窗完整顯示。
- 真機未測明列（合成測試只標已驗證範圍，不宣稱修好）：片段偵測在 Jason 真實影片庫的命中/誤判、DPI、冷啟動。

## 10. 開發準則（2026-12-11，硬性規範）

以下兩條是使用者 2026-12-11 定下的開發準則，之後所有開發、重構與編譯都必須遵守。

### 10.1 Go Windows 輕量原生工具（2026-12-14 梳理最佳化版，適用所有 Go exe，含未來 AI agent）

**選型**
- 語言：**Go 首選**（次選 C# .NET Native AOT；Rust 僅用於推論引擎/WASM 沙箱等效能核心模組）。理由：編譯秒級、AI 一次寫對率高、goroutine 適合並發/串流/工具呼叫、單一靜態 exe 交叉編譯。AI agent 瓶頸在 LLM 延遲與 I/O，不在 CPU。
- GUI 分級：現代化介面用 **Wails v2/v3 + WebView2**（單檔前端、Binding 直呼 Go、免 HTTP/埠號、免 CGO）；簡單工程面板（按鈕+Log）用 **Win32 API**（`lxn/win`/`syscall`），零 WebView2 快取；CLI 工具無 GUI。禁止開瀏覽器分頁/127.0.0.1 呈現介面，雙擊 exe 直接出原生視窗。

**體積與打包**
- exe 體積分級目標（`-trimpath -ldflags="-s -w"` plain build）：CLI ≤5MB、Win32 GUI ≤5MB、Wails GUI ≤13MB（框架底層約 10.7MiB，不硬壓）。
- **禁**：PyInstaller `--onefile`、執行期解壓 `%TEMP%`、UPX 加殼、garble 混淆（未簽章混淆 exe 觸發 Chrome/Defender 誤判，2026-12-14 實證）。交付預設 **plain 7z**（LZMA2 最高壓縮），舊版移 `archive/`，根目錄只留現行版；版號在視窗標題/側欄/README/exe/7z/內層資料夾全同步。
- 除廠商必要 dll 外不產生 Runtime 資料夾；外部工具（如 ffmpeg）App 內自動下載到 exe 同層 `bin/`，雙來源各重試 3 次、顯示速度，失敗才給手動備援，不要求使用者自己 build/安裝。

**啟動與介面**
- 冷啟動至可操作 **<1 秒**；Per-Monitor DPI Awareness，圖示全向量（SVG/Canvas），禁點陣圖；預設 1280x820、最小 1100x700，欄位彈性伸縮不寫死像素，100%/200% DPI 完整顯示。
- 專家預設直接可用、選項越少越好；參數常駐側欄即時生效；中英雙語（繁中為主、英文輔助）；錯誤透明化（真實錯誤訊息+路徑+錯誤碼，禁靜默失敗、禁假進度）。

**資料落點（零 %TEMP%）**
- 禁止在 `%TEMP%`/系統暫存區釋放 dll、腳本、執行檔。
- 可攜資料（設定、日誌、快取索引、檢查點、ignore 清單）放 **exe 同層**（`os.Executable()` 解析），設定持久化、損壞自動重建不 crash。
- **WebView2 runtime 快取例外**：放 `%LOCALAPPDATA%\<AppName>\WebView2`，同 App 所有版本共用一份，禁放 exe 同層；不同 App 不共用 profile；前端重要資料不得只存 localStorage。Wails v2 無 browser args API，快取大小靠共用單份控制，不硬湊。

**效能與長任務**
- 預設全速（全部核心）+ below-normal 優先權保桌面流暢，省資源模式選用；worker 數有上限防爆記憶體。
- 長任務必須有真實進度（分階段、done/total、ETA）、可中斷、完成/失敗狀態明確；大規模輸入先以真實量級驗證不假死、不 OOM（如特徵 byte 化、hash 預篩、增量快取）。
- 增量快取：key=路徑+大小+mtime，命中跳過重算，變更自動失效，損壞自動重建，寫入失敗不擋主流程；UI 顯示命中率。

**安全（破壞性操作）**
- 永不直接刪除：移動到隔離/待刪除區，保留還原路徑；每組/每批至少保留一份的守門不可繞過。
- Reference/保護區檔案永不成為候選、永不移動（UI 停用+後端再擋一次）。
- 執行前再驗證（存在/大小/mtime），不一致跳過並回報；每次操作產 manifest（原/新路徑、hash、理由，UTF-8 BOM CSV）可稽核可還原。
- 人工判定結果持久化（ignore 清單），重掃不重複打擾；衝突情境標需人工確認、預設不自動裁決。

**底層與相容**
- DLL 用 `syscall`/`NewLazyDLL` 載入免 CGO；載入前驗證存在，缺檔/失敗 **Fail-Closed** 並輸出路徑與 Win32 錯誤碼。
- 全專案 UTF-8，相容中文/空白路徑；支援 `GOOS=windows` amd64+arm64 交叉編譯；外部程序呼叫用絕對路徑、隱藏主控台視窗（開資料夾類 `explorer.exe`/`rundll32` 例外，不可隱藏）。
- 防睡眠等系統行為用 Win32 API 明確控制，失敗回報但不擋主流程；完成後動作（保持喚醒/睡眠/不動作）由使用者設定，錯誤/中斷永不自動睡眠。

**變更與交付紀律**
- 每次微調只聚焦本次需求，不擅改 CLI 參數、通訊協定、Exit Code；已真機確認版本凍結為基準，一次只改一變因，驗證不穩就還原。
- 改版前測試全過才交付：`go vet`（Linux+windows/amd64）、`go test ./...`、`gofmt`、前端 `node --check`、arm64 交叉編譯、7z 完整性驗證；合成測試只標已驗證範圍，真機未測項目明列，不宣稱修好。
- 交付附 PowerShell 編譯指令與 QA 步驟：`%TEMP%` 無殘留、關窗無背景行程、100%/200% DPI 最小視窗、異常斷線/中斷恢復。

### 10.2 單檔 HTML（手機優先、三段式資料驅動）— 未來開發參考

- 使用者 2026-12-11 說明：HTML 準則是**未來開發參考**，本次 Wails 重建不直接套用。Wails 前端用一般 HTML / CSS / JS（不走三段式 app-data 架構）；三段式架構留待日後獨立 `index.html` 頁面（GitHub Pages 靜態頁等）使用。沖繩行程網頁有自己的規格（完整 HTML 每次輸出），不套用本節的增量輸出規則。
- 三段式架構，**禁止將重複的 HTML 卡片、表格列或清單標籤寫死在 `<body>` 中**：
  1. **`<style>`（固定精簡 CSS）**：使用 CSS Variables（`:root`）統一管理深淺色與強調色。版面網格一律使用 `grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr))` 自動適配手機單欄與桌機多欄，避免撰寫冗長的 `@media` 斷點規則。
  2. **`<script id="app-data" type="application/json">`（純資料區塊）**：所有頁面文案、行程、測試項目、參數或清單，全部收斂為結構乾淨的 JSON 陣列／物件存放在此區塊。
  3. **`<script>`（固定渲染引擎）**：撰寫精簡的 Vanilla JS 讀取 `#app-data` 並動態渲染 DOM（若包進 Wails 則預留呼叫 `window.go` 綁定函式的介面），渲染邏輯定型後不再隨意變動。
- 手機閱讀、高 DPI 縮放（100% / 200%）與防破圖硬指標：
  - 必須包含 `<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`，並設定 `overflow-x: hidden` 杜絕手機或 200% 縮放時出現橫向捲動條。
  - 相對單位與字級：全域基準字級強制 `16px`（`1rem`）起跳（防止 iOS Safari 點擊輸入框自動放大畫面），行高 `1.5 ～ 1.6`；容器內距與元件尺寸優先使用 `rem`、`%` 或 `flex` 自動換行（`flex-wrap: wrap`），**禁止寫死固定像素寬高導致 200% DPI 縮放時文字或按鈕被裁切**。
  - 觸控與操作熱區：所有按鈕、分頁標籤與可點擊元件高度必須 `>= 44px`（`2.75rem`），多顆按鈕在窄螢幕或 200% 縮放下須自動折行排列。
  - 純向量圖示（零點陣破圖）：所有圖示一律使用系統 Emoji 或 5 行以內的極簡內嵌 `<svg>`（搭配 `viewBox`），確保在 100% 與 200% 高解析螢幕下銳利無鋸齒；嚴禁嵌入低解析度點陣圖或冗長 Base64 大圖。
  - 長篇細節或次要資訊一律使用原生 `<details>` 與 `<summary>` 標籤實作摺疊（預設收合次要項、展開重點項），減少手寫開關狀態 JS 與捲動長度。
- 資源內嵌與快速部署紀律：零外部建置依賴，不使用 React / Vue 編譯鏈或外部 CDN，確保離線本機開啟、Wails 內嵌與 GitHub Pages 部署皆開箱即用。
- 對話與微調輸出規則（防省略與省 Token）：當使用者要求「新增、修改內容或調整資料」時，**僅輸出更新後的 `<script id="app-data" type="application/json">...</script>` 完整區塊**（嚴禁使用 `// ... 略` 省略資料），除非明確要求修改版面樣式或渲染邏輯，否則**禁止重複輸出 CSS 與 JS 程式碼**。

## 11. v3.1 功能規格（2026-12-25 Jason 拍板 P1＋P2，已實作）

依據：GitHub 同類工具對照（Czkawka/Krokiet、dupeGuru、Video Duplicate Finder）＋ §2 核心規則、§10.1 開發準則。原則：v3.0 核心行為凍結不動（相似度分級 100/97–99/90–97、時間戳記優先、永不直接刪除、Reference/Ignore/再驗證/manifest、快取、WebView2 LocalAppData）；只加偵測與報告，不改刪除語意；一次一變因、逐項迴歸。目標排序：安全＞簡潔＞快速，錯誤影響封頂「只列組／只報告／預設不勾」，新設定項上限 1 個（片段偵測開/關），其餘零設定。

| 優先 | 功能 | 來源 |
|---|---|---|
| P1 | 影片部分片段偵測 | Video Duplicate Finder audio fingerprint + visual confirm |
| P1 | EXIF 時間＋GPS 同組比對 | senl-1/photo-cleanup `--exif-match` 概念 |
| P2 | 截圖／文件照片偵測分類 | photo-cleanup screenshot detection 概念 |
| P2 | 損壞檔／空檔／錯誤副檔名報告 | Czkawka broken files / bad extensions |
| P2 | BLAKE3 取代 MD5（exact hash） | Czkawka/DupeDoctor 實務 |

不做：AI embedding（§5 已定 Wails 暫緩、CGO 衝突）、空資料夾清理、EXIF 清除、影片轉檔（偏離定位、改原檔風險）。

### 11.1 影片部分片段偵測（P1）

- 問題：整支比對（最多 4 格順序/最佳匹配）抓不到手機剪輯片段、Live Photo 影片段、螢幕錄影裁段——與原片時長差異大，永遠不成組。
- 第二階段（optional pass，預設開、可關）：整支比對完成後，對未成組或跨組影片做片段比對；只新增配對，不移除既有分組（VDF 原則）。進度 Stage="partial-clip"（UI 顯示 Part 3/3），done/total＋ETA、可中斷回部分結果。
- 候選產生（音訊指紋）：ffmpeg 抽音訊 → chroma 指紋（ffmpeg `chromaprint` muxer）；滑動視窗 Hamming 相似度比對，門檻：片段/原片時長比 ≥10%、音訊相似 ≥80%。指紋解碼上限前 600 秒（v3.1.4，600 秒後片段音訊找不到、文件明示），結果入快取（key 同 §3 路徑+大小+mtime），重掃免重算。
- 視覺確認：音訊命中後，在 offset 處抽格與片段抽格比對，frame 相似 ≥85% 才成組；無音訊影片跳過並計數回報（不靜默）。
- 無音訊備援（視覺 offset）：音訊路徑不可用時，對時長比 ≤50% 的影片對，以短片 3 格在長片均勻取樣格中找一致 offset 的連續命中（≥2 格、offset 偏差 ≤1 秒）才成組。成本高，只在音訊不可用且使用者開啟時跑；預設關。ffmpeg 無 chromaprint 時自動走視覺備援，不新增外部下載。
- 結果標示：組別標「片段」徽章，候選列顯示 Clip Offset（片段在原片起始秒數）；相似度欄顯示視覺確認分數，分級沿用 §2.3（≥97 幾乎相同、90–97 手動審核、<90 不列）。
- 保留排序不變（§2.2 時間戳記優先）；片段組預設候選不勾（片段可能是刻意剪輯，人工確認），全選候選不勾片段組——比照日期衝突組規則。
- 效能細節（配對剪枝、timeout、worker 核心數-2、指紋快取即時寫入、memoise）見 §1 v3.1.3/v3.1.4；驗證見 §9。

### 11.2 EXIF 時間＋GPS 同組比對（P1）

- 問題：原圖與分享壓縮版（LINE/FB 下載）phash 距離可能落在 90 以下或被日期守門降級漏組；同瞬間同地點是強證據。
- 照片特徵含 GPS（EXIF GPSLatitude/Longitude，唯讀）；無 GPS 不參與本路徑。
- 成組條件（同時成立）：拍攝時間差 ≤2 秒（EXIF 或 Takeout JSON 日期，來源品質標示）＋ GPS 距離 ≤50 公尺 ＋ phash 距離在寬鬆門檻內（p≤16，防連拍不同張誤組）。
- 與 §2.4 日期守門關係：本路徑是守門的例外通道——時間相同本就不觸發守門；時間差 1–2 秒且 GPS 相同者標「同時同地」徽章，相似度顯示 phash 分數，分級沿用 §2.3，90–97 仍只手動審核。
- 連拍保護：同秒多張連拍 GPS 相同是常態，phash 寬鬆門檻不可再放寬；組內 >2 張且 phash 兩兩距離大者拆組不合併（representative 分組既有邏輯不動，只加候選邊；候選邊先以時間窗索引避免 O(n²) 擴大）。
- 驗證見 §9。

### 11.3 截圖／文件照片偵測分類（P2）

- 分類標籤（不影響分組與刪除語意）：符合任二項標「截圖」——無 EXIF 且無 Takeout JSON、檔名含 Screenshot/截圖/IMG_ 且尺寸等於常見螢幕解析度、PNG 且無相機 EXIF。
- 篩選「只看截圖」；總覽顯示截圖張數與總大小。預設不自動勾選（截圖可能是重要紀錄），使用者自行全選。與「只看無 EXIF」並存，不合併語意。

### 11.4 損壞檔／空檔／錯誤副檔名報告（P2）

- 掃描順便產出報告區（只報告、不進待刪除流程）：0 byte 空檔、解碼失敗照片（video_failed 擴及照片，附真實錯誤）、副檔名與內容不符（magic bytes 判斷，如 .jpg 實為 PNG）。
- 報告可匯出 CSV（併入 duplicate-report）。損壞檔不參與分組、不計入可省空間；UI 明示數量，點開看清單與錯誤原因（錯誤透明化 §10.1）。誤報損壞（特殊格式解碼失敗）只影響報告檢視，使用者可忽略。

### 11.5 BLAKE3 取代 MD5（P2）

- exact hash 改 BLAKE3（純 Go 實作、免 CGO，符合 §10.1）；MD5 保留讀取相容：Ignore 清單 key 與 manifest 欄位過渡期雙寫（BLAKE3 為主、MD5 欄位保留），下一版再評估移除。遷移錯誤最壞是舊 ignore 失效重複打擾，不誤刪；雙寫＋golden 對照擋（§9）。
- 快取 codec 版本升級時舊快取自動重建、UI 提示重掃（現行 codec 見 §1）。

### 11.6 介面變更（最小化）

- 側欄參數新增一行：「片段偵測 開/關」（預設開）；其餘新功能零設定（專家預設）。
- 篩選新增：只看截圖、片段組；徽章：片段、同時同地、截圖。
- 報告區：掃描完成摘要卡「損壞/空檔 N 個」入口。
- 中英雙語同步；參數列不換行（§6 既有規則）。

### 11.7 安全／快速／簡潔評估

| 功能 | 安全影響 | 錯誤影響與防護 | 速度影響 | 簡潔影響 |
|---|---|---|---|---|
| BLAKE3 | 無（exact 判定等價） | 快取/Ignore key 遷移錯誤→舊 ignore 失效重複打擾，不誤刪；雙寫+golden 對照擋 | 大檔 hash 數倍快；小檔無感 | 無 UI 變更 |
| EXIF GPS 同組 | 中：連拍誤組風險 | 三條件+phash 門檻+90–97 手動審核；誤組只多列組、不自動勾刪（97+ 才預勾且日期同瞬間） | GPS 解析 negligible；候選邊先以時間窗索引避免 O(n²) 擴大 | 徽章一枚 |
| 截圖分類 | 無（只標籤篩選） | 誤標只影響篩選檢視，不影響分組/勾選預設 | negligible | 篩選+1 |
| 損壞報告 | 無（只報告） | 誤報損壞（特殊格式解碼失敗）→ 明示錯誤原因、使用者可忽略；不進待刪除 | 掃描順帶，negligible | 摘要卡入口+1 |
| 片段偵測 | 中高：片段誤判為重複 | 預設不勾、全選不勾、視覺確認≥85%、標 offset 供人工核對；誤判後果=多列一組待人工確認，不自動移動 | 最貴：音訊抽取+指紋；只跑未成組影片、快取指紋、可關、可中斷、ETA | 參數+1 行、徽章一枚 |

結論：五項皆可做，風險皆以「只列組/只報告/預設不勾」封頂，錯誤影響不觸及自動移動。實作順序（一次一變因）：BLAKE3＋快取 codec → EXIF GPS → 截圖分類＋損壞報告 → 片段偵測 → UI 整合打包。
