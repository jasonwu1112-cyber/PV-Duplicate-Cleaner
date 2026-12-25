# SOP：PV Duplicate Cleaner + Google Takeout（5 步）

結論：**不需要先加工或合併**，反而不要合併、不要改名、不要刪 JSON。Takeout 裡的 JSON 是每張照片的日期（photoTakenTime）、地點、說明來源，還原時靠它；相簿資料夾與年份資料夾（20XX 年的相片）裡同一張照片會重複出現，那是 Takeout 結構，不是真重複。唯一需要加工的情境是「重新上傳還原」時，先把 JSON 日期寫回 EXIF（步驟 5）。

## 步驟 1：備份原封不動
Takeout 整包留著當備份：不合併資料夾、不改檔名、不刪 .json、不刪相簿資料夾。刪完並驗證前不清除，建議留一個月。

## 步驟 2：掃描
PV Duplicate Cleaner 選「Google 相簿」根目錄一次掃完（遞迴含子資料夾）。影片需 ffmpeg，沒裝按「是」自動安裝。AVIF/HEIC/JPEG/PNG/MP4/MOV（QuickTime）都支援。

## 步驟 3：審核並移動
順序 100% → 97–99% → 90–97%（手動看圖，不批次）。三種組特別處理：
- **相簿副本組**：100% 組裡路徑一邊是相簿資料夾、一邊是年份資料夾 → 同一張的相簿副本，不勾、不動。
- **編輯版組**：檔名 `-edited` 與原圖同組 → 手動決定留哪張。
- **Live Photo**：同名 HEIC + MOV 是一組，不只刪一半。
勾選候選後「移動到待刪除資料夾」（只移動不刪除，移錯用「還原上一動作」）；JSON 留在原地不動。

## 步驟 4：在 Google 相簿刪除
photos.google.com 用「檔名 + 拍攝日期」對照，一次刪一組；保留那張時間錯的話先修時間再刪另一張。不重新上傳保留組（會變新照片、日期跑掉），不用「釋出空間 / Free up space」清重複。

## 步驟 5：驗證與還原注意
抽查保留照片的日期、位置、解析度；垃圾桶至少留 7 天確認無誤刪再清空（約 30 天自動永久刪除）。若未來要把 Takeout 還原上傳：先用工具（如 Google Photos Takeout Helper 或 ExifTool）把 JSON 的 photoTakenTime 寫回檔案 EXIF 再上傳，否則 Google 讀不到 JSON，照片日期會全變上傳日、時間軸全亂。
