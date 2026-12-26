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

	searchBlob string
}

type GachaIndex struct {
	Chars    map[string]GachaCharNames `json:"chars"`
	Versions []GachaVersionEntry       `json:"versions"`
	Pools    []GachaIndexPool          `json:"pools"`

	byID map[string]*GachaIndexPool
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

// normalizeSearchText folds ASCII uppercase and full-width ASCII/space into lowercase half-width text.
func normalizeSearchText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0x3000:
			b.WriteByte(' ')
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
	case "newest", "oldest", "pinned":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "default"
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
	gi.byID = make(map[string]*GachaIndexPool, len(gi.Pools))
	for i := range gi.Pools {
		p := &gi.Pools[i]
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
			}
		}
		p.searchBlob = normalizeSearchText(sb.String())
	}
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

func matchGachaQuery(p *GachaIndexPool, rawQuery string) bool {
	nq := normalizeSearchText(rawQuery)
	if nq == "" {
		return true
	}
	tokens := strings.Fields(nq)
	for _, tok := range tokens {
		if reExactVerToken.MatchString(tok) || reMajorVerToken.MatchString(tok) {
			if !matchGachaVersion(p, tok) {
				return false
			}
			continue
		}
		if !strings.Contains(p.searchBlob, tok) {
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

func (gs *GameState) queryGachaPoolsLocked(cat, ver, sortMode, query string) []*GachaIndexPool {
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
		if query != "" && !matchGachaQuery(p, query) {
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
func (gs *GameState) hasAnyGachaPoolLocked(cat, ver, sortMode, query string) bool {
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
		if query != "" && !matchGachaQuery(p, query) {
			continue
		}
		return true
	}
	return false
}

// activeGachaOrderLocked computes the ordered active pool ID list based on persisted gs.Cfg,
// guaranteeing a non-empty list (falling back to unfiltered pools if filters match 0 pools)
// and ensuring any pending console jump_target is present in the active list.
func (gs *GameState) activeGachaOrderLocked(ensureJumpID string) (activeIDs []string, isFiltered bool, fallbackUnfiltered bool) {
	if gs.GachaIdx == nil || len(gs.GachaIdx.Pools) == 0 {
		return []string{}, false, false
	}
	cat := normalizeGachaCat(gs.Cfg.GachaFilterCategory)
	ver := normalizeGachaVer(gs.Cfg.GachaFilterVersion)
	q := strings.TrimSpace(gs.Cfg.GachaFilterQuery)
	sortMode := normalizeGachaSort(gs.Cfg.GachaSort)

	isFiltered = cat != "" || ver != "" || q != "" || sortMode == "pinned"
	pools := gs.queryGachaPoolsLocked(cat, ver, sortMode, q)
	if len(pools) == 0 && isFiltered {
		fallbackUnfiltered = true
		fbSort := sortMode
		if fbSort == "pinned" {
			fbSort = "default"
		}
		pools = gs.queryGachaPoolsLocked("", "", fbSort, "")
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
				if gs.hasAnyGachaPoolLocked(savedCat, savedVer, savedSort, savedQ) {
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
			matched := gs.queryGachaPoolsLocked(cat, ver, sortMode, q)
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
					"name":   p.nameForLang(lang),
					"chars":  gs.GachaIdx.charSummaryForLang(p, lang, 2),
				})
			}

			if !liteMode {
				activeIDs, isFiltered, fallbackUnfiltered = gs.activeGachaOrderLocked(jumpTarget)
			} else {
				rawFiltered := savedCat != "" || savedVer != "" || savedQ != "" || savedSort == "pinned"
				if rawFiltered {
					if gs.hasAnyGachaPoolLocked(savedCat, savedVer, savedSort, savedQ) {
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

		gs.mu.Lock()
		if req.Reset {
			gs.Cfg.GachaFilterCategory = ""
			gs.Cfg.GachaFilterVersion = ""
			gs.Cfg.GachaFilterQuery = ""
			gs.Cfg.GachaSort = "default"
		} else {
			gs.Cfg.GachaFilterCategory = normalizeGachaCat(req.Cat)
			gs.Cfg.GachaFilterVersion = normalizeGachaVer(req.Ver)
			gs.Cfg.GachaFilterQuery = strings.TrimSpace(req.Q)
			gs.Cfg.GachaSort = normalizeGachaSort(req.Sort)
		}
		gs.bumpGachaGenLocked()
		_ = gs.saveConfigLocked()
		activeIDs, isFiltered, fallbackUnfiltered := gs.activeGachaOrderLocked("")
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
		activeIDs, isFiltered, fallbackUnfiltered := gs.activeGachaOrderLocked("")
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
		gs.mu.RLock()
		lang := gs.langKey(gs.Cfg.Language)
		var pools []GachaIndexPool
		var versions []GachaVersionEntry
		var chars map[string]GachaCharNames
		if gs.GachaIdx != nil {
			pools = gs.GachaIdx.Pools
			versions = gs.GachaIdx.Versions
			chars = gs.GachaIdx.Chars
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

		gs.mu.Lock()
		if req.Reset {
			gs.Cfg.GachaFilterCategory = ""
			gs.Cfg.GachaFilterVersion = ""
			gs.Cfg.GachaFilterQuery = ""
			gs.Cfg.GachaSort = "default"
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
		activeIDs, isFiltered, fallbackUnfiltered := gs.activeGachaOrderLocked(gs.Cfg.GachaJumpTargetID)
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
