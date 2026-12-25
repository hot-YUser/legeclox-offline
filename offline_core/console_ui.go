package offlinecore

import (
	"fmt"
	"net/http"
)

func (gs *GameState) serveConsoleUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, consoleHTML)
}

const consoleHTML = `<!doctype html>
<html lang="zh-TW">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>Legend Clover X Offline</title>
<script>
(function(){
  const p = new URLSearchParams(location.search);
  const th = p.get('theme');
  if (th === 'light' || th === 'dark') document.documentElement.setAttribute('data-theme', th);
})();
</script>
<style>
:root, :root[data-theme="light"]{
  color-scheme:light;
  --surface:#f6fbf5;
  --sc-lowest:#ffffff;
  --sc-low:#f0f5ef;
  --sc:#eaefe9;
  --sc-high:#e4eae4;
  --sc-highest:#dfe4de;
  --primary:#2e6a4e;
  --on-primary:#ffffff;
  --primary-container:#b3f1ce;
  --on-primary-container:#002113;
  --secondary-container:#d1e8d9;
  --on-secondary-container:#0d1f16;
  --tertiary-container:#c7e7f5;
  --on-tertiary-container:#001f28;
  --on-surface:#181d19;
  --on-surface-variant:#414942;
  --outline:#717972;
  --outline-variant:#c0c9c0;
  --error:#ba1a1a;
  --error-container:#ffdad6;
  --on-error-container:#410002;
}
@media (prefers-color-scheme:dark){
  :root:not([data-theme="light"]){
    color-scheme:dark;
    --surface:#101511;
    --sc-lowest:#0b0f0c;
    --sc-low:#181d19;
    --sc:#1c211d;
    --sc-high:#262b27;
    --sc-highest:#313632;
    --primary:#97d4b3;
    --on-primary:#003823;
    --primary-container:#115137;
    --on-primary-container:#b3f1ce;
    --secondary-container:#364b3f;
    --on-secondary-container:#d1e8d9;
    --tertiary-container:#204b59;
    --on-tertiary-container:#c7e7f5;
    --on-surface:#dfe4de;
    --on-surface-variant:#c0c9c0;
    --outline:#8a938b;
    --outline-variant:#414942;
    --error:#ffb4ab;
    --error-container:#93000a;
    --on-error-container:#ffdad6;
  }
}
:root[data-theme="dark"]{
  color-scheme:dark;
  --surface:#101511;
  --sc-lowest:#0b0f0c;
  --sc-low:#181d19;
  --sc:#1c211d;
  --sc-high:#262b27;
  --sc-highest:#313632;
  --primary:#97d4b3;
  --on-primary:#003823;
  --primary-container:#115137;
  --on-primary-container:#b3f1ce;
  --secondary-container:#364b3f;
  --on-secondary-container:#d1e8d9;
  --tertiary-container:#204b59;
  --on-tertiary-container:#c7e7f5;
  --on-surface:#dfe4de;
  --on-surface-variant:#c0c9c0;
  --outline:#8a938b;
  --outline-variant:#414942;
  --error:#ffb4ab;
  --error-container:#93000a;
  --on-error-container:#ffdad6;
}
*{box-sizing:border-box;margin:0;padding:0}
body{
  font-family:"Segoe UI",system-ui,-apple-system,"Microsoft JhengHei","Noto Sans TC",sans-serif;
  background:var(--surface);
  color:var(--on-surface);
  line-height:1.45;
  min-height:100vh;
}
.app{max-width:780px;margin:0 auto;padding:16px 16px 96px}
.topbar{
  position:sticky;top:0;z-index:20;
  display:flex;align-items:center;justify-content:space-between;gap:12px;
  padding:14px 4px 12px;
  background:var(--surface);
}
.topbar-left{display:flex;align-items:center;gap:10px;min-width:0}
.topbar h1{font-size:21px;font-weight:600;letter-spacing:-0.01em;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ver-pill{
  font-size:12px;font-weight:600;padding:3px 10px;border-radius:999px;
  background:var(--secondary-container);color:var(--on-secondary-container);flex-shrink:0;
}
.icon-btn{
  border:none;background:var(--sc-high);color:var(--on-surface);
  width:42px;height:42px;border-radius:999px;cursor:pointer;
  display:inline-flex;align-items:center;justify-content:center;font-size:18px;
  transition:background .15s,transform .1s;flex-shrink:0;
}
.icon-btn:hover{background:var(--sc-highest)}
.icon-btn:active{transform:scale(.96)}
:focus-visible{outline:2px solid var(--primary);outline-offset:2px}

/* MD3 Bottom Navigation Bar (3 destinations) */
.nav-bar{
  position:fixed;left:0;right:0;bottom:0;z-index:25;
  background:var(--sc);
  display:flex;justify-content:center;
  padding:8px 12px 10px;
}
.nav-inner{display:grid;grid-template-columns:repeat(3,1fr);max-width:560px;width:100%;gap:8px}
.nav-item{
  border:none;background:transparent;color:var(--on-surface-variant);
  display:flex;flex-direction:column;align-items:center;gap:4px;
  padding:4px 0;cursor:pointer;font-size:12px;font-weight:600;
}
.nav-pill{
  width:64px;height:32px;border-radius:999px;
  display:flex;align-items:center;justify-content:center;font-size:17px;
  transition:background .18s,color .18s;
}
.nav-item.active{color:var(--on-surface)}
.nav-item.active .nav-pill{background:var(--secondary-container);color:var(--on-secondary-container)}

/* Borderless MD3 Surface Container Cards */
.card{
  background:var(--sc-low);
  border-radius:20px;
  padding:18px 20px;
  margin-bottom:14px;
}
.card-hero{
  background:var(--sc-high);
  border-radius:24px;
  padding:20px 22px;
  margin-bottom:16px;
}
.card-warn{background:var(--error-container);color:var(--on-error-container)}
.card-active{background:var(--primary-container);color:var(--on-primary-container)}
.card-active .muted{color:var(--on-primary-container);opacity:.82}
.card-title{font-size:13px;font-weight:600;color:var(--on-surface-variant);letter-spacing:.02em;margin-bottom:12px}
.muted{font-size:13px;color:var(--on-surface-variant)}
.small{font-size:12px;color:var(--on-surface-variant)}

/* Buttons: Filled / Tonal / Outlined / Text */
.btn{
  border:none;border-radius:999px;min-height:42px;padding:0 20px;
  font-size:14px;font-weight:600;cursor:pointer;
  display:inline-flex;align-items:center;justify-content:center;gap:8px;
  transition:filter .15s,background .15s,opacity .15s;
}
.btn:disabled{opacity:.42;cursor:not-allowed}
.btn-filled{background:var(--primary);color:var(--on-primary)}
.btn-filled:hover:not(:disabled){filter:brightness(1.06)}
.btn-tonal{background:var(--secondary-container);color:var(--on-secondary-container)}
.btn-tonal:hover:not(:disabled){filter:brightness(.97)}
.btn-outlined{background:transparent;color:var(--primary);border:1px solid var(--outline)}
.btn-text{background:transparent;color:var(--primary);padding:0 12px;min-height:36px}
.btn-danger{background:var(--error-container);color:var(--on-error-container)}
.btn-sm{min-height:34px;padding:0 14px;font-size:13px}
.btn-row{display:flex;flex-wrap:wrap;gap:10px;align-items:center}
.btn-row-grow{display:grid;grid-template-columns:1fr 1fr;gap:10px}

/* Segmented Buttons */
.seg-row{
  display:flex;border:1px solid var(--outline);border-radius:999px;overflow:hidden;width:100%;
}
.seg-btn{
  flex:1;min-width:0;border:none;border-right:1px solid var(--outline);background:transparent;
  color:var(--on-surface);min-height:40px;padding:0 10px;font-size:13px;font-weight:600;cursor:pointer;
  transition:background .15s,color .15s;
  white-space:nowrap;overflow:hidden;text-overflow:ellipsis;
}
.seg-btn:last-child{border-right:none}
.seg-btn.active{background:var(--secondary-container);color:var(--on-secondary-container)}
.seg-btn.active::before{content:"\2713  ";font-weight:700}
.trans-wrap{margin-top:12px}
.trans-cov{margin-top:8px;font-size:12px;color:var(--on-surface-variant);font-variant-numeric:tabular-nums}
.ico{width:20px;height:20px;fill:currentColor;display:block}

/* Chips */
.chip-row{display:flex;flex-wrap:wrap;gap:8px}
.chip{
  border:1px solid var(--outline-variant);background:var(--sc-lowest);color:var(--on-surface);
  min-height:34px;padding:0 14px;border-radius:8px;font-size:13px;font-weight:500;cursor:pointer;
  display:inline-flex;align-items:center;gap:6px;transition:background .15s,border-color .15s;
}
.chip.active{background:var(--secondary-container);border-color:transparent;color:var(--on-secondary-container);font-weight:600}
.chip.locked{opacity:.58;border-style:dashed}
.tag{
  display:inline-flex;align-items:center;padding:3px 10px;border-radius:999px;
  font-size:12px;font-weight:600;background:var(--sc-highest);color:var(--on-surface-variant);
}
.tag-primary{background:var(--primary);color:var(--on-primary)}
.tag-ok{background:var(--secondary-container);color:var(--on-secondary-container)}
.tag-lock{background:var(--error-container);color:var(--on-error-container)}

/* Hero Metrics */
.hero-head{display:flex;justify-content:space-between;align-items:flex-start;gap:10px;margin-bottom:14px}
.hero-name{font-size:20px;font-weight:700}
.metrics{display:grid;grid-template-columns:repeat(3,1fr);gap:10px;margin-bottom:16px}
.metric{background:var(--sc-low);border-radius:14px;padding:10px 12px}
.metric .k{font-size:11px;color:var(--on-surface-variant)}
.metric .v{font-size:16px;font-weight:700;margin-top:2px}

/* ListItem */
.list-item{
  display:flex;align-items:center;justify-content:space-between;gap:14px;
  padding:12px 0;border-bottom:1px solid var(--outline-variant);
}
.list-item-wrap{flex-wrap:wrap;gap:10px}
.list-item:last-child{border-bottom:none}
.list-main{min-width:0;flex:1}
.list-title{font-size:15px;font-weight:600}
.list-sub{font-size:12px;color:var(--on-surface-variant);margin-top:2px}

/* Inputs & Sliders */
.field{
  width:100%;min-height:44px;padding:8px 14px;border-radius:12px;
  border:1px solid var(--outline);background:var(--sc-lowest);color:var(--on-surface);font-size:14px;
}
.field:focus{outline:2px solid var(--primary);border-color:transparent}
.slider-head{display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;gap:8px}
input[type=range]{width:100%;accent-color:var(--primary);height:6px;cursor:pointer}
.switch{position:relative;display:inline-block;width:50px;height:30px;flex-shrink:0}
.switch input{opacity:0;width:0;height:0}
.switch-track{
  position:absolute;inset:0;border-radius:999px;background:var(--sc-highest);
  border:2px solid var(--outline);cursor:pointer;transition:.2s;
}
.switch-track:before{
  content:"";position:absolute;left:4px;top:4px;width:18px;height:18px;border-radius:50%;
  background:var(--outline);transition:.2s;
}
.switch input:checked + .switch-track{background:var(--primary);border-color:var(--primary)}
.switch input:checked + .switch-track:before{transform:translateX(20px);background:var(--on-primary)}

/* Panels & Views */
.view{display:none}.view.active{display:block}
.subpanel{display:none}.subpanel.active{display:block}

/* Lock Box */
.lock-banner{
  display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;
  background:var(--sc-highest);border-radius:14px;padding:10px 14px;margin-top:8px;
}

/* Search Lists */
.scroll-list{
  max-height:320px;overflow:auto;border-radius:16px;background:var(--sc-lowest);margin-top:10px;
}
.scroll-row{
  display:flex;align-items:center;justify-content:space-between;gap:10px;
  padding:10px 14px;border-bottom:1px solid var(--outline-variant);
}
.scroll-row:last-child{border-bottom:none}
.scroll-row:hover{background:var(--sc-low)}

/* Progress */
.prog-track{height:8px;border-radius:999px;background:var(--sc-highest);overflow:hidden;margin:10px 0 6px}
.prog-fill{height:100%;background:var(--primary);width:0%;transition:width .25s}

/* Dialog / Bottom Sheet */
.backdrop{
  position:fixed;inset:0;z-index:50;background:rgba(0,0,0,.45);
  display:none;align-items:center;justify-content:center;padding:16px;
}
.backdrop.open{display:flex}
.sheet{
  background:var(--sc-high);color:var(--on-surface);
  border-radius:28px;max-width:520px;width:100%;max-height:86vh;overflow:auto;padding:22px 24px;
}
.sheet-head{display:flex;justify-content:space-between;align-items:center;margin-bottom:16px}
.sheet-head h2{font-size:20px;font-weight:600}
.preset-opt{
  width:100%;text-align:left;border:none;border-radius:16px;padding:14px 16px;margin-bottom:10px;
  background:var(--sc-low);color:var(--on-surface);cursor:pointer;transition:background .15s;
}
.preset-opt:hover{background:var(--secondary-container);color:var(--on-secondary-container)}
.preset-opt .t{font-size:15px;font-weight:600}
.preset-opt .d{font-size:12px;opacity:.82;margin-top:3px}

/* Logs & Snackbar */
.logbox{
  font-family:ui-monospace,Consolas,monospace;font-size:12px;max-height:170px;overflow:auto;
  background:var(--sc-lowest);border-radius:14px;padding:10px 12px;margin-top:8px;
}
.mono{font-family:ui-monospace,Consolas,monospace;font-size:12px;color:var(--on-surface-variant);word-break:break-all}
.snackbar{
  position:fixed;bottom:84px;left:50%;transform:translateX(-50%);z-index:80;
  background:var(--on-surface);color:var(--surface);
  padding:11px 20px;border-radius:12px;font-size:14px;font-weight:500;
  opacity:0;pointer-events:none;transition:opacity .2s;max-width:92vw;
}
.snackbar.show{opacity:1}
details summary{cursor:pointer;font-weight:600;padding:6px 0;list-style:none}
details summary::marker{display:none}
.trans-details{margin-top:12px;border-top:1px solid var(--outline-variant);padding-top:8px}
.trans-details summary{font-size:13px;color:var(--primary);display:flex;align-items:center;justify-content:space-between}
.trans-details summary::after{content:"\25BE";font-size:12px;transition:transform .15s}
.trans-details[open] summary::after{transform:rotate(180deg)}
.desktop-actions{display:flex;flex-wrap:wrap;gap:8px;margin-top:12px}
.card-info{background:var(--tertiary-container);color:var(--on-tertiary-container)}
.card-info .muted{color:var(--on-tertiary-container);opacity:.86}
@media (max-width:480px){
  .app{padding:10px 12px 92px}
  .card,.card-hero{padding:14px 16px}
  .btn-row-grow{grid-template-columns:1fr}
  .metrics{grid-template-columns:repeat(3,minmax(0,1fr));gap:6px}
  .metric{padding:8px 8px}
  .metric .v{font-size:14px}
  .seg-btn{padding:0 6px;font-size:12px}
  .list-item{flex-wrap:wrap;gap:8px}
  .hero-head{flex-wrap:wrap}
  .sheet{padding:18px 18px;border-radius:22px}
}
</style>
</head>
<body>
<div class="app">
  <!-- Main Top Bar -->
  <div class="topbar" id="main-topbar">
    <div class="topbar-left">
      <h1 data-i18n="app_title">傳奇四葉草 X Offline</h1>
      <span class="ver-pill" data-i18n="version_label">v6.0.0</span>
    </div>
    <button class="icon-btn" id="btn-open-settings" onclick="openSettings()" title="設定" aria-label="設定" data-i18n-aria="settings_title"><svg class="ico" viewBox="0 0 24 24"><path d="M19.14 12.94c.04-.31.06-.63.06-.94s-.02-.63-.06-.94l2.03-1.58a.5.5 0 0 0 .12-.64l-1.92-3.32a.5.5 0 0 0-.6-.22l-2.39.96a7.28 7.28 0 0 0-1.63-.94l-.36-2.54a.49.49 0 0 0-.49-.42h-3.84a.49.49 0 0 0-.49.42l-.36 2.54c-.58.23-1.13.55-1.63.94l-2.39-.96a.5.5 0 0 0-.6.22L2.71 8.84a.5.5 0 0 0 .12.64l2.03 1.58c-.04.31-.06.63-.06.94s.02.63.06.94l-2.03 1.58a.5.5 0 0 0-.12.64l1.92 3.32a.5.5 0 0 0 .6.22l2.39-.96c.5.39 1.05.71 1.63.94l.36 2.54c.04.24.25.42.49.42h3.84c.24 0 .45-.18.49-.42l.36-2.54c.58-.23 1.13-.55 1.63-.94l2.39.96a.5.5 0 0 0 .6-.22l1.92-3.32a.5.5 0 0 0-.12-.64l-2.03-1.58zM12 15.5A3.5 3.5 0 1 1 12 8.5a3.5 3.5 0 0 1 0 7z"/></svg></button>
  </div>

  <!-- Save Editor Top Bar -->
  <div class="topbar" id="editor-topbar" style="display:none">
    <div class="topbar-left">
      <button class="icon-btn" id="btn-ed-back" onclick="closeEditor()" aria-label="返回" data-i18n-aria="btn_back"><svg class="ico" viewBox="0 0 24 24"><path d="M20 11H7.83l5.59-5.59L12 4l-8 8 8 8 1.41-1.41L7.83 13H20v-2z"/></svg></button>
      <div>
        <h1 data-i18n="editor_title">存檔進度調整</h1>
        <div class="small" id="ed-slot-sub"></div>
      </div>
    </div>
    <button class="btn btn-tonal btn-sm" id="btn-undo" onclick="undoLastEdit()" disabled data-i18n="btn_undo">復原上一步</button>
  </div>

  <div class="card card-warn" id="offline-banner" style="display:none" role="alert">
    <div class="list-title" id="offline-banner-txt" data-i18n="msg_server_offline">離線服務已離線或無法連線</div>
  </div>

  <!-- VIEW 1: HOME -->
  <div id="view-home" class="view active">
    <div class="card card-warn" id="webview2-banner" style="display:none" role="alert">
      <div class="list-title" data-i18n="webview2_missing_title">未偵測到 WebView2 Runtime</div>
      <div class="list-sub" style="color:inherit;opacity:.9;margin-top:4px" data-i18n="webview2_missing_msg"></div>
    </div>

    <div class="card card-info" id="restart-banner" style="display:none" role="status">
      <div class="list-item list-item-wrap" style="padding:0;border:none">
        <div class="list-main">
          <div class="list-title" data-i18n="restart_required_title">需要重新啟動遊戲</div>
          <div class="list-sub" style="color:inherit;opacity:.88;margin-top:2px" data-i18n="restart_required_msg"></div>
        </div>
        <button class="btn btn-filled btn-sm" id="btn-banner-restart" onclick="launchGame(true)" data-i18n="btn_restart_game">立即重啟遊戲</button>
      </div>
    </div>

    <div class="card card-warn" id="missing-banner" style="display:none">
      <div class="list-title" data-i18n="assets_missing_title">尚未下載離線資源包</div>
      <div class="list-sub" style="color:inherit;opacity:.88;margin:4px 0 12px" data-i18n="assets_missing_msg"></div>
      <div class="btn-row">
        <button class="btn btn-filled btn-sm" onclick="startDownload('required')" data-i18n="btn_download_required">下載必要資源</button>
        <button class="btn btn-tonal btn-sm" onclick="startDownload('all')" data-i18n="btn_download_all">下載全部資源</button>
      </div>
    </div>

    <div class="card" id="dl-banner" style="display:none">
      <div class="slider-head">
        <strong id="dl-title" data-i18n="dl_downloading">下載中...</strong>
        <button class="btn btn-danger btn-sm" onclick="cancelDownload()" data-i18n="btn_cancel_download">取消下載</button>
      </div>
      <div class="prog-track"><div class="prog-fill" id="dl-bar"></div></div>
      <div class="slider-head small"><span id="dl-pack">-</span><span id="dl-pct">0%</span></div>
    </div>

    <div class="card-hero">
      <div class="hero-head">
        <div>
          <div class="hero-name" id="hero-slot-name">-</div>
          <div class="small" id="hero-player-sub" style="margin-top:3px">-</div>
        </div>
        <button class="chip" id="hero-eco-tag" onclick="toggleActiveEconomy()" style="display:inline-flex;align-items:center;gap:6px;flex-shrink:0">
          <svg class="ico" style="width:16px;height:16px" viewBox="0 0 24 24"><path d="M6.99 11L3 15l3.99 4v-3H14v-2H6.99v-3zM21 9l-3.99-4v3H10v2h7.01v3L21 9z"/></svg>
          <span id="hero-eco-lbl">-</span>
        </button>
      </div>
      <div class="metrics">
        <div class="metric"><div class="k" data-i18n="label_rank">Rank</div><div class="v" id="hero-rank">-</div></div>
        <div class="metric"><div class="k" data-i18n="label_main_story">主線</div><div class="v" id="hero-main">-</div></div>
        <div class="metric"><div class="k" data-i18n="label_characters">角色</div><div class="v" id="hero-chars">-</div></div>
      </div>
      <div class="btn-row-grow">
        <button class="btn btn-filled" id="btn-hero-launch" onclick="onHeroLaunchClick()" data-i18n="btn_launch">啟動遊戲</button>
        <button class="btn btn-tonal" onclick="openEditor()" data-i18n="btn_edit_progress">調整進度</button>
      </div>
    </div>

    <div class="card">
      <div class="card-title" data-i18n="section_language">遊戲顯示語言</div>
      <div class="seg-row" id="lang-seg">
        <button class="seg-btn" data-lang="ja" onclick="setGameLang('ja')" data-i18n="lang_ja">日本語</button>
        <button class="seg-btn" data-lang="zh-TW" onclick="setGameLang('zh-TW')" data-i18n="lang_zh_tw">繁體中文</button>
        <button class="seg-btn" data-lang="en" onclick="setGameLang('en')" data-i18n="lang_en">English</button>
      </div>
      <div id="trans-mode-wrap" class="trans-wrap" style="display:none">
        <div class="seg-row" id="trans-mode-seg">
          <button class="seg-btn" data-tmode="official" onclick="setTransMode('official')" data-i18n="trans_mode_official">僅官方</button>
          <button class="seg-btn" data-tmode="community" onclick="setTransMode('community')" data-i18n="trans_mode_community">官方＋人工</button>
          <button class="seg-btn" data-tmode="ai" onclick="setTransMode('ai')" data-i18n="trans_mode_ai">＋AI機翻</button>
        </div>
        <div class="trans-cov" id="trans-cov-line" style="display:none"></div>
      </div>
      <div class="small" style="margin-top:10px" data-i18n="btn_restart_notice"></div>
    </div>

    <div class="card">
      <div class="card-title" data-i18n="section_quick_slots">快速切換存檔</div>
      <div class="chip-row" id="quick-slot-chips"></div>
    </div>
  </div>

  <!-- VIEW 2: SAVES -->
  <div id="view-save" class="view">
    <div class="slider-head" style="margin-bottom:14px">
      <h2 style="font-size:18px;font-weight:600" data-i18n="section_slots">存檔管理</h2>
      <button class="btn btn-filled btn-sm" onclick="openNewSlotModal()">+ <span data-i18n="btn_new_slot">新增存檔</span></button>
    </div>
    <div id="slots-list"></div>
    <input type="file" id="importFile" accept=".json" style="display:none" onchange="doImportFile(event)">
  </div>

  <!-- VIEW 3: ASSETS -->
  <div id="view-assets" class="view">
    <div class="card">
      <div class="list-item">
        <div class="list-main">
          <div class="list-title" data-i18n="label_assets_base">JP 5.1.0 基底資源</div>
          <div class="list-sub mono" id="st-assets-root">-</div>
        </div>
        <span class="tag" id="st-base">-</span>
      </div>
      <div class="list-item">
        <div class="list-main">
          <div class="list-title" data-i18n="label_assets_overlay">多語覆蓋層</div>
        </div>
        <span class="tag" id="st-ov">-</span>
      </div>
      <div class="list-item">
        <div class="list-main">
          <div class="list-title" data-i18n="toggle_auto_download">缺檔時按需自動補載語音／影片</div>
          <div class="list-sub" data-i18n="toggle_auto_download_desc"></div>
        </div>
        <label class="switch">
          <input type="checkbox" id="opt-auto-dl" onchange="saveConfig({auto_download:this.checked})">
          <span class="switch-track"></span>
        </label>
      </div>
    </div>

    <div class="card" id="trans-packs-card">
      <div class="slider-head" style="margin-bottom:4px">
        <div class="card-title" style="margin:0" data-i18n="section_translation_packs">翻譯包</div>
        <span class="tag" id="trans-lang-tag" style="display:none"></span>
      </div>
      <div class="list-item">
        <div class="list-main">
          <div class="list-title" data-i18n="label_trans_ai_pack">AI 機翻包</div>
          <div class="list-sub" id="trans-ai-sub" style="display:none"></div>
        </div>
        <span class="tag" id="trans-ai-tag">-</span>
      </div>
      <div class="list-item">
        <div class="list-main">
          <div class="list-title" data-i18n="label_trans_community_pack">社群人工包</div>
          <div class="list-sub" id="trans-comm-sub" style="display:none"></div>
        </div>
        <span class="tag" id="trans-comm-tag">-</span>
      </div>
      <div class="btn-row-grow" style="margin-top:12px">
        <button class="btn btn-tonal btn-sm" id="btn-trans-sync" onclick="syncCommunityTrans()" data-i18n="btn_trans_sync">檢查社群翻譯更新</button>
        <button class="btn btn-outlined btn-sm" id="btn-trans-import" onclick="triggerImportTrans('community')" data-i18n="btn_trans_import">匯入翻譯檔</button>
      </div>
      <div class="btn-row-grow" style="margin-top:8px">
        <button class="btn btn-outlined btn-sm" id="btn-trans-import-ai" onclick="triggerImportTrans('ai')" data-i18n="btn_trans_import_ai">匯入本機 AI 機翻包</button>
        <button class="btn btn-danger btn-sm" id="btn-trans-clear" onclick="openTransClearModal()" data-i18n="btn_trans_clear">清除自訂翻譯包</button>
      </div>
      <div class="trans-cov" id="trans-card-cov" style="display:none"></div>
      <details class="trans-details" id="trans-url-details">
        <summary data-i18n="label_trans_community_url">社群翻譯來源網址</summary>
        <div class="btn-row" style="margin-top:8px">
          <input class="field" id="trans-comm-url" type="url" style="flex:1;min-width:180px" placeholder="https://...">
          <button class="btn btn-tonal btn-sm" id="btn-trans-save-url" onclick="saveCommunityTransUrl()" data-i18n="btn_trans_save_url">儲存網址</button>
        </div>
        <div class="small" style="margin-top:6px" data-i18n="hint_trans_community_url">留空以停用社群翻譯雲端同步</div>
      </details>
      <input type="file" id="importTransFile" accept=".gz,.json" style="display:none" onchange="doImportTransFile(event)">
      <input type="file" id="importTransAiFile" accept=".gz" style="display:none" onchange="doImportTransAiFile(event)">
    </div>

    <div class="card">
      <div class="slider-head" style="margin-bottom:10px">
        <div class="card-title" style="margin:0" data-i18n="label_packs">可選分包狀態</div>
        <div class="btn-row">
          <button class="btn btn-tonal btn-sm" onclick="startDownload('required')" data-i18n="btn_download_required">下載必要資源</button>
          <button class="btn btn-outlined btn-sm" onclick="startDownload('all')" data-i18n="btn_download_all">下載全部資源</button>
        </div>
      </div>
      <div id="packs-list"></div>
    </div>
  </div>

  <!-- VIEW 4: SAVE PROGRESS EDITOR -->
  <div id="view-editor" class="view">
    <div class="card card-warn" id="ed-tutorial-card" style="display:none">
      <div class="list-title" data-i18n="editor_tutorial_title">此存檔尚處於序章教學階段</div>
      <div class="list-sub" style="color:inherit;opacity:.9;margin:6px 0 12px" data-i18n="editor_tutorial_msg"></div>
      <button class="btn btn-filled" onclick="mutateSave('complete_tutorial',{})" data-i18n="editor_btn_complete_tutorial">一鍵完成序章教學</button>
    </div>

    <div id="ed-body">
      <div class="small" style="margin-bottom:12px" data-i18n="editor_restart_hint"></div>
      <div class="seg-row" id="ed-tabs" style="margin-bottom:14px">
        <button class="seg-btn active" data-sub="progress" onclick="showEditorSub('progress',this)" data-i18n="editor_tab_progress">進度</button>
        <button class="seg-btn" data-sub="resources" onclick="showEditorSub('resources',this)" data-i18n="editor_tab_resources">物資</button>
        <button class="seg-btn" data-sub="chars" onclick="showEditorSub('chars',this)" data-i18n="editor_tab_chars">角色</button>
        <button class="seg-btn" data-sub="systems" onclick="showEditorSub('systems',this)" data-i18n="editor_tab_systems">養成</button>
      </div>

      <!-- Sub 1: Progress -->
      <div id="ed-sub-progress" class="subpanel active">
        <div class="card">
          <div class="slider-head">
            <span class="list-title" data-i18n="editor_player_rank">玩家等級</span>
            <strong id="ed-rank-val">1</strong>
          </div>
          <input type="range" id="ed-rank-sl" min="1" max="100" value="1" oninput="document.getElementById('ed-rank-val').textContent=this.value">
          <div class="btn-row" style="margin-top:10px">
            <button class="btn btn-tonal btn-sm" onclick="applyRankOnly()" data-i18n="btn_apply_level">套用等級</button>
            <button class="chip" onclick="setRankVal(50)">Rank 50</button>
            <button class="chip" onclick="setRankVal(100)">Rank 100</button>
          </div>
        </div>

        <div class="card">
          <div class="slider-head">
            <span class="list-title" data-i18n="editor_master_rank">大師等級</span>
            <strong id="ed-mr-val">0</strong>
          </div>
          <input type="range" id="ed-mr-sl" min="0" max="20" value="0" oninput="document.getElementById('ed-mr-val').textContent=this.value">
          <div id="ed-mr-lock" class="lock-banner" style="display:none">
            <span class="small" id="ed-mr-lock-txt"></span>
            <button class="btn btn-tonal btn-sm" onclick="mutateSave('set_account_progress',{master_rank:parseInt(document.getElementById('ed-mr-sl').value,10)||1},true)" data-i18n="editor_btn_auto_unlock">推進至此解鎖並套用</button>
          </div>
          <div class="btn-row" style="margin-top:10px" id="ed-mr-actions">
            <button class="btn btn-tonal btn-sm" onclick="mutateSave('set_account_progress',{master_rank:parseInt(document.getElementById('ed-mr-sl').value,10)})" data-i18n="btn_apply">套用</button>
          </div>
        </div>

        <div class="card">
          <div class="slider-head">
            <span class="list-title" data-i18n="label_main_story">主線</span>
            <strong id="ed-main-val">-</strong>
          </div>
          <div class="seg-row" style="margin:8px 0 12px">
            <button class="seg-btn active" id="ed-p1-btn" onclick="selectMainPart(1)" data-i18n="editor_main_part1">第 1 部</button>
            <button class="seg-btn" id="ed-p2-btn" onclick="selectMainPart(2)" data-i18n="editor_main_part2">第 2 部</button>
          </div>
          <input type="range" id="ed-chap-sl" min="0" max="152" value="3" oninput="updateChapPreview()">
          <div class="small" id="ed-chap-name" style="margin:6px 0 10px">-</div>
          <div class="btn-row" style="margin-bottom:14px">
            <button class="btn btn-filled btn-sm" onclick="applyMainStory()" data-i18n="btn_apply">套用</button>
          </div>
          <div class="card-title" data-i18n="editor_milestones">關鍵解鎖里程碑快選</div>
          <div class="chip-row" id="ed-milestone-chips"></div>
        </div>

        <div class="card">
          <div class="card-title" data-i18n="editor_content_clears">常駐關卡通關</div>
          <div id="ed-content-clears-list"></div>
        </div>
      </div>

      <!-- Sub 2: Resources -->
      <div id="ed-sub-resources" class="subpanel">
        <div class="card">
          <div class="card-title" data-i18n="editor_economy_mode">資源消耗模式</div>
          <div class="seg-row" id="ed-eco-seg">
            <button class="seg-btn" id="ed-eco-normal" onclick="setEditorEconomy('normal')" data-i18n="eco_normal">正常消耗</button>
            <button class="seg-btn" id="ed-eco-sandbox" onclick="setEditorEconomy('sandbox')" data-i18n="eco_sandbox">無限資源</button>
          </div>
          <div class="small" id="ed-eco-desc" style="margin-top:10px"></div>
        </div>

        <div class="card">
          <div class="card-title" data-i18n="editor_currencies">基礎貨幣</div>
          <div class="list-item list-item-wrap">
            <div class="list-main">
              <div class="list-title" data-i18n="label_free_stone">免費魔寶石</div>
              <div class="list-sub" id="ed-cur-stone">0</div>
            </div>
            <div class="btn-row">
              <input class="field" id="ed-in-stone" type="number" min="0" max="9999999" style="width:130px">
              <button class="btn btn-tonal btn-sm" onclick="applyCurrency('free_stone','ed-in-stone')" data-i18n="btn_apply">套用</button>
            </div>
          </div>
          <div class="list-item list-item-wrap">
            <div class="list-main">
              <div class="list-title" data-i18n="label_gold">金幣</div>
              <div class="list-sub" id="ed-cur-gold">0</div>
            </div>
            <div class="btn-row">
              <input class="field" id="ed-in-gold" type="number" min="0" max="999999999" style="width:130px">
              <button class="btn btn-tonal btn-sm" onclick="applyCurrency('gold','ed-in-gold')" data-i18n="btn_apply">套用</button>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-title" data-i18n="editor_supply_packs">一鍵補給官方物資包</div>
          <div class="chip-row" id="ed-pack-chips"></div>
        </div>

        <div class="card">
          <div class="card-title" data-i18n="editor_item_search">搜尋官方道具</div>
          <input class="field" id="ed-item-q" oninput="renderItemSearch()" placeholder="搜尋道具名稱或 ID...">
          <div class="chip-row" id="ed-item-groups" style="margin-top:10px"></div>
          <div class="scroll-list" id="ed-item-results"></div>
        </div>
      </div>

      <!-- Sub 3: Characters -->
      <div id="ed-sub-chars" class="subpanel">
        <div class="card">
          <div class="card-title" data-i18n="editor_char_batch">角色批次取得與養成</div>
          <div class="chip-row" style="margin-bottom:14px">
            <button class="btn btn-filled btn-sm" onclick="mutateSave('batch_characters',{acquire:'all'})" data-i18n="editor_acquire_all">全 439 角色</button>
            <button class="btn btn-tonal btn-sm" onclick="mutateSave('batch_characters',{acquire:'ssr'})" data-i18n="editor_acquire_ssr">全部 SSR</button>
            <button class="btn btn-tonal btn-sm" onclick="mutateSave('batch_characters',{acquire:'sr'})" data-i18n="editor_acquire_sr">全部 SR</button>
            <button class="btn btn-tonal btn-sm" onclick="mutateSave('batch_characters',{acquire:'r'})" data-i18n="editor_acquire_r">全部 R</button>
          </div>
          <div class="btn-row" style="margin-bottom:14px">
            <select class="field" id="ed-ver-sel" style="width:auto;min-width:150px">
              <option value="1.15.0" data-i18n="editor_ver_v1_early">v1.x 初期</option>
              <option value="1.99.9" data-i18n="editor_ver_v1_all">v1.x 全部</option>
              <option value="2.99.9" data-i18n="editor_ver_v2">v2.x 以前</option>
              <option value="3.99.9" data-i18n="editor_ver_v3">v3.x 以前</option>
              <option value="4.3.0" data-i18n="editor_ver_v43">v4.3.0 繁中同期</option>
              <option value="5.1.0" data-i18n="editor_ver_v51">v5.1.0 全部</option>
            </select>
            <button class="btn btn-outlined btn-sm" onclick="mutateSave('batch_characters',{acquire:'by_version',max_version:document.getElementById('ed-ver-sel').value})" data-i18n="editor_acquire_ver">按版本年代取得</button>
          </div>

          <div class="list-item">
            <div class="list-main">
              <div class="list-title" data-i18n="editor_char_level">角色等級</div>
              <div class="list-sub" id="ed-cap-hint">-</div>
            </div>
            <div class="btn-row">
              <input class="field" id="ed-batch-lv" type="number" min="1" max="120" value="100" style="width:88px">
              <button class="btn btn-tonal btn-sm" onclick="mutateSave('batch_characters',{level:parseInt(document.getElementById('ed-batch-lv').value,10)||1})" data-i18n="btn_apply">套用</button>
            </div>
          </div>

          <div class="list-item">
            <div class="list-main"><div class="list-title" data-i18n="editor_char_break_limit">限界突破</div></div>
            <div class="chip-row">
              <button class="chip" onclick="mutateSave('batch_characters',{break_limit:3})">★3</button>
              <button class="chip" onclick="mutateSave('batch_characters',{break_limit:5})">★5</button>
              <button class="chip" onclick="mutateSave('batch_characters',{break_limit:6})">★6 MAX</button>
            </div>
          </div>

          <div class="list-item">
            <div class="list-main"><div class="list-title" data-i18n="editor_char_fav">好感度</div></div>
            <div class="chip-row">
              <button class="chip" onclick="mutateSave('batch_characters',{favorability:1})">Lv.1</button>
              <button class="chip" onclick="mutateSave('batch_characters',{favorability:10})">Lv.10</button>
              <button class="chip" onclick="mutateSave('batch_characters',{favorability:20})">Lv.20 MAX</button>
            </div>
          </div>

          <div class="list-item">
            <div class="list-main">
              <div class="list-title" data-i18n="editor_char_board">強化盤</div>
              <div class="list-sub" id="ed-board-lock-sub"></div>
            </div>
            <div class="chip-row" id="ed-board-btns"></div>
          </div>

          <div class="list-item">
            <div class="list-main">
              <div class="list-title" data-i18n="editor_char_class">大師職階</div>
              <div class="list-sub" id="ed-class-lock-sub"></div>
            </div>
            <div class="chip-row" id="ed-class-btns"></div>
          </div>

          <div class="list-item">
            <div class="list-main"><div class="list-title" data-i18n="editor_char_engage">婚約狀態</div></div>
            <div class="chip-row">
              <button class="chip" onclick="mutateSave('batch_characters',{engage:true})" data-i18n="btn_engage_all">可婚約全開 (244)</button>
              <button class="chip" onclick="mutateSave('batch_characters',{engage:false})" data-i18n="btn_engage_none">全部取消</button>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-title" data-i18n="editor_char_search">搜尋單一角色</div>
          <input class="field" id="ed-char-q" oninput="renderCharSearch()" placeholder="搜尋角色三語名稱或 ID...">
          <div class="scroll-list" id="ed-char-results"></div>
        </div>
      </div>

      <!-- Sub 4: Account Systems -->
      <div id="ed-sub-systems" class="subpanel">
        <div id="ed-systems-container"></div>
      </div>
    </div>
  </div>
</div>

<!-- Bottom Navigation Bar (3 Primary Destinations) -->
<nav class="nav-bar" id="bottom-nav">
  <div class="nav-inner">
    <button class="nav-item active" data-view="home" onclick="switchView('home')">
      <span class="nav-pill"><svg class="ico" viewBox="0 0 24 24"><path d="M10 20v-6h4v6h5v-8h3L12 3 2 12h3v8z"/></svg></span>
      <span data-i18n="tab_home">首頁</span>
    </button>
    <button class="nav-item" data-view="save" onclick="switchView('save')">
      <span class="nav-pill"><svg class="ico" viewBox="0 0 24 24"><path d="M20 2H4c-1 0-2 .9-2 2v3.01c0 .72.43 1.34 1 1.69V20c0 1.1 1.1 2 2 2h14c.9 0 2-.9 2-2V8.7c.57-.35 1-.97 1-1.69V4c0-1.1-1-2-2-2zm-5 12H9v-2h6v2zm5-7H4V4h16v3z"/></svg></span>
      <span data-i18n="tab_save">存檔</span>
    </button>
    <button class="nav-item" data-view="assets" onclick="switchView('assets')">
      <span class="nav-pill"><svg class="ico" viewBox="0 0 24 24"><path d="M19.35 10.04A7.49 7.49 0 0 0 12 4C9.11 4 6.6 5.64 5.35 8.04A5.994 5.994 0 0 0 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96zM17 13l-5 5-5-5h3V9h4v4h3z"/></svg></span>
      <span data-i18n="tab_assets">資源</span>
    </button>
  </div>
</nav>

<!-- MODAL: SETTINGS (Gear Icon) -->
<div class="backdrop" id="modal-settings" onclick="if(event.target===this)closeModal('modal-settings')">
  <div class="sheet" role="dialog" aria-modal="true" aria-labelledby="settings-modal-title">
    <div class="sheet-head">
      <h2 id="settings-modal-title" data-i18n="settings_title">設定</h2>
      <button class="icon-btn" onclick="closeModal('modal-settings')" aria-label="關閉" data-i18n-aria="btn_cancel">&#10005;</button>
    </div>
    <div class="list-item">
      <div class="list-main">
        <div class="list-title" data-i18n="toggle_skip_op">跳過啟動片頭動畫</div>
        <div class="list-sub" data-i18n="toggle_skip_op_desc"></div>
      </div>
      <label class="switch">
        <input type="checkbox" id="opt-skip-op" onchange="saveConfig({skip_opening_movie:this.checked})">
        <span class="switch-track"></span>
      </label>
    </div>
    <div class="list-item">
      <div class="list-main">
        <div class="list-title" data-i18n="section_console_lang">控制台語言</div>
      </div>
      <select id="opt-console-lang" class="field" style="width:auto;min-width:140px" onchange="switchConsoleLang(this.value)">
        <option value="auto" data-i18n="lang_auto">跟隨系統</option>
        <option value="zh-TW">繁體中文</option>
        <option value="ja">日本語</option>
        <option value="en">English</option>
        <option value="zh-CN">简体中文</option>
      </select>
    </div>
    <div class="desktop-actions" id="desktop-controls-row">
      <button class="btn btn-tonal btn-sm" id="btn-open-save-dir" onclick="openDesktopDir('save')" data-i18n="btn_open_save_dir">開啟存檔資料夾</button>
      <button class="btn btn-danger btn-sm" id="btn-shutdown-server" onclick="shutdownServer()" data-i18n="btn_shutdown_server">關閉離線服務</button>
    </div>
    <div style="margin-top:12px">
      <details>
        <summary data-i18n="section_advanced">進階與診斷</summary>
        <div style="margin-top:10px">
          <div class="small" style="margin-bottom:6px" data-i18n="label_private_server">社群私服位址</div>
          <div class="btn-row" style="margin-bottom:12px">
            <input class="field" id="opt-social-url" style="flex:1" placeholder="http://127.0.0.1:8080">
            <button class="btn btn-tonal btn-sm" onclick="saveConfig({social_server_url:document.getElementById('opt-social-url').value.trim()})" data-i18n="btn_apply">套用</button>
          </div>
          <div class="list-item"><span class="small" data-i18n="label_port">Port</span><span class="mono" id="diag-port">-</span></div>
          <div class="list-item"><span class="small" data-i18n="label_storage_path">Save</span><span class="mono" id="diag-save">-</span></div>
          <div class="small" style="margin-top:8px" data-i18n="label_recent_logs">近期 API 日誌</div>
          <div class="logbox" id="diag-logs"></div>
        </div>
      </details>
    </div>
  </div>
</div>

<!-- MODAL: NEW SLOT / RESET PRESET PICKER (3 Presets) -->
<div class="backdrop" id="modal-preset" onclick="if(event.target===this)closeModal('modal-preset')">
  <div class="sheet" role="dialog" aria-modal="true" aria-labelledby="preset-modal-title">
    <div class="sheet-head">
      <h2 id="preset-modal-title" data-i18n="btn_new_slot">新增存檔</h2>
      <button class="icon-btn" onclick="closeModal('modal-preset')" aria-label="關閉" data-i18n-aria="btn_cancel">&#10005;</button>
    </div>
    <div id="preset-name-wrap" style="margin-bottom:14px">
      <input class="field" id="preset-slot-name" placeholder="存檔名稱（可留空自動命名）" onkeydown="if(event.key==='Enter'){event.preventDefault();const first=document.querySelector('#modal-preset .preset-opt');if(first)first.focus();}">
    </div>
    <button class="preset-opt" onclick="confirmPreset('fresh')">
      <div class="t" data-i18n="mode_fresh">從零開荒</div>
      <div class="d" data-i18n="mode_fresh_desc"></div>
    </button>
    <button class="preset-opt" onclick="confirmPreset('part1_clear')">
      <div class="t" data-i18n="mode_part1_clear">第 1 部全破・中期進度</div>
      <div class="d" data-i18n="mode_part1_clear_desc"></div>
    </button>
    <button class="preset-opt" onclick="confirmPreset('full_max')">
      <div class="t" data-i18n="mode_full_max">全解鎖・滿練度</div>
      <div class="d" data-i18n="mode_full_max_desc"></div>
    </button>
  </div>
</div>

<!-- MODAL: SINGLE CHARACTER EDITOR -->
<div class="backdrop" id="modal-char" onclick="if(event.target===this)closeModal('modal-char')">
  <div class="sheet" role="dialog" aria-modal="true" aria-labelledby="char-modal-name">
    <div class="sheet-head">
      <h2 id="char-modal-name">Character</h2>
      <button class="icon-btn" onclick="closeModal('modal-char')" aria-label="關閉" data-i18n-aria="btn_cancel">&#10005;</button>
    </div>
    <div id="char-modal-body"></div>
  </div>
</div>

<!-- MODAL: ITEM QUANTITY EDITOR -->
<div class="backdrop" id="modal-item" onclick="if(event.target===this)closeModal('modal-item')">
  <div class="sheet" role="dialog" aria-modal="true" aria-labelledby="item-modal-name">
    <div class="sheet-head">
      <h2 id="item-modal-name">Item</h2>
      <button class="icon-btn" onclick="closeModal('modal-item')" aria-label="關閉" data-i18n-aria="btn_cancel">&#10005;</button>
    </div>
    <div class="small mono" id="item-modal-id" style="margin-bottom:12px"></div>
    <input class="field" id="item-modal-amt" type="number" min="0" max="999999999" style="margin-bottom:14px" onkeydown="if(event.key==='Enter'){event.preventDefault();confirmItemAmount();}">
    <div class="btn-row">
      <button class="btn btn-filled" onclick="confirmItemAmount()" data-i18n="editor_btn_set_item">套用數量</button>
      <button class="btn btn-tonal" onclick="document.getElementById('item-modal-amt').value=999">999</button>
      <button class="btn btn-tonal" onclick="document.getElementById('item-modal-amt').value=9999">9999</button>
    </div>
  </div>
</div>

<!-- MODAL: CLEAR CUSTOM TRANSLATION PACKS -->
<div class="backdrop" id="modal-trans-clear" onclick="if(event.target===this)closeModal('modal-trans-clear')">
  <div class="sheet" role="dialog" aria-modal="true" aria-labelledby="trans-clear-modal-title">
    <div class="sheet-head">
      <h2 id="trans-clear-modal-title" data-i18n="btn_trans_clear">清除自訂翻譯包</h2>
      <button class="icon-btn" onclick="closeModal('modal-trans-clear')" aria-label="關閉" data-i18n-aria="btn_cancel">&#10005;</button>
    </div>
    <div class="small" style="margin-bottom:14px" data-i18n="confirm_trans_clear">確定清除所選的自訂翻譯包？此操作無法復原。</div>
    <button class="preset-opt" onclick="clearTranslations('ai')">
      <div class="t" data-i18n="btn_trans_clear_ai">清除 AI 機翻包</div>
    </button>
    <button class="preset-opt" onclick="clearTranslations('community')">
      <div class="t" data-i18n="btn_trans_clear_community">清除社群人工包</div>
    </button>
    <button class="preset-opt" onclick="clearTranslations('all')" style="background:var(--error-container);color:var(--on-error-container)">
      <div class="t" data-i18n="btn_trans_clear_all">清除全部自訂翻譯包</div>
    </button>
  </div>
</div>

<div class="snackbar" id="snackbar"></div>

<script>
let ST = null, I18N = {}, INSP = null, CAT = null, TR = null;
let ACTIVE_VIEW = 'home';
let ED_SLOT_ID = '', ED_PART = 1, ED_ITEM_GROUP = 'all';
let IMPORT_TARGET_SLOT = '', PRESET_MODE_ACTION = 'create', PRESET_TARGET_SLOT = '';
let EDIT_CHAR_ID = '', EDIT_ITEM_ID = '';
let dlTimer = null, SERVER_OFFLINE = false, INITIAL_VIEW_HANDLED = false;
let LAST_CAP_SLOT = '';

function t(k, fb){ return I18N[k] || fb || k; }
function esc(s){ return String(s==null?'':s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }
function snack(msg){
  const el = document.getElementById('snackbar');
  el.textContent = msg; el.classList.add('show');
  clearTimeout(el._t); el._t = setTimeout(() => el.classList.remove('show'), 2800);
}
function openModal(id){ document.getElementById(id).classList.add('open'); }
function closeModal(id){ document.getElementById(id).classList.remove('open'); }
function stopDlTimer(){ if (dlTimer){ clearInterval(dlTimer); dlTimer = null; } }
function setServerOffline(off){
  SERVER_OFFLINE = !!off;
  const el = document.getElementById('offline-banner');
  if (el) el.style.display = SERVER_OFFLINE ? 'block' : 'none';
  if (SERVER_OFFLINE) stopDlTimer();
}

document.addEventListener('keydown', ev => {
  if (ev.key !== 'Escape') return;
  const opens = Array.from(document.querySelectorAll('.backdrop.open'));
  if (opens.length){
    ev.preventDefault();
    opens[opens.length - 1].classList.remove('open');
  }
});

function localizeError(code, fallback){
  const m = {
    TUTORIAL_ACTIVE: 'err_tutorial_active',
    PREREQUISITE_LOCKED: 'err_prereq_locked',
    GAME_ALREADY_RUNNING: 'msg_game_already_running',
    COMMUNITY_URL_NOT_CONFIGURED: 'msg_trans_sync_unconfigured',
    LAYER_MISMATCH: 'err_trans_layer_mismatch',
    LAYER_MISMATCH_AI_REJECTED: 'err_trans_layer_ai_rejected',
    LANG_MISMATCH: 'err_trans_lang_mismatch',
    INVALID_PACK: 'err_trans_invalid_pack',
    INVALID_GZIP: 'err_trans_invalid_gzip',
    SHA256_MISMATCH: 'err_trans_sha256_mismatch'
  };
  if (code && m[code]) return t(m[code], fallback || code);
  return fallback || code || t('err_network');
}

function applyI18n(){
  document.querySelectorAll('[data-i18n]').forEach(el => {
    const k = el.getAttribute('data-i18n');
    if (I18N[k]) el.textContent = I18N[k];
  });
  document.querySelectorAll('[data-i18n-aria]').forEach(el => {
    const k = el.getAttribute('data-i18n-aria');
    if (I18N[k]){
      el.setAttribute('aria-label', I18N[k]);
      if (el.hasAttribute('title')) el.setAttribute('title', I18N[k]);
    }
  });
  document.getElementById('ed-item-q').placeholder = t('editor_item_search');
  document.getElementById('ed-char-q').placeholder = t('editor_char_search');
  document.getElementById('preset-slot-name').placeholder = t('slot_name_hint');
  document.getElementById('opt-social-url').placeholder = t('hint_private_server_empty');
  const cu = document.getElementById('trans-comm-url');
  if (cu) cu.placeholder = t('hint_trans_community_url');
}

function switchView(name){
  ACTIVE_VIEW = name;
  document.querySelectorAll('.view').forEach(v => v.classList.remove('active'));
  document.getElementById('view-' + name).classList.add('active');
  const isEd = (name === 'editor');
  document.getElementById('main-topbar').style.display = isEd ? 'none' : 'flex';
  document.getElementById('editor-topbar').style.display = isEd ? 'flex' : 'none';
  document.getElementById('bottom-nav').style.display = isEd ? 'none' : 'flex';
  document.querySelectorAll('.nav-item').forEach(n => n.classList.toggle('active', n.dataset.view === name));
}

function showEditorSub(name, btn){
  const target = document.getElementById('ed-sub-' + name);
  if (!target) return;
  document.querySelectorAll('.subpanel').forEach(p => p.classList.remove('active'));
  target.classList.add('active');
  document.querySelectorAll('#ed-tabs .seg-btn').forEach(b => b.classList.toggle('active', btn ? b === btn : b.dataset.sub === name));
}

async function apiGet(url){
  const r = await fetch(url);
  const data = await r.json().catch(() => null);
  if (!r.ok){
    const err = new Error((data && data.error) || ('HTTP ' + r.status));
    err.status = r.status;
    err.code = data && data.error;
    throw err;
  }
  return data;
}
async function apiPost(url, obj){
  try {
    const r = await fetch(url, {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(obj||{})});
    const data = await r.json().catch(() => ({}));
    return {ok: r.ok, status: r.status, data};
  } catch (e) {
    setServerOffline(true);
    return {ok: false, status: 0, data: {error: 'NETWORK_ERROR'}, networkError: true};
  }
}

async function fetchTranslationsSafe(){
  try {
    const r = await fetch('/console/api/translations/status');
    if (!r.ok) return null;
    return await r.json();
  } catch (_e) {
    return null;
  }
}

async function loadAll(){
  try {
    const st = await apiGet('/console/api/status');
    if (!st) throw new Error('empty status');
    ST = st;
    setServerOffline(false);
    const cl = (ST.config && ST.config.console_lang) || 'auto';
    try {
      const loc = await apiGet('/console/api/locales?lang=' + encodeURIComponent(cl));
      if (loc) I18N = loc;
    } catch (_le) {}
    TR = (ST && ST.translations) || null;
    const curLang = (ST && ST.config && ST.config.language) || 'ja';
    if (!TR || (TR.language && TR.language !== curLang)) {
      TR = (await fetchTranslationsSafe()) || TR;
    }
    applyI18n();
    renderStatus();
    return true;
  } catch (_e) {
    setServerOffline(true);
    snack(t('err_network'));
    return false;
  }
}

function renderStatus(){
  if (!ST) return;
  const c = ST.config || {};
  document.getElementById('opt-skip-op').checked = !!c.skip_opening_movie;
  document.getElementById('opt-auto-dl').checked = (c.auto_download !== false);
  document.getElementById('opt-console-lang').value = c.console_lang || 'auto';
  document.getElementById('opt-social-url').value = c.social_server_url || '';

  // Runtime banners (WebView2 & game restart)
  const wvBanner = document.getElementById('webview2-banner');
  if (wvBanner) wvBanner.style.display = (ST.webview2_ready === false) ? 'block' : 'none';
  const rsBanner = document.getElementById('restart-banner');
  if (rsBanner) rsBanner.style.display = (ST.needs_game_restart === true) ? 'block' : 'none';

  // Launch button reflects running state
  const launchBtn = document.getElementById('btn-hero-launch');
  if (launchBtn) {
    launchBtn.textContent = ST.game_running ? t('btn_game_running') : t('btn_launch');
  }

  // Active slot hero
  const slots = ST.slots || [];
  const active = slots.find(s => s.active) || slots[0] || {};
  document.getElementById('hero-slot-name').textContent = active.name || 'Slot 1';
  document.getElementById('hero-player-sub').textContent = (active.player_name || '') + ' · ' + modeLabel(active.mode);
  const eco = active.economy_mode || ST.economy_mode || 'sandbox';
  document.getElementById('hero-eco-lbl').textContent = eco === 'normal' ? t('eco_normal') : t('eco_sandbox');
  document.getElementById('hero-eco-tag').title = t('btn_switch_economy');
  const mr = ST.master_rank || 0;
  document.getElementById('hero-rank').textContent = 'Lv.' + (ST.rank || 1) + (mr > 0 ? (' +' + mr) : '');
  const mp = ST.main_part || 0, mc = ST.main_chapter || 0;
  document.getElementById('hero-main').textContent = mp > 0 ? ('P' + mp + '-' + mc) : '0';
  document.getElementById('hero-chars').textContent = ((ST.main_chars||0) + (ST.supp_chars||0)) + ' / 439';

  document.querySelectorAll('#lang-seg .seg-btn').forEach(b => b.classList.toggle('active', b.dataset.lang === c.language));

  // Quick slot chips (safe data attributes + delegated listener)
  const qEl = document.getElementById('quick-slot-chips');
  qEl.innerHTML = slots.map(s =>
    '<button class="chip ' + (s.active ? 'active' : '') + '" data-action="select" data-slot-id="' + esc(s.id) + '">' +
    esc(s.name) + ' · R' + (s.rank||1) + '</button>'
  ).join('') + '<button class="chip" data-action="new-slot">+ ' + esc(t('btn_new_slot')) + '</button>';

  // Saves list
  renderSlots(slots);

  // Assets & Diagnostics
  document.getElementById('missing-banner').style.display = ST.assets_base ? 'none' : 'block';
  document.getElementById('st-base').textContent = ST.assets_base ? t('status_ready') : t('status_missing');
  document.getElementById('st-base').className = 'tag ' + (ST.assets_base ? 'tag-ok' : 'tag-lock');
  document.getElementById('st-ov').textContent = ((ST.overlay_tw ? 'TW ' : '') + (ST.overlay_en ? 'EN' : '')).trim() || t('status_missing');
  document.getElementById('st-assets-root').textContent = ST.assets_root || '-';
  document.getElementById('diag-port').textContent = ST.port || '-';
  document.getElementById('diag-save').textContent = ST.save_dir || '-';
  document.getElementById('diag-logs').innerHTML = (ST.logs || []).slice(-30).reverse().map(l =>
    '<div>[' + esc(l.time) + '] ' + esc(l.method) + ' ' + esc(l.path) + ' -> ' + esc(l.status) + '</div>'
  ).join('');
  renderTranslations();
  renderPacks(ST.packs);
}

function packTotalEntries(p){
  if (!p) return 0;
  return (p.scenario_lines || 0) + (p.master_cells || 0) + (p.gacha_fields || 0);
}

function formatPackSub(p){
  if (!p || !p.installed) return '';
  const n = packTotalEntries(p).toLocaleString('en-US');
  const entries = t('trans_pack_entries', '{n} 條').replace('{n}', n);
  const parts = [];
  if (p.version) parts.push(p.version);
  parts.push(entries);
  if (p.source && p.source !== 'none') parts.push(t('trans_source_label', '來源：{src}').replace('{src}', p.source));
  return parts.join(' · ');
}

function formatCoverageText(cov){
  if (!cov) return '';
  const off = Number(cov.official_pct || 0).toFixed(1);
  const hum = Number(cov.human_entries || 0).toLocaleString('en-US');
  const ai = Number(cov.ai_entries || 0).toLocaleString('en-US');
  let txt = t('trans_coverage_line', '官方 {official}% · 人工 {human} · AI {ai}')
    .replace('{official}', off).replace('{human}', hum).replace('{ai}', ai);
  if (cov.effective_pct !== undefined && cov.effective_pct !== null){
    const eff = Number(cov.effective_pct || 0).toFixed(1);
    txt += ' · ' + t('trans_coverage_effective', '有效覆蓋 {pct}%').replace('{pct}', eff);
  }
  return txt;
}

function renderTranslations(){
  const lang = (ST && ST.config && ST.config.language) || 'ja';
  const showMode = (lang === 'zh-TW' || lang === 'en');
  const wrap = document.getElementById('trans-mode-wrap');
  if (wrap) wrap.style.display = showMode ? 'block' : 'none';
  const activeMode = (TR && (TR.mode || TR.configured_mode)) || (ST && ST.translation_mode) || 'official';
  document.querySelectorAll('#trans-mode-seg .seg-btn').forEach(b => {
    b.classList.toggle('active', b.dataset.tmode === activeMode);
  });
  const covText = (showMode && TR && TR.coverage) ? formatCoverageText(TR.coverage) : '';
  const covEl = document.getElementById('trans-cov-line');
  if (covEl) {
    covEl.textContent = covText;
    covEl.style.display = covText ? 'block' : 'none';
  }
  const cardCovEl = document.getElementById('trans-card-cov');
  if (cardCovEl) {
    cardCovEl.textContent = covText;
    cardCovEl.style.display = covText ? 'block' : 'none';
  }
  const langTag = document.getElementById('trans-lang-tag');
  if (langTag) {
    if (showMode) { langTag.textContent = lang; langTag.style.display = 'inline-flex'; }
    else { langTag.style.display = 'none'; }
  }
  const aiP = TR && TR.ai_pack;
  const commP = TR && TR.community_pack;
  const aiInst = !!(aiP && aiP.installed);
  const commInst = !!(commP && commP.installed);
  const aiTag = document.getElementById('trans-ai-tag');
  aiTag.textContent = aiInst ? t('trans_pack_installed', '已安裝') : t('trans_pack_uninstalled', '未安裝');
  aiTag.className = 'tag ' + (aiInst ? 'tag-ok' : '');
  const aiSub = document.getElementById('trans-ai-sub');
  aiSub.textContent = formatPackSub(aiP);
  aiSub.style.display = aiInst ? 'block' : 'none';

  const commTag = document.getElementById('trans-comm-tag');
  commTag.textContent = commInst ? t('trans_pack_installed', '已安裝') : t('trans_pack_uninstalled', '未安裝');
  commTag.className = 'tag ' + (commInst ? 'tag-ok' : '');
  const commSub = document.getElementById('trans-comm-sub');
  commSub.textContent = formatPackSub(commP);
  commSub.style.display = commInst ? 'block' : 'none';

  const urlIn = document.getElementById('trans-comm-url');
  if (urlIn && document.activeElement !== urlIn) {
    const cfgUrl = (ST && ST.config && ST.config.community_trans_url);
    urlIn.value = (TR && typeof TR.community_url === 'string' && TR.community_url) ? TR.community_url : (cfgUrl || '');
  }
}

function unwrapTransResponse(data){
  return (data && data.translations) ? data.translations : data;
}

async function setTransMode(mode){
  const curMode = (TR && (TR.mode || TR.configured_mode)) || (ST && ST.translation_mode) || '';
  if (mode === curMode) return;
  const {status, data, networkError} = await apiPost('/console/api/translations/mode', {mode});
  if (status === 200) {
    const tr = unwrapTransResponse(data);
    TR = tr;
    if (ST) { ST.translations = tr; ST.translation_mode = (tr && tr.mode) || mode; }
    renderTranslations();
    snack(t('msg_trans_mode_updated'));
  } else {
    snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  }
}

async function saveCommunityTransUrl(){
  const btn = document.getElementById('btn-trans-save-url');
  const url = (document.getElementById('trans-comm-url').value || '').trim();
  if (btn) btn.disabled = true;
  try {
    const {status, data, networkError} = await apiPost('/console/api/translations/config', {community_trans_url: url});
    if (status === 200) {
      const tr = unwrapTransResponse(data);
      if (tr) { TR = tr; if (ST) ST.translations = tr; }
      if (data && data.config && ST) ST.config = data.config;
      else if (ST && ST.config) ST.config.community_trans_url = url;
      renderTranslations();
      snack(t('msg_trans_url_saved'));
    } else {
      snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
    }
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function syncCommunityTrans(){
  const btn = document.getElementById('btn-trans-sync');
  if (btn) btn.disabled = true;
  try {
    const {status, data, networkError} = await apiPost('/console/api/translations/sync', {});
    if (status === 200) {
      const tr = unwrapTransResponse(data);
      TR = tr;
      if (ST) { ST.translations = tr; ST.translation_mode = (tr && tr.mode) || ST.translation_mode; }
      renderTranslations();
      snack(t('msg_trans_sync_ok'));
    } else if (networkError) {
      snack(t('err_network'));
    } else if (data && data.error === 'COMMUNITY_URL_NOT_CONFIGURED') {
      snack(t('msg_trans_sync_unconfigured'));
      const det = document.getElementById('trans-url-details');
      if (det) det.open = true;
    } else {
      snack(t('msg_trans_sync_err') + ': ' + localizeError(data && data.error, 'Error ' + status));
    }
  } finally {
    if (btn) btn.disabled = false;
  }
}

function triggerImportTrans(layer){
  if (layer === 'ai') document.getElementById('importTransAiFile').click();
  else document.getElementById('importTransFile').click();
}
async function uploadTransPackFile(ev, endpoint, btnId, okKey){
  const f = ev.target.files[0]; ev.target.value = '';
  if (!f) return;
  const btn = document.getElementById(btnId);
  if (btn) btn.disabled = true;
  try {
    const buf = await f.arrayBuffer();
    const r = await fetch(endpoint, {
      method:'POST',
      headers:{'Content-Type':'application/octet-stream'},
      body:buf
    });
    const data = await r.json().catch(() => ({}));
    if (r.ok) {
      const tr = unwrapTransResponse(data);
      TR = tr;
      if (ST) { ST.translations = tr; ST.translation_mode = (tr && tr.mode) || ST.translation_mode; }
      renderTranslations();
      snack(t(okKey));
    } else {
      snack(t('msg_trans_import_err') + ': ' + localizeError(data && data.error, 'Error ' + r.status));
    }
  } catch (_e) {
    setServerOffline(true);
    snack(t('err_network'));
  } finally {
    if (btn) btn.disabled = false;
  }
}
function doImportTransFile(ev){ return uploadTransPackFile(ev, '/console/api/translations/import?layer=community', 'btn-trans-import', 'msg_trans_import_ok'); }
function doImportTransAiFile(ev){ return uploadTransPackFile(ev, '/console/api/translations/import_ai', 'btn-trans-import-ai', 'msg_trans_import_ai_ok'); }

function openTransClearModal(){ openModal('modal-trans-clear'); }
async function clearTranslations(layer){
  closeModal('modal-trans-clear');
  if (!confirm(t('confirm_trans_clear'))) return;
  const {status, data, networkError} = await apiPost('/console/api/translations/clear', {layer});
  if (status === 200) {
    const tr = unwrapTransResponse(data);
    TR = tr;
    if (ST) { ST.translations = tr; ST.translation_mode = (tr && tr.mode) || ST.translation_mode; }
    renderTranslations();
    snack(t('msg_trans_clear_ok'));
  } else {
    snack(networkError ? t('err_network') : (t('msg_trans_clear_err') + ': ' + localizeError(data && data.error, 'Error ' + status)));
  }
}

function modeLabel(m){
  if (m === 'fresh') return t('mode_fresh');
  if (m === 'part1_clear') return t('mode_part1_clear');
  return t('mode_full_max');
}

function renderSlots(slots){
  const el = document.getElementById('slots-list');
  el.innerHTML = slots.map(s => {
    const eco = s.economy_mode || (s.mode === 'full_max' ? 'sandbox' : 'normal');
    const mp = s.main_part || 0, mc = s.main_chapter || 0;
    const prog = 'Rank ' + (s.rank||1) + (s.master_rank > 0 ? ('+' + s.master_rank) : '') +
      ' · ' + t('label_main_story') + ' ' + (mp > 0 ? ('P' + mp + '-' + mc) : '0') +
      ' · ' + ((s.main_chars||0) + (s.supp_chars||0)) + '/439';
    const nextEco = eco === 'normal' ? 'sandbox' : 'normal';
    const nextEcoLbl = nextEco === 'normal' ? t('eco_normal') : t('eco_sandbox');
    const switchEcoTxt = t('btn_switch_economy_to', '切換經濟模式 → {mode}').replace('{mode}', nextEcoLbl);
    const sid = esc(s.id);
    const sname = esc(s.name);
    return '<div class="card ' + (s.active ? 'card-active' : '') + '">' +
      '<div class="hero-head" style="margin-bottom:6px">' +
        '<div><div class="list-title">' + sname + '</div><div class="muted">' + esc(prog) + '</div></div>' +
        '<div class="btn-row">' +
          '<span class="tag ' + (s.active ? 'tag-primary' : '') + '">' + esc(eco === 'normal' ? t('eco_normal') : t('eco_sandbox')) + '</span>' +
          (s.active ? '<span class="tag tag-primary">' + esc(t('slot_active')) + '</span>' : '') +
        '</div>' +
      '</div>' +
      '<div class="btn-row" style="margin-top:12px">' +
        (!s.active ? '<button class="btn btn-filled btn-sm" data-action="select" data-slot-id="' + sid + '">' + esc(t('btn_use_slot')) + '</button>' : '') +
        '<button class="btn btn-tonal btn-sm" data-action="edit" data-slot-id="' + sid + '">' + esc(t('btn_edit_progress')) + '</button>' +
        '<button class="btn btn-outlined btn-sm" data-action="economy" data-slot-id="' + sid + '" data-next-eco="' + nextEco + '">' + esc(switchEcoTxt) + '</button>' +
        '<button class="btn btn-text btn-sm" data-action="duplicate" data-slot-id="' + sid + '">' + esc(t('btn_duplicate')) + '</button>' +
        '<button class="btn btn-text btn-sm" data-action="rename" data-slot-id="' + sid + '" data-slot-name="' + sname + '">' + esc(t('btn_rename')) + '</button>' +
        '<button class="btn btn-text btn-sm" data-action="export" data-slot-id="' + sid + '">' + esc(t('btn_export_save')) + '</button>' +
        '<button class="btn btn-text btn-sm" data-action="import" data-slot-id="' + sid + '">' + esc(t('btn_import_save')) + '</button>' +
        '<button class="btn btn-text btn-sm" data-action="reset" data-slot-id="' + sid + '">' + esc(t('btn_reset_save')) + '</button>' +
        (slots.length > 1 ? '<button class="btn btn-danger btn-sm" data-action="delete" data-slot-id="' + sid + '">' + esc(t('btn_delete')) + '</button>' : '') +
      '</div></div>';
  }).join('');
}

// Delegated listeners for slot lists (prevents single-quote breaks & XSS)
document.getElementById('quick-slot-chips').addEventListener('click', ev => {
  const btn = ev.target.closest('button[data-action]');
  if (!btn) return;
  if (btn.dataset.action === 'select') selectSlot(btn.dataset.slotId);
  else if (btn.dataset.action === 'new-slot') openNewSlotModal();
});
document.getElementById('slots-list').addEventListener('click', ev => {
  const btn = ev.target.closest('button[data-action]');
  if (!btn) return;
  const sid = btn.dataset.slotId;
  switch (btn.dataset.action) {
    case 'select': selectSlot(sid); break;
    case 'edit': openEditor(sid); break;
    case 'economy': toggleSlotEconomy(sid, btn.dataset.nextEco); break;
    case 'duplicate': duplicateSlot(sid); break;
    case 'rename': renameSlot(sid, btn.dataset.slotName || ''); break;
    case 'export': exportSlot(sid); break;
    case 'import': triggerImportSlot(sid); break;
    case 'reset': openResetSlotModal(sid); break;
    case 'delete': deleteSlot(sid); break;
  }
});

function renderPacks(pk){
  const el = document.getElementById('packs-list');
  const dlBanner = document.getElementById('dl-banner');
  if (!pk || !pk.packs || !pk.packs.length){
    el.innerHTML = '<div class="small">' + esc(t('status_ready')) + '</div>';
    dlBanner.style.display = 'none';
    stopDlTimer();
    return;
  }
  const active = pk.state === 'downloading' || pk.state === 'extracting';
  dlBanner.style.display = active ? 'block' : 'none';
  if (active){
    const dlBytes = Number(pk.downloaded_bytes || 0);
    const totalBytes = Number(pk.total_bytes || 0);
    const pct = totalBytes > 0 ? Math.min(100, Math.round(dlBytes * 100 / totalBytes)) : 0;
    document.getElementById('dl-title').textContent = pk.state === 'extracting' ? t('dl_extracting') : t('dl_downloading');
    document.getElementById('dl-bar').style.width = pct + '%';
    document.getElementById('dl-pack').textContent = pk.active_pack || '-';
    document.getElementById('dl-pct').textContent = pct + '%';
    if (!dlTimer) dlTimer = setInterval(pollPacks, 1000);
  } else {
    stopDlTimer();
  }
  el.innerHTML = pk.packs.map(p =>
    '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(p.id) +
    '</div><div class="list-sub">' + ((p.size||0)/1048576).toFixed(1) + ' MB</div></div>' +
    '<span class="tag ' + (p.installed ? 'tag-ok' : '') + '">' + esc(p.installed ? t('status_ready') : t('status_missing')) + '</span></div>'
  ).join('');
}

async function pollPacks(){
  try {
    const pk = await apiGet('/console/api/packs/status');
    setServerOffline(false);
    renderPacks(pk);
    if (pk.state !== 'downloading' && pk.state !== 'extracting') await loadAll();
  } catch (_e) {
    stopDlTimer();
    setServerOffline(true);
    document.getElementById('dl-banner').style.display = 'none';
    snack(t('err_network'));
  }
}
async function startDownload(scope){
  const {ok, data, networkError} = await apiPost('/console/api/packs/download', {scope});
  if (!ok){
    snack(networkError ? t('err_network') : localizeError(data && data.error));
    return;
  }
  await pollPacks();
}
async function cancelDownload(){
  const {ok, networkError} = await apiPost('/console/api/packs/cancel', {});
  if (!ok && networkError){ snack(t('err_network')); return; }
  await pollPacks();
}

async function saveConfig(patch){
  const cur = Object.assign({}, ST ? ST.config : {}, patch);
  const {status, data, networkError} = await apiPost('/console/api/config', cur);
  if (status === 200){
    snack(t('msg_saved'));
    await loadAll();
  } else {
    snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  }
}
async function setGameLang(lang){
  await saveConfig({language: lang});
}
async function switchConsoleLang(lang){ await saveConfig({console_lang: lang}); }
function openSettings(){ openModal('modal-settings'); }

function onHeroLaunchClick(){
  launchGame(!!(ST && ST.game_running));
}
async function launchGame(restart){
  const body = restart ? {restart: true} : {};
  const {status, data, networkError} = await apiPost('/console/api/launch', body);
  if (status === 200){
    const baseMsg = restart ? t('msg_game_restarted') : t('btn_launch');
    snack(baseMsg + (data.pid ? (' (PID ' + data.pid + ')') : ''));
    await loadAll();
  } else if (status === 409 && data && data.error === 'GAME_ALREADY_RUNNING'){
    snack(t('msg_game_already_running'));
    await loadAll();
  } else {
    snack(networkError ? t('err_network') : (t('msg_launch_failed') + (data && data.error ? (': ' + localizeError(data.error)) : '')));
  }
}

async function openDesktopDir(target){
  const {status, data, networkError} = await apiPost('/console/api/open_dir', {target});
  if (status === 200) snack(t('msg_open_dir_ok'));
  else snack(networkError ? t('err_network') : (t('msg_open_dir_err') + (data && data.error ? (': ' + data.error) : '')));
}

async function shutdownServer(){
  if (!confirm(t('confirm_shutdown_server'))) return;
  const {status, data, networkError} = await apiPost('/console/api/shutdown', {});
  if (status === 200){
    closeModal('modal-settings');
    setServerOffline(true);
    snack(t('msg_server_shutdown'));
  } else {
    snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  }
}

/* Slot Operations */
function openNewSlotModal(){
  PRESET_MODE_ACTION = 'create'; PRESET_TARGET_SLOT = '';
  document.getElementById('preset-modal-title').textContent = t('btn_new_slot');
  document.getElementById('preset-name-wrap').style.display = 'block';
  document.getElementById('preset-slot-name').value = '';
  openModal('modal-preset');
}
function openResetSlotModal(slotID){
  PRESET_MODE_ACTION = 'reset'; PRESET_TARGET_SLOT = slotID;
  document.getElementById('preset-modal-title').textContent = t('btn_reset_save');
  document.getElementById('preset-name-wrap').style.display = 'none';
  openModal('modal-preset');
}
async function confirmPreset(mode){
  closeModal('modal-preset');
  if (PRESET_MODE_ACTION === 'create'){
    const name = document.getElementById('preset-slot-name').value.trim();
    const {status, data, networkError} = await apiPost('/console/api/slots/create', {mode, name, switch:true});
    if (status === 200){ snack(t('msg_slot_created')); await loadAll(); }
    else snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  } else {
    if (!confirm(t('confirm_reset'))) return;
    const {status, data, networkError} = await apiPost('/console/api/slots/reset', {slot_id:PRESET_TARGET_SLOT, mode});
    if (status === 200){ snack(t('msg_reset_done')); await loadAll(); }
    else snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  }
}
async function selectSlot(id){
  const {status, data, networkError} = await apiPost('/console/api/slots/select', {slot_id:id});
  if (status === 200){ snack(t('msg_slot_switched')); await loadAll(); }
  else snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
}
async function duplicateSlot(id){
  const {status, data, networkError} = await apiPost('/console/api/slots/duplicate', {slot_id:id});
  if (status === 200){ snack(t('msg_slot_duplicated')); await loadAll(); }
  else snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
}
async function toggleActiveEconomy(){
  if (!ST) return;
  const slots = ST.slots || [];
  const active = slots.find(s => s.active) || slots[0];
  if (!active || !active.id) return;
  const cur = active.economy_mode || ST.economy_mode || 'sandbox';
  await toggleSlotEconomy(active.id, cur === 'normal' ? 'sandbox' : 'normal');
}
async function setEditorEconomy(eco){
  if (!INSP || INSP.economy_mode === eco) return;
  await toggleSlotEconomy(ED_SLOT_ID || INSP.slot_id, eco);
}
async function toggleSlotEconomy(id, eco){
  const {status, data, networkError} = await apiPost('/console/api/slots/economy', {slot_id:id, economy_mode:eco});
  if (status === 200){
    snack(t('msg_economy_updated'));
    if (INSP && INSP.slot_id === id){
      INSP.economy_mode = eco;
      renderEditor();
    }
    await loadAll();
  } else {
    snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  }
}
async function renameSlot(id, cur){
  const nm = prompt(t('slot_name_hint'), cur);
  if (!nm || !nm.trim()) return;
  const {status, data, networkError} = await apiPost('/console/api/slots/rename', {slot_id:id, name:nm.trim()});
  if (status === 200){ snack(t('msg_saved')); await loadAll(); }
  else snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
}
function exportSlot(id){ window.location.href = '/console/api/slots/export?slot_id=' + encodeURIComponent(id); }
function triggerImportSlot(id){ IMPORT_TARGET_SLOT = id; document.getElementById('importFile').click(); }
async function doImportFile(ev){
  const f = ev.target.files[0]; ev.target.value = '';
  if (!f) return;
  try {
    const txt = await f.text();
    const r = await fetch('/console/api/slots/import?slot_id=' + encodeURIComponent(IMPORT_TARGET_SLOT), {
      method:'POST', headers:{'Content-Type':'application/json'}, body:txt
    });
    snack(r.ok ? t('msg_import_ok') : t('msg_import_err'));
    await loadAll();
  } catch (_e) {
    setServerOffline(true);
    snack(t('err_network'));
  }
}
async function deleteSlot(id){
  if (!confirm(t('confirm_delete_slot'))) return;
  const {status, data, networkError} = await apiPost('/console/api/slots/delete', {slot_id:id});
  if (status === 200){ snack(t('msg_slot_deleted')); await loadAll(); }
  else snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
}

/* ==================== SAVE PROGRESS EDITOR ==================== */
function locName(obj){
  if (!obj) return '';
  const cl = (ST && ST.resolved_console_lang) || 'zh-TW';
  if (cl === 'ja') return obj.ja || obj.tw || obj.en || obj.id || '';
  if (cl === 'en') return obj.en || obj.ja || obj.tw || obj.id || '';
  return obj.tw || obj.ja || obj.en || obj.id || '';
}

async function openEditor(slotID){
  ED_SLOT_ID = slotID || (ST && ST.active_slot_id) || '';
  try {
    if (!CAT){ CAT = await apiGet('/console/api/save/catalog'); }
    INSP = await apiGet('/console/api/save/inspector?slot_id=' + encodeURIComponent(ED_SLOT_ID));
    setServerOffline(false);
    LAST_CAP_SLOT = '';
    switchView('editor');
    renderEditor();
  } catch (e) {
    setServerOffline(true);
    snack(localizeError(e && e.code, t('err_network')));
  }
}
function closeEditor(){ switchView('home'); loadAll(); }

async function mutateSave(op, params, autoUnlock){
  const {status, data, networkError} = await apiPost('/console/api/save/mutate', {
    slot_id: ED_SLOT_ID, op, auto_unlock_prereqs: !!autoUnlock, params: params || {}
  });
  if (status === 200 && data.ok){
    INSP = data.inspector;
    renderEditor();
    snack(t('msg_saved'));
  } else if (networkError){
    snack(t('err_network'));
  } else if (status === 409 && data && (data.error === 'TUTORIAL_ACTIVE' || data.code === 'TUTORIAL_ACTIVE')){
    snack(t('err_tutorial_active'));
  } else if (status === 409 && data && (data.error === 'PREREQUISITE_LOCKED' || data.code === 'PREREQUISITE_LOCKED')){
    snack(data.message || t('err_prereq_locked'));
  } else {
    snack(localizeError((data && (data.code || data.error)) || '', (data && data.message) || ('Error ' + status)));
  }
}

async function undoLastEdit(){
  const {status, data, networkError} = await apiPost('/console/api/save/undo', {slot_id: ED_SLOT_ID});
  if (status === 200 && data.ok){
    INSP = data.inspector;
    renderEditor();
    snack(t('msg_undo_done'));
  } else {
    snack(networkError ? t('err_network') : localizeError(data && data.error, 'Error ' + status));
  }
}

function reqText(u){
  if (!u) return '';
  if (u.req_rank > 0) return 'Rank ' + u.req_rank;
  return 'P' + u.req_part + '-' + u.req_chapter;
}

function renderEditor(){
  if (!INSP) return;
  const edEco = INSP.economy_mode === 'normal' ? 'normal' : 'sandbox';
  document.getElementById('ed-slot-sub').textContent = (INSP.slot_name || '') + ' · Rank ' + INSP.player_rank + (INSP.master_rank > 0 ? ('+' + INSP.master_rank) : '') + ' · ' + (edEco === 'normal' ? t('eco_normal') : t('eco_sandbox'));
  document.getElementById('btn-undo').disabled = !INSP.can_undo;
  const tutDone = !!INSP.tutorial_done;
  document.getElementById('ed-tutorial-card').style.display = tutDone ? 'none' : 'block';
  document.getElementById('ed-body').style.display = tutDone ? 'block' : 'none';
  if (!tutDone) return;

  const U = INSP.unlocks || {};
  const C = INSP.counts || {};

  // 1. Progress tab
  document.getElementById('ed-rank-sl').value = INSP.player_rank;
  document.getElementById('ed-rank-val').textContent = 'Rank ' + INSP.player_rank;

  const mrUnlocked = !!(U.master_rank && U.master_rank.unlocked);
  const mrSl = document.getElementById('ed-mr-sl');
  mrSl.value = INSP.master_rank;
  mrSl.disabled = !mrUnlocked;
  document.getElementById('ed-mr-val').textContent = 'MR ' + INSP.master_rank;
  document.getElementById('ed-mr-lock').style.display = mrUnlocked ? 'none' : 'flex';
  document.getElementById('ed-mr-lock-txt').textContent = t('editor_locked_req').replace('{req}', reqText(U.master_rank));
  document.getElementById('ed-mr-actions').style.display = mrUnlocked ? 'flex' : 'none';

  ED_PART = INSP.main_part === 2 ? 2 : 1;
  selectMainPart(ED_PART, INSP.main_chapter);

  // Official unlock milestone quick chips (i18n labels)
  const milestones = [
    {p:1,c:3,k:'ms_1_3'}, {p:1,c:7,k:'ms_1_7'}, {p:1,c:12,k:'ms_1_12'},
    {p:1,c:33,k:'ms_1_33'}, {p:1,c:49,k:'ms_1_49'}, {p:1,c:54,k:'ms_1_54'},
    {p:1,c:67,k:'ms_1_67'}, {p:1,c:89,k:'ms_1_89'},
    {p:1,c:152,k:'ms_1_152'}, {p:2,c:120,k:'ms_2_120'}, {p:2,c:205,k:'ms_2_205'}
  ];
  document.getElementById('ed-milestone-chips').innerHTML = milestones.map(m => {
    const active = (INSP.main_part === m.p && INSP.main_chapter === m.c);
    return '<button class="chip ' + (active ? 'active' : '') + '" onclick="mutateSave(\'set_account_progress\',{main_part:' + m.p + ',main_chapter:' + m.c + '},true)">' + esc(t(m.k)) + '</button>';
  }).join('');

  // Content clears with lock gates
  const clears = [
    {key:'sub_quests', gate:'sub_quest', label:t('editor_sub_quests'), cur:C.sub_quests||0},
    {key:'sp_quests', gate:'sp_quest', label:t('editor_sp_quests'), cur:C.sp_quests||0},
    {key:'event_quests', gate:'', label:t('editor_event_quests'), cur:C.event_quests||0},
  ];
  let clearsHtml = clears.map(it => {
    const u = it.gate ? U[it.gate] : null;
    const locked = u && !u.unlocked;
    return '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(it.label) +
      ' <span class="tag">' + it.cur + '</span></div>' +
      (locked ? '<div class="list-sub">' + esc(t('editor_locked_req').replace('{req}', reqText(u))) + '</div>' : '') +
      '</div><div class="btn-row">' +
      (locked
        ? '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'set_content_clears\',{\'' + it.key + '\':\'all\'},true)">' + esc(t('editor_btn_auto_unlock')) + '</button>'
        : '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'set_content_clears\',{\'' + it.key + '\':\'all\'})">' + esc(t('editor_clear_all')) + '</button>' +
          '<button class="btn btn-text btn-sm" onclick="mutateSave(\'set_content_clears\',{\'' + it.key + '\':\'none\'})">' + esc(t('editor_clear_none')) + '</button>') +
      '</div></div>';
  }).join('');
  const towerU = U.tower;
  const towerLocked = towerU && !towerU.unlocked;
  const towerCur = INSP.tower_highest_floor || 0;
  clearsHtml += '<div class="list-item list-item-wrap" style="flex-direction:column;align-items:stretch;gap:8px">' +
    '<div class="slider-head" style="margin:0"><span class="list-title">' + esc(t('editor_tower_floor')) +
    '</span><strong id="ed-tower-val">' + towerCur + 'F</strong></div>' +
    (towerLocked
      ? '<div class="lock-banner" style="margin-top:0"><span class="small">' + esc(t('editor_locked_req').replace('{req}', reqText(towerU))) + '</span>' +
        '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'set_content_clears\',{tower_floor:100},true)">' + esc(t('editor_btn_auto_unlock')) + ' (100F)</button></div>'
      : '<input type="range" id="ed-tower-sl" min="0" max="100" value="' + towerCur + '" oninput="document.getElementById(\'ed-tower-val\').textContent=this.value+\'F\'">' +
        '<div class="btn-row">' +
          '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'set_content_clears\',{tower_floor:parseInt(document.getElementById(\'ed-tower-sl\').value,10)||0})">' + esc(t('btn_apply')) + '</button>' +
          '<button class="chip" onclick="mutateSave(\'set_content_clears\',{tower_floor:0})">0F</button>' +
          '<button class="chip" onclick="mutateSave(\'set_content_clears\',{tower_floor:50})">50F</button>' +
          '<button class="chip" onclick="mutateSave(\'set_content_clears\',{tower_floor:100})">100F</button>' +
        '</div>') +
    '</div>';
  document.getElementById('ed-content-clears-list').innerHTML = clearsHtml;

  // 2. Resources tab
  document.getElementById('ed-eco-normal').classList.toggle('active', edEco === 'normal');
  document.getElementById('ed-eco-sandbox').classList.toggle('active', edEco === 'sandbox');
  document.getElementById('ed-eco-desc').textContent = edEco === 'normal' ? t('eco_normal_desc') : t('eco_sandbox_desc');
  const cur = INSP.currencies || {};
  document.getElementById('ed-cur-stone').textContent = (cur.free_stone||0).toLocaleString();
  document.getElementById('ed-in-stone').value = cur.free_stone || 0;
  document.getElementById('ed-cur-gold').textContent = (cur.gold||0).toLocaleString();
  document.getElementById('ed-in-gold').value = cur.gold || 0;
  const packs = ['tickets','enhance','board_book','enchant','favor_engage','dice','fragments'];
  document.getElementById('ed-pack-chips').innerHTML = packs.map(pk =>
    '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'grant_resources\',{supply_packs:[\'' + pk + '\']})">' + esc(t('pack_' + pk)) + '</button>'
  ).join('');
  const groups = ['all','currency','ticket','enhance','board_book','enchant','favor_engage','fragment','other'];
  document.getElementById('ed-item-groups').innerHTML = groups.map(g =>
    '<button class="chip ' + (ED_ITEM_GROUP === g ? 'active' : '') + '" onclick="ED_ITEM_GROUP=\'' + g + '\';renderEditor()">' + esc(t('editor_item_group_' + g)) + '</button>'
  ).join('');
  renderItemSearch();

  // 3. Characters tab
  const cap = INSP.char_level_cap || 100;
  document.getElementById('ed-cap-hint').textContent = t('editor_char_max_cap_hint').replace('{cap}', cap);
  const lvIn = document.getElementById('ed-batch-lv');
  lvIn.max = cap;
  const capKey = (INSP.slot_id || '') + ':' + cap;
  if (LAST_CAP_SLOT !== capKey){ lvIn.value = cap; LAST_CAP_SLOT = capKey; }
  else if (parseInt(lvIn.value, 10) > cap){ lvIn.value = cap; }
  const boardLocked = !(U.support_board && U.support_board.unlocked);
  document.getElementById('ed-board-lock-sub').textContent = boardLocked ? t('editor_locked_req').replace('{req}', reqText(U.support_board)) : '';
  document.getElementById('ed-board-btns').innerHTML = boardLocked
    ? '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'batch_characters\',{training_board:4},true)">' + esc(t('editor_btn_auto_unlock')) + ' (4)</button>'
    : [0,1,2,3,4].map(n => '<button class="chip" onclick="mutateSave(\'batch_characters\',{training_board:' + n + '})">' + n + '</button>').join('');
  const clsLocked = !(U.class_up && U.class_up.unlocked);
  document.getElementById('ed-class-lock-sub').textContent = clsLocked ? t('editor_locked_req').replace('{req}', reqText(U.class_up)) : '';
  document.getElementById('ed-class-btns').innerHTML = clsLocked
    ? '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'batch_characters\',{class_level:4},true)">' + esc(t('editor_btn_auto_unlock')) + ' (4)</button>'
    : [0,1,2,3,4].map(n => '<button class="chip" onclick="mutateSave(\'batch_characters\',{class_level:' + n + '})">Lv.' + n + '</button>').join('');
  renderCharSearch();

  // 4. Systems tab
  renderSystemsTab(U, C);
}

function setRankVal(v){
  document.getElementById('ed-rank-sl').value = v;
  document.getElementById('ed-rank-val').textContent = 'Rank ' + v;
}
function applyRankOnly(){
  mutateSave('set_account_progress', {player_rank: parseInt(document.getElementById('ed-rank-sl').value, 10) || 1});
}
function selectMainPart(p, chap){
  ED_PART = p;
  document.getElementById('ed-p1-btn').classList.toggle('active', p === 1);
  document.getElementById('ed-p2-btn').classList.toggle('active', p === 2);
  const sl = document.getElementById('ed-chap-sl');
  sl.min = p === 2 ? 1 : 0;
  sl.max = p === 2 ? 205 : 152;
  if (typeof chap === 'number') sl.value = Math.max(parseInt(sl.min,10), Math.min(parseInt(sl.max,10), chap));
  updateChapPreview();
}
function updateChapPreview(){
  const c = parseInt(document.getElementById('ed-chap-sl').value, 10) || 0;
  document.getElementById('ed-main-val').textContent = (ED_PART === 1 && c === 0) ? '0' : ('P' + ED_PART + '-' + c);
  let nm = '';
  if (CAT && CAT.main_chapters){
    const hit = CAT.main_chapters.find(x => x.part === ED_PART && x.chapter === c);
    if (hit) nm = locName(hit);
  }
  document.getElementById('ed-chap-name').textContent = nm || '-';
}
function applyMainStory(){
  const c = parseInt(document.getElementById('ed-chap-sl').value, 10) || 0;
  mutateSave('set_account_progress', {main_part: (ED_PART === 1 && c === 0) ? 0 : ED_PART, main_chapter: c}, true);
}
function applyCurrency(key, inputId){
  const v = parseInt(document.getElementById(inputId).value, 10) || 0;
  const p = {}; p[key] = v;
  mutateSave('grant_resources', p);
}

function renderItemSearch(){
  const el = document.getElementById('ed-item-results');
  if (!CAT || !CAT.items){ el.innerHTML = ''; return; }
  const q = (document.getElementById('ed-item-q').value || '').trim().toLowerCase();
  const amts = (INSP && INSP.item_amounts) || {};
  const list = CAT.items.filter(it => {
    if (ED_ITEM_GROUP !== 'all' && it.group !== ED_ITEM_GROUP) return false;
    if (!q) return true;
    return it.id.toLowerCase().includes(q) || (it.tw||'').toLowerCase().includes(q) || (it.ja||'').toLowerCase().includes(q) || (it.en||'').toLowerCase().includes(q);
  }).slice(0, 60);
  el.innerHTML = list.map(it => {
    const owned = amts[it.id] || 0;
    return '<div class="scroll-row"><div class="list-main"><div class="list-title">' + esc(locName(it)) +
      '</div><div class="list-sub mono">' + esc(it.id) + ' · x' + owned.toLocaleString() + '</div></div>' +
      '<button class="btn btn-tonal btn-sm" data-item-id="' + esc(it.id) + '">' + esc(t('editor_item_amount')) + '</button></div>';
  }).join('') || '<div class="small" style="padding:14px">' + esc(t('editor_no_items')) + '</div>';
}
document.getElementById('ed-item-results').addEventListener('click', ev => {
  const btn = ev.target.closest('button[data-item-id]');
  if (btn) openItemModal(btn.dataset.itemId);
});

function openItemModal(iid){
  EDIT_ITEM_ID = iid;
  const it = CAT.items.find(x => x.id === iid);
  document.getElementById('item-modal-name').textContent = locName(it);
  document.getElementById('item-modal-id').textContent = iid;
  document.getElementById('item-modal-amt').value = (INSP.item_amounts && INSP.item_amounts[iid]) || 0;
  openModal('modal-item');
}
function confirmItemAmount(){
  const amt = parseInt(document.getElementById('item-modal-amt').value, 10) || 0;
  closeModal('modal-item');
  mutateSave('grant_resources', {items:[{id:EDIT_ITEM_ID, amount:amt, mode:'set'}]});
}

function renderCharSearch(){
  const el = document.getElementById('ed-char-results');
  if (!CAT || !CAT.chars){ el.innerHTML = ''; return; }
  const q = (document.getElementById('ed-char-q').value || '').trim().toLowerCase();
  const ownedMap = {};
  (INSP.owned_chars || []).forEach(c => { ownedMap[c.id] = c; });
  const list = CAT.chars.filter(c => {
    if (!q) return true;
    return c.id.toLowerCase().includes(q) || (c.tw||'').toLowerCase().includes(q) || (c.ja||'').toLowerCase().includes(q) || (c.en||'').toLowerCase().includes(q);
  }).slice(0, 60);
  el.innerHTML = list.map(c => {
    const ow = ownedMap[c.id];
    const sub = ow
      ? ('Lv.' + ow.level + ' · ★' + ow.break_limit + ' · Fav ' + ow.favorability + ' · B' + ow.board_max + ' · Cls ' + ow.class_level)
      : (t('editor_char_unowned') + ' · v' + c.ver);
    return '<div class="scroll-row"><div class="list-main"><div class="list-title">' + esc(locName(c)) +
      ' <span class="tag">' + (c.is_support ? 'SUP' : 'MAIN') + '</span></div>' +
      '<div class="list-sub">' + esc(sub) + '</div></div>' +
      '<button class="btn btn-tonal btn-sm" data-char-id="' + esc(c.id) + '">' +
      esc(ow ? t('btn_apply') : t('editor_char_add_edit')) + '</button></div>';
  }).join('');
}
document.getElementById('ed-char-results').addEventListener('click', ev => {
  const btn = ev.target.closest('button[data-char-id]');
  if (btn) openCharModal(btn.dataset.charId);
});

function openCharModal(cid){
  EDIT_CHAR_ID = cid;
  const meta = CAT.chars.find(c => c.id === cid);
  const ow = (INSP.owned_chars || []).find(c => c.id === cid) || {level:1, break_limit:3, favorability:1, board_max:0, class_level:0, engaged:false};
  const cap = INSP.char_level_cap || 100;
  const U = INSP.unlocks || {};
  const bGate = meta.is_support ? U.support_board : U.main_board;
  const bLocked = bGate && !bGate.unlocked;
  const cLocked = U.class_up && !U.class_up.unlocked;
  document.getElementById('char-modal-name').textContent = locName(meta);
  document.getElementById('char-modal-body').innerHTML =
    '<div class="list-item"><span class="list-title">' + esc(t('editor_char_level')) + ' (1–' + cap + ')</span>' +
      '<input class="field" id="cm-lv" type="number" min="1" max="' + cap + '" value="' + ow.level + '" style="width:92px"></div>' +
    '<div class="list-item"><span class="list-title">' + esc(t('editor_char_break_limit')) + ' (1–6)</span>' +
      '<input class="field" id="cm-bl" type="number" min="1" max="6" value="' + ow.break_limit + '" style="width:92px"></div>' +
    '<div class="list-item"><span class="list-title">' + esc(t('editor_char_fav')) + ' (1–20)</span>' +
      '<input class="field" id="cm-fav" type="number" min="1" max="20" value="' + ow.favorability + '" style="width:92px"></div>' +
    '<div class="list-item list-item-wrap"><div class="list-main"><div class="list-title">' + esc(t('editor_char_board')) + '</div>' +
      (bLocked ? '<div class="list-sub">' + esc(t('editor_locked_req').replace('{req}', reqText(bGate))) + '</div>' : '') + '</div>' +
      (bLocked
        ? '<button class="btn btn-tonal btn-sm" onclick="saveSingleCharUnlock(\'training_board\',4)">' + esc(t('editor_btn_auto_unlock')) + ' (4)</button>'
        : '<input class="field" id="cm-tb" type="number" min="0" max="4" value="' + ow.board_max + '" style="width:92px">') + '</div>' +
    '<div class="list-item list-item-wrap"><div class="list-main"><div class="list-title">' + esc(t('editor_char_class')) + '</div>' +
      (cLocked ? '<div class="list-sub">' + esc(t('editor_locked_req').replace('{req}', reqText(U.class_up))) + '</div>' : '') + '</div>' +
      (cLocked
        ? '<button class="btn btn-tonal btn-sm" onclick="saveSingleCharUnlock(\'class_level\',4)">' + esc(t('editor_btn_auto_unlock')) + ' (Lv.4)</button>'
        : '<input class="field" id="cm-cls" type="number" min="0" max="4" value="' + ow.class_level + '" style="width:92px">') + '</div>' +
    (meta.engageable
      ? '<div class="list-item"><span class="list-title">' + esc(t('editor_char_engage')) + '</span>' +
          '<label class="switch"><input type="checkbox" id="cm-eng" ' + (ow.engaged ? 'checked' : '') + '><span class="switch-track"></span></label></div>'
      : '') +
    '<div class="btn-row" style="margin-top:16px"><button class="btn btn-filled" onclick="saveSingleChar()">' + esc(t('btn_apply')) + '</button></div>';
  openModal('modal-char');
}
function saveSingleCharUnlock(field, val){
  const p = {
    character_id: EDIT_CHAR_ID,
    level: parseInt(document.getElementById('cm-lv').value, 10) || 1,
    break_limit: parseInt(document.getElementById('cm-bl').value, 10) || 3,
    favorability: parseInt(document.getElementById('cm-fav').value, 10) || 1
  };
  p[field] = val;
  const engEl = document.getElementById('cm-eng');
  if (engEl) p.engage = !!engEl.checked;
  closeModal('modal-char');
  mutateSave('edit_character', p, true);
}
function saveSingleChar(){
  const p = {
    character_id: EDIT_CHAR_ID,
    level: parseInt(document.getElementById('cm-lv').value, 10) || 1,
    break_limit: parseInt(document.getElementById('cm-bl').value, 10) || 3,
    favorability: parseInt(document.getElementById('cm-fav').value, 10) || 1,
  };
  const tbEl = document.getElementById('cm-tb');
  if (tbEl && !tbEl.disabled) p.training_board = parseInt(tbEl.value, 10) || 0;
  const clsEl = document.getElementById('cm-cls');
  if (clsEl && !clsEl.disabled) p.class_level = parseInt(clsEl.value, 10) || 0;
  const engEl = document.getElementById('cm-eng');
  if (engEl) p.engage = !!engEl.checked;
  closeModal('modal-char');
  mutateSave('edit_character', p);
}

function renderSystemsTab(U, C){
  const mbLocked = !(U.memory_book && U.memory_book.unlocked);
  const lmLocked = !(U.legend_mastery && U.legend_mastery.unlocked);
  document.getElementById('ed-systems-container').innerHTML =
    '<div class="card">' +
      '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_memory_book')) + ' <span class="tag">Avg Lv.' + (C.memory_book_lv_avg||0) + '</span></div>' +
        (mbLocked ? '<div class="list-sub">' + esc(t('editor_locked_req').replace('{req}', reqText(U.memory_book))) + '</div>' : '') + '</div>' +
        '<div class="btn-row">' + (mbLocked
          ? '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'set_account_systems\',{memory_book_level:10},true)">' + esc(t('editor_btn_auto_unlock')) + '</button>'
          : '<button class="chip" onclick="mutateSave(\'set_account_systems\',{memory_book_level:0})">' + esc(t('editor_opt_zero')) + '</button>' +
            '<button class="chip" onclick="mutateSave(\'set_account_systems\',{memory_book_level:5})">' + esc(t('editor_opt_half')) + '</button>' +
            '<button class="chip" onclick="mutateSave(\'set_account_systems\',{memory_book_level:10})">' + esc(t('editor_opt_max')) + '</button>') +
        '</div></div>' +
      '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_equipments')) + ' <span class="tag">' + (C.equipments||0) + '/420</span></div></div>' +
        '<div class="btn-row">' +
          '<button class="chip" onclick="mutateSave(\'set_account_systems\',{equipments:\'all_lv1\'})">' + esc(t('editor_opt_lv1')) + '</button>' +
          '<button class="chip" onclick="mutateSave(\'set_account_systems\',{equipments:\'all_max\'})">' + esc(t('editor_opt_max')) + '</button>' +
        '</div></div>' +
      '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_amulets')) + ' <span class="tag">' + (C.amulets||0) + '/24</span></div></div>' +
        '<div class="btn-row">' +
          '<button class="chip" onclick="mutateSave(\'set_account_systems\',{amulets:\'all_lv1\'})">' + esc(t('editor_opt_lv1')) + '</button>' +
          '<button class="chip" onclick="mutateSave(\'set_account_systems\',{amulets:\'all_max\'})">' + esc(t('editor_opt_max')) + '</button>' +
        '</div></div>' +
      '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_legend_pass')) + '</div></div>' +
        '<label class="switch"><input type="checkbox" ' + (INSP.active_legend_pass ? 'checked' : '') + ' onchange="mutateSave(\'set_account_systems\',{active_legend_pass:this.checked})"><span class="switch-track"></span></label></div>' +
    '</div>' +
    '<div class="card">' +
      '<div class="card-title">' + esc(t('editor_sys_oracle')) + '</div>' +
      (lmLocked
        ? '<div class="lock-banner"><span class="small">' + esc(t('editor_locked_req').replace('{req}', reqText(U.legend_mastery))) + '</span>' +
          '<button class="btn btn-tonal btn-sm" onclick="mutateSave(\'set_account_systems\',{legend_mastery_groups:3,tenmei_level:120,master_mastery_level:40},true)">' + esc(t('editor_btn_auto_unlock')) + '</button></div>'
        : '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_legend_mastery')) + ' <span class="tag">' + (C.legend_mastery_groups||0) + '/3</span></div></div>' +
            '<div class="chip-row">' + [0,1,2,3].map(g => '<button class="chip" onclick="mutateSave(\'set_account_systems\',{legend_mastery_groups:' + g + '})">' + g + '</button>').join('') + '</div></div>' +
          '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_tenmei')) + ' <span class="tag">Lv.' + (C.tenmei_max_lv||0) + '</span></div></div>' +
            '<div class="chip-row">' + [0,60,120].map(v => '<button class="chip" onclick="mutateSave(\'set_account_systems\',{tenmei_level:' + v + '})">Lv.' + v + '</button>').join('') + '</div></div>' +
          '<div class="list-item"><div class="list-main"><div class="list-title">' + esc(t('editor_sys_master_mastery')) + ' <span class="tag">Lv.' + (C.master_mastery_lv||0) + '</span></div></div>' +
            '<div class="chip-row">' + [0,20,40].map(v => '<button class="chip" onclick="mutateSave(\'set_account_systems\',{master_mastery_level:' + v + '})">Lv.' + v + '</button>').join('') + '</div></div>') +
    '</div>';
}

loadAll().then(ok => {
  if (!ok || INITIAL_VIEW_HANDLED) return;
  INITIAL_VIEW_HANDLED = true;
  const p = new URLSearchParams(location.search);
  const v = p.get('view');
  const sub = p.get('sub');
  if (v || sub){
    p.delete('view'); p.delete('sub');
    const qs = p.toString();
    try { history.replaceState(null, '', location.pathname + (qs ? ('?' + qs) : '') + location.hash); } catch (_e) {}
  }
  if (v === 'save' || v === 'assets') switchView(v);
  else if (v === 'editor') openEditor().then(() => { if (sub) showEditorSub(sub); });
  else if (v === 'settings') openSettings();
});
</script>
</body>
</html>
`
