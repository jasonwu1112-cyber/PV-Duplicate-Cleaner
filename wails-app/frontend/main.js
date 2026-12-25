// PV Duplicate Cleaner v3.2 — frontend (plain JS, no build step)
// Talks to Go through the generated bindings in ./wailsjs/go/main/App.js
// and receives scan events through ./wailsjs/runtime/runtime.js
import * as App from './wailsjs/go/main/App.js';
import { EventsOn, BrowserOpenURL } from './wailsjs/runtime/runtime.js';

const $ = (s) => document.querySelector(s);
const $$ = (s) => Array.from(document.querySelectorAll(s));

const I18N = {
  zh: {
    nav_scan: '開始掃描', nav_photos: '照片', nav_videos: '影片', nav_settings: '參數',
    folder_ph: '請選擇要掃描的資料夾…', browse: '選擇資料夾', start_ai: '開始 AI 掃描', stop: '停止', stopping: '停止中…',
    min_sim: '最低相似度', scan_all: '全部（照片＋影片）', scan_photo: '只掃照片', scan_video: '只掃影片', scan_all_short: '全部', scan_photo_short: '只掃照片', scan_video_short: '只掃影片', ffmpeg_short_ok: '已安裝', ffmpeg_short_missing: '未安裝', eco: '省資源模式（限 CPU / 定期釋放記憶體）',
    install_ffmpeg: '安裝 ffmpeg', ffmpeg_selftest: '自我檢測',
    ffmpeg_ok: 'ffmpeg：已安裝，影片可以分析', ffmpeg_missing: 'ffmpeg：未安裝，影片無法分析',
    ffmpeg_checking: 'ffmpeg：檢查中…',
    choose_first: '請先選擇資料夾，再按開始 AI 掃描。',
    scanning_n: 'AI 掃描中 {done}/{total}（{pct}%）— {name}',
    scanning_stage_photo: '照片比對', scanning_stage_video: '影片抽格比對',
    grouping_n: '分組比對中 {done}/{total}（{pct}%）', part_n: 'Part {part}/{parts} · ', part1: '特徵掃描', part2: '分組比對', part3: '片段偵測', clip_n: '片段偵測中 {done}/{total}（{pct}%）', mode_full: '全速模式', mode_eco: '省資源模式（限流中）',
    stopped_n: '已停止，已比對 {done}/{total} 張，分析時間 {elapsed}，顯示已完成的部分。',
    done_n: '完成：{total} 個檔案、{groups} 組、{cands} 個候選，可省 {saved}，分析時間 {elapsed}。',
    sum_total: '檔案', sum_groups: '重複群組', sum_cands: '可刪除候選', sum_saved: '可省空間', sum_elapsed: '分析時間',
    sort_sim: '相似度高 → 低', sort_saved: '可省空間大 → 小', sort_size: '組內張數多 → 少', sort_name: '檔名 A → Z',
    filter_all: '全部', filter_100: '100% 完全相同', filter_9799: '97–99%', filter_9097: '90–97%',
    filter_photo: '只看照片', filter_video: '只看影片', filter_suggested: '建議優先處理', filter_noexif: '只看無 EXIF', no_exif: '無 EXIF', json_date: 'JSON 日期',
    select_all: '全選', deselect_all: '取消全選', export_csv: '匯出 CSV', move_review: '移動到待刪除', open_review: '開啟待刪除資料夾', undo_move: '還原上一動作', undo_confirm: '把上一批移動的檔案還原回原位置？', undo_ok: '已還原 {n} 個檔案回原位置。', open_review_q: '是否開啟待刪除資料夾查看？', undo_partial: '已還原 {n} 個，{f} 個無法還原（原位置已有檔案或檔案不存在），仍留在待刪除資料夾。',
    keep: '保留', candidate: '候選刪除', open: '開啟', selected_n: '已選 {n} 個', keep_one: '每組至少保留一張，不能全部勾選刪除。',
    no_groups: '沒有找到重複的照片或影片。',
    video_skipped: '有 {n} 支影片因為沒裝 ffmpeg 被跳過，沒有比對。\n請按「安裝 ffmpeg」再掃一次。',
    video_failed: '有 {n} 支影片抽格失敗，無法比對（不是重複，只是不知成敗）：\n{files}\nffmpeg 的錯誤：{err}\n請先確認這些影片用播放器打得開，再掃一次。如果播放器打得開但 App 抽格失敗，請按「自我檢測」檢查 ffmpeg。',
    moved_ok: '已移動 {n} 個檔案到：\n{folder}',
    moved_partial: '已移動 {n} 個檔案，{f} 個失敗：\n{folder}',
    no_selection: '請先勾選要移動的候選檔案。',
    csv_ok: 'CSV 已匯出：\n{path}',
    selftest_ok: 'ffmpeg 自我檢測通過：可以產生和解碼影片。',
    selftest_fail: 'ffmpeg 自我檢測失敗：\n{err}\n請按「安裝 ffmpeg」重新自動安裝。',
    install_ffmpeg_title: '安裝 ffmpeg',
    install_ffmpeg_q: '沒有偵測到 ffmpeg，影片無法分析。\n要現在自動下載安裝嗎？（約 110MB，裝在程式旁邊的 bin 資料夾，不用管理員權限，裝完自動確認）',
    install_downloading: '下載 ffmpeg 中… {pct}%（{speed} MB/s）',
    install_extracting: '解壓縮 ffmpeg 中…',
    install_failed: 'ffmpeg 安裝失敗：{err}（已開啟 winget 備援視窗）',
    setting_theme: '主題', setting_min_sim: '最低相似度', setting_video: '掃描範圍',
    setting_ffmpeg: 'ffmpeg', setting_lang: '語言', setting_eco: '省資源模式', setting_after: '完成後',
    after_action: '完成後', after_awake: '保持喚醒（作業中不睡眠，完成回 idle）', after_sleep: '睡眠（完成後倒數睡眠，可取消）', after_none: '不動作（不防睡眠）',
    after_awake_short: '保持喚醒', after_sleep_short: '睡眠', after_none_short: '不動作',
    sleep_title: '即將睡眠', sleep_countdown: '掃描完成，電腦將在 {sec} 秒後進入睡眠。', sleep_now: '立即睡眠', sleep_cancel: '取消，保持喚醒',
    power_error: '防睡眠/睡眠功能失敗（掃描不受影響）：\n{err}',
    scanning_batch: '第 {batch}/{batches} 批 · ',
    resumed_n: '（已從檢查點續跑 {n} 批）',
    dark: '深色', light: '淺色', yes: '是', no: '否',
    cache_on: '快取加速重掃', clear_cache: '清除快取', cache_cleared: '快取已清除，下次掃描將重新分析。',
    add_ref: '新增保護資料夾', setting_cache: '快取', setting_ref: '保護區', cache_hit_n: '（快取命中 {hit}/{total}）', cache_rebuilt: '（快取格式更新，已重建；下次重掃即加速）', filter_groups_n: '{n} 組', eta_n: '，預估剩餘 {eta}', manifest_failed: '（操作清單寫入失敗，移動本身已完成）', scan_error: '掃描發生內部錯誤（已攔截，檔案未損壞）：{err}',
    filter_ignored: '已忽略', ignore_group: '忽略此組', unignore_group: '取消忽略', filter_screenshot: '只看截圖', filter_clip: '片段組', clip_on: '片段偵測', setting_clip: '片段偵測', sum_broken: '損壞/空檔', badge_clip: '片段', badge_sameplace: '同時同地', badge_screenshot: '截圖', broken_title: '損壞/空檔報告（只報告，不移動）', screenshot_n: '（截圖 {n} 張）',
    date_conflict: '日期不同，需人工確認', protected_badge: '受保護', reference_badge: '保護區',
    moved_skipped: '以下檔案因變更/不存在/受保護被跳過，未移動：\n{list}',
    manifest_at: '操作清單：{path}',
    err_title: '發生錯誤', ok: 'OK',
    about_title: '關於', about_body: '找出重複的照片與影片，感知雜湊比對重新壓縮、縮放、旋轉的副本。永不直接刪除——只把勾選的檔案移動到待刪除資料夾，確認後由你自行清空。v3.2 · MIT 授權',
  },
  en: {
    nav_scan: 'Start Scan', nav_photos: 'Photos', nav_videos: 'Videos', nav_settings: 'Parameters',
    folder_ph: 'Choose a folder to scan…', browse: 'Browse', start_ai: 'Start AI Scan', stop: 'Stop', stopping: 'Stopping…',
    min_sim: 'Min similarity', scan_all: 'All (photos + videos)', scan_photo: 'Photos only', scan_video: 'Videos only', scan_all_short: 'All', scan_photo_short: 'Photos only', scan_video_short: 'Videos only', ffmpeg_short_ok: 'Installed', ffmpeg_short_missing: 'Not installed', eco: 'Eco mode (limit CPU / release memory regularly)',
    install_ffmpeg: 'Install ffmpeg', ffmpeg_selftest: 'Self-Test',
    ffmpeg_ok: 'ffmpeg: installed, videos can be analysed', ffmpeg_missing: 'ffmpeg: not installed, videos cannot be analysed',
    ffmpeg_checking: 'ffmpeg: checking…',
    choose_first: 'Choose a folder first, then press Start AI Scan.',
    scanning_n: 'AI scanning {done}/{total} ({pct}%) — {name}',
    scanning_stage_photo: 'Photo comparison', scanning_stage_video: 'Video frame extraction',
    grouping_n: 'Grouping comparisons {done}/{total} ({pct}%)', part_n: 'Part {part}/{parts} · ', part1: 'Feature scan', part2: 'Grouping', part3: 'Partial-clip', clip_n: 'Partial-clip detection {done}/{total} ({pct}%)', mode_full: 'Full speed', mode_eco: 'Eco mode (throttled)',
    stopped_n: 'Stopped. Compared {done}/{total} in {elapsed}; showing the finished part.',
    done_n: 'Done: {total} files, {groups} groups, {cands} candidates, {saved} can be saved. Analysis time {elapsed}.',
    sum_total: 'Files', sum_groups: 'Groups', sum_cands: 'Candidates', sum_saved: 'Space saved', sum_elapsed: 'Analysis time',
    sort_sim: 'Similarity high → low', sort_saved: 'Space saved large → small', sort_size: 'Group size large → small', sort_name: 'Name A → Z',
    filter_all: 'All', filter_100: '100% identical', filter_9799: '97–99%', filter_9097: '90–97%',
    filter_photo: 'Photos only', filter_video: 'Videos only', filter_suggested: 'Suggested first', filter_noexif: 'No EXIF only', no_exif: 'No EXIF', json_date: 'JSON date',
    select_all: 'Select all', deselect_all: 'Deselect all', export_csv: 'Export CSV', move_review: 'Move to review', open_review: 'Open review folder', undo_move: 'Undo last move', undo_confirm: 'Move the last batch back to its original locations?', undo_ok: 'Restored {n} file(s) to their original locations.', open_review_q: 'Open the review folder to check?', undo_partial: 'Restored {n}; {f} could not be restored (original path occupied or file missing) and stay in the review folder.',
    keep: 'Keep', candidate: 'Delete candidate', open: 'Open', selected_n: '{n} selected', keep_one: 'Keep at least one item per group.',
    no_groups: 'No duplicate photos or videos found.',
    video_skipped: '{n} video(s) were skipped because ffmpeg is not installed.\nPress "Install ffmpeg" and scan again.',
    video_failed: '{n} video(s) failed frame extraction and could not be compared (not duplicates, just unknown):\n{files}\nffmpeg error: {err}\nCheck that these videos play in a player, then scan again. If they play but extraction fails, run Self-Test to check ffmpeg.',
    moved_ok: 'Moved {n} file(s) to:\n{folder}',
    moved_partial: 'Moved {n} file(s), {f} failed:\n{folder}',
    no_selection: 'Select candidate files to move first.',
    csv_ok: 'CSV exported:\n{path}',
    selftest_ok: 'ffmpeg self-test passed: it can create and decode video.',
    selftest_fail: 'ffmpeg self-test failed:\n{err}\nPress "Install ffmpeg" to reinstall automatically.',
    install_ffmpeg_title: 'Install ffmpeg',
    install_ffmpeg_q: 'ffmpeg was not found, so videos cannot be analysed.\nDownload and install it now? (About 110MB, into the bin folder beside the app, no admin rights, verified automatically.)',
    install_downloading: 'Downloading ffmpeg… {pct}% ({speed} MB/s)',
    install_extracting: 'Extracting ffmpeg…',
    install_failed: 'ffmpeg install failed: {err} (winget fallback window opened)',
    setting_theme: 'Theme', setting_min_sim: 'Min similarity', setting_video: 'Scan scope',
    setting_ffmpeg: 'ffmpeg', setting_lang: 'Language', setting_eco: 'Eco mode', setting_after: 'When done',
    after_action: 'When done', after_awake: 'Stay awake (no sleep while working, back to idle after)', after_sleep: 'Sleep (countdown after finishing, cancellable)', after_none: 'Do nothing (no keep-awake)',
    after_awake_short: 'Stay awake', after_sleep_short: 'Sleep', after_none_short: 'Do nothing',
    sleep_title: 'Going to sleep', sleep_countdown: 'Scan finished. This PC will sleep in {sec} seconds.', sleep_now: 'Sleep now', sleep_cancel: 'Cancel, stay awake',
    power_error: 'Keep-awake/sleep failed (the scan itself is unaffected):\n{err}',
    scanning_batch: 'Batch {batch}/{batches} · ',
    resumed_n: ' (resumed {n} batch(es) from checkpoint)',
    dark: 'Dark', light: 'Light', yes: 'Yes', no: 'No',
    cache_on: 'Cache for fast re-scan', clear_cache: 'Clear cache', cache_cleared: 'Cache cleared; the next scan re-analyses everything.',
    add_ref: 'Add protected folder', setting_cache: 'Cache', setting_ref: 'Protected', cache_hit_n: ' (cache hits {hit}/{total})', cache_rebuilt: ' (cache format updated and rebuilt; next rescan will be fast)', filter_groups_n: '{n} groups', eta_n: ', ETA {eta}', manifest_failed: ' (manifest write failed; the move itself completed)', scan_error: 'Internal scan error (contained, files untouched): {err}',
    filter_ignored: 'Ignored', ignore_group: 'Ignore group', unignore_group: 'Unignore', filter_screenshot: 'Screenshots only', filter_clip: 'Clip groups', clip_on: 'Partial-clip detection', setting_clip: 'Clip detect', sum_broken: 'Broken/empty', badge_clip: 'Clip', badge_sameplace: 'Same time+place', badge_screenshot: 'Screenshot', broken_title: 'Broken/empty report (report only, never moved)', screenshot_n: ' ({n} screenshots)',
    date_conflict: 'Dates differ — review manually', protected_badge: 'Protected', reference_badge: 'Protected zone',
    moved_skipped: 'Skipped (changed, missing, or protected), not moved:\n{list}',
    manifest_at: 'Manifest: {path}',
    err_title: 'Error', ok: 'OK',
    about_title: 'About', about_body: 'Finds duplicate photos and videos, matching recompressed, resized, or rotated copies by perceptual hash. Never deletes directly — checked files are only moved to a review folder for you to empty after confirming. v3.2 · MIT License',
  },
};

const state = {
  lang: 'zh', theme: 'dark',
  settings: { folder: '', minSim: 97, scanMode: 'all', eco: false, afterAction: 'awake', cacheDisabled: false, referenceDirs: [], partialClipDisabled: false }, broken: [],
  groups: [], summary: null,
  view: 'scan', filter: 'all', sort: 'sim',
  scanning: false, parts: 3, ffmpeg: { available: false }, scanStart: 0, elapsedTimer: null,
};

const t = (k) => (I18N[state.lang] && I18N[state.lang][k]) || I18N.zh[k] || k;
const fmt = (s, o) => s.replace(/\{(\w+)\}/g, (_, k) => (o[k] !== undefined ? o[k] : '{' + k + '}'));

function applyI18n() {
  $$('[data-i18n]').forEach((el) => { el.textContent = t(el.dataset.i18n); });
  $$('[data-i18n-ph]').forEach((el) => { el.placeholder = t(el.dataset.i18nPh); });
  document.documentElement.lang = state.lang === 'zh' ? 'zh-Hant' : 'en';
  $('#themeBtn').textContent = state.theme === 'dark' ? '🌙' : '☀️';
  renderSettings();
  renderGroups();
}

function showDialog(title, body) {
  $('#dlgTitle').textContent = title;
  $('#dlgBody').textContent = body;
  const d = $('#msgDialog');
  if (!d.open) d.showModal();
}
$('#dlgOk').addEventListener('click', () => $('#msgDialog').close());

function setTheme(theme) {
  state.theme = theme;
  document.documentElement.dataset.theme = theme;
  $('#themeBtn').textContent = theme === 'dark' ? '🌙' : '☀️';
  persistSettings();
}
function setLang(lang) {
  state.lang = lang;
  applyI18n();
  persistSettings();
}
$('#repoLink').addEventListener('click', () => BrowserOpenURL('https://github.com/jasonwu1112-cyber/PV-Duplicate-Cleaner'));
$('#themeBtn').addEventListener('click', () => setTheme(state.theme === 'dark' ? 'light' : 'dark'));
$('#langBtn').addEventListener('click', () => setLang(state.lang === 'zh' ? 'en' : 'zh'));

function persistSettings() {
  const s = {
    folder: $('#folderInput').value, minSim: Number($('#minSim').value),
    scanMode: $('#scanMode').value, eco: $('#ecoMode').checked,
    afterAction: $('#afterAction').value,
    cacheDisabled: !$('#cacheMode').checked,
    partialClipDisabled: !$('#clipMode').checked,
    referenceDirs: state.settings.referenceDirs || [],
    theme: state.theme, lang: state.lang,
  };
  // Keep state.settings in sync so the sidebar summary never shows stale values.
  state.settings = { folder: s.folder, minSim: s.minSim, scanMode: s.scanMode, eco: s.eco, afterAction: s.afterAction, cacheDisabled: s.cacheDisabled, referenceDirs: s.referenceDirs, partialClipDisabled: s.partialClipDisabled };
  try { App.SaveSettings(s).catch(() => {}); } catch (e) { /* UI update must not depend on the binding */ }
  renderSettings();
}

// ---------- nav ----------
$$('.nav button').forEach((b) => {
  b.addEventListener('click', () => {
    $$('.nav button').forEach((x) => x.classList.remove('active'));
    b.classList.add('active');
    const v = b.dataset.view;
    state.view = v;
    // Merged overview+scan page: scan controls on top, summary below.
    if (v === 'scan') { state.filter = 'all'; syncFilterPills(); renderGroups(); $('#folderInput').focus(); window.scrollTo(0, 0); $('#content').scrollTop = 0; }
    if (v === 'photos') { state.filter = 'photo'; syncFilterPills(); renderGroups(); }
    if (v === 'videos') { state.filter = 'video'; syncFilterPills(); renderGroups(); }
  });
});

// ---------- folder / scan ----------
$('#browseBtn').addEventListener('click', async () => {
  try {
    const f = await App.SelectFolder();
    if (f) { $('#folderInput').value = f; persistSettings(); }
  } catch (e) { showDialog(t('err_title'), String(e)); }
});
$('#folderInput').addEventListener('change', persistSettings);
$('#minSim').addEventListener('change', persistSettings);
$('#scanMode').addEventListener('change', persistSettings);
$('#ecoMode').addEventListener('change', () => {
  persistSettings();
  // Live toggle (v3.1.4): takes effect on the running scan at once.
  try { App.SetEcoMode($('#ecoMode').checked).catch(() => {}); } catch (e) { /* older binding */ }
  renderModeBadge();
});
$('#afterAction').addEventListener('change', persistSettings);
$('#cacheMode').addEventListener('change', persistSettings);
$('#clipMode').addEventListener('change', persistSettings);
$('#clearCacheBtn').addEventListener('click', async () => {
  try { await App.ClearCache(); showDialog(t('clear_cache'), t('cache_cleared')); }
  catch (e) { showDialog(t('err_title'), String(e)); }
});
$('#addRefBtn').addEventListener('click', async () => {
  try {
    const f = await App.SelectFolder();
    if (f && !(state.settings.referenceDirs || []).includes(f)) {
      state.settings.referenceDirs = [...(state.settings.referenceDirs || []), f];
      persistSettings();
      renderRefList();
    }
  } catch (e) { showDialog(t('err_title'), String(e)); }
});
function renderRefList() {
  const dirs = state.settings.referenceDirs || [];
  $('#refList').innerHTML = dirs.map((d, i) =>
    `<span class="badge">${esc(d)} <a href="#" data-ref-del="${i}" title="✕">✕</a></span>`).join(' ');
  $$('#refList [data-ref-del]').forEach((a) => a.addEventListener('click', (ev) => {
    ev.preventDefault();
    state.settings.referenceDirs.splice(Number(a.dataset.refDel), 1);
    persistSettings();
    renderRefList();
  }));
}

$('#scanBtn').addEventListener('click', async () => {
  const folder = $('#folderInput').value.trim();
  if (!folder) { showDialog(t('err_title'), t('choose_first')); return; }
  state.scanning = true;
  state.parts = ($('#clipMode').checked && $('#scanMode').value !== 'photo') ? 3 : 2;
  renderModeBadge();
  state.groups = []; state.summary = null; state.preMoveGroups = null;
  $('#undoBtn').disabled = true;
  $('#groups').innerHTML = '';
  $('#summaryCards').style.display = 'none';
  $('#toolbar').style.display = 'none';
  $('#actionBar').style.display = 'none';
  $('#scanBtn').disabled = true;
  $('#stopBtn').disabled = false;
  $('#stopBtn').textContent = t('stop');
  setProgress(0, 0, '');
  state.scanStart = Date.now();
  $('#elapsedText').textContent = formatElapsed(0);
  clearInterval(state.elapsedTimer);
  state.elapsedTimer = setInterval(() => {
    if (!state.scanning) return;
    $('#elapsedText').textContent = formatElapsed((Date.now() - state.scanStart) / 1000);
  }, 1000);
  try {
    await App.StartScan(folder, Number($('#minSim').value), $('#scanMode').value, $('#ecoMode').checked);
  } catch (e) {
    state.scanning = false;
    clearInterval(state.elapsedTimer);
    $('#scanBtn').disabled = false;
    $('#stopBtn').disabled = true;
    showDialog(t('err_title'), String(e));
  }
});
$('#stopBtn').addEventListener('click', async () => {
  // Immediate feedback (v3.1.4): never look dead while the scan winds
  // down; disable to prevent repeat clicks.
  const b = $('#stopBtn');
  b.disabled = true;
  b.textContent = t('stopping');
  try { await App.StopScan(); } catch (e) { /* scan may already be done */ }
});

function renderModeBadge() {
  const b = $('#modeBadge');
  if (!state.scanning) { b.style.display = 'none'; return; }
  b.style.display = '';
  b.textContent = $('#ecoMode').checked ? t('mode_eco') : t('mode_full');
}
EventsOn('scan:eco', (d) => { if (d) { $('#ecoMode').checked = !!d.eco; renderModeBadge(); } });

function formatElapsed(sec) {
  if (sec < 60) return Math.floor(sec) + (state.lang === 'zh' ? ' 秒' : 's');
  const m = Math.floor(sec / 60);
  const r = Math.round(sec % 60);
  return state.lang === 'zh' ? m + ' 分 ' + r + ' 秒' : m + 'm ' + r + 's';
}

function setProgress(done, total, name, batch, batches, stage) {
  const pct = total ? Math.round((done * 100) / total) : 0;
  $('#progressBar').style.width = pct + '%';
  const short = name.length > 40 ? '…' + name.slice(-40) : name;
  const batchPrefix = batches > 1 ? fmt(t('scanning_batch'), { batch, batches }) : '';
  let eta = '';
  if (stage !== 'grouping' && stage !== 'partial-clip' && done >= 20 && done < total && state.scanStart) {
    const elapsed = (Date.now() - state.scanStart) / 1000;
    if (elapsed > 2) eta = fmt(t('eta_n'), { eta: formatElapsed((elapsed / done) * (total - done)) });
  }
  const part = stage === 'partial-clip' ? 3 : stage === 'grouping' ? 2 : 1;
  const partPrefix = fmt(t('part_n'), { part, parts: state.parts }) + t('part' + part) + ' · ';
  $('#statusText').textContent = total
    ? (stage === 'partial-clip'
      ? partPrefix + fmt(t('clip_n'), { done, total, pct }) + (name ? ' — ' + short : '')
      : stage === 'grouping'
        ? partPrefix + fmt(t('grouping_n'), { done, total, pct })
        : partPrefix + batchPrefix + fmt(t('scanning_n'), { done, total, pct, name: short }) + eta)
    : t('choose_first');
}

EventsOn('scan:progress', (d) => {
  if (!state.scanning) return;
  setProgress(d.done, d.total, d.name || '', d.batch, d.batches, d.stage);
});
EventsOn('scan:error', (d) => {
  showDialog(t('err_title'), fmt(t('scan_error'), { err: (d && d.message) || '' }));
});
EventsOn('scan:done', (data) => {
  state.scanning = false;
  renderModeBadge();
  clearInterval(state.elapsedTimer);
  $('#scanBtn').disabled = false;
  $('#stopBtn').disabled = true;
  $('#stopBtn').textContent = t('stop');
  state.groups = (data.groups || []).map((g, i) => { g.keep.selected = false; return { ...g, id: i }; });
  state.summary = data.summary || null;
  state.broken = data.broken || [];
  const s = state.summary;
  if (s) {
    $('#sumTotal').textContent = s.total;
    $('#sumGroups').textContent = s.groups;
    $('#sumCands').textContent = s.candidates;
    $('#sumSaved').textContent = s.savedText || '0 KB';
    $('#sumElapsed').textContent = formatElapsed(s.elapsedSec || 0);
    $('#sumBroken').textContent = s.brokenCount || 0;
    $('#elapsedText').textContent = formatElapsed(s.elapsedSec || 0);
    $('#summaryCards').style.display = '';
    $('#toolbar').style.display = '';
    $('#actionBar').style.display = '';
    setProgress(s.done, s.total, '');
    $('#statusText').textContent = (s.stopped
      ? fmt(t('stopped_n'), { done: s.done, total: s.total, elapsed: formatElapsed(s.elapsedSec || 0) })
      : fmt(t('done_n'), { total: s.total, groups: s.groups, cands: s.candidates, saved: s.savedText || '0 KB', elapsed: formatElapsed(s.elapsedSec || 0) }))
      + (s.resumedBatches > 0 ? fmt(t('resumed_n'), { n: s.resumedBatches }) : '')
      + (s.cacheRebuilt ? t('cache_rebuilt') : (s.cacheTotal > 0 ? fmt(t('cache_hit_n'), { hit: s.cacheHits, total: s.cacheTotal }) : ''))
      + (s.screenshotCount > 0 ? fmt(t('screenshot_n'), { n: s.screenshotCount }) : '');
    if (s.videoSkipped > 0) showDialog('ffmpeg', fmt(t('video_skipped'), { n: s.videoSkipped }));
    else if (s.videoFailed > 0) {
      showDialog('ffmpeg', fmt(t('video_failed'), {
        n: s.videoFailed,
        files: (s.videoFailedFiles || []).join('\n'),
        err: s.videoFailedError || '',
      }));
    }
  }
  renderGroups();
});

// ---------- power: sleep countdown / errors ----------
// Backend prevents sleep during scan/move; with "sleep" chosen it
// counts down after a completed scan. The dialog lets the user sleep
// immediately or cancel — the machine never sleeps by surprise.
EventsOn('power:sleep-countdown', (d) => {
  const dlg = $('#sleepDialog');
  if (d.seconds <= 0) { if (dlg.open) dlg.close(); return; }
  $('#sleepBody').textContent = fmt(t('sleep_countdown'), { sec: d.seconds });
  if (!dlg.open) dlg.showModal();
});
$('#sleepCancelBtn').addEventListener('click', async () => {
  try { await App.CancelSleep(); } catch (e) { /* countdown may be over */ }
  const dlg = $('#sleepDialog');
  if (dlg.open) dlg.close();
});
$('#sleepNowBtn').addEventListener('click', async () => {
  const dlg = $('#sleepDialog');
  if (dlg.open) dlg.close();
  try { await App.SleepNow(); } catch (e) { showDialog(t('err_title'), String(e)); }
});
EventsOn('power:error', (d) => {
  showDialog(t('err_title'), fmt(t('power_error'), { err: d.message || '' }));
});

// ---------- filter / sort ----------
function syncFilterPills() {
  $$('.pill').forEach((p) => p.classList.toggle('active', p.dataset.filter === state.filter));
}
$$('.pill').forEach((p) => p.addEventListener('click', () => {
  state.filter = p.dataset.filter;
  syncFilterPills();
  const navFor = { all: 'scan', photo: 'photos', video: 'videos' }[state.filter];
  if (navFor) {
    state.view = navFor;
    $$('.nav button').forEach((x) => x.classList.toggle('active', x.dataset.view === navFor));
  }
  renderGroups();
}));
$('#sortSel').addEventListener('change', () => { state.sort = $('#sortSel').value; renderGroups(); });

// groupMatchesFilter is the single predicate behind both the visible
// list and the per-filter counts on the pills (v3.1.4), so a pill's
// number always equals the groups shown when it is tapped. Counts are
// group counts; ignored groups count only under the Ignored pill.
function groupMatchesFilter(g, f) {
  if (f === 'ignored') return !!g.ignored;
  if (g.ignored) return false;
  switch (f) {
    case '100': return g.similarity >= 99.95;
    case '97-99': return g.similarity >= 97 && g.similarity < 99.95;
    case '90-97': return g.similarity >= 90 && g.similarity < 97;
    case 'photo': return g.kind === 'photo';
    case 'video': return g.kind === 'video';
    case 'noexif': return [g.keep, ...g.candidates].some((i) => !i.dateSource);
    case 'screenshot': return [g.keep, ...g.candidates].some((i) => i.screenshot);
    case 'clip': return !!g.partialClip;
    case 'suggested': return g.similarity >= 99.5;
    default: return true; // all
  }
}

// updateFilterCounts refreshes every pill's group count; zero-count
// pills dim but stay visible so the toolbar layout never jumps.
function updateFilterCounts() {
  $$('.pill').forEach((p) => {
    const n = state.groups.filter((g) => groupMatchesFilter(g, p.dataset.filter)).length;
    let badge = p.querySelector('.pill-count');
    if (!badge) {
      badge = document.createElement('span');
      badge.className = 'pill-count';
      p.appendChild(badge);
    }
    badge.textContent = fmt(t('filter_groups_n'), { n });
    p.classList.toggle('pill-zero', n === 0);
  });
}

function visibleGroups() {
  let list = state.groups.filter((g) => groupMatchesFilter(g, state.filter));
  if (state.filter === 'suggested') list.sort((a, b) => b.savedBytes - a.savedBytes);
  if (state.sort === 'sim') list.sort((a, b) => b.similarity - a.similarity);
  else if (state.sort === 'saved') list.sort((a, b) => b.savedBytes - a.savedBytes);
  else if (state.sort === 'size') list.sort((a, b) => (b.candidates.length - a.candidates.length));
  else if (state.sort === 'name') list.sort((a, b) => a.keep.name.localeCompare(b.keep.name));
  return list;
}

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function shotHTML(item, isKeep, groupId, idx) {
  const dims = item.width ? `${item.width}×${item.height}` : '';
  const dateBadge = (item.dateSource === 'json'
    ? `${t('json_date')} ${(item.date || '').slice(0, 10).replaceAll(':', '-')}`
    : (!item.dateSource ? t('no_exif') : (item.date || '').slice(0, 10).replaceAll(':', '-')));
  const info = [dims, item.sizeText, dateBadge].filter(Boolean).join(' · ');
  const check = `<input type="checkbox" data-group="${groupId}" data-idx="${idx}" ${item.selected ? 'checked' : ''} ${item.reference ? 'disabled' : ''}/>`;
  const refBadge = (item.reference ? ` <span class="badge">${t('reference_badge')}</span>` : '')
    + (item.screenshot ? ` <span class="badge">${t('badge_screenshot')}</span>` : '')
    + (item.hasClip ? ` <span class="badge">${t('badge_clip')} ${item.clipOffset}s</span>` : '');
  const openBtn = `<button class="btn small" data-open="${esc(item.path)}">${t('open')}</button>`;
  const reason = (!isKeep && item.reason) ? `<div class="reason">${esc(item.reason)}</div>` : '';
  return `<div class="shot ${item.selected ? 'cand' : (isKeep ? 'keep' : 'cand-off')}">
    <div class="tag">${item.selected ? t('candidate') : (isKeep ? t('keep') : t('candidate'))}${refBadge}</div>
    <img class="thumb placeholder" data-thumb="${esc(item.path)}" data-video="${isKeep ? '' : ''}" alt=""/>
    <div class="fname">${esc(item.name)}</div>
    <div class="info">${esc(info)}</div>${reason}
    <div class="actions">${check}${openBtn}</div>
  </div>`;
}

function renderGroups() {
  updateFilterCounts();
  const box = $('#groups');
  if (!state.groups.length) {
    box.innerHTML = state.summary ? `<div class="empty">${t('no_groups')}</div>` : '';
    updateSelectedInfo();
    return;
  }
  const list = visibleGroups();
  if (!list.length) { box.innerHTML = `<div class="empty">${t('no_groups')}</div>`; updateSelectedInfo(); return; }
  box.innerHTML = list.map((g) => {
    const badge = g.kind === 'video'
      ? `<span class="badge video">🎬 ${t('nav_videos')}</span>`
      : `<span class="badge photo">🖼 ${t('nav_photos')}</span>`;
    return `<div class="group" data-gid="${g.id}">
      <div class="group-head">
        ${badge}
        <span class="badge">${g.similarity.toFixed(1)}%</span>
        <span class="title">${esc(g.keep.name)}</span>
        <span class="meta">${g.candidates.length} ${t('candidate')} · ${t('sum_saved')} ${esc(g.savedText || '')}</span>
        ${g.dateConflict ? `<span class="badge">${t('date_conflict')}</span>` : ''}
        ${g.partialClip ? `<span class="badge">${t('badge_clip')}</span>` : ''}
        ${g.samePlace ? `<span class="badge">${t('badge_sameplace')}</span>` : ''}
        ${g.protected ? `<span class="badge">${t('protected_badge')}</span>` : ''}
        <span class="spacer"></span>
        <button class="btn small" data-ignore="${esc(g.key || '')}" data-ignored="${g.ignored ? '1' : ''}">${g.ignored ? t('unignore_group') : t('ignore_group')}</button>
      </div>
      <div class="shots">
        ${shotHTML(g.keep, true, g.id, -1)}
        ${(g.extraKeeps || []).map((k) => shotHTML(k, true, g.id, -2)).join('')}
        ${g.candidates.map((c, i) => shotHTML(c, false, g.id, i)).join('')}
      </div>
    </div>`;
  }).join('');
  box.querySelectorAll('[data-ignore]').forEach((b) => b.addEventListener('click', async () => {
    try {
      if (b.dataset.ignored) await App.UnignoreGroup(b.dataset.ignore);
      else await App.IgnoreGroup(b.dataset.ignore);
      const g = state.groups.find((x) => x.key === b.dataset.ignore);
      if (g) g.ignored = !g.ignored;
      renderGroups();
    } catch (e) { showDialog(t('err_title'), String(e)); }
  }));
  box.querySelectorAll('[data-open]').forEach((b) => b.addEventListener('click', () => {
    App.OpenFile(b.dataset.open).catch((e) => showDialog(t('err_title'), String(e)));
  }));
  box.querySelectorAll('input[type="checkbox"][data-group]').forEach((cb) => cb.addEventListener('change', () => {
    const g = state.groups.find((x) => x.id === Number(cb.dataset.group));
    if (!g) return;
    const idx = Number(cb.dataset.idx);
    const item = idx < 0 ? g.keep : g.candidates[idx];
    item.selected = cb.checked;
    const all = [g.keep, ...g.candidates];
    if (all.every((i) => i.selected)) {
      item.selected = false; cb.checked = false;
      showDialog(t('move_review'), t('keep_one'));
    }
    renderGroups();
  }));
  updateSelectedInfo();
  requestThumbs();
}

function updateSelectedInfo() {
  const n = state.groups.reduce((a, g) => a + (g.keep.selected ? 1 : 0) + g.candidates.filter((c) => c.selected).length, 0);
  $('#selectedInfo').textContent = fmt(t('selected_n'), { n });
}

// thumbnails: lazy, max 4 concurrent
let thumbQueue = [];
let thumbRunning = 0;
function requestThumbs() {
  thumbQueue = Array.from(document.querySelectorAll('img[data-thumb]'));
  pumpThumbs();
}
function pumpThumbs() {
  while (thumbRunning < 4 && thumbQueue.length) {
    const img = thumbQueue.shift();
    thumbRunning++;
    const isVideo = img.closest('.group').querySelector('.badge.video') !== null
      && !img.closest('.shot.keep');
    App.Thumbnail(img.dataset.thumb, isVideo)
      .then((uri) => {
        if (uri) { img.src = uri; img.classList.remove('placeholder'); }
        else { img.alt = '—'; }
      })
      .catch(() => { img.alt = '—'; })
      .finally(() => { thumbRunning--; pumpThumbs(); });
  }
}

// ---------- select / export / move ----------
$('#selectAllBtn').addEventListener('click', () => {
  visibleGroups().forEach((g) => { if (!g.dateConflict && !g.partialClip) g.candidates.forEach((c) => { if (!(g.samePlace && c.similarity < 97)) c.selected = true; }); });
  renderGroups();
});
$('#deselectAllBtn').addEventListener('click', () => {
  visibleGroups().forEach((g) => { g.keep.selected = false; g.candidates.forEach((c) => { c.selected = false; }); });
  renderGroups();
});
$('#exportBtn').addEventListener('click', async () => {
  try {
    const r = await App.ExportCSV();
    showDialog(t('export_csv'), fmt(t('csv_ok'), { path: r.path || r }));
  } catch (e) { showDialog(t('err_title'), String(e)); }
});
$('#moveBtn').addEventListener('click', async () => {
  const paths = [];
  state.groups.forEach((g) => { if (g.keep.selected) paths.push(g.keep.path); g.candidates.forEach((c) => { if (c.selected) paths.push(c.path); }); });
  if (!paths.length) { showDialog(t('move_review'), t('no_selection')); return; }
  const snapshot = JSON.parse(JSON.stringify(state.groups));
  try {
    const r = await App.MoveToReview(paths);
    if ((r.moved || []).length > 0) {
      state.preMoveGroups = snapshot;
      $('#undoBtn').disabled = false;
    }
    const movedSet = new Set(r.moved || []);
    state.groups = state.groups.map((g) => {
      const rest = g.candidates.filter((c) => !movedSet.has(c.path));
      if (movedSet.has(g.keep.path)) {
        if (!rest.length) return null;
        const [newKeep, ...restCand] = rest;
        newKeep.selected = false;
        return { ...g, keep: newKeep, candidates: restCand };
      }
      return { ...g, candidates: rest };
    }).filter((g) => g && g.candidates.length > 0);
    if (state.summary) {
      state.summary.groups = state.groups.length;
      state.summary.candidates = state.groups.reduce((a, g) => a + g.candidates.length, 0);
    }
    renderGroups();
    let msg = (r.failed && r.failed.length)
      ? fmt(t('moved_partial'), { n: (r.moved || []).length, f: r.failed.length, folder: r.reviewFolder })
      : fmt(t('moved_ok'), { n: (r.moved || []).length, folder: r.reviewFolder });
    if (r.skipped && r.skipped.length) msg += '\n\n' + fmt(t('moved_skipped'), { list: r.skipped.join('\n') });
    if (r.manifestPath) msg += '\n' + fmt(t('manifest_at'), { path: r.manifestPath });
    else if ((r.moved || []).length > 0) msg += '\n' + t('manifest_failed');
    if ((r.moved || []).length > 0) {
      if (confirm(msg + '\n\n' + t('open_review_q'))) {
        try { await App.OpenReviewFolder(); } catch (e) { showDialog(t('open_review'), String(e)); }
      }
    } else {
      showDialog(t('move_review'), msg);
    }
  } catch (e) { showDialog(t('err_title'), String(e)); }
});

$('#openReviewBtn').addEventListener('click', async () => {
  try { await App.OpenReviewFolder(); }
  catch (e) { showDialog(t('open_review'), String(e)); }
});
$('#undoBtn').addEventListener('click', async () => {
  if (!confirm(t('undo_confirm'))) return;
  try {
    const r = await App.UndoLastMove();
    if (r.failed && r.failed.length) {
      showDialog(t('undo_move'), fmt(t('undo_partial'), { n: r.restored, f: r.failed.length }));
    } else {
      if (state.preMoveGroups) {
        state.groups = state.preMoveGroups;
        state.preMoveGroups = null;
        if (state.summary) {
          state.summary.groups = state.groups.length;
          state.summary.candidates = state.groups.reduce((a, g) => a + g.candidates.length, 0);
          $('#sumGroups').textContent = state.summary.groups;
          $('#sumCands').textContent = state.summary.candidates;
        }
        renderGroups();
      }
      $('#undoBtn').disabled = true;
      showDialog(t('undo_move'), fmt(t('undo_ok'), { n: r.restored }));
    }
  } catch (e) { showDialog(t('err_title'), String(e)); }
});

// ---------- ffmpeg ----------
async function refreshFFmpeg(askInstall) {
  try {
    const st = await App.CheckFFmpeg();
    state.ffmpeg = st;
    const el = $('#ffmpegStatus');
    el.textContent = st.available ? t('ffmpeg_ok') : t('ffmpeg_missing');
    el.className = st.available ? 'ffmpeg-ok' : 'ffmpeg-bad';
    if (!st.available && askInstall) {
      const ok = confirm(t('install_ffmpeg_q'));
      if (ok) { startInstallFFmpeg(); }
      else { $('#scanMode').value = 'photo'; persistSettings(); }
    }
    renderSettings();
  } catch (e) {
    $('#ffmpegStatus').textContent = t('ffmpeg_missing');
    $('#ffmpegStatus').className = 'ffmpeg-bad';
  }
}
// In-app automatic install (v2.0.2): the backend downloads ffmpeg into
// bin/ beside the exe and reports progress via ffmpeg:install events.
function startInstallFFmpeg() {
  $('#ffmpegInstallBtn').disabled = true;
  const el = $('#ffmpegStatus');
  el.textContent = fmt(t('install_downloading'), { pct: 0, speed: '0.0' });
  el.className = 'ffmpeg-bad';
  App.InstallFFmpeg().catch(() => { $('#ffmpegInstallBtn').disabled = false; });
}
EventsOn('ffmpeg:install', (d) => {
  const el = $('#ffmpegStatus');
  if (d.stage === 'downloading') {
    $('#ffmpegInstallBtn').disabled = true;
    el.textContent = fmt(t('install_downloading'), { pct: d.pct, speed: (d.speed || 0).toFixed(1) });
    el.className = 'ffmpeg-bad';
  } else if (d.stage === 'extracting') {
    el.textContent = t('install_extracting');
  } else if (d.stage === 'done') {
    $('#ffmpegInstallBtn').disabled = false;
    refreshFFmpeg(false);
  } else if (d.stage === 'error') {
    $('#ffmpegInstallBtn').disabled = false;
    el.textContent = fmt(t('install_failed'), { err: d.message || '' });
    el.className = 'ffmpeg-bad';
  }
});
$('#ffmpegInstallBtn').addEventListener('click', startInstallFFmpeg);
$('#ffmpegTestBtn').addEventListener('click', async () => {
  try {
    const r = await App.FFmpegSelfTest();
    showDialog(t('ffmpeg_selftest'), r.ok ? t('selftest_ok') : fmt(t('selftest_fail'), { err: r.message || '' }));
  } catch (e) { showDialog(t('err_title'), String(e)); }
});

// ---------- sidebar settings summary (always visible, live) ----------
// Static rows in index.html; values updated via textContent so every
// control change (theme, language, checkboxes, ffmpeg status) shows
// immediately without depending on innerHTML rebuilds.
function renderSettings() {
  const s = state.settings;
  const set = (id, text) => { const el = document.getElementById(id); if (el) el.textContent = text; };
  set('ssTheme', state.theme === 'dark' ? t('dark') : t('light'));
  set('ssMinSim', '≥ ' + s.minSim + '%');
  set('ssVideo', t('scan_' + (s.scanMode || 'all') + '_short'));
  set('ssEco', s.eco ? t('yes') : t('no'));
  set('ssAfter', t('after_' + (s.afterAction || 'awake') + '_short'));
  set('ssCache', s.cacheDisabled ? t('no') : t('yes'));
  set('ssClip', s.partialClipDisabled ? t('no') : t('yes'));
  set('ssRef', String((s.referenceDirs || []).length));
  set('ssFfmpeg', state.ffmpeg.available ? t('ffmpeg_short_ok') : t('ffmpeg_short_missing'));
  set('ssLang', state.lang === 'zh' ? '中文' : 'English');
}

$('#sumBrokenCard').addEventListener('click', () => {
  const list = (state.broken || []).map((b) => `[${b.kind}] ${b.path}\n  ${b.error}`).join('\n');
  showDialog(t('broken_title'), list || '0');
});

// ---------- startup ----------
(async function init() {
  try {
    const s = await App.GetSettings();
    if (s) {
      state.settings = { folder: s.folder || '', minSim: s.minSim || 97, scanMode: s.scanMode || (s.includeVideo === false ? 'photo' : 'all'), eco: s.eco === true, afterAction: ['awake', 'sleep', 'none'].includes(s.afterAction) ? s.afterAction : 'awake', cacheDisabled: s.cacheDisabled === true, referenceDirs: Array.isArray(s.referenceDirs) ? s.referenceDirs : [], partialClipDisabled: s.partialClipDisabled === true };
      state.theme = s.theme === 'light' ? 'light' : 'dark';
      state.lang = s.lang === 'en' ? 'en' : 'zh';
      $('#folderInput').value = state.settings.folder;
      $('#minSim').value = String(state.settings.minSim);
      $('#scanMode').value = state.settings.scanMode;
      $('#ecoMode').checked = state.settings.eco;
      $('#afterAction').value = state.settings.afterAction;
      $('#cacheMode').checked = !state.settings.cacheDisabled;
      $('#clipMode').checked = !state.settings.partialClipDisabled;
      renderRefList();
    }
  } catch (e) { /* first run: defaults */ }
  document.documentElement.dataset.theme = state.theme;
  applyI18n();
  $('#ffmpegStatus').textContent = t('ffmpeg_checking');
  await refreshFFmpeg(true);
})();
