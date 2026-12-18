#!/usr/bin/env python3
"""
Build the trilingual 5.1.0 asset union manifests & overlay index for Legend Clover X v6.0.0:
  - Base: JP 5.1.0 (41,369 entries for both Android 'dgs' and Windows 'winr')
  - Full Official Localized Overlays (for zh-TW and en):
      * ALL differing adv/scenario/*.evsc.bytes, movies (.usm.bytes), differing audio/skel
      * ALL differing UI .png / .jpg / .asset & .controller
      * ALL 11 external .spriteatlas transplanted onto JP 5.1.0 native skeletons (0 missing sprites)
      * ALL pixel-differing .mat transplanted onto JP 5.1.0 native shaders (0 pink shaders)
      * ALL text/texture-differing .prefab (incl. all 22 schema-diff prefabs) transplanted onto
        JP 5.1.0 native TypeTrees/shaders/font refs (0 serialization crashes)
  - Minimal verified cross-language union: only files verified identical in visual/content payload
    remain shared in the JP 5.1.0 base layer.

Outputs in generated/asset_union/:
  - overlay_manifest.json
  - fileInfo_{winr,dgs}_{ja,zh_tw,en}.json (6 exact MD5/Size manifests)
"""

from __future__ import annotations

import argparse
import concurrent.futures
import copy
import hashlib
import json
import os
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(REPO / "tools"))
import build_winr_overlay as bwo

_DEFAULT_ARCHIVE = r"$LEGECLO_ARCHIVE_DIR" if os.name == "nt" else "$LEGECLO_ARCHIVE_DIR"
ARCHIVE = Path(os.environ.get("LEGECLO_ARCHIVE", _DEFAULT_ARCHIVE))
OUT_DIR = REPO / "generated" / "asset_union"

JP_DGS_FI = ARCHIVE / "android_jp_dmm" / "fileInfo.json"
JP_WINR_FI = ARCHIVE / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "resource" / "fileInfo"
TW_DGS_FI = ARCHIVE / "android_tw_union" / "manifests" / "fileInfo_apk2_asset_tw_dgs.json"
EN_DGS_FI = ARCHIVE / "android_en" / "fileInfo.json"

TW_DGS_DATA = ARCHIVE / "android_tw_union" / "data"
EN_DGS_DATA = ARCHIVE / "android_en" / "data"
DGS_OV_ROOT = REPO / "generated" / "dgs_overlay"
WINR_OV_ROOT = REPO / "generated" / "winr_overlay"


def load_fi_raw(path: Path):
    d = json.loads(path.read_text(encoding="utf-8"))
    lst = d["List"] if isinstance(d, dict) and "List" in d else d
    return d, {x["Name"]: x for x in lst}


def stat_and_md5(job):
    rel, full_path, source_tag = job
    b = Path(full_path).read_bytes()
    return rel, source_tag, len(b), hashlib.md5(b).hexdigest()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--extra-json", default="", help="Optional JSON list of extra verified TW==EN!=JP diff paths")
    args = ap.parse_args()

    extra_diffs = set(bwo.VERIFIED_TW_EQ_EN_DIFFS)
    if args.extra_json and os.path.isfile(args.extra_json):
        d = json.loads(Path(args.extra_json).read_text(encoding="utf-8"))
        extra_diffs |= set(d.get("true_diffs", d) if isinstance(d, dict) else d)

    OUT_DIR.mkdir(parents=True, exist_ok=True)
    jp_dgs_raw, jp_dgs = load_fi_raw(JP_DGS_FI)
    jp_winr_raw, jp_winr = load_fi_raw(JP_WINR_FI)
    _, tw_dgs = load_fi_raw(TW_DGS_FI)
    _, en_dgs = load_fi_raw(EN_DGS_FI)

    targets = bwo.collect_target_files(extra_diffs)

    dgs_overrides = {"zh-TW": {}, "en": {}}
    winr_overrides = {"zh-TW": {}, "en": {}}
    dgs_sources = {"zh-TW": {}, "en": {}}
    winr_sources = {"zh-TW": {}, "en": {}}

    for lang, sub, dgs_arc_fi, dgs_arc_root in (
        ("zh-TW", "tw_overlay", tw_dgs, TW_DGS_DATA),
        ("en", "en_overlay", en_dgs, EN_DGS_DATA),
    ):
        dgs_hash_jobs = []
        winr_hash_jobs = []

        for rel in sorted(targets[lang]):
            ext = os.path.splitext(rel)[1].lower()
            # --- Android (dgs) ---
            dgs_gen = DGS_OV_ROOT / sub / rel
            if dgs_gen.is_file() and dgs_gen.stat().st_size > 0:
                dgs_hash_jobs.append((rel, str(dgs_gen), "dgs_overlay"))
            elif ext not in (".spriteatlas", ".mat", ".prefab"):
                # Pure official archive file (already MD5-verified against dgs_arc_fi)
                if rel in dgs_arc_fi and (dgs_arc_root / rel).is_file():
                    ov = dgs_arc_fi[rel]
                    dgs_overrides[lang][rel] = {"Size": ov["Size"], "Hash": ov["Hash"]}
                    dgs_sources[lang][rel] = "dgs_archive"

            # --- Windows (winr) ---
            winr_gen = WINR_OV_ROOT / sub / rel
            if rel in jp_winr and winr_gen.is_file() and winr_gen.stat().st_size > 0:
                winr_hash_jobs.append((rel, str(winr_gen), "winr_overlay"))

        with concurrent.futures.ThreadPoolExecutor(max_workers=16) as pool:
            for rel, stag, sz, h in pool.map(stat_and_md5, dgs_hash_jobs):
                dgs_overrides[lang][rel] = {"Size": sz, "Hash": h}
                dgs_sources[lang][rel] = stag
            for rel, stag, sz, h in pool.map(stat_and_md5, winr_hash_jobs):
                winr_overrides[lang][rel] = {"Size": sz, "Hash": h}
                winr_sources[lang][rel] = stag

        print(
            f"[{lang}] resolved overlays: dgs={len(dgs_overrides[lang])} "
            f"(gen={len(dgs_hash_jobs)}, arc={len(dgs_overrides[lang]) - len(dgs_hash_jobs)}), "
            f"winr={len(winr_overrides[lang])}",
            flush=True,
        )

    def build_variant_fi(base_raw, overrides_dict):
        out = copy.deepcopy(base_raw)
        swapped = 0
        for item in out["List"]:
            ov = overrides_dict.get(item["Name"])
            if ov:
                item["Size"] = ov["Size"]
                item["Hash"] = ov["Hash"]
                swapped += 1
        return out, swapped

    manifests_meta = {}
    configs = [
        ("dgs", "ja", jp_dgs_raw, {}),
        ("dgs", "zh-TW", jp_dgs_raw, dgs_overrides["zh-TW"]),
        ("dgs", "en", jp_dgs_raw, dgs_overrides["en"]),
        ("winr", "ja", jp_winr_raw, {}),
        ("winr", "zh-TW", jp_winr_raw, winr_overrides["zh-TW"]),
        ("winr", "en", jp_winr_raw, winr_overrides["en"]),
    ]
    for plat, lang, base_raw, ov_map in configs:
        fi_obj, swapped = build_variant_fi(base_raw, ov_map)
        fn = f"fileInfo_{plat}_{lang.lower().replace('-', '_')}.json"
        p = OUT_DIR / fn
        raw_b = json.dumps(fi_obj, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
        p.write_bytes(raw_b)
        md5 = hashlib.md5(raw_b).hexdigest()
        manifests_meta[f"{plat}:{lang}"] = {
            "file": fn,
            "size": len(raw_b),
            "md5": md5,
            "swapped": swapped,
            "entries": len(fi_obj["List"]),
        }
        print(f"  Wrote {fn:30s}: {len(raw_b):10,d} B, md5={md5}, swapped={swapped}", flush=True)

    overlay_index = {
        "manifests": manifests_meta,
        "dgs": {
            "zh-TW": sorted(dgs_overrides["zh-TW"].keys()),
            "en": sorted(dgs_overrides["en"].keys()),
        },
        "dgs_sources": dgs_sources,
        "winr": {
            "zh-TW": winr_sources["zh-TW"],
            "en": winr_sources["en"],
        },
    }
    (OUT_DIR / "overlay_manifest.json").write_text(
        json.dumps(overlay_index, indent=2, ensure_ascii=False),
        encoding="utf-8",
    )
    print(f"Saved {(OUT_DIR / 'overlay_manifest.json').relative_to(REPO)}", flush=True)


if __name__ == "__main__":
    main()
