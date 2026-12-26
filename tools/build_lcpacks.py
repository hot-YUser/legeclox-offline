#!/usr/bin/env python3
"""
Build semantic .lcpack asset bundles and lcpack_manifest.json for Legend Clover X v6.

Architecture:
  - 12 common-* packs (10 base + 2 lang): shared across Windows & Android.
    UnityFS TextAsset bundles have Block 0 stored uncompressed so m_TargetPlatform sits
    at an exact uncompressed byte offset (plat_off); Android writes verbatim (13) and
    Windows flips 1 byte (13 -> 19) on unpack with zero recompression.
  - 5 winr-* packs (3 base + 2 lang): Windows Direct3D 11 textures/shaders + TW/EN UI overlays
    (winr-ui-core includes the 73 exclusive gacha banners declared in fileInfo_winr_ja.json).
  - 5 dgs-* packs (3 base + 2 lang): Android GLES3/ASTC textures/shaders + TW/EN UI overlays
    (dgs-ui-core includes the 73 exclusive gacha banners declared in fileInfo_dgs_ja.json).
  - 22 packs total. Every .lcpack strictly < 1.95 GiB (safe for GitHub Release 2 GiB limit).
"""

from __future__ import annotations

import argparse
import concurrent.futures
import hashlib
import json
import os
import struct
import time
from pathlib import Path

try:
    import lz4.block
except ImportError:
    lz4 = None

REPO = Path(__file__).resolve().parent.parent
_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE = Path(_archive_env) if _archive_env else (REPO.parent / "archive")
AU_DIR = REPO / "generated" / "asset_union"
WINR_OV_DIR = REPO / "generated" / "winr_overlay"
DGS_OV_DIR = REPO / "generated" / "dgs_overlay"
CORE_LANG_DIR = REPO / "generated" / "core_lang"
MANIFEST_OUT = AU_DIR / "lcpack_manifest.json"

MAX_PACK_BYTES = int(1.95 * 1024 * 1024 * 1024)
COMMON_EXTS = (".acb.bytes", ".usm.bytes", ".skel.bytes", ".evsc.bytes", ".atlas.txt", ".json")


def _read_cstr(buf: bytes, off: int):
    end = buf.index(b"\x00", off)
    return buf[off:end], end + 1


def prepare_common_unityfs(raw: bytes, target_plat: int = 13):
    """Uncompress ONLY Block 0 of a UnityFS bundle and return (out_bytes, plat_off).
    Non-UnityFS files return (raw, -1)."""
    if not raw.startswith(b"UnityFS\x00"):
        return raw, -1
    if lz4 is None:
        raise RuntimeError("lz4.block module required to build common UnityFS packs; install lz4 in your Python environment.")

    _, p = _read_cstr(raw, 0)
    ver = struct.unpack_from(">I", raw, p)[0]
    p += 4
    _, p = _read_cstr(raw, p)  # unity version ("5.x.x")
    u_rev, p = _read_cstr(raw, p)  # revision ("2022.3.62f2")
    p_hdr_nums = p
    _, c_bi_sz, u_bi_sz, flags = struct.unpack_from(">QIII", raw, p)
    p += 20

    bi_at_end = bool(flags & 0x80)
    if bi_at_end:
        return raw, -1
    if ver >= 7:
        p = (p + 15) & ~15
    c_bi = raw[p : p + c_bi_sz]
    p_data_start = p + c_bi_sz
    if flags & 0x200:
        p_data_start = (p_data_start + 15) & ~15

    comp_type = flags & 0x3F
    if comp_type in (2, 3):
        bi = lz4.block.decompress(c_bi, uncompressed_size=u_bi_sz)
    elif comp_type == 0:
        bi = c_bi
    else:
        return raw, -1

    bp = 16
    bcount = struct.unpack_from(">I", bi, bp)[0]
    bp += 4
    blocks = []
    for _ in range(bcount):
        us, cs, bf = struct.unpack_from(">IIH", bi, bp)
        bp += 10
        blocks.append([us, cs, bf])
    nodes_tail = bi[bp:]

    b0_us, b0_cs, b0_bf = blocks[0]
    b0_raw = raw[p_data_start : p_data_start + b0_cs]
    b0_comp = b0_bf & 0x3F
    if b0_comp in (2, 3):
        b0 = bytearray(lz4.block.decompress(b0_raw, uncompressed_size=b0_us))
    elif b0_comp == 0:
        b0 = bytearray(b0_raw)
    else:
        return raw, -1

    marker = u_rev + b"\x00"
    idx = b0.find(marker, 0, min(len(b0), 256))
    if idx < 0:
        return raw, -1
    plat_off_in_b0 = idx + len(marker)
    if plat_off_in_b0 + 4 > len(b0):
        return raw, -1
    struct.pack_into("<I", b0, plat_off_in_b0, target_plat)

    blocks[0] = [len(b0), len(b0), b0_bf & ~0x3F]
    new_bi = bytearray(bi[:16]) + struct.pack(">I", bcount)
    for us, cs, bf in blocks:
        new_bi += struct.pack(">IIH", us, cs, bf)
    new_bi += nodes_tail
    new_c_bi = lz4.block.compress(bytes(new_bi), store_size=False) if comp_type in (2, 3) else bytes(new_bi)

    prefix = raw[:p_hdr_nums]
    pad_hdr = b"\x00" * (((p_hdr_nums + 20 + 15) & ~15) - (p_hdr_nums + 20)) if ver >= 7 else b""
    after_bi = p_hdr_nums + 20 + len(pad_hdr) + len(new_c_bi)
    pad_data = b"\x00" * (((after_bi + 15) & ~15) - after_bi) if (flags & 0x200) else b""
    rest_blocks = raw[p_data_start + b0_cs :]
    b0_file_off = after_bi + len(pad_data)
    plat_file_off = b0_file_off + plat_off_in_b0
    total_sz = b0_file_off + len(b0) + len(rest_blocks)
    hdr_nums = struct.pack(">QIII", total_sz, len(new_c_bi), len(new_bi), flags)
    out = prefix + hdr_nums + pad_hdr + new_c_bi + pad_data + bytes(b0) + rest_blocks
    return out, plat_file_off


def split_balanced(items, n_parts):
    """Split sorted (rel, src, sz, target_dir) items into n_parts balanced buckets."""
    buckets = [[] for _ in range(n_parts)]
    totals = [0] * n_parts
    # Preserve lexicographic grouping by slicing on cumulative size boundaries
    grand = sum(x[2] for x in items)
    target = max(1, grand / n_parts)
    cur = 0
    for it in items:
        if cur < n_parts - 1 and totals[cur] >= target and len(buckets[cur]) > 0:
            cur += 1
        buckets[cur].append(it)
        totals[cur] += it[2]
    return buckets


def build_pack_plan():
    w_list = json.loads((AU_DIR / "fileInfo_winr_ja.json").read_text(encoding="utf-8"))["List"]
    a_list = json.loads((AU_DIR / "fileInfo_dgs_ja.json").read_text(encoding="utf-8"))["List"]
    om = json.loads((AU_DIR / "overlay_manifest.json").read_text(encoding="utf-8"))
    w_map = {x["Name"]: x["Size"] for x in w_list}
    a_map = {x["Name"]: x["Size"] for x in a_list}

    win_res = ARCHIVE / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "resource"
    dgs_res = ARCHIVE / "android_jp_dmm" / "data"
    tw_dgs_res = ARCHIVE / "android_tw_union" / "data"
    en_dgs_res = ARCHIVE / "android_en" / "data"

    # Bucket definitions: id -> {platform, tier, scope, lang, label, items: [(rel, src, est_sz, target_dir, unity_common)]}
    packs = {}

    def add_pack(pid, platform, tier, scope, label, lang=""):
        packs[pid] = {
            "id": pid,
            "file": f"{pid}.lcpack",
            "platform": platform,
            "tier": tier,
            "scope": scope,
            "lang": lang,
            "label": label,
            "items": [],
        }

    # 10 Common base packs + 2 Common language packs (OP movie + localized scenarios)
    add_pack("common-core", "common", "common", "required", "核心劇情、骨架與靜態頁")
    add_pack("common-sound-core", "common", "common", "recommended", "BGM、音效與戰鬥／一般語音")
    add_pack("common-sound-chs", "common", "common", "optional", "角色個人劇情語音")
    add_pack("common-sound-hs", "common", "common", "optional", "親密劇情語音")
    for i in (1, 2, 3):
        add_pack(f"common-sound-adv-{i}", "common", "common", "optional", f"主線／活動劇情語音 ({i}/3)")
    for i in (1, 2, 3):
        add_pack(f"common-movie-adv-{i}", "common", "common", "optional", f"親密動態演出影片 ({i}/3)")
    add_pack("lang-zh-tw-common", "common", "common", "optional", "繁體中文片頭影片與全套劇情劇本", lang="zh-TW")
    add_pack("lang-en-common", "common", "common", "optional", "英文片頭影片與全套劇情劇本", lang="en")

    # 3 Windows base GPU packs + 2 Windows language packs (5.1 core + full DX11 overlay)
    add_pack("winr-ui-core", "winr", "winr", "required", "Windows UI、戰鬥、背景與特效")
    add_pack("winr-characters", "winr", "winr", "required", "Windows 角色立繪與材質")
    add_pack("winr-adv-art", "winr", "winr", "recommended", "Windows 劇情背景與 CG")
    add_pack("lang-zh-tw-winr", "winr", "winr", "optional", "Windows 繁體中文 5.1 核心與完整介面層", lang="zh-TW")
    add_pack("lang-en-winr", "winr", "winr", "optional", "Windows 英文 5.1 核心與完整介面層", lang="en")

    # 3 Android base GPU packs + 2 Android language packs (unity_core.zip + full GLES3 overlay)
    add_pack("dgs-ui-core", "dgs", "dgs", "required", "Android UI、戰鬥、背景與特效")
    add_pack("dgs-characters", "dgs", "dgs", "required", "Android 角色立繪與材質")
    add_pack("dgs-adv-art", "dgs", "dgs", "recommended", "Android 劇情背景與 CG")
    add_pack("lang-zh-tw-dgs", "dgs", "dgs", "optional", "Android 繁體中文 5.1 核心與完整介面層", lang="zh-TW")
    add_pack("lang-en-dgs", "dgs", "dgs", "optional", "Android 英文 5.1 核心與完整介面層", lang="en")

    ex_banners = sorted(om.get("exclusive_banners", []))
    assert len(ex_banners) == 73, f"Expected 73 exclusive_banners in overlay_manifest.json, got {len(ex_banners)}"
    ex_banners_set = set(ex_banners)

    sound_adv_all = []
    movie_adv_all = []

    for name in sorted(a_map.keys()):
        if name in ex_banners_set:
            # Exclusive banners come from TW overlay / TW archive, added explicitly below
            continue
        asz = a_map[name]
        if name == "dgs":
            packs["dgs-ui-core"]["items"].append(("dgs", dgs_res / "dgs", asz, "dgs", False))
            continue
        if name not in w_map:
            continue
        wsz = w_map[name]
        top = name.split("/")[0]

        if name.endswith(".acb.bytes"):
            parts = name.split("/")
            sub = parts[2] if len(parts) > 2 else "other"
            src = dgs_res / name
            if sub in ("bgm", "se", "chb", "chc"):
                packs["common-sound-core"]["items"].append((name, src, asz, "common", True))
            elif sub == "chs":
                packs["common-sound-chs"]["items"].append((name, src, asz, "common", True))
            elif sub == "hs":
                packs["common-sound-hs"]["items"].append((name, src, asz, "common", True))
            else:
                sound_adv_all.append((name, src, asz, "common", True))
        elif name.endswith(".usm.bytes"):
            src = dgs_res / name
            if top == "adv":
                movie_adv_all.append((name, src, asz, "common", True))
            else:
                packs["common-core"]["items"].append((name, src, asz, "common", True))
        elif name.endswith(COMMON_EXTS):
            packs["common-core"]["items"].append((name, dgs_res / name, asz, "common", True))
        else:
            # GPU/Shader split
            if top == "characters":
                packs["winr-characters"]["items"].append((name, win_res / name, wsz, "winr", False))
                packs["dgs-characters"]["items"].append((name, dgs_res / name, asz, "dgs", False))
            elif top == "adv":
                packs["winr-adv-art"]["items"].append((name, win_res / name, wsz, "winr", False))
                packs["dgs-adv-art"]["items"].append((name, dgs_res / name, asz, "dgs", False))
            else:
                packs["winr-ui-core"]["items"].append((name, win_res / name, wsz, "winr", False))
                packs["dgs-ui-core"]["items"].append((name, dgs_res / name, asz, "dgs", False))

    if "winr" in w_map:
        packs["winr-ui-core"]["items"].append(("winr", win_res / "winr", w_map["winr"], "winr", False))

    # Include the 73 exclusive gacha banners declared in fileInfo_{winr,dgs}_ja.json inside the
    # required base packs so lang=ja never hits 404 / AssetBundleLoadAsyncJob NRE on the gacha page.
    for rel in ex_banners:
        w_src = WINR_OV_DIR / "tw_overlay" / rel
        if not w_src.is_file():
            w_src = WINR_OV_DIR / "en_overlay" / rel
        assert w_src.is_file(), f"Missing exclusive banner for winr-ui-core: {rel}"
        packs["winr-ui-core"]["items"].append((rel, w_src, w_map.get(rel, w_src.stat().st_size), "winr", False))

        d_src = tw_dgs_res / rel
        if not d_src.is_file():
            d_src = en_dgs_res / rel
        assert d_src.is_file(), f"Missing exclusive banner for dgs-ui-core: {rel}"
        packs["dgs-ui-core"]["items"].append((rel, d_src, a_map.get(rel, d_src.stat().st_size), "dgs", False))

    for i, bucket in enumerate(split_balanced(sound_adv_all, 3), 1):
        packs[f"common-sound-adv-{i}"]["items"].extend(bucket)
    for i, bucket in enumerate(split_balanced(movie_adv_all, 3), 1):
        packs[f"common-movie-adv-{i}"]["items"].extend(bucket)

    # Trilingual 5.1.0 language packs (strictly separated into common / winr / dgs per language):
    # - lang-{zh-tw,en}-common: OP movie + localized scenarios
    # - lang-{zh-tw,en}-winr:   PC 5.1 core (data.unity3d + global-metadata.dat) + full DX11 overlay
    # - lang-{zh-tw,en}-dgs:    Android 5.1 core (unity_core.zip) + full GLES3 overlay
    dgs_sources_map = om.get("dgs_sources", {})
    for lang_key, suf, dgs_src_root, ov_sub in (
        ("zh-TW", "zh_tw", tw_dgs_res, "tw_overlay"),
        ("en", "en", en_dgs_res, "en_overlay"),
    ):
        lslug = lang_key.lower()
        d_fi = {x["Name"]: x["Size"] for x in json.loads((AU_DIR / f"fileInfo_dgs_{suf}.json").read_text(encoding="utf-8"))["List"]}
        w_fi = {x["Name"]: x["Size"] for x in json.loads((AU_DIR / f"fileInfo_winr_{suf}.json").read_text(encoding="utf-8"))["List"]}

        # 1. Official localized OP video -> lang-{lang}-common
        op_src = CORE_LANG_DIR / "common" / f"openingPv_{suf}.usm.bytes"
        if op_src.is_file():
            packs[f"lang-{lslug}-common"]["items"].append(
                (f"core_lang/openingPv_{suf}.usm.bytes", op_src, op_src.stat().st_size, "common", False)
            )

        # 2. PC 5.1.0 core layer -> lang-{lang}-winr
        for fname in ("data.unity3d", "global-metadata.dat"):
            c_src = CORE_LANG_DIR / "pc" / lang_key / fname
            if c_src.is_file():
                packs[f"lang-{lslug}-winr"]["items"].append(
                    (f"core_lang/{lang_key}/{fname}", c_src, c_src.stat().st_size, "winr", False)
                )

        # 3. Android 5.1.0 core ZIP -> lang-{lang}-dgs
        az_src = CORE_LANG_DIR / "android" / lang_key / "unity_core.zip"
        if az_src.is_file():
            packs[f"lang-{lslug}-dgs"]["items"].append(
                (f"core_lang/{lang_key}/unity_core.zip", az_src, az_src.stat().st_size, "dgs", False)
            )

        # 4. External overlays (dgs + winr + scenarios)
        dgs_src_tags = dgs_sources_map.get(lang_key, {})
        for rel in sorted(om["dgs"][lang_key]):
            if rel.startswith("adv/scenario/"):
                base = os.path.basename(rel)
                packs[f"lang-{lslug}-common"]["items"].append(
                    (f"scenario_{suf}/{base}", dgs_src_root / rel, d_fi.get(rel, 0), "common", True)
                )
            else:
                src_tag = dgs_src_tags.get(rel, "dgs_archive")
                if src_tag == "dgs_overlay":
                    d_src = DGS_OV_DIR / ov_sub / rel
                elif src_tag == "dgs_archive_tw":
                    d_src = tw_dgs_res / rel
                else:
                    d_src = dgs_src_root / rel
                packs[f"lang-{lslug}-dgs"]["items"].append(
                    (f"{ov_sub}/{rel}", d_src, d_fi.get(rel, 0), "dgs", False)
                )
        for rel in sorted(om["winr"][lang_key].keys()):
            if rel.startswith("adv/scenario/"):
                continue
            w_src = WINR_OV_DIR / ov_sub / rel
            packs[f"lang-{lslug}-winr"]["items"].append(
                (f"{ov_sub}/{rel}", w_src, w_fi.get(rel, 0), "winr", False)
            )

    # Static misc (official rescued jp_misc + archived el_tw_misc / el_en_misc) & notification into common-core
    jp_misc_dir = REPO / "assets_rescued" / "jp_misc"
    if jp_misc_dir.is_dir():
        for fp in sorted(jp_misc_dir.rglob("*")):
            if fp.is_file():
                rel = f"misc/jp_misc/{fp.relative_to(jp_misc_dir).as_posix()}"
                packs["common-core"]["items"].append((rel, fp, fp.stat().st_size, "common", False))

    misc_root = ARCHIVE / "server_data" / "misc_static"
    for sub in ("el_tw_misc", "el_en_misc"):
        sd = misc_root / sub
        if sd.is_dir():
            for fp in sorted(sd.rglob("*")):
                if fp.is_file():
                    rel = f"misc/{sub}/{fp.relative_to(sd).as_posix()}"
                    packs["common-core"]["items"].append((rel, fp, fp.stat().st_size, "common", False))

    for sub_tag, nd in (
        ("tw", ARCHIVE / "server_data" / "live_api_captures" / "notification_assets"),
        ("en", ARCHIVE / "server_data" / "live_api_captures" / "en" / "notification_assets"),
    ):
        if nd.is_dir():
            for fp in sorted(nd.rglob("*")):
                if fp.is_file():
                    rel = f"notification/{sub_tag}/{fp.relative_to(nd).as_posix()}"
                    packs["common-core"]["items"].append((rel, fp, fp.stat().st_size, "common", False))

    return packs


def _load_one_item(item):
    rel, src, _est_sz, target_dir, unity_common = item
    try:
        raw = src.read_bytes()
    except FileNotFoundError:
        return None
    plat_off = -1
    if unity_common:
        raw, plat_off = prepare_common_unityfs(raw, target_plat=13)
    return (rel, target_dir, raw, plat_off)


def write_lcpack_file(pack_def, out_path: Path | None):
    """Build or stream-hash one v1 .lcpack archive.

    When out_path is None, streams the exact byte sequence (entries + JSON index + LCPK footer)
    directly through SHA-256 without persisting multi-GB binaries to disk.
    """
    tmp = None
    fout = None
    if out_path is not None:
        out_path.parent.mkdir(parents=True, exist_ok=True)
        tmp = out_path.with_suffix(".lcpack.tmp")
        fout = open(tmp, "wb")
    h = hashlib.sha256()
    entries = []
    offset = 0
    written_files = 0
    skipped = 0
    items = pack_def["items"]

    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=16) as pool:
            batch_size = 128
            for start in range(0, len(items), batch_size):
                batch = items[start : start + batch_size]
                results = list(pool.map(_load_one_item, batch))
                for res in results:
                    if res is None:
                        skipped += 1
                        continue
                    rel, target_dir, raw, plat_off = res
                    if fout is not None:
                        fout.write(raw)
                    h.update(raw)
                    entries.append({
                        "path": rel,
                        "target_dir": target_dir,
                        "offset": offset,
                        "size": len(raw),
                        "plat_off": plat_off,
                    })
                    offset += len(raw)
                    written_files += 1
                if written_files and written_files % 2500 < batch_size:
                    print(f"  [{pack_def['id']}] {written_files}/{len(items)} files ({offset/1e6:.1f} MB)...", flush=True)

        idx_bytes = json.dumps(
            {
                "version": 1,
                "pack_id": pack_def["id"],
                "tier": pack_def["tier"],
                "entries": entries,
            },
            separators=(",", ":"),
            ensure_ascii=False,
        ).encode("utf-8")
        if fout is not None:
            fout.write(idx_bytes)
        h.update(idx_bytes)

        footer = struct.pack("<QI4s", offset, len(idx_bytes), b"LCPK")
        if fout is not None:
            fout.write(footer)
        h.update(footer)
    finally:
        if fout is not None:
            fout.close()

    total_sz = offset + len(idx_bytes) + 16
    if skipped > 0:
        if tmp is not None:
            tmp.unlink(missing_ok=True)
        raise RuntimeError(f"Pack {pack_def['id']} skipped {skipped} missing source file(s)!")
    if total_sz > MAX_PACK_BYTES:
        if tmp is not None:
            tmp.unlink(missing_ok=True)
        raise RuntimeError(f"Pack {pack_def['id']} exceeded 1.95 GiB limit: {total_sz:,} B")

    if tmp is not None and out_path is not None:
        tmp.replace(out_path)
    return total_sz, h.hexdigest(), written_files, skipped


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default="/tmp/legeclo_lcpacks", help="Output directory for .lcpack files")
    ap.add_argument("--manifest-only", action="store_true", help="Generate lcpack_manifest.json without writing .lcpack binaries")
    ap.add_argument("--compute-sha256", action="store_true", help="Stream-compute exact size & SHA-256 for selected packs (all 22 if no --pack given) without keeping multi-GB binaries on disk")
    ap.add_argument("--pack", action="append", default=[], help="Build/hash only specific pack ID(s)")
    ap.add_argument("--all", action="store_true", help="Build all 22 .lcpack bundles")
    args = ap.parse_args()

    t0 = time.time()
    packs = build_pack_plan()

    # Load existing manifest to preserve previously built exact sizes/SHA-256
    prev_by_id = {}
    if MANIFEST_OUT.is_file():
        try:
            old = json.loads(MANIFEST_OUT.read_text(encoding="utf-8"))
            for p in old.get("packs", []):
                prev_by_id[p["id"]] = p
        except Exception:
            pass

    build_ids = set(args.pack)
    if args.all:
        build_ids = set(packs.keys())
    stream_only = False
    if args.compute_sha256:
        if not build_ids:
            build_ids = set(packs.keys())
        stream_only = True
    if args.manifest_only:
        build_ids = set()

    out_dir = Path(args.out)
    manifest_packs = []

    for pid, pdef in packs.items():
        est_sz = sum(x[2] for x in pdef["items"])
        fcount = len(pdef["items"])
        sha = prev_by_id.get(pid, {}).get("sha256", "")
        sz = prev_by_id.get(pid, {}).get("size", est_sz)
        if sz <= 0:
            sz = est_sz

        if pid in build_ids:
            t1 = time.time()
            out_path = None if stream_only else (out_dir / pdef["file"])
            sz, sha, written, skipped = write_lcpack_file(pdef, out_path)
            fcount = written
            verb = "Hashed" if stream_only else "Built"
            print(
                f"[lcpack] {verb} {pid:22s}: {written:6d} files (skip={skipped}), "
                f"{sz/1e6:7.1f} MB, sha256={sha[:12]}... ({time.time()-t1:.1f}s)",
                flush=True,
            )

        # Include exact file list for optional packs so on-demand auto-fetch maps relPath -> packID
        files_index = []
        if pdef["scope"] == "optional" and pdef["lang"] == "":
            files_index = [x[0] for x in pdef["items"]]

        entry = {
            "id": pid,
            "file": pdef["file"],
            "platform": pdef["platform"],
            "tier": pdef["tier"],
            "scope": pdef["scope"],
            "label": pdef["label"],
            "size": sz,
            "sha256": sha,
            "file_count": fcount,
        }
        if pdef["lang"]:
            entry["lang"] = pdef["lang"]
        if files_index:
            entry["files"] = files_index
        manifest_packs.append(entry)

    manifest = {
        "version": 1,
        "asset_tag": "v6.0-assets",
        "packs": manifest_packs,
    }
    MANIFEST_OUT.parent.mkdir(parents=True, exist_ok=True)
    MANIFEST_OUT.write_text(json.dumps(manifest, separators=(",", ":"), ensure_ascii=False), encoding="utf-8")

    tot_common = sum(p["size"] for p in manifest_packs if p["platform"] == "common")
    tot_winr = sum(p["size"] for p in manifest_packs if p["platform"] == "winr")
    tot_dgs = sum(p["size"] for p in manifest_packs if p["platform"] == "dgs")
    n_common = sum(1 for p in manifest_packs if p["platform"] == "common")
    n_winr = sum(1 for p in manifest_packs if p["platform"] == "winr")
    n_dgs = sum(1 for p in manifest_packs if p["platform"] == "dgs")
    print(
        f"[lcpack] Wrote {MANIFEST_OUT} ({MANIFEST_OUT.stat().st_size:,} B) in {time.time()-t0:.1f}s\n"
        f"         Totals: common={tot_common/1e9:.2f} GB ({n_common} packs), "
        f"winr={tot_winr/1e9:.2f} GB ({n_winr} packs), dgs={tot_dgs/1e9:.2f} GB ({n_dgs} packs), "
        f"combined={(tot_common+tot_winr+tot_dgs)/1e9:.2f} GB",
        flush=True,
    )


if __name__ == "__main__":
    main()
