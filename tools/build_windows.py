#!/usr/bin/env python3
"""Build portable, zero-junction Legend Clover X v6.0.0 Windows x64 bundle."""

import argparse
import gzip
import os
import shutil
import subprocess
import zipfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
ARCHIVE = Path(os.environ.get("LEGECLO_ARCHIVE", "$LEGECLO_ARCHIVE_DIR"))
PC_SRC = ARCHIVE / "pc_jp" / "legeclox_cl"
OUT_DIR = REPO / "out" / "windows_v6.0.0"
LINUX_GO = Path("$LEGECLO_TOOLS_ROOT/go/bin/go")


def run(cmd, cwd=None, env=None, timeout=180):
    print("+", " ".join(str(c) for c in cmd), flush=True)
    res = subprocess.run(
        [str(c) for c in cmd],
        cwd=str(cwd) if cwd else None,
        env=env,
        stdin=subprocess.DEVNULL,
        timeout=timeout,
    )
    if res.returncode != 0:
        raise RuntimeError(f"Command failed ({res.returncode}): {cmd}")


def build_version_dll():
    cmd = (
        r"set PATH=C:\msys64\ucrt64\bin;%PATH% && "
        r"cd /d $LEGECLO_OFFLINE_DIR && "
        r"gcc -shared -O2 -Wall -Wextra -Werror "
        r"-o windows_hook\version.dll "
        r"windows_hook\version.c hook_common\il2cpp_hooks.c hook_common\ingame_ui.c "
        r"windows_hook\version.def -lkernel32 -lshell32 -lws2_32 -s"
    )
    run(["cmd.exe", "/c", cmd], timeout=90)
    dll = REPO / "windows_hook" / "version.dll"
    assert dll.is_file() and dll.stat().st_size > 16_000, f"Invalid {dll}"
    print(f"[win] Built {dll} ({dll.stat().st_size:,} B)", flush=True)


def build_launcher_exe(out_exe: Path):
    out_exe.parent.mkdir(parents=True, exist_ok=True)
    env = os.environ.copy()
    env["CGO_ENABLED"] = "0"
    env["GOOS"] = "windows"
    env["GOARCH"] = "amd64"
    go_bin = str(LINUX_GO) if LINUX_GO.is_file() else "go.exe"
    run(
        [go_bin, "build", "-ldflags=-s -w", "-o", str(out_exe), "./cmd/win_launcher"],
        cwd=REPO,
        env=env,
        timeout=120,
    )
    assert out_exe.is_file() and out_exe.stat().st_size > 2_000_000, f"Invalid {out_exe}"
    print(f"[win] Built {out_exe} ({out_exe.stat().st_size:,} B)", flush=True)


def build_core_data_zip(out_zip: Path):
    """Pack portable core_data.zip (masters, gzipped seeds, winr fileInfo, lcpack_manifest, locales)."""
    out_zip.parent.mkdir(parents=True, exist_ok=True)
    tmp = out_zip.with_suffix(".zip.tmp")
    if tmp.exists():
        tmp.unlink()

    with zipfile.ZipFile(tmp, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
        # Master ZIPs (already compressed -> ZIP_STORED) + meta
        m_dir = REPO / "generated" / "master"
        for fn in ("master_ja.zip", "master_zh_tw.zip", "master_en.zip"):
            zf.write(m_dir / fn, f"offline_master/{fn}", compress_type=zipfile.ZIP_STORED)
        zf.write(m_dir / "master_meta.json", "offline_master/master_meta.json")

        # Seeds (store large master_load_*.json as .json.gz matching APK)
        s_dir = REPO / "generated" / "seed"
        for fn in (
            "full_max_user_data.json",
            "fresh_start_user_data.json",
            "game_catalog.json",
            "era_catalog.json",
            "gacha_index.json",
            "editor_catalog.json",
            "announcements_ja.json",
            "announcements_zh_tw.json",
            "announcements_en.json",
        ):
            zf.write(s_dir / fn, f"offline_seed/{fn}")
        for suf in ("ja", "zh_tw", "en"):
            raw = (s_dir / f"master_load_{suf}.json").read_bytes()
            gz = gzip.compress(raw, compresslevel=6)
            zf.writestr(
                zipfile.ZipInfo(f"offline_seed/master_load_{suf}.json.gz"),
                gz,
                compress_type=zipfile.ZIP_STORED,
            )
        ratios_p = s_dir / "gacha_ratios_bundle.json"
        if ratios_p.is_file():
            gz = gzip.compress(ratios_p.read_bytes(), compresslevel=6)
            zf.writestr(
                zipfile.ZipInfo("offline_seed/gacha_ratios_bundle.json.gz"),
                gz,
                compress_type=zipfile.ZIP_STORED,
            )

        # Official rescued trilingual misc static pages (jp_misc + el_tw_misc + el_en_misc, excluding large webfonts)
        misc_sources = [
            ("jp_misc", REPO / "assets_rescued" / "jp_misc"),
            ("el_tw_misc", ARCHIVE / "server_data" / "misc_static" / "el_tw_misc"),
            ("el_en_misc", ARCHIVE / "server_data" / "misc_static" / "el_en_misc"),
        ]
        for sub, src_dir in misc_sources:
            if not src_dir.is_dir():
                continue
            for fp in sorted(src_dir.rglob("*")):
                if not fp.is_file():
                    continue
                rel = fp.relative_to(src_dir).as_posix()
                if rel.startswith("contents/fonts/"):
                    continue  # Large webfonts live in common-core.lcpack
                zf.write(fp, f"offline_misc/{sub}/{rel}")

        # Official rescued JP in-game announcement HTMLs (30 KB total)
        jp_notif_dir = REPO / "assets_rescued" / "jp_notifications" / "notification.legend-clover.net"
        if jp_notif_dir.is_dir():
            for fp in sorted(jp_notif_dir.rglob("*")):
                if not fp.is_file():
                    continue
                rel = fp.relative_to(jp_notif_dir.parent).as_posix()
                zf.write(fp, f"offline_notification/jp_notifications/{rel}")

        # Asset union manifests + lcpack_manifest
        u_dir = REPO / "generated" / "asset_union"
        for fn in ("fileInfo_winr_ja.json", "fileInfo_winr_zh_tw.json", "fileInfo_winr_en.json", "overlay_manifest.json"):
            zf.write(u_dir / fn, f"offline_asset_union/{fn}")
        lc_man = u_dir / "lcpack_manifest.json"
        if lc_man.is_file():
            zf.write(lc_man, "offline_asset_union/lcpack_manifest.json")

        # Console locales only (no runtime UI string-guessing dictionaries)
        l_dir = REPO / "locales"
        for lang in ("ja", "zh-TW", "en", "zh-CN"):
            zf.write(l_dir / lang / "console.json", f"offline_locales/{lang}/console.json")

        # Optional bundled translation packs (already gzipped -> ZIP_STORED)
        tr_dir = REPO / "generated" / "translations"
        if tr_dir.is_dir():
            tr_files = sorted(p for p in tr_dir.glob("*.lctrans.gz") if p.is_file())
            for fp in tr_files:
                zf.write(fp, f"translations/{fp.name}", compress_type=zipfile.ZIP_STORED)
            if tr_files:
                print(f"[win] Bundled {len(tr_files)} translation pack(s) into core_data.zip/translations/", flush=True)

    tmp.replace(out_zip)
    print(f"[win] Packed {out_zip} ({out_zip.stat().st_size:,} B)", flush=True)


def sync_runtime_files(out_dir: Path):
    out_dir.mkdir(parents=True, exist_ok=True)
    # Top-level game binaries
    for fn in ("baselib.dll", "GameAssembly.dll", "legeclox_cl.exe", "UnityCrashHandler64.exe", "UnityPlayer.dll"):
        dst = out_dir / fn
        src = PC_SRC / fn
        if not dst.is_file() or dst.stat().st_size != src.stat().st_size:
            shutil.copy2(src, dst)

    # Freshly compiled version.dll
    shutil.copy2(REPO / "windows_hook" / "version.dll", out_dir / "version.dll")

    # Remove legacy locales/ runtime UI dict directory if present
    stale_locales = out_dir / "locales"
    if stale_locales.is_dir():
        shutil.rmtree(stale_locales, ignore_errors=True)

    # legeclox_cl_Data (strictly real files, zero junctions/symlinks, zero runtime cache)
    src_data = PC_SRC / "legeclox_cl_Data"
    dst_data = out_dir / "legeclox_cl_Data"
    dst_data.mkdir(parents=True, exist_ok=True)

    for fn in ("app.info", "boot.config", "RuntimeInitializeOnLoads.json", "ScriptingAssemblies.json"):
        shutil.copy2(src_data / fn, dst_data / fn)

    # Verbatim JP 5.1.0 data.unity3d (TW/EN cores switched via version.dll IAT VFS hook)
    jp_u3d = REPO / "generated" / "core_lang" / "pc" / "ja" / "data.unity3d"
    dst_u3d = dst_data / "data.unity3d"
    if not dst_u3d.is_file() or dst_u3d.stat().st_size != jp_u3d.stat().st_size:
        shutil.copy2(jp_u3d, dst_u3d)

    for sub in ("il2cpp_data", "Plugins", "Resources", "StreamingAssets"):
        dst_sub = dst_data / sub
        if dst_sub.is_symlink():
            dst_sub.unlink()
        if not dst_sub.is_dir():
            shutil.copytree(src_data / sub, dst_sub, symlinks=False)

    # Purge any leftover test caches or saves in staging output
    for stale in (
        dst_data / "cache",
        dst_data / "PlayerPrefs",
        dst_data / "user_data",
        out_dir / "save_data",
        out_dir / "legeclo_hook.log",
        out_dir / "legeclo_offline.ini",
    ):
        if stale.is_dir():
            shutil.rmtree(stale, ignore_errors=True)
        elif stale.is_file():
            stale.unlink()

    # Ensure zero symlinks / NTFS junctions anywhere
    for root, dirs, files in os.walk(out_dir, followlinks=False):
        for name in dirs + files:
            p = Path(root) / name
            if p.is_symlink():
                raise RuntimeError(f"Symlink/Junction detected in Windows bundle: {p}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--skip-dll", action="store_true")
    ap.add_argument("--out", default=str(OUT_DIR))
    args = ap.parse_args()

    out_dir = Path(args.out)
    if not args.skip_dll:
        build_version_dll()
    build_launcher_exe(out_dir / "LegecloOffline.exe")
    build_core_data_zip(out_dir / "core_data.zip")
    sync_runtime_files(out_dir)
    print(f"[win] Portable Windows x64 v6.0.0 bundle ready at {out_dir}", flush=True)


if __name__ == "__main__":
    main()
