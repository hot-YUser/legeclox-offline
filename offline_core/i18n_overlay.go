package offlinecore

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	masterZipPassword = "ajR%Lv3x-_6W$c@E"

	evscMagic        = "EVSC4.00"
	evscHeaderSize   = 44
	evscTagOpcode    = 0xFFFFFF00
	evscTagString    = 0xFFFFFF03
	evscOpDialogue   = 0x001F
	evscSentinelAI   = "\uE001"
	evscSentinelWork = "\uE002"

	aiRichTextSuffix  = " <color=#6B9BD2>[AI機翻]</color>"
	aiPlainTextSuffix = " [AI機翻]"
	aiGachaDescSuffix = "\n<color=#6B9BD2>[AI機翻]</color>"

	// Official 4.3 zh-TW / EN baseline count used to compute coverage percentage
	// when a pack provides total_missing_baseline (198,485 / (198,485 + 33,933) = 85.4%).
	defaultOfficialEntriesBase = 198485.0
	defaultOfficialBasePct     = 85.4
)

// OverlaySource identifies which tier supplied a resolved text value.
type OverlaySource int

const (
	SourceJP OverlaySource = iota
	SourceOfficial
	SourceAI
	SourceHuman
)

func (s OverlaySource) String() string {
	switch s {
	case SourceOfficial:
		return "official"
	case SourceHuman:
		return "human"
	case SourceAI:
		return "ai"
	default:
		return "ja"
	}
}

// AIMarkerStyle classifies runtime AI machine-translation badge treatment for Master CSV cells.
type AIMarkerStyle int

const (
	MarkNone AIMarkerStyle = iota
	MarkRichText
	MarkPlainText
)

// TranslationPackStats summarizes counts in a legeclo_pack_v1 bundle.
type TranslationPackStats struct {
	ScenarioFiles        int `json:"scenario_files"`
	ScenarioLines        int `json:"scenario_lines"`
	MasterCells          int `json:"master_cells"`
	GachaFields          int `json:"gacha_fields"`
	TotalMissingBaseline int `json:"total_missing_baseline"`
}

// ScenarioLineOverlay holds one patched EVSC4.00 Opcode 0x001F dialogue entry.
type ScenarioLineOverlay struct {
	Speaker *string `json:"s,omitempty"`
	Text    *string `json:"t,omitempty"`
}

// GachaGroupOverlay holds translated fields for one gacha_group object.
type GachaGroupOverlay struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	TabName     string `json:"tab_name,omitempty"`
}

// TranslationPack matches the legeclo_pack_v1 gzip JSON contract.
type TranslationPack struct {
	Schema      string                                    `json:"schema"`
	Layer       string                                    `json:"layer"`
	Lang        string                                    `json:"lang"`
	Version     string                                    `json:"version"`
	GeneratedAt string                                    `json:"generated_at"`
	Stats       TranslationPackStats                      `json:"stats"`
	Scenarios   map[string]map[string]ScenarioLineOverlay `json:"scenarios"`
	Master      map[string]map[string]map[string]string   `json:"master"`
	Gacha       map[string]GachaGroupOverlay              `json:"gacha"`
}

// ResolvedScenarioLine is the effective single-line override passed to PatchEVSCBinary.
type ResolvedScenarioLine struct {
	Speaker    string
	HasSpeaker bool
	Text       string
	HasText    bool
	Source     OverlaySource
}

// ResolvedCell is the effective single-cell override passed to BuildOverlayMasterZip.
type ResolvedCell struct {
	Value  string
	Source OverlaySource
}

// TranslationPackStatus reports one layer pack status for console APIs.
type TranslationPackStatus struct {
	Installed     bool   `json:"installed"`
	Source        string `json:"source"`
	Version       string `json:"version"`
	ScenarioFiles int    `json:"scenario_files"`
	ScenarioLines int    `json:"scenario_lines"`
	MasterCells   int    `json:"master_cells"`
	GachaFields   int    `json:"gacha_fields"`
	UpdatedAt     string `json:"updated_at"`
}

// TranslationCoverageStatus reports official and active overlay coverage metrics.
type TranslationCoverageStatus struct {
	OfficialPct  float64 `json:"official_pct"`
	HumanEntries int     `json:"human_entries"`
	AIEntries    int     `json:"ai_entries"`
	TotalMissing int     `json:"total_missing"`
	EffectivePct float64 `json:"effective_pct"`
}

// TranslationStatusResponse matches GET /console/api/translations/status.
type TranslationStatusResponse struct {
	Language       string                    `json:"language"`
	Supported      bool                      `json:"supported"`
	Mode           string                    `json:"mode"`
	ConfiguredMode string                    `json:"configured_mode"`
	CommunityURL   string                    `json:"community_url"`
	AIPack         TranslationPackStatus     `json:"ai_pack"`
	CommunityPack  TranslationPackStatus     `json:"community_pack"`
	Coverage       TranslationCoverageStatus `json:"coverage"`
}

type loadedPack struct {
	pack      *TranslationPack
	source    string // "local" | "bundled"
	updatedAt string
	filePath  string
}

type langPacks struct {
	loaded bool
	ai     *loadedPack
	human  *loadedPack
}

// TranslationOverlayManager owns physical-layer translation packs and caches.
// Lock ordering rule: ioMu -> GameState.mu / TranslationOverlayManager.mu.
// Never acquire GameState.mu while holding TranslationOverlayManager.mu.
// Never acquire ioMu while holding GameState.mu or TranslationOverlayManager.mu.
type TranslationOverlayManager struct {
	ioMu        sync.Mutex
	mu          sync.RWMutex
	saveDir     string
	coreFS      *CoreDataFS
	byLang      map[string]*langPacks
	jaGachaOnce sync.Once
	jaGachaByID map[string]GachaGroupOverlay
	jaCharByID  map[string]string
}

func NewTranslationOverlayManager(gs *GameState) *TranslationOverlayManager {
	return &TranslationOverlayManager{
		saveDir: gs.SaveDir,
		coreFS:  gs.CoreFS,
		byLang:  map[string]*langPacks{},
	}
}

func normalizeTranslationMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "official":
		return "official"
	case "community":
		return "community"
	case "ai":
		return "ai"
	default:
		return ""
	}
}

func isAILayer(layer string) bool {
	return strings.ToLower(strings.TrimSpace(layer)) == "ai"
}

// isHumanLayer strictly accepts only verified human/community layer tags and rejects "ai" or unknown values.
func isHumanLayer(layer string) bool {
	l := strings.ToLower(strings.TrimSpace(layer))
	return l == "human" || l == "community"
}

func langToPackSuffix(lang string) string {
	switch normalizeLang(lang) {
	case "zh-TW":
		return "zh_tw"
	case "en":
		return "en"
	default:
		return "ja"
	}
}

func (p *TranslationPack) recomputeStats() {
	if p == nil {
		return
	}
	sFiles := 0
	sLines := 0
	for _, lines := range p.Scenarios {
		if len(lines) > 0 {
			sFiles++
			sLines += len(lines)
		}
	}
	mCells := 0
	for _, rows := range p.Master {
		for _, cols := range rows {
			mCells += len(cols)
		}
	}
	gFields := 0
	for _, g := range p.Gacha {
		if g.Name != "" {
			gFields++
		}
		if g.Description != "" {
			gFields++
		}
		if g.TabName != "" {
			gFields++
		}
	}
	p.Stats.ScenarioFiles = sFiles
	p.Stats.ScenarioLines = sLines
	p.Stats.MasterCells = mCells
	p.Stats.GachaFields = gFields
}

func decodePackBytes(raw []byte) (*TranslationPack, error) {
	data := raw
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("invalid gzip: %w", err)
		}
		defer gr.Close()
		unpacked, err := io.ReadAll(io.LimitReader(gr, 128<<20))
		if err != nil {
			return nil, fmt.Errorf("gzip read failed: %w", err)
		}
		data = unpacked
	}
	var pack TranslationPack
	if err := json.Unmarshal(data, &pack); err != nil {
		return nil, fmt.Errorf("invalid pack json: %w", err)
	}
	if pack.Schema != "legeclo_pack_v1" {
		return nil, fmt.Errorf("unexpected schema: %q", pack.Schema)
	}
	if pack.Scenarios == nil {
		pack.Scenarios = map[string]map[string]ScenarioLineOverlay{}
	}
	if pack.Master == nil {
		pack.Master = map[string]map[string]map[string]string{}
	}
	if pack.Gacha == nil {
		pack.Gacha = map[string]GachaGroupOverlay{}
	}
	// Normalize stats when a pack omits or zeroes counts despite containing entries.
	if pack.Stats.ScenarioLines == 0 && pack.Stats.MasterCells == 0 && pack.Stats.GachaFields == 0 {
		pack.recomputeStats()
	}
	return &pack, nil
}

func encodePackGzip(pack *TranslationPack) ([]byte, error) {
	raw, err := json.Marshal(pack)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil, err
	}
	gw.ModTime = time.Unix(0, 0)
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (m *TranslationOverlayManager) loadPackFromFile(path string, expectAI bool) *loadedPack {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	pack, err := decodePackBytes(raw)
	if err != nil {
		return nil
	}
	if expectAI {
		if !isAILayer(pack.Layer) {
			return nil
		}
	} else {
		if !isHumanLayer(pack.Layer) {
			return nil
		}
	}
	upd := pack.GeneratedAt
	if upd == "" {
		if st, err := os.Stat(path); err == nil {
			upd = st.ModTime().UTC().Format(time.RFC3339)
		}
	}
	return &loadedPack{
		pack:      pack,
		source:    "local",
		updatedAt: upd,
		filePath:  path,
	}
}

func (m *TranslationOverlayManager) loadPackFromCoreFS(rel string, expectAI bool) *loadedPack {
	if m.coreFS == nil {
		return nil
	}
	raw, err := m.coreFS.ReadFile("translations", rel)
	if err != nil {
		return nil
	}
	pack, err := decodePackBytes(raw)
	if err != nil {
		return nil
	}
	if expectAI {
		if !isAILayer(pack.Layer) {
			return nil
		}
	} else {
		if !isHumanLayer(pack.Layer) {
			return nil
		}
	}
	return &loadedPack{
		pack:      pack,
		source:    "bundled",
		updatedAt: pack.GeneratedAt,
	}
}

func (m *TranslationOverlayManager) loadLangLocked(lang string) *langPacks {
	norm := normalizeLang(lang)
	if norm == "" || norm == "ja" {
		return &langPacks{loaded: true}
	}
	if lp, ok := m.byLang[norm]; ok && lp.loaded {
		return lp
	}
	suffix := langToPackSuffix(norm)
	lp := &langPacks{loaded: true}

	// AI layer: local <save_dir>/translations/ai_<langFile>.lctrans.gz > CoreFS bundled translations/ai_<langFile>.lctrans.gz
	aiLocalPath := filepath.Join(m.saveDir, "translations", "ai_"+suffix+".lctrans.gz")
	if p := m.loadPackFromFile(aiLocalPath, true); p != nil {
		lp.ai = p
	} else if p := m.loadPackFromCoreFS("ai_"+suffix+".lctrans.gz", true); p != nil {
		lp.ai = p
	}

	// Community human layer: strictly local <save_dir>/translations/community_<langFile>.lctrans.gz, never merged with AI
	commLocalPath := filepath.Join(m.saveDir, "translations", "community_"+suffix+".lctrans.gz")
	if p := m.loadPackFromFile(commLocalPath, false); p != nil {
		lp.human = p
	}

	m.byLang[norm] = lp
	return lp
}

// Reload discards cached in-memory packs for lang (or all languages when lang == "") and reloads from disk/CoreFS.
func (m *TranslationOverlayManager) Reload(lang string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if lang == "" {
		m.byLang = map[string]*langPacks{}
		return
	}
	norm := normalizeLang(lang)
	if norm == "" {
		m.byLang = map[string]*langPacks{}
		return
	}
	delete(m.byLang, norm)
	m.loadLangLocked(norm)
}

func (m *TranslationOverlayManager) effectiveModeLocked(lang, configuredMode string) string {
	norm := normalizeLang(lang)
	if norm == "" || norm == "ja" {
		return "official"
	}
	if cm := normalizeTranslationMode(configuredMode); cm != "" {
		return cm
	}
	lp := m.loadLangLocked(norm)
	if lp.ai != nil {
		return "ai"
	}
	if lp.human != nil {
		return "community"
	}
	return "official"
}

// EffectiveMode resolves the active translation mode for (lang, configuredMode).
func (m *TranslationOverlayManager) EffectiveMode(lang, configuredMode string) string {
	if m == nil {
		return "official"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.effectiveModeLocked(lang, configuredMode)
}

// ResolveLayeredText implements the 4-tier single-key priority:
// official existing translation > community_human (mode in community,ai) > ai_mt (mode == ai) > Japanese original.
func ResolveLayeredText(official, community, ai, jp, mode string) (string, OverlaySource) {
	if official != "" && official != jp {
		return official, SourceOfficial
	}
	eff := normalizeTranslationMode(mode)
	if eff == "" || eff == "official" {
		if official != "" {
			return official, SourceOfficial
		}
		return jp, SourceJP
	}
	if (eff == "community" || eff == "ai") && community != "" {
		return community, SourceHuman
	}
	if eff == "ai" && ai != "" {
		return ai, SourceAI
	}
	if official != "" {
		return official, SourceOfficial
	}
	return jp, SourceJP
}

// hasStrictKana reports whether s contains Hiragana (U+3041-3096) or Katakana (U+30A1-30FA),
// intentionally excluding prolonged sound mark ー (U+30FC) and middle dot ・ (U+30FB) present in official TW text.
func hasStrictKana(s string) bool {
	for _, r := range s {
		if (r >= 0x3041 && r <= 0x3096) || (r >= 0x30A1 && r <= 0x30FA) {
			return true
		}
	}
	return false
}

var pureNumRe = regexp.MustCompile(`^-?\d+(?:\.\d+)?$`)

func isPureNumber(s string) bool {
	t := strings.TrimSpace(s)
	return t != "" && pureNumRe.MatchString(t)
}

// isProtectedOfficialCell reports whether curVal is already a verified official localization
// relative to the Japanese baseline jaVal (different from JP and containing no Japanese kana).
func isProtectedOfficialCell(curVal, jaVal string, hasJABaseline bool) bool {
	if !hasJABaseline {
		return false
	}
	c := strings.TrimSpace(curVal)
	j := strings.TrimSpace(jaVal)
	if c == "" {
		return false
	}
	if hasStrictKana(c) {
		return false
	}
	return c != j
}

// --- EVSC4.00 Real-time Binary Patcher ---

func stripLeadingSentinel(s string) string {
	for {
		if strings.HasPrefix(s, evscSentinelAI) {
			s = strings.TrimPrefix(s, evscSentinelAI)
		} else if strings.HasPrefix(s, evscSentinelWork) {
			s = strings.TrimPrefix(s, evscSentinelWork)
		} else {
			return s
		}
	}
}

// PatchEVSCBinary patches Opcode 0x001F speaker (arg 0, never prefixed) and dialogue text
// (arg 1, prefixed with \uE001 for AI or \uE002 for human) in an EVSC4.00 payload, rebuilding
// the 4-byte aligned string table while preserving all non-0x001F string bytes and debug trailer verbatim.
func PatchEVSCBinary(raw []byte, overrides map[int]ResolvedScenarioLine) ([]byte, bool, error) {
	if len(raw) < evscHeaderSize || string(raw[0:8]) != evscMagic {
		return nil, false, errors.New("not a valid EVSC4.00 binary")
	}
	if len(overrides) == 0 {
		return raw, false, nil
	}

	cmdOff := binary.LittleEndian.Uint32(raw[8:12])
	cmdCnt := binary.LittleEndian.Uint32(raw[12:16])
	strOff := binary.LittleEndian.Uint32(raw[16:20])
	oldStrSz := binary.LittleEndian.Uint32(raw[20:24])
	oldTotalSz := binary.LittleEndian.Uint32(raw[24:28])
	dbgOff := binary.LittleEndian.Uint32(raw[28:32])
	dbgEnd := binary.LittleEndian.Uint32(raw[32:36])
	dbgStrOff := binary.LittleEndian.Uint32(raw[36:40])
	reqStack := binary.LittleEndian.Uint32(raw[40:44])

	cmdBytesLen := uint64(cmdCnt) * 8
	if cmdOff < evscHeaderSize || uint64(cmdOff)+cmdBytesLen > uint64(strOff) ||
		uint64(strOff)+uint64(oldStrSz) > uint64(len(raw)) {
		return nil, false, errors.New("corrupt EVSC4.00 section bounds")
	}

	// Pass 1: locate Opcode 0x001F instructions and map target instruction indices to replacement bytes.
	replacedArgs := map[int][]byte{}
	ordIdx := 0
	patchedCount := 0
	for i := uint32(0); i < cmdCnt; {
		off := int(cmdOff) + int(i)*8
		tag := binary.LittleEndian.Uint32(raw[off : off+4])
		val := binary.LittleEndian.Uint32(raw[off+4 : off+8])
		if tag == evscTagOpcode {
			op := val & 0xFFFF
			argc := (val >> 16) & 0xFFFF
			if op == evscOpDialogue && argc >= 2 {
				if ov, ok := overrides[ordIdx]; ok {
					matched := false
					if ov.HasSpeaker && i+1 < cmdCnt {
						arg0Off := int(cmdOff) + int(i+1)*8
						if binary.LittleEndian.Uint32(raw[arg0Off:arg0Off+4]) == evscTagString {
							// Speaker NEVER gets sentinel or prefix.
							replacedArgs[int(i+1)] = []byte(stripLeadingSentinel(ov.Speaker))
							matched = true
						}
					}
					if ov.HasText && i+2 < cmdCnt {
						arg1Off := int(cmdOff) + int(i+2)*8
						if binary.LittleEndian.Uint32(raw[arg1Off:arg1Off+4]) == evscTagString {
							cleanText := stripLeadingSentinel(ov.Text)
							switch ov.Source {
							case SourceAI:
								cleanText = evscSentinelAI + cleanText
							case SourceHuman:
								cleanText = evscSentinelWork + cleanText
							}
							replacedArgs[int(i+2)] = []byte(cleanText)
							matched = true
						}
					}
					if matched {
						patchedCount++
					}
				}
				ordIdx++
			}
			i += 1 + argc
		} else {
			i++
		}
	}

	if patchedCount == 0 {
		return raw, false, nil
	}

	// Pass 2: copy command stream and rebuild 4-byte aligned string table.
	cmdSection := make([]byte, int(strOff)-int(cmdOff))
	copy(cmdSection, raw[cmdOff:strOff])
	oldStrBlob := raw[strOff : strOff+oldStrSz]

	var newStrBuf bytes.Buffer
	newStrBuf.Grow(int(oldStrSz) + 1024)
	preservedOff := map[uint32]uint32{}

	appendAligned := func(b []byte) uint32 {
		off := uint32(newStrBuf.Len())
		newStrBuf.Write(b)
		newStrBuf.WriteByte(0)
		for newStrBuf.Len()%4 != 0 {
			newStrBuf.WriteByte(0)
		}
		return off
	}

	readOrigBytes := func(off uint32) []byte {
		if int(off) >= len(oldStrBlob) {
			return nil
		}
		end := bytes.IndexByte(oldStrBlob[off:], 0)
		if end < 0 {
			return oldStrBlob[off:]
		}
		return oldStrBlob[off : int(off)+end]
	}

	for k := 0; k < int(cmdCnt); k++ {
		cOff := k * 8
		tag := binary.LittleEndian.Uint32(cmdSection[cOff : cOff+4])
		if tag != evscTagString {
			continue
		}
		oldVal := binary.LittleEndian.Uint32(cmdSection[cOff+4 : cOff+8])
		var newVal uint32
		if rep, isReplaced := replacedArgs[k]; isReplaced {
			newVal = appendAligned(rep)
		} else if cached, ok := preservedOff[oldVal]; ok {
			newVal = cached
		} else {
			newVal = appendAligned(readOrigBytes(oldVal))
			preservedOff[oldVal] = newVal
		}
		binary.LittleEndian.PutUint32(cmdSection[cOff+4:cOff+8], newVal)
	}

	newStrSz := uint32(newStrBuf.Len())
	delta := int64(newStrSz) - int64(oldStrSz)
	tail := raw[strOff+oldStrSz:]

	newTotalSz := uint32(int64(oldTotalSz) + delta)
	if oldTotalSz == 0 || int64(oldTotalSz)+delta <= 0 {
		newTotalSz = strOff + newStrSz + uint32(len(tail))
	}
	newDbgOff := dbgOff
	if newDbgOff != 0 {
		if v := int64(newDbgOff) + delta; v > 0 {
			newDbgOff = uint32(v)
		}
	}
	newDbgEnd := dbgEnd
	if newDbgEnd != 0 {
		if v := int64(newDbgEnd) + delta; v > 0 {
			newDbgEnd = uint32(v)
		}
	}
	newDbgStrOff := dbgStrOff
	if newDbgStrOff != 0 {
		if v := int64(newDbgStrOff) + delta; v > 0 {
			newDbgStrOff = uint32(v)
		}
	}

	var out bytes.Buffer
	out.Grow(int(strOff) + int(newStrSz) + len(tail))
	var hdr [evscHeaderSize]byte
	copy(hdr[0:8], evscMagic)
	binary.LittleEndian.PutUint32(hdr[8:12], cmdOff)
	binary.LittleEndian.PutUint32(hdr[12:16], cmdCnt)
	binary.LittleEndian.PutUint32(hdr[16:20], strOff)
	binary.LittleEndian.PutUint32(hdr[20:24], newStrSz)
	binary.LittleEndian.PutUint32(hdr[24:28], newTotalSz)
	binary.LittleEndian.PutUint32(hdr[28:32], newDbgOff)
	binary.LittleEndian.PutUint32(hdr[32:36], newDbgEnd)
	binary.LittleEndian.PutUint32(hdr[36:40], newDbgStrOff)
	binary.LittleEndian.PutUint32(hdr[40:44], reqStack)

	out.Write(hdr[:])
	if cmdOff > evscHeaderSize {
		out.Write(raw[evscHeaderSize:cmdOff])
	}
	out.Write(cmdSection)
	out.Write(newStrBuf.Bytes())
	out.Write(tail)
	return out.Bytes(), true, nil
}

// ResolveScenarioOverrides returns effective ord -> ResolvedScenarioLine for scenarioID under (lang, configuredMode).
func (m *TranslationOverlayManager) ResolveScenarioOverrides(lang, configuredMode, scenarioID string) map[int]ResolvedScenarioLine {
	if m == nil || scenarioID == "" {
		return nil
	}
	norm := normalizeLang(lang)
	if norm == "" || norm == "ja" {
		return nil
	}
	m.mu.Lock()
	eff := m.effectiveModeLocked(norm, configuredMode)
	if eff == "official" {
		m.mu.Unlock()
		return nil
	}
	lp := m.loadLangLocked(norm)
	aiPack := lp.ai
	humPack := lp.human
	m.mu.Unlock()

	out := map[int]ResolvedScenarioLine{}
	if eff == "ai" && aiPack != nil && aiPack.pack != nil {
		if lines, ok := aiPack.pack.Scenarios[scenarioID]; ok {
			for ordStr, entry := range lines {
				ord, err := strconv.Atoi(ordStr)
				if err != nil || ord < 0 {
					continue
				}
				rec := ResolvedScenarioLine{Source: SourceAI}
				if entry.Speaker != nil {
					rec.Speaker = *entry.Speaker
					rec.HasSpeaker = true
				}
				if entry.Text != nil {
					rec.Text = *entry.Text
					rec.HasText = true
				}
				if rec.HasSpeaker || rec.HasText {
					out[ord] = rec
				}
			}
		}
	}
	if (eff == "community" || eff == "ai") && humPack != nil && humPack.pack != nil {
		if lines, ok := humPack.pack.Scenarios[scenarioID]; ok {
			for ordStr, entry := range lines {
				ord, err := strconv.Atoi(ordStr)
				if err != nil || ord < 0 {
					continue
				}
				rec := ResolvedScenarioLine{Source: SourceHuman}
				if entry.Speaker != nil {
					rec.Speaker = *entry.Speaker
					rec.HasSpeaker = true
				}
				if entry.Text != nil {
					rec.Text = *entry.Text
					rec.HasText = true
				}
				if rec.HasSpeaker || rec.HasText {
					out[ord] = rec
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// handleOfflineI18nAPI serves POST /offline/i18n/evsc?id=<scenario_id>.
func (gs *GameState) handleOfflineI18nAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		writeCommonHeaders(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path != "/offline/i18n/evsc" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	sid := strings.TrimSpace(r.URL.Query().Get("id"))
	sid = filepath.Base(sid)
	sid = strings.TrimSuffix(sid, ".evsc.bytes")
	sid = strings.TrimSuffix(sid, ".bytes")
	if sid == "" || sid == "." || sid == "/" {
		writeNoContent(w)
		return
	}

	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	cfgMode := gs.Cfg.TranslationMode
	mgr := gs.I18n
	gs.mu.RUnlock()

	overrides := mgr.ResolveScenarioOverrides(lang, cfgMode, sid)
	if len(overrides) == 0 {
		writeNoContent(w)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil || len(raw) < evscHeaderSize || string(raw[0:8]) != evscMagic {
		writeNoContent(w)
		return
	}

	patched, changed, err := PatchEVSCBinary(raw, overrides)
	if err != nil || !changed {
		writeNoContent(w)
		return
	}

	writeCommonHeaders(w)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(patched)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(patched)
	gs.addLog(r.Method, "/offline/i18n/evsc?id="+sid, http.StatusOK)
}

func writeNoContent(w http.ResponseWriter) {
	writeCommonHeaders(w)
	w.WriteHeader(http.StatusNoContent)
}

// --- Pure Go PKWARE ZipCrypto Implementation ---

type zipCryptoState struct {
	k0 uint32
	k1 uint32
	k2 uint32
}

func newZipCryptoState(password []byte) zipCryptoState {
	st := zipCryptoState{
		k0: 0x12345678,
		k1: 0x23456789,
		k2: 0x34567890,
	}
	for _, b := range password {
		st.update(b)
	}
	return st
}

func (st *zipCryptoState) update(b byte) {
	st.k0 = crc32.IEEETable[(st.k0^uint32(b))&0xFF] ^ (st.k0 >> 8)
	st.k1 = (st.k1+(st.k0&0xFF))*134775813 + 1
	st.k2 = crc32.IEEETable[(st.k2^(st.k1>>24))&0xFF] ^ (st.k2 >> 8)
}

func (st *zipCryptoState) decryptByte() byte {
	t := uint16(st.k2) | 2
	return byte((uint32(t) * uint32(t^1)) >> 8)
}

// ZipCryptoEncrypt encrypts compressed entry bytes with a deterministic 12-byte PKWARE header.
func ZipCryptoEncrypt(data, password []byte, crc32Val uint32) []byte {
	st := newZipCryptoState(password)
	var hdr [12]byte
	copy(hdr[:11], "LegecloV600")
	hdr[11] = byte(crc32Val >> 24)

	out := make([]byte, 12+len(data))
	for i := 0; i < 12; i++ {
		kb := st.decryptByte()
		p := hdr[i]
		out[i] = p ^ kb
		st.update(p)
	}
	for i, p := range data {
		kb := st.decryptByte()
		out[12+i] = p ^ kb
		st.update(p)
	}
	return out
}

// ZipCryptoDecrypt decrypts a PKWARE ZipCrypto stream (12-byte header + compressed payload).
func ZipCryptoDecrypt(enc, password []byte, checkByte byte) ([]byte, error) {
	if len(enc) < 12 {
		return nil, errors.New("zipcrypto stream shorter than 12-byte header")
	}
	st := newZipCryptoState(password)
	var hdr [12]byte
	for i := 0; i < 12; i++ {
		p := enc[i] ^ st.decryptByte()
		hdr[i] = p
		st.update(p)
	}
	if hdr[11] != checkByte {
		return nil, fmt.Errorf("zipcrypto header check byte mismatch: got 0x%02x want 0x%02x", hdr[11], checkByte)
	}
	out := make([]byte, len(enc)-12)
	for i := 12; i < len(enc); i++ {
		p := enc[i] ^ st.decryptByte()
		out[i-12] = p
		st.update(p)
	}
	return out, nil
}

func readZipCryptoEntry(f *zip.File, password []byte) ([]byte, error) {
	rc, err := f.OpenRaw()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	comp := raw
	if f.Flags&0x0001 != 0 {
		checkByte := byte(f.CRC32 >> 24)
		if f.Flags&0x0008 != 0 {
			checkByte = byte(f.ModifiedTime >> 8)
		}
		comp, err = ZipCryptoDecrypt(raw, password, checkByte)
		if err != nil {
			return nil, fmt.Errorf("decrypt %s: %w", f.Name, err)
		}
	}
	var plain []byte
	switch f.Method {
	case zip.Store:
		plain = comp
	case zip.Deflate:
		fr := flate.NewReader(bytes.NewReader(comp))
		plain, err = io.ReadAll(fr)
		_ = fr.Close()
		if err != nil {
			return nil, fmt.Errorf("inflate %s: %w", f.Name, err)
		}
	default:
		return nil, fmt.Errorf("unsupported zip method %d for %s", f.Method, f.Name)
	}
	if crc32.ChecksumIEEE(plain) != f.CRC32 {
		return nil, fmt.Errorf("crc32 mismatch for %s", f.Name)
	}
	return plain, nil
}

type rawZipEntry struct {
	name     string
	flags    uint16
	method   uint16
	modTime  uint16
	modDate  uint16
	crc      uint32
	uncompSz uint32
	payload  []byte
}

func makeEncryptedRawZipEntry(name string, plain, password []byte) (rawZipEntry, error) {
	crc := crc32.ChecksumIEEE(plain)
	var compBuf bytes.Buffer
	fw, err := flate.NewWriter(&compBuf, flate.DefaultCompression)
	if err != nil {
		return rawZipEntry{}, err
	}
	if _, err := fw.Write(plain); err != nil {
		_ = fw.Close()
		return rawZipEntry{}, err
	}
	if err := fw.Close(); err != nil {
		return rawZipEntry{}, err
	}
	enc := ZipCryptoEncrypt(compBuf.Bytes(), password, crc)
	return rawZipEntry{
		name:     name,
		flags:    0x0801, // encrypted | UTF-8 filename
		method:   zip.Deflate,
		modTime:  0,
		modDate:  0x5921,
		crc:      crc,
		uncompSz: uint32(len(plain)),
		payload:  enc,
	}, nil
}

func writeRawZipArchive(entries []rawZipEntry) []byte {
	var body bytes.Buffer
	var central bytes.Buffer
	for _, e := range entries {
		offset := uint32(body.Len())
		nameB := []byte(e.name)
		compSz := uint32(len(e.payload))

		var lfh [30]byte
		binary.LittleEndian.PutUint32(lfh[0:4], 0x04034B50)
		binary.LittleEndian.PutUint16(lfh[4:6], 20)
		binary.LittleEndian.PutUint16(lfh[6:8], e.flags)
		binary.LittleEndian.PutUint16(lfh[8:10], e.method)
		binary.LittleEndian.PutUint16(lfh[10:12], e.modTime)
		binary.LittleEndian.PutUint16(lfh[12:14], e.modDate)
		binary.LittleEndian.PutUint32(lfh[14:18], e.crc)
		binary.LittleEndian.PutUint32(lfh[18:22], compSz)
		binary.LittleEndian.PutUint32(lfh[22:26], e.uncompSz)
		binary.LittleEndian.PutUint16(lfh[26:28], uint16(len(nameB)))
		binary.LittleEndian.PutUint16(lfh[28:30], 0)
		body.Write(lfh[:])
		body.Write(nameB)
		body.Write(e.payload)

		var cdh [46]byte
		binary.LittleEndian.PutUint32(cdh[0:4], 0x02014B50)
		binary.LittleEndian.PutUint16(cdh[4:6], 20)
		binary.LittleEndian.PutUint16(cdh[6:8], 20)
		binary.LittleEndian.PutUint16(cdh[8:10], e.flags)
		binary.LittleEndian.PutUint16(cdh[10:12], e.method)
		binary.LittleEndian.PutUint16(cdh[12:14], e.modTime)
		binary.LittleEndian.PutUint16(cdh[14:16], e.modDate)
		binary.LittleEndian.PutUint32(cdh[16:20], e.crc)
		binary.LittleEndian.PutUint32(cdh[20:24], compSz)
		binary.LittleEndian.PutUint32(cdh[24:28], e.uncompSz)
		binary.LittleEndian.PutUint16(cdh[28:30], uint16(len(nameB)))
		binary.LittleEndian.PutUint32(cdh[42:46], offset)
		central.Write(cdh[:])
		central.Write(nameB)
	}
	cdOff := uint32(body.Len())
	body.Write(central.Bytes())

	var eocd [22]byte
	binary.LittleEndian.PutUint32(eocd[0:4], 0x06054B50)
	binary.LittleEndian.PutUint16(eocd[8:10], uint16(len(entries)))
	binary.LittleEndian.PutUint16(eocd[10:12], uint16(len(entries)))
	binary.LittleEndian.PutUint32(eocd[12:16], uint32(central.Len()))
	binary.LittleEndian.PutUint32(eocd[16:20], cdOff)
	body.Write(eocd[:])
	return body.Bytes()
}

// --- Master CSV Rules (100% synchronized with tools/build_master_i18n.py) ---

type masterTableRule struct {
	keyCols []string
	txtCols []string
}

var masterTableRules = map[string]masterTableRule{
	"AbyssalMaze/AbyssalMaze.csv":                         {[]string{"AbyssalMazeId"}, []string{"SpecialBoostedDescription", "RewardObtainmentText"}},
	"AbyssalMaze/BuffEffectCategory.csv":                  {[]string{"BuffEffectCategoryGroupId"}, []string{"BuffEffectCategoryText"}},
	"AbyssalMaze/TenmeiBuff.csv":                          {[]string{"SeasonId"}, []string{"DisplayText"}},
	"BattleCommon/Terrain.csv":                            {[]string{"Id"}, []string{"Name"}},
	"BattleCondition/DefaultCondition.csv":                {[]string{"BattleConditionID", "Index"}, []string{"Explanation"}},
	"BattleCondition/LoseCondition.csv":                   {[]string{"BattleID", "Index"}, []string{"Explanation"}},
	"BattleCondition/TrialCondition.csv":                  {[]string{"BattleID", "Index"}, []string{"Explanation"}},
	"BattleCondition/WinCondition.csv":                    {[]string{"BattleID", "Index"}, []string{"Explanation"}},
	"BoardGame/BoardGameCampaign.csv":                     {[]string{"CampaignId"}, []string{"Name", "Description"}},
	"BoardGame/BoardGameData.csv":                         {[]string{"BoardGameId"}, []string{"BoardGameName"}},
	"BoardGame/BoardGameEventData.csv":                    {[]string{"InvokedEventId"}, []string{"Name", "Text"}},
	"Character/Character.csv":                             {[]string{"CharacterID"}, []string{"CharacterName", "Explanation"}},
	"Character/CharacterProfileText.csv":                  {[]string{"CharacterID", "Index"}, []string{"ProfileText"}},
	"Character/CharacterVoice.csv":                        {[]string{"CharacterID", "CueName"}, []string{"VoiceName", "VoiceText", "VoiceText2"}},
	"Chat/PublicChatRoom.csv":                             {[]string{"Id"}, []string{"Title"}},
	"ClassUp/ClassUpLevelParameter.csv":                   {[]string{"CharacterType", "SoldierType", "Level"}, []string{"ClassName", "EffectDescription"}},
	"Engage/EngageSkill.csv":                              {[]string{"CharacterID", "BeforeSkillGroupID", "AfterSkillGroupID"}, []string{"EffectDescription"}},
	"EquipmentEnchant/AmuletSkillValue.csv":               {[]string{"Grade", "SkillGroupId"}, []string{"EffectDescription"}},
	"EquipmentEnchant/AmuletStatusValue.csv":              {[]string{"Grade", "StatusType"}, []string{"EffectDescription"}},
	"EquipmentEnchant/DoubleEnchantEffect.csv":            {[]string{"EnchantID"}, []string{"SynergyTwoDescription"}},
	"EquipmentEnchant/Enchant.csv":                        {[]string{"EnchantID"}, []string{"Name"}},
	"Event/Event.csv":                                     {[]string{"EventId"}, []string{"EventName"}},
	"Event/ReEventGroup.csv":                              {[]string{"EventId"}, []string{"ReleaseDateText", "Summary", "ReleaseGroupDateText"}},
	"FooterCategoryNotice/FooterCategoryNotice.csv":       {[]string{"Id"}, []string{"Text"}},
	"ForceType/ForceType.csv":                             {[]string{"ForceType"}, []string{"Name", "Description"}},
	"ForceType/SupportType.csv":                           {[]string{"SupportType"}, []string{"Name", "Description"}},
	"ForceType/TenmeiType.csv":                            {[]string{"TenmeiType"}, []string{"Name", "Description"}},
	"GroundRule/DownloadTips.csv":                         {[]string{"__ROW_INDEX__"}, []string{"Title", "Message"}},
	"GroundRule/GroundRule.csv":                           {[]string{"RuleName"}, []string{"Value"}},
	"GroundRule/TextRule.csv":                             {[]string{"RuleName"}, []string{"RuleText"}},
	"Guild/GuildRoll.csv":                                 {[]string{"RollId"}, []string{"RollName"}},
	"Guild/GuildSymbolCharacter.csv":                      {[]string{"ForceType"}, []string{"Name"}},
	"Item/HowToGetByItem.csv":                             {[]string{"ItemId"}, []string{"HowToGet"}},
	"Item/HowToGetByItemMiddleType.csv":                   {[]string{"ItemMiddleType"}, []string{"HowToGet"}},
	"Item/ItemList.csv":                                   {[]string{"ItemId"}, []string{"Name", "Description"}},
	"Item/PlayerIconFrameList.csv":                        {[]string{"ItemId"}, []string{"ConditionDescription"}},
	"LoginBonus/LoginBonusList.csv":                       {[]string{"LoginBonusGroupId"}, []string{"Title"}},
	"MasterRank/MasterRankCost.csv":                       {[]string{"CostId"}, []string{"Name"}},
	"MasterRank/MasterRankIndex.csv":                      {[]string{"MasterRankId"}, []string{"IndexName"}},
	"MemoryBook/MemoryBook.csv":                           {[]string{"BookId"}, []string{"BookName", "BookLevelName"}},
	"MemoryBook/MemoryBookNode.csv":                       {[]string{"NodeId"}, []string{"NodeName"}},
	"MemoryBook/MemoryBookPage.csv":                       {[]string{"BookId", "PageType"}, []string{"PageName"}},
	"Mission/BeginnerMissionContent.csv":                  {[]string{"MissionId"}, []string{"MissionDescription"}},
	"Mission/LimitedMission.csv":                          {[]string{"MissionGroupId"}, []string{"MissionGroupName", "VoiceText"}},
	"Mission/LimitedMissionContent.csv":                   {[]string{"MissionId"}, []string{"MissionDescription"}},
	"Mission/NormalMissionContent.csv":                    {[]string{"MissionId"}, []string{"MissionDescription"}},
	"OracleLiberator/OracleAdmission.csv":                 {[]string{"OracleAdmissionID"}, []string{"OracleAdmissionText"}},
	"OracleLiberator/OracleBattleEffect.csv":              {[]string{"OracleBattleEffectID"}, []string{"OracleBattleEffectText"}},
	"OracleLiberator/OracleEffectGroup.csv":               {[]string{"OracleEffectID"}, []string{"OracleText"}},
	"Quest/Album.csv":                                     {[]string{"QuestId"}, []string{"SctionId", "Title", "Summary"}},
	"Quest/ClassChallengeQuest.csv":                       {[]string{"QuestId"}, []string{"Name"}},
	"Quest/EventQuest.csv":                                {[]string{"QuestId"}, []string{"Name"}},
	"Quest/GuildQuest.csv":                                {[]string{"QuestId"}, []string{"Name"}},
	"Quest/InvasionQuest.csv":                             {[]string{"QuestId"}, []string{"Name"}},
	"Quest/MainQuest.csv":                                 {[]string{"QuestId"}, []string{"Name"}},
	"Quest/MainQuestPhaseShiftSet.csv":                    {[]string{"QuestId"}, []string{"Title"}},
	"Quest/MasterQuest.csv":                               {[]string{"QuestId"}, []string{"Name"}},
	"Quest/OracleLiberatorQuest.csv":                      {[]string{"QuestId"}, []string{"Name"}},
	"Quest/OtherWorldCorridor.csv":                        {[]string{"QuestId"}, []string{"Name", "PeriodText", "BannerText"}},
	"Quest/QuestCharacterQuest.csv":                       {[]string{"QuestGroupId"}, []string{"Name"}},
	"Quest/QuestGroup.csv":                                {[]string{"QuestGroupId"}, []string{"Name"}},
	"Quest/QuestGroupSet.csv":                             {[]string{"QuestType", "QuestGroupSetId"}, []string{"QuestGroupSetChapterName", "QuestGroupSetName"}},
	"Quest/RecollectionTower.csv":                         {[]string{"QuestId"}, []string{"Name"}},
	"Quest/SpQuest.csv":                                   {[]string{"QuestId"}, []string{"Name"}},
	"Quest/StarForceQuest.csv":                            {[]string{"QuestId"}, []string{"Name"}},
	"Quest/SubQuest.csv":                                  {[]string{"QuestId"}, []string{"Name"}},
	"Quest/SubQuestGroupRelease.csv":                      {[]string{"QuestGroupId"}, []string{"ReleaseConditionText"}},
	"Quest/TowerQuest.csv":                                {[]string{"QuestId"}, []string{"Name"}},
	"QuestCampaign/QuestCampaign.csv":                     {[]string{"QuestCampaignId", "ContentFixedValue"}, []string{"Name", "Description"}},
	"Ranking/RankingSetting.csv":                          {[]string{"rankingId"}, []string{"name", "description"}},
	"ReceiveFragmentCampaign/ReceiveFragmentCampaign.csv": {[]string{"FragmentCampaignId"}, []string{"Name", "Description"}},
	"ReleaseContentsSetting/ReleaseContentsSetting.csv":   {[]string{"No", "PartId"}, []string{"ContentName"}},
	"ReleaseTagCondition/EngageCondition.csv":             {[]string{"EngageCondition", "ReleaseType", "ReleaseTag"}, []string{"ReleaseConditionText"}},
	"ReleaseTagCondition/FavoriteCondition.csv":           {[]string{"FavoriteCondition", "DefaultUnitType", "Rarity", "Lv"}, []string{"ReleaseConditionText"}},
	"ReleaseTagCondition/LvUpCondition.csv":               {[]string{"LvUpCondition", "Lv", "ReleaseType", "ReleaseTag"}, []string{"ReleaseConditionText"}},
	"Service/Service.csv":                                 {[]string{"ServiceId"}, []string{"Name", "Description"}},
	"Shop/ServiceTable.csv":                               {[]string{"ServiceId"}, []string{"Name", "Description"}},
	"ShopStone/ShopProductList.csv":                       {[]string{"GoodsId"}, []string{"GoodsName", "GoodsDescription"}},
	"ShopStone/StoneServiceTable.csv":                     {[]string{"ServiceId"}, []string{"Name", "Description"}},
	"StarForce/StarForce.csv":                             {[]string{"StarForceId"}, []string{"BossName", "FlavorText"}},
	"Story/StoryList.csv":                                 {[]string{"StoryId"}, []string{"StoryName"}},
	"TrainingBoard/AdditionalLinkNode.csv":                {[]string{"NodeType"}, []string{"Explanation", "ExceptionNodeName", "ExceptionExplanation"}},
	"TrainingBoard/NodeType.csv":                          {[]string{"NodeType", "DefaultCharacterType"}, []string{"NodeName"}},
	"Tutorial/TutorialCommand.csv":                        {[]string{"__GROUP_ORDINAL__", "TutorialID", "TutorialCommandType"}, []string{"Text"}},
}

var skillListTableSet = map[string]bool{
	"Skill/SkillListAbyssalMazeQuest.csv":            true,
	"Skill/SkillListActive.csv":                      true,
	"Skill/SkillListEquipment.csv":                   true,
	"Skill/SkillListEventBonus.csv":                  true,
	"Skill/SkillListMaster.csv":                      true,
	"Skill/SkillListOracleLiberator.csv":             true,
	"Skill/SkillListPassive.csv":                     true,
	"Skill/SkillListQuest.csv":                       true,
	"Skill/SkillListSupportAbility.csv":              true,
	"Skill/SkillListSupportEquipment.csv":            true,
	"Skill/SkillListSupportPassive.csv":              true,
	"Skill/SkillListSymbolSkillEnhance.csv":          true,
	"Skill/SkillListSynergy.csv":                     true,
	"Skill/SkillListTalent.csv":                      true,
	"Skill/SkillListTerrain.csv":                     true,
	"Skill/SkillListTrainingBoardSupportAbility.csv": true,
}

var skillListAllowedSettingTypes = map[string]bool{
	"2":  true,
	"4":  true,
	"20": true,
	"21": true,
	"26": true,
	"28": true,
}

var randomSkillValCols = map[string]bool{
	"FirstSettingValue":  true,
	"SecondSettingValue": true,
	"ThirdSettingValue":  true,
	"FourthSettingValue": true,
	"FifthSettingValue":  true,
}

var groundRuleKeepJP = map[string]bool{
	"MaxRank":               true,
	"MaxPlayerLevel":        true,
	"MaxStamina":            true,
	"StaminaRecoverSeconds": true,
	"MaxCharacterLevel":     true,
	"MaxEquipmentLevel":     true,
	"MaxFriendCount":        true,
}

// shortNameCols never receive any AI badge/prefix/suffix to preserve button/label layout.
var shortNameCols = map[string]bool{
	"Name":                     true,
	"name":                     true,
	"CharacterName":            true,
	"SkillName":                true,
	"EventName":                true,
	"ItemName":                 true,
	"QuestName":                true,
	"StoryName":                true,
	"GroupName":                true,
	"Title":                    true,
	"SubTitle":                 true,
	"ClassName":                true,
	"RollName":                 true,
	"IndexName":                true,
	"BookName":                 true,
	"BookLevelName":            true,
	"NodeName":                 true,
	"PageName":                 true,
	"MissionGroupName":         true,
	"BossName":                 true,
	"ContentName":              true,
	"VoiceName":                true,
	"ExceptionNodeName":        true,
	"QuestGroupSetChapterName": true,
	"QuestGroupSetName":        true,
	"GoodsName":                true,
	"PeriodText":               true,
	"BannerText":               true,
	"ReleaseDateText":           true,
	"ReleaseGroupDateText":      true,
	"SctionId":                  true,
	"SpecialBoostedDescription": true,
	"BoardGameName":             true,
}

// ClassifyMasterAIMarker returns the AI badge style for a Master CSV cell.
// Only SourceAI ever gets a marker; human/official layers always get MarkNone.
func ClassifyMasterAIMarker(csvRel, colName, skillSettingType string, source OverlaySource) AIMarkerStyle {
	if source != SourceAI {
		return MarkNone
	}
	rel := normalizeMasterCSVRel(csvRel)
	if skillListTableSet[rel] {
		switch strings.TrimSpace(skillSettingType) {
		case "2":
			return MarkNone
		case "4", "20", "21", "28":
			return MarkRichText
		case "26":
			return MarkPlainText
		default:
			return MarkNone
		}
	}
	if rel == "Skill/RandomSkillEffectSet.csv" {
		if strings.TrimSpace(skillSettingType) == "20" {
			return MarkRichText
		}
		return MarkNone
	}
	if shortNameCols[colName] {
		return MarkNone
	}
	if rel == "FooterCategoryNotice/FooterCategoryNotice.csv" && colName == "Text" {
		return MarkNone
	}
	if (rel == "Engage/EngageSkill.csv" || rel == "EngageSkill/EngageSkill.csv") && colName == "EffectDescription" {
		return MarkRichText
	}
	if rel == "ClassUp/ClassUpLevelParameter.csv" && colName == "EffectDescription" {
		return MarkRichText
	}
	return MarkPlainText
}

// ApplyMasterAIMarker appends the appropriate runtime AI translation marker (or none).
func ApplyMasterAIMarker(csvRel, colName, skillSettingType, val string, source OverlaySource) string {
	if val == "" || strings.Contains(val, "[AI機翻]") {
		return val
	}
	switch ClassifyMasterAIMarker(csvRel, colName, skillSettingType, source) {
	case MarkRichText:
		return val + aiRichTextSuffix
	case MarkPlainText:
		return val + aiPlainTextSuffix
	default:
		return val
	}
}

func normalizeMasterCSVRel(rel string) string {
	r := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/"), "/")
	if r == "EngageSkill/EngageSkill.csv" {
		return "Engage/EngageSkill.csv"
	}
	return r
}

func parseCSVBytes(raw []byte) (bool, [][]string, error) {
	hasBOM := bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	data := raw
	if hasBOM {
		data = raw[3:]
	}
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	rows, err := cr.ReadAll()
	if err != nil {
		return hasBOM, nil, err
	}
	return hasBOM, rows, nil
}

func dumpCSVBytes(hasBOM bool, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	if hasBOM {
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	cw := csv.NewWriter(&buf)
	cw.UseCRLF = true
	if err := cw.WriteAll(rows); err != nil {
		return nil, err
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func headerIndexMap(hdr []string) map[string]int {
	m := make(map[string]int, len(hdr))
	for i, c := range hdr {
		if _, exists := m[c]; !exists {
			m[c] = i
		}
	}
	return m
}

func indexCSVRows(rel string, rows [][]string) (hdr []string, rowKeys []string, ok bool) {
	if len(rows) < 3 {
		return nil, nil, false
	}
	hdr = rows[1]
	hIdx := headerIndexMap(hdr)

	var keyCols []string
	switch {
	case skillListTableSet[rel]:
		keyCols = []string{"SkillGroupId", "SkillEffectGroupingId", "SkillEffectIndex", "SkillSettingType"}
	case rel == "Skill/RandomSkillEffectSet.csv":
		keyCols = []string{"SetId", "Index", "SkillSettingType"}
	default:
		rule, exists := masterTableRules[rel]
		if !exists {
			return hdr, nil, false
		}
		keyCols = rule.keyCols
	}

	rowKeys = make([]string, len(rows))
	if len(keyCols) == 1 && keyCols[0] == "__ROW_INDEX__" {
		for ri := 2; ri < len(rows); ri++ {
			rowKeys[ri] = fmt.Sprintf("#%d", ri-2)
		}
		return hdr, rowKeys, true
	}
	if len(keyCols) >= 2 && keyCols[0] == "__GROUP_ORDINAL__" {
		grpIdx, exists := hIdx[keyCols[1]]
		if !exists {
			return hdr, nil, false
		}
		ordMap := map[string]int{}
		for ri := 2; ri < len(rows); ri++ {
			r := rows[ri]
			if grpIdx >= len(r) {
				continue
			}
			gv := r[grpIdx]
			ord := ordMap[gv]
			ordMap[gv] = ord + 1
			rowKeys[ri] = fmt.Sprintf("%s#%d", gv, ord)
		}
		return hdr, rowKeys, true
	}

	kIdxs := make([]int, len(keyCols))
	for i, kc := range keyCols {
		idx, exists := hIdx[kc]
		if !exists {
			return hdr, nil, false
		}
		kIdxs[i] = idx
	}
	parts := make([]string, len(kIdxs))
	for ri := 2; ri < len(rows); ri++ {
		r := rows[ri]
		valid := true
		for i, ki := range kIdxs {
			if ki >= len(r) {
				valid = false
				break
			}
			parts[i] = r[ki]
		}
		if valid {
			rowKeys[ri] = strings.Join(parts, "|")
		}
	}
	return hdr, rowKeys, true
}

func buildJATableLookup(jaZip *zip.Reader, rel string, pw []byte) map[string]map[string]string {
	if jaZip == nil {
		return nil
	}
	for _, f := range jaZip.File {
		if normalizeMasterCSVRel(f.Name) != rel {
			continue
		}
		raw, err := readZipCryptoEntry(f, pw)
		if err != nil {
			return nil
		}
		_, rows, err := parseCSVBytes(raw)
		if err != nil {
			return nil
		}
		hdr, rkeys, ok := indexCSVRows(rel, rows)
		if !ok {
			return nil
		}
		out := make(map[string]map[string]string, len(rows))
		for ri := 2; ri < len(rows); ri++ {
			rk := rkeys[ri]
			if rk == "" {
				continue
			}
			r := rows[ri]
			cols := make(map[string]string, len(hdr))
			for ci, cname := range hdr {
				if ci < len(r) {
					cols[cname] = r[ci]
				}
			}
			out[rk] = cols
		}
		return out
	}
	return nil
}

func applyCSVOverrides(rel string, rows [][]string, tableOverrides map[string]map[string]ResolvedCell, jaLookup map[string]map[string]string) int {
	hdr, rkeys, ok := indexCSVRows(rel, rows)
	if !ok {
		return 0
	}
	hIdx := headerIndexMap(hdr)
	isSkillList := skillListTableSet[rel]
	isRandomSkill := rel == "Skill/RandomSkillEffectSet.csv"
	var allowedTxtCols map[string]bool
	if !isSkillList && !isRandomSkill {
		rule, exists := masterTableRules[rel]
		if !exists {
			return 0
		}
		allowedTxtCols = make(map[string]bool, len(rule.txtCols))
		for _, c := range rule.txtCols {
			allowedTxtCols[c] = true
		}
	}
	stIdx := -1
	if isSkillList || isRandomSkill {
		if idx, exists := hIdx["SkillSettingType"]; exists {
			stIdx = idx
		} else {
			return 0
		}
	}

	applied := 0
	for ri := 2; ri < len(rows); ri++ {
		rk := rkeys[ri]
		if rk == "" {
			continue
		}
		colOverrides, hasRow := tableOverrides[rk]
		if !hasRow || len(colOverrides) == 0 {
			continue
		}
		r := rows[ri]

		if rel == "GroundRule/GroundRule.csv" && groundRuleKeepJP[rk] {
			continue
		}

		st := ""
		if isSkillList || isRandomSkill {
			if stIdx >= len(r) {
				continue
			}
			st = strings.TrimSpace(r[stIdx])
			if isSkillList && !skillListAllowedSettingTypes[st] {
				continue
			}
			if isRandomSkill && st != "20" {
				continue
			}
		}

		var jaRow map[string]string
		if jaLookup != nil {
			jaRow = jaLookup[rk]
		}

		for colName, cell := range colOverrides {
			if cell.Value == "" {
				continue
			}
			if isSkillList {
				if !strings.HasSuffix(colName, "SettingValue") {
					continue
				}
			} else if isRandomSkill {
				if !randomSkillValCols[colName] {
					continue
				}
			} else if !allowedTxtCols[colName] {
				continue
			}

			ci, exists := hIdx[colName]
			if !exists || ci >= len(r) {
				continue
			}
			orig := r[ci]

			// Dual numeric guard for Skill / RandomSkill / GroundRule
			if isSkillList || isRandomSkill || rel == "GroundRule/GroundRule.csv" {
				if isPureNumber(orig) || isPureNumber(cell.Value) {
					continue
				}
			}

			// Protect official existing translations when JA baseline is available.
			if jaRow != nil {
				if jaVal, hasJA := jaRow[colName]; hasJA && isProtectedOfficialCell(orig, jaVal, true) {
					continue
				}
			}

			marked := ApplyMasterAIMarker(rel, colName, st, cell.Value, cell.Source)
			if marked != orig {
				r[ci] = marked
				applied++
			}
		}
	}
	return applied
}

// BuildOverlayMasterZip rewrites only CSVs containing active overrides from officialZipBytes
// into a fresh PKWARE ZipCrypto archive (password ajR%Lv3x-_6W$c@E), copying untouched entries
// verbatim to keep runtime latency low.
func BuildOverlayMasterZip(officialZipBytes []byte, jaZipBytes []byte, overrides map[string]map[string]map[string]ResolvedCell) ([]byte, int, error) {
	pw := []byte(masterZipPassword)
	zr, err := zip.NewReader(bytes.NewReader(officialZipBytes), int64(len(officialZipBytes)))
	if err != nil {
		return nil, 0, fmt.Errorf("open official master zip: %w", err)
	}
	var jaReader *zip.Reader
	if len(jaZipBytes) > 0 {
		if jr, err2 := zip.NewReader(bytes.NewReader(jaZipBytes), int64(len(jaZipBytes))); err2 == nil {
			jaReader = jr
		}
	}

	// Normalize override keys by slash & EngageSkill alias
	normOverrides := make(map[string]map[string]map[string]ResolvedCell, len(overrides))
	for csvRel, rowMap := range overrides {
		normRel := normalizeMasterCSVRel(csvRel)
		dstRows, ok := normOverrides[normRel]
		if !ok {
			dstRows = make(map[string]map[string]ResolvedCell, len(rowMap))
			normOverrides[normRel] = dstRows
		}
		for rk, cols := range rowMap {
			dstCols, ok2 := dstRows[rk]
			if !ok2 {
				dstCols = make(map[string]ResolvedCell, len(cols))
				dstRows[rk] = dstCols
			}
			for cn, cell := range cols {
				dstCols[cn] = cell
			}
		}
	}

	entries := make([]rawZipEntry, 0, len(zr.File))
	totalApplied := 0

	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		normName := normalizeMasterCSVRel(f.Name)
		tableOv := normOverrides[normName]

		// Fast path: untouched file with no data descriptor -> copy raw encrypted bytes verbatim
		if len(tableOv) == 0 && (f.Flags&0x0008 == 0) {
			rc, err := f.OpenRaw()
			if err != nil {
				return nil, 0, fmt.Errorf("open raw %s: %w", f.Name, err)
			}
			rawPayload, err := io.ReadAll(rc)
			if err != nil {
				return nil, 0, fmt.Errorf("read raw %s: %w", f.Name, err)
			}
			entries = append(entries, rawZipEntry{
				name:     f.Name,
				flags:    f.Flags,
				method:   f.Method,
				modTime:  f.ModifiedTime,
				modDate:  f.ModifiedDate,
				crc:      f.CRC32,
				uncompSz: uint32(f.UncompressedSize64),
				payload:  rawPayload,
			})
			continue
		}

		plain, err := readZipCryptoEntry(f, pw)
		if err != nil {
			return nil, 0, err
		}
		if len(tableOv) > 0 && strings.HasSuffix(strings.ToLower(normName), ".csv") {
			hasBOM, rows, err := parseCSVBytes(plain)
			if err != nil {
				return nil, 0, fmt.Errorf("parse csv %s: %w", f.Name, err)
			}
			jaLookup := buildJATableLookup(jaReader, normName, pw)
			applied := applyCSVOverrides(normName, rows, tableOv, jaLookup)
			if applied > 0 {
				rebuilt, err := dumpCSVBytes(hasBOM, rows)
				if err != nil {
					return nil, 0, fmt.Errorf("dump csv %s: %w", f.Name, err)
				}
				plain = rebuilt
				totalApplied += applied
			}
		}
		entry, err := makeEncryptedRawZipEntry(f.Name, plain, pw)
		if err != nil {
			return nil, 0, fmt.Errorf("re-encrypt %s: %w", f.Name, err)
		}
		entries = append(entries, entry)
	}

	return writeRawZipArchive(entries), totalApplied, nil
}

// ResolveMasterOverrides returns effective csv_rel -> row_key -> col_name -> ResolvedCell
// along with a deterministic SHA-256 hex digest (empty string when no overrides apply).
func (m *TranslationOverlayManager) ResolveMasterOverrides(lang, configuredMode string) (map[string]map[string]map[string]ResolvedCell, string, string) {
	if m == nil {
		return nil, "official", ""
	}
	norm := normalizeLang(lang)
	if norm == "" || norm == "ja" {
		return nil, "official", ""
	}
	m.mu.Lock()
	eff := m.effectiveModeLocked(norm, configuredMode)
	if eff == "official" {
		m.mu.Unlock()
		return nil, "official", ""
	}
	lp := m.loadLangLocked(norm)
	aiPack := lp.ai
	humPack := lp.human
	m.mu.Unlock()

	out := map[string]map[string]map[string]ResolvedCell{}
	mergeLayer := func(p *TranslationPack, src OverlaySource) {
		if p == nil {
			return
		}
		for csvRel, rows := range p.Master {
			nRel := normalizeMasterCSVRel(csvRel)
			dstRows, ok := out[nRel]
			if !ok {
				dstRows = map[string]map[string]ResolvedCell{}
				out[nRel] = dstRows
			}
			for rk, cols := range rows {
				dstCols, ok2 := dstRows[rk]
				if !ok2 {
					dstCols = map[string]ResolvedCell{}
					dstRows[rk] = dstCols
				}
				for cn, val := range cols {
					if val != "" {
						dstCols[cn] = ResolvedCell{Value: val, Source: src}
					}
				}
			}
		}
	}
	if eff == "ai" && aiPack != nil {
		mergeLayer(aiPack.pack, SourceAI)
	}
	if (eff == "community" || eff == "ai") && humPack != nil {
		mergeLayer(humPack.pack, SourceHuman)
	}
	if len(out) == 0 {
		return nil, eff, ""
	}
	return out, eff, hashMasterOverrides(eff, out)
}

func hashMasterOverrides(mode string, ov map[string]map[string]map[string]ResolvedCell) string {
	h := sha256.New()
	_, _ = h.Write([]byte("master|" + mode + "\n"))
	csvs := make([]string, 0, len(ov))
	for c := range ov {
		csvs = append(csvs, c)
	}
	sort.Strings(csvs)
	for _, c := range csvs {
		rows := ov[c]
		rks := make([]string, 0, len(rows))
		for rk := range rows {
			rks = append(rks, rk)
		}
		sort.Strings(rks)
		for _, rk := range rks {
			cols := rows[rk]
			cns := make([]string, 0, len(cols))
			for cn := range cols {
				cns = append(cns, cn)
			}
			sort.Strings(cns)
			for _, cn := range cns {
				cell := cols[cn]
				_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00%s\n", c, rk, cn, cell.Source, cell.Value)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func uuidV4FromMD5(input string) string {
	sum := md5.Sum([]byte(input))
	sum[6] = (sum[6] & 0x0f) | 0x40 // version 4
	sum[8] = (sum[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// EffectiveMasterVersionGUID computes the MasterDataVersionGuid for lang.
// Returns the pure official GUID when lang == "ja", mode == "official", or no master overrides exist;
// otherwise returns deterministic UUIDv4(MD5("overlay:" + officialGUID + ":" + lang + ":" + mode + ":" + overlayHash)).
func (gs *GameState) EffectiveMasterVersionGUID(lang string) string {
	k := gs.langKey(lang)
	gs.mu.RLock()
	officialGUID := "60000000-0000-4000-8000-000000000001"
	if m, ok := gs.MasterMeta.Languages[k]; ok && m.GUID != "" {
		officialGUID = m.GUID
	}
	cfgMode := gs.Cfg.TranslationMode
	mgr := gs.I18n
	gs.mu.RUnlock()

	if k == "ja" || mgr == nil {
		return officialGUID
	}
	_, effMode, ovHash := mgr.ResolveMasterOverrides(k, cfgMode)
	if effMode == "official" || ovHash == "" {
		return officialGUID
	}
	return uuidV4FromMD5("overlay:" + officialGUID + ":" + k + ":" + effMode + ":" + ovHash)
}

// GetOrBuildOverlayMasterZip returns the cached or freshly built overlay Master ZIP for lang.
// Returns ("", nil, officialGUID, nil) when pure official ZIP should be served.
func (gs *GameState) GetOrBuildOverlayMasterZip(lang string) (string, []byte, string, error) {
	k := gs.langKey(lang)
	gs.mu.RLock()
	officialGUID := "60000000-0000-4000-8000-000000000001"
	zipFile := "master_" + gs.langFileSuffix(k) + ".zip"
	if m, ok := gs.MasterMeta.Languages[k]; ok {
		if m.GUID != "" {
			officialGUID = m.GUID
		}
		if m.ZipFile != "" {
			zipFile = m.ZipFile
		}
	}
	cfgMode := gs.Cfg.TranslationMode
	saveDir := gs.SaveDir
	coreFS := gs.CoreFS
	mgr := gs.I18n
	gs.mu.RUnlock()

	if k == "ja" || mgr == nil {
		return "", nil, officialGUID, nil
	}
	overrides, effMode, ovHash := mgr.ResolveMasterOverrides(k, cfgMode)
	if effMode == "official" || ovHash == "" {
		return "", nil, officialGUID, nil
	}

	guid := uuidV4FromMD5("overlay:" + officialGUID + ":" + k + ":" + effMode + ":" + ovHash)
	suffix := langToPackSuffix(k)
	hash12 := ovHash
	if len(hash12) > 12 {
		hash12 = hash12[:12]
	}
	cacheDir := filepath.Join(saveDir, "cache")
	cacheName := fmt.Sprintf("master_overlay_%s_%s_%s.zip", suffix, effMode, hash12)
	cachePath := filepath.Join(cacheDir, cacheName)

	if cached, err := os.ReadFile(cachePath); err == nil && len(cached) > 0 {
		return cachePath, cached, guid, nil
	}

	officialBytes, err := coreFS.ReadFile("master", zipFile)
	if err != nil {
		return "", nil, guid, err
	}
	jaBytes, _ := coreFS.ReadFile("master", "master_ja.zip")

	built, _, err := BuildOverlayMasterZip(officialBytes, jaBytes, overrides)
	if err != nil {
		return "", nil, guid, err
	}
	if err := writeAtomic(cachePath, built); err != nil {
		return "", built, guid, nil
	}
	cleanupOldMasterOverlayCache(cacheDir, suffix, cacheName)
	return cachePath, built, guid, nil
}

func cleanupOldMasterOverlayCache(cacheDir, langSuffix, keepName string) {
	prefix := "master_overlay_" + langSuffix + "_"
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".zip") && name != keepName {
			_ = os.Remove(filepath.Join(cacheDir, name))
		}
	}
}

// --- master_load_*.json In-Memory Overlay ---

type resolvedGachaField struct {
	val    string
	source OverlaySource
}

type resolvedGachaEntry struct {
	name    resolvedGachaField
	desc    resolvedGachaField
	tabName resolvedGachaField
}

func (m *TranslationOverlayManager) resolveMasterLoadOverrides(lang, configuredMode string) (
	effMode string,
	overlayHash string,
	gachaOv map[string]resolvedGachaEntry,
	charNames map[string]ResolvedCell,
) {
	if m == nil {
		return "official", "", nil, nil
	}
	norm := normalizeLang(lang)
	if norm == "" || norm == "ja" {
		return "official", "", nil, nil
	}
	m.mu.Lock()
	eff := m.effectiveModeLocked(norm, configuredMode)
	if eff == "official" {
		m.mu.Unlock()
		return "official", "", nil, nil
	}
	lp := m.loadLangLocked(norm)
	aiPack := lp.ai
	humPack := lp.human
	m.mu.Unlock()

	gachaOv = map[string]resolvedGachaEntry{}
	charNames = map[string]ResolvedCell{}

	applyLayer := func(p *TranslationPack, src OverlaySource) {
		if p == nil {
			return
		}
		for gid, g := range p.Gacha {
			cur := gachaOv[gid]
			if g.Name != "" {
				cur.name = resolvedGachaField{val: g.Name, source: src}
			}
			if g.Description != "" {
				cur.desc = resolvedGachaField{val: g.Description, source: src}
			}
			if g.TabName != "" {
				cur.tabName = resolvedGachaField{val: g.TabName, source: src}
			}
			gachaOv[gid] = cur
		}
		if rows, ok := p.Master["Character/Character.csv"]; ok {
			for cid, cols := range rows {
				if cn := cols["CharacterName"]; cn != "" {
					charNames[cid] = ResolvedCell{Value: cn, Source: src}
				}
			}
		}
	}

	if eff == "ai" && aiPack != nil {
		applyLayer(aiPack.pack, SourceAI)
	}
	if (eff == "community" || eff == "ai") && humPack != nil {
		applyLayer(humPack.pack, SourceHuman)
	}
	if len(gachaOv) == 0 && len(charNames) == 0 {
		return eff, "", nil, nil
	}

	h := sha256.New()
	_, _ = h.Write([]byte("master_load|" + eff + "\n"))
	gids := make([]string, 0, len(gachaOv))
	for gid := range gachaOv {
		gids = append(gids, gid)
	}
	sort.Strings(gids)
	for _, gid := range gids {
		g := gachaOv[gid]
		_, _ = fmt.Fprintf(h, "g|%s|%d:%s|%d:%s|%d:%s\n",
			gid, g.name.source, g.name.val, g.desc.source, g.desc.val, g.tabName.source, g.tabName.val)
	}
	cids := make([]string, 0, len(charNames))
	for cid := range charNames {
		cids = append(cids, cid)
	}
	sort.Strings(cids)
	for _, cid := range cids {
		c := charNames[cid]
		_, _ = fmt.Fprintf(h, "c|%s|%d:%s\n", cid, c.Source, c.Value)
	}
	return eff, hex.EncodeToString(h.Sum(nil)), gachaOv, charNames
}

func (m *TranslationOverlayManager) getJAMasterLoadBaseline() (map[string]GachaGroupOverlay, map[string]string) {
	m.jaGachaOnce.Do(func() {
		outGacha := map[string]GachaGroupOverlay{}
		outChar := map[string]string{}
		if m.coreFS != nil {
			if raw, err := m.coreFS.ReadFile("seed", "master_load_ja.json"); err == nil {
				var parsed struct {
					Result struct {
						MasterGacha struct {
							GachaGroup []struct {
								ID   string `json:"gacha_group_id"`
								Name string `json:"name"`
								Desc string `json:"description"`
								Tab  string `json:"gacha_tab_name"`
							} `json:"gacha_group"`
							FirstBasicTable []struct {
								RewardItemID string `json:"reward_item_id"`
								Name         string `json:"name"`
							} `json:"first_basic_table"`
						} `json:"master_gacha"`
					} `json:"result"`
				}
				if json.Unmarshal(raw, &parsed) == nil {
					for _, g := range parsed.Result.MasterGacha.GachaGroup {
						if g.ID != "" {
							outGacha[g.ID] = GachaGroupOverlay{
								Name:        g.Name,
								Description: g.Desc,
								TabName:     g.Tab,
							}
						}
					}
					for _, fb := range parsed.Result.MasterGacha.FirstBasicTable {
						if fb.RewardItemID != "" && fb.Name != "" {
							outChar[fb.RewardItemID] = fb.Name
						}
					}
				}
			}
		}
		m.jaGachaByID = outGacha
		m.jaCharByID = outChar
	})
	return m.jaGachaByID, m.jaCharByID
}

func (m *TranslationOverlayManager) applyMasterLoadOverlayToRoot(root map[string]any, gachaOv map[string]resolvedGachaEntry, charNames map[string]ResolvedCell) bool {
	if root == nil || (len(gachaOv) == 0 && len(charNames) == 0) {
		return false
	}
	res, ok := root["result"].(map[string]any)
	if !ok {
		return false
	}
	mg, ok := res["master_gacha"].(map[string]any)
	if !ok {
		return false
	}

	changed := false
	var jaGacha map[string]GachaGroupOverlay
	var jaChars map[string]string
	loadJA := func() {
		if jaGacha == nil {
			jaGacha, jaChars = m.getJAMasterLoadBaseline()
		}
	}
	canOverrideGachaField := func(gid, field, curVal string) bool {
		if curVal == "" || hasStrictKana(curVal) {
			return true
		}
		loadJA()
		if len(jaGacha) == 0 {
			return true
		}
		jg, exists := jaGacha[gid]
		if !exists {
			return true
		}
		var jaVal string
		switch field {
		case "name":
			jaVal = jg.Name
		case "description":
			jaVal = jg.Description
		case "gacha_tab_name":
			jaVal = jg.TabName
		}
		return !isProtectedOfficialCell(curVal, jaVal, true)
	}

	if len(gachaOv) > 0 {
		if ggs, ok := mg["gacha_group"].([]any); ok {
			for _, it := range ggs {
				gm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				gid := strField(gm, "gacha_group_id")
				ov, exists := gachaOv[gid]
				if !exists {
					continue
				}
				// Never touch button_setting, button_id, or structural keys.
				if ov.name.val != "" {
					cur, _ := gm["name"].(string)
					if canOverrideGachaField(gid, "name", cur) {
						gm["name"] = ov.name.val // short name: never prefixed/suffixed
						changed = true
					}
				}
				if ov.tabName.val != "" {
					cur, _ := gm["gacha_tab_name"].(string)
					if canOverrideGachaField(gid, "gacha_tab_name", cur) {
						gm["gacha_tab_name"] = ov.tabName.val // short tab name: never prefixed/suffixed
						changed = true
					}
				}
				if ov.desc.val != "" {
					cur, _ := gm["description"].(string)
					if canOverrideGachaField(gid, "description", cur) {
						val := ov.desc.val
						if ov.desc.source == SourceAI && !strings.Contains(val, "[AI機翻]") {
							val += aiGachaDescSuffix
						}
						gm["description"] = val
						changed = true
					}
				}
			}
		}
	}

	if len(charNames) > 0 {
		if fbt, ok := mg["first_basic_table"].([]any); ok {
			for _, it := range fbt {
				fm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				curName, _ := fm["name"].(string)
				if curName == "" {
					continue
				}
				rid := strField(fm, "reward_item_id")
				if cell, exists := charNames[rid]; exists && cell.Value != "" {
					if !hasStrictKana(curName) {
						loadJA()
						if jaName, ok := jaChars[rid]; ok && isProtectedOfficialCell(curName, jaName, true) {
							continue
						}
					}
					fm["name"] = cell.Value // character short name: never prefixed/suffixed
					changed = true
				}
			}
		}
	}
	return changed
}

// --- Console Status, Mode, Sync & Import APIs ---

func packStatusOf(lp *loadedPack) TranslationPackStatus {
	if lp == nil || lp.pack == nil {
		return TranslationPackStatus{
			Installed: false,
			Source:    "none",
		}
	}
	return TranslationPackStatus{
		Installed:     true,
		Source:        lp.source,
		Version:       lp.pack.Version,
		ScenarioFiles: lp.pack.Stats.ScenarioFiles,
		ScenarioLines: lp.pack.Stats.ScenarioLines,
		MasterCells:   lp.pack.Stats.MasterCells,
		GachaFields:   lp.pack.Stats.GachaFields,
		UpdatedAt:     lp.updatedAt,
	}
}

func collectPackEntryKeys(p *TranslationPack) map[string]struct{} {
	keys := map[string]struct{}{}
	if p == nil {
		return keys
	}
	for sid, lines := range p.Scenarios {
		for ord := range lines {
			keys["s|"+sid+"|"+ord] = struct{}{}
		}
	}
	for csvRel, rows := range p.Master {
		nRel := normalizeMasterCSVRel(csvRel)
		for rk, cols := range rows {
			for cn := range cols {
				keys["m|"+nRel+"|"+rk+"|"+cn] = struct{}{}
			}
		}
	}
	for gid, g := range p.Gacha {
		if g.Name != "" {
			keys["g|"+gid+"|name"] = struct{}{}
		}
		if g.Description != "" {
			keys["g|"+gid+"|description"] = struct{}{}
		}
		if g.TabName != "" {
			keys["g|"+gid+"|tab_name"] = struct{}{}
		}
	}
	return keys
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// TranslationStatus computes the full GET /console/api/translations/status response.
func (gs *GameState) TranslationStatus() TranslationStatusResponse {
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	cfgMode := normalizeTranslationMode(gs.Cfg.TranslationMode)
	commURL := gs.Cfg.CommunityTransURL
	mgr := gs.I18n
	gs.mu.RUnlock()

	if lang == "ja" || mgr == nil {
		return TranslationStatusResponse{
			Language:       lang,
			Supported:      false,
			Mode:           "official",
			ConfiguredMode: cfgMode,
			CommunityURL:   commURL,
			AIPack:         TranslationPackStatus{Installed: false, Source: "none"},
			CommunityPack:  TranslationPackStatus{Installed: false, Source: "none"},
			Coverage: TranslationCoverageStatus{
				OfficialPct:  100.0,
				HumanEntries: 0,
				AIEntries:    0,
				TotalMissing: 0,
				EffectivePct: 100.0,
			},
		}
	}

	mgr.mu.Lock()
	lp := mgr.loadLangLocked(lang)
	effMode := mgr.effectiveModeLocked(lang, cfgMode)
	aiLoaded := lp.ai
	humLoaded := lp.human
	mgr.mu.Unlock()

	var aiKeys, humKeys map[string]struct{}
	if aiLoaded != nil {
		aiKeys = collectPackEntryKeys(aiLoaded.pack)
	}
	if humLoaded != nil {
		humKeys = collectPackEntryKeys(humLoaded.pack)
	}

	humanEntries := 0
	aiEntries := 0
	switch effMode {
	case "community":
		humanEntries = len(humKeys)
	case "ai":
		humanEntries = len(humKeys)
		for k := range aiKeys {
			if _, overridden := humKeys[k]; !overridden {
				aiEntries++
			}
		}
	}

	totalMissing := 0
	if aiLoaded != nil && aiLoaded.pack != nil && aiLoaded.pack.Stats.TotalMissingBaseline > totalMissing {
		totalMissing = aiLoaded.pack.Stats.TotalMissingBaseline
	}
	if humLoaded != nil && humLoaded.pack != nil && humLoaded.pack.Stats.TotalMissingBaseline > totalMissing {
		totalMissing = humLoaded.pack.Stats.TotalMissingBaseline
	}
	// Union of all installed keys as a floor when baseline metadata is omitted.
	unionAll := len(humKeys)
	for k := range aiKeys {
		if _, exists := humKeys[k]; !exists {
			unionAll++
		}
	}
	if unionAll > totalMissing {
		totalMissing = unionAll
	}

	officialPct := defaultOfficialBasePct
	effectivePct := defaultOfficialBasePct
	if totalMissing > 0 {
		covered := humanEntries + aiEntries
		if covered > totalMissing {
			covered = totalMissing
		}
		denom := defaultOfficialEntriesBase + float64(totalMissing)
		officialPct = round1(100.0 * defaultOfficialEntriesBase / denom)
		effectivePct = round1(100.0 * (defaultOfficialEntriesBase + float64(covered)) / denom)
		if covered == totalMissing {
			effectivePct = 100.0
		}
		if effectivePct > 100.0 {
			effectivePct = 100.0
		}
	}

	return TranslationStatusResponse{
		Language:       lang,
		Supported:      true,
		Mode:           effMode,
		ConfiguredMode: cfgMode,
		CommunityURL:   commURL,
		AIPack:         packStatusOf(aiLoaded),
		CommunityPack:  packStatusOf(humLoaded),
		Coverage: TranslationCoverageStatus{
			OfficialPct:  officialPct,
			HumanEntries: humanEntries,
			AIEntries:    aiEntries,
			TotalMissing: totalMissing,
			EffectivePct: effectivePct,
		},
	}
}

func (gs *GameState) invalidateTranslationCachesLocked() {
	gs.MasterCache = map[string][]byte{}
}

// singleTransFile matches legeclo_trans_v1 single-file JSON for translator quick-import testing.
type singleTransFile struct {
	Schema    string                     `json:"schema"`
	Layer     string                     `json:"layer"`
	Lang      string                     `json:"lang"`
	Category  string                     `json:"category"`
	FileID    string                     `json:"file_id"`
	UpdatedAt string                     `json:"updated_at"`
	Entries   map[string]json.RawMessage `json:"entries"`
}

func firstNonNilStrPtr(ptrs ...*string) *string {
	for _, p := range ptrs {
		if p != nil {
			return p
		}
	}
	return nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func mergeSingleTransIntoPack(target *TranslationPack, doc *singleTransFile) (int, error) {
	if target.Scenarios == nil {
		target.Scenarios = map[string]map[string]ScenarioLineOverlay{}
	}
	if target.Master == nil {
		target.Master = map[string]map[string]map[string]string{}
	}
	if target.Gacha == nil {
		target.Gacha = map[string]GachaGroupOverlay{}
	}

	effLang := normalizeLang(doc.Lang)
	if effLang == "" {
		effLang = normalizeLang(target.Lang)
	}
	preferEN := effLang == "en"

	merged := 0
	switch doc.Category {
	case "scenario":
		if strings.TrimSpace(doc.FileID) == "" {
			return 0, errors.New("scenario file_id is required")
		}
		bucket, ok := target.Scenarios[doc.FileID]
		if !ok {
			bucket = map[string]ScenarioLineOverlay{}
			target.Scenarios[doc.FileID] = bucket
		}
		for _, rawEntry := range doc.Entries {
			var rec struct {
				Ord       *int    `json:"ord"`
				SpeakerTW *string `json:"speaker_tw"`
				SpeakerEN *string `json:"speaker_en"`
				SpeakerS  *string `json:"s"`
				TW        *string `json:"tw"`
				EN        *string `json:"en"`
				TextT     *string `json:"t"`
			}
			if err := json.Unmarshal(rawEntry, &rec); err != nil || rec.Ord == nil || *rec.Ord < 0 {
				continue
			}
			var spk, txt *string
			if preferEN {
				spk = firstNonNilStrPtr(rec.SpeakerEN, rec.SpeakerTW, rec.SpeakerS)
				txt = firstNonNilStrPtr(rec.EN, rec.TW, rec.TextT)
			} else {
				spk = firstNonNilStrPtr(rec.SpeakerTW, rec.SpeakerEN, rec.SpeakerS)
				txt = firstNonNilStrPtr(rec.TW, rec.EN, rec.TextT)
			}
			if spk == nil && txt == nil {
				continue
			}
			bucket[strconv.Itoa(*rec.Ord)] = ScenarioLineOverlay{
				Speaker: spk,
				Text:    txt,
			}
			merged++
		}
	case "master":
		for _, rawEntry := range doc.Entries {
			var rec struct {
				CSVRel  string `json:"csv_rel"`
				RowKey  string `json:"row_key"`
				ColName string `json:"col_name"`
				TW      string `json:"tw"`
				EN      string `json:"en"`
				Val     string `json:"val"`
			}
			if err := json.Unmarshal(rawEntry, &rec); err != nil {
				continue
			}
			var val string
			if preferEN {
				val = firstNonEmptyStr(rec.EN, rec.TW, rec.Val)
			} else {
				val = firstNonEmptyStr(rec.TW, rec.EN, rec.Val)
			}
			if rec.CSVRel == "" || rec.RowKey == "" || rec.ColName == "" || val == "" {
				continue
			}
			nRel := normalizeMasterCSVRel(rec.CSVRel)
			rows, ok := target.Master[nRel]
			if !ok {
				rows = map[string]map[string]string{}
				target.Master[nRel] = rows
			}
			cols, ok2 := rows[rec.RowKey]
			if !ok2 {
				cols = map[string]string{}
				rows[rec.RowKey] = cols
			}
			cols[rec.ColName] = val
			merged++
		}
	case "gacha":
		for _, rawEntry := range doc.Entries {
			var rec struct {
				GachaGroupID string `json:"gacha_group_id"`
				Field        string `json:"field"`
				TW           string `json:"tw"`
				EN           string `json:"en"`
			}
			if err := json.Unmarshal(rawEntry, &rec); err != nil {
				continue
			}
			var val string
			if preferEN {
				val = firstNonEmptyStr(rec.EN, rec.TW)
			} else {
				val = firstNonEmptyStr(rec.TW, rec.EN)
			}
			if rec.GachaGroupID == "" || rec.Field == "" || val == "" {
				continue
			}
			g := target.Gacha[rec.GachaGroupID]
			switch rec.Field {
			case "name":
				g.Name = val
			case "description":
				g.Description = val
			case "gacha_tab_name", "tab_name":
				g.TabName = val
			default:
				continue
			}
			target.Gacha[rec.GachaGroupID] = g
			merged++
		}
	default:
		return 0, fmt.Errorf("unsupported category %q", doc.Category)
	}
	target.recomputeStats()
	now := time.Now().UTC()
	target.Version = "local-" + now.Format("20060102-150405")
	if doc.UpdatedAt != "" {
		target.GeneratedAt = doc.UpdatedAt
	} else {
		target.GeneratedAt = now.Format(time.RFC3339)
	}
	return merged, nil
}

func (gs *GameState) handleTranslationsConsoleAPI(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/console/api/translations/status":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		writeJSON(w, http.StatusOK, gs.TranslationStatus())

	case "/console/api/translations/mode":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_JSON"})
			return
		}
		normMode := normalizeTranslationMode(req.Mode)
		if req.Mode != "" && normMode == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_MODE"})
			return
		}
		gs.mu.Lock()
		gs.Cfg.TranslationMode = normMode
		lang := gs.langKey(gs.Cfg.Language)
		gs.invalidateTranslationCachesLocked()
		_ = gs.saveConfigLocked()
		gs.writeHookIniLocked()
		mgr := gs.I18n
		gs.mu.Unlock()

		if mgr != nil {
			mgr.Reload(lang)
		}
		gs.PurgeStaleCachedOverlayFiles("")
		// Warm / verify overlay master cache synchronously when switching into an active overlay mode
		if lang != "ja" && normMode != "official" {
			_, _, _, _ = gs.GetOrBuildOverlayMasterZip(lang)
		}
		writeJSON(w, http.StatusOK, gs.TranslationStatus())

	case "/console/api/translations/config":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			CommunityTransURL string `json:"community_trans_url"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_JSON"})
			return
		}
		urlVal := strings.TrimSpace(req.CommunityTransURL)
		if urlVal != "" {
			if verr := validateExternalURL(urlVal); verr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_EXTERNAL_URL", "detail": verr.Error()})
				return
			}
		}
		gs.mu.Lock()
		if urlVal == "" {
			gs.Cfg.CommunityTransURL = ""
			gs.Cfg.CommunityTransURLCleared = true
		} else {
			gs.Cfg.CommunityTransURL = urlVal
			gs.Cfg.CommunityTransURLCleared = false
		}
		_ = gs.saveConfigLocked()
		cfgCopy := gs.Cfg
		if cfgCopy.GachaPinnedIDs != nil {
			cfgCopy.GachaPinnedIDs = append([]string(nil), cfgCopy.GachaPinnedIDs...)
		}
		gs.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"config":       cfgCopy,
			"translations": gs.TranslationStatus(),
		})

	case "/console/api/translations/sync":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			URL    string `json:"url"`
			SHA256 string `json:"sha256"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		}
		gs.mu.RLock()
		lang := gs.langKey(gs.Cfg.Language)
		syncURL := strings.TrimSpace(req.URL)
		if syncURL == "" {
			syncURL = strings.TrimSpace(gs.Cfg.CommunityTransURL)
		}
		saveDir := gs.SaveDir
		mgr := gs.I18n
		gs.mu.RUnlock()

		if syncURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "COMMUNITY_URL_NOT_CONFIGURED"})
			return
		}
		if verr := validateExternalURL(syncURL); verr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_EXTERNAL_URL", "detail": verr.Error()})
			return
		}
		if lang == "ja" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LANGUAGE_NOT_SUPPORTED"})
			return
		}

		client := NewOutboundHTTPClient(30*time.Second, true)
		resp, err := client.Get(syncURL)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "SYNC_FETCH_FAILED", "detail": err.Error()})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": fmt.Sprintf("SYNC_HTTP_%d", resp.StatusCode)})
			return
		}
		const maxSyncPackBytes = 64 << 20
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSyncPackBytes+1))
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "SYNC_READ_FAILED", "detail": err.Error()})
			return
		}
		if len(raw) > maxSyncPackBytes {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "PACK_TOO_LARGE"})
			return
		}
		if len(raw) < 2 || raw[0] != 0x1f || raw[1] != 0x8b {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_GZIP"})
			return
		}
		expectedSHA := strings.TrimSpace(req.SHA256)
		if expectedSHA != "" {
			got := sha256.Sum256(raw)
			if !strings.EqualFold(hex.EncodeToString(got[:]), expectedSHA) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "SHA256_MISMATCH"})
				return
			}
		}

		pack, err := decodePackBytes(raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_PACK", "detail": err.Error()})
			return
		}
		if !isHumanLayer(pack.Layer) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LAYER_MISMATCH_AI_REJECTED"})
			return
		}
		if pack.Lang != "" && normalizeLang(pack.Lang) != lang {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LANG_MISMATCH"})
			return
		}

		dstPath := filepath.Join(saveDir, "translations", "community_"+langToPackSuffix(lang)+".lctrans.gz")
		if mgr != nil {
			mgr.ioMu.Lock()
		}
		if err := writeAtomic(dstPath, raw); err != nil {
			if mgr != nil {
				mgr.ioMu.Unlock()
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "WRITE_FAILED", "detail": err.Error()})
			return
		}

		gs.mu.Lock()
		if strings.TrimSpace(req.URL) != "" {
			gs.Cfg.CommunityTransURL = syncURL
			gs.Cfg.CommunityTransURLCleared = false
			_ = gs.saveConfigLocked()
		}
		tMode := gs.Cfg.TranslationMode
		gs.invalidateTranslationCachesLocked()
		gs.mu.Unlock()

		if mgr != nil {
			mgr.Reload(lang)
			mgr.ioMu.Unlock()
		}
		gs.PurgeStaleCachedOverlayFiles("")
		if lang != "ja" && tMode != "official" {
			_, _, _, _ = gs.GetOrBuildOverlayMasterZip(lang)
		}
		writeJSON(w, http.StatusOK, gs.TranslationStatus())

	case "/console/api/translations/import":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		targetLayerQ := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("layer")))
		if targetLayerQ == "" {
			targetLayerQ = "community"
		}
		var targetIsAI bool
		switch targetLayerQ {
		case "community", "human":
			targetIsAI = false
		case "ai":
			targetIsAI = true
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_LAYER"})
			return
		}
		gs.handleTranslationImport(w, r, targetIsAI, false)

	case "/console/api/translations/import_ai":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		gs.handleTranslationImport(w, r, true, true)

	case "/console/api/translations/clear":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			Layer string `json:"layer"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_JSON"})
			return
		}
		layer := strings.ToLower(strings.TrimSpace(req.Layer))
		if layer != "ai" && layer != "community" && layer != "all" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_LAYER"})
			return
		}
		gs.mu.RLock()
		mgr := gs.I18n
		gs.mu.RUnlock()

		if mgr != nil {
			mgr.ioMu.Lock()
		}
		gs.mu.Lock()
		lang := gs.langKey(gs.Cfg.Language)
		saveDir := gs.SaveDir
		tMode := gs.Cfg.TranslationMode
		suffixes := []string{langToPackSuffix(lang)}
		if lang == "ja" {
			suffixes = []string{"zh_tw", "en"}
		}
		transDir := filepath.Join(saveDir, "translations")
		for _, suf := range suffixes {
			if layer == "ai" || layer == "all" {
				_ = os.Remove(filepath.Join(transDir, "ai_"+suf+".lctrans.gz"))
			}
			if layer == "community" || layer == "all" {
				_ = os.Remove(filepath.Join(transDir, "community_"+suf+".lctrans.gz"))
			}
		}
		gs.invalidateTranslationCachesLocked()
		gs.mu.Unlock()

		if mgr != nil {
			mgr.Reload(lang)
			mgr.ioMu.Unlock()
		}
		gs.PurgeStaleCachedOverlayFiles("")
		if lang != "ja" && tMode != "official" {
			_, _, _, _ = gs.GetOrBuildOverlayMasterZip(lang)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"translations": gs.TranslationStatus(),
		})

	default:
		http.NotFound(w, r)
	}
}

func (gs *GameState) handleTranslationImport(w http.ResponseWriter, r *http.Request, targetIsAI bool, wrapOK bool) {
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	saveDir := gs.SaveDir
	mgr := gs.I18n
	tMode := gs.Cfg.TranslationMode
	gs.mu.RUnlock()

	if lang == "ja" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LANGUAGE_NOT_SUPPORTED"})
		return
	}

	raw, err := readUploadPayload(r, 64<<20)
	if err != nil || len(raw) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "EMPTY_OR_INVALID_UPLOAD"})
		return
	}

	jsonBytes := raw
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_GZIP"})
			return
		}
		unpacked, err := io.ReadAll(io.LimitReader(gr, 128<<20))
		_ = gr.Close()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_GZIP"})
			return
		}
		jsonBytes = unpacked
	}

	var probe struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(jsonBytes, &probe); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_JSON"})
		return
	}

	prefix := "community"
	if targetIsAI {
		prefix = "ai"
	}
	dstPath := filepath.Join(saveDir, "translations", prefix+"_"+langToPackSuffix(lang)+".lctrans.gz")

	if mgr != nil {
		mgr.ioMu.Lock()
	}
	ioLocked := mgr != nil
	unlockIO := func() {
		if ioLocked {
			mgr.ioMu.Unlock()
			ioLocked = false
		}
	}
	defer unlockIO()

	switch probe.Schema {
	case "legeclo_pack_v1":
		pack, err := decodePackBytes(jsonBytes)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_PACK", "detail": err.Error()})
			return
		}
		if targetIsAI {
			if !isAILayer(pack.Layer) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LAYER_MISMATCH"})
				return
			}
		} else {
			if !isHumanLayer(pack.Layer) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LAYER_MISMATCH_AI_REJECTED"})
				return
			}
		}
		if pack.Lang != "" && normalizeLang(pack.Lang) != lang {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LANG_MISMATCH"})
			return
		}
		pack.recomputeStats()
		gzBytes, err := encodePackGzip(pack)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "ENCODE_FAILED"})
			return
		}
		if err := writeAtomic(dstPath, gzBytes); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "WRITE_FAILED", "detail": err.Error()})
			return
		}

	case "legeclo_trans_v1":
		var doc singleTransFile
		if err := json.Unmarshal(jsonBytes, &doc); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_TRANS_FILE"})
			return
		}
		if targetIsAI {
			if !isAILayer(doc.Layer) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LAYER_MISMATCH"})
				return
			}
		} else {
			if !isHumanLayer(doc.Layer) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LAYER_MISMATCH_AI_REJECTED"})
				return
			}
		}
		if doc.Lang != "" && normalizeLang(doc.Lang) != lang {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LANG_MISMATCH"})
			return
		}

		var targetPack *TranslationPack
		if existingRaw, err := os.ReadFile(dstPath); err == nil {
			if existing, err2 := decodePackBytes(existingRaw); err2 == nil {
				if (targetIsAI && isAILayer(existing.Layer)) || (!targetIsAI && isHumanLayer(existing.Layer)) {
					targetPack = existing
				}
			}
		}
		if targetPack == nil {
			layerName := "human"
			if targetIsAI {
				layerName = "ai"
			}
			targetPack = &TranslationPack{
				Schema:    "legeclo_pack_v1",
				Layer:     layerName,
				Lang:      lang,
				Scenarios: map[string]map[string]ScenarioLineOverlay{},
				Master:    map[string]map[string]map[string]string{},
				Gacha:     map[string]GachaGroupOverlay{},
			}
		}
		if _, err := mergeSingleTransIntoPack(targetPack, &doc); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "MERGE_FAILED", "detail": err.Error()})
			return
		}
		gzBytes, err := encodePackGzip(targetPack)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "ENCODE_FAILED"})
			return
		}
		if err := writeAtomic(dstPath, gzBytes); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "WRITE_FAILED", "detail": err.Error()})
			return
		}

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_SCHEMA"})
		return
	}

	gs.mu.Lock()
	gs.invalidateTranslationCachesLocked()
	gs.mu.Unlock()

	if mgr != nil {
		mgr.Reload(lang)
	}
	unlockIO()
	gs.PurgeStaleCachedOverlayFiles("")
	if lang != "ja" && tMode != "official" {
		_, _, _, _ = gs.GetOrBuildOverlayMasterZip(lang)
	}
	if wrapOK {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"translations": gs.TranslationStatus(),
		})
		return
	}
	writeJSON(w, http.StatusOK, gs.TranslationStatus())
}

func readUploadPayload(r *http.Request, limit int64) ([]byte, error) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(limit); err != nil {
			return nil, err
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, limit))
	}
	return io.ReadAll(io.LimitReader(r.Body, limit))
}
