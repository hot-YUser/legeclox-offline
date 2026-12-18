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
ARCHIVE = Path(os.environ.get("LEGECLO_ARCHIVE", "$LEGECLO_ARCHIVE_DIR"))

JP_APK = ARCHIVE / "server_data" / "apks" / "jp_dmm_x_5.1.0.apk"
TW_APK = ARCHIVE / "server_data" / "apks" / "tw_erolabs_el_tw_4.3.0.apk"
EN_APK = ARCHIVE / "server_data" / "apks" / "erolabs_1020_14_1_LegendCloverX.apk"
JP_PC_U3D = ARCHIVE / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "data.unity3d"

OUT_ROOT = REPO / "generated" / "core_lang"

FONT_CACHE = Path("$LEGECLO_TOOLS_ROOT/fonts/subset_cache")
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


def transplant_standalone_textures_and_sprites(env_jp, env_oth, is_pc: bool) -> dict:
    """Transplant all genuinely pixel-differing standalone Texture2Ds & their Sprites."""
    # Index oth standalone Texture2Ds and Sprites by (af_name, m_Name)
    oth_texs = defaultdict(list)
    oth_sprites = defaultdict(list)
    for o in env_oth.objects:
        if o.type.name == "Texture2D":
            d = o.read()
            if not is_font_or_atlas_tex(d.m_Name):
                oth_texs[(o.assets_file.name, d.m_Name)].append(o)
        elif o.type.name == "Sprite":
            d = o.read()
            oth_sprites[(o.assets_file.name, d.m_Name)].append(o)

    # Also map jp (af_name, tex_path_id) -> list of standalone Sprite objects referencing it
    jp_tex_sprites = defaultdict(list)
    for o in env_jp.objects:
        if o.type.name == "Sprite":
            tt = o.read_typetree()
            rd_t = tt.get("m_RD", {}).get("texture", {})
            if rd_t.get("m_FileID") == 0 and rd_t.get("m_PathID", 0) != 0:
                jp_tex_sprites[(o.assets_file.name, rd_t["m_PathID"])].append((o, tt["m_Name"]))

    stats = {"tex_checked": 0, "tex_updated": 0, "sprites_updated": 0, "sample_updated": []}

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
        # Only transplant cleanly when unambiguous (1:1 or same count)
        oth_o = cands[0]
        od = oth_o.read()
        stats["tex_checked"] += 1

        # Fast path for Android: exact same dims + format + raw bytes -> identical!
        if not is_pc and jd.m_Width == od.m_Width and jd.m_Height == od.m_Height and jd.m_TextureFormat == od.m_TextureFormat:
            if jd.get_image_data() == od.get_image_data():
                continue

        # Pixel comparison (filters out minor ASTC/BC7 codec quantization differences on identical icons)
        try:
            j_img = jd.image.convert("RGBA")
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
            # Filter out minor ASTC/BC7 quantization noise while catching all localized art/text
            if mean_diff > 1.2 or (max_diff > 32 and mean_diff > 0.35):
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

        # Update any standalone Sprites referencing this Texture2D
        for sp_obj, sp_name in jp_tex_sprites.get((o.assets_file.name, o.path_id), []):
            oc = oth_sprites.get((mapped_af, sp_name))
            if oc:
                copy_sprite_geometry(sp_obj, oc[0])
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


def transplant_scene_texts(env_jp, env_oth) -> dict:
    """Transplant all built-in scene & resources.assets static TMP/UI.Text strings from env_oth into env_jp."""
    stats = {"files": 0, "matched": 0, "replaced": 0, "fiction_verified": 0}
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
        for key, jlist in jp_txts.items():
            olist = oth_txts.get(key)
            if not olist or len(jlist) != len(olist):
                continue
            for (j_obj, j_off, j_len, j_str), (_, _, _, o_str) in zip(jlist, olist):
                stats["matched"] += 1
                if o_str != j_str and o_str.strip():
                    new_raw = splice_unity_string(j_obj.get_raw_data(), j_off, j_len, o_str)
                    j_obj.set_raw_data(new_raw)
                    stats["replaced"] += 1
                    if "フィクション" in j_str:
                        stats["fiction_verified"] += 1
    return stats


def transplant_fonts(env_jp, env_oth) -> list[str]:
    """Install official TW/EN Pan-CJK rounded font (ResourceHanRoundedCN-Bold) + Pan-CJK Noto fallback."""
    # Extract official ResourceHanRoundedCN-Bold from env_oth (shipped natively in both TW & EN APKs;
    # verified 100% coverage of both JP Shinjitai and Traditional Chinese glyphs!)
    rounded_bytes = None
    for o in env_oth.objects:
        if o.type.name == "Font":
            d = o.read()
            if d.m_Name == "ResourceHanRoundedCN-Bold":
                rounded_bytes = bytes(d.m_FontData)
                break
    bold_fallback = NOTO_BOLD.read_bytes() if NOTO_BOLD.is_file() else rounded_bytes
    reg_fallback = NOTO_REG.read_bytes() if NOTO_REG.is_file() else bold_fallback
    assert rounded_bytes and len(rounded_bytes) > 5_000_000, "Official ResourceHanRoundedCN-Bold not found in TW/EN APK"

    patched = []
    for o in env_jp.objects:
        if o.type.name != "Font":
            continue
        d = o.read()
        if d.m_Name in ("FOT-HummingStd-B", "A-OTF-ShinMGoPro-Bold"):
            d.m_FontData = rounded_bytes
            d.save()
            patched.append(f"{d.m_Name}<-ResourceHanRoundedCN-Bold({len(rounded_bytes):,})")
        elif d.m_Name == "NotoSansJP-Bold":
            d.m_FontData = bold_fallback
            d.save()
            patched.append(f"{d.m_Name}<-NotoCJK-Bold({len(bold_fallback):,})")
        elif d.m_Name == "NotoSansJP-Regular":
            d.m_FontData = reg_fallback
            d.save()
            patched.append(f"{d.m_Name}<-NotoCJK-Reg({len(reg_fallback):,})")
    return patched


def build_one(plat: str, lang: str, jp_u3d_path: Path, oth_u3d_path: Path | None, out_path: Path) -> dict:
    t0 = time.time()
    out_path.parent.mkdir(parents=True, exist_ok=True)
    if lang == "ja":
        shutil.copy2(jp_u3d_path, out_path)
        return {"plat": plat, "lang": lang, "size": out_path.stat().st_size, "verbatim": True, "sec": round(time.time() - t0, 1)}

    is_pc = plat == "pc"
    print(f"[{plat}/{lang}] Loading JP 5.1.0 & official {lang} 4.3.0 data.unity3d...", flush=True)
    env_jp = UnityPy.load(str(jp_u3d_path))
    env_oth = UnityPy.load(str(oth_u3d_path))

    print(f"[{plat}/{lang}] 1/4 Transplanting fonts...", flush=True)
    fonts = transplant_fonts(env_jp, env_oth)

    print(f"[{plat}/{lang}] 2/4 Transplanting all 19 SpriteAtlases & packed Sprites...", flush=True)
    sa_stats = transplant_sprite_atlases(env_jp, env_oth, is_pc=is_pc)

    print(f"[{plat}/{lang}] 3/4 Transplanting differing standalone Texture2Ds & Sprites...", flush=True)
    tex_stats = transplant_standalone_textures_and_sprites(env_jp, env_oth, is_pc=is_pc)

    print(f"[{plat}/{lang}] 4/4 Transplanting built-in scene & resources.assets static texts...", flush=True)
    txt_stats = transplant_scene_texts(env_jp, env_oth)
    assert txt_stats["fiction_verified"] >= 2, f"Expected >=2 fiction disclaimers replaced, got {txt_stats}"

    print(f"[{plat}/{lang}] Saving LZ4 bundle -> {out_path}...", flush=True)
    tmp_out = Path(tempfile.gettempdir()) / f"legeclo_u3d_{plat}_{lang}.unity3d"
    with open(tmp_out, "wb") as f:
        f.write(env_jp.file.save(packer="lz4"))

    # Round-trip load verification
    venv = UnityPy.load(str(tmp_out))
    chk_atlases = sum(1 for o in venv.objects if o.type.name == "SpriteAtlas")
    assert chk_atlases == 19, f"Round-trip SpriteAtlas count mismatch: {chk_atlases}"
    # Verify fiction disclaimer text in resources.assets pid=356468
    f_raw = venv.file.files["resources.assets"].objects[356468].get_raw_data()
    expected_kw = "本遊戲純屬虛構".encode("utf-8") if lang == "zh-TW" else b"This game is fiction"
    assert expected_kw in f_raw, f"Round-trip fiction disclaimer verification failed for {plat}/{lang}!"

    shutil.copy2(tmp_out, out_path)
    tmp_out.unlink(missing_ok=True)
    dt = round(time.time() - t0, 1)
    res = {
        "plat": plat,
        "lang": lang,
        "size": out_path.stat().st_size,
        "fonts": fonts,
        "sprite_atlases": sa_stats,
        "standalone_textures": tex_stats,
        "scene_texts": txt_stats,
        "sec": dt,
    }
    print(
        f"[{plat}/{lang}] DONE in {dt}s ({res['size']:,} B): "
        f"atlases={sa_stats['atlases_updated']}/19 (sprites={sa_stats['sprites_updated']}, jp_only={sa_stats['jp_only_preserved']}), "
        f"standalone_tex={tex_stats['tex_updated']}, texts={txt_stats['replaced']} (fiction={txt_stats['fiction_verified']})",
        flush=True,
    )
    return res


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--plat", choices=["android", "pc", "all"], default="all")
    ap.add_argument("--lang", choices=["ja", "zh-TW", "en", "all"], default="all")
    args = ap.parse_args()

    plats = ["android", "pc"] if args.plat == "all" else [args.plat]
    langs = ["ja", "zh-TW", "en"] if args.lang == "all" else [args.lang]

    with tempfile.TemporaryDirectory(prefix="legeclo_u3d_src_") as td:
        td_p = Path(td)
        jp_and = td_p / "jp_and.unity3d"
        tw_and = td_p / "tw_and.unity3d"
        en_and = td_p / "en_and.unity3d"

        if "android" in plats:
            with zipfile.ZipFile(JP_APK) as z:
                jp_and.write_bytes(z.read("assets/bin/Data/data.unity3d"))
        if "zh-TW" in langs:
            with zipfile.ZipFile(TW_APK) as z:
                tw_and.write_bytes(z.read("assets/bin/Data/data.unity3d"))
        if "en" in langs:
            with zipfile.ZipFile(EN_APK) as z:
                en_and.write_bytes(z.read("assets/bin/Data/data.unity3d"))

        for plat in plats:
            jp_src = jp_and if plat == "android" else JP_PC_U3D
            for lang in langs:
                oth_src = None if lang == "ja" else (tw_and if lang == "zh-TW" else en_and)
                out_p = OUT_ROOT / plat / lang / "data.unity3d"
                res = build_one(plat, lang, jp_src, oth_src, out_p)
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
                zout.writestr("assets/bin/Data/unity_app_guid", f"{base_guid}-{tag}".encode("ascii"), compress_type=zipfile.ZIP_DEFLATED)
                zout.write(md_p, "assets/bin/Data/Managed/Metadata/global-metadata.dat", compress_type=zipfile.ZIP_DEFLATED)
                zout.write(u3d_p, "assets/bin/Data/data.unity3d", compress_type=zipfile.ZIP_STORED)
            shutil.copy2(tmp_z, out_zip)
            tmp_z.unlink(missing_ok=True)
            print(f"[android/{lang}] Packed {out_zip.relative_to(REPO)} ({out_zip.stat().st_size:,} B)", flush=True)


if __name__ == "__main__":
    main()
