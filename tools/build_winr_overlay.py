#!/usr/bin/env python3
"""
Build full official localized external overlays for BOTH Windows (BuildTarget=19 DX11)
and Android (BuildTarget=13 GLES3) onto JP 5.1.0 native skeletons, with ZERO self-translation
and ZERO WebGL/GLES3 shader crashes on Windows DX11.

Handles ALL external asset types cleanly:
  1. Pure cross-platform .bytes (scenarios, movies, differing voice/skel) -> BuildTarget=19 for winr
  2. Pure .png / .jpg / .asset -> DX11-safe pcr copy (or ASTC->RGBA32 decode) for winr; official archive for dgs
  3. All 8 differing .controller (0 Shader, 0 Texture2D) -> BuildTarget=19 for winr; official archive for dgs
  4. All 11 external .spriteatlas -> transplanted onto JP 5.1.0 native .spriteatlas for BOTH dgs & winr
     (preserving JP-only sprites CommonIconDMMPoint/font_ranking -> 0 missing sprites)
  5. All differing .mat -> embedded Texture2Ds transplanted onto JP 5.1.0 native .mat for BOTH dgs & winr
     (preserving native DX11/GLES3 Shader -> 0 pink shaders!)
  6. All differing .prefab (incl. all 22 schema-differing prefabs) -> official TW/EN TMP/UI.Text strings,
     font sizing, and embedded non-font Texture2Ds/Sprites transplanted onto JP 5.1.0 native .prefab
     skeleton for BOTH dgs & winr (0 TypeTree crashes, 0 pink shaders, 0 broken external font refs!)

Outputs:
  generated/winr_overlay/{tw_overlay,en_overlay}/...
  generated/dgs_overlay/{tw_overlay,en_overlay}/...
"""

from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import sys
import tempfile
import time
import zipfile
from collections import defaultdict
from pathlib import Path

try:
    from PIL import Image, ImageChops, ImageStat
    import UnityPy
    from UnityPy.enums import TextureFormat
except ImportError:
    Image = ImageChops = ImageStat = UnityPy = TextureFormat = None

REPO = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPO / "tools"))
try:
    import build_localized_unity3d as blu
except ImportError:
    blu = None

_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE = Path(_archive_env) if _archive_env else (REPO.parent / "archive")
WINR_OUT_ROOT = REPO / "generated" / "winr_overlay"
DGS_OUT_ROOT = REPO / "generated" / "dgs_overlay"

JP_DGS_DATA = ARCHIVE / "android_jp_dmm" / "data"
JP_WINR_DATA = ARCHIVE / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "resource"
TW_DGS_DATA = ARCHIVE / "android_tw_union" / "data"
EN_DGS_DATA = ARCHIVE / "android_en" / "data"
TW_PCR_DATA = ARCHIVE / "server_data" / "pcr" / "tw_overlay"
EN_PCR_DATA = ARCHIVE / "server_data" / "pcr" / "en_overlay"

DX11_SAFE_TEX_FORMATS = {
    1, 2, 3, 4, 5, 7, 9, 10, 12, 13, 14, 15, 16, 17, 18, 19, 20, 22, 24, 25, 26, 27, 28, 29, 62, 63,
}

# Verified by full RGBA pixel comparison across all TW==EN!=JP ui/ assets
VERIFIED_TW_EQ_EN_DIFFS = {
    "ui/components/pages/masterrank/images/rank100_label.png",
}

# Verified external font AssetBundles transplanted onto JP 5.1.0 native platform skeletons
EXTERNAL_FONT_TARGETS = {
    "zh-TW": (
        "font/textmeshpro/fontasset/fot-hummingstd-b/fot-hummingstd-b group1.asset",
        "font/textmeshpro/fontasset/fot-hummingstd-b/fot-hummingstd-b group1_fallback.asset",
        "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1.asset",
        "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1_fallback.asset",
    ),
    "en": (
        "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1.asset",
        "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1_fallback.asset",
    ),
}


def collect_exclusive_gacha_banners() -> dict[str, set[str]]:
    """Collect TW/EN-exclusive ui/gacha/banner/* assets missing from JP 5.1.0 fileInfo."""
    jp_dgs = load_fi(ARCHIVE / "android_jp_dmm" / "fileInfo.json")
    tw_dgs = load_fi(ARCHIVE / "android_tw_union" / "manifests" / "fileInfo_apk2_asset_tw_dgs.json")
    en_dgs = load_fi(ARCHIVE / "android_en" / "fileInfo.json")

    jp_set = set(jp_dgs)
    out = {"zh-TW": set(), "en": set()}
    for n in sorted((set(tw_dgs) | set(en_dgs)) - jp_set):
        if not n.startswith("ui/gacha/banner/"):
            continue
        if (TW_DGS_DATA / n).is_file():
            out["zh-TW"].add(n)
        if (EN_DGS_DATA / n).is_file() or (TW_DGS_DATA / n).is_file():
            out["en"].add(n)
    return out


def build_external_font_overlays(force: bool = False) -> dict:
    """Transplant official TW/EN fonts onto JP 5.1.0 native external font/textmeshpro/fontasset/ bundles
    for BOTH Windows (BuildTarget=19) and Android (BuildTarget=13)."""
    if UnityPy is None:
        return {"skipped": "UnityPy unavailable"}

    tw_apk = ARCHIVE / "server_data" / "apks" / "tw_erolabs_el_tw_4.3.0.apk"
    en_apk = ARCHIVE / "server_data" / "apks" / "erolabs_1020_14_1_LegendCloverX.apk"

    def extract_fonts_from_apk(apk_path: Path, want: set[str]) -> dict[str, bytes]:
        out = {}
        with tempfile.TemporaryDirectory(prefix="legeclo_extfont_") as td:
            u3d = Path(td) / "data.unity3d"
            with zipfile.ZipFile(apk_path) as z:
                u3d.write_bytes(z.read("assets/bin/Data/data.unity3d"))
            env = UnityPy.load(str(u3d))
            for o in env.objects:
                if o.type.name == "Font":
                    d = o.read()
                    if d.m_Name in want:
                        b = bytes(d.m_FontData)
                        if len(b) > 1000:
                            out[d.m_Name] = b
        return out

    plan_specs = [
        ("zh-TW", "tw_overlay", "font/textmeshpro/fontasset/fot-hummingstd-b/fot-hummingstd-b group1.asset", "clear_chars", None),
        ("zh-TW", "tw_overlay", "font/textmeshpro/fontasset/fot-hummingstd-b/fot-hummingstd-b group1_fallback.asset", "swap_font", "ResourceHanRoundedTW-Bold"),
        ("zh-TW", "tw_overlay", "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1.asset", "clear_chars", None),
        ("zh-TW", "tw_overlay", "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1_fallback.asset", "swap_font", "SourceHanSansTW-Bold"),
        ("en", "en_overlay", "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1.asset", "clear_chars", None),
        ("en", "en_overlay", "font/textmeshpro/fontasset/a-otf-shinmgopro-bold/a-otf-shinmgopro-bold group1_fallback.asset", "swap_font", "FOT-UDMarugo_LargePr6N-B"),
    ]
    stats = {"built": 0, "cached": 0, "bytes": 0}
    # Check if all target external font files already exist when not forced
    if not force:
        all_cached = True
        for lang, sub, rel, _act, _fk in plan_specs:
            for out_root in (WINR_OUT_ROOT, DGS_OUT_ROOT):
                p = out_root / sub / rel
                if not (p.is_file() and p.stat().st_size > 100_000):
                    all_cached = False
                    break
        if all_cached:
            stats["cached"] = len(plan_specs) * 2
            print(f"  [ext-font] All {stats['cached']} external font bundles cached", flush=True)
            return stats

    tw_fonts = extract_fonts_from_apk(tw_apk, {"ResourceHanRoundedTW-Bold", "SourceHanSansTW-Bold"})
    en_fonts = extract_fonts_from_apk(en_apk, {"FOT-UDMarugo_LargePr6N-B"})
    assert len(tw_fonts) == 2, f"Missing TW official fonts: {list(tw_fonts)}"
    assert len(en_fonts) == 1, f"Missing EN official font: {list(en_fonts)}"
    all_fonts = {**tw_fonts, **en_fonts}

    for lang, sub, rel, action, font_key in plan_specs:
        font_bytes = all_fonts[font_key] if font_key else None
        for plat_tag, jp_root, out_root, target_plat in (
            ("winr", JP_WINR_DATA, WINR_OUT_ROOT, 19),
            ("dgs", JP_DGS_DATA, DGS_OUT_ROOT, 13),
        ):
            src_p = jp_root / rel
            dst_p = out_root / sub / rel
            if not src_p.is_file():
                continue
            env = UnityPy.load(str(src_p))
            modified = False
            for o in env.objects:
                if action == "clear_chars" and o.type.name == "MonoBehaviour":
                    tt = o.read_typetree()
                    if "m_CharacterTable" in tt:
                        tt["m_CharacterTable"] = []
                        o.save_typetree(tt)
                        modified = True
                elif action == "swap_font" and o.type.name == "Font":
                    d = o.read()
                    d.m_FontData = font_bytes
                    d.save()
                    modified = True
            assert modified, f"Failed to apply {action} on {plat_tag}/{rel}"
            set_target_platform(env, target_plat)
            out_b = env.file.save(packer="lz4")
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            dst_p.write_bytes(out_b)
            stats["built"] += 1
            stats["bytes"] += len(out_b)
            print(f"  [ext-font] {plat_tag}/{sub}/{rel} ({len(out_b):,} B, {action})", flush=True)
    return stats


def load_fi(path: Path) -> dict[str, dict]:
    d = json.loads(path.read_text(encoding="utf-8"))
    lst = d["List"] if isinstance(d, dict) and "List" in d else d
    return {x["Name"]: x for x in lst}


def set_target_platform(env, plat: int):
    for asset in env.assets:
        if getattr(asset, "_m_target_platform", plat) != plat:
            asset._m_target_platform = plat
            asset.mark_changed()


def build_go_paths_bundle(env):
    go_name = {}
    go_to_tr = {}
    tr_parent = {}
    for o in env.objects:
        tn = o.type.name
        if tn == "GameObject":
            tt = o.read_typetree()
            go_name[o.path_id] = tt.get("m_Name", "")
        elif tn in ("Transform", "RectTransform"):
            d = o.read()
            g_pid = d.m_GameObject.path_id if getattr(d, "m_GameObject", None) else 0
            p_pid = d.m_Father.path_id if getattr(d, "m_Father", None) else 0
            go_to_tr[g_pid] = o.path_id
            tr_parent[o.path_id] = (g_pid, p_pid)

    cache = {}

    def get_path(g_pid: int) -> str:
        if g_pid in cache:
            return cache[g_pid]
        parts, cur, seen = [], g_pid, set()
        while cur and cur not in seen:
            seen.add(cur)
            parts.append(go_name.get(cur, "?"))
            tr = go_to_tr.get(cur)
            if not tr or tr not in tr_parent:
                break
            _, p_tr = tr_parent[tr]
            if not p_tr or p_tr not in tr_parent:
                break
            cur = tr_parent[p_tr][0]
        res = "/".join(reversed(parts))
        cache[g_pid] = res
        return res

    return get_path


def extract_bundle_texts(env):
    gp = build_go_paths_bundle(env)
    out = defaultdict(list)
    for o in env.objects:
        if o.type.name != "MonoBehaviour":
            continue
        try:
            tt = o.read_typetree()
        except Exception:
            continue
        if "m_text" in tt and isinstance(tt["m_text"], str):
            g_pid = tt.get("m_GameObject", {}).get("m_PathID", 0)
            out[("TMP", gp(g_pid))].append((o, tt, "m_text"))
        elif "m_Text" in tt and isinstance(tt["m_Text"], str):
            g_pid = tt.get("m_GameObject", {}).get("m_PathID", 0)
            out[("UI.Text", gp(g_pid))].append((o, tt, "m_Text"))
    return out


def transplant_bundle_textures(env_jp, env_oth, is_pc: bool) -> int:
    """Transplant embedded non-font Texture2Ds (& matching Sprites) from env_oth onto env_jp."""
    oth_texs = {}
    oth_sprites = {}
    for o in env_oth.objects:
        if o.type.name == "Texture2D":
            d = o.read()
            if not blu.is_font_or_atlas_tex(d.m_Name):
                oth_texs[d.m_Name] = o
        elif o.type.name == "Sprite":
            d = o.read()
            oth_sprites[d.m_Name] = o

    jp_tex_sprites = defaultdict(list)
    for o in env_jp.objects:
        if o.type.name == "Sprite":
            tt = o.read_typetree()
            rd_t = tt.get("m_RD", {}).get("texture", {})
            if rd_t.get("m_FileID") == 0 and rd_t.get("m_PathID", 0) != 0:
                jp_tex_sprites[rd_t["m_PathID"]].append((o, tt["m_Name"]))

    updated = 0
    for o in env_jp.objects:
        if o.type.name != "Texture2D":
            continue
        jd = o.read()
        nm = jd.m_Name
        if blu.is_font_or_atlas_tex(nm) or nm not in oth_texs:
            continue
        oth_o = oth_texs[nm]
        od = oth_o.read()
        if not is_pc and jd.m_Width == od.m_Width and jd.m_Height == od.m_Height and jd.m_TextureFormat == od.m_TextureFormat:
            if jd.get_image_data() == od.get_image_data():
                continue
        try:
            j_img = jd.image.convert("RGBA")
            o_img = od.image.convert("RGBA")
        except Exception:
            continue
        differs = j_img.size != o_img.size
        if not differs:
            diff = ImageChops.difference(j_img, o_img)
            st = ImageStat.Stat(diff)
            mean_d = sum(st.mean) / 4.0
            max_d = max(e[1] for e in st.extrema)
            if mean_d > 1.0 or (max_d > 28 and mean_d > 0.25):
                differs = True
        if not differs:
            continue

        if is_pc:
            blu.set_tex_pil_rgba32(o, o_img)
        else:
            blu.set_tex_raw_inline(o, oth_o)
        updated += 1

        for sp_obj, sp_name in jp_tex_sprites.get(o.path_id, []):
            if sp_name in oth_sprites:
                blu.copy_sprite_geometry(sp_obj, oth_sprites[sp_name])
    return updated


def process_one_job(job):
    kind, rel, jp_src, oth_src, pcr_src, dst, is_pc, force = job
    dst_p = Path(dst)
    if not force and dst_p.is_file() and dst_p.stat().st_size > 0:
        return ("cached", 0)
    try:
        if kind == "simple_winr":
            # Pure .bytes / .png / .jpg / .asset / .controller for Windows (BuildTarget=19)
            use_src = pcr_src if (pcr_src and os.path.isfile(pcr_src)) else oth_src
            raw = Path(use_src).read_bytes()
            if not raw.startswith(b"UnityFS"):
                dst_p.parent.mkdir(parents=True, exist_ok=True)
                dst_p.write_bytes(raw)
                return ("raw", len(raw))
            env = UnityPy.load(raw)
            # Check if any Texture2D needs ASTC->RGBA32 decode for DX11
            needs_decode = False
            for o in env.objects:
                if o.type.name == "Texture2D":
                    fmt = int(o.read().m_TextureFormat)
                    if fmt not in DX11_SAFE_TEX_FORMATS:
                        needs_decode = True
                        break
            if needs_decode:
                for o in env.objects:
                    if o.type.name == "Texture2D":
                        d = o.read()
                        if int(d.m_TextureFormat) not in DX11_SAFE_TEX_FORMATS:
                            blu.set_tex_pil_rgba32(o, d.image)
            set_target_platform(env, 19)
            out_b = env.file.save(packer="lz4")
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            dst_p.write_bytes(out_b)
            return ("ok_decoded" if needs_decode else "ok", len(out_b))

        if kind == "spriteatlas":
            env_jp = UnityPy.load(jp_src)
            env_oth = UnityPy.load(oth_src)
            blu.transplant_sprite_atlases(env_jp, env_oth, is_pc=is_pc)
            set_target_platform(env_jp, 19 if is_pc else 13)
            out_b = env_jp.file.save(packer="lz4")
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            dst_p.write_bytes(out_b)
            return ("ok_atlas", len(out_b))

        if kind == "mat":
            env_jp = UnityPy.load(jp_src)
            env_oth = UnityPy.load(oth_src)
            n_tex = transplant_bundle_textures(env_jp, env_oth, is_pc=is_pc)
            if n_tex == 0:
                return ("skip_mat_ident", 0)
            set_target_platform(env_jp, 19 if is_pc else 13)
            out_b = env_jp.file.save(packer="lz4")
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            dst_p.write_bytes(out_b)
            return ("ok_mat", len(out_b))

        if kind == "prefab":
            env_jp = UnityPy.load(jp_src)
            env_oth = UnityPy.load(oth_src)
            n_tex = transplant_bundle_textures(env_jp, env_oth, is_pc=is_pc)
            jt = extract_bundle_texts(env_jp)
            ot = extract_bundle_texts(env_oth)
            n_txt = 0
            for key, jl in jt.items():
                ol = ot.get(key)
                if not ol or len(jl) != len(ol):
                    continue
                for (jo, jtt, fld), (_, ott, _) in zip(jl, ol):
                    changed_tt = False
                    if ott[fld] != jtt[fld] and ott[fld].strip():
                        jtt[fld] = ott[fld]
                        changed_tt = True
                        n_txt += 1
                    # Also carry over official font-size / auto-sizing adjustments for EN/TW fitting
                    for sz_k in ("m_fontSize", "m_fontSizeBase", "m_fontSizeMin", "m_fontSizeMax", "m_enableAutoSizing"):
                        if sz_k in jtt and sz_k in ott and jtt[sz_k] != ott[sz_k]:
                            jtt[sz_k] = ott[sz_k]
                            changed_tt = True
                    if changed_tt:
                        jo.save_typetree(jtt)
            if n_tex == 0 and n_txt == 0:
                return ("skip_prefab_ident", 0)
            set_target_platform(env_jp, 19 if is_pc else 13)
            out_b = env_jp.file.save(packer="lz4")
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            dst_p.write_bytes(out_b)
            return ("ok_prefab", len(out_b))

        return ("unknown_kind", 0)
    except Exception as e:
        return (f"err:{kind}:{type(e).__name__}:{e}", 0)


def collect_target_files(extra_tw_eq_en: set[str]):
    """Identify ALL external localized files for TW and EN (overlapping JP 5.1.0)."""
    jp_dgs = load_fi(ARCHIVE / "android_jp_dmm" / "fileInfo.json")
    tw_dgs = load_fi(ARCHIVE / "android_tw_union" / "manifests" / "fileInfo_apk2_asset_tw_dgs.json")
    en_dgs = load_fi(ARCHIVE / "android_en" / "fileInfo.json")

    overlap_tw = set(tw_dgs) & set(jp_dgs)
    overlap_en = set(en_dgs) & set(jp_dgs)

    out = {"zh-TW": set(), "en": set()}
    for n in sorted(overlap_tw | overlap_en):
        ext = os.path.splitext(n)[1].lower()
        if ext == "" or n.startswith("font/"):
            continue
        in_tw = n in overlap_tw
        in_en = n in overlap_en
        tw_h = tw_dgs[n]["Hash"] if in_tw else None
        en_h = en_dgs[n]["Hash"] if in_en else None
        jp_h = jp_dgs[n]["Hash"]

        # 1. Guaranteed localized: TW != EN (all extensions!)
        if in_tw and in_en and tw_h != en_h:
            if tw_h != jp_h:
                out["zh-TW"].add(n)
            if en_h != jp_h:
                out["en"].add(n)
            continue

        # 2. All external .spriteatlas, .controller, .prefab, and verified TW==EN!=JP diffs
        if ext in (".spriteatlas", ".controller", ".prefab") or n in extra_tw_eq_en:
            if in_tw and tw_h != jp_h:
                out["zh-TW"].add(n)
            if in_en and en_h != jp_h:
                out["en"].add(n)
            continue

        # 3. Any TW==EN!=JP .bytes (e.g. hs_andromeda movies, differing voice/skel/scenario)
        if ext == ".bytes":
            if in_tw and tw_h != jp_h:
                out["zh-TW"].add(n)
            if in_en and en_h != jp_h:
                out["en"].add(n)

    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--force", action="store_true", help="Rebuild cached overlay files")
    ap.add_argument("--extra-json", default="", help="Optional JSON list of extra verified TW==EN!=JP diff paths")
    args = ap.parse_args()

    extra_diffs = set(VERIFIED_TW_EQ_EN_DIFFS)
    if args.extra_json and os.path.isfile(args.extra_json):
        d = json.loads(Path(args.extra_json).read_text(encoding="utf-8"))
        extra_diffs |= set(d.get("true_diffs", d) if isinstance(d, dict) else d)

    t0 = time.time()
    targets = collect_target_files(extra_diffs)
    ex_banners = collect_exclusive_gacha_banners()
    for lg in ("zh-TW", "en"):
        targets[lg] |= ex_banners[lg]
    print(
        f"Target localized files: zh-TW={len(targets['zh-TW'])} (+{len(ex_banners['zh-TW'])} excl banners), "
        f"en={len(targets['en'])} (+{len(ex_banners['en'])} excl banners)",
        flush=True,
    )

    summary = {}
    for lang, sub, dgs_src_root, pcr_src_root in (
        ("zh-TW", "tw_overlay", TW_DGS_DATA, TW_PCR_DATA),
        ("en", "en_overlay", EN_DGS_DATA, EN_PCR_DATA),
    ):
        win_jobs = []
        dgs_jobs = []
        for rel in sorted(targets[lang]):
            ext = os.path.splitext(rel)[1].lower()
            dst_w = str(WINR_OUT_ROOT / sub / rel)
            dst_d = str(DGS_OUT_ROOT / sub / rel)
            is_complex = ext in (".spriteatlas", ".mat", ".prefab")
            if not args.force:
                w_ok = os.path.isfile(dst_w) and os.path.getsize(dst_w) > 0
                d_ok = (not is_complex) or (os.path.isfile(dst_d) and os.path.getsize(dst_d) > 0)
                if w_ok and d_ok:
                    continue
            jp_d = str(JP_DGS_DATA / rel)
            jp_w = str(JP_WINR_DATA / rel)
            oth_d = str(dgs_src_root / rel)
            if not os.path.isfile(oth_d) and lang == "en":
                oth_d = str(TW_DGS_DATA / rel)
            pcr_f = str(pcr_src_root / rel)

            if not os.path.isfile(oth_d):
                continue
            if ext == ".spriteatlas":
                if os.path.isfile(jp_w):
                    win_jobs.append(("spriteatlas", rel, jp_w, oth_d, "", dst_w, True, args.force))
                if os.path.isfile(jp_d):
                    dgs_jobs.append(("spriteatlas", rel, jp_d, oth_d, "", dst_d, False, args.force))
            elif ext == ".mat":
                if os.path.isfile(jp_w):
                    win_jobs.append(("mat", rel, jp_w, oth_d, "", dst_w, True, args.force))
                if os.path.isfile(jp_d):
                    dgs_jobs.append(("mat", rel, jp_d, oth_d, "", dst_d, False, args.force))
            elif ext == ".prefab":
                if os.path.isfile(jp_w):
                    win_jobs.append(("prefab", rel, jp_w, oth_d, "", dst_w, True, args.force))
                if os.path.isfile(jp_d):
                    dgs_jobs.append(("prefab", rel, jp_d, oth_d, "", dst_d, False, args.force))
            else:
                # .bytes / .png / .jpg / .asset / .controller
                # Android serves official archive directly; Windows converts to BuildTarget=19 (+DX11 decode if needed)
                win_jobs.append(("simple_winr", rel, jp_w, oth_d, pcr_f, dst_w, True, args.force))

        for label, jobs in [(f"winr/{sub}", win_jobs), (f"dgs/{sub}", dgs_jobs)]:
            t1 = time.time()
            print(f"[{label}] processing {len(jobs)} jobs...", flush=True)
            counts = {}
            total_b = 0
            with concurrent.futures.ProcessPoolExecutor(max_workers=12) as ex:
                for st, nb in ex.map(process_one_job, jobs, chunksize=8):
                    counts[st] = counts.get(st, 0) + 1
                    total_b += nb
            dt = round(time.time() - t1, 1)
            print(f"[{label}] done in {dt}s: {counts} ({total_b / 1e6:.1f} MB written)", flush=True)
            summary[label] = {"queued": len(jobs), "counts": counts, "written_bytes": total_b, "sec": dt}

    summary["external_fonts"] = build_external_font_overlays(force=args.force)
    WINR_OUT_ROOT.mkdir(parents=True, exist_ok=True)
    (WINR_OUT_ROOT / "build_summary.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False), encoding="utf-8")
    print(f"ALL OVERLAYS BUILT in {time.time() - t0:.1f}s", flush=True)


if __name__ == "__main__":
    main()
