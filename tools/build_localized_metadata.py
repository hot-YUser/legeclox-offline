#!/usr/bin/env python3
"""
Build trilingual 5.1.0 IL2CPP global-metadata.dat files (Android & PC) from official
JP 5.1.0, TW 4.3.0, and EN 4.3.0 builds with ZERO self-translation.

Method:
  1. Parse IL2CPP v31 global-metadata.dat + ARM64 ELF libil2cpp.so for JP 5.1.0,
     TW 4.3.0, and EN 4.3.0.
  2. Locate all StringLiteral globals in .data (0xA0000001 + 2*idx) and all
     CodeGenModule method pointers across every assembly.
  3. Extract method-body StringLiteral usages (excluding the SHA-1-ordered
     il2cpp_codegen_initialize_runtime_metadata init block) plus .data.rel.ro
     switch lookup tables in exact case order.
  4. Pair JP CJK literals 1:1 with official TW / EN literals by matching exact
     method signatures + non-CJK anchor alignment + placeholder safety ({0}, {1}...).
     Any JP 4.4-5.1 new literal or uncertain match conservatively remains JP.
  5. Emit generated/core_lang/{android,pc}/{ja,zh-TW,en}/global-metadata.dat
     (ja untouched verbatim copy) + audit JSON report.
"""

import json
import os
import re
import shutil
import struct
import zipfile
from collections import defaultdict
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE = Path(_archive_env) if _archive_env else (REPO.parent / "archive")

JP_APK = ARCHIVE / "server_data" / "apks" / "jp_dmm_x_5.1.0.apk"
TW_APK = ARCHIVE / "server_data" / "apks" / "tw_erolabs_el_tw_4.3.0.apk"
EN_APK = ARCHIVE / "server_data" / "apks" / "erolabs_1020_14_1_LegendCloverX.apk"
JP_PC_META = ARCHIVE / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "il2cpp_data" / "Metadata" / "global-metadata.dat"

OUT_ROOT = REPO / "generated" / "core_lang"

CJK_RE = re.compile(r"[\u3040-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uff01-\uff60]")
PH_RE = re.compile(r"\{[0-9]+(?::[^}]*)?\}")
# Strings that look like code/URL/asset paths rather than localized prose
URL_OR_PARAM_RE = re.compile(r"^(?:https?://|mailto:|&[a-zA-Z0-9_]+=|\?[a-zA-Z0-9_]+=|Assets/|Resources/)")


def parse_metadata_literals(md: bytes) -> list[str]:
    magic, ver = struct.unpack_from("<II", md, 0)
    assert magic == 0xFAB11BAF and ver == 31, f"Unexpected metadata magic={hex(magic)} ver={ver}"
    sl_off, sl_sz, sld_off, _ = struct.unpack_from("<4i", md, 8)
    literals = []
    for i in range(sl_sz // 8):
        ln, di = struct.unpack_from("<Ii", md, sl_off + i * 8)
        literals.append(md[sld_off + di : sld_off + di + ln].decode("utf-8", "replace"))
    return literals


def load_apk_method_usages(label: str, apk_path: Path):
    with zipfile.ZipFile(apk_path) as z:
        so = z.read("lib/arm64-v8a/libil2cpp.so")
        md = z.read("assets/bin/Data/Managed/Metadata/global-metadata.dat")

    fields = struct.unpack_from("<64i", md, 0)
    sl_off, sl_sz = fields[2], fields[3]
    sld_off, _ = fields[4], fields[5]
    str_off = fields[6]
    meth_off = fields[12]
    nt_off, nt_sz = fields[32], fields[33]
    td_off, td_sz = fields[40], fields[41]
    img_off, img_sz = fields[42], fields[43]

    def get_cstr(idx: int) -> str:
        p = str_off + idx
        e = md.find(b"\x00", p)
        return md[p:e].decode("utf-8", "replace")

    literals = parse_metadata_literals(md)

    total_types = td_sz // 88
    td_info = {}
    parent_of = {}
    for ti in range(total_types):
        base = td_off + ti * 88
        n_idx, ns_idx = struct.unpack_from("<2i", md, base)
        m_start = struct.unpack_from("<i", md, base + 36)[0]
        nt_start = struct.unpack_from("<i", md, base + 48)[0]
        m_cnt = struct.unpack_from("<H", md, base + 64)[0]
        nt_cnt = struct.unpack_from("<H", md, base + 72)[0]
        td_info[ti] = (get_cstr(ns_idx), get_cstr(n_idx), m_start, m_cnt)
        if nt_start >= 0 and nt_cnt > 0:
            for j in range(nt_cnt):
                child_ti = struct.unpack_from("<i", md, nt_off + (nt_start + j) * 4)[0]
                if 0 <= child_ti < total_types:
                    parent_of[child_ti] = ti

    def full_type_name(ti: int) -> str:
        parts, cur, seen = [], ti, set()
        while cur in td_info and cur not in seen:
            seen.add(cur)
            ns, nm, _, _ = td_info[cur]
            parts.append(nm)
            par = parent_of.get(cur, -1)
            if par < 0:
                return (ns + "." if ns else "") + "+".join(reversed(parts))
            cur = par
        return "+".join(reversed(parts))

    imgs = []
    for i in range(img_sz // 40):
        vals = struct.unpack_from("<10i", md, img_off + i * 40)
        imgs.append((get_cstr(vals[0]), vals[2], vals[3]))

    # Parse ELF64 sections
    e_shoff = struct.unpack_from("<Q", so, 40)[0]
    e_shentsize, e_shnum, e_shstrndx = struct.unpack_from("<HHH", so, 58)
    shstr_off = struct.unpack_from("<Q", so, e_shoff + e_shstrndx * e_shentsize + 24)[0]
    secs = {}
    for i in range(e_shnum):
        sh = struct.unpack_from("<IIQQQQIIQQ", so, e_shoff + i * e_shentsize)
        name = so[shstr_off + sh[0] : so.find(b"\x00", shstr_off + sh[0])].decode("ascii", "ignore")
        secs[name] = (sh[3], sh[4], sh[5])

    d_va, d_off, d_sz = secs[".data"]
    max_tok = 0xA0000001 + 2 * (len(literals) - 1)
    va_to_sl = {}
    for i, v in enumerate(struct.unpack_from(f"<{d_sz // 8}Q", so, d_off)):
        if 0xA0000001 <= v <= max_tok and (v & 1) == 1:
            va_to_sl[d_va + i * 8] = (v - 0xA0000001) >> 1

    rela_va, rela_off, rela_sz = secs[".rela.dyn"]
    rel_map = {}
    for r_off_v, r_info, r_add in struct.iter_unpack("<QQq", so[rela_off : rela_off + rela_sz]):
        if (r_info & 0xFFFFFFFF) == 1027:  # R_AARCH64_RELATIVE
            rel_map[r_off_v] = r_add

    got_va, got_off, got_sz = secs[".got"]
    got_to_sl = {
        gva: va_to_sl[tgt]
        for gva, tgt in rel_map.items()
        if got_va <= gva < got_va + got_sz and tgt in va_to_sl
    }

    dr_va, dr_off, dr_sz = secs[".data.rel.ro"]
    # Identify .data.rel.ro switch tables pointing directly to StringLiteral globals
    dr_sl_slots = {
        k: va_to_sl[v]
        for k, v in rel_map.items()
        if dr_va <= k < dr_va + dr_sz and v in va_to_sl
    }
    dr_sl_pages = {k & ~0xFFF for k in dr_sl_slots}

    all_pages = {va & ~0xFFF for va in va_to_sl} | {va & ~0xFFF for va in got_to_sl} | dr_sl_pages

    r_va, r_off, r_sz = secs[".rodata"]
    il_va, il_off, il_sz = secs["il2cpp"]
    all_code_vas = sorted({tgt for tgt in rel_map.values() if il_va <= tgt < il_va + il_sz and (tgt & 3) == 0})
    va_next = {all_code_vas[i]: all_code_vas[i + 1] for i in range(len(all_code_vas) - 1)}
    va_next[all_code_vas[-1]] = il_va + il_sz

    inv_rel = defaultdict(list)
    for k, v in rel_map.items():
        if dr_va <= k < dr_va + dr_sz:
            inv_rel[v].append(k)

    bl_after_sl = defaultdict(int)
    raw_method_events = {}
    switch_tables = {}

    for img_name, ts, tc in imgs:
        p = so.find(img_name.encode() + b"\x00", r_off, r_off + r_sz)
        if p < 0:
            continue
        s_va = r_va + (p - r_off)
        cgms = inv_rel.get(s_va, [])
        if not cgms:
            continue
        cgm_va = cgms[0]
        mp_cnt = struct.unpack_from("<I", so, dr_off + (cgm_va - dr_va) + 8)[0]
        mp_arr_va = rel_map.get(cgm_va + 16, 0)
        if not mp_arr_va or mp_cnt == 0:
            continue
        rid_to_va = {}
        for i in range(mp_cnt):
            fn_va = rel_map.get(mp_arr_va + i * 8, 0)
            if fn_va:
                rid_to_va[i + 1] = fn_va

        for ti in range(ts, ts + tc):
            _, _, m_start, m_cnt = td_info[ti]
            if m_start < 0 or m_cnt <= 0:
                continue
            tname = full_type_name(ti)
            for k in range(m_cnt):
                mb = meth_off + (m_start + k) * 36
                n_idx, _, _, _, _, _, token, _, _, _, p_cnt = struct.unpack_from("<7I4H", md, mb)
                rid = token & 0x00FFFFFF
                fn_va = rid_to_va.get(rid)
                if not fn_va or not (il_va <= fn_va < il_va + il_sz):
                    continue
                end_va = min(va_next.get(fn_va, fn_va + 0x4000), fn_va + 0x20000)
                n_ins = (end_va - fn_va) // 4
                if n_ins <= 0:
                    continue
                insns = struct.unpack_from(f"<{n_ins}I", so, il_off + (fn_va - il_va))
                events = []
                tables = []
                reg_page = {}
                for idx_i, w in enumerate(insns):
                    if (w & 0x9F000000) == 0x90000000:  # ADRP
                        pc = fn_va + idx_i * 4
                        imm = (((w >> 5) & 0x7FFFF) << 2) | ((w >> 29) & 3)
                        if imm & (1 << 20):
                            imm -= 1 << 21
                        page = (pc & ~0xFFF) + (imm << 12)
                        rd = w & 0x1F
                        if page in all_pages:
                            reg_page[rd] = page
                        else:
                            reg_page.pop(rd, None)
                    elif (w & 0xFFC00000) == 0x91000000:  # ADD Xd, Xn, #imm12
                        rn = (w >> 5) & 0x1F
                        rd = w & 0x1F
                        if rn in reg_page:
                            cand = reg_page[rn] + ((w >> 10) & 0xFFF)
                            if cand in va_to_sl:
                                bl_tgt = None
                                if idx_i + 1 < n_ins and (insns[idx_i + 1] & 0xFC000000) == 0x94000000:
                                    bimm = insns[idx_i + 1] & 0x03FFFFFF
                                    if bimm & (1 << 25):
                                        bimm -= 1 << 26
                                    bl_tgt = fn_va + (idx_i + 1) * 4 + (bimm << 2)
                                    bl_after_sl[bl_tgt] += 1
                                events.append((idx_i, va_to_sl[cand], bl_tgt))
                            elif cand in dr_sl_slots:
                                # Bound table length using nearest preceding CMP Wn, #imm12 (within 10 insns)
                                tbl_limit = 64
                                for back in range(1, min(12, idx_i + 1)):
                                    pw = insns[idx_i - back]
                                    # CMP Wn/Xn, #imm12 (SUBS WZR/XZR, Rn, #imm12): (pw & 0x7F80001F) == 0x7100001F
                                    if (pw & 0x7F80001F) == 0x7100001F:
                                        imm12 = (pw >> 10) & 0xFFF
                                        if 2 <= imm12 <= 128:
                                            tbl_limit = imm12
                                            break
                                tbl = []
                                cur = cand
                                while cur in dr_sl_slots and len(tbl) < tbl_limit:
                                    tbl.append(dr_sl_slots[cur])
                                    cur += 8
                                if len(tbl) >= 2:
                                    tables.append(tbl)
                        if rd != rn:
                            reg_page.pop(rd, None)
                    elif (w & 0xFFC00000) == 0xF9400000:  # LDR Xt, [Xn, #imm12*8]
                        rn = (w >> 5) & 0x1F
                        rt = w & 0x1F
                        if rn in reg_page:
                            cand = reg_page[rn] + (((w >> 10) & 0xFFF) << 3)
                            sl = va_to_sl.get(cand, got_to_sl.get(cand, -1))
                            if sl >= 0:
                                bl_tgt = None
                                if idx_i + 1 < n_ins and (insns[idx_i + 1] & 0xFC000000) == 0x94000000:
                                    bimm = insns[idx_i + 1] & 0x03FFFFFF
                                    if bimm & (1 << 25):
                                        bimm -= 1 << 26
                                    bl_tgt = fn_va + (idx_i + 1) * 4 + (bimm << 2)
                                    bl_after_sl[bl_tgt] += 1
                                events.append((idx_i, sl, bl_tgt))
                        reg_page.pop(rt, None)

                sig = f"{img_name}|{tname}::{get_cstr(n_idx)}/{p_cnt}"
                if events:
                    raw_method_events[sig] = events
                if tables:
                    switch_tables[sig] = tables

    init_meta_fn = max(bl_after_sl.items(), key=lambda x: x[1])[0]
    body_map = {}
    for sig, evs in raw_method_events.items():
        body = [sl for _, sl, bt in evs if bt != init_meta_fn]
        if body:
            body_map[sig] = body

    print(
        f"[{label}] literals={len(literals)}, methods_with_body_lits={len(body_map)}, "
        f"switch_table_methods={len(switch_tables)}, init_meta={hex(init_meta_fn)}",
        flush=True,
    )
    return md, literals, body_map, switch_tables


def is_safe_pair(jp_s: str, other_s: str, lang_code: str) -> tuple[bool, str]:
    if not jp_s or not other_s or jp_s == other_s:
        return False, "identical_or_empty"
    if not CJK_RE.search(jp_s):
        return False, "jp_not_cjk"
    # Placeholder safety ({0}, {1:N0}, etc.)
    if sorted(PH_RE.findall(jp_s)) != sorted(PH_RE.findall(other_s)):
        return False, "placeholder_mismatch"
    # URL / query param mismatch guard
    if bool(URL_OR_PARAM_RE.match(jp_s)) != bool(URL_OR_PARAM_RE.match(other_s)):
        return False, "url_param_mismatch"
    # Reject single punctuation/short junk for long JP strings
    if len(jp_s.strip()) >= 4 and len(other_s.strip()) <= 1 and not CJK_RE.search(other_s):
        return False, "too_short_non_cjk"
    # Reject obvious symbol/code identifiers accidentally matched
    if re.fullmatch(r"[A-Za-z0-9_./:-]+", other_s) and len(jp_s) >= 6 and "_" in other_s:
        return False, "identifier_like"
    # Reject malformed official rich-text tags (e.g. EN 4.3.0 "</color=#FF5B4C>" / "</color=#FF5000>")
    if "</color=" in other_s:
        return False, "malformed_richtext_tag"
    # For EN, reject if target still has Japanese kana (indicates misaligned JP string)
    if lang_code == "en" and re.search(r"[\u3040-\u30ff]", other_s):
        return False, "en_contains_kana"
    return True, "ok"


_ANCHOR_TRANS = str.maketrans(
    {
        "「": '"',
        "」": '"',
        "『": '"',
        "』": '"',
        "、": ",",
        "。": ".",
        "，": ",",
        "．": ".",
        "：": ":",
        "；": ";",
        "！": "!",
        "？": "?",
        "【": "[",
        "】": "]",
        "（": "(",
        "）": ")",
        "×": "x",
    }
)
_CSPACE_RE = re.compile(r"<cspace=[^>]+>", re.IGNORECASE)
_ASCII_IDENT_RE = re.compile(r"[A-Za-z0-9_]+")
_LONG_IDENT_RE = re.compile(r"[A-Za-z][A-Za-z0-9_]{8,}")


def _norm_anchor(s: str) -> str:
    s = _CSPACE_RE.sub("", s).translate(_ANCHOR_TRANS)
    return re.sub(r"\s+", "", s)


def _anchors_equiv(js: str, os_: str, lang_code: str) -> bool:
    if js == os_:
        return True
    # Hard word-order guard: never allow a rich-text tag anchor to absorb CJK prose
    # (blocks C# word-order splits like "<color=#ff9933>" -> "將失去道具<color=#ff9933>").
    if ("<" in js or ">" in js) and CJK_RE.search(os_):
        return False
    if lang_code == "zh-TW" and js == "OK" and os_ == "確定":
        return True
    if _norm_anchor(js) == _norm_anchor(os_):
        return True
    # Bracketed placeholder templates (e.g. "【{0}F】{1}" <-> "{0}F {1}")
    j_ph = PH_RE.findall(js)
    if j_ph and j_ph == PH_RE.findall(os_):
        j_bare = re.sub(r"[\[\]【】()（）\s]+", "", js)
        o_bare = re.sub(r"[\[\]【】()（）\s]+", "", os_)
        if j_bare == o_bare:
            return True
    return False


# Method-verified official 4.3 <-> 5.1 len_diff UI pairs where JP 5.1.0 and TW/EN 4.3.0
# differ in literal count or Clang basic-block ordering (e.g. QuestStageInfoPopupBehaviour
# swaps positions 0 & 2). Every entry is dynamically asserted to exist verbatim inside
# both JP 5.1.0 and official TW/EN 4.3.0 method bodies at build time.
_VERIFIED_LEN_DIFF_PAIRS: dict[str, list[tuple[str, str, str]]] = {
    "zh-TW": [
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "クエストをクリアしていないため、周回出撃できません",
            "尚未過關關卡，無法自動出擊",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "星3クリアしていないため、スキップできません",
            "尚未以3星過關，無法跳過",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "クリアしていないため、スキップできません",
            "尚未過關，無法跳過",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "1Fをクリアすると選択できる様になります",
            "通關1F後即可選擇",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "発生していた襲来は終了しました",
            "來襲已結束",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "このバトルに出撃できるシンボルのキャラがいません",
            "沒有可在本戰鬥出擊的陣營角色",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.PrivacyPolicyAndTermsPopupBehaviour::ChangeText/4",
            "「利用規約」と「プライバシーポリシー」が更新されました。\n\n「利用規約」と「プライバシーポリシー」をご確認のうえ、\n「同意する」ボタンを押してください。",
            "「使用規約」與「隱私權政策」已更新。\n\n請在檢視「使用規約」與「隱私權政策」過後，\n按下「我同意」按鈕。",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.PrivacyPolicyAndTermsPopupBehaviour::ChangeText/4",
            "本ゲームをプレイするには\n「利用規約」と「プライバシーポリシー」に\n同意する必要があります。\n\n「利用規約」と「プライバシーポリシー」をご確認のうえ、\n「同意する」を押してください。",
            "在遊玩本遊戲前，必須同意\n「使用規約」與\n「隱私權政策」。\n\n請在檢視「使用規約」與「隱私權政策」過後，\n按下「我同意」。",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.PrivacyPolicyAndTermsPopupBehaviour::ChangeText/4",
            "「プライバシーポリシー」が更新されました。\n\n「プライバシーポリシー」をご確認のうえ、\n「同意する」ボタンを押してください。",
            "「隱私權政策」已更新。\n\n請在檢視「隱私權政策」過後，\n按下「我同意」按鈕。",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.PrivacyPolicyAndTermsPopupBehaviour::ChangeText/4",
            "本ゲームをプレイするには\n「ゲーム内仮想通貨に関する注意事項」に\n同意する必要があります。\n\n「ゲーム内仮想通貨に関する注意事項」をご確認のうえ、\n「同意する」を押してください。",
            "在遊玩本遊戲前，\n必須同意\n「關於遊戲內虛擬貨幣的注意事項」。\n\n請在檢視「關於遊戲內虛擬貨幣的注意事項」過後，\n按下「我同意」。",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.PrivacyPolicyAndTermsPopupBehaviour::ChangeText/4",
            "「ゲーム内仮想通貨に関する注意事項」が更新されました。\n\n「ゲーム内仮想通貨に関する注意事項」をご確認のうえ、\n｢同意する｣ボタンを押してください。",
            "「關於遊戲內虛擬貨幣的注意事項」已更新。\n\n請在檢視「關於遊戲內虛擬貨幣的注意事項」過後，\n按下「我同意」按鈕。",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.SubPages.Guild.GuildQuestPartsBehaviour::Initialize/4",
            "ギルドLv\n{0}で解放",
            "公會Lv{0}後開放",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.SkillTestPopupViewModel::BuildForRecollectionTower/3",
            "階層クエスト選択",
            "選擇階層關卡",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.CharacterAllEnhanceSelectPopupBehaviour::Setup/1",
            "強化可能なキャラがいません。",
            "沒有可強化的角色。",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.ProductDetailPopupBehaviour::Setup/2",
            "抽選内容",
            "抽選內容",
        ),
        (
            "Assembly-CSharp.dll|BattleScene.BattlePhase.BattleProgressPhase.BattleProgressPhaseFormation+<>c__DisplayClass19_0::<OnClickEscapeButton>b__0/1",
            "本当に撤退しますか？",
            "確定撤離關卡嗎？",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.QuestMapListViewItem::UpdateContent/1",
            "メインクエスト  ",
            "通關主線關卡",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.QuestMapListViewItem::UpdateContent/1",
            "をクリアで解放",
            "後解放",
        ),
    ],
    "en": [
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "クエストをクリアしていないため、周回出撃できません",
            "Skip unavailable because you have not cleared with this quest.",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "星3クリアしていないため、スキップできません",
            "Skip unavailable because you have not cleared with 3 stars.",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "クリアしていないため、スキップできません",
            "Skip unavailable because you have not cleared with this quest.",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "1Fをクリアすると選択できる様になります",
            "You can select this option after clearing the 1F.",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "発生していた襲来は終了しました",
            "The ambush has ended.",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.CommonPopup.QuestStageInfoPopupBehaviour::OnUpdateState/0",
            "このバトルに出撃できるシンボルのキャラがいません",
            "No characters with this symbol are available to fight this battle.",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.ProductDetailPopupBehaviour::Setup/2",
            "抽選内容",
            "Lottery Details",
        ),
        (
            "Assembly-CSharp.dll|UI.Components.Popups.TrainingBoard.TrainingNodePopupBehaviour::UpdateRightTrainingBase/2",
            "解放後の効果",
            "Effect After Unlocking",
        ),
        (
            "Assembly-CSharp.dll|LimitedMissionPageTabParts::Bind/1",
            "開催期間終了",
            "Event has ended",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.GachaPageDetailGroupView::Setup/2",
            "開催期間 ",
            "Event Ends ",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.AlbumListViewItemModel::Build/2",
            "{0}部",
            "Part {0}",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.OtherWorldQuestBannerDetailParts+<>c__DisplayClass37_0::<Bind>b__0/0",
            "プレイヤーランク{0}到達で解放",
            "Unlocked upon reaching Player Rank {0}",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.QuestIndexSubPageBehaviour::Setup/0",
            "後に解放！</size>",
            "Later released! </size>",
        ),
        (
            "Assembly-CSharp.dll|Domains.UseCase.LegendMasteryUseCase::GetLegendMasteryEffectDescriptionText/3",
            "「{0}」をもつ",
            "Has {0}",
        ),
        (
            "Assembly-CSharp.dll|Domains.UseCase.LegendMasteryUseCase::GetLegendMasteryEffectDescriptionText/3",
            "{0}の",
            "{0} ",
        ),
        (
            "Assembly-CSharp.dll|Domains.UseCase.LegendMasteryUseCase::GetLegendMasteryEffectDescriptionText/3",
            "{0}キャラの",
            "{0} character's",
        ),
        (
            "Assembly-CSharp.dll|Domains.UseCase.LegendMasteryUseCase::GetLegendMasteryEffectDescriptionText/3",
            "{0}を",
            "{0} ",
        ),
        (
            "Assembly-CSharp.dll|Domains.UseCase.LegendMasteryUseCase::GetLegendMasteryEffectDescriptionText/3",
            "<color=#ff5b4c>{0}％</color>アップ",
            "<color=#ff5b4c> {0}%</color> Up",
        ),
        (
            "Assembly-CSharp.dll|Domains.UseCase.LegendMasteryUseCase::GetLegendMasteryEffectDescriptionText/3",
            "{0}％アップ",
            " {0}% up",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.ItemConsumptionPopupBehaviour::Initialize/4",
            "を{0}消費します。\n本当に出撃しますか?",
            "{0} will be consumed.\nDo you really want to sortie?",
        ),
        (
            "Assembly-CSharp.dll|Alter.UI.QuestMapListViewItem::UpdateContent/1",
            "メインクエスト  ",
            "Released by clearing ",
        ),
    ],
}


_DC_ORD_RE = re.compile(r"<>c__DisplayClass\d+_(\d+)")
_LAM_ORD_RE = re.compile(r"(>b__)\d+_(\d+)")
_SM_ORD_RE = re.compile(r"(>d__)\d+")


def _norm_compiler_sig(sig: str) -> str:
    """Normalize only the outer method ordinal in C# compiler-generated closures/lambdas/state machines,
    preserving outer type, method name, local closure index (_N), local lambda index (_K), and arity."""
    s = _DC_ORD_RE.sub(r"<>c__DisplayClass*_\1", sig)
    s = _LAM_ORD_RE.sub(r"\1*_\2", s)
    s = _SM_ORD_RE.sub(r"\1*", s)
    return s


def build_translation_map(jp_lits, jp_body, jp_tbls, oth_lits, oth_body, oth_tbls, lang_code: str):
    votes = defaultdict(lambda: defaultdict(int))
    evidence = defaultdict(list)

    # 1. Switch lookup tables (highest confidence: exact case 0..N-1 order)
    def _vote_switch_pair(sig: str, j_tbl_list, o_tbl_list, tag: str = "switch"):
        if not o_tbl_list or len(j_tbl_list) != len(o_tbl_list):
            return
        for jt, ot in zip(j_tbl_list, o_tbl_list):
            if len(jt) != len(ot):
                continue
            for ji, oi in zip(jt, ot):
                js, os_ = jp_lits[ji], oth_lits[oi]
                ok, _ = is_safe_pair(js, os_, lang_code)
                if ok:
                    votes[js][os_] += 10
                    if len(evidence[js]) < 3:
                        evidence[js].append(f"{tag}:{sig}")

    for sig, j_tbl_list in jp_tbls.items():
        o_tbl_list = oth_tbls.get(sig)
        if o_tbl_list:
            _vote_switch_pair(sig, j_tbl_list, o_tbl_list, "switch")

    # 1b. Switch tables in compiler-generated methods whose outer ordinal shifted (strictly unique 1:1)
    jp_unm_tbl = defaultdict(list)
    oth_unm_tbl = defaultdict(list)
    for sig in jp_tbls:
        if sig not in oth_tbls:
            ns = _norm_compiler_sig(sig)
            if ns != sig:
                jp_unm_tbl[ns].append(sig)
    for sig in oth_tbls:
        if sig not in jp_tbls:
            ns = _norm_compiler_sig(sig)
            if ns != sig:
                oth_unm_tbl[ns].append(sig)
    for ns, j_sigs in jp_unm_tbl.items():
        o_sigs = oth_unm_tbl.get(ns)
        if len(j_sigs) == 1 and o_sigs and len(o_sigs) == 1:
            _vote_switch_pair(j_sigs[0], jp_tbls[j_sigs[0]], oth_tbls[o_sigs[0]], "switch_norm")

    def _try_aligned_vote(sig: str, jl_sub: list[int], ol_sub: list[int], tag: str, weight: int = 2) -> bool:
        """Align equal-length literal lists with normalized non-CJK anchors and safe synonym-split handling."""
        bad_anchors = []
        for ji, oi in zip(jl_sub, ol_sub):
            js, os_ = jp_lits[ji], oth_lits[oi]
            if not CJK_RE.search(js) and not _anchors_equiv(js, os_, lang_code):
                bad_anchors.append((js, os_))
        if bad_anchors:
            # Allow purely permuted ASCII constant identifiers (e.g. SP_EXP_ToughMan <-> SP_Favorite)
            if not (
                all(_ASCII_IDENT_RE.fullmatch(a) and _ASCII_IDENT_RE.fullmatch(b) for a, b in bad_anchors)
                and sorted(a for a, _ in bad_anchors) == sorted(b for _, b in bad_anchors)
            ):
                return False
        # Verify repetition structure:
        # - Reject if target reuses an earlier literal for a DIFFERENT JP literal (of < pos and jf != of),
        #   which catches Clang basic-block / switch reordering (e.g. <ShowErrorPopup>d__6::MoveNext/0).
        # - Allow safe one-way official synonym splits where JP repeats a CJK literal and target translates
        #   the repeated position differently (jf < pos and of == pos, e.g. TW 'サポート' -> '後援'/'支援');
        #   skip voting at the divergent repeated position so global term remains consistent.
        jp_first = {}
        oth_first = {}
        skip_positions = set()
        for pos, (ji, oi) in enumerate(zip(jl_sub, ol_sub)):
            jf = jp_first.setdefault(ji, pos)
            of = oth_first.setdefault(oi, pos)
            if jf != of:
                if of < pos or not CJK_RE.search(jp_lits[ji]):
                    return False
                skip_positions.add(pos)
        for pos, (ji, oi) in enumerate(zip(jl_sub, ol_sub)):
            if pos in skip_positions:
                continue
            js, os_ = jp_lits[ji], oth_lits[oi]
            ok, _ = is_safe_pair(js, os_, lang_code)
            if ok:
                votes[js][os_] += weight
                if len(evidence[js]) < 3:
                    evidence[js].append(f"{tag}:{sig}")
        return True

    # 2. Exact method-body ordered lists with non-CJK anchor + equivalence-class verification
    for sig, jl in jp_body.items():
        ol = oth_body.get(sig)
        if not ol:
            continue
        if len(jl) == len(ol):
            _try_aligned_vote(sig, jl, ol, "body", weight=2)
        else:
            aligned_len_diff = False
            # 2b. Static .cctor constant tables with pure trailing additions (e.g. BackgroundTypeExtend, DownloadPopupBehaviour)
            if sig.endswith("::.cctor/0"):
                if len(jl) > len(ol) and all(not CJK_RE.search(jp_lits[ji]) for ji in jl[len(ol) :]):
                    aligned_len_diff = _try_aligned_vote(sig, jl[: len(ol)], ol, "cctor_prefix", weight=2)
                elif (
                    len(ol) > len(jl)
                    and len(jl) >= 6
                    and not CJK_RE.search(jp_lits[jl[0]])
                    and _anchors_equiv(jp_lits[jl[0]], oth_lits[ol[0]], lang_code)
                ):
                    aligned_len_diff = _try_aligned_vote(sig, jl, ol[: len(jl)], "cctor_prefix", weight=2)
            # 2c. Extra target-only non-CJK ASCII identifier insertion (e.g. disablePlayStoreKidsComplianceInDelay)
            if not aligned_len_diff and len(ol) > len(jl):
                j_lit_set = {jp_lits[ji] for ji in jl}
                ol_filtered = [
                    oi for oi in ol if not (_LONG_IDENT_RE.fullmatch(oth_lits[oi]) and oth_lits[oi] not in j_lit_set)
                ]
                if len(ol_filtered) == len(jl):
                    aligned_len_diff = _try_aligned_vote(sig, jl, ol_filtered, "ident_filter", weight=2)
            if aligned_len_diff:
                continue
            # 3. Single-CJK-literal fallback when method differs only in non-CJK literals
            j_cjk_pos = [ji for ji in jl if CJK_RE.search(jp_lits[ji])]
            j_set = {jp_lits[ji] for ji in jl}
            o_non_shared = [oth_lits[oi] for oi in ol if oth_lits[oi] not in j_set]
            j_unique_cjk = list(dict.fromkeys(jp_lits[ji] for ji in j_cjk_pos))
            o_unique_diff = list(dict.fromkeys(o_non_shared))
            if len(j_unique_cjk) == 1 and len(o_unique_diff) == 1:
                js, os_ = j_unique_cjk[0], o_unique_diff[0]
                ok, _ = is_safe_pair(js, os_, lang_code)
                if ok:
                    votes[js][os_] += 1
                    if len(evidence[js]) < 3:
                        evidence[js].append(f"single:{sig}")

    # 2d. Compiler-generated closure/lambda/state-machine methods whose outer ordinal shifted
    # between v4.3.0 and v5.1.0 (e.g. AddFriendPopupBehaviour::<UpdateSearchUserList>b__38_0 <-> b__41_0,
    # FriendSubPageBehaviour+<>c__DisplayClass28_0::<OnUpdateState>b__0 <-> DisplayClass29_0).
    # Strictly requires 1:1 unique normalized signature on both sides + full _try_aligned_vote verification.
    jp_unm_body = defaultdict(list)
    oth_unm_body = defaultdict(list)
    for sig in jp_body:
        if sig not in oth_body:
            ns = _norm_compiler_sig(sig)
            if ns != sig:
                jp_unm_body[ns].append(sig)
    for sig in oth_body:
        if sig not in jp_body:
            ns = _norm_compiler_sig(sig)
            if ns != sig:
                oth_unm_body[ns].append(sig)
    for ns, j_sigs in jp_unm_body.items():
        o_sigs = oth_unm_body.get(ns)
        if len(j_sigs) != 1 or not o_sigs or len(o_sigs) != 1:
            continue
        jsig, osig = j_sigs[0], o_sigs[0]
        jl, ol = jp_body[jsig], oth_body[osig]
        if len(jl) == len(ol):
            _try_aligned_vote(jsig, jl, ol, "norm_body", weight=2)
        else:
            j_cjk_pos = [ji for ji in jl if CJK_RE.search(jp_lits[ji])]
            j_set = {jp_lits[ji] for ji in jl}
            o_non_shared = [oth_lits[oi] for oi in ol if oth_lits[oi] not in j_set]
            j_unique_cjk = list(dict.fromkeys(jp_lits[ji] for ji in j_cjk_pos))
            o_unique_diff = list(dict.fromkeys(o_non_shared))
            if len(j_unique_cjk) == 1 and len(o_unique_diff) == 1:
                js, os_ = j_unique_cjk[0], o_unique_diff[0]
                ok, _ = is_safe_pair(js, os_, lang_code)
                if ok:
                    votes[js][os_] += 1
                    if len(evidence[js]) < 3:
                        evidence[js].append(f"norm_single:{jsig}")

    # Resolve votes conservatively
    mapping = {}
    conflicts = []
    synonym_resolved = []
    for js, cand in votes.items():
        ranked = sorted(cand.items(), key=lambda x: (-x[1], len(x[0]), x[0]))
        top_s, top_w = ranked[0]
        total_w = sum(cand.values())
        if len(ranked) == 1 or (top_w / total_w >= 0.8 and top_w >= 2):
            mapping[js] = top_s
        elif len(js.strip()) >= 2 and top_w >= 2:
            # All candidates in votes[js] already passed is_safe_pair (matching placeholders,
            # no stray kana, verified method-body alignment); differences are minor official
            # phrasing variants (e.g. "Ch. {0}" vs "Chapter {0}", "Blocked." vs "Blocked").
            mapping[js] = top_s
            synonym_resolved.append({"jp": js, "chosen": top_s, "candidates": ranked[:3]})
        else:
            conflicts.append({"jp": js, "candidates": ranked[:3]})

    # Method-verified official NetworkErrorHelper communication error strings (literal indices differ
    # between JP 5.1.0 and TW/EN 4.3.0 due to switch-table / init block differences; verified verbatim in official APKs).
    oth_lit_set = set(oth_lits)
    if lang_code == "zh-TW":
        for jp_err, tw_err in (
            ("通信エラーが発生しました。", "連線發生錯誤。"),
            ("通信エラーが発生しました。タイトルに戻ります", "連線發生錯誤。返回主題畫面"),
            ("通信エラーが発生しました。リトライを行いますか？", "連線發生錯誤。是否重試？"),
        ):
            if tw_err in oth_lit_set:
                mapping[jp_err] = tw_err
    elif lang_code == "en":
        for jp_err, en_err in (
            ("通信エラーが発生しました。", "Communication error."),
            ("通信エラーが発生しました。タイトルに戻ります", "Communication error. Returning to title screen."),
            ("通信エラーが発生しました。リトライを行いますか？", "Communication error. Retry?"),
        ):
            if en_err in oth_lit_set:
                mapping[jp_err] = en_err

    # Method-verified official EN structural differences where JP uses 2 literals ("第"+"話")
    # and official EN collapses them into a single prefix ("Ch. " + "") or drops suffix ("まで" -> "").
    if lang_code == "en":
        ch_sig = "Assembly-CSharp.dll|Domains.Accessor.Quest.MainQuestAccessor::get_ChapterText/0"
        pch_sig = "Assembly-CSharp.dll|Domains.Accessor.Quest.MainQuestAccessor::get_PartChapterText/0"
        en_ch_lits = [oth_lits[i] for i in oth_body.get(ch_sig, [])]
        en_pch_lits = [oth_lits[i] for i in oth_body.get(pch_sig, [])]
        if any(s.strip() == "Ch." for s in en_ch_lits):
            mapping["第"] = "Ch. "
            mapping["話"] = ""
        if any("Ch." in s for s in en_pch_lits):
            mapping["部  第"] = " Pt. Ch. "
        lm_sig = "Assembly-CSharp.dll|UI.Components.SubPages.Mission.LimitedMissionPageBehaviour::DispBackGround/0"
        if lm_sig in jp_body and lm_sig in oth_body:
            jp_lm = [jp_lits[i] for i in jp_body[lm_sig]]
            en_lm = [oth_lits[i] for i in oth_body[lm_sig]]
            if "まで" in jp_lm and not any("まで" in s for s in en_lm):
                mapping["まで"] = ""
        qm_sig = "Assembly-CSharp.dll|Alter.UI.QuestMapListViewItem::UpdateContent/1"
        if qm_sig in jp_body and qm_sig in oth_body:
            jp_qm = [jp_lits[i] for i in jp_body[qm_sig]]
            en_qm = [oth_lits[i] for i in oth_body[qm_sig]]
            if "をクリアで解放" in jp_qm and "Released by clearing " in en_qm and "をクリアで解放" not in en_qm:
                mapping["をクリアで解放"] = ""

    # Method-verified official 4.3 <-> 5.1 len_diff UI entries (asserted verbatim in both APKs).
    for sig, jp_s, oth_s in _VERIFIED_LEN_DIFF_PAIRS.get(lang_code, ()):
        assert sig in jp_body and sig in oth_body, f"Verified method missing for {lang_code}: {sig}"
        jp_m_lits = {jp_lits[i] for i in jp_body[sig]}
        oth_m_lits = {oth_lits[i] for i in oth_body[sig]}
        assert jp_s in jp_m_lits, f"JP literal {jp_s!r} missing from {sig}"
        assert oth_s in oth_m_lits, f"Official {lang_code} literal {oth_s!r} missing from {sig}"
        ok, reason = is_safe_pair(jp_s, oth_s, lang_code)
        assert ok, f"Verified pair rejected ({reason}): {jp_s!r} -> {oth_s!r}"
        mapping[jp_s] = oth_s
        if len(evidence[jp_s]) < 3:
            evidence[jp_s].append(f"verified:{sig}")

    return mapping, conflicts, evidence, synonym_resolved


def _read_ci32_u(buf: bytes, pos: int) -> tuple[int, int]:
    b0 = buf[pos]
    if (b0 & 0x80) == 0:
        return b0, pos + 1
    if (b0 & 0xC0) == 0x80:
        return ((b0 & 0x3F) << 8) | buf[pos + 1], pos + 2
    if (b0 & 0xE0) == 0xC0:
        return ((b0 & 0x1F) << 24) | (buf[pos + 1] << 16) | (buf[pos + 2] << 8) | buf[pos + 3], pos + 4
    if b0 == 0xF0:
        return struct.unpack_from("<I", buf, pos + 1)[0], pos + 5
    if b0 == 0xFE:
        return 0xFFFFFFFE, pos + 1
    if b0 == 0xFF:
        return 0xFFFFFFFF, pos + 1
    raise ValueError(f"Invalid compressed uint32 tag: {hex(b0)}")


def _read_ci32_s(buf: bytes, pos: int) -> tuple[int, int]:
    u, np = _read_ci32_u(buf, pos)
    if u == 0xFFFFFFFF:
        return -1, np
    return (-(u >> 1) - 1) if (u & 1) else (u >> 1), np


def _write_ci32_nonneg(val: int) -> bytes:
    assert val >= 0
    u = val << 1
    if u < 0x80:
        return bytes([u])
    if u < 0x4000:
        return bytes([0x80 | (u >> 8), u & 0xFF])
    if u < 0x20000000:
        return bytes([0xC0 | (u >> 24), (u >> 16) & 0xFF, (u >> 8) & 0xFF, u & 0xFF])
    return b"\xF0" + struct.pack("<I", u)


def _parse_single_string_attr_blob(blob: bytes):
    """Parse an IL2CPP v31 CustomAttribute blob containing 1 attribute with 1 string arg/field/property.
    Returns (decoded_str, str_len_pos, str_end_pos) or None."""
    if len(blob) < 9:
        return None
    try:
        attr_cnt, pos = _read_ci32_u(blob, 0)
        if attr_cnt != 1 or pos + 4 > len(blob):
            return None
        pos += 4  # skip ctorIndex (uint32)
        arg_cnt, pos = _read_ci32_u(blob, pos)
        fld_cnt, pos = _read_ci32_u(blob, pos)
        prop_cnt, pos = _read_ci32_u(blob, pos)
        if arg_cnt + fld_cnt + prop_cnt != 1:
            return None
        if pos >= len(blob) or blob[pos] != 0x0E:  # IL2CPP_TYPE_STRING
            return None
        str_len_pos = pos + 1
        slen, s_start = _read_ci32_s(blob, str_len_pos)
        if slen < 0 or s_start + slen > len(blob):
            return None
        s_end = s_start + slen
        if arg_cnt == 1:
            if s_end != len(blob):
                return None
        else:
            _, tail_end = _read_ci32_s(blob, s_end)
            if tail_end != len(blob):
                return None
        s_val = blob[s_start:s_end].decode("utf-8")
        return s_val, str_len_pos, s_end
    except Exception:
        return None


def extract_field_custom_attr_strings(md: bytes) -> dict[tuple[str, str], tuple[int, int, str]]:
    """Map (TypeFullName, FieldName) -> (range_idx, field_token, attr_string) for all single-string field CustomAttributes.

    Scopes attributeDataRange strictly by Il2CppImageDefinition [customAttributeStart, customAttributeStart + customAttributeCount)
    so cross-assembly 0x04xxxxxx field_token collisions never occur.
    """
    fields = struct.unpack_from("<64i", md, 0)
    str_off = fields[6]
    fld_off = fields[24]
    nt_off, nt_sz = fields[32], fields[33]
    td_off, td_sz = fields[40], fields[41]
    img_off, img_sz = fields[42], fields[43]
    ad_off = fields[50]
    adr_off, adr_sz = fields[52], fields[53]

    def get_cstr(idx: int) -> str:
        p = str_off + idx
        return md[p : md.find(b"\x00", p)].decode("utf-8", "replace")

    total_types = td_sz // 88
    td_info = {}
    parent_of = {}
    for ti in range(total_types):
        base = td_off + ti * 88
        n_idx, ns_idx = struct.unpack_from("<2i", md, base)
        f_start = struct.unpack_from("<i", md, base + 32)[0]
        nt_start = struct.unpack_from("<i", md, base + 48)[0]
        f_cnt = struct.unpack_from("<H", md, base + 68)[0]
        nt_cnt = struct.unpack_from("<H", md, base + 72)[0]
        td_info[ti] = (get_cstr(ns_idx), get_cstr(n_idx), f_start, f_cnt)
        if nt_start >= 0 and nt_cnt > 0:
            for j in range(nt_cnt):
                child_ti = struct.unpack_from("<i", md, nt_off + (nt_start + j) * 4)[0]
                if 0 <= child_ti < total_types:
                    parent_of[child_ti] = ti

    def full_type_name(ti: int) -> str:
        parts, cur, seen = [], ti, set()
        while cur in td_info and cur not in seen:
            seen.add(cur)
            ns, nm, _, _ = td_info[cur]
            parts.append(nm)
            par = parent_of.get(cur, -1)
            if par < 0:
                return (ns + "." if ns else "") + "+".join(reversed(parts))
            cur = par
        return "+".join(reversed(parts))

    n_imgs = img_sz // 40
    n_ranges = adr_sz // 8 - 1
    out = {}
    for img_idx in range(n_imgs):
        _, _, t_start, t_cnt, _, _, _, _, ca_start, ca_cnt = struct.unpack_from("<iiiIiIiIiI", md, img_off + img_idx * 40)
        if ca_cnt <= 0 or t_cnt <= 0:
            continue
        assert 0 <= ca_start and ca_start + ca_cnt <= n_ranges, (
            f"Image {img_idx} customAttribute range [{ca_start}, +{ca_cnt}) out of bounds (n_ranges={n_ranges})"
        )
        # Per-image (img_idx, field_token) -> (range_idx, blob); verified unique within each image
        img_tok_to_blob = {}
        for r_idx in range(ca_start, ca_start + ca_cnt):
            tok, s_off = struct.unpack_from("<2I", md, adr_off + r_idx * 8)
            _, e_off = struct.unpack_from("<2I", md, adr_off + (r_idx + 1) * 8)
            if (tok >> 24) == 0x04:
                assert tok not in img_tok_to_blob, (
                    f"Duplicate field_token {hex(tok)} inside image {img_idx}"
                )
                img_tok_to_blob[tok] = (r_idx, md[ad_off + s_off : ad_off + e_off])

        for ti in range(t_start, t_start + t_cnt):
            _, _, f_start, f_cnt = td_info[ti]
            if f_start < 0 or f_cnt <= 0:
                continue
            tname = None
            for k in range(f_cnt):
                fni, _, ftok = struct.unpack_from("<3I", md, fld_off + (f_start + k) * 12)
                hit = img_tok_to_blob.get(ftok)
                if hit is None:
                    continue
                r_idx, blob = hit
                parsed = _parse_single_string_attr_blob(blob)
                if parsed is None:
                    continue
                if tname is None:
                    tname = full_type_name(ti)
                out[(tname, get_cstr(fni))] = (r_idx, ftok, parsed[0])
    return out


def patch_custom_attribute_strings(
    md: bytes,
    oth_attr_map: dict[tuple[str, str], tuple[int, int, str]],
    lang_code: str,
) -> tuple[bytes, int, list[dict]]:
    """Transplant official (TypeFullName, FieldName) CustomAttribute strings into md's attributeData.

    Indexes replacements strictly by unique attributeDataRange index (scoped per image)
    so cross-assembly field_token collisions cannot overwrite unrelated attributes.
    """
    jp_attrs = extract_field_custom_attr_strings(md)
    range_replace: dict[int, tuple[tuple[str, str], int, str, str]] = {}
    for key, (jp_ridx, jp_tok, jp_str) in jp_attrs.items():
        oth = oth_attr_map.get(key)
        if not oth:
            continue
        _, _, oth_str = oth
        if not oth_str or oth_str == jp_str:
            continue
        if lang_code == "en" and re.search(r"[\u3040-\u30ff]", oth_str):
            continue
        if not CJK_RE.search(jp_str):
            # Never overwrite non-CJK field CustomAttributes (e.g. technical identifiers/comments)
            continue
        assert jp_ridx not in range_replace, f"Duplicate range_idx {jp_ridx} for {key}"
        range_replace[jp_ridx] = (key, jp_tok, jp_str, oth_str)

    if not range_replace:
        return md, 0, []

    fields = struct.unpack_from("<64i", md, 0)
    ad_off = fields[50]
    adr_off, adr_sz = fields[52], fields[53]
    n_ranges = adr_sz // 8 - 1

    out = bytearray(md)
    while len(out) % 4 != 0:
        out.append(0)
    new_ad_off = len(out)
    new_ad = bytearray()
    replaced = 0
    changed_log: list[dict] = []

    for i in range(n_ranges):
        tok, s_off = struct.unpack_from("<2I", md, adr_off + i * 8)
        _, e_off = struct.unpack_from("<2I", md, adr_off + (i + 1) * 8)
        blob = md[ad_off + s_off : ad_off + e_off]
        new_start = len(new_ad)
        struct.pack_into("<2I", out, adr_off + i * 8, tok, new_start)
        rep = range_replace.get(i)
        if rep is not None:
            key, exp_tok, jp_str, oth_str = rep
            assert tok == exp_tok, f"range {i} token mismatch for {key}: {hex(tok)} != {hex(exp_tok)}"
            parsed = _parse_single_string_attr_blob(blob)
            assert parsed is not None, f"range {i} ({key}) failed to re-parse single-string blob"
            orig_val, str_len_pos, s_end = parsed
            assert orig_val == jp_str, f"range {i} ({key}) string mismatch: {orig_val!r} != {jp_str!r}"
            nb = oth_str.encode("utf-8")
            blob = blob[:str_len_pos] + _write_ci32_nonneg(len(nb)) + nb + blob[s_end:]
            replaced += 1
            changed_log.append({"type": key[0], "field": key[1], "range_idx": i, "token": hex(tok), "jp": jp_str, "new": oth_str})
        new_ad.extend(blob)

    assert replaced == len(range_replace), f"Replaced {replaced} != planned {len(range_replace)}"

    # Trailing sentinel range entry
    sent_tok = struct.unpack_from("<I", md, adr_off + n_ranges * 8)[0]
    struct.pack_into("<2I", out, adr_off + n_ranges * 8, sent_tok, len(new_ad))

    new_ad_sz = len(new_ad)
    out.extend(new_ad)
    while len(out) % 4 != 0:
        out.append(0)

    # Update header attributeDataOffset (field 50 -> byte 200) & attributeDataSize (field 51 -> byte 204)
    struct.pack_into("<ii", out, 50 * 4, new_ad_off, new_ad_sz)
    return bytes(out), replaced, changed_log


def _verify_no_unexpected_attr_changes(orig_md: bytes, patched_md: bytes, allowed_ranges: set[int]) -> int:
    """Hard byte-level verification across every attributeDataRange entry."""
    oh = struct.unpack_from("<64i", orig_md, 0)
    ph = struct.unpack_from("<64i", patched_md, 0)
    oad_off, oadr_off, oadr_sz = oh[50], oh[52], oh[53]
    pad_off, padr_off, padr_sz = ph[50], ph[52], ph[53]
    assert oadr_sz == padr_sz, f"attributeDataRangeSize changed: {oadr_sz} != {padr_sz}"
    n_ranges = oadr_sz // 8 - 1
    non_cjk_corrupted = 0
    for i in range(n_ranges):
        otok, os_off = struct.unpack_from("<2I", orig_md, oadr_off + i * 8)
        _, oe_off = struct.unpack_from("<2I", orig_md, oadr_off + (i + 1) * 8)
        ptok, ps_off = struct.unpack_from("<2I", patched_md, padr_off + i * 8)
        _, pe_off = struct.unpack_from("<2I", patched_md, padr_off + (i + 1) * 8)
        assert otok == ptok, f"Token mismatch at range {i}: {hex(otok)} != {hex(ptok)}"
        ob = orig_md[oad_off + os_off : oad_off + oe_off]
        pb = patched_md[pad_off + ps_off : pad_off + pe_off]
        if ob != pb:
            assert i in allowed_ranges, f"Unexpected CustomAttribute modification at range {i} (token {hex(otok)})"
            op = _parse_single_string_attr_blob(ob)
            if op is None or not CJK_RE.search(op[0]):
                non_cjk_corrupted += 1
    assert non_cjk_corrupted == 0, f"Detected {non_cjk_corrupted} non-CJK CustomAttribute overwrites!"
    return non_cjk_corrupted


def patch_metadata_bytes(orig_md: bytes, mapping: dict[str, str]) -> tuple[bytes, int]:
    """Relocate stringLiteralData to aligned EOF and update stringLiteral table."""
    magic, ver = struct.unpack_from("<II", orig_md, 0)
    assert magic == 0xFAB11BAF and ver == 31
    sl_off, sl_sz, sld_off, sld_sz = struct.unpack_from("<4i", orig_md, 8)
    sl_cnt = sl_sz // 8

    out = bytearray(orig_md)
    # Pad original file to 4-byte alignment before appending new stringLiteralData
    while len(out) % 4 != 0:
        out.append(0)
    new_sld_off = len(out)

    new_sld = bytearray()
    replaced = 0
    for i in range(sl_cnt):
        ln, di = struct.unpack_from("<Ii", orig_md, sl_off + i * 8)
        raw = orig_md[sld_off + di : sld_off + di + ln]
        s = raw.decode("utf-8", "replace")
        if s in mapping:
            new_raw = mapping[s].encode("utf-8")
            replaced += 1
        else:
            new_raw = raw
        new_di = len(new_sld)
        new_sld.extend(new_raw)
        struct.pack_into("<Ii", out, sl_off + i * 8, len(new_raw), new_di)

    new_sld_sz = len(new_sld)
    out.extend(new_sld)
    while len(out) % 4 != 0:
        out.append(0)

    # Update header stringLiteralDataOffset & stringLiteralDataSize
    struct.pack_into("<ii", out, 16, new_sld_off, new_sld_sz)

    # Verify round-trip readability
    chk_lits = parse_metadata_literals(bytes(out))
    assert len(chk_lits) == sl_cnt
    return bytes(out), replaced


def main():
    jp_and_md, jp_lits, jp_body, jp_tbls = load_apk_method_usages("JP_5.1.0", JP_APK)
    tw_and_md, tw_lits, tw_body, tw_tbls = load_apk_method_usages("TW_4.3.0", TW_APK)
    en_and_md, en_lits, en_body, en_tbls = load_apk_method_usages("EN_4.3.0", EN_APK)

    jp_pc_md = JP_PC_META.read_bytes()
    jp_pc_lits = parse_metadata_literals(jp_pc_md)
    print(f"[JP_PC_5.1.0] literals={len(jp_pc_lits)}", flush=True)

    tw_map, tw_conf, tw_ev, tw_syn = build_translation_map(jp_lits, jp_body, jp_tbls, tw_lits, tw_body, tw_tbls, "zh-TW")
    en_map, en_conf, en_ev, en_syn = build_translation_map(jp_lits, jp_body, jp_tbls, en_lits, en_body, en_tbls, "en")

    tw_attr_map = extract_field_custom_attr_strings(tw_and_md)
    en_attr_map = extract_field_custom_attr_strings(en_and_md)

    print(f"\n=== Pairing Summary ===", flush=True)
    print(f"  JP->TW official pairs: {len(tw_map)} (synonyms resolved: {len(tw_syn)}, conflicts skipped: {len(tw_conf)}, field attrs avail: {len(tw_attr_map)})", flush=True)
    print(f"  JP->EN official pairs: {len(en_map)} (synonyms resolved: {len(en_syn)}, conflicts skipped: {len(en_conf)}, field attrs avail: {len(en_attr_map)})", flush=True)

    # Emit Android & PC x 3 languages
    summary = {"android": {}, "pc": {}, "tw_conflicts": len(tw_conf), "en_conflicts": len(en_conf)}
    for plat, base_md in [("android", jp_and_md), ("pc", jp_pc_md)]:
        for lang, mp, amap in [("ja", None, None), ("zh-TW", tw_map, tw_attr_map), ("en", en_map, en_attr_map)]:
            dst_dir = OUT_ROOT / plat / lang
            dst_dir.mkdir(parents=True, exist_ok=True)
            dst_file = dst_dir / "global-metadata.dat"
            if mp is None:
                dst_file.write_bytes(base_md)
                rep, attr_rep, non_cjk_bad = 0, 0, 0
            else:
                patched, rep = patch_metadata_bytes(base_md, mp)
                patched, attr_rep, attr_log = patch_custom_attribute_strings(patched, amap, lang)
                non_cjk_bad = _verify_no_unexpected_attr_changes(
                    base_md, patched, {entry["range_idx"] for entry in attr_log}
                )
                # Strict round-trip verification of Enum DisplayName attributes & localized string literals
                chk_attrs = extract_field_custom_attr_strings(patched)
                c_key = ("Common.Resource.CommonParameterIconType", "attack")
                assert c_key in chk_attrs, f"{plat}/{lang} missing required CustomAttribute key {c_key}"
                got_atk = chk_attrs[c_key][2]
                exp_atk = "物攻" if lang == "zh-TW" else "Attack"
                assert got_atk == exp_atk, f"Expected {c_key}=={exp_atk!r}, got {got_atk!r}"
                chk_lits = parse_metadata_literals(patched)
                chk_lit_set = set(chk_lits)
                assert not any("</color=" in s for s in chk_lits), f"{lang} metadata contains malformed </color= tag!"
                if lang == "zh-TW":
                    for req_s in (
                        "Pickup",
                        "主戰(除pick up外)",
                        "支援(除pick up外)",
                        "每日獎勵",
                        "公會Lv{0}後開放",
                        "找不到條件一致的玩家",
                        "已拒絕所有的好友申請",
                        "已拒絕好友申請",
                        "好友欄位已滿",
                        "對方的好友欄位已滿",
                        "收到了好友贈送的友情硬幣",
                        "已贈送友情硬幣",
                        "已對全員贈送友情硬幣",
                    ):
                        assert req_s in chk_lit_set, f"zh-TW metadata missing expected literal: {req_s!r}"
                    for forbid_s in (
                        "メイン（ピックアップ以外）",
                        "サポート（ピックアップ以外）",
                        "デイリー報酬",
                        "一致するプレイヤーは見つかりませんでした",
                        "すべてのフレンド申請を拒否しました",
                        "フレンド申請を拒否しました",
                        "フレンド枠がいっぱいです",
                        "相手のフレンド枠がいっぱいです",
                        "フレンドからフレンドコインが届きました",
                        "フレンドコインを送信しました",
                        "一括でフレンドコインを送信しました",
                    ):
                        assert forbid_s not in chk_lit_set, f"zh-TW metadata still contains Japanese literal: {forbid_s!r}"
                    assert mp.get("サポート") == "後援", f"Expected global 'サポート' -> '後援', got {mp.get('サポート')!r}"
                elif lang == "en":
                    assert "Ch. " in chk_lit_set and "第" not in chk_lit_set, "EN MainQuest chapter literal check failed!"
                    for req_s in (
                        "Pickup",
                        "Main (except pickups)",
                        "Support (except pickups)",
                        "Daily Reward",
                        "No matching player found.",
                        "All friend requests rejected.",
                        "Friend request rejected.",
                        "Your friend list is full.",
                        "The other user's friend list is full.",
                        "You received Friend Coin(s)!",
                        "Friend Coin sent.",
                        "Multiple Friend Coins sent.",
                    ):
                        assert req_s in chk_lit_set, f"EN metadata missing expected literal: {req_s!r}"
                dst_file.write_bytes(patched)
            summary[plat][lang] = {
                "size": dst_file.stat().st_size,
                "replaced": rep,
                "attrs_replaced": attr_rep,
                "attrs_non_cjk_corrupted": non_cjk_bad,
            }
            print(
                f"  Wrote {dst_file.relative_to(REPO)} ({dst_file.stat().st_size:,} B, "
                f"replaced={rep}, attrs={attr_rep}, non_cjk_corrupted={non_cjk_bad})",
                flush=True,
            )

    # Save audit report
    audit = {
        "summary": summary,
        "tw_sample": list(tw_map.items())[:25],
        "en_sample": list(en_map.items())[:25],
        "tw_synonym_resolved": tw_syn,
        "en_synonym_resolved": en_syn,
        "tw_conflicts": tw_conf[:20],
        "en_conflicts": en_conf[:20],
        "tw_map_count": len(tw_map),
        "en_map_count": len(en_map),
    }
    audit_path = OUT_ROOT / "metadata_audit.json"
    audit_path.write_text(json.dumps(audit, ensure_ascii=False, indent=2), encoding="utf-8")
    print(f"  Audit report: {audit_path.relative_to(REPO)}", flush=True)

    # Also extract official 3-region openingPv.usm.bytes into generated/core_lang/common/
    common_dir = OUT_ROOT / "common"
    common_dir.mkdir(parents=True, exist_ok=True)
    for tag, apk in [("ja", JP_APK), ("zh_tw", TW_APK), ("en", EN_APK)]:
        out_op = common_dir / f"openingPv_{tag}.usm.bytes"
        with zipfile.ZipFile(apk) as z:
            data = z.read("assets/Movie/native/openingPv.usm.bytes")
        out_op.write_bytes(data)
        print(f"  Extracted {out_op.relative_to(REPO)} ({len(data):,} B)", flush=True)


if __name__ == "__main__":
    main()
