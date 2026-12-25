package offlinecore

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultCommunityTransURL points to the public rolling community zh-TW translation pack release.
	DefaultCommunityTransURL = "https://github.com/hot-YUser/legeclox-translations/releases/download/community-latest/community_zh_tw.lctrans.gz"
)

type Config struct {
	Language            string   `json:"language"`                        // "ja", "zh-TW", "en"
	ConsoleLang         string   `json:"console_lang"`                    // "auto", "zh-TW", "ja", "en", "zh-CN"
	SaveMode            string   `json:"save_mode"`                       // "full_max", "part1_clear", "fresh"
	HideRedDots         bool     `json:"hide_red_dots"`                   // always true in offline console
	ShowAllGachas       bool     `json:"show_all_gachas"`                 // always true in offline console
	UiI18n              bool     `json:"ui_i18n"`                         // default true
	UnlimitedStamina    bool     `json:"unlimited_stamina"`               // always true in offline console
	SkipOpeningMovie    bool     `json:"skip_opening_movie"`              // optional: skip cold-start OP video
	ShowConsoleShortcut bool     `json:"show_console_shortcut"`           // deprecated legacy flag (kept for JSON compat)
	AutoDownload        bool     `json:"auto_download"`                   // on-demand .lcpack fetch
	AssetsBaseURL       string   `json:"assets_base_url,omitempty"`       // override GitHub Release v6.0 base URL
	SocialServerURL     string   `json:"social_server_url,omitempty"`     // optional future private server for Friend/Guild/Chat/Ranking
	RemoteServerURL     string   `json:"remote_server_url,omitempty"`     // optional future full private server URL
	GachaFilterCategory string   `json:"gacha_filter_category,omitempty"` // "", "free", "npick", "select", "pick", "step", "ticket", "sp", "other"
	GachaFilterVersion  string   `json:"gacha_filter_version,omitempty"`  // "", "1.x".."4.x", or exact version e.g. "1.2.0", "4.3.0"
	GachaFilterQuery    string   `json:"gacha_filter_query,omitempty"`    // keyword (pool name / trilingual char name / version / date / ID; space=AND)
	GachaSort           string   `json:"gacha_sort,omitempty"`            // "", "default", "newest", "oldest", "pinned"
	GachaPinnedIDs      []string `json:"gacha_pinned_ids,omitempty"`      // ordered pinned gacha_group_id list
	GachaJumpTargetID   string   `json:"gacha_jump_target_id,omitempty"`  // one-shot jump target set by console, consumed on entering Gacha page
	TranslationMode     string   `json:"translation_mode,omitempty"`      // "", "official", "community", "ai"
	CommunityTransURL   string   `json:"community_trans_url,omitempty"`   // optional remote URL for community_<lang>.lctrans.gz
}

func DefaultConfig(sysLang, sysConsoleLang string) Config {
	gl := normalizeLang(sysLang)
	if gl == "" {
		gl = "ja"
	}
	cl := "auto"
	if norm := normalizeConsoleLang(sysConsoleLang); norm != "" && sysConsoleLang != "" {
		cl = "auto"
	}
	commURL := ""
	if gl == "zh-TW" {
		commURL = DefaultCommunityTransURL
	}
	return Config{
		Language:            gl,
		ConsoleLang:         cl,
		SaveMode:            "full_max",
		HideRedDots:         true,
		ShowAllGachas:       true,
		UiI18n:              true,
		UnlimitedStamina:    true,
		SkipOpeningMovie:    false,
		ShowConsoleShortcut: false,
		AutoDownload:        true,
		CommunityTransURL:   commURL,
	}
}

func normalizeConsoleLang(lang string) string {
	s := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case s == "" || s == "auto":
		return ""
	case strings.HasPrefix(s, "zh-cn") || strings.HasPrefix(s, "zh_cn") || strings.HasPrefix(s, "zh-hans") || s == "cn":
		return "zh-CN"
	case strings.HasPrefix(s, "zh") || s == "tw":
		return "zh-TW"
	case strings.HasPrefix(s, "ja") || s == "jp":
		return "ja"
	case strings.HasPrefix(s, "en"):
		return "en"
	default:
		return ""
	}
}

func normalizeLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "zh-tw", "zh_tw", "tw":
		return "zh-TW"
	case "en":
		return "en"
	case "ja", "jp":
		return "ja"
	default:
		return ""
	}
}

type MasterLangMeta struct {
	GUID    string `json:"guid"`
	ZipFile string `json:"zip_file"`
	Size    int64  `json:"size"`
	MD5     string `json:"md5"`
	Entries int    `json:"entries"`
}

type MasterMeta struct {
	Version   string                    `json:"version"`
	Languages map[string]MasterLangMeta `json:"languages"`
}

type OverlayManifest struct {
	Manifests map[string]struct {
		File    string `json:"file"`
		Size    int64  `json:"size"`
		MD5     string `json:"md5"`
		Swapped int    `json:"swapped"`
		Entries int    `json:"entries"`
	} `json:"manifests"`
	Dgs  map[string][]string          `json:"dgs"`
	Winr map[string]map[string]string `json:"winr"`
}

type RequestLogEntry struct {
	Time   string `json:"time"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

type Options struct {
	Platform       string // "winr" (Windows) or "dgs" (Android)
	Port           int
	CoreDataSource string // directory (with generated/ or core_data.zip) OR path to base.apk / core_data.zip
	AssetsRoot     string // unified writable assets root containing common/, winr/ or dgs/, lcpack_state.json
	ArchiveDir     string // optional legacy read-only $LEGECLO_ARCHIVE_DIR or /sdcard/Download/LegecloOffline
	SaveDir        string // writable save/config directory
	LocalResDir    string // game-local writable resource dir for seeding root manifest ("winr" / "dgs")
	GameExe        string // Windows legeclox_cl.exe path (empty on Android)
	SysGameLang    string // optional system default game language
	SysConsoleLang string // optional system default console language
}

type GameState struct {
	mu          sync.RWMutex
	Platform    string // "winr" or "dgs"
	CoreFS      *CoreDataFS
	BaseDir     string // display/legacy directory root (or zip path)
	AssetsRoot  string // unified .lcpack extract directory
	ArchiveDir  string // legacy read-only archive/shared root
	SaveDir     string // writable save/config directory
	LocalResDir string // writable local resource dir for root manifest
	GameExe        string // path to legeclox_cl.exe (Windows only)
	Port           int
	SysConsoleLang string // OS/device default console locale ("zh-TW", "ja", "en", "zh-CN")
	Cfg            Config
	MasterMeta     MasterMeta
	Overlay        OverlayManifest
	DgsOverlay     map[string]map[string]bool
	UserData       map[string]any // root object matching {"result": { ... }}
	GachaHist      []any
	Catalog        map[string]any
	StatusTables   *StatusTables  // exact JP 5.1.0 progression & status tables
	Era            *EraCatalog    // auto-derived Guild Ex 1-57 schedules, char/equip/amulet versions, 125 events
	GachaIdx       *GachaIndex    // auto-derived 976-pool trilingual + exact-version gacha finder index
	EditorCat      *EditorCatalog // auto-derived trilingual Save Progress Editor catalog
	fullMaxTpl     map[string]any // lazy-cached authoritative full_max_user_data.json result map
	Slots          *SlotsIndex    // multi-slot save manager index
	GachaRatios map[string]any // bundled 92 live-captured official gacha providing ratios
	ActiveBtl           map[string]string // battleId -> questId
	LastBattleWinQID    string            // questId just cleared by battle/win so trailing quest/end does not double-count
	LastClearedQuest    map[string]any    // populated by battle/win for immediate user/update_user_data sync
	PendingAchievements []any
	PendingTrials       []any
	PendingUnlocks      []int
	LogBuf              []RequestLogEntry
	MasterCache map[string][]byte // cacheKey -> raw master_load_{lang}.json bytes
	Packs       *PackManager
	I18n        *TranslationOverlayManager
}

func NewGameState(opts Options) (*GameState, error) {
	if opts.SaveDir == "" {
		return nil, fmt.Errorf("SaveDir is required")
	}
	if err := os.MkdirAll(opts.SaveDir, 0o755); err != nil {
		return nil, err
	}
	plat := strings.ToLower(opts.Platform)
	if plat != "dgs" {
		plat = "winr"
	}
	coreFS, err := OpenCoreData(opts.CoreDataSource)
	if err != nil {
		return nil, fmt.Errorf("open core data %q: %w", opts.CoreDataSource, err)
	}
	assetsRoot := opts.AssetsRoot
	if assetsRoot == "" {
		assetsRoot = opts.ArchiveDir
	}
	localResDir := opts.LocalResDir
	if localResDir == "" && opts.GameExe != "" {
		localResDir = filepath.Join(filepath.Dir(opts.GameExe), "legeclox_cl_Data", "resource")
	}

	sysCL := normalizeConsoleLang(opts.SysConsoleLang)
	if sysCL == "" {
		sysCL = "zh-TW"
	}
	gs := &GameState{
		Platform:       plat,
		CoreFS:         coreFS,
		BaseDir:        coreFS.SourceDesc(),
		AssetsRoot:     assetsRoot,
		ArchiveDir:     opts.ArchiveDir,
		SaveDir:        opts.SaveDir,
		LocalResDir:    localResDir,
		GameExe:        opts.GameExe,
		Port:           opts.Port,
		SysConsoleLang: sysCL,
		Cfg:            DefaultConfig(opts.SysGameLang, opts.SysConsoleLang),
		DgsOverlay:     map[string]map[string]bool{},
		GachaHist:      []any{},
		ActiveBtl:      map[string]string{},
		LogBuf:         make([]RequestLogEntry, 0, 200),
		MasterCache:    map[string][]byte{},
	}

	// Load master_meta.json
	if b, err := coreFS.ReadFile("master", "master_meta.json"); err == nil {
		_ = json.Unmarshal(b, &gs.MasterMeta)
	}

	// Load overlay_manifest.json
	if b, err := coreFS.ReadFile("asset_union", "overlay_manifest.json"); err == nil {
		_ = json.Unmarshal(b, &gs.Overlay)
		for lang, paths := range gs.Overlay.Dgs {
			m := make(map[string]bool, len(paths))
			for _, p := range paths {
				m[p] = true
			}
			gs.DgsOverlay[lang] = m
		}
	}

	// Load game_catalog.json, era_catalog.json & gacha_ratios_bundle.json
	if b, err := coreFS.ReadFile("seed", "game_catalog.json"); err == nil {
		_ = json.Unmarshal(b, &gs.Catalog)
		gs.StatusTables = parseStatusTablesFromCatalog(gs.Catalog)
	}
	if b, err := coreFS.ReadFile("seed", "era_catalog.json"); err == nil {
		var era EraCatalog
		if json.Unmarshal(b, &era) == nil {
			gs.Era = &era
		}
	}
	if b, err := coreFS.ReadFile("seed", "gacha_index.json"); err == nil {
		var gi GachaIndex
		if json.Unmarshal(b, &gi) == nil {
			gi.buildLookup()
			gs.GachaIdx = &gi
		}
	}
	if b, err := coreFS.ReadFile("seed", "editor_catalog.json"); err == nil {
		var ec EditorCatalog
		if json.Unmarshal(b, &ec) == nil {
			ec.buildLookup()
			gs.EditorCat = &ec
		}
	}
	if b, err := coreFS.ReadFile("seed", "gacha_ratios_bundle.json"); err == nil {
		_ = json.Unmarshal(b, &gs.GachaRatios)
	}

	// Load config.json if exists
	cfgPath := filepath.Join(opts.SaveDir, "config.json")
	if b, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(b, &gs.Cfg)
		gs.Cfg.Language = gs.langKey(gs.Cfg.Language)
		var rawCfg map[string]any
		_ = json.Unmarshal(b, &rawCfg)
		if _, hasExplicitCommURL := rawCfg["community_trans_url"]; !hasExplicitCommURL {
			if gs.Cfg.Language == "zh-TW" {
				gs.Cfg.CommunityTransURL = DefaultCommunityTransURL
			} else {
				gs.Cfg.CommunityTransURL = ""
			}
		}
		if gs.Cfg.SaveMode != "fresh" && gs.Cfg.SaveMode != "part1_clear" {
			gs.Cfg.SaveMode = "full_max"
		}
		if gs.Cfg.ConsoleLang == "" {
			gs.Cfg.ConsoleLang = "auto"
		}
		gs.Cfg.HideRedDots = true
		gs.Cfg.ShowAllGachas = true
		gs.Cfg.UnlimitedStamina = true
		gs.Cfg.ShowConsoleShortcut = false
		gs.Cfg.TranslationMode = normalizeTranslationMode(gs.Cfg.TranslationMode)
	} else {
		_ = gs.saveConfigLocked()
	}

	// Initialize multi-slot save system (auto-migrates legacy root save_state.json -> slot_1 losslessly)
	if err := gs.initSlotsLocked(); err != nil {
		_ = coreFS.Close()
		return nil, err
	}

	gs.Packs = NewPackManager(gs)
	gs.I18n = NewTranslationOverlayManager(gs)
	gs.writeHookIniLocked()
	gs.SeedLocalRootManifest()
	return gs, nil
}

func (gs *GameState) Close() error {
	if gs.Packs != nil {
		gs.Packs.CancelDownload()
	}
	if gs.CoreFS != nil {
		return gs.CoreFS.Close()
	}
	return nil
}

// NewHandler returns the unified HTTP router serving Game API, Assets, Master, and Console API/UI.
func (gs *GameState) NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/" || p == "/ui" || p == "/ui/":
			gs.serveConsoleUI(w, r)
		case strings.HasPrefix(p, "/console/api/"):
			gs.handleConsoleAPI(w, r)
		case strings.HasPrefix(p, "/offline/i18n/"):
			gs.handleOfflineI18nAPI(w, r)
		case strings.HasPrefix(p, "/offline/"):
			gs.handleOfflineInGameAPI(w, r)
		case strings.HasPrefix(p, "/v1/") || strings.Contains(p, "/v1/"):
			gs.handleV1(w, r)
		case strings.HasPrefix(p, "/assets/"):
			gs.serveAssets(w, r)
		case strings.HasPrefix(p, "/master/") || strings.HasSuffix(p, ".zip"):
			gs.serveMasterZip(w, r)
		case strings.HasPrefix(p, "/misc/"):
			gs.serveMisc(w, r)
		case strings.HasPrefix(p, "/notification/"):
			gs.serveNotification(w, r)
		case strings.HasPrefix(p, "/graphql"):
			writeJSON(w, 200, map[string]any{"data": map[string]any{}})
		default:
			gs.addLog(r.Method, p, 404)
			http.NotFound(w, r)
		}
	})
	return mux
}

func (gs *GameState) langKey(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "zh-tw", "zh_tw", "tw":
		return "zh-TW"
	case "en":
		return "en"
	default:
		return "ja"
	}
}

func (gs *GameState) langFileSuffix(lang string) string {
	switch gs.langKey(lang) {
	case "zh-TW":
		return "zh_tw"
	case "en":
		return "en"
	default:
		return "ja"
	}
}

func (gs *GameState) resolvedConsoleLangLocked(acceptLang string) string {
	if cl := normalizeConsoleLang(gs.Cfg.ConsoleLang); cl != "" {
		return cl
	}
	if acceptLang != "" {
		for _, tok := range strings.Split(acceptLang, ",") {
			tag := strings.TrimSpace(strings.Split(tok, ";")[0])
			if cl := normalizeConsoleLang(tag); cl != "" {
				return cl
			}
		}
	}
	if gs.SysConsoleLang != "" {
		return gs.SysConsoleLang
	}
	return "zh-TW"
}

func (gs *GameState) loadFullMaxTemplateLocked() (map[string]any, error) {
	if gs.fullMaxTpl != nil {
		return gs.fullMaxTpl, nil
	}
	b, err := gs.CoreFS.ReadFile("seed", "full_max_user_data.json")
	if err != nil {
		return nil, fmt.Errorf("read full_max_user_data.json: %w", err)
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, fmt.Errorf("parse full_max_user_data.json: %w", err)
	}
	res, _ := root["result"].(map[string]any)
	if res == nil {
		res = root
	}
	gs.fullMaxTpl = res
	return res, nil
}

func (gs *GameState) loadSeedLocked(mode string) error {
	seedFile := "full_max_user_data.json"
	if mode == "fresh" || mode == "part1_clear" {
		seedFile = "fresh_start_user_data.json"
	}
	b, err := gs.CoreFS.ReadFile("seed", seedFile)
	if err != nil {
		return fmt.Errorf("read seed %s: %w", seedFile, err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		return fmt.Errorf("parse seed %s: %w", seedFile, err)
	}
	gs.UserData = obj
	if mode == "part1_clear" {
		if err := gs.applyPart1ClearPresetLocked(); err != nil {
			return err
		}
	}
	gs.enforceInfiniteCapsLocked()
	return gs.saveUserDataLocked()
}

func (gs *GameState) saveConfigLocked() error {
	b, err := json.MarshalIndent(gs.Cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(gs.SaveDir, "config.json"), b)
}

func (gs *GameState) saveUserDataLocked() error {
	b, err := json.Marshal(gs.UserData)
	if err != nil {
		return err
	}
	target := gs.activeSlotSavePathLocked()
	_ = os.MkdirAll(filepath.Dir(target), 0o755)
	if err := writeAtomic(target, b); err != nil {
		return err
	}
	if gs.Slots != nil {
		gs.refreshActiveSlotSummaryLocked()
		_ = gs.saveSlotsIndexLocked()
	}
	return nil
}

func (gs *GameState) saveGachaHistLocked() error {
	b, err := json.Marshal(gs.GachaHist)
	if err != nil {
		return err
	}
	target := gs.activeSlotGachaPathLocked()
	_ = os.MkdirAll(filepath.Dir(target), 0o755)
	return writeAtomic(target, b)
}

func (gs *GameState) writeHookIniLocked() {
	if gs.GameExe == "" {
		return
	}
	iniPath := filepath.Join(filepath.Dir(gs.GameExe), "legeclo_offline.ini")
	dataDir := gs.CoreFS.DirRoot()
	if dataDir == "" {
		dataDir = filepath.Dir(gs.GameExe)
	}
	content := fmt.Sprintf(
		"port=%d\nlang=%s\nui_i18n=%d\nhide_red_dots=%d\nskip_opening_movie=%d\nassets_root=%s\narchive_dir=%s\ndata_dir=%s\n",
		gs.Port, gs.langKey(gs.Cfg.Language), boolToInt(gs.Cfg.UiI18n), boolToInt(gs.Cfg.HideRedDots),
		boolToInt(gs.Cfg.SkipOpeningMovie), gs.AssetsRoot, gs.ArchiveDir, dataDir,
	)
	_ = os.WriteFile(iniPath, []byte(content), 0o644)
}

// SeedLocalRootManifest copies the platform root manifest ("winr" or "dgs") once into
// the game's writable local resource directory so read-only shared/archive copies are untouched.
func (gs *GameState) SeedLocalRootManifest() {
	if gs.LocalResDir == "" {
		return
	}
	rootName := gs.Platform // "winr" or "dgs"
	cands := []string{
		filepath.Join(gs.AssetsRoot, rootName, rootName),
	}
	if rootName == "winr" {
		if gs.ArchiveDir != "" {
			cands = append(cands,
				filepath.Join(gs.ArchiveDir, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", "winr"),
				filepath.Join(gs.ArchiveDir, "legeclox_cl_Data", "resource", "winr"),
			)
		}
	} else {
		if gs.ArchiveDir != "" {
			cands = append(cands,
				filepath.Join(gs.ArchiveDir, "jp_dgs", "dgs"),
				filepath.Join(gs.ArchiveDir, "android_jp_dmm", "data", "dgs"),
				filepath.Join(gs.ArchiveDir, "data", "dgs"),
			)
		}
	}
	dst := filepath.Join(gs.LocalResDir, rootName)
	for _, src := range cands {
		if src == "" {
			continue
		}
		stSrc, err := os.Stat(src)
		if err != nil || stSrc.IsDir() || stSrc.Size() == 0 {
			continue
		}
		if stDst, err2 := os.Stat(dst); err2 == nil && stDst.Size() == stSrc.Size() {
			return
		}
		_ = os.MkdirAll(gs.LocalResDir, 0o755)
		if raw, err3 := os.ReadFile(src); err3 == nil {
			_ = os.WriteFile(dst, raw, 0o644)
			return
		}
	}
}

func (gs *GameState) hasLegacyBaseAssets() bool {
	if gs.Platform == "dgs" {
		for _, p := range []string{
			filepath.Join(gs.ArchiveDir, "jp_dgs", "dgs"),
			filepath.Join(gs.ArchiveDir, "android_jp_dmm", "data", "dgs"),
			filepath.Join(gs.ArchiveDir, "data", "dgs"),
		} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
				return true
			}
		}
		return false
	}
	for _, p := range []string{
		filepath.Join(gs.ArchiveDir, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", "characters"),
		filepath.Join(gs.ArchiveDir, "legeclox_cl_Data", "resource", "characters"),
	} {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

func (gs *GameState) hasUnifiedBaseAssets() bool {
	if gs.AssetsRoot == "" {
		return false
	}
	rootFile := filepath.Join(gs.AssetsRoot, gs.Platform, gs.Platform)
	if st, err := os.Stat(rootFile); err == nil && !st.IsDir() && st.Size() > 0 {
		return true
	}
	return false
}

func (gs *GameState) IsBaseAssetsReady() bool {
	return gs.hasUnifiedBaseAssets() || gs.hasLegacyBaseAssets()
}

func (gs *GameState) hasOverlayDir(lang string) bool {
	sub := "tw_overlay"
	if lang == "en" {
		sub = "en_overlay"
	}
	cands := []string{
		filepath.Join(gs.AssetsRoot, gs.Platform, sub),
		filepath.Join(gs.ArchiveDir, sub),
	}
	if gs.Platform == "winr" {
		if dir := gs.CoreFS.DirRoot(); dir != "" {
			cands = append(cands, filepath.Join(dir, "generated", "winr_overlay", sub))
		}
	} else {
		if dir := gs.CoreFS.DirRoot(); dir != "" {
			cands = append(cands, filepath.Join(dir, "generated", "dgs_overlay", sub))
		}
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

func (gs *GameState) addLog(method, path string, status int) {
	gs.mu.Lock()
	defer gs.mu.Unlock()
	if len(gs.LogBuf) >= 200 {
		gs.LogBuf = gs.LogBuf[1:]
	}
	gs.LogBuf = append(gs.LogBuf, RequestLogEntry{
		Time:   time.Now().Format("15:04:05"),
		Method: method,
		Path:   path,
		Status: status,
	})
}

func (gs *GameState) resultMapLocked() map[string]any {
	res, _ := gs.UserData["result"].(map[string]any)
	if res == nil {
		res = map[string]any{}
		gs.UserData["result"] = res
	}
	return res
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (gs *GameState) getMasterLoadBytes(lang string) ([]byte, error) {
	k := gs.langKey(lang)
	gs.mu.RLock()
	hideDots := gs.Cfg.HideRedDots
	showAll := gs.Cfg.ShowAllGachas
	cfgMode := gs.Cfg.TranslationMode
	mgr := gs.I18n
	gs.mu.RUnlock()

	effMode := "official"
	overlayHash := ""
	var gachaOv map[string]resolvedGachaEntry
	var charNames map[string]ResolvedCell
	if mgr != nil && k != "ja" {
		effMode, overlayHash, gachaOv, charNames = mgr.resolveMasterLoadOverrides(k, cfgMode)
	}

	cacheKey := fmt.Sprintf("%s|%s|%s|%v|%v", k, effMode, overlayHash, hideDots, showAll)
	gs.mu.RLock()
	cached, ok := gs.MasterCache[cacheKey]
	gs.mu.RUnlock()
	if ok {
		return cached, nil
	}
	b, err := gs.CoreFS.ReadFile("seed", "master_load_"+gs.langFileSuffix(k)+".json")
	if err != nil {
		return nil, err
	}
	needsOverlay := mgr != nil && (len(gachaOv) > 0 || len(charNames) > 0)
	if hideDots || !showAll || needsOverlay {
		var root map[string]any
		if err2 := json.Unmarshal(b, &root); err2 == nil {
			if res, ok := root["result"].(map[string]any); ok {
				if mg, ok := res["master_gacha"].(map[string]any); ok {
					if ggs, ok := mg["gacha_group"].([]any); ok {
						if hideDots {
							for _, it := range ggs {
								if m, ok := it.(map[string]any); ok {
									m["is_free"] = false
								}
							}
						}
						if !showAll && len(ggs) > 25 {
							mg["gacha_group"] = ggs[:25]
						}
					}
				}
			}
			if needsOverlay {
				mgr.applyMasterLoadOverlayToRoot(root, gachaOv, charNames)
			}
			if nb, err3 := json.Marshal(root); err3 == nil {
				b = nb
			}
		}
	}
	gs.mu.Lock()
	gs.MasterCache[cacheKey] = b
	gs.mu.Unlock()
	return b, nil
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
