#!/usr/bin/env python3
"""
Audit and synchronize trilingual localized overlays on Android devices (and verify Windows/lcpack parity)
against generated/asset_union/overlay_manifest.json and fileInfo_{dgs,winr}_{zh_tw,en}.json.

Resolves missing or size-mismatched files in:
  - /sdcard/Download/LegecloOffline/dgs/tw_overlay/  (zh-TW)
  - /sdcard/Download/LegecloOffline/dgs/en_overlay/  (en)
and writes /sdcard/Download/LegecloOffline/dgs/.invalidate_cache.txt so OfflineBootstrap
evicts any stale cached copies (e.g. JP fallback mo_main01_01..03.usm.bytes) from app storage.
"""

from __future__ import annotations

import argparse
import json
import os
import posixpath
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
_archive_env = os.environ.get("LEGECLO_ARCHIVE_DIR") or os.environ.get("LEGECLO_ARCHIVE") or ""
ARCHIVE = Path(_archive_env) if _archive_env else (REPO.parent / "archive")
AU_DIR = REPO / "generated" / "asset_union"
OVERLAY_MANIFEST = AU_DIR / "overlay_manifest.json"
LCPACK_MANIFEST = AU_DIR / "lcpack_manifest.json"
DGS_OV_ROOT = REPO / "generated" / "dgs_overlay"
WINR_OV_ROOT = REPO / "generated" / "winr_overlay"
TW_DGS_DATA = ARCHIVE / "android_tw_union" / "data"
EN_DGS_DATA = ARCHIVE / "android_en" / "data"
DEVICE_ROOT = "/sdcard/Download/LegecloOffline"


def to_win_path(p: Path) -> str:
    s = str(p.resolve())
    if os.name == "nt":
        return s
    if len(s) >= 7 and s.startswith("/mnt/") and s[6] == "/":
        drive = s[5].upper()
        rest = s[7:].replace("/", "\\")
        return f"{drive}:\\{rest}"
    return s


def adb_bin() -> str:
    return "adb" if os.name == "nt" else "adb.exe"


def run_adb(serial: str | None, args: list[str], timeout_s: int = 60) -> subprocess.CompletedProcess:
    cmd = [adb_bin()]
    if serial:
        cmd += ["-s", serial]
    cmd += args
    return subprocess.run(
        cmd,
        stdin=subprocess.DEVNULL,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout_s,
    )


def detect_serial(requested: str | None) -> str:
    if requested:
        return requested
    cp = run_adb(None, ["devices"], timeout_s=15)
    devs = []
    for ln in cp.stdout.splitlines()[1:]:
        parts = ln.strip().split()
        if len(parts) >= 2 and parts[1] == "device":
            devs.append(parts[0])
    if len(devs) == 1:
        return devs[0]
    if not devs:
        raise RuntimeError("No connected ADB device found.")
    raise RuntimeError(f"Multiple ADB devices found ({devs}); specify --serial.")


def load_fileinfo_sizes(path: Path) -> dict[str, int]:
    d = json.loads(path.read_text(encoding="utf-8"))
    lst = d.get("List") if isinstance(d, dict) else d
    out: dict[str, int] = {}
    for row in lst or []:
        name = row.get("Name") or row.get("Path") or ""
        if name:
            out[name] = int(row.get("Size", 0))
    return out


def scan_device_files(serial: str) -> dict[str, int]:
    """Return {relative_path_under_DEVICE_ROOT: byte_size} for all overlay trees on device."""
    shell_cmd = (
        f"cd {DEVICE_ROOT} && "
        "find common/scenario_zh_tw common/scenario_en dgs/tw_overlay dgs/en_overlay tw_overlay en_overlay "
        "-type f -exec stat -c '%s %n' {} + 2>/dev/null"
    )
    cp = run_adb(serial, ["shell", shell_cmd], timeout_s=90)
    if cp.returncode not in (0, 1):
        raise RuntimeError(f"Device scan failed (rc={cp.returncode}): {cp.stderr.strip()}")
    found: dict[str, int] = {}
    for ln in cp.stdout.splitlines():
        ln = ln.strip()
        if not ln:
            continue
        sp = ln.find(" ")
        if sp <= 0:
            continue
        try:
            sz = int(ln[:sp])
        except ValueError:
            continue
        rel = ln[sp + 1 :].lstrip("./")
        found[rel] = sz
    return found


def resolve_device_effective_size(device_files: dict[str, int], lang: str, rel: str) -> tuple[str | None, int | None]:
    """Match offline_core/assets.go lookup priority on Android."""
    sub = "en_overlay" if lang == "en" else "tw_overlay"
    scen_sub = "scenario_en" if lang == "en" else "scenario_zh_tw"
    cands = []
    if rel.startswith("adv/scenario/"):
        cands.append(f"common/{scen_sub}/{posixpath.basename(rel)}")
    cands.append(f"dgs/{sub}/{rel}")
    cands.append(f"{sub}/{rel}")
    for c in cands:
        if c in device_files:
            return c, device_files[c]
    return None, None


def resolve_local_source(lang: str, rel: str, source_tag: str) -> Path | None:
    sub = "en_overlay" if lang == "en" else "tw_overlay"
    if source_tag == "dgs_overlay":
        p = DGS_OV_ROOT / sub / rel
        if p.is_file():
            return p
    arc_primary = EN_DGS_DATA if lang == "en" else TW_DGS_DATA
    for cand in (
        DGS_OV_ROOT / sub / rel,
        arc_primary / rel,
        TW_DGS_DATA / rel,
    ):
        if cand.is_file():
            return cand
    return None


def verify_windows_and_lcpack(manifest: dict) -> int:
    """Verify Windows opening movies in generated/winr_overlay & lcpack_manifest.json."""
    winr_missing = 0
    for lang, sub, fi_name in (
        ("zh-TW", "tw_overlay", "fileInfo_winr_zh_tw.json"),
        ("en", "en_overlay", "fileInfo_winr_en.json"),
    ):
        fi_sz = load_fileinfo_sizes(AU_DIR / fi_name)
        entries = manifest.get("winr", {}).get(lang, {})
        for rel in (
            "adv/movie/mo_main01_01.usm.bytes",
            "adv/movie/mo_main01_02.usm.bytes",
            "adv/movie/mo_main01_03.usm.bytes",
            "battle/materials/guildquest/updatebestdamage_text.png",
        ):
            if rel in entries:
                p = WINR_OV_ROOT / sub / rel
                exp = fi_sz.get(rel, -1)
                if not p.is_file() or (exp > 0 and p.stat().st_size != exp):
                    print(f"  [WARN] Windows winr_overlay mismatch: {lang} {rel} (disk={p.stat().st_size if p.is_file() else -1}, exp={exp})")
                    winr_missing += 1
    if LCPACK_MANIFEST.is_file():
        lpm = json.loads(LCPACK_MANIFEST.read_text(encoding="utf-8"))
        packs = lpm.get("packs", [])
        tw_p = [p for p in packs if "tw" in p.get("id", "")]
        en_p = [p for p in packs if "en" in p.get("id", "")]
        print(f"[check] lcpack_manifest.json: total_packs={len(packs)}, tw_packs={len(tw_p)}, en_packs={len(en_p)}")
    print(f"[check] Windows key overlay mismatches={winr_missing}")
    return winr_missing


def main():
    ap = argparse.ArgumentParser(description="Audit and sync trilingual overlay assets to Android device")
    ap.add_argument("--serial", default=None, help="ADB device serial (auto-detected if single device)")
    ap.add_argument("--dry-run", action="store_true", help="Report missing/mismatched files without pushing")
    ap.add_argument("--check-windows", action="store_true", help="Also verify Windows winr_overlay & lcpack_manifest")
    args = ap.parse_args()

    if not OVERLAY_MANIFEST.is_file():
        print(f"ERROR: overlay manifest missing: {OVERLAY_MANIFEST}", file=sys.stderr)
        sys.exit(1)

    manifest = json.loads(OVERLAY_MANIFEST.read_text(encoding="utf-8"))
    if args.check_windows:
        verify_windows_and_lcpack(manifest)

    fi_dgs = {
        "zh-TW": load_fileinfo_sizes(AU_DIR / "fileInfo_dgs_zh_tw.json"),
        "en": load_fileinfo_sizes(AU_DIR / "fileInfo_dgs_en.json"),
    }

    serial = detect_serial(args.serial)
    print(f"[sync] Scanning Android device {serial} under {DEVICE_ROOT} ...")
    dev_files = scan_device_files(serial)
    print(f"[sync] Indexed {len(dev_files)} existing overlay files on device.")

    dgs_manifest = manifest.get("dgs", {})
    dgs_sources = manifest.get("dgs_sources", {})
    to_push: list[tuple[str, str, Path, str, str]] = []  # (lang, rel, local_src, dst_dev_path, reason)

    for lang in ("zh-TW", "en"):
        sub = "en_overlay" if lang == "en" else "tw_overlay"
        entries = dgs_manifest.get(lang, [])
        if isinstance(entries, dict):
            entries = list(entries.keys())
        srcs = dgs_sources.get(lang, {})
        fi_sz = fi_dgs[lang]
        missing_cnt = 0
        mismatch_cnt = 0
        for rel in sorted(entries):
            exp_sz = fi_sz.get(rel, 0)
            hit_path, hit_sz = resolve_device_effective_size(dev_files, lang, rel)
            if hit_path is None:
                reason = "missing"
                missing_cnt += 1
            elif exp_sz > 0 and hit_sz != exp_sz:
                reason = f"size_mismatch({hit_sz}!={exp_sz} at {hit_path})"
                mismatch_cnt += 1
            else:
                continue

            local_src = resolve_local_source(lang, rel, srcs.get(rel, ""))
            if local_src is None:
                print(f"  [ERROR] Local source not found for {lang} {rel}", file=sys.stderr)
                sys.exit(2)
            act_sz = local_src.stat().st_size
            if exp_sz > 0 and act_sz != exp_sz:
                print(f"  [ERROR] Local source size mismatch for {lang} {rel}: {act_sz} != {exp_sz}", file=sys.stderr)
                sys.exit(2)
            dst_dev = f"{DEVICE_ROOT}/dgs/{sub}/{rel}"
            to_push.append((lang, rel, local_src, dst_dev, reason))
        print(f"[sync] {lang:5s}: total={len(entries)}, missing={missing_cnt}, mismatch={mismatch_cnt}")

    if not to_push:
        print("[sync] Device is 100% up-to-date with overlay_manifest.json (0 missing, 0 mismatched).")
        return

    for lang, rel, local_src, dst_dev, reason in to_push:
        print(f"  -> [{lang}] {rel} ({reason}, {local_src.stat().st_size:,} B)")

    if args.dry_run:
        print(f"[sync] Dry-run complete: {len(to_push)} files would be pushed.")
        return

    # 1. Create all parent directories in one adb shell call
    dirs = sorted({posixpath.dirname(dst) for _, _, _, dst, _ in to_push})
    mkdir_cmd = "mkdir -p " + " ".join(f"'{d}'" for d in dirs)
    cp_mk = run_adb(serial, ["shell", mkdir_cmd], timeout_s=30)
    if cp_mk.returncode != 0:
        raise RuntimeError(f"mkdir failed: {cp_mk.stderr.strip()}")

    # 2. Push every missing/mismatched file
    pushed_rels: set[str] = set()
    for idx, (lang, rel, local_src, dst_dev, _reason) in enumerate(to_push, 1):
        cp = run_adb(serial, ["push", to_win_path(local_src), dst_dev], timeout_s=60)
        if cp.returncode != 0:
            raise RuntimeError(f"adb push failed for {rel}: {cp.stdout} {cp.stderr}")
        pushed_rels.add(rel)
        if idx % 10 == 0 or idx == len(to_push):
            print(f"[sync] Pushed {idx}/{len(to_push)} files...")

    # 3. Write invalidation list so OfflineBootstrap purges any stale cached Unity resource copy on next boot
    inv_lines = sorted(pushed_rels)
    with tempfile.NamedTemporaryFile(
        "w", encoding="utf-8", suffix=".txt", delete=False,
        dir="/mnt/c/Windows/Temp" if os.name != "nt" else None,
    ) as tf:
        tf.write("\n".join(inv_lines) + "\n")
        tmp_path = Path(tf.name)
    try:
        cp_inv = run_adb(serial, ["push", to_win_path(tmp_path), f"{DEVICE_ROOT}/dgs/.invalidate_cache.txt"], timeout_s=20)
        if cp_inv.returncode != 0:
            raise RuntimeError(f"Failed to push .invalidate_cache.txt: {cp_inv.stderr}")
    finally:
        try:
            tmp_path.unlink()
        except OSError:
            pass

    # 4. Re-verify device state
    dev_after = scan_device_files(serial)
    rem = 0
    for lang in ("zh-TW", "en"):
        entries = dgs_manifest.get(lang, [])
        if isinstance(entries, dict):
            entries = list(entries.keys())
        fi_sz = fi_dgs[lang]
        for rel in entries:
            exp_sz = fi_sz.get(rel, 0)
            hp, hs = resolve_device_effective_size(dev_after, lang, rel)
            if hp is None or (exp_sz > 0 and hs != exp_sz):
                rem += 1
                print(f"  [FAIL] Still missing/mismatched after push: {lang} {rel}", file=sys.stderr)
    if rem:
        sys.exit(3)
    print(f"[sync] VERIFIED: {len(to_push)} files synced; 0 missing / 0 mismatched across zh-TW & en!")


if __name__ == "__main__":
    main()
