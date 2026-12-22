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
<title>Legend Clover X v6.0.0 Offline</title>
<style>
:root{
  --bg:#f5f6f8;--surface:#ffffff;--surface-alt:#eef1f6;--border:#dde2ea;
  --text:#1c2430;--muted:#647084;--primary:#2f6b4f;--primary-hover:#255840;
  --ok:#2e7d32;--warn:#d97706;--err:#c62828;--radius:14px;
}
*{box-sizing:border-box;margin:0;padding:0}
body{font-family:system-ui,-apple-system,"Segoe UI","Microsoft JhengHei",sans-serif;background:var(--bg);color:var(--text);line-height:1.45}
.shell{max-width:720px;margin:28px auto;padding:0 16px}
.header{display:flex;align-items:center;justify-content:space-between;margin-bottom:18px}
.title{display:flex;align-items:baseline;gap:10px}
.title h1{font-size:20px;font-weight:700;letter-spacing:-0.01em}
.badge{font-size:12px;font-weight:600;padding:3px 9px;border-radius:999px;background:#e4efe8;color:var(--ok)}
.tabs{display:grid;grid-template-columns:repeat(4,1fr);gap:6px;background:var(--surface-alt);padding:5px;border-radius:12px;margin-bottom:18px}
.tab{border:none;background:transparent;padding:9px 8px;border-radius:9px;font-size:14px;font-weight:600;color:var(--muted);cursor:pointer}
.tab.active{background:var(--surface);color:var(--text);box-shadow:0 1px 3px rgba(0,0,0,.07)}
.card{background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);padding:16px 18px;margin-bottom:14px}
.card.warn{border-color:#f3d2a2;background:#fffaf2}
.card h2{font-size:13px;font-weight:700;text-transform:uppercase;letter-spacing:.04em;color:var(--muted);margin-bottom:12px}
.grid2{display:grid;grid-template-columns:1fr 1fr;gap:10px}
.metric{background:var(--surface-alt);border-radius:10px;padding:12px 14px}
.metric .k{font-size:12px;color:var(--muted)}
.metric .v{font-size:18px;font-weight:700;margin-top:2px}
.row{display:flex;align-items:center;justify-content:space-between;padding:10px 0;border-bottom:1px solid var(--border);gap:12px}
.row:last-child{border-bottom:none}
.btn{border:none;border-radius:10px;padding:10px 15px;font-size:14px;font-weight:600;cursor:pointer;transition:.15s}
.btn-primary{background:var(--primary);color:#fff;width:100%}
.btn-primary:hover{background:var(--primary-hover)}
.btn-tonal{background:var(--surface-alt);color:var(--text)}
.btn-tonal:hover{background:#e2e7f0}
.btn-danger{background:#fdecea;color:var(--err)}
.btn-danger:hover{background:#fad7d3}
.btn-sm{padding:6px 11px;font-size:12px;border-radius:8px}
.btn-row{display:flex;gap:8px;flex-wrap:wrap}
.seg{display:flex;gap:6px;flex-wrap:wrap}
.chip{border:1px solid var(--border);background:var(--surface);color:var(--text);padding:8px 14px;border-radius:10px;font-size:13px;font-weight:600;cursor:pointer}
.chip.active{background:var(--primary);border-color:var(--primary);color:#fff}
.slot-card{border:1px solid var(--border);border-radius:12px;padding:13px 15px;margin-bottom:10px;background:var(--surface)}
.slot-card.active{border-color:var(--primary);background:#f4f9f6}
.slot-head{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:5px}
.slot-title{font-size:15px;font-weight:700}
.slot-meta{font-size:12px;color:var(--muted);margin-bottom:10px}
.slot-badges{display:flex;gap:6px;align-items:center}
.tag{font-size:11px;font-weight:600;padding:2px 8px;border-radius:999px;background:var(--surface-alt);color:var(--muted)}
.tag.on{background:var(--primary);color:#fff}
.input{border:1px solid var(--border);border-radius:9px;padding:8px 11px;font-size:13px;color:var(--text);background:var(--surface);width:100%}
.input:focus{outline:none;border-color:var(--primary)}
.inline-form{display:flex;gap:8px;align-items:center}
input[type=checkbox]{width:18px;height:18px;accent-color:var(--primary);cursor:pointer}
.pill-ok{color:var(--ok);font-weight:600;font-size:13px}
.pill-warn{color:var(--warn);font-weight:600;font-size:13px}
.pill-err{color:var(--err);font-weight:600;font-size:13px}
.panel{display:none}
.panel.active{display:block}
.prog-wrap{background:var(--surface-alt);border-radius:999px;height:10px;overflow:hidden;margin:10px 0 6px}
.prog-bar{background:var(--primary);height:100%;width:0%;transition:width .25s}
.prog-meta{display:flex;justify-content:space-between;font-size:12px;color:var(--muted)}
.toast{position:fixed;bottom:20px;left:50%;transform:translateX(-50%);background:#1c2430;color:#fff;padding:9px 18px;border-radius:999px;font-size:13px;opacity:0;pointer-events:none;transition:.2s}
.toast.show{opacity:1}
.logbox{font-family:ui-monospace,Consolas,monospace;font-size:12px;max-height:180px;overflow:auto;background:var(--surface-alt);border-radius:10px;padding:10px}
.mono{font-family:ui-monospace,Consolas,monospace;font-size:12px;color:var(--muted);word-break:break-all}
.gf-bar{display:grid;grid-template-columns:1fr 1fr;gap:8px;margin:10px 0}
.gf-list{max-height:280px;overflow:auto;border:1px solid var(--border);border-radius:10px;margin:10px 0;background:var(--bg)}
.gf-row{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;border-bottom:1px solid var(--border);background:var(--surface)}
.gf-row:last-child{border-bottom:none}
.gf-main{min-width:0;flex:1}
.gf-name{font-size:13px;font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.gf-sub{font-size:11px;color:var(--muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.gf-acts{display:flex;gap:5px;flex-shrink:0}
.star-btn{border:1px solid var(--border);background:var(--surface);color:var(--muted);border-radius:8px;padding:4px 9px;font-size:14px;cursor:pointer}
.star-btn.on{background:#fef3c7;border-color:#e6a23c;color:#b45309}
</style>
</head>
<body>
<div class="shell">
  <div class="header">
    <div class="title">
      <h1 data-i18n="app_title">Legend Clover X Offline</h1>
      <span class="badge" data-i18n="version_label">v6.0.0</span>
    </div>
    <select id="consoleLang" class="chip" onchange="switchConsoleLang(this.value)">
      <option value="zh-TW">繁體中文</option>
      <option value="ja">日本語</option>
      <option value="en">English</option>
      <option value="zh-CN">简体中文</option>
    </select>
  </div>

  <div class="tabs">
    <button class="tab active" onclick="showTab('home',this)" data-i18n="tab_home">Home</button>
    <button class="tab" onclick="showTab('options',this)" data-i18n="tab_options">Options</button>
    <button class="tab" onclick="showTab('save',this)" data-i18n="tab_save">Save</button>
    <button class="tab" onclick="showTab('assets',this)" data-i18n="tab_assets">Assets</button>
  </div>

  <div id="tab-home" class="panel active">
    <div class="card warn" id="missing-banner" style="display:none">
      <h2>.lcpack 資源包未就緒</h2>
      <div class="btn-row">
        <button class="btn btn-primary" style="width:auto" onclick="startDownload('required')">下載必裝基礎包</button>
        <button class="btn btn-tonal" onclick="startDownload('all')">下載全量資源包</button>
      </div>
    </div>
    <div class="card" id="dl-card" style="display:none">
      <div style="display:flex;justify-content:space-between;align-items:center">
        <h2 style="margin:0" id="dl-title">下載中</h2>
        <button class="btn btn-tonal" style="padding:5px 11px;font-size:12px" onclick="cancelDownload()">取消</button>
      </div>
      <div class="prog-wrap"><div class="prog-bar" id="dl-bar"></div></div>
      <div class="prog-meta"><span id="dl-size">0 / 0</span><span id="dl-speed">0 MB/s</span></div>
    </div>
    <div class="card">
      <div class="grid2" style="margin-bottom:14px">
        <div class="metric"><div class="k" data-i18n="label_server">Server</div><div class="v" id="m-port">:18590</div></div>
        <div class="metric"><div class="k" data-i18n="label_characters">Characters</div><div class="v" id="m-chars">-</div></div>
        <div class="metric"><div class="k" data-i18n="label_stories">Stories</div><div class="v" id="m-stories">-</div></div>
        <div class="metric"><div class="k" data-i18n="section_language">Language</div><div class="v" id="m-lang">-</div></div>
      </div>
      <button class="btn btn-primary" onclick="launchGame()" data-i18n="btn_launch">Launch Game</button>
    </div>
    <div class="card">
      <h2 data-i18n="section_slots">Save Slots</h2>
      <div class="seg" id="home-slots"></div>
    </div>
    <div class="card">
      <h2>API Log</h2>
      <div class="logbox" id="logbox"></div>
    </div>
  </div>

  <div id="tab-options" class="panel">
    <div class="card">
      <h2 data-i18n="section_language">Language</h2>
      <div class="seg" id="lang-chips">
        <button class="chip" data-val="ja" onclick="setLang('ja')" data-i18n="lang_ja">日本語</button>
        <button class="chip" data-val="zh-TW" onclick="setLang('zh-TW')" data-i18n="lang_zh_tw">繁體中文</button>
        <button class="chip" data-val="en" onclick="setLang('en')" data-i18n="lang_en">English</button>
      </div>
    </div>
    <div class="card">
      <h2 data-i18n="section_toggles">Offline Features</h2>
      <div class="row"><span data-i18n="toggle_hide_red_dots">Hide Red Dots</span><input type="checkbox" id="t-red" onchange="saveCfg()"></div>
      <div class="row"><span data-i18n="toggle_all_gachas">Show All Gachas</span><input type="checkbox" id="t-gacha" onchange="saveCfg()"></div>
      <div class="row"><span data-i18n="toggle_unlimited_stamina">Unlimited Stamina</span><input type="checkbox" id="t-stam" onchange="saveCfg()"></div>
      <div class="row"><span data-i18n="toggle_auto_download">On-demand Audio / Video</span><input type="checkbox" id="t-autodl" onchange="saveCfg()"></div>
    </div>
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;gap:8px">
        <h2 style="margin:0" data-i18n="section_gacha_finder">Gacha Finder, Version Filter & Pins</h2>
        <span class="tag" id="gf-summary">-</span>
      </div>
      <input class="input" id="gf-q" oninput="onGachaFilterInput()" placeholder="Search pool, character, version (e.g. 1.2.0 / 4.3.0)..." />
      <div class="seg" id="gf-cats" style="margin-top:9px"></div>
      <div class="gf-bar">
        <select class="input" id="gf-ver" onchange="onGachaFilterChange()"></select>
        <select class="input" id="gf-sort" onchange="onGachaFilterChange()">
          <option value="default" data-i18n="gacha_sort_default">Default Order</option>
          <option value="newest" data-i18n="gacha_sort_newest">Newest Version</option>
          <option value="oldest" data-i18n="gacha_sort_oldest">Oldest Version</option>
          <option value="pinned" data-i18n="gacha_sort_pinned">Pinned Only</option>
        </select>
      </div>
      <div class="gf-list" id="gf-list"></div>
      <div class="btn-row" style="justify-content:space-between;align-items:center">
        <div class="btn-row">
          <button class="btn btn-primary btn-sm" style="width:auto" onclick="applyGachaPrefs()" data-i18n="gacha_btn_apply">Apply to In-Game List</button>
          <button class="btn btn-tonal btn-sm" onclick="resetGachaPrefs()" data-i18n="gacha_btn_reset">Reset Filter</button>
        </div>
        <span class="mono" id="gf-jump-badge"></span>
      </div>
    </div>
    <div class="card">
      <h2 data-i18n="section_network">Private Server</h2>
      <div class="inline-form">
        <input class="input" id="social-url" placeholder="https://..." />
        <button class="btn btn-tonal" style="white-space:nowrap" onclick="saveSocialUrl()" data-i18n="btn_apply">Apply</button>
      </div>
    </div>
  </div>

  <div id="tab-save" class="panel">
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:12px">
        <h2 style="margin:0" data-i18n="section_slots">Save Slots</h2>
        <div class="btn-row">
          <button class="btn btn-tonal btn-sm" onclick="createSlotWithMode('full_max')">+ <span data-i18n="mode_full_max">Full Maxed</span></button>
          <button class="btn btn-tonal btn-sm" onclick="createSlotWithMode('fresh')">+ <span data-i18n="mode_fresh">Fresh Start</span></button>
        </div>
      </div>
      <div id="slots-list"></div>
      <input type="file" id="impFile" accept=".json" style="display:none" onchange="importSlotFile(this)">
      <div class="mono" id="save-path" style="margin-top:8px"></div>
    </div>
  </div>

  <div id="tab-assets" class="panel">
    <div class="card">
      <h2 data-i18n="tab_assets">Assets</h2>
      <div class="row"><span data-i18n="label_assets_base">JP 5.1.0 Base</span><span id="a-base"></span></div>
      <div class="row"><span>TW Overlay</span><span id="a-tw"></span></div>
      <div class="row"><span>EN Overlay</span><span id="a-en"></span></div>
      <div class="row"><span>Core Data</span><span class="mono" id="a-data"></span></div>
      <div class="row"><span>Assets Root</span><span class="mono" id="a-arch"></span></div>
    </div>
    <div class="card" id="pack-card" style="display:none">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px">
        <h2 style="margin:0">.lcpack 資源分包</h2>
        <div class="btn-row">
          <button class="btn btn-tonal" style="padding:6px 12px;font-size:12px" onclick="startDownload('required')">下載必裝</button>
          <button class="btn btn-tonal" style="padding:6px 12px;font-size:12px" onclick="startDownload('all')">下載全量</button>
        </div>
      </div>
      <div id="pack-list"></div>
    </div>
  </div>
</div>
<div class="toast" id="toast"></div>
<script>
let state = null, dict = {}, lastSlotsSig = '', pendingImportSlot = '';
let gfCatalog = null, gfLangLoaded = '', gfCat = '', gfVer = '', gfSort = 'default', gfQ = '', gfPinned = [], gfJump = '', gfLimit = 60, gfInitialized = false;
function escHtml(s){return String(s||'').replace(/[&<>"']/g, c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));}
function fmtBytes(n){
  if(!n) return '0 B';
  if(n >= 1e9) return (n/1e9).toFixed(2)+' GB';
  if(n >= 1e6) return (n/1e6).toFixed(1)+' MB';
  return (n/1e3).toFixed(0)+' KB';
}
function toast(m){const t=document.getElementById('toast');t.textContent=m;t.classList.add('show');setTimeout(()=>t.classList.remove('show'),2000);}
function showTab(id,el){
  document.querySelectorAll('.panel').forEach(p=>p.classList.remove('active'));
  document.querySelectorAll('.tab').forEach(b=>b.classList.remove('active'));
  document.getElementById('tab-'+id).classList.add('active'); el.classList.add('active');
}
async function loadDict(lang){
  const r = await fetch('/console/api/locales?lang='+encodeURIComponent(lang));
  dict = await r.json();
  document.querySelectorAll('[data-i18n]').forEach(el=>{const k=el.getAttribute('data-i18n'); if(dict[k]) el.textContent=dict[k];});
}
function renderPacks(pk){
  if(!pk) return;
  document.getElementById('missing-banner').style.display = pk.needs_prompt ? 'block' : 'none';
  const busy = pk.state === 'downloading' || pk.state === 'extracting';
  document.getElementById('dl-card').style.display = busy ? 'block' : 'none';
  if(busy){
    const pct = pk.total_bytes > 0 ? Math.min(100, (pk.downloaded_bytes * 100 / pk.total_bytes)) : 0;
    document.getElementById('dl-title').textContent = (pk.state==='extracting' ? '解包中: ' : '下載中: ') + (pk.active_pack || '') + ' (' + pk.completed_packs + '/' + pk.queued_packs + ')';
    document.getElementById('dl-bar').style.width = pct.toFixed(1) + '%';
    document.getElementById('dl-size').textContent = fmtBytes(pk.downloaded_bytes) + ' / ' + fmtBytes(pk.total_bytes) + ' (' + pct.toFixed(1) + '%)';
    document.getElementById('dl-speed').textContent = pk.speed_bps > 0 ? (fmtBytes(pk.speed_bps) + '/s') : '';
  }
  const pc = document.getElementById('pack-card');
  const pl = document.getElementById('pack-list');
  if(pk.packs && pk.packs.length){
    pc.style.display = 'block';
    pl.innerHTML = pk.packs.map(p =>
      '<div class="row"><div><strong>'+p.id+'</strong> <span class="mono">('+fmtBytes(p.size)+')</span></div>'
      + '<span class="'+(p.installed?'pill-ok':'pill-warn')+'">'+(p.installed?'已就緒':p.scope)+'</span></div>'
    ).join('');
  } else {
    pc.style.display = 'none';
  }
}
async function refresh(){
  const r = await fetch('/console/api/status');
  state = await r.json();
  const c = state.config;
  document.getElementById('consoleLang').value = c.console_lang || 'zh-TW';
  await loadDict(c.console_lang || 'zh-TW');
  document.getElementById('m-port').textContent = '127.0.0.1:' + state.port;
  document.getElementById('m-chars').textContent = (state.main_chars + state.supp_chars) + ' (' + state.main_chars + '+' + state.supp_chars + ')';
  document.getElementById('m-stories').textContent = state.stories;
  document.getElementById('m-lang').textContent = c.language;
  document.getElementById('save-path').textContent = state.save_dir;
  document.getElementById('t-red').checked = !!c.hide_red_dots;
  document.getElementById('t-gacha').checked = !!c.show_all_gachas;
  document.getElementById('t-stam').checked = !!c.unlimited_stamina;
  document.getElementById('t-autodl').checked = !!c.auto_download;
  const su = document.getElementById('social-url');
  if(su && document.activeElement !== su){
    su.value = c.social_server_url || '';
    su.placeholder = dict.hint_private_server_empty || 'https://...';
  }
  document.querySelectorAll('#lang-chips .chip').forEach(b=>b.classList.toggle('active', b.dataset.val===c.language));
  renderSlots(state.slots || []);
  const okTxt = dict.status_ready || 'Ready', missTxt = dict.status_missing || 'Missing';
  const setSt = (id,ok)=>{const e=document.getElementById(id); e.textContent=ok?okTxt:missTxt; e.className=ok?'pill-ok':'pill-err';};
  setSt('a-base', state.assets_base); setSt('a-tw', state.overlay_tw); setSt('a-en', state.overlay_en);
  document.getElementById('a-data').textContent = state.base_dir || '';
  document.getElementById('a-arch').textContent = state.assets_root || state.archive_dir || '';
  renderPacks(state.packs);
  const lb = document.getElementById('logbox');
  lb.innerHTML = (state.logs||[]).slice(-30).reverse().map(x=>x.time+' '+x.method+' '+x.path+' ['+x.status+']').join('<br>');
  if(!gfCatalog || gfLangLoaded !== c.language){ loadGachaCatalog(); }
}
const GF_CAT_LIST = [
  ['','gacha_cat_all','All'],['free','gacha_cat_free','Free'],['npick','gacha_cat_npick','New'],
  ['select','gacha_cat_select','Select'],['pick','gacha_cat_pick','Rerun'],['step','gacha_cat_step','STEP'],
  ['ticket','gacha_cat_ticket','Ticket'],['sp','gacha_cat_sp','Special']
];
function gfNormText(s){
  let out = '';
  for(const ch of String(s||'')){
    const cp = ch.charCodeAt(0);
    if(cp === 0x3000) out += ' ';
    else if(cp >= 0xFF01 && cp <= 0xFF5E) out += String.fromCharCode(cp - 0xFEE0).toLowerCase();
    else out += ch.toLowerCase();
  }
  return out.trim();
}
function gfPoolName(p){
  const l = (gfCatalog && gfCatalog.lang) || 'ja';
  if(l==='zh-TW') return p.name_tw || p.name_ja || p.id;
  if(l==='en') return p.name_en || p.name_ja || p.id;
  return p.name_ja || p.name_tw || p.id;
}
function gfCharNames(p){
  if(!gfCatalog || !gfCatalog.chars || !p.char_ids) return '';
  const l = gfCatalog.lang || 'ja';
  const k = l==='zh-TW' ? 'tw' : (l==='en' ? 'en' : 'ja');
  return p.char_ids.slice(0,3).map(id=>(gfCatalog.chars[id]&&gfCatalog.chars[id][k])||id).join(' / ');
}
function gfMatchVer(p, vf){
  const v = gfNormText(vf).replace(/^v/,'');
  if(!v || v==='all') return true;
  if(/^[1-4]\.x$/.test(v)) return p.major === parseInt(v[0],10);
  if(/^\d+\.\d+\.\d+$/.test(v)) return p.version === v;
  if(/^\d+\.\d+$/.test(v)) return p.version === v || p.version.startsWith(v+'.');
  return p.version.includes(v);
}
function gfMatchQ(p, q){
  const nq = gfNormText(q);
  if(!nq) return true;
  for(const tok of nq.split(/\s+/)){
    if(/^v?\d+\.\d+\.\d+$/.test(tok) || /^v?[1-4]\.x$/.test(tok)){
      if(!gfMatchVer(p, tok)) return false;
      continue;
    }
    if(!p._blob.includes(tok)) return false;
  }
  return true;
}
async function loadGachaCatalog(){
  try{
    const r = await fetch('/console/api/gacha/catalog');
    if(!r.ok) return;
    gfCatalog = await r.json();
    gfLangLoaded = gfCatalog.lang || 'ja';
    const catAlias = {free:'free 無料 免費 免费',npick:'npick 新キャラ 新角色 新角 new',select:'select 選べる 自選 自选',pick:'pick 復刻 复刻 精選 精选',step:'step ステップ 階梯 阶梯',ticket:'ticket チケット 票券',sp:'sp 特殊 特別 special',other:'other 常駐 プレミアム'};
    for(const p of (gfCatalog.pools||[])){
      const chAll = (p.char_ids||[]).map(id=>{const c=gfCatalog.chars[id]; return c?(c.ja+' '+c.tw+' '+c.en):'';}).join(' ');
      p._blob = gfNormText([p.id, p.version, p.start_date, catAlias[p.cat]||p.cat, p.name_ja, p.name_tw, p.name_en, chAll].join(' '));
    }
    const pr = gfCatalog.prefs || {};
    if(!gfInitialized){
      gfCat = pr.cat || ''; gfVer = pr.ver || ''; gfSort = pr.sort || 'default'; gfQ = pr.q || '';
      gfInitialized = true;
    }
    gfPinned = Array.isArray(pr.pinned_ids) ? pr.pinned_ids.slice() : [];
    gfJump = pr.jump_target_id || '';
    renderGachaControls();
    renderGachaList();
  }catch(e){}
}
function renderGachaControls(){
  if(!gfCatalog) return;
  const qi = document.getElementById('gf-q');
  if(qi && document.activeElement !== qi){
    qi.value = gfQ;
    qi.placeholder = dict.gacha_search_placeholder || qi.placeholder;
  }
  const catsEl = document.getElementById('gf-cats');
  if(catsEl){
    catsEl.innerHTML = GF_CAT_LIST.map(([code,k,def])=>
      '<button class="chip'+(gfCat===code?' active':'')+'" style="padding:5px 10px;font-size:12px" onclick="setGachaCat(\''+code+'\')">'+escHtml(dict[k]||def)+'</button>'
    ).join('');
  }
  const vs = document.getElementById('gf-ver');
  if(vs){
    let html = '<option value="">'+escHtml(dict.gacha_ver_all||'All Versions')+' ('+(gfCatalog.total_all||0)+')</option>';
    html += '<optgroup label="'+escHtml(dict.gacha_ver_group_major||'Major Era')+'">';
    for(const mj of [4,3,2,1]){
      const cnt = (gfCatalog.pools||[]).filter(p=>p.major===mj).length;
      html += '<option value="'+mj+'.x">v'+mj+'.x ('+cnt+')</option>';
    }
    html += '</optgroup><optgroup label="'+escHtml(dict.gacha_ver_group_exact||'Exact Version')+'">';
    for(const ve of (gfCatalog.versions||[])){
      html += '<option value="'+escHtml(ve.v)+'">v'+escHtml(ve.v)+' ('+ve.c+')</option>';
    }
    html += '</optgroup>';
    vs.innerHTML = html;
    vs.value = gfVer;
  }
  const ss = document.getElementById('gf-sort');
  if(ss) ss.value = gfSort || 'default';
}
function setGachaCat(c){ gfCat = c; gfLimit = 60; renderGachaControls(); renderGachaList(); }
function onGachaFilterInput(){ gfQ = document.getElementById('gf-q').value || ''; gfLimit = 60; renderGachaList(); }
function onGachaFilterChange(){
  gfVer = document.getElementById('gf-ver').value || '';
  gfSort = document.getElementById('gf-sort').value || 'default';
  gfLimit = 60;
  renderGachaList();
}
function gfFilteredPools(){
  if(!gfCatalog) return [];
  const pinRank = {}; gfPinned.forEach((id,i)=>{pinRank[id]=i+1;});
  const res = (gfCatalog.pools||[]).filter(p=>{
    if(gfSort==='pinned' && !pinRank[p.id]) return false;
    if(gfCat && p.cat !== gfCat) return false;
    if(gfVer && !gfMatchVer(p, gfVer)) return false;
    if(gfQ && !gfMatchQ(p, gfQ)) return false;
    return true;
  });
  res.sort((a,b)=>{
    const pa = pinRank[a.id]||0, pb = pinRank[b.id]||0;
    if(pa !== pb){ if(pa && !pb) return -1; if(!pa && pb) return 1; return pa - pb; }
    if(gfSort==='newest'){ if(a.ver_num!==b.ver_num) return b.ver_num-a.ver_num; if(a.start_date!==b.start_date) return a.start_date<b.start_date?1:-1; return b.order-a.order; }
    if(gfSort==='oldest'){ if(a.ver_num!==b.ver_num) return a.ver_num-b.ver_num; if(a.start_date!==b.start_date) return a.start_date>b.start_date?1:-1; return b.order-a.order; }
    return b.order - a.order;
  });
  return res;
}
function renderGachaList(){
  if(!gfCatalog) return;
  const list = gfFilteredPools();
  const sum = document.getElementById('gf-summary');
  if(sum) sum.textContent = list.length + ' / ' + (gfCatalog.total_all||0) + (gfPinned.length ? (' · ★'+gfPinned.length) : '');
  const jb = document.getElementById('gf-jump-badge');
  if(jb) jb.textContent = gfJump ? ('→ ' + gfJump) : '';
  const el = document.getElementById('gf-list');
  if(!el) return;
  const pinSet = new Set(gfPinned);
  const jumpLbl = dict.gacha_btn_jump || 'Jump';
  const slice = list.slice(0, gfLimit);
  let html = slice.map(p=>{
    const pinned = pinSet.has(p.id);
    const ch = gfCharNames(p);
    return '<div class="gf-row">'
      + '<div class="gf-main"><div class="gf-name"><span class="tag" style="margin-right:6px">v'+escHtml(p.version)+'</span>'+escHtml(gfPoolName(p))+'</div>'
      + '<div class="gf-sub">'+escHtml(p.id)+(ch?(' · '+escHtml(ch)):'')+'</div></div>'
      + '<div class="gf-acts">'
      + '<button class="star-btn'+(pinned?' on':'')+'" onclick="toggleGachaPin(\''+escHtml(p.id)+'\')">'+(pinned?'★':'☆')+'</button>'
      + '<button class="btn btn-tonal btn-sm" onclick="jumpGachaPool(\''+escHtml(p.id)+'\')">'+escHtml(jumpLbl)+'</button>'
      + '</div></div>';
  }).join('');
  if(list.length > gfLimit){
    html += '<div style="padding:8px;text-align:center"><button class="btn btn-tonal btn-sm" onclick="gfLimit+=80;renderGachaList()">+ '+(list.length-gfLimit)+'</button></div>';
  }
  el.innerHTML = html || '<div style="padding:18px;text-align:center;color:var(--muted);font-size:13px">0</div>';
}
async function toggleGachaPin(id){
  const idx = gfPinned.indexOf(id);
  if(idx >= 0) gfPinned.splice(idx, 1); else gfPinned.push(id);
  await fetch('/console/api/gacha/prefs', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({pinned_ids:gfPinned})});
  renderGachaList();
  toast(dict.msg_saved || 'Saved');
}
async function jumpGachaPool(id){
  gfJump = id;
  await fetch('/console/api/gacha/prefs', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({cat:gfCat, ver:gfVer, sort:gfSort, q:gfQ, pinned_ids:gfPinned, jump_target_id:id})});
  renderGachaList();
  toast(dict.gacha_msg_jump_set || 'Jump target set');
}
async function applyGachaPrefs(){
  await fetch('/console/api/gacha/prefs', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({cat:gfCat, ver:gfVer, sort:gfSort, q:gfQ, pinned_ids:gfPinned})});
  toast(dict.gacha_msg_applied || 'Applied');
}
async function resetGachaPrefs(){
  gfCat = ''; gfVer = ''; gfSort = 'default'; gfQ = ''; gfJump = ''; gfLimit = 60;
  await fetch('/console/api/gacha/prefs', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({reset:true, jump_target_id:''})});
  renderGachaControls();
  renderGachaList();
  toast(dict.gacha_msg_reset || 'Reset');
}
function renderSlots(slots){
  const sig = JSON.stringify(slots) + '|' + (dict.slot_active||'');
  if(sig === lastSlotsSig) return;
  lastSlotsSig = sig;
  const fullLbl = dict.mode_full_max || 'Full Maxed';
  const freshLbl = dict.mode_fresh || 'Fresh Start';
  const actLbl = dict.slot_active || 'Active';
  const hs = document.getElementById('home-slots');
  if(hs){
    hs.innerHTML = slots.map(s =>
      '<button class="chip'+(s.active?' active':'')+'" onclick="selectSlot(\''+escHtml(s.id)+'\')">'+escHtml(s.name)+' · '+(s.mode==='fresh'?freshLbl:fullLbl)+'</button>'
    ).join('') + '<button class="chip" onclick="showTab(\'save\',document.querySelectorAll(\'.tab\')[2])">+</button>';
  }
  const sl = document.getElementById('slots-list');
  if(sl){
    const canDel = slots.length > 1;
    sl.innerHTML = slots.map(s => {
      const mLbl = s.mode==='fresh' ? freshLbl : fullLbl;
      const chars = (s.main_chars||0) + (s.supp_chars||0);
      return '<div class="slot-card'+(s.active?' active':'')+'">'
        + '<div class="slot-head"><span class="slot-title">'+escHtml(s.name)+'</span>'
        + '<div class="slot-badges"><span class="tag">'+escHtml(mLbl)+'</span>'
        + (s.active ? '<span class="tag on">'+escHtml(actLbl)+'</span>' : '') + '</div></div>'
        + '<div class="slot-meta">'+escHtml(s.player_name)+' · Rank '+(s.rank||1)+' · '+chars+' '+escHtml(dict.label_characters||'Chars')+'</div>'
        + '<div class="btn-row">'
        + (!s.active ? '<button class="btn btn-tonal btn-sm" onclick="selectSlot(\''+escHtml(s.id)+'\')">'+escHtml(dict.btn_apply||'Apply')+'</button>' : '')
        + '<button class="btn btn-tonal btn-sm" onclick="renameSlot(\''+escHtml(s.id)+'\')">'+escHtml(dict.btn_rename||'Rename')+'</button>'
        + '<button class="btn btn-tonal btn-sm" onclick="window.location=\'/console/api/slots/export?slot_id='+encodeURIComponent(s.id)+'\'">'+escHtml(dict.btn_export_save||'Export')+'</button>'
        + '<button class="btn btn-tonal btn-sm" onclick="triggerSlotImport(\''+escHtml(s.id)+'\')">'+escHtml(dict.btn_import_save||'Import')+'</button>'
        + '<button class="btn btn-tonal btn-sm" onclick="resetSlot(\''+escHtml(s.id)+'\',\''+escHtml(s.mode)+'\')">'+escHtml(dict.btn_reset_save||'Reset')+'</button>'
        + (canDel ? '<button class="btn btn-danger btn-sm" onclick="deleteSlot(\''+escHtml(s.id)+'\')">'+escHtml(dict.btn_delete||'Delete')+'</button>' : '')
        + '</div></div>';
    }).join('');
  }
}
async function saveCfg(){
  const c = state.config;
  c.hide_red_dots = document.getElementById('t-red').checked;
  c.show_all_gachas = document.getElementById('t-gacha').checked;
  c.unlimited_stamina = document.getElementById('t-stam').checked;
  c.auto_download = document.getElementById('t-autodl').checked;
  await fetch('/console/api/config', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(c)});
  toast(dict.msg_saved || 'Saved');
  refresh();
}
async function saveSocialUrl(){
  state.config.social_server_url = (document.getElementById('social-url').value || '').trim();
  await saveCfg();
}
function setLang(l){state.config.language=l; saveCfg();}
function switchConsoleLang(l){state.config.console_lang=l; saveCfg();}
async function selectSlot(id){
  await fetch('/console/api/slots/select', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({slot_id:id})});
  lastSlotsSig = '';
  toast(dict.msg_slot_switched || 'Switched');
  refresh();
}
async function createSlotWithMode(mode){
  const name = prompt(dict.slot_name_hint || 'Slot name', '');
  if(name === null) return;
  await fetch('/console/api/slots/create', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({name:name.trim(), mode, switch:true})});
  lastSlotsSig = '';
  toast(dict.msg_slot_created || 'Created');
  refresh();
}
async function renameSlot(id){
  const found = (state && state.slots || []).find(x=>x.id===id);
  const cur = found ? found.name : '';
  const nn = prompt(dict.btn_rename || 'Rename', cur);
  if(!nn || !nn.trim()) return;
  await fetch('/console/api/slots/rename', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({slot_id:id, name:nn.trim()})});
  lastSlotsSig = '';
  refresh();
}
async function resetSlot(id, mode){
  if(!confirm(dict.confirm_reset || 'Reset this save slot?')) return;
  await fetch('/console/api/slots/reset', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({slot_id:id, mode})});
  lastSlotsSig = '';
  toast(dict.msg_reset_done || 'Reset');
  refresh();
}
async function deleteSlot(id){
  if(!confirm(dict.confirm_delete_slot || 'Delete this save slot?')) return;
  await fetch('/console/api/slots/delete', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({slot_id:id})});
  lastSlotsSig = '';
  toast(dict.msg_slot_deleted || 'Deleted');
  refresh();
}
function triggerSlotImport(id){
  pendingImportSlot = id;
  document.getElementById('impFile').click();
}
async function importSlotFile(inp){
  if(!inp.files.length) return;
  const txt = await inp.files[0].text();
  const url = pendingImportSlot ? ('/console/api/slots/import?slot_id='+encodeURIComponent(pendingImportSlot)) : '/console/api/save/import';
  const r = await fetch(url, {method:'POST', headers:{'Content-Type':'application/json'}, body:txt});
  toast(r.ok ? (dict.msg_import_ok||'Imported') : (dict.msg_import_err||'Error'));
  inp.value=''; lastSlotsSig=''; refresh();
}
async function startDownload(scope){
  const r = await fetch('/console/api/packs/download', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({scope})});
  if(!r.ok){const j=await r.json().catch(()=>({})); toast(j.error||'Download failed'); return;}
  toast('開始下載'); refresh();
}
async function cancelDownload(){
  await fetch('/console/api/packs/cancel', {method:'POST'});
  toast('已取消'); refresh();
}
async function launchGame(){
  const r = await fetch('/console/api/launch', {method:'POST'});
  if(!r.ok){toast('Launch failed'); return;}
  toast('Launching...');
}
refresh();
setInterval(refresh, 1500);
</script>
</body>
</html>
`
