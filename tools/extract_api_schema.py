#!/usr/bin/env python3
"""
Extract the complete catalog of all RemoteAPI endpoints from the PC JP 5.1.0
il2cppOutput + global-metadata.dat into a JSON catalog (default: out/api_catalog.json).

Each entry contains:
  - class_name
  - base_class (GameGetApi / GamePostApi / GameReceiveApi / GameUseStoneApi / GuildPostApi / GenericApi)
  - http_method (GET / POST)
  - api_paths (resolved string literals from get_ApiName / API_PATH)
  - source_file (.cs path)
  - request_fields (from RequestParameter / Parameter / TempParam structs if found nearby)
  - response_fields (from Response / TemporaryResponse / ApiResult structs if found nearby)
"""
import argparse
import glob
import hashlib
import json
import os
import re
import struct
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def _default_archive() -> Path:
    val = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
    return Path(val) if val else (REPO.parent / "archive")


def load_string_literals(meta_path: str):
    with open(meta_path, "rb") as f:
        meta = f.read()
    sl_off, sl_size, sld_off, sld_size = struct.unpack_from("<IIII", meta, 8)
    by_sha1 = {}
    for i in range(0, sl_size, 8):
        ln, di = struct.unpack_from("<II", meta, sl_off + i)
        s = meta[sld_off + di : sld_off + di + ln].decode("utf-8", errors="replace")
        by_sha1[hashlib.sha1(s.encode("utf-16le", errors="ignore")).hexdigest().upper()] = s
    return by_sha1


def main():
    archive = _default_archive()
    ap = argparse.ArgumentParser(description="Extract RemoteAPI endpoint catalog from il2cppOutput.")
    ap.add_argument(
        "--meta",
        default=str(archive / "pc_jp" / "legeclox_cl" / "legeclox_cl_Data" / "il2cpp_data" / "Metadata" / "global-metadata.dat"),
        help="Path to global-metadata.dat",
    )
    ap.add_argument(
        "--il2cpp",
        default=str(archive / "pc_jp" / "legeclox_cl" / "legeclox_cl_BackUpThisFolder_ButDontShipItWithYourGame" / "il2cppOutput"),
        help="Path to il2cppOutput directory",
    )
    ap.add_argument(
        "--out",
        default=str(REPO / "out" / "api_catalog.json"),
        help="Output JSON path (default: out/api_catalog.json)",
    )
    args = ap.parse_args()

    by_sha1 = load_string_literals(args.meta)
    pat_cls = re.compile(r"struct\s+([A-Za-z0-9_]+Api)_t[0-9A-F]{40}\s*:\s*public\s+([A-Za-z0-9_]+)_t[0-9A-F]{40}")
    pat_apiname = re.compile(
        r"IL2CPP_EXTERN_C IL2CPP_METHOD_ATTR String_t\*\s+([A-Za-z0-9_]+Api)_get_ApiName_m[0-9A-F]{40}\s*\([^{]+\{([^}]+(?:\{[^}]*\}[^}]*)*)\}",
        re.S,
    )
    pat_src = re.compile(r"Assets/Scripts/(Common/Network/RemoteAPI/[^:\n]+\.cs)")

    apis = {}
    for p in sorted(glob.glob(os.path.join(args.il2cpp, "Assembly-CSharp*.cpp"))):
        with open(p, "r", encoding="utf-8", errors="ignore") as f:
            t = f.read()
        for m in pat_cls.finditer(t):
            cls, base = m.group(1), m.group(2)
            ent = apis.setdefault(cls, {"class": cls, "base": base, "paths": [], "source": "", "cpp": os.path.basename(p)})
            if not ent["base"]:
                ent["base"] = base
        for m in pat_apiname.finditer(t):
            cls, body = m.group(1), m.group(2)
            lits = []
            for h in re.findall(r"_stringLiteral([0-9A-F]{40})", body):
                val = by_sha1.get(h, "")
                if val and val not in lits:
                    lits.append(val)
            ms = pat_src.search(body)
            ent = apis.setdefault(cls, {"class": cls, "base": "", "paths": [], "source": "", "cpp": os.path.basename(p)})
            for l in lits:
                if l not in ent["paths"]:
                    ent["paths"].append(l)
            if ms:
                ent["source"] = ms.group(1)

    # Infer HTTP method from base class
    get_bases = {"GameGetApi"}
    catalog = []
    for cls in sorted(apis):
        ent = apis[cls]
        if cls in ("GameApi", "GameGetApi", "GamePostApi", "GameReceiveApi", "GameUseStoneApi", "GenericApi", "GuildPostApi"):
            continue
        ent["method"] = "GET" if ent["base"] in get_bases else "POST"
        catalog.append(ent)

    out_path = Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    with open(out_path, "w", encoding="utf-8") as f:
        json.dump({"total": len(catalog), "apis": catalog}, f, indent=2, ensure_ascii=False)
    print(f"Extracted {len(catalog)} APIs to {out_path}")
    by_method = {"GET": 0, "POST": 0}
    no_path = []
    for a in catalog:
        by_method[a["method"]] += 1
        if not a["paths"]:
            no_path.append(a["class"])
    print(f"  GET={by_method['GET']}, POST={by_method['POST']}, no_ApiName={len(no_path)} {no_path[:15]}")


if __name__ == "__main__":
    main()
