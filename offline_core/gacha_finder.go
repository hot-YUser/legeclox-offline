package offlinecore

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type GachaCharNames struct {
	Ja string `json:"ja"`
	TW string `json:"tw"`
	EN string `json:"en"`
}

type GachaVersionEntry struct {
	V string `json:"v"`
	C int    `json:"c"`
}

type GachaIndexPool struct {
	ID        string   `json:"id"`
	Order     int      `json:"order"`
	StartDate string   `json:"start_date"`
	Version   string   `json:"version"`
	VerNum    int      `json:"ver_num"`
	Major     int      `json:"major"`
	Cat       string   `json:"cat"`
	NameJa    string   `json:"name_ja"`
	NameTW    string   `json:"name_tw"`
	NameEN    string   `json:"name_en"`
	CharIDs   []string `json:"char_ids"`

	idx        int
	searchBlob string
}

type GachaIndex struct {
	Chars    map[string]GachaCharNames `json:"chars"`
	Versions []GachaVersionEntry       `json:"versions"`
	Pools    []GachaIndexPool          `json:"pools"`

	byID         map[string]*GachaIndexPool
	jaAliasesTW  map[string][]string // ja char name -> sorted unique non-kana official TW names
	jaAliasesEN  map[string][]string // ja char name -> sorted unique non-kana official EN names
	jaOfficialEN map[string]string   // ja char name -> canonical non-kana official EN name (prefer != ja)
}

type gachaOverlayCacheKey struct {
	cfgMode      string
	twDispHash   string
	twSearchHash string
	enDispHash   string
	enSearchHash string
}

// gachaOverlayView is an immutable cached projection of GachaIndex with active
// TranslationOverlayManager overrides applied for both display and trilingual search.
type gachaOverlayView struct {
	gi           *GachaIndex
	key          gachaOverlayCacheKey
	searchBlobs  []string                  // indexed by pool.idx
	dispNameTW   []string                  // indexed by pool.idx
	dispNameEN   []string                  // indexed by pool.idx
	dispCharTW   map[string]string         // charID -> effective display TW name
	dispCharEN   map[string]string         // charID -> effective display EN name
	catalogPools []GachaIndexPool          // immutable snapshot for /console/api/gacha/catalog
	catalogChars map[string]GachaCharNames // immutable snapshot for /console/api/gacha/catalog
}

var (
	reExactVerToken = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
	reMajorVerToken = regexp.MustCompile(`^v?[1-4]\.x$`)
	reTwoPartVer    = regexp.MustCompile(`^\d+\.\d+$`)
)

func gachaCatAliases(cat string) string {
	switch cat {
	case "free":
		return "free 無料 免費 免费"
	case "npick":
		return "npick 新キャラ 新角色 新角 new"
	case "select":
		return "select 選べる 自選 自选"
	case "pick":
		return "pick 復刻 复刻 精選 精选 pickup"
	case "step":
		return "step ステップ 階梯 阶梯"
	case "ticket":
		return "ticket チケット 票券 轉蛋券 转蛋券"
	case "sp":
		return "sp 特殊 特別 特别 限定 special"
	case "other":
		return "other 常駐 常驻 プレミアム 高級 高级 premium"
	default:
		return cat
	}
}

func isSearchDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 0xFF10 && r <= 0xFF19)
}

// normalizeSearchText folds ASCII uppercase, full-width ASCII/space, middle dots,
// and non-numeric full-width periods into lowercase half-width searchable text.
func normalizeSearchText(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range runes {
		switch {
		case r == 0x3000 || r == 0x30FB || r == 0x2027 || r == 0x00B7:
			b.WriteByte(' ')
		case r == 0xFF0E:
			if i > 0 && i+1 < len(runes) && isSearchDigit(runes[i-1]) && isSearchDigit(runes[i+1]) {
				b.WriteByte('.')
			} else {
				b.WriteByte(' ')
			}
		case r >= 0xFF01 && r <= 0xFF5E:
			r = r - 0xFEE0
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func normalizeGachaCat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "free", "npick", "select", "pick", "step", "ticket", "sp", "other":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return ""
	}
}

func normalizeGachaSort(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "default", "newest", "oldest", "pinned":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "newest"
	}
}

func normalizeGachaVer(s string) string {
	v := normalizeSearchText(s)
	v = strings.TrimPrefix(v, "v")
	if v == "" || v == "all" {
		return ""
	}
	return v
}

func (gi *GachaIndex) buildLookup() {
	if gi == nil {
		return
	}

	// Build cross-character alias tables keyed by Japanese character name so post-4.3
	// alternate outfits inherit non-kana official TW/EN names for search and EN fallback.
	charIDs := make([]string, 0, len(gi.Chars))
	for cid := range gi.Chars {
		charIDs = append(charIDs, cid)
	}
	sort.Strings(charIDs)

	twSet := make(map[string]map[string]struct{})
	enSet := make(map[string]map[string]struct{})
	for _, cid := range charIDs {
		cn := gi.Chars[cid]
		ja := strings.TrimSpace(cn.Ja)
		if ja == "" {
			continue
		}
		if tw := strings.TrimSpace(cn.TW); tw != "" && !hasStrictKana(tw) {
			if twSet[ja] == nil {
				twSet[ja] = make(map[string]struct{})
			}
			twSet[ja][tw] = struct{}{}
		}
		if en := strings.TrimSpace(cn.EN); en != "" && !hasStrictKana(en) {
			if enSet[ja] == nil {
				enSet[ja] = make(map[string]struct{})
			}
			enSet[ja][en] = struct{}{}
		}
	}

	gi.jaAliasesTW = make(map[string][]string, len(twSet))
	for ja, m := range twSet {
		list := make([]string, 0, len(m))
		for v := range m {
			list = append(list, v)
		}
		sort.Strings(list)
		gi.jaAliasesTW[ja] = list
	}
	gi.jaAliasesEN = make(map[string][]string, len(enSet))
	gi.jaOfficialEN = make(map[string]string, len(enSet))
	for ja, m := range enSet {
		list := make([]string, 0, len(m))
		for v := range m {
			list = append(list, v)
		}
		sort.Strings(list)
		gi.jaAliasesEN[ja] = list
		picked := ""
		for _, v := range list {
			if v != ja {
				picked = v
				break
			}
		}
		if picked == "" && len(list) > 0 {
			picked = list[0]
		}
		if picked != "" {
			gi.jaOfficialEN[ja] = picked
		}
	}

	gi.byID = make(map[string]*GachaIndexPool, len(gi.Pools))
	for i := range gi.Pools {
		p := &gi.Pools[i]
		p.idx = i
		gi.byID[p.ID] = p
		var sb strings.Builder
		sb.WriteString(p.ID)
		sb.WriteByte(' ')
		sb.WriteString(p.Version)
		sb.WriteByte(' ')
		sb.WriteString(p.StartDate)
		sb.WriteByte(' ')
		sb.WriteString(gachaCatAliases(p.Cat))
		sb.WriteByte(' ')
		sb.WriteString(p.NameJa)
		sb.WriteByte(' ')
		sb.WriteString(p.NameTW)
		sb.WriteByte(' ')
		sb.WriteString(p.NameEN)
		for _, cid := range p.CharIDs {
			if cn, ok := gi.Chars[cid]; ok {
				sb.WriteByte(' ')
				sb.WriteString(cn.Ja)
				sb.WriteByte(' ')
				sb.WriteString(cn.TW)
				sb.WriteByte(' ')
				sb.WriteString(cn.EN)
				if ja := strings.TrimSpace(cn.Ja); ja != "" {
					for _, alias := range gi.jaAliasesTW[ja] {
						sb.WriteByte(' ')
						sb.WriteString(alias)
					}
					for _, alias := range gi.jaAliasesEN[ja] {
						sb.WriteByte(' ')
						sb.WriteString(alias)
					}
				}
			}
		}
		p.searchBlob = normalizeSearchText(sb.String())
	}
}

func buildGachaOverlayView(
	gi *GachaIndex,
	key gachaOverlayCacheKey,
	twDispGacha map[string]resolvedGachaEntry,
	twDispChars map[string]ResolvedCell,
	twSearchGacha map[string]resolvedGachaEntry,
	twSearchChars map[string]ResolvedCell,
	enDispGacha map[string]resolvedGachaEntry,
	enDispChars map[string]ResolvedCell,
	enSearchGacha map[string]resolvedGachaEntry,
	enSearchChars map[string]ResolvedCell,
) *gachaOverlayView {
	dispCharTW := make(map[string]string, len(gi.Chars))
	dispCharEN := make(map[string]string, len(gi.Chars))
	catalogChars := make(map[string]GachaCharNames, len(gi.Chars))

	for cid, cn := range gi.Chars {
		tw := cn.TW
		if cell, ok := twDispChars[cid]; ok && strings.TrimSpace(cell.Value) != "" {
			tw = cell.Value
		}
		en := cn.EN
		if cell, ok := enDispChars[cid]; ok && strings.TrimSpace(cell.Value) != "" {
			en = cell.Value
		}
		if ja := strings.TrimSpace(cn.Ja); ja != "" {
			if fbEN := gi.jaOfficialEN[ja]; fbEN != "" {
				if en == "" || hasStrictKana(en) || (en == ja && fbEN != ja) {
					en = fbEN
				}
			}
		}
		dispCharTW[cid] = tw
		dispCharEN[cid] = en
		catalogChars[cid] = GachaCharNames{
			Ja: cn.Ja,
			TW: tw,
			EN: en,
		}
	}

	n := len(gi.Pools)
	searchBlobs := make([]string, n)
	dispNameTW := make([]string, n)
	dispNameEN := make([]string, n)
	catalogPools := make([]GachaIndexPool, n)
	hasExtraENDisp := key.enDispHash != key.enSearchHash

	for i := range gi.Pools {
		p := &gi.Pools[i]

		nameTW := p.NameTW
		if ov, ok := twDispGacha[p.ID]; ok && strings.TrimSpace(ov.name.val) != "" {
			nameTW = ov.name.val
		}
		nameEN := p.NameEN
		if ov, ok := enDispGacha[p.ID]; ok && strings.TrimSpace(ov.name.val) != "" {
			nameEN = ov.name.val
		}
		dispNameTW[i] = nameTW
		dispNameEN[i] = nameEN

		cp := *p
		cp.NameTW = nameTW
		cp.NameEN = nameEN
		catalogPools[i] = cp

		var extra strings.Builder
		appendExtra := func(s string) {
			if s == "" {
				return
			}
			extra.WriteByte(' ')
			extra.WriteString(s)
		}
		if ov, ok := twSearchGacha[p.ID]; ok {
			appendExtra(ov.name.val)
			appendExtra(ov.tabName.val)
		}
		if ov, ok := enSearchGacha[p.ID]; ok {
			appendExtra(ov.name.val)
			appendExtra(ov.tabName.val)
		}
		if hasExtraENDisp {
			if ov, ok := enDispGacha[p.ID]; ok {
				appendExtra(ov.name.val)
				appendExtra(ov.tabName.val)
			}
		}
		for _, cid := range p.CharIDs {
			if cell, ok := twSearchChars[cid]; ok {
				appendExtra(cell.Value)
			}
			if cell, ok := enSearchChars[cid]; ok {
				appendExtra(cell.Value)
			}
			if hasExtraENDisp {
				if cell, ok := enDispChars[cid]; ok {
					appendExtra(cell.Value)
				}
			}
		}

		if extra.Len() == 0 {
			searchBlobs[i] = p.searchBlob
		} else if normExtra := normalizeSearchText(extra.String()); normExtra != "" {
			searchBlobs[i] = p.searchBlob + " " + normExtra
		} else {
			searchBlobs[i] = p.searchBlob
		}
	}

	return &gachaOverlayView{
		gi:           gi,
		key:          key,
		searchBlobs:  searchBlobs,
		dispNameTW:   dispNameTW,
		dispNameEN:   dispNameEN,
		dispCharTW:   dispCharTW,
		dispCharEN:   dispCharEN,
		catalogPools: catalogPools,
		catalogChars: catalogChars,
	}
}

// getGachaOverlayView resolves and caches an immutable overlay view for GachaIdx.
// Lock ordering: NEVER call while holding gs.mu (calls gs.I18n.resolveMasterLoadOverrides).
func (gs *GameState) getGachaOverlayView() *gachaOverlayView {
	gs.mu.RLock()
	gi := gs.GachaIdx
	cfgMode := gs.Cfg.TranslationMode
	mgr := gs.I18n
	gs.mu.RUnlock()

	if gi == nil {
		return nil
	}

	normMode := normalizeTranslationMode(cfgMode)
	var (
		twDispHash, twSearchHash, enDispHash, enSearchHash string
		twDispGacha, twSearchGacha                         map[string]resolvedGachaEntry
		twDispChars, twSearchChars                         map[string]ResolvedCell
		enDispGacha, enSearchGacha                         map[string]resolvedGachaEntry
		enDispChars, enSearchChars                         map[string]ResolvedCell
	)

	if mgr != nil {
		_, twSearchHash, twSearchGacha, twSearchChars = mgr.resolveMasterLoadOverrides("zh-TW", "ai")
		if normMode == "ai" {
			twDispHash, twDispGacha, twDispChars = twSearchHash, twSearchGacha, twSearchChars
		} else {
			_, twDispHash, twDispGacha, twDispChars = mgr.resolveMasterLoadOverrides("zh-TW", cfgMode)
		}

		_, enSearchHash, enSearchGacha, enSearchChars = mgr.resolveMasterLoadOverrides("en", "community")
		if normMode == "community" {
			enDispHash, enDispGacha, enDispChars = enSearchHash, enSearchGacha, enSearchChars
		} else {
			_, enDispHash, enDispGacha, enDispChars = mgr.resolveMasterLoadOverrides("en", cfgMode)
		}
	}

	key := gachaOverlayCacheKey{
		cfgMode:      normMode,
		twDispHash:   twDispHash,
		twSearchHash: twSearchHash,
		enDispHash:   enDispHash,
		enSearchHash: enSearchHash,
	}

	gs.gachaOverlayMu.RLock()
	cached := gs.gachaOverlayView
	gs.gachaOverlayMu.RUnlock()
	if cached != nil && cached.gi == gi && cached.key == key {
		return cached
	}

	view := buildGachaOverlayView(
		gi, key,
		twDispGacha, twDispChars,
		twSearchGacha, twSearchChars,
		enDispGacha, enDispChars,
		enSearchGacha, enSearchChars,
	)

	gs.gachaOverlayMu.Lock()
	gs.gachaOverlayView = view
	gs.gachaOverlayMu.Unlock()
	return view
}

func (v *gachaOverlayView) searchBlobFor(p *GachaIndexPool) string {
	if p == nil {
		return ""
	}
	if v != nil && p.idx >= 0 && p.idx < len(v.searchBlobs) {
		return v.searchBlobs[p.idx]
	}
	return p.searchBlob
}

func (v *gachaOverlayView) poolNameForLang(p *GachaIndexPool, lang string) string {
	if p == nil {
		return ""
	}
	if v != nil && p.idx >= 0 && p.idx < len(v.dispNameTW) {
		switch normalizeLang(lang) {
		case "zh-TW":
			if s := v.dispNameTW[p.idx]; s != "" {
				return s
			}
		case "en":
			if s := v.dispNameEN[p.idx]; s != "" {
				return s
			}
		default:
			if p.NameJa != "" {
				return p.NameJa
			}
		}
	}
	return p.nameForLang(lang)
}

func (v *gachaOverlayView) charSummaryForLang(gi *GachaIndex, p *GachaIndexPool, lang string, maxChars int) string {
	if gi == nil || p == nil || len(p.CharIDs) == 0 || maxChars <= 0 {
		return ""
	}
	nk := normalizeLang(lang)
	parts := make([]string, 0, maxChars)
	seen := map[string]bool{}
	for _, cid := range p.CharIDs {
		cn, ok := gi.Chars[cid]
		if !ok {
			continue
		}
		nm := cn.Ja
		switch nk {
		case "zh-TW":
			if v != nil {
				if s := v.dispCharTW[cid]; s != "" {
					nm = s
				}
			} else if cn.TW != "" {
				nm = cn.TW
			}
		case "en":
			if v != nil {
				if s := v.dispCharEN[cid]; s != "" {
					nm = s
				}
			} else if cn.EN != "" {
				nm = cn.EN
			}
		}
		if nm == "" || seen[nm] {
			continue
		}
		seen[nm] = true
		parts = append(parts, nm)
		if len(parts) >= maxChars {
			break
		}
	}
	return strings.Join(parts, " / ")
}

func matchGachaVersion(p *GachaIndexPool, verFilter string) bool {
	vf := normalizeGachaVer(verFilter)
	if vf == "" {
		return true
	}
	if len(vf) == 3 && vf[0] >= '1' && vf[0] <= '4' && vf[1] == '.' && vf[2] == 'x' {
		return p.Major == int(vf[0]-'0')
	}
	if reExactVerToken.MatchString(vf) {
		return p.Version == vf
	}
	if reTwoPartVer.MatchString(vf) {
		return p.Version == vf || strings.HasPrefix(p.Version, vf+".")
	}
	return strings.Contains(p.Version, vf)
}

func matchGachaQuery(p *GachaIndexPool, view *gachaOverlayView, rawQuery string) bool {
	nq := normalizeSearchText(rawQuery)
	if nq == "" {
		return true
	}
	blob := view.searchBlobFor(p)
	tokens := strings.Fields(nq)
	for _, tok := range tokens {
		if reExactVerToken.MatchString(tok) || reMajorVerToken.MatchString(tok) {
			if !matchGachaVersion(p, tok) {
				return false
			}
			continue
		}
		if !strings.Contains(blob, tok) {
			return false
		}
	}
	return true
}

func (p *GachaIndexPool) nameForLang(lang string) string {
	switch normalizeLang(lang) {
	case "zh-TW":
		if p.NameTW != "" {
			return p.NameTW
		}
	case "en":
		if p.NameEN != "" {
			return p.NameEN
		}
	default:
		if p.NameJa != "" {
			return p.NameJa
		}
	}
	if p.NameJa != "" {
		return p.NameJa
	}
	return p.ID
}

func (gi *GachaIndex) charSummaryForLang(p *GachaIndexPool, lang string, maxChars int) string {
	if gi == nil || len(p.CharIDs) == 0 || maxChars <= 0 {
		return ""
	}
	nk := normalizeLang(lang)
	parts := make([]string, 0, maxChars)
	seen := map[string]bool{}
	for _, cid := range p.CharIDs {
		cn, ok := gi.Chars[cid]
		if !ok {
			continue
		}
		nm := cn.Ja
		if nk == "zh-TW" && cn.TW != "" {
			nm = cn.TW
		} else if nk == "en" && cn.EN != "" {
			nm = cn.EN
		}
		if nm == "" || seen[nm] {
			continue
		}
		seen[nm] = true
		parts = append(parts, nm)
		if len(parts) >= maxChars {
			break
		}
	}
	return strings.Join(parts, " / ")
}

func (gs *GameState) sanitizePinnedIDsLocked(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if gs.GachaIdx != nil && gs.GachaIdx.byID != nil {
			if _, ok := gs.GachaIdx.byID[id]; !ok {
				continue
			}
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (gs *GameState) queryGachaPoolsLocked(view *gachaOverlayView, cat, ver, sortMode, query string) []*GachaIndexPool {
	if gs.GachaIdx == nil || len(gs.GachaIdx.Pools) == 0 {
		return nil
	}
	cat = normalizeGachaCat(cat)
	ver = normalizeGachaVer(ver)
	sortMode = normalizeGachaSort(sortMode)

	pinRank := make(map[string]int, len(gs.Cfg.GachaPinnedIDs))
	for i, pid := range gs.Cfg.GachaPinnedIDs {
		if _, exists := pinRank[pid]; !exists {
			pinRank[pid] = i + 1
		}
	}

	matched := make([]*GachaIndexPool, 0, len(gs.GachaIdx.Pools))
	for i := range gs.GachaIdx.Pools {
		p := &gs.GachaIdx.Pools[i]
		if sortMode == "pinned" && pinRank[p.ID] == 0 {
			continue
		}
		if cat != "" && p.Cat != cat {
			continue
		}
		if ver != "" && !matchGachaVersion(p, ver) {
			continue
		}
		if query != "" && !matchGachaQuery(p, view, query) {
			continue
		}
		matched = append(matched, p)
	}

	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		pa, pb := pinRank[a.ID], pinRank[b.ID]
		if pa != pb {
			if pa > 0 && pb == 0 {
				return true
			}
			if pa == 0 && pb > 0 {
				return false
			}
			return pa < pb
		}
		switch sortMode {
		case "newest":
			if a.VerNum != b.VerNum {
				return a.VerNum > b.VerNum
			}
			if a.StartDate != b.StartDate {
				return a.StartDate > b.StartDate
			}
			if a.Order != b.Order {
				return a.Order > b.Order
			}
			return a.ID < b.ID
		case "oldest":
			if a.VerNum != b.VerNum {
				return a.VerNum < b.VerNum
			}
			if a.StartDate != b.StartDate {
				return a.StartDate < b.StartDate
			}
			if a.Order != b.Order {
				return a.Order > b.Order
			}
			return a.ID < b.ID
		default:
			if a.Order != b.Order {
				return a.Order > b.Order
			}
			return a.ID < b.ID
		}
	})
	return matched
}

// hasAnyGachaPoolLocked checks whether at least one pool matches the filter
// with zero slice allocation, zero sorting, and early exit on the first hit.
func (gs *GameState) hasAnyGachaPoolLocked(view *gachaOverlayView, cat, ver, sortMode, query string) bool {
	if gs.GachaIdx == nil || len(gs.GachaIdx.Pools) == 0 {
		return false
	}
	cat = normalizeGachaCat(cat)
	ver = normalizeGachaVer(ver)
	sortMode = normalizeGachaSort(sortMode)

	var pinSet map[string]bool
	if sortMode == "pinned" {
		if len(gs.Cfg.GachaPinnedIDs) == 0 {
			return false
		}
		pinSet = make(map[string]bool, len(gs.Cfg.GachaPinnedIDs))
		for _, pid := range gs.Cfg.GachaPinnedIDs {
			pinSet[pid] = true
		}
	}

	for i := range gs.GachaIdx.Pools {
		p := &gs.GachaIdx.Pools[i]
		if sortMode == "pinned" && !pinSet[p.ID] {
			continue
		}
		if cat != "" && p.Cat != cat {
			continue
		}
		if ver != "" && !matchGachaVersion(p, ver) {
			continue
		}
		if query != "" && !matchGachaQuery(p, view, query) {
			continue
		}
		return true
	}
	return false
}

// activeGachaOrderLocked computes the ordered active pool ID list based on persisted gs.Cfg,
// guaranteeing a non-empty list (falling back to unfiltered pools if filters match 0 pools)
// and ensuring any pending console jump_target is present in the active list.
func (gs *GameState) activeGachaOrderLocked(view *gachaOverlayView, ensureJumpID string) (activeIDs []string, isFiltered bool, fallbackUnfiltered bool) {
	if gs.GachaIdx == nil || len(gs.GachaIdx.Pools) == 0 {
		return []string{}, false, false
	}
	cat := normalizeGachaCat(gs.Cfg.GachaFilterCategory)
	ver := normalizeGachaVer(gs.Cfg.GachaFilterVersion)
	q := strings.TrimSpace(gs.Cfg.GachaFilterQuery)
	sortMode := normalizeGachaSort(gs.Cfg.GachaSort)

	isFiltered = cat != "" || ver != "" || q != "" || sortMode == "pinned"
	pools := gs.queryGachaPoolsLocked(view, cat, ver, sortMode, q)
	if len(pools) == 0 && isFiltered {
		fallbackUnfiltered = true
		fbSort := sortMode
		if fbSort == "pinned" {
			fbSort = "newest"
		}
		pools = gs.queryGachaPoolsLocked(view, "", "", fbSort, "")
		isFiltered = false
	}

	activeIDs = make([]string, 0, len(pools)+1)
	hasJump := ensureJumpID == ""
	for _, p := range pools {
		activeIDs = append(activeIDs, p.ID)
		if p.ID == ensureJumpID {
			hasJump = true
		}
	}
	if !hasJump && gs.GachaIdx.byID != nil {
		if _, ok := gs.GachaIdx.byID[ensureJumpID]; ok {
			activeIDs = append([]string{ensureJumpID}, activeIDs...)
		}
	}
	return activeIDs, isFiltered, fallbackUnfiltered
}

func (gs *GameState) handleOfflineGachaAPI(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/offline/gacha/state":
		qv := r.URL.Query()
		syncMode := qv.Get("sync") == "1" || qv.Get("sync") == "true"
		liteMode := qv.Get("lite") == "1" || qv.Get("lite") == "true"
		consumeJump := qv.Get("consume_jump") == "1" || qv.Get("consume_jump") == "true"

		page := 1
		if pVal, err := strconv.Atoi(qv.Get("page")); err == nil && pVal >= 1 {
			page = pVal
		}
		limit := 10
		if lVal, err := strconv.Atoi(qv.Get("limit")); err == nil && lVal >= 1 && lVal <= 50 {
			limit = lVal
		}

		shouldConsume := !liteMode && consumeJump
		var cfgSnap Config
		var cfgSeq uint64
		needCfgWrite := false

		// Resolve translation overlay view BEFORE acquiring gs.mu (lock ordering rule).
		view := gs.getGachaOverlayView()

		if shouldConsume {
			gs.mu.Lock()
		} else {
			gs.mu.RLock()
		}
		lang := gs.langKey(gs.Cfg.Language)
		savedCat := normalizeGachaCat(gs.Cfg.GachaFilterCategory)
		savedVer := normalizeGachaVer(gs.Cfg.GachaFilterVersion)
		savedSort := normalizeGachaSort(gs.Cfg.GachaSort)
		savedQ := strings.TrimSpace(gs.Cfg.GachaFilterQuery)

		var cat, ver, sortMode, q string
		if syncMode {
			cat, ver, sortMode, q = savedCat, savedVer, savedSort, savedQ
		} else {
			cat = normalizeGachaCat(qv.Get("cat"))
			ver = normalizeGachaVer(qv.Get("ver"))
			sortMode = normalizeGachaSort(qv.Get("sort"))
			q = strings.TrimSpace(qv.Get("q"))
		}

		jumpTarget := strings.TrimSpace(gs.Cfg.GachaJumpTargetID)
		if shouldConsume && jumpTarget != "" {
			gs.Cfg.GachaJumpTargetID = ""
			gs.bumpGachaGenLocked()
			cfgSnap, cfgSeq = gs.snapshotConfigForSaveLocked()
			needCfgWrite = true
		}
		gachaGen := gs.GachaGen

		pinnedCopy := make([]string, len(gs.Cfg.GachaPinnedIDs))
		copy(pinnedCopy, gs.Cfg.GachaPinnedIDs)

		totalAll := 0
		var versions []GachaVersionEntry
		if gs.GachaIdx != nil {
			totalAll = len(gs.GachaIdx.Pools)
			versions = gs.GachaIdx.Versions
		}

		var total, pages int
		var items []map[string]any
		var activeIDs []string
		var isFiltered, fallbackUnfiltered bool

		if liteMode && syncMode {
			// Background sync signature poll: skip 976-pool sort and charSummaryForLang,
			// while keeping is_filtered / fallback_unfiltered 100% consistent with full mode.
			rawFiltered := savedCat != "" || savedVer != "" || savedQ != "" || savedSort == "pinned"
			if rawFiltered {
				if gs.hasAnyGachaPoolLocked(view, savedCat, savedVer, savedSort, savedQ) {
					isFiltered = true
				} else {
					isFiltered = false
					fallbackUnfiltered = totalAll > 0
				}
			}
			if !rawFiltered || fallbackUnfiltered {
				total = totalAll
			}
			pages = 1
			items = []map[string]any{}
		} else {
			pinSet := make(map[string]bool, len(pinnedCopy))
			for _, pid := range pinnedCopy {
				pinSet[pid] = true
			}
			matched := gs.queryGachaPoolsLocked(view, cat, ver, sortMode, q)
			total = len(matched)
			pages = 1
			if total > 0 {
				pages = (total + limit - 1) / limit
			}
			if page > pages {
				page = pages
			}
			startIdx := (page - 1) * limit
			endIdx := startIdx + limit
			if endIdx > total {
				endIdx = total
			}
			items = make([]map[string]any, 0, maxInt(0, endIdx-startIdx))
			for i := startIdx; i < endIdx; i++ {
				p := matched[i]
				items = append(items, map[string]any{
					"id":     p.ID,
					"ver":    p.Version,
					"cat":    p.Cat,
					"pinned": pinSet[p.ID],
					"name":   view.poolNameForLang(p, lang),
					"chars":  view.charSummaryForLang(gs.GachaIdx, p, lang, 2),
				})
			}

			if !liteMode {
				activeIDs, isFiltered, fallbackUnfiltered = gs.activeGachaOrderLocked(view, jumpTarget)
			} else {
				rawFiltered := savedCat != "" || savedVer != "" || savedQ != "" || savedSort == "pinned"
				if rawFiltered {
					if gs.hasAnyGachaPoolLocked(view, savedCat, savedVer, savedSort, savedQ) {
						isFiltered = true
					} else {
						isFiltered = false
						fallbackUnfiltered = totalAll > 0
					}
				}
			}
		}

		if shouldConsume {
			gs.mu.Unlock()
		} else {
			gs.mu.RUnlock()
		}

		if needCfgWrite {
			_ = gs.writeConfigSnapshot(cfgSnap, cfgSeq)
		}

		resp := map[string]any{
			"lang":                lang,
			"gacha_gen":           gachaGen,
			"total_all":           totalAll,
			"total":               total,
			"page":                page,
			"pages":               pages,
			"limit":               limit,
			"cat":                 cat,
			"ver":                 ver,
			"sort":                sortMode,
			"q":                   q,
			"saved_cat":           savedCat,
			"saved_ver":           savedVer,
			"saved_sort":          savedSort,
			"saved_q":             savedQ,
			"pinned_ids":          pinnedCopy,
			"pinned_count":        len(pinnedCopy),
			"is_filtered":         isFiltered,
			"fallback_unfiltered": fallbackUnfiltered,
			"jump_target":         jumpTarget,
			"items":               items,
		}
		if !liteMode {
			resp["active_ids"] = activeIDs
			resp["active_count"] = len(activeIDs)
			resp["versions"] = versions
		}
		writeJSON(w, 200, resp)

	case "/offline/gacha/apply":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			Cat   string `json:"cat"`
			Ver   string `json:"ver"`
			Sort  string `json:"sort"`
			Q     string `json:"q"`
			Reset bool   `json:"reset"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		view := gs.getGachaOverlayView()

		gs.mu.Lock()
		if req.Reset {
			gs.Cfg.GachaFilterCategory = ""
			gs.Cfg.GachaFilterVersion = ""
			gs.Cfg.GachaFilterQuery = ""
			gs.Cfg.GachaSort = "newest"
		} else {
			gs.Cfg.GachaFilterCategory = normalizeGachaCat(req.Cat)
			gs.Cfg.GachaFilterVersion = normalizeGachaVer(req.Ver)
			gs.Cfg.GachaFilterQuery = strings.TrimSpace(req.Q)
			gs.Cfg.GachaSort = normalizeGachaSort(req.Sort)
		}
		gs.bumpGachaGenLocked()
		_ = gs.saveConfigLocked()
		activeIDs, isFiltered, fallbackUnfiltered := gs.activeGachaOrderLocked(view, "")
		resp := map[string]any{
			"ok":                  true,
			"gacha_gen":           gs.GachaGen,
			"cat":                 gs.Cfg.GachaFilterCategory,
			"ver":                 gs.Cfg.GachaFilterVersion,
			"sort":                normalizeGachaSort(gs.Cfg.GachaSort),
			"q":                   gs.Cfg.GachaFilterQuery,
			"pinned_ids":          append([]string{}, gs.Cfg.GachaPinnedIDs...),
			"is_filtered":         isFiltered,
			"fallback_unfiltered": fallbackUnfiltered,
			"active_count":        len(activeIDs),
			"active_ids":          activeIDs,
		}
		gs.mu.Unlock()
		writeJSON(w, 200, resp)

	case "/offline/gacha/pin":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			ID     string `json:"id"`
			Pinned *bool  `json:"pinned"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		id := strings.TrimSpace(req.ID)
		if id == "" {
			writeJSON(w, 400, map[string]any{"error": "missing id"})
			return
		}

		view := gs.getGachaOverlayView()

		gs.mu.Lock()
		if gs.GachaIdx != nil && gs.GachaIdx.byID != nil {
			if _, ok := gs.GachaIdx.byID[id]; !ok {
				gs.mu.Unlock()
				writeJSON(w, 404, map[string]any{"error": "unknown gacha_group_id"})
				return
			}
		}
		curIdx := -1
		for i, pid := range gs.Cfg.GachaPinnedIDs {
			if pid == id {
				curIdx = i
				break
			}
		}
		wantPinned := curIdx < 0
		if req.Pinned != nil {
			wantPinned = *req.Pinned
		}
		if wantPinned && curIdx < 0 {
			gs.Cfg.GachaPinnedIDs = append(gs.Cfg.GachaPinnedIDs, id)
		} else if !wantPinned && curIdx >= 0 {
			gs.Cfg.GachaPinnedIDs = append(gs.Cfg.GachaPinnedIDs[:curIdx], gs.Cfg.GachaPinnedIDs[curIdx+1:]...)
		}
		gs.bumpGachaGenLocked()
		_ = gs.saveConfigLocked()
		activeIDs, isFiltered, fallbackUnfiltered := gs.activeGachaOrderLocked(view, "")
		resp := map[string]any{
			"ok":                  true,
			"gacha_gen":           gs.GachaGen,
			"id":                  id,
			"pinned":              wantPinned,
			"pinned_ids":          append([]string{}, gs.Cfg.GachaPinnedIDs...),
			"is_filtered":         isFiltered,
			"fallback_unfiltered": fallbackUnfiltered,
			"active_count":        len(activeIDs),
			"active_ids":          activeIDs,
		}
		gs.mu.Unlock()
		writeJSON(w, 200, resp)

	default:
		http.NotFound(w, r)
	}
}

func (gs *GameState) handleConsoleGachaAPI(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/console/api/gacha/catalog":
		view := gs.getGachaOverlayView()

		gs.mu.RLock()
		lang := gs.langKey(gs.Cfg.Language)
		var pools []GachaIndexPool
		var versions []GachaVersionEntry
		var chars map[string]GachaCharNames
		if gs.GachaIdx != nil {
			versions = gs.GachaIdx.Versions
			if view != nil {
				pools = view.catalogPools
				chars = view.catalogChars
			} else {
				pools = gs.GachaIdx.Pools
				chars = gs.GachaIdx.Chars
			}
		}
		if pools == nil {
			pools = []GachaIndexPool{}
		}
		if versions == nil {
			versions = []GachaVersionEntry{}
		}
		if chars == nil {
			chars = map[string]GachaCharNames{}
		}
		prefs := map[string]any{
			"cat":            normalizeGachaCat(gs.Cfg.GachaFilterCategory),
			"ver":            normalizeGachaVer(gs.Cfg.GachaFilterVersion),
			"sort":           normalizeGachaSort(gs.Cfg.GachaSort),
			"q":              strings.TrimSpace(gs.Cfg.GachaFilterQuery),
			"pinned_ids":     append([]string{}, gs.Cfg.GachaPinnedIDs...),
			"jump_target_id": strings.TrimSpace(gs.Cfg.GachaJumpTargetID),
		}
		gs.mu.RUnlock()
		writeJSON(w, 200, map[string]any{
			"lang":      lang,
			"total_all": len(pools),
			"versions":  versions,
			"chars":     chars,
			"pools":     pools,
			"prefs":     prefs,
		})

	case "/console/api/gacha/prefs":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			Cat          *string  `json:"cat"`
			Ver          *string  `json:"ver"`
			Sort         *string  `json:"sort"`
			Q            *string  `json:"q"`
			PinnedIDs    []string `json:"pinned_ids"`
			HasPinned    bool     `json:"-"`
			JumpTargetID *string  `json:"jump_target_id"`
			Reset        bool     `json:"reset"`
		}
		rawBody := readJSONBody(r)
		b, _ := json.Marshal(rawBody)
		_ = json.Unmarshal(b, &req)
		_, hasPinned := rawBody["pinned_ids"]

		view := gs.getGachaOverlayView()

		gs.mu.Lock()
		if req.Reset {
			gs.Cfg.GachaFilterCategory = ""
			gs.Cfg.GachaFilterVersion = ""
			gs.Cfg.GachaFilterQuery = ""
			gs.Cfg.GachaSort = "newest"
		} else {
			if req.Cat != nil {
				gs.Cfg.GachaFilterCategory = normalizeGachaCat(*req.Cat)
			}
			if req.Ver != nil {
				gs.Cfg.GachaFilterVersion = normalizeGachaVer(*req.Ver)
			}
			if req.Sort != nil {
				gs.Cfg.GachaSort = normalizeGachaSort(*req.Sort)
			}
			if req.Q != nil {
				gs.Cfg.GachaFilterQuery = strings.TrimSpace(*req.Q)
			}
		}
		if hasPinned {
			gs.Cfg.GachaPinnedIDs = gs.sanitizePinnedIDsLocked(req.PinnedIDs)
		}
		if req.JumpTargetID != nil {
			jt := strings.TrimSpace(*req.JumpTargetID)
			if jt == "" || gs.GachaIdx == nil || gs.GachaIdx.byID == nil {
				gs.Cfg.GachaJumpTargetID = jt
			} else if _, ok := gs.GachaIdx.byID[jt]; ok {
				gs.Cfg.GachaJumpTargetID = jt
			}
		}
		gs.bumpGachaGenLocked()
		_ = gs.saveConfigLocked()
		activeIDs, isFiltered, fallbackUnfiltered := gs.activeGachaOrderLocked(view, gs.Cfg.GachaJumpTargetID)
		prefs := map[string]any{
			"cat":            normalizeGachaCat(gs.Cfg.GachaFilterCategory),
			"ver":            normalizeGachaVer(gs.Cfg.GachaFilterVersion),
			"sort":           normalizeGachaSort(gs.Cfg.GachaSort),
			"q":              strings.TrimSpace(gs.Cfg.GachaFilterQuery),
			"pinned_ids":     append([]string{}, gs.Cfg.GachaPinnedIDs...),
			"jump_target_id": strings.TrimSpace(gs.Cfg.GachaJumpTargetID),
		}
		gachaGen := gs.GachaGen
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{
			"ok":                  true,
			"gacha_gen":           gachaGen,
			"prefs":               prefs,
			"is_filtered":         isFiltered,
			"fallback_unfiltered": fallbackUnfiltered,
			"active_count":        len(activeIDs),
		})

	default:
		http.NotFound(w, r)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
