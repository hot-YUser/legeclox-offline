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
ARCHIVE = Path(os.environ.get("LEGECLO_ARCHIVE", "$LEGECLO_ARCHIVE_DIR"))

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
    td_off, td_sz = fields[40], fields[41]
    img_off, img_sz = fields[42], fields[43]

    def get_cstr(idx: int) -> str:
        p = str_off + idx
        e = md.find(b"\x00", p)
        return md[p:e].decode("utf-8", "replace")

    literals = parse_metadata_literals(md)

    total_types = td_sz // 88
    td_info = {}
    for ti in range(total_types):
        base = td_off + ti * 88
        n_idx, ns_idx = struct.unpack_from("<2i", md, base)
        decl_t = struct.unpack_from("<i", md, base + 12)[0]
        m_start = struct.unpack_from("<i", md, base + 36)[0]
        m_cnt = struct.unpack_from("<H", md, base + 64)[0]
        td_info[ti] = (get_cstr(ns_idx), get_cstr(n_idx), decl_t, m_start, m_cnt)

    def full_type_name(ti: int) -> str:
        parts, cur, seen = [], ti, set()
        while cur in td_info and cur not in seen:
            seen.add(cur)
            ns, nm, decl, _, _ = td_info[cur]
            parts.append(nm)
            if decl < 0:
                return (ns + "." if ns else "") + "+".join(reversed(parts))
            cur = decl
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
            _, _, _, m_start, m_cnt = td_info[ti]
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
    # For EN, reject if target still has Japanese kana (indicates misaligned JP string)
    if lang_code == "en" and re.search(r"[\u3040-\u30ff]", other_s):
        return False, "en_contains_kana"
    return True, "ok"


def build_translation_map(jp_lits, jp_body, jp_tbls, oth_lits, oth_body, oth_tbls, lang_code: str):
    votes = defaultdict(lambda: defaultdict(int))
    evidence = defaultdict(list)

    # 1. Switch lookup tables (highest confidence: exact case 0..N-1 order)
    for sig, j_tbl_list in jp_tbls.items():
        o_tbl_list = oth_tbls.get(sig)
        if not o_tbl_list or len(j_tbl_list) != len(o_tbl_list):
            continue
        for jt, ot in zip(j_tbl_list, o_tbl_list):
            if len(jt) != len(ot):
                continue
            for ji, oi in zip(jt, ot):
                js, os_ = jp_lits[ji], oth_lits[oi]
                ok, _ = is_safe_pair(js, os_, lang_code)
                if ok:
                    votes[js][os_] += 10
                    if len(evidence[js]) < 3:
                        evidence[js].append(f"switch:{sig}")

    # 2. Exact method-body ordered lists with non-CJK anchor + equivalence-class verification
    for sig, jl in jp_body.items():
        ol = oth_body.get(sig)
        if not ol:
            continue
        if len(jl) == len(ol):
            # Verify all non-CJK anchors match at the same positions
            anchor_bad = 0
            for ji, oi in zip(jl, ol):
                js, os_ = jp_lits[ji], oth_lits[oi]
                if not CJK_RE.search(js) and js != os_:
                    anchor_bad += 1
            if anchor_bad > 0:
                continue
            # Verify identical repetition structure: if JP repeats literal A at positions (p, q),
            # TW/EN must not contradict it (guards against Clang reordering switch basic blocks!).
            jp_first = {}
            oth_first = {}
            struct_mismatch = False
            for pos, (ji, oi) in enumerate(zip(jl, ol)):
                jf = jp_first.setdefault(ji, pos)
                of = oth_first.setdefault(oi, pos)
                if jf != of:
                    struct_mismatch = True
                    break
            if struct_mismatch:
                continue
            for ji, oi in zip(jl, ol):
                js, os_ = jp_lits[ji], oth_lits[oi]
                ok, _ = is_safe_pair(js, os_, lang_code)
                if ok:
                    votes[js][os_] += 2
                    if len(evidence[js]) < 3:
                        evidence[js].append(f"body:{sig}")
        else:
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

    # Resolve votes conservatively
    mapping = {}
    conflicts = []
    for js, cand in votes.items():
        ranked = sorted(cand.items(), key=lambda x: (-x[1], x[0]))
        top_s, top_w = ranked[0]
        total_w = sum(cand.values())
        if len(ranked) == 1 or (top_w / total_w >= 0.8 and top_w >= 2):
            mapping[js] = top_s
        else:
            conflicts.append({"jp": js, "candidates": ranked[:3]})
    return mapping, conflicts, evidence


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
    _, tw_lits, tw_body, tw_tbls = load_apk_method_usages("TW_4.3.0", TW_APK)
    _, en_lits, en_body, en_tbls = load_apk_method_usages("EN_4.3.0", EN_APK)

    jp_pc_md = JP_PC_META.read_bytes()
    jp_pc_lits = parse_metadata_literals(jp_pc_md)
    print(f"[JP_PC_5.1.0] literals={len(jp_pc_lits)}", flush=True)

    tw_map, tw_conf, tw_ev = build_translation_map(jp_lits, jp_body, jp_tbls, tw_lits, tw_body, tw_tbls, "zh-TW")
    en_map, en_conf, en_ev = build_translation_map(jp_lits, jp_body, jp_tbls, en_lits, en_body, en_tbls, "en")

    print(f"\n=== Pairing Summary ===", flush=True)
    print(f"  JP->TW official pairs: {len(tw_map)} (conflicts skipped: {len(tw_conf)})", flush=True)
    print(f"  JP->EN official pairs: {len(en_map)} (conflicts skipped: {len(en_conf)})", flush=True)

    # Emit Android & PC x 3 languages
    summary = {"android": {}, "pc": {}, "tw_conflicts": len(tw_conf), "en_conflicts": len(en_conf)}
    for plat, base_md in [("android", jp_and_md), ("pc", jp_pc_md)]:
        for lang, mp in [("ja", None), ("zh-TW", tw_map), ("en", en_map)]:
            dst_dir = OUT_ROOT / plat / lang
            dst_dir.mkdir(parents=True, exist_ok=True)
            dst_file = dst_dir / "global-metadata.dat"
            if mp is None:
                dst_file.write_bytes(base_md)
                rep = 0
            else:
                patched, rep = patch_metadata_bytes(base_md, mp)
                dst_file.write_bytes(patched)
            summary[plat][lang] = {"size": dst_file.stat().st_size, "replaced": rep}
            print(f"  Wrote {dst_file.relative_to(REPO)} ({dst_file.stat().st_size:,} B, replaced={rep})", flush=True)

    # Save audit report
    audit = {
        "summary": summary,
        "tw_sample": list(tw_map.items())[:25],
        "en_sample": list(en_map.items())[:25],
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
