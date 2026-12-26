#!/usr/bin/env python3
"""
Build trilingual 5.1.0 Unity data.unity3d files (Android & PC) from official
JP 5.1.0, TW 4.3.0, and EN 4.3.0 sources with ZERO self-translation.

For ja:
  - Verbatim untouched JP 5.1.0 data.unity3d (both Android & PC).

For zh-TW and en (starting from JP 5.1.0 data.unity3d skeleton):
  1. Built-in Fonts: install official TW/EN rounded CJK font + Pan-CJK fallback
     so TW/EN text AND JP 4.4-5.1 fallback text render with zero tofu boxes.
  2. All 19 Built-in SpriteAtlases (sactx-*) & packed Sprites: transplant official
     TW/EN atlas textures, m_RenderDataMap rects/UVs, and Sprite geometry
     (m_Rect/m_Border/m_Pivot/mesh). For the 1-2 JP-only sprites missing in TW/EN
     (CommonIconDMMPoint, font_ranking, RankingImage), preserve JP art by placing
     them into free transparent margin inside the atlas so 0 sprites are missing.
     Android keeps lossless native ASTC (except patched-margin atlas -> RGBA32);
     PC converts ASTC to DX11 RGBA32.
  3. All genuinely differing standalone Texture2Ds & standalone Sprites (e.g.
     AttackText, BattleButtonText, ADVButton*, MissionCompletelabel, etc.).
  4. All 12 built-in scenes (level0..level11, accounting for TW/EN ErolabsDemoScene
     at level1), sharedassets*.assets, and resources.assets static MonoBehaviour
     texts (TMPro.TextMeshProUGUI & UnityEngine.UI.Text, including official fiction
     disclaimers), matched 1:1 by exact GameObject hierarchy path.

Outputs:
  generated/core_lang/{android,pc}/{ja,zh-TW,en}/data.unity3d
  generated/core_lang/unity3d_audit.json
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import struct
import tempfile
import time
import zipfile
from collections import defaultdict
from pathlib import Path

from PIL import Image, ImageChops, ImageStat
import UnityPy
from UnityPy.enums import TextureFormat

REPO = Path(__file__).resolve().parent.parent
_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE = Path(_archive_env) if _archive_env else (REPO.parent / "archive")

JP_APK = ARCHIVE / "server_data" / "apks" / "jp_dmm_x_5.1.0.apk"
TW_APK = ARCHIVE / "server_data" / "apks" / "tw_erolabs_el_tw_4.3.0.apk"
EN_APK = ARCHIVE / "server_data" / "apks" / "erolabs_1020_14_1_LegendCloverX.apk"
JP_PC_U3D = ARCHIVE / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "data.unity3d"

OUT_ROOT = REPO / "generated" / "core_lang"

def _find_font_cache() -> Path:
    env_dir = os.environ.get("LEGECLO_FONT_CACHE", "").strip()
    if env_dir:
        return Path(env_dir)
    tools_root = os.environ.get("LEGECLO_TOOLS_ROOT", "").strip()
    if tools_root:
        cand = Path(tools_root) / "fonts" / "subset_cache"
        if cand.is_dir():
            return cand
    cache_root = Path.home() / ".cache"
    if cache_root.is_dir():
        for entry in sorted(cache_root.iterdir()):
            cand = entry / "fonts" / "subset_cache"
            if cand.is_dir():
                return cand
    return cache_root / "legeclo_tools" / "fonts" / "subset_cache"


FONT_CACHE = _find_font_cache()
NOTO_BOLD = FONT_CACHE / "NotoSansCJKjp-Bold_93f0a75edcaa35fb3e75d0a5.otf"
NOTO_REG = FONT_CACHE / "NotoSansCJKjp-Regular_ade60009d3637bb518165299.otf"


def map_jp_af_to_other(jp_af_name: str) -> str:
    """TW/EN APKs insert ErolabsDemoScene at level1, shifting level1..11 -> level2..12."""
    if jp_af_name.startswith("level") and jp_af_name[5:].isdigit():
        idx = int(jp_af_name[5:])
        return f"level{idx + 1}" if idx >= 1 else jp_af_name
    if jp_af_name.startswith("sharedassets") and jp_af_name.endswith(".assets"):
        num_s = jp_af_name[len("sharedassets") : -len(".assets")]
        if num_s.isdigit():
            idx = int(num_s)
            return f"sharedassets{idx + 1}.assets" if idx >= 1 else jp_af_name
    return jp_af_name


def set_tex_raw_inline(tex_obj, oth_tex_obj):
    """Copy Android ASTC/native Texture2D bytes losslessly inline (clearing m_StreamData)."""
    dst = tex_obj.read_typetree()
    src = oth_tex_obj.read_typetree()
    raw_bytes = oth_tex_obj.read().get_image_data()

    dst["m_Width"] = src["m_Width"]
    dst["m_Height"] = src["m_Height"]
    dst["m_CompleteImageSize"] = len(raw_bytes)
    dst["m_MipsStripped"] = src.get("m_MipsStripped", 0)
    dst["m_TextureFormat"] = src["m_TextureFormat"]
    dst["m_MipCount"] = src["m_MipCount"]
    dst["m_ImageCount"] = src.get("m_ImageCount", 1)
    dst["m_TextureDimension"] = src.get("m_TextureDimension", 2)
    dst["m_ColorSpace"] = src.get("m_ColorSpace", dst.get("m_ColorSpace", 1))
    dst["image data"] = raw_bytes
    dst["m_StreamData"] = {"offset": 0, "size": 0, "path": ""}
    tex_obj.save_typetree(dst)


def set_tex_pil_rgba32(tex_obj, pil_img: Image.Image):
    """Write a PIL RGBA image into a Unity Texture2D as lossless RGBA32 inline (mipCount=1)."""
    rgba = pil_img.convert("RGBA")
    # Unity Texture2D pixels are bottom-up (flip vertically from PIL top-down)
    flipped = rgba.transpose(Image.FLIP_TOP_BOTTOM)
    raw_bytes = flipped.tobytes()
    dst = tex_obj.read_typetree()
    dst["m_Width"] = rgba.width
    dst["m_Height"] = rgba.height
    dst["m_CompleteImageSize"] = len(raw_bytes)
    dst["m_MipsStripped"] = 0
    dst["m_TextureFormat"] = int(TextureFormat.RGBA32)
    dst["m_MipCount"] = 1
    dst["m_ImageCount"] = 1
    dst["m_TextureDimension"] = 2
    if "m_StreamingMipmaps" in dst:
        dst["m_StreamingMipmaps"] = False
    dst["image data"] = raw_bytes
    dst["m_StreamData"] = {"offset": 0, "size": 0, "path": ""}
    tex_obj.save_typetree(dst)


def find_free_transparent_rect(atlas_rgba: Image.Image, req_w: int, req_h: int, used_rects: list[tuple[int, int, int, int]]):
    """Find a free (x, y) in Unity bottom-up coords inside atlas_rgba that does not overlap used_rects
    and is transparent (alpha == 0). Returns (x, y) in Unity bottom-up coords or None."""
    W, H = atlas_rgba.width, atlas_rgba.height
    pad = 4
    rw, rh = req_w + pad * 2, req_h + pad * 2
    # Build occupancy grid at 16px resolution using Pillow C-level alpha scan
    cell = 16
    gw, gh = (W + cell - 1) // cell, (H + cell - 1) // cell
    occ = [[False] * gw for _ in range(gh)]

    # Mark alpha > 0 pixels (flip vertically so row 0 = Unity y=0 bottom)
    alpha_bu = atlas_rgba.getchannel("A").transpose(Image.FLIP_TOP_BOTTOM)
    a_bytes = alpha_bu.tobytes()
    for gy in range(gh):
        y0, y1 = gy * cell, min(H, (gy + 1) * cell)
        for gx in range(gw):
            x0, x1 = gx * cell, min(W, (gx + 1) * cell)
            hit = False
            for yy in range(y0, y1):
                row_off = yy * W
                if any(a_bytes[row_off + x0 : row_off + x1]):
                    hit = True
                    break
            if hit:
                occ[gy][gx] = True

    # Also mark existing SpriteAtlas textureRects as occupied
    for ux, uy, uw, uh in used_rects:
        gx0 = max(0, int(ux) // cell)
        gy0 = max(0, int(uy) // cell)
        gx1 = min(gw, (int(ux + uw) + cell - 1) // cell)
        gy1 = min(gh, (int(uy + uh) + cell - 1) // cell)
        for gy in range(gy0, gy1):
            for gx in range(gx0, gx1):
                occ[gy][gx] = True

    cw = (rw + cell - 1) // cell
    ch = (rh + cell - 1) // cell
    for gy in range(gh - ch, -1, -1):
        for gx in range(gw - cw, -1, -1):
            if all(not occ[yy][xx] for yy in range(gy, gy + ch) for xx in range(gx, gx + cw)):
                px = gx * cell + pad
                py = gy * cell + pad
                if px + req_w <= W and py + req_h <= H:
                    return (px, py)
    return None


def copy_sprite_geometry(jp_sp_obj, oth_sp_obj):
    """Copy Sprite rect/border/pivot/mesh geometry from oth_sp_obj to jp_sp_obj while preserving JP's identity & PPtrs."""
    jtt = jp_sp_obj.read_typetree()
    ott = oth_sp_obj.read_typetree()

    for key in ("m_Rect", "m_Offset", "m_Border", "m_PixelsToUnits", "m_Pivot", "m_Extrude", "m_IsPolygon", "m_PhysicsShape"):
        if key in ott:
            jtt[key] = ott[key]

    jrd = jtt.get("m_RD", {})
    ord_ = ott.get("m_RD", {})
    for key in (
        "m_SubMeshes",
        "m_IndexBuffer",
        "m_VertexData",
        "m_Bindpose",
        "textureRect",
        "textureRectOffset",
        "atlasRectOffset",
        "settingsRaw",
        "uvTransform",
        "downscaleMultiplier",
    ):
        if key in ord_:
            jrd[key] = ord_[key]
    jtt["m_RD"] = jrd
    jp_sp_obj.save_typetree(jtt)


def transplant_sprite_atlases(env_jp, env_oth, is_pc: bool) -> dict:
    """Transplant all 19 built-in SpriteAtlases & their packed Sprites from env_oth into env_jp."""
    # Index env_oth SpriteAtlases by m_Name
    oth_atlases = {}
    for o in env_oth.objects:
        if o.type.name == "SpriteAtlas":
            tt = o.read_typetree()
            af = o.assets_file
            # Map packed sprite name -> (Sprite obj, rdm entry)
            rdm_by_key = {}
            for entry in tt.get("m_RenderDataMap", []):
                k = entry[0] if isinstance(entry, (list, tuple)) else entry["first"]
                v = entry[1] if isinstance(entry, (list, tuple)) else entry["second"]
                # key is (GUID dict/tuple, internalID)
                gk = (tuple(k[0].values()) if isinstance(k[0], dict) else tuple(k[0]), k[1]) if isinstance(k, (list, tuple)) else (tuple(k["first"].values()), k["second"])
                rdm_by_key[gk] = v

            sp_by_name = {}
            rdm_by_name = {}
            sactx_tex_obj = None
            for sp_ptr in tt.get("m_PackedSprites", []):
                if sp_ptr.get("m_FileID") == 0 and sp_ptr.get("m_PathID") in af.objects:
                    sp_obj = af.objects[sp_ptr["m_PathID"]]
                    sp_tt = sp_obj.read_typetree()
                    sn = sp_tt["m_Name"]
                    rk = sp_tt["m_RenderDataKey"]
                    gk = (tuple(rk[0].values()) if isinstance(rk[0], dict) else tuple(rk[0]), rk[1]) if isinstance(rk, (list, tuple)) else (tuple(rk["first"].values()), rk["second"])
                    sp_by_name[sn] = sp_obj
                    if gk in rdm_by_key:
                        rdm_val = rdm_by_key[gk]
                        rdm_by_name[sn] = rdm_val
                        if sactx_tex_obj is None:
                            tr = rdm_val.get("texture", {})
                            if tr.get("m_FileID") == 0 and tr.get("m_PathID") in af.objects:
                                sactx_tex_obj = af.objects[tr["m_PathID"]]
            oth_atlases[tt["m_Name"]] = (sactx_tex_obj, sp_by_name, rdm_by_name)

    stats = {"atlases_updated": 0, "sprites_updated": 0, "jp_only_preserved": 0, "details": []}

    for o in env_jp.objects:
        if o.type.name != "SpriteAtlas":
            continue
        jtt = o.read_typetree()
        aname = jtt["m_Name"]
        if aname not in oth_atlases:
            continue
        oth_tex_obj, oth_sp_map, oth_rdm_map = oth_atlases[aname]
        if oth_tex_obj is None:
            continue

        af = o.assets_file
        # Find JP sactx Texture2D and map JP rdm by key
        jp_rdm_list = jtt.get("m_RenderDataMap", [])
        jp_key_to_idx = {}
        jp_sactx_pid = None
        for idx, entry in enumerate(jp_rdm_list):
            k = entry[0] if isinstance(entry, (list, tuple)) else entry["first"]
            v = entry[1] if isinstance(entry, (list, tuple)) else entry["second"]
            gk = (tuple(k[0].values()) if isinstance(k[0], dict) else tuple(k[0]), k[1]) if isinstance(k, (list, tuple)) else (tuple(k["first"].values()), k["second"])
            jp_key_to_idx[gk] = idx
            if jp_sactx_pid is None:
                tr = v.get("texture", {})
                if tr.get("m_FileID") == 0 and tr.get("m_PathID") in af.objects:
                    jp_sactx_pid = tr["m_PathID"]
        if jp_sactx_pid is None:
            continue
        jp_tex_obj = af.objects[jp_sactx_pid]

        # Classify JP packed sprites into matched vs jp-only missing
        matched_sprites = []
        missing_sprites = []
        for sp_ptr in jtt.get("m_PackedSprites", []):
            if sp_ptr.get("m_FileID") == 0 and sp_ptr.get("m_PathID") in af.objects:
                sp_obj = af.objects[sp_ptr["m_PathID"]]
                sp_tt = sp_obj.read_typetree()
                sn = sp_tt["m_Name"]
                rk = sp_tt["m_RenderDataKey"]
                gk = (tuple(rk[0].values()) if isinstance(rk[0], dict) else tuple(rk[0]), rk[1]) if isinstance(rk, (list, tuple)) else (tuple(rk["first"].values()), rk["second"])
                if gk not in jp_key_to_idx:
                    continue
                if sn in oth_rdm_map:
                    matched_sprites.append((sn, sp_obj, gk))
                else:
                    missing_sprites.append((sn, sp_obj, gk))

        # Update backing sactx Texture2D
        if not missing_sprites:
            if is_pc:
                set_tex_pil_rgba32(jp_tex_obj, oth_tex_obj.read().image)
            else:
                set_tex_raw_inline(jp_tex_obj, oth_tex_obj)
        else:
            # Decode oth atlas + crop missing JP sprites from jp_tex_obj into free transparent margin
            jp_pil = jp_tex_obj.read().image.convert("RGBA")
            oth_pil = oth_tex_obj.read().image.convert("RGBA")
            used_rects = []
            for v in oth_rdm_map.values():
                tr = v["textureRect"]
                used_rects.append((tr["x"], tr["y"], tr["width"], tr["height"]))

            for sn, sp_obj, gk in missing_sprites:
                ridx = jp_key_to_idx[gk]
                entry = jp_rdm_list[ridx]
                jval = entry[1] if isinstance(entry, (list, tuple)) else entry["second"]
                jtr = jval["textureRect"]
                jx, jy, jw, jh = int(round(jtr["x"])), int(round(jtr["y"])), int(round(jtr["width"])), int(round(jtr["height"]))
                if jw <= 0 or jh <= 0:
                    continue
                # Crop from jp_pil (PIL is top-down; Unity textureRect y is bottom-up)
                top = max(0, jp_pil.height - (jy + jh))
                bot = min(jp_pil.height, jp_pil.height - jy)
                left = max(0, jx)
                right = min(jp_pil.width, jx + jw)
                crop = jp_pil.crop((left, top, right, bot))
                spot = find_free_transparent_rect(oth_pil, crop.width, crop.height, used_rects)
                if spot is None:
                    # Fallback: extend canvas vertically at top (preserves all existing bottom-up y coords!)
                    new_h = oth_pil.height + max(128, ((crop.height + 63) // 64) * 64)
                    ext = Image.new("RGBA", (oth_pil.width, new_h), (0, 0, 0, 0))
                    # Paste old atlas at bottom (PIL top = new_h - old_h)
                    ext.paste(oth_pil, (0, new_h - oth_pil.height))
                    spot = (8, oth_pil.height + 8)
                    oth_pil = ext
                nx, ny = spot
                # Paste crop into oth_pil at Unity bottom-up (nx, ny)
                paste_top = oth_pil.height - (ny + crop.height)
                oth_pil.paste(crop, (nx, paste_top))
                used_rects.append((nx, ny, crop.width, crop.height))

                # Update this JP-only sprite's textureRect & uvTransform shift
                dx = nx - jtr["x"]
                dy = ny - jtr["y"]
                jtr["x"] = float(nx)
                jtr["y"] = float(ny)
                jtr["width"] = float(crop.width)
                jtr["height"] = float(crop.height)
                if "uvTransform" in jval and isinstance(jval["uvTransform"], dict):
                    jval["uvTransform"]["y"] = float(jval["uvTransform"]["y"]) + dx
                    jval["uvTransform"]["w"] = float(jval["uvTransform"]["w"]) + dy
                jval["texture"] = {"m_FileID": 0, "m_PathID": jp_sactx_pid}
                stats["jp_only_preserved"] += 1

            set_tex_pil_rgba32(jp_tex_obj, oth_pil)

        # Update m_RenderDataMap & packed Sprite geometry for all matched sprites
        for sn, sp_obj, gk in matched_sprites:
            ridx = jp_key_to_idx[gk]
            entry = jp_rdm_list[ridx]
            jval = entry[1] if isinstance(entry, (list, tuple)) else entry["second"]
            oval = oth_rdm_map[sn]
            for fld in ("textureRect", "textureRectOffset", "atlasRectOffset", "uvTransform", "downscaleMultiplier", "settingsRaw"):
                if fld in oval:
                    jval[fld] = oval[fld]
            jval["texture"] = {"m_FileID": 0, "m_PathID": jp_sactx_pid}
            copy_sprite_geometry(sp_obj, oth_sp_map[sn])
            stats["sprites_updated"] += 1

        jtt["m_RenderDataMap"] = jp_rdm_list
        o.save_typetree(jtt)
        stats["atlases_updated"] += 1
        stats["details"].append({
            "atlas": aname,
            "matched": len(matched_sprites),
            "jp_only": [x[0] for x in missing_sprites],
        })
    return stats


def is_font_or_atlas_tex(name: str) -> bool:
    nl = name.lower()
    if nl.startswith("sactx-"):
        return True
    if "font texture" in nl or "sdf" in nl or "group1 atlas" in nl or "resourcehan" in nl or "sourcehan" in nl or "hummingstd" in nl or "shinmgopro" in nl or "notosans" in nl:
        return True
    return False


def transplant_standalone_textures_and_sprites(env_jp, env_oth, is_pc: bool, env_jp_ref=None) -> dict:
    """Transplant all genuinely pixel-differing standalone Texture2Ds & their Sprites.

    Handles duplicate-name standalone Texture2Ds (e.g. AchievePlate 84x44 vs 200x120,
    Background 32x32 vs 1104x124, ActionSelectArrow, BattleButtonSkillPlate) by pairing
    duplicate names strictly on exact (m_Width, m_Height) and closest pixels, and pairing
    Sprites via their backing Texture2D PathID so unrelated UI sprites are never clobbered.

    For PC targets, passes Android JP 5.1.0 as env_jp_ref so the diff test compares the
    same ASTC encoder family (Android JP vs Android TW/EN) instead of suffering hundreds of
    false-positive DXT5<->ASTC quantization mismatches that bloat data.unity3d with RGBA32.
    """
    # Count JP standalone Texture2Ds by (af_name, m_Name) to detect same-name collisions
    jp_tex_counts = defaultdict(int)
    for o in env_jp.objects:
        if o.type.name == "Texture2D":
            d = o.read()
            if not is_font_or_atlas_tex(d.m_Name):
                jp_tex_counts[(o.assets_file.name, d.m_Name)] += 1

    # Index Android JP reference standalone Texture2Ds when building PC to eliminate ASTC<->DXT5 noise
    jp_ref_texs = defaultdict(list)
    jp_ref_by_pid = {}
    if is_pc and env_jp_ref is not None:
        for o in env_jp_ref.objects:
            if o.type.name == "Texture2D":
                d = o.read()
                if not is_font_or_atlas_tex(d.m_Name):
                    jp_ref_texs[(o.assets_file.name, d.m_Name)].append((o, d))
                    jp_ref_by_pid[(o.assets_file.name, o.path_id)] = (o, d)

    # Index oth standalone Texture2Ds and Sprites by (af_name, m_Name) and by backing Texture2D PathID
    oth_texs = defaultdict(list)
    oth_sprites = defaultdict(list)
    oth_tex_sprites = defaultdict(list)
    for o in env_oth.objects:
        if o.type.name == "Texture2D":
            d = o.read()
            if not is_font_or_atlas_tex(d.m_Name):
                oth_texs[(o.assets_file.name, d.m_Name)].append(o)
        elif o.type.name == "Sprite":
            tt = o.read_typetree()
            sn = tt["m_Name"]
            oth_sprites[(o.assets_file.name, sn)].append(o)
            rd_t = tt.get("m_RD", {}).get("texture", {})
            if rd_t.get("m_FileID") == 0 and rd_t.get("m_PathID", 0) != 0:
                oth_tex_sprites[(o.assets_file.name, rd_t["m_PathID"])].append((o, sn))

    # Also map jp (af_name, tex_path_id) -> list of standalone Sprite objects referencing it
    jp_tex_sprites = defaultdict(list)
    for o in env_jp.objects:
        if o.type.name == "Sprite":
            tt = o.read_typetree()
            rd_t = tt.get("m_RD", {}).get("texture", {})
            if rd_t.get("m_FileID") == 0 and rd_t.get("m_PathID", 0) != 0:
                jp_tex_sprites[(o.assets_file.name, rd_t["m_PathID"])].append((o, tt["m_Name"]))

    stats = {
        "tex_checked": 0,
        "tex_updated": 0,
        "sprites_updated": 0,
        "dup_skipped": 0,
        "ref_oracle_used": 0,
        "sample_updated": [],
    }

    for o in env_jp.objects:
        if o.type.name != "Texture2D":
            continue
        jd = o.read()
        nm = jd.m_Name
        if is_font_or_atlas_tex(nm):
            continue
        mapped_af = map_jp_af_to_other(o.assets_file.name)
        cands = oth_texs.get((mapped_af, nm))
        if not cands:
            continue

        # Locate matching Android JP 5.1.0 reference object (same codec family as env_oth) if available
        ref_d = None
        if is_pc and env_jp_ref is not None:
            ref_hit = jp_ref_by_pid.get((o.assets_file.name, o.path_id))
            if ref_hit is not None and ref_hit[1].m_Name == nm and ref_hit[1].m_Width == jd.m_Width and ref_hit[1].m_Height == jd.m_Height:
                ref_d = ref_hit[1]
            else:
                ref_cands = [
                    rd for _, rd in jp_ref_texs.get((o.assets_file.name, nm), [])
                    if rd.m_Width == jd.m_Width and rd.m_Height == jd.m_Height
                ]
                if len(ref_cands) == 1:
                    ref_d = ref_cands[0]

        is_dup = (len(cands) > 1) or (jp_tex_counts[(o.assets_file.name, nm)] > 1)
        if not is_dup:
            oth_o = cands[0]
            od = oth_o.read()
        else:
            # Duplicate-name Texture2D: match strictly by identical (m_Width, m_Height)
            same_dim = []
            for c in cands:
                cd = c.read()
                if cd.m_Width == jd.m_Width and cd.m_Height == jd.m_Height:
                    same_dim.append((c, cd))
            if not same_dim:
                stats["dup_skipped"] += 1
                continue
            if len(same_dim) == 1:
                oth_o, od = same_dim[0]
            else:
                # Multiple same-name AND same-dim candidates: pick exact raw match (against same-codec ref) or lowest pixel diff
                oth_o, od = same_dim[0]
                cmp_d = ref_d if ref_d is not None else (jd if not is_pc else None)
                if cmp_d is not None:
                    c_raw = cmp_d.get_image_data()
                    raw_hit = next(((c, cd) for c, cd in same_dim if cd.m_TextureFormat == cmp_d.m_TextureFormat and cd.get_image_data() == c_raw), None)
                    if raw_hit is not None:
                        oth_o, od = raw_hit
                    else:
                        try:
                            j_img_cmp = cmp_d.image.convert("RGBA")
                            best_d = 1e9
                            for c, cd in same_dim:
                                c_img = cd.image.convert("RGBA")
                                st = ImageStat.Stat(ImageChops.difference(j_img_cmp, c_img))
                                md = sum(st.mean) / 4.0
                                if md < best_d:
                                    best_d = md
                                    oth_o, od = c, cd
                        except Exception:
                            pass
                else:
                    try:
                        j_img_cmp = jd.image.convert("RGBA")
                        best_d = 1e9
                        for c, cd in same_dim:
                            c_img = cd.image.convert("RGBA")
                            st = ImageStat.Stat(ImageChops.difference(j_img_cmp, c_img))
                            md = sum(st.mean) / 4.0
                            if md < best_d:
                                best_d = md
                                oth_o, od = c, cd
                    except Exception:
                        pass

        stats["tex_checked"] += 1

        # Compare same-codec pair (Android JP vs Android TW/EN) when available to avoid ASTC<->DXT5 false positives
        cmp_d = ref_d if (is_pc and ref_d is not None) else jd
        use_same_codec = (not is_pc) or (ref_d is not None)
        if use_same_codec and ref_d is not None:
            stats["ref_oracle_used"] += 1

        # Fast path: exact same dims + format + raw bytes -> identical!
        if use_same_codec and cmp_d.m_Width == od.m_Width and cmp_d.m_Height == od.m_Height and cmp_d.m_TextureFormat == od.m_TextureFormat:
            if cmp_d.get_image_data() == od.get_image_data():
                continue

        # Pixel comparison (filters out minor ASTC/BC7 codec quantization differences on identical icons)
        try:
            j_img = cmp_d.image.convert("RGBA")
            o_img = od.image.convert("RGBA")
        except Exception:
            continue

        differs = False
        if j_img.size != o_img.size:
            differs = True
        else:
            diff_img = ImageChops.difference(j_img, o_img)
            stat = ImageStat.Stat(diff_img)
            mean_diff = sum(stat.mean) / 4.0
            max_diff = max(e[1] for e in stat.extrema)
            if use_same_codec:
                if mean_diff > 1.2 or (max_diff > 32 and mean_diff > 0.35):
                    differs = True
            else:
                # Fallback only for PC-exclusive textures absent in Android JP reference
                if mean_diff > 12.0:
                    differs = True

        if not differs:
            continue

        if is_pc:
            set_tex_pil_rgba32(o, o_img)
        else:
            set_tex_raw_inline(o, oth_o)
        stats["tex_updated"] += 1
        if len(stats["sample_updated"]) < 25:
            stats["sample_updated"].append(f"{nm} ({j_img.size}->{o_img.size})")

        # Update any standalone Sprites referencing this Texture2D using exact Texture2D PathID match first
        for sp_obj, sp_name in jp_tex_sprites.get((o.assets_file.name, o.path_id), []):
            oth_sp_match = None
            for cand_sp, cand_sn in oth_tex_sprites.get((mapped_af, oth_o.path_id), []):
                if cand_sn == sp_name:
                    oth_sp_match = cand_sp
                    break
            if oth_sp_match is None:
                oc = oth_sprites.get((mapped_af, sp_name), [])
                if len(oc) == 1:
                    oth_sp_match = oc[0]
            if oth_sp_match is not None:
                copy_sprite_geometry(sp_obj, oth_sp_match)
                stats["sprites_updated"] += 1

    return stats


def build_go_paths(af):
    """Map GameObject path_id -> full Transform/RectTransform hierarchy path inside one assets file."""
    go_name = {}
    go_to_tr = {}
    tr_parent = {}
    for pid, obj in af.objects.items():
        tn = obj.type.name
        if tn == "GameObject":
            raw = obj.get_raw_data()
            cnt = struct.unpack_from("<i", raw, 0)[0]
            off = 4 + cnt * 12 + 4
            nlen = struct.unpack_from("<i", raw, off)[0]
            go_name[pid] = raw[off + 4 : off + 4 + nlen].decode("utf-8", "replace")
        elif tn in ("Transform", "RectTransform"):
            d = obj.read()
            p_pid = d.m_Father.path_id if getattr(d, "m_Father", None) else 0
            g_pid = d.m_GameObject.path_id if getattr(d, "m_GameObject", None) else 0
            go_to_tr[g_pid] = pid
            tr_parent[pid] = (g_pid, p_pid)

    cache = {}

    def get_path(g_pid: int) -> str:
        if g_pid in cache:
            return cache[g_pid]
        parts = []
        cur_g = g_pid
        seen = set()
        while cur_g and cur_g not in seen:
            seen.add(cur_g)
            parts.append(go_name.get(cur_g, "?"))
            tr = go_to_tr.get(cur_g)
            if not tr or tr not in tr_parent:
                break
            _, p_tr = tr_parent[tr]
            if not p_tr or p_tr not in tr_parent:
                break
            cur_g = tr_parent[p_tr][0]
        res = "/".join(reversed(parts))
        cache[g_pid] = res
        return res

    return get_path


def extract_af_texts(af):
    """Extract all TMPro.TextMeshProUGUI & UnityEngine.UI.Text MonoBehaviours in af keyed by (cls, go_path)."""
    gp_fn = build_go_paths(af)
    sc_cache = {}

    def get_cls(fid: int, pid: int) -> str:
        k = (fid, pid)
        if k in sc_cache:
            return sc_cache[k]
        if fid == 0:
            taf = af
        else:
            ext_p = af.externals[fid - 1].path
            taf = af.parent.files.get(ext_p.lower()) or af.parent.files.get(os.path.basename(ext_p).lower())
        if not taf or pid not in taf.objects:
            sc_cache[k] = ""
            return ""
        ms = taf.objects[pid].read()
        v = f"{getattr(ms, 'm_Namespace', '')}.{ms.m_ClassName}".lstrip(".")
        sc_cache[k] = v
        return v

    out = defaultdict(list)
    for pid, o in af.objects.items():
        if o.type.name != "MonoBehaviour":
            continue
        raw = o.get_raw_data()
        if len(raw) < 96:
            continue
        go_fid, go_pid = struct.unpack_from("<iq", raw, 0)
        s_fid, s_pid = struct.unpack_from("<iq", raw, 16)
        cls = get_cls(s_fid, s_pid)
        if cls not in ("TMPro.TextMeshProUGUI", "UnityEngine.UI.Text"):
            continue
        nlen = struct.unpack_from("<I", raw, 28)[0]
        if nlen > 1024:
            continue
        n_pad = (4 - (nlen % 4)) % 4
        base_off = 32 + nlen + n_pad
        t_off = base_off + (56 if cls == "TMPro.TextMeshProUGUI" else 112)
        if t_off + 4 > len(raw):
            continue
        tlen = struct.unpack_from("<I", raw, t_off)[0]
        if tlen > 20000 or t_off + 4 + tlen > len(raw):
            continue
        txt = raw[t_off + 4 : t_off + 4 + tlen].decode("utf-8", "replace")
        path = gp_fn(go_pid)
        out[(cls, path)].append((o, t_off, tlen, txt))
    return out


def splice_unity_string(raw: bytes, t_off: int, old_len: int, new_text: str) -> bytes:
    """Replace a Unity length-prefixed 4-byte-aligned UTF-8 string inside raw MonoBehaviour bytes."""
    old_pad = (4 - (old_len % 4)) % 4
    old_end = t_off + 4 + old_len + old_pad
    nb = new_text.encode("utf-8")
    new_pad = (4 - (len(nb) % 4)) % 4
    return raw[:t_off] + struct.pack("<I", len(nb)) + nb + (b"\x00" * new_pad) + raw[old_end:]


def load_tmp_fontasset_typetree():
    """Load Unity 2022 TMPro.TMP_FontAsset TypeTreeNode from JP 5.1.0 external font bundle."""
    ext_fb = ARCHIVE / "android_jp_dmm" / "data" / "font" / "textmeshpro" / "fontasset" / "fot-hummingstd-b" / "fot-hummingstd-b group1_fallback.asset"
    ef = UnityPy.load(str(ext_fb))
    for o in ef.objects:
        if o.type.name == "MonoBehaviour":
            return o.serialized_type.node
    raise RuntimeError(f"TMP_FontAsset TypeTree not found in {ext_fb}")


def _read_u32_str(raw: bytes, off: int) -> tuple[str, int]:
    ln = struct.unpack_from("<I", raw, off)[0]
    s = raw[off + 4 : off + 4 + ln].decode("utf-8", "replace")
    return s, off + 4 + ((ln + 3) & ~3)


def _pack_u32_str(s: str) -> bytes:
    b = s.encode("utf-8")
    pad = (4 - (len(b) % 4)) % 4
    return struct.pack("<I", len(b)) + b + (b"\x00" * pad)


def _parse_quest_map_node_data(raw: bytes):
    """Parse QuestMapNodeData MonoBehaviour raw bytes -> (arr3_off, nodes, tail_off).
    Each node entry is (node_name, node_id, res_name, tail4_bytes)."""
    nlen = struct.unpack_from("<I", raw, 28)[0]
    off = 32 + ((nlen + 3) & ~3)
    c_cnt = struct.unpack_from("<I", raw, off)[0]
    off += 4
    for _ in range(c_cnt):
        off += 20
        _, off = _read_u32_str(raw, off)
        off += 32
    p_cnt = struct.unpack_from("<I", raw, off)[0]
    off += 4
    for _ in range(p_cnt):
        _, off = _read_u32_str(raw, off)
        off += 16
    arr3_off = off
    m_cnt = struct.unpack_from("<I", raw, off)[0]
    off += 4
    nodes = []
    for _ in range(m_cnt):
        s_name, off = _read_u32_str(raw, off)
        s_id, off = _read_u32_str(raw, off)
        s_res, off = _read_u32_str(raw, off)
        t4 = raw[off : off + 4]
        off += 4
        nodes.append((s_name, s_id, s_res, t4))
    return arr3_off, nodes, off


def transplant_quest_map_nodes(env_jp, env_oth) -> dict:
    """Transplant all 4 QuestMapNodeData_{1_0,2_0,2_1,2_2} ScriptableObject node names by NodeId."""
    target_names = ("QuestMapNodeData_1_0", "QuestMapNodeData_2_0", "QuestMapNodeData_2_1", "QuestMapNodeData_2_2")

    def index_qmn(env):
        af = env.file.files.get("resources.assets")
        out = {}
        if not af:
            return out
        for pid, o in af.objects.items():
            if o.type.name != "MonoBehaviour":
                continue
            raw = o.get_raw_data()
            if len(raw) < 48:
                continue
            nl = struct.unpack_from("<I", raw, 28)[0]
            if nl <= 64 and 32 + nl <= len(raw):
                nm = raw[32 : 32 + nl].decode("utf-8", "ignore")
                if nm in target_names:
                    out[nm] = o
        return out

    jp_map = index_qmn(env_jp)
    oth_map = index_qmn(env_oth)
    stats = {"assets_updated": 0, "nodes_replaced": 0, "per_asset": {}}

    for nm in target_names:
        jo = jp_map.get(nm)
        oo = oth_map.get(nm)
        if not jo or not oo:
            continue
        j_raw = jo.get_raw_data()
        o_raw = oo.get_raw_data()
        j_arr3, j_nodes, j_tail = _parse_quest_map_node_data(j_raw)
        _, o_nodes, _ = _parse_quest_map_node_data(o_raw)

        o_by_id = {}
        for o_name, o_id, o_res, _ in o_nodes:
            if o_id and o_name.strip():
                o_by_id[(o_id, o_res)] = o_name
                o_by_id.setdefault(o_id, o_name)

        rebuilt = bytearray(j_raw[:j_arr3])
        rebuilt.extend(struct.pack("<I", len(j_nodes)))
        rep = 0
        for j_name, j_id, j_res, t4 in j_nodes:
            new_name = o_by_id.get((j_id, j_res), o_by_id.get(j_id, j_name))
            if new_name != j_name and new_name.strip():
                rep += 1
            else:
                new_name = j_name
            rebuilt.extend(_pack_u32_str(new_name))
            rebuilt.extend(_pack_u32_str(j_id))
            rebuilt.extend(_pack_u32_str(j_res))
            rebuilt.extend(t4)
        rebuilt.extend(j_raw[j_tail:])
        jo.set_raw_data(bytes(rebuilt))
        stats["assets_updated"] += 1
        stats["nodes_replaced"] += rep
        stats["per_asset"][nm] = f"{rep}/{len(j_nodes)}"
    return stats


def _norm_go_path(path: str) -> str:
    """Normalize minor 4.3.0 <-> 5.1.0 hierarchy wrappers (e.g. MenuPlate/ButtonGroup/<Btn> -> MenuPlate/<Btn>)."""
    return path.replace("/ButtonGroup/", "/")


def transplant_scene_texts(env_jp, env_oth, lang: str = "") -> dict:
    """Transplant all built-in scene & resources.assets static TMP/UI.Text strings from env_oth into env_jp."""
    stats = {"files": 0, "matched": 0, "replaced": 0, "norm_replaced": 0, "fiction_verified": 0, "menu_verified": 0, "purchase_confirm_verified": 0}
    for af_name, jp_af in env_jp.file.files.items():
        if not hasattr(jp_af, "objects"):
            continue
        if not (af_name == "resources.assets" or af_name.startswith("level") or af_name.startswith("sharedassets")):
            continue
        oth_af_name = map_jp_af_to_other(af_name)
        oth_af = env_oth.file.files.get(oth_af_name)
        if oth_af is None or not hasattr(oth_af, "objects"):
            continue
        stats["files"] += 1
        jp_txts = extract_af_texts(jp_af)
        oth_txts = extract_af_texts(oth_af)

        # Build normalized-path index (removes /ButtonGroup/ wrapper present in TW/EN 4.3.0 MenuPlate)
        oth_norm = defaultdict(list)
        for (ocls, opath), olist in oth_txts.items():
            oth_norm[(ocls, _norm_go_path(opath))].extend(olist)

        for key, jlist in jp_txts.items():
            olist = oth_txts.get(key)
            via_norm = False
            if not olist or len(jlist) != len(olist):
                nkey = (key[0], _norm_go_path(key[1]))
                cand = oth_norm.get(nkey)
                if cand and len(cand) == len(jlist):
                    olist = cand
                    via_norm = True
                elif cand and len(jlist) >= 1 and len({x[3] for x in cand if x[3].strip()}) == 1:
                    # All localized siblings at normalized path carry identical official label
                    olist = [cand[0]] * len(jlist)
                    via_norm = True
                else:
                    continue
            for (j_obj, j_off, j_len, j_str), (_, _, _, o_str) in zip(jlist, olist):
                stats["matched"] += 1
                if o_str != j_str and o_str.strip():
                    new_raw = splice_unity_string(j_obj.get_raw_data(), j_off, j_len, o_str)
                    j_obj.set_raw_data(new_raw)
                    stats["replaced"] += 1
                    if via_norm:
                        stats["norm_replaced"] += 1
                    if "フィクション" in j_str:
                        stats["fiction_verified"] += 1
                    if "MenuPlate/" in key[1]:
                        stats["menu_verified"] += 1

        # Fix PurchaseConfirmationPopup TextSwitchGroup layout difference between JP 5.1.0 and TW/EN 4.3.0:
        # JP layout: [ItemName] [Text='を'] [ItemNumber] [InfoText='消費します。']
        # TW official prefab moved '消耗' to TextGroup1/InfoText and '個' to TextGroup1/TextGroup2/Text
        #   -> map Text='消耗', InfoText='個' so JP HorizontalLayout reads "[ItemName] 消耗 [ItemNumber] 個" (100% official TW words).
        # EN official prefab moved 'will be consumed.' to TextSwitchGroup/InfoText and cleared Text=''
        #   -> map Text='', InfoText='will be consumed.' so JP HorizontalLayout reads "[ItemName] [ItemNumber] will be consumed.".
        if af_name == "resources.assets" and lang in ("zh-TW", "en"):
            p_base = "PurchaseConfirmationPopup/CommonMainPlate/TextSwitchGroup"
            k_jp_txt = ("TMPro.TextMeshProUGUI", f"{p_base}/TextGroup1/TextGroup2/Text (TMP)")
            k_jp_inf = ("TMPro.TextMeshProUGUI", f"{p_base}/TextGroup1/TextGroup2/InfoText (TMP)")
            if k_jp_txt in jp_txts and k_jp_inf in jp_txts:
                if lang == "zh-TW":
                    o_consume = (oth_txts.get(("TMPro.TextMeshProUGUI", f"{p_base}/TextGroup1/InfoText (TMP)")) or [None])[0]
                    o_unit = (oth_txts.get(k_jp_txt) or [None])[0]
                    if o_consume and o_unit:
                        new_txt_s, new_inf_s = o_consume[3], o_unit[3]
                    else:
                        new_txt_s, new_inf_s = None, None
                else:
                    o_inf = (oth_txts.get(("TMPro.TextMeshProUGUI", f"{p_base}/InfoText (TMP)")) or [None])[0]
                    new_txt_s = ""
                    new_inf_s = o_inf[3] if o_inf else None
                if new_txt_s is not None and new_inf_s is not None:
                    # Re-extract fresh offsets because k_jp_txt may have been patched above
                    fresh_txts = extract_af_texts(jp_af)
                    for target_k, repl_s in ((k_jp_txt, new_txt_s), (k_jp_inf, new_inf_s)):
                        for j_obj, j_off, j_len, j_str in fresh_txts.get(target_k, []):
                            if j_str != repl_s:
                                j_obj.set_raw_data(splice_unity_string(j_obj.get_raw_data(), j_off, j_len, repl_s))
                                stats["replaced"] += 1
                            stats["purchase_confirm_verified"] += 1
    return stats


def _find_mb_by_name(af, target_name: str):
    target_b = target_name.encode("utf-8")
    for pid, o in af.objects.items():
        if o.type.name != "MonoBehaviour":
            continue
        raw = o.get_raw_data()
        if len(raw) < 36:
            continue
        nl = struct.unpack_from("<I", raw, 28)[0]
        if nl == len(target_b) and raw[32 : 32 + nl] == target_b:
            return pid, o
    return None, None


def transplant_fonts(env_jp, env_oth, lang: str, tmp_node) -> list[str]:
    """Install authentic official fonts per language:
      - zh-TW: ResourceHanRoundedTW-Bold (for FOT-HummingStd-B) + SourceHanSansTW-Bold (for A-OTF-ShinMGoPro-Bold),
               clear both Group1 static JP kanji tables (699 chars), and wire ResourceHanRoundedCN-Bold into
               TMP Settings global m_fallbackFontAssets via LiberationSans SDF - Fallback for 0 missing JP 4.4-5.1 glyphs!
      - en:    Keep native FOT-HummingStd-B, install official EN 4.3.0 FOT-UDMarugo_LargePr6N-B into
               A-OTF-ShinMGoPro-Bold, and clear A-OTF-ShinMGoPro-Bold Group1 static table.
    """
    oth_fonts = {}
    for o in env_oth.objects:
        if o.type.name == "Font":
            d = o.read()
            b = bytes(d.m_FontData)
            if len(b) > 1000:
                oth_fonts[d.m_Name] = b

    patched = []
    noto_bold_pid = None

    if lang == "zh-TW":
        tw_rounded = oth_fonts.get("ResourceHanRoundedTW-Bold")
        tw_sans = oth_fonts.get("SourceHanSansTW-Bold")
        cn_rounded = oth_fonts.get("ResourceHanRoundedCN-Bold")
        cn_sans = oth_fonts.get("SourceHanSansCN-Bold")
        assert tw_rounded and len(tw_rounded) > 5_000_000, "Official ResourceHanRoundedTW-Bold missing"
        assert tw_sans and len(tw_sans) > 4_000_000, "Official SourceHanSansTW-Bold missing"
        assert cn_rounded and len(cn_rounded) > 8_000_000, "Official ResourceHanRoundedCN-Bold missing"
        assert cn_sans and len(cn_sans) > 5_000_000, "Official SourceHanSansCN-Bold missing"

        for o in env_jp.objects:
            if o.type.name != "Font":
                continue
            d = o.read()
            if d.m_Name == "FOT-HummingStd-B":
                d.m_FontData = tw_rounded
                d.save()
                patched.append(f"{d.m_Name}<-ResourceHanRoundedTW-Bold({len(tw_rounded):,})")
            elif d.m_Name == "A-OTF-ShinMGoPro-Bold":
                d.m_FontData = tw_sans
                d.save()
                patched.append(f"{d.m_Name}<-SourceHanSansTW-Bold({len(tw_sans):,})")
            elif d.m_Name == "NotoSansJP-Bold":
                d.m_FontData = cn_rounded
                d.save()
                if o.assets_file.name == "resources.assets":
                    noto_bold_pid = o.path_id
                patched.append(f"{d.m_Name}<-ResourceHanRoundedCN-Bold({len(cn_rounded):,})")
            elif d.m_Name == "NotoSansJP-Regular":
                d.m_FontData = cn_sans
                d.save()
                patched.append(f"{d.m_Name}<-SourceHanSansCN-Bold({len(cn_sans):,})")

        # Clear static 699 JP pre-baked glyphs from BOTH built-in Group1 TMP_FontAssets
        s0 = env_jp.file.files.get("sharedassets0.assets")
        ref_fb_tt = None
        if s0:
            _, fb_o = _find_mb_by_name(s0, "FOT-HummingStd-B Group1_FallBack")
            if fb_o:
                ref_fb_tt = fb_o.read_typetree(tmp_node)
            for g1_name in ("FOT-HummingStd-B Group1", "A-OTF-ShinMGoPro-Bold Group1"):
                _, g1_o = _find_mb_by_name(s0, g1_name)
                if g1_o:
                    tt = g1_o.read_typetree(tmp_node)
                    prev_n = len(tt.get("m_CharacterTable", []))
                    tt["m_CharacterTable"] = []
                    g1_o.save_typetree(tt, tmp_node)
                    patched.append(f"cleared {g1_name} static chars ({prev_n}->0)")

        # Wire official ResourceHanRoundedCN-Bold (via NotoSansJP-Bold Font slot) into TMP Settings global fallback
        res_af = env_jp.file.files.get("resources.assets")
        if res_af and noto_bold_pid is not None:
            lib_fb_pid, lib_fb_o = _find_mb_by_name(res_af, "LiberationSans SDF - Fallback")
            _, ts_o = _find_mb_by_name(res_af, "TMP Settings")
            if lib_fb_o and ts_o:
                ltt = lib_fb_o.read_typetree(tmp_node)
                ltt["m_AtlasPopulationMode"] = 1
                ltt["m_SourceFontFile"] = {"m_FileID": 0, "m_PathID": noto_bold_pid}
                ltt["m_CharacterTable"] = []
                ltt["m_GlyphTable"] = []
                ltt["m_UsedGlyphRects"] = []
                ltt["m_AtlasWidth"] = 2048
                ltt["m_AtlasHeight"] = 2048
                ltt["m_AtlasPadding"] = 4
                ltt["m_AtlasRenderMode"] = 4165
                ltt["m_IsMultiAtlasTexturesEnabled"] = True
                ltt["m_ClearDynamicDataOnBuild"] = True
                ltt["m_FreeGlyphRects"] = [{"m_X": 0, "m_Y": 0, "m_Width": 2047, "m_Height": 2047}]
                if ref_fb_tt:
                    for fk in ("m_FaceInfo", "m_fontInfo", "m_CreationSettings", "m_AtlasWidth", "m_AtlasHeight", "m_AtlasPadding", "m_AtlasRenderMode", "m_FreeGlyphRects"):
                        if fk in ref_fb_tt:
                            ltt[fk] = ref_fb_tt[fk]
                lib_fb_o.save_typetree(ltt, tmp_node)

                # Clear pre-baked 512x512 LiberationSans atlas Texture2D to empty 0x0 Alpha8 dynamic atlas
                for atex_ref in ltt.get("m_AtlasTextures", []):
                    tpid = atex_ref.get("m_PathID", 0)
                    if atex_ref.get("m_FileID", 0) == 0 and tpid in res_af.objects:
                        tobj = res_af.objects[tpid]
                        if tobj.type.name == "Texture2D":
                            ttt = tobj.read_typetree()
                            ttt["m_Width"] = 0
                            ttt["m_Height"] = 0
                            ttt["m_CompleteImageSize"] = 0
                            ttt["m_TextureFormat"] = 1  # Alpha8
                            ttt["m_MipCount"] = 1
                            ttt["image data"] = b""
                            if "m_StreamData" in ttt and isinstance(ttt["m_StreamData"], dict):
                                ttt["m_StreamData"]["offset"] = 0
                                ttt["m_StreamData"]["size"] = 0
                                ttt["m_StreamData"]["path"] = ""
                            tobj.save_typetree(ttt)
                            patched.append(f"cleared fallback atlas Texture2D pid={tpid} -> 0x0 Alpha8")

                # Sync fallback Material SDF shader parameters to match FOT-HummingStd-B Group1 Material (2048px, pad=4 -> GradientScale=5)
                mat_ref = ltt.get("material", {})
                mpid = mat_ref.get("m_PathID", 0)
                if mat_ref.get("m_FileID", 0) == 0 and mpid in res_af.objects:
                    mobj = res_af.objects[mpid]
                    if mobj.type.name == "Material":
                        mtt = mobj.read_typetree()
                        overrides = {
                            "_TextureWidth": 2048.0,
                            "_TextureHeight": 2048.0,
                            "_GradientScale": 5.0,
                            "_ScaleRatioA": 0.8,
                            "_ScaleRatioB": 0.65,
                            "_ScaleRatioC": 0.65,
                        }
                        mfloats = mtt.get("m_SavedProperties", {}).get("m_Floats", [])
                        new_floats = []
                        for item in mfloats:
                            if isinstance(item, (list, tuple)) and len(item) == 2:
                                k, v = item
                                new_floats.append((k, overrides.get(k, v)))
                            elif isinstance(item, dict) and "first" in item:
                                item["second"] = overrides.get(item["first"], item["second"])
                                new_floats.append(item)
                            else:
                                new_floats.append(item)
                        mtt["m_SavedProperties"]["m_Floats"] = new_floats
                        mobj.save_typetree(mtt)
                        patched.append(f"synced fallback Material pid={mpid} SDF params (2048, GradientScale=5)")

                ts_raw = ts_o.get_raw_data()
                sp_idx = ts_raw.find(b"Sprite Assets/")
                assert sp_idx > 28, "TMP Settings Sprite Assets/ anchor not found"
                fb_off = sp_idx - 24
                cur_cnt = struct.unpack_from("<I", ts_raw, fb_off)[0]
                assert cur_cnt == 0, f"Unexpected existing TMP Settings fallback count: {cur_cnt}"
                new_ts = ts_raw[:fb_off] + struct.pack("<Iiq", 1, 0, lib_fb_pid) + ts_raw[fb_off + 4 :]
                ts_o.set_raw_data(new_ts)
                patched.append(f"TMP Settings global fallback <- LiberationSans SDF - Fallback(pid={lib_fb_pid})->ResourceHanRoundedCN-Bold(pid={noto_bold_pid})")

    elif lang == "en":
        en_udmarugo = oth_fonts.get("FOT-UDMarugo_LargePr6N-B")
        assert en_udmarugo and len(en_udmarugo) > 5_000_000, "Official EN FOT-UDMarugo_LargePr6N-B missing"
        for o in env_jp.objects:
            if o.type.name != "Font":
                continue
            d = o.read()
            if d.m_Name == "A-OTF-ShinMGoPro-Bold":
                d.m_FontData = en_udmarugo
                d.save()
                patched.append(f"{d.m_Name}<-FOT-UDMarugo_LargePr6N-B({len(en_udmarugo):,})")
            elif d.m_Name == "FOT-HummingStd-B":
                patched.append(f"{d.m_Name}<-verbatim JP/EN FOT-HummingStd-B({len(bytes(d.m_FontData)):,})")

        # Clear static pre-baked glyphs from A-OTF-ShinMGoPro-Bold Group1 so EN Latin + JP fallback use FOT-UDMarugo_LargePr6N-B
        s0 = env_jp.file.files.get("sharedassets0.assets")
        if s0:
            _, g1_o = _find_mb_by_name(s0, "A-OTF-ShinMGoPro-Bold Group1")
            if g1_o:
                tt = g1_o.read_typetree(tmp_node)
                prev_n = len(tt.get("m_CharacterTable", []))
                tt["m_CharacterTable"] = []
                g1_o.save_typetree(tt, tmp_node)
                patched.append(f"cleared A-OTF-ShinMGoPro-Bold Group1 static chars ({prev_n}->0)")

    return patched


def install_jp_tw_union_fallback_font(env_jp, env_tw, tmp_node) -> list[str]:
    """Keep 100% of JP 5.1.0 native fonts/static tables untouched, and attach official TW
    ResourceHanRoundedTW-Bold into the unused 0-byte FOT-ChiaroStd-B Font slot in resources.assets
    wired to TMP Settings global m_fallbackFontAssets. Eliminates tofu boxes (e.g. 太公望（□□隊隊員）)
    on TW/Global-exclusive union gachas in JP mode without altering a single Japanese glyph."""
    tw_rounded = None
    for o in env_tw.objects:
        if o.type.name == "Font":
            d = o.read()
            if d.m_Name == "ResourceHanRoundedTW-Bold":
                b = bytes(d.m_FontData)
                if len(b) > 5_000_000:
                    tw_rounded = b
                    break
    assert tw_rounded and len(tw_rounded) > 5_000_000, "Official ResourceHanRoundedTW-Bold missing in TW APK"

    patched = []
    res_af = env_jp.file.files.get("resources.assets")
    assert res_af is not None, "resources.assets missing in JP data.unity3d"

    tw_fb_pid = None
    for pid, o in res_af.objects.items():
        if o.type.name == "Font":
            d = o.read()
            if d.m_Name == "FOT-ChiaroStd-B":
                d.m_FontData = tw_rounded
                d.save()
                tw_fb_pid = pid
                patched.append(f"resources.assets Font FOT-ChiaroStd-B(pid={pid})<-ResourceHanRoundedTW-Bold({len(tw_rounded):,})")
                break
    assert tw_fb_pid is not None, "Unused FOT-ChiaroStd-B slot not found in JP resources.assets"

    s0 = env_jp.file.files.get("sharedassets0.assets")
    ref_fb_tt = None
    if s0:
        _, fb_o = _find_mb_by_name(s0, "FOT-HummingStd-B Group1_FallBack")
        if fb_o:
            ref_fb_tt = fb_o.read_typetree(tmp_node)

    lib_fb_pid, lib_fb_o = _find_mb_by_name(res_af, "LiberationSans SDF - Fallback")
    _, ts_o = _find_mb_by_name(res_af, "TMP Settings")
    assert lib_fb_o is not None and ts_o is not None, "LiberationSans SDF - Fallback or TMP Settings missing in JP"

    ltt = lib_fb_o.read_typetree(tmp_node)
    ltt["m_AtlasPopulationMode"] = 1
    ltt["m_SourceFontFile"] = {"m_FileID": 0, "m_PathID": tw_fb_pid}
    ltt["m_CharacterTable"] = []
    ltt["m_GlyphTable"] = []
    ltt["m_UsedGlyphRects"] = []
    ltt["m_AtlasWidth"] = 2048
    ltt["m_AtlasHeight"] = 2048
    ltt["m_AtlasPadding"] = 4
    ltt["m_AtlasRenderMode"] = 4165
    ltt["m_IsMultiAtlasTexturesEnabled"] = True
    ltt["m_ClearDynamicDataOnBuild"] = True
    ltt["m_FreeGlyphRects"] = [{"m_X": 0, "m_Y": 0, "m_Width": 2047, "m_Height": 2047}]
    if ref_fb_tt:
        for fk in ("m_FaceInfo", "m_fontInfo", "m_CreationSettings", "m_AtlasWidth", "m_AtlasHeight", "m_AtlasPadding", "m_AtlasRenderMode", "m_FreeGlyphRects"):
            if fk in ref_fb_tt:
                ltt[fk] = ref_fb_tt[fk]
    lib_fb_o.save_typetree(ltt, tmp_node)

    for atex_ref in ltt.get("m_AtlasTextures", []):
        tpid = atex_ref.get("m_PathID", 0)
        if atex_ref.get("m_FileID", 0) == 0 and tpid in res_af.objects:
            tobj = res_af.objects[tpid]
            if tobj.type.name == "Texture2D":
                ttt = tobj.read_typetree()
                ttt["m_Width"] = 0
                ttt["m_Height"] = 0
                ttt["m_CompleteImageSize"] = 0
                ttt["m_TextureFormat"] = 1  # Alpha8
                ttt["m_MipCount"] = 1
                ttt["image data"] = b""
                if "m_StreamData" in ttt and isinstance(ttt["m_StreamData"], dict):
                    ttt["m_StreamData"]["offset"] = 0
                    ttt["m_StreamData"]["size"] = 0
                    ttt["m_StreamData"]["path"] = ""
                tobj.save_typetree(ttt)
                patched.append(f"cleared JP fallback atlas Texture2D pid={tpid} -> 0x0 Alpha8")

    mat_ref = ltt.get("material", {})
    mpid = mat_ref.get("m_PathID", 0)
    if mat_ref.get("m_FileID", 0) == 0 and mpid in res_af.objects:
        mobj = res_af.objects[mpid]
        if mobj.type.name == "Material":
            mtt = mobj.read_typetree()
            overrides = {
                "_TextureWidth": 2048.0,
                "_TextureHeight": 2048.0,
                "_GradientScale": 5.0,
                "_ScaleRatioA": 0.8,
                "_ScaleRatioB": 0.65,
                "_ScaleRatioC": 0.65,
            }
            mfloats = mtt.get("m_SavedProperties", {}).get("m_Floats", [])
            new_floats = []
            for item in mfloats:
                if isinstance(item, (list, tuple)) and len(item) == 2:
                    k, v = item
                    new_floats.append((k, overrides.get(k, v)))
                elif isinstance(item, dict) and "first" in item:
                    item["second"] = overrides.get(item["first"], item["second"])
                    new_floats.append(item)
                else:
                    new_floats.append(item)
            mtt["m_SavedProperties"]["m_Floats"] = new_floats
            mobj.save_typetree(mtt)
            patched.append(f"synced JP fallback Material pid={mpid} SDF params (2048, GradientScale=5)")

    ts_raw = ts_o.get_raw_data()
    sp_idx = ts_raw.find(b"Sprite Assets/")
    assert sp_idx > 28, "TMP Settings Sprite Assets/ anchor not found in JP"
    fb_off = sp_idx - 24
    cur_cnt = struct.unpack_from("<I", ts_raw, fb_off)[0]
    assert cur_cnt == 0, f"Unexpected existing JP TMP Settings fallback count: {cur_cnt}"
    new_ts = ts_raw[:fb_off] + struct.pack("<Iiq", 1, 0, lib_fb_pid) + ts_raw[fb_off + 4 :]
    ts_o.set_raw_data(new_ts)
    patched.append(f"JP TMP Settings global fallback <- LiberationSans SDF - Fallback(pid={lib_fb_pid})->ResourceHanRoundedTW-Bold(pid={tw_fb_pid})")
    return patched


def build_one(plat: str, lang: str, jp_u3d_path: Path, oth_u3d_path: Path | None, out_path: Path, jp_ref_path: Path | None = None) -> dict:
    t0 = time.time()
    out_path.parent.mkdir(parents=True, exist_ok=True)
    if lang == "ja":
        assert oth_u3d_path is not None and oth_u3d_path.is_file(), "TW data.unity3d required for JP TW-union fallback font"
        print(f"[{plat}/ja] Installing TW union secondary fallback font (100% native JP untouched)...", flush=True)
        env_jp = UnityPy.load(str(jp_u3d_path))
        env_tw = UnityPy.load(str(oth_u3d_path))
        tmp_node = load_tmp_fontasset_typetree()
        fonts = install_jp_tw_union_fallback_font(env_jp, env_tw, tmp_node)
        tmp_out = Path(tempfile.gettempdir()) / f"legeclo_u3d_{plat}_ja.unity3d"
        with open(tmp_out, "wb") as f:
            f.write(env_jp.file.save(packer="lz4"))
        # Round-trip verify fallback slot + untouched JP SpriteAtlases
        venv = UnityPy.load(str(tmp_out))
        assert sum(1 for o in venv.objects if o.type.name == "SpriteAtlas") == 19
        res_af = venv.file.files["resources.assets"]
        chk_chiaro = [len(bytes(o.read().m_FontData)) for o in res_af.objects.values() if o.type.name == "Font" and o.read().m_Name == "FOT-ChiaroStd-B"]
        assert chk_chiaro and chk_chiaro[0] > 5_000_000, f"JP fallback font round-trip failed: {chk_chiaro}"
        _, ts_v = _find_mb_by_name(res_af, "TMP Settings")
        ts_raw = ts_v.get_raw_data()
        # Inserting 12 bytes (1 PPtr) before Sprite Assets/ shifts the anchor from -24 to -36
        assert struct.unpack_from("<I", ts_raw, ts_raw.find(b"Sprite Assets/") - 36)[0] == 1
        del venv
        shutil.copy2(tmp_out, out_path)
        tmp_out.unlink(missing_ok=True)
        dt = round(time.time() - t0, 1)
        print(f"[{plat}/ja] DONE in {dt}s ({out_path.stat().st_size:,} B): {fonts[-1]}", flush=True)
        return {"plat": plat, "lang": lang, "size": out_path.stat().st_size, "fonts": fonts, "sec": dt}

    is_pc = plat == "pc"
    print(f"[{plat}/{lang}] Loading JP 5.1.0 & official {lang} 4.3.0 data.unity3d...", flush=True)
    env_jp = UnityPy.load(str(jp_u3d_path))
    env_oth = UnityPy.load(str(oth_u3d_path))
    env_jp_ref = UnityPy.load(str(jp_ref_path)) if (is_pc and jp_ref_path is not None and jp_ref_path.is_file()) else None
    tmp_node = load_tmp_fontasset_typetree()

    print(f"[{plat}/{lang}] 1/5 Transplanting authentic {lang} official fonts...", flush=True)
    fonts = transplant_fonts(env_jp, env_oth, lang=lang, tmp_node=tmp_node)

    print(f"[{plat}/{lang}] 2/5 Transplanting all 19 SpriteAtlases & packed Sprites...", flush=True)
    sa_stats = transplant_sprite_atlases(env_jp, env_oth, is_pc=is_pc)

    print(f"[{plat}/{lang}] 3/5 Transplanting differing standalone Texture2Ds & Sprites...", flush=True)
    tex_stats = transplant_standalone_textures_and_sprites(env_jp, env_oth, is_pc=is_pc, env_jp_ref=env_jp_ref)
    del env_jp_ref

    print(f"[{plat}/{lang}] 4/5 Transplanting built-in scene, MenuPlate & resources.assets static texts...", flush=True)
    txt_stats = transplant_scene_texts(env_jp, env_oth, lang=lang)
    assert txt_stats["fiction_verified"] >= 2, f"Expected >=2 fiction disclaimers replaced, got {txt_stats}"
    assert txt_stats["menu_verified"] >= 16, f"Expected >=16 MenuPlate TMP labels replaced, got {txt_stats}"
    assert txt_stats["purchase_confirm_verified"] >= 2, f"Expected PurchaseConfirmationPopup texts patched, got {txt_stats}"

    print(f"[{plat}/{lang}] 5/5 Transplanting 4 QuestMapNodeData world-map ScriptableObjects...", flush=True)
    qmn_stats = transplant_quest_map_nodes(env_jp, env_oth)
    assert qmn_stats["assets_updated"] == 4 and qmn_stats["nodes_replaced"] >= 300, f"QuestMapNodeData transplant short: {qmn_stats}"

    print(f"[{plat}/{lang}] Saving LZ4 bundle -> {out_path}...", flush=True)
    tmp_out = Path(tempfile.gettempdir()) / f"legeclo_u3d_{plat}_{lang}.unity3d"
    with open(tmp_out, "wb") as f:
        f.write(env_jp.file.save(packer="lz4"))

    # Round-trip load verification
    venv = UnityPy.load(str(tmp_out))
    chk_atlases = sum(1 for o in venv.objects if o.type.name == "SpriteAtlas")
    assert chk_atlases == 19, f"Round-trip SpriteAtlas count mismatch: {chk_atlases}"
    # Verify fiction disclaimer text in resources.assets
    res_af = venv.file.files["resources.assets"]
    f_raw = res_af.objects[356468].get_raw_data() if 356468 in res_af.objects else b""
    expected_kw = "本遊戲純屬虛構".encode("utf-8") if lang == "zh-TW" else b"This game is fiction"
    if f_raw:
        assert expected_kw in f_raw, f"Round-trip fiction disclaimer verification failed for {plat}/{lang}!"
    # Verify QuestMapNodeData_1_0 node 1 round-trip
    _, q1_o = _find_mb_by_name(res_af, "QuestMapNodeData_1_0")
    assert q1_o is not None
    _, q1_nodes, _ = _parse_quest_map_node_data(q1_o.get_raw_data())
    exp_node1 = "風車村" if lang == "zh-TW" else "Windmill"
    assert q1_nodes[0][0] == exp_node1, f"Round-trip QuestMapNodeData_1_0[0] expected {exp_node1!r}, got {q1_nodes[0][0]!r}"
    # Verify duplicate-name standalone Texture2D/Sprite invariants (prevents AchievePlate 200x120 -> 84x44 clobber)
    for tex_pid, exp_nm, exp_dims in (
        (1308, "AchievePlate", (200, 120)),
        (1651, "ActionSelectArrow", (87, 70)),
        (2010, "Background", (1104, 124)),
        (1853, "BattleButtonSkillPlate", (32, 32)),
    ):
        if tex_pid in res_af.objects:
            td_chk = res_af.objects[tex_pid].read()
            assert td_chk.m_Name == exp_nm and (td_chk.m_Width, td_chk.m_Height) == exp_dims, (
                f"Round-trip standalone Texture2D pid={tex_pid} corrupted: {td_chk.m_Name} "
                f"{td_chk.m_Width}x{td_chk.m_Height} != {exp_nm} {exp_dims}"
            )
    if 4380 in res_af.objects:
        sp_chk = res_af.objects[4380].read_typetree()
        r_chk, b_chk = sp_chk["m_Rect"], sp_chk["m_Border"]
        assert (int(r_chk["width"]), int(r_chk["height"])) == (200, 120) and int(b_chk["x"]) == 109 and int(b_chk["z"]) == 87, (
            f"Round-trip AchievePlate Sprite pid=4380 corrupted: rect={r_chk} border={b_chk}"
        )

    del venv
    shutil.copy2(tmp_out, out_path)
    try:
        tmp_out.unlink(missing_ok=True)
    except OSError:
        pass
    dt = round(time.time() - t0, 1)
    res = {
        "plat": plat,
        "lang": lang,
        "size": out_path.stat().st_size,
        "fonts": fonts,
        "sprite_atlases": sa_stats,
        "standalone_textures": tex_stats,
        "scene_texts": txt_stats,
        "quest_map_nodes": qmn_stats,
        "sec": dt,
    }
    print(
        f"[{plat}/{lang}] DONE in {dt}s ({res['size']:,} B): "
        f"atlases={sa_stats['atlases_updated']}/19 (sprites={sa_stats['sprites_updated']}, jp_only={sa_stats['jp_only_preserved']}), "
        f"standalone_tex={tex_stats['tex_updated']}, texts={txt_stats['replaced']} (menu={txt_stats['menu_verified']}), "
        f"map_nodes={qmn_stats['nodes_replaced']} ({qmn_stats['per_asset']})",
        flush=True,
    )
    return res


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--plat", choices=["android", "pc", "all"], default="all")
    ap.add_argument("--lang", choices=["ja", "zh-TW", "en", "all"], default="all")
    ap.add_argument("--pack-only", action="store_true", help="Only repack Android unity_core.zip from existing data.unity3d + global-metadata.dat")
    args = ap.parse_args()

    plats = ["android", "pc"] if args.plat == "all" else [args.plat]
    langs = ["ja", "zh-TW", "en"] if args.lang == "all" else [args.lang]

    if not args.pack_only:
        with tempfile.TemporaryDirectory(prefix="legeclo_u3d_src_") as td:
            td_p = Path(td)
            jp_and = td_p / "jp_and.unity3d"
            tw_and = td_p / "tw_and.unity3d"
            en_and = td_p / "en_and.unity3d"

            if "android" in plats or ("pc" in plats and any(l != "ja" for l in langs)):
                with zipfile.ZipFile(JP_APK) as z:
                    jp_and.write_bytes(z.read("assets/bin/Data/data.unity3d"))
            if "zh-TW" in langs or "ja" in langs:
                with zipfile.ZipFile(TW_APK) as z:
                    tw_and.write_bytes(z.read("assets/bin/Data/data.unity3d"))
            if "en" in langs:
                with zipfile.ZipFile(EN_APK) as z:
                    en_and.write_bytes(z.read("assets/bin/Data/data.unity3d"))

            for plat in plats:
                jp_src = jp_and if plat == "android" else JP_PC_U3D
                jp_ref = jp_and if plat == "pc" else None
                for lang in langs:
                    oth_src = tw_and if lang in ("ja", "zh-TW") else en_and
                    out_p = OUT_ROOT / plat / lang / "data.unity3d"
                    res = build_one(plat, lang, jp_src, oth_src, out_p, jp_ref_path=jp_ref)
                    per_audit = OUT_ROOT / f"unity3d_audit_{plat}_{lang}.json"
                    per_audit.write_text(json.dumps(res, ensure_ascii=False, indent=2), encoding="utf-8")
                    print(f"Saved audit report -> {per_audit.relative_to(REPO)}", flush=True)

    # Build ready-to-mount Android unity_core.zip (uncompressed data.unity3d + global-metadata.dat + unique unity_app_guid)
    if "android" in plats:
        with zipfile.ZipFile(JP_APK, "r") as zin:
            base_entries = {
                info.filename: (zin.read(info.filename), info.compress_type)
                for info in zin.infolist()
                if info.filename.startswith("assets/")
                and info.filename
                not in (
                    "assets/bin/Data/data.unity3d",
                    "assets/bin/Data/Managed/Metadata/global-metadata.dat",
                    "assets/bin/Data/unity_app_guid",
                    "assets/Movie/native/openingPv.usm.bytes",
                )
            }
            base_guid = zin.read("assets/bin/Data/unity_app_guid").decode("ascii").strip()
        for lang, tag in (("zh-TW", "tw"), ("en", "en")):
            if lang not in langs:
                continue
            u3d_p = OUT_ROOT / "android" / lang / "data.unity3d"
            md_p = OUT_ROOT / "android" / lang / "global-metadata.dat"
            if not (u3d_p.is_file() and md_p.is_file()):
                continue
            out_zip = OUT_ROOT / "android" / lang / "unity_core.zip"
            tmp_z = Path(tempfile.gettempdir()) / f"unity_core_{tag}.zip"
            with zipfile.ZipFile(tmp_z, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zout:
                for fn, (data, ct) in sorted(base_entries.items()):
                    zout.writestr(fn, data, compress_type=ct)
                h_md = hashlib.sha256(f"{base_guid}:{lang}:".encode("ascii") + md_p.read_bytes()).hexdigest()
                lang_guid = f"{h_md[:8]}-{h_md[8:12]}-{h_md[12:16]}-{h_md[16:20]}-{h_md[20:32]}"
                zout.writestr("assets/bin/Data/unity_app_guid", lang_guid.encode("ascii"), compress_type=zipfile.ZIP_DEFLATED)
                zout.write(md_p, "assets/bin/Data/Managed/Metadata/global-metadata.dat", compress_type=zipfile.ZIP_DEFLATED)
                zout.write(u3d_p, "assets/bin/Data/data.unity3d", compress_type=zipfile.ZIP_STORED)
            shutil.copy2(tmp_z, out_zip)
            tmp_z.unlink(missing_ok=True)
            print(f"[android/{lang}] Packed {out_zip.relative_to(REPO)} ({out_zip.stat().st_size:,} B)", flush=True)


if __name__ == "__main__":
    main()
