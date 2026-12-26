#!/usr/bin/env python3
"""Build portable & Inno Setup installer Legend Clover X Windows x64 bundles."""

from __future__ import annotations

import argparse
import gzip
import hashlib
import os
import re
import shutil
import struct
import subprocess
import tempfile
import zipfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
DEFAULT_RELEASE_VERSION = "6.0.5"


def _resolve_archive_dir() -> Path | None:
    for env_key in ("LEGECLO_ARCHIVE_DIR", "LEGECLO_ARCHIVE"):
        val = os.environ.get(env_key, "").strip()
        if val:
            return Path(val)
    return None


def _require_archive_dir() -> Path:
    arch = _resolve_archive_dir()
    if arch is None:
        raise RuntimeError(
            "Archive directory not configured. Set LEGECLO_ARCHIVE_DIR to the local game archive root."
        )
    return arch


def _find_go_bin() -> str:
    env_go = os.environ.get("LEGECLO_GO_BIN", "").strip()
    if env_go:
        p = Path(env_go)
        if p.is_file():
            return str(p)
        raise FileNotFoundError(f"LEGECLO_GO_BIN does not exist: {env_go}")
    tools_root = os.environ.get("LEGECLO_TOOLS_ROOT", "").strip()
    if tools_root:
        for rel in ("go/bin/go", "go/bin/go.exe"):
            cand = Path(tools_root) / rel
            if cand.is_file():
                return str(cand)
    for name in ("go", "go.exe"):
        found = shutil.which(name)
        if found:
            return found
    raise FileNotFoundError("Go compiler not found. Install Go or set LEGECLO_GO_BIN / LEGECLO_TOOLS_ROOT.")


def _find_msys2_ucrt64_bin() -> str:
    env_bin = os.environ.get("LEGECLO_MSYS2_BIN", "").strip()
    if env_bin:
        if os.name == "posix" and env_bin.startswith("/"):
            return _to_win_path(Path(env_bin))
        return env_bin
    return r"C:\msys64\ucrt64\bin"


def _parse_pe_version(version: str) -> tuple[str, str]:
    m = re.fullmatch(r"(\d+)\.(\d+)\.(\d+)(?:\.(\d+))?", version.strip())
    if not m:
        raise ValueError(f"Invalid release version {version!r}; expected X.Y.Z or X.Y.Z.W")
    parts = [m.group(1), m.group(2), m.group(3), m.group(4) or "0"]
    return ",".join(parts), ".".join(parts)


ARCHIVE = _resolve_archive_dir()
PC_SRC = (ARCHIVE / "pc_jp" / "legeclox_cl") if ARCHIVE else None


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


def _run_win_cmd_script(lines: list[str], timeout: int = 90):
    """Run Windows batch lines via a temporary .cmd file to avoid WSL interop quote escaping."""
    if os.name == "nt":
        script_dir = Path(tempfile.gettempdir())
    else:
        # Place the script on a Windows-backed drive so cmd.exe never sees a UNC \\wsl.localhost path.
        script_dir = REPO / "out"
        script_dir.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(prefix=".win_cmd_", suffix=".cmd", dir=str(script_dir))
    tmp_cmd = Path(tmp_name)
    try:
        content = "@echo off\r\n" + "\r\n".join(lines) + "\r\nexit /b %ERRORLEVEL%\r\n"
        with os.fdopen(fd, "w", encoding="utf-8", newline="") as f:
            f.write(content)
        win_cmd = _to_win_path(tmp_cmd)
        run(["cmd.exe", "/c", win_cmd], timeout=timeout)
    finally:
        tmp_cmd.unlink(missing_ok=True)


def build_version_dll(release_version: str = DEFAULT_RELEASE_VERSION):
    _parse_pe_version(release_version)
    win_repo = _to_win_path(REPO)
    win_repo_fwd = win_repo.replace("\\", "/")
    posix_repo = str(REPO.resolve())
    msys_bin = _find_msys2_ucrt64_bin()
    prefix_flags = " ".join(
        [
            f'-ffile-prefix-map="{win_repo}=."',
            f'-fmacro-prefix-map="{win_repo}=."',
            f'-ffile-prefix-map="{win_repo_fwd}=."',
            f'-fmacro-prefix-map="{win_repo_fwd}=."',
            f'-ffile-prefix-map="{posix_repo}=."',
            f'-fmacro-prefix-map="{posix_repo}=."',
        ]
    )
    ver_macro = f'-DLEGECLO_APP_VERSION="\\"{release_version}\\""'
    gcc_line = (
        f"gcc -shared -O2 -Wall -Wextra -Werror {ver_macro} {prefix_flags} "
        r"-o windows_hook\version.dll "
        r"windows_hook\version.c hook_common\il2cpp_hooks.c hook_common\ingame_ui.c "
        r"windows_hook\version.def -lkernel32 -lshell32 -lws2_32 -s"
    )
    _run_win_cmd_script(
        [
            f'set "PATH={msys_bin};%PATH%"',
            f'cd /d "{win_repo}"',
            "if errorlevel 1 exit /b %ERRORLEVEL%",
            gcc_line,
        ],
        timeout=90,
    )
    dll = REPO / "windows_hook" / "version.dll"
    assert dll.is_file() and dll.stat().st_size > 16_000, f"Invalid {dll}"
    print(f"[win] Built {dll} ({dll.stat().st_size:,} B)", flush=True)


def _extract_group_icon_to_ico(pe_path: Path, out_ico: Path, group_id: int = 103) -> int:
    """Parse PE .rsrc directly and reconstruct a valid multi-size .ico from RT_GROUP_ICON."""
    data = pe_path.read_bytes()
    pe_off = struct.unpack_from("<I", data, 0x3C)[0]
    if data[pe_off : pe_off + 4] != b"PE\x00\x00":
        raise RuntimeError(f"Not a valid PE file: {pe_path}")
    num_sec = struct.unpack_from("<H", data, pe_off + 6)[0]
    opt_sz = struct.unpack_from("<H", data, pe_off + 20)[0]
    magic = struct.unpack_from("<H", data, pe_off + 24)[0]
    dd_off = pe_off + 24 + (112 if magic == 0x20B else 96)
    rsrc_rva, rsrc_sz = struct.unpack_from("<II", data, dd_off + 2 * 8)
    if rsrc_rva == 0 or rsrc_sz == 0:
        raise RuntimeError(f"PE has no .rsrc section: {pe_path}")

    sec_off = pe_off + 24 + opt_sz
    sections = []
    for i in range(num_sec):
        o = sec_off + i * 40
        vsz, vrva, rsz, rptr = struct.unpack_from("<IIII", data, o + 8)
        sections.append((vrva, vsz, rptr, rsz))

    def rva_to_off(rva: int) -> int:
        for vrva, vsz, rptr, rsz in sections:
            if vrva <= rva < vrva + max(vsz, rsz):
                return rptr + (rva - vrva)
        raise RuntimeError(f"RVA 0x{rva:x} outside sections in {pe_path}")

    rsrc_base = rva_to_off(rsrc_rva)

    def parse_dir(off: int):
        n_named, n_id = struct.unpack_from("<HH", data, off + 12)
        entries = []
        for i in range(n_named + n_id):
            eid, eo = struct.unpack_from("<II", data, off + 16 + i * 8)
            entries.append((eid, bool(eo & 0x80000000), eo & 0x7FFFFFFF))
        return entries

    resources = {}
    for tid, is_dir, toff in parse_dir(rsrc_base):
        if not is_dir:
            continue
        items = {}
        for nid, is_dir2, noff in parse_dir(rsrc_base + toff):
            if not is_dir2:
                continue
            for _, is_dir3, loff in parse_dir(rsrc_base + noff):
                if is_dir3:
                    continue
                drva, dsz = struct.unpack_from("<II", data, rsrc_base + loff)
                doff = rva_to_off(drva)
                items[nid] = data[doff : doff + dsz]
                break
        resources[tid] = items

    rt_icon = resources.get(3, {})
    rt_group = resources.get(14, {})
    if group_id not in rt_group:
        if not rt_group:
            raise RuntimeError(f"No RT_GROUP_ICON found in {pe_path}")
        group_id = sorted(rt_group.keys())[0]

    grp = rt_group[group_id]
    _, ico_type, count = struct.unpack_from("<HHH", grp, 0)
    if ico_type != 1 or count == 0:
        raise RuntimeError(f"Invalid RT_GROUP_ICON[{group_id}] in {pe_path}")

    entries = []
    payloads = []
    for i in range(count):
        w, h, cc, rsv, planes, bit_count, bytes_in_res, icon_id = struct.unpack_from(
            "<BBBBHHIH", grp, 6 + i * 14
        )
        raw = rt_icon.get(icon_id)
        if not raw:
            raise RuntimeError(f"Missing RT_ICON[{icon_id}] referenced by GROUP_ICON[{group_id}]")
        entries.append((w, h, cc, rsv, planes, bit_count, len(raw)))
        payloads.append(raw)

    data_offset = 6 + 16 * len(entries)
    out = bytearray(struct.pack("<HHH", 0, 1, len(entries)))
    for w, h, cc, rsv, planes, bit_count, sz in entries:
        out += struct.pack("<BBBBHHII", w, h, cc, rsv, planes, bit_count, sz, data_offset)
        data_offset += sz
    for raw in payloads:
        out += raw

    out_ico.parent.mkdir(parents=True, exist_ok=True)
    out_ico.write_bytes(bytes(out))
    return len(entries)


def extract_official_icon(out_dir: Path, out_ico: Path) -> Path:
    """Extract official multi-size .ico from legeclox_cl.exe."""
    candidates = [out_dir / "legeclox_cl.exe"]
    if PC_SRC is not None:
        candidates.insert(0, PC_SRC / "legeclox_cl.exe")
    icon_src = None
    for cand in candidates:
        if cand.is_file():
            icon_src = cand
            break
    if icon_src is None:
        raise RuntimeError(
            "Cannot find legeclox_cl.exe to extract official icon. Set LEGECLO_ARCHIVE_DIR or place it in --out."
        )
    cnt = _extract_group_icon_to_ico(icon_src, out_ico, group_id=103)
    print(f"[win] Extracted {cnt} icon image(s) from {icon_src} -> {out_ico} ({out_ico.stat().st_size:,} B)", flush=True)
    return out_ico


def build_launcher_syso(
    out_dir: Path,
    version: str = DEFAULT_RELEASE_VERSION,
    tmp_dir: Path | None = None,
    ico_path: Path | None = None,
) -> Path:
    """Extract official icon from legeclox_cl.exe and compile rsrc_windows_amd64.syso via windres."""
    pe_comma, pe_dotted = _parse_pe_version(version)
    owns_tmp = tmp_dir is None
    if tmp_dir is None:
        tmp_dir = REPO / "out" / ".win_rsrc_tmp"
        if tmp_dir.exists():
            shutil.rmtree(tmp_dir, ignore_errors=True)
    tmp_dir.mkdir(parents=True, exist_ok=True)

    syso_path = REPO / "cmd" / "win_launcher" / "rsrc_windows_amd64.syso"
    try:
        if ico_path is None:
            ico_path = tmp_dir / "legeclo.ico"
        if not ico_path.is_file():
            extract_official_icon(out_dir, ico_path)

        manifest_path = tmp_dir / "launcher.manifest"
        manifest_path.write_text(
            '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n'
            '<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">\n'
            f'  <assemblyIdentity version="{pe_dotted}" processorArchitecture="amd64" name="LegecloOffline" type="win32"/>\n'
            '  <description>Legend Clover X Offline</description>\n'
            '  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">\n'
            '    <security>\n'
            '      <requestedPrivileges>\n'
            '        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>\n'
            '      </requestedPrivileges>\n'
            '    </security>\n'
            '  </trustInfo>\n'
            '  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">\n'
            '    <application>\n'
            '      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>\n'
            '    </application>\n'
            '  </compatibility>\n'
            '  <application xmlns="urn:schemas-microsoft-com:asm.v3">\n'
            '    <windowsSettings>\n'
            '      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>\n'
            '      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>\n'
            '      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>\n'
            '    </windowsSettings>\n'
            '  </application>\n'
            '</assembly>\n',
            encoding="utf-8",
        )

        rc_path = tmp_dir / "launcher.rc"
        rc_path.write_text(
            '1 ICON "legeclo.ico"\n'
            '1 24 "launcher.manifest"\n'
            '1 VERSIONINFO\n'
            f'FILEVERSION {pe_comma}\n'
            f'PRODUCTVERSION {pe_comma}\n'
            'FILEOS 0x40004\n'
            'FILETYPE 0x1\n'
            'BEGIN\n'
            '  BLOCK "StringFileInfo"\n'
            '  BEGIN\n'
            '    BLOCK "040904B0"\n'
            '    BEGIN\n'
            '      VALUE "CompanyName", "LegecloOffline"\n'
            '      VALUE "FileDescription", "Legend Clover X Offline"\n'
            f'      VALUE "FileVersion", "{pe_dotted}"\n'
            '      VALUE "InternalName", "LegecloOffline"\n'
            '      VALUE "OriginalFilename", "LegecloOffline.exe"\n'
            '      VALUE "ProductName", "Legend Clover X Offline"\n'
            f'      VALUE "ProductVersion", "{pe_dotted}"\n'
            '    END\n'
            '  END\n'
            '  BLOCK "VarFileInfo"\n'
            '  BEGIN\n'
            '    VALUE "Translation", 0x0409, 1200\n'
            '  END\n'
            'END\n',
            encoding="utf-8",
        )

        win_repo = _to_win_path(REPO)
        win_tmp_dir = _to_win_path(tmp_dir)
        win_rc = _to_win_path(rc_path)
        win_syso = _to_win_path(syso_path)
        msys_bin = _find_msys2_ucrt64_bin()
        _run_win_cmd_script(
            [
                f'set "PATH={msys_bin};%PATH%"',
                f'cd /d "{win_repo}"',
                "if errorlevel 1 exit /b %ERRORLEVEL%",
                f'windres.exe -O coff -F pe-x86-64 -I "{win_tmp_dir}" -i "{win_rc}" -o "{win_syso}"',
            ],
            timeout=60,
        )
        assert syso_path.is_file() and syso_path.stat().st_size > 100_000, f"Invalid {syso_path}"
        print(f"[win] Compiled {syso_path} ({syso_path.stat().st_size:,} B)", flush=True)
        return syso_path
    finally:
        if owns_tmp:
            shutil.rmtree(tmp_dir, ignore_errors=True)


def build_launcher_exe(
    out_exe: Path,
    version: str = DEFAULT_RELEASE_VERSION,
    out_dir: Path | None = None,
    tmp_dir: Path | None = None,
    ico_path: Path | None = None,
):
    out_exe.parent.mkdir(parents=True, exist_ok=True)
    build_launcher_syso(out_dir or out_exe.parent, version=version, tmp_dir=tmp_dir, ico_path=ico_path)
    env = os.environ.copy()
    env["CGO_ENABLED"] = "0"
    env["GOOS"] = "windows"
    env["GOARCH"] = "amd64"
    go_bin = _find_go_bin()
    out_arg = _to_win_path(out_exe) if go_bin.lower().endswith(".exe") else str(out_exe)
    run(
        [go_bin, "build", "-trimpath", "-ldflags=-H=windowsgui -s -w", "-o", out_arg, "./cmd/win_launcher"],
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
            gz = gzip.compress(raw, compresslevel=6, mtime=0)
            zf.writestr(
                zipfile.ZipInfo(f"offline_seed/master_load_{suf}.json.gz"),
                gz,
                compress_type=zipfile.ZIP_STORED,
            )
        ratios_p = s_dir / "gacha_ratios_bundle.json"
        if ratios_p.is_file():
            gz = gzip.compress(ratios_p.read_bytes(), compresslevel=6, mtime=0)
            zf.writestr(
                zipfile.ZipInfo("offline_seed/gacha_ratios_bundle.json.gz"),
                gz,
                compress_type=zipfile.ZIP_STORED,
            )

        # Official rescued trilingual misc static pages (jp_misc + el_tw_misc + el_en_misc, excluding large webfonts)
        misc_sources = [
            ("jp_misc", REPO / "assets_rescued" / "jp_misc"),
        ]
        if ARCHIVE is not None:
            misc_sources.extend(
                [
                    ("el_tw_misc", ARCHIVE / "server_data" / "misc_static" / "el_tw_misc"),
                    ("el_en_misc", ARCHIVE / "server_data" / "misc_static" / "el_en_misc"),
                ]
            )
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


def _file_sha256(path: Path) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _safe_copy_file(src: Path, dst: Path):
    """Copy src -> dst without preserving hard links to the archive (avoids shared writable inodes)."""
    if dst.is_file():
        st = dst.stat()
        if st.st_nlink > 1:
            dst.unlink()
        elif st.st_size == src.stat().st_size and _file_sha256(dst) == _file_sha256(src):
            return
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(src, dst)


def _purge_stale_files(out_dir: Path):
    """Clean legacy root-level offline binaries, setups, logs, ini, and runtime caches."""
    dst_data = out_dir / "legeclox_cl_Data"
    offline_dir = out_dir / "offline"
    for stale in (
        dst_data / "cache",
        dst_data / "PlayerPrefs",
        dst_data / "user_data",
        dst_data / "resource",
        out_dir / "legeclox_cl.exe.WebView2",
        out_dir / "save_data",
        out_dir / "user_data",
        out_dir / "LegecloOffline.exe",
        out_dir / "core_data.zip",
        out_dir / "legeclo_hook.log",
        out_dir / "legeclo_launcher.log",
        out_dir / "legeclo_offline.ini",
        offline_dir / "legeclo_hook.log",
        offline_dir / "legeclo_launcher.log",
        offline_dir / "legeclo_offline.ini",
    ):
        if stale.is_dir():
            shutil.rmtree(stale, ignore_errors=True)
        elif stale.is_file():
            stale.unlink()

    # Remove any stray *setup*.exe or *.log files at root or offline/
    for scan_dir in (out_dir, offline_dir):
        if not scan_dir.is_dir():
            continue
        for p in list(scan_dir.iterdir()):
            if not p.is_file():
                continue
            low = p.name.lower()
            if (low.endswith(".exe") and "setup" in low) or low.endswith(".log"):
                p.unlink()


def sync_runtime_files(out_dir: Path):
    archive = _require_archive_dir()
    pc_src = archive / "pc_jp" / "legeclox_cl"
    out_dir.mkdir(parents=True, exist_ok=True)
    # Top-level game binaries (never hard-linked to archive)
    for fn in ("baselib.dll", "GameAssembly.dll", "legeclox_cl.exe", "UnityCrashHandler64.exe", "UnityPlayer.dll"):
        _safe_copy_file(pc_src / fn, out_dir / fn)

    # Freshly compiled version.dll
    _safe_copy_file(REPO / "windows_hook" / "version.dll", out_dir / "version.dll")

    # Remove legacy locales/ runtime UI dict directory if present
    stale_locales = out_dir / "locales"
    if stale_locales.is_dir():
        shutil.rmtree(stale_locales, ignore_errors=True)

    # legeclox_cl_Data (strictly real files, zero junctions/symlinks, zero runtime cache)
    src_data = pc_src / "legeclox_cl_Data"
    dst_data = out_dir / "legeclox_cl_Data"
    dst_data.mkdir(parents=True, exist_ok=True)

    for fn in ("app.info", "boot.config", "RuntimeInitializeOnLoads.json", "ScriptingAssemblies.json"):
        _safe_copy_file(src_data / fn, dst_data / fn)

    # Verbatim JP 5.1.0 data.unity3d (TW/EN cores switched via version.dll IAT VFS hook)
    jp_u3d = REPO / "generated" / "core_lang" / "pc" / "ja" / "data.unity3d"
    _safe_copy_file(jp_u3d, dst_data / "data.unity3d")

    for sub in ("il2cpp_data", "Plugins", "Resources", "StreamingAssets"):
        dst_sub = dst_data / sub
        if dst_sub.is_symlink():
            dst_sub.unlink()
        if not dst_sub.is_dir():
            shutil.copytree(src_data / sub, dst_sub, symlinks=False)

    _purge_stale_files(out_dir)

    # Ensure zero symlinks / NTFS junctions anywhere
    for root, dirs, files in os.walk(out_dir, followlinks=False):
        for name in dirs + files:
            p = Path(root) / name
            if p.is_symlink():
                raise RuntimeError(f"Symlink/Junction detected in Windows bundle: {p}")


def _to_win_path(path: Path) -> str:
    if os.name == "posix":
        return subprocess.check_output(
            ["wslpath", "-w", str(path.resolve())],
            stdin=subprocess.DEVNULL,
            timeout=15,
        ).decode("utf-8").strip()
    return str(path.resolve())


def _find_iscc() -> Path:
    """Locate Inno Setup 6 ISCC.exe on Windows host or via WSL interop."""
    for env_key in ("LEGECLO_ISCC_BIN", "INNO_ISCC"):
        env_iscc = os.environ.get(env_key, "").strip()
        if env_iscc:
            p = Path(env_iscc)
            if p.is_file():
                return p
            raise RuntimeError(f"{env_key} points to missing file: {env_iscc}")

    for cand_name in ("ISCC.exe", "iscc.exe"):
        found = shutil.which(cand_name)
        if found:
            return Path(found)

    candidates: list[Path] = []
    if os.name == "posix":
        try:
            res = subprocess.run(
                ["cmd.exe", "/c", "echo %LOCALAPPDATA%"],
                stdin=subprocess.DEVNULL,
                capture_output=True,
                text=True,
                timeout=15,
            )
            win_local = res.stdout.strip()
            if win_local and "%LOCALAPPDATA%" not in win_local:
                wsl_local = subprocess.check_output(
                    ["wslpath", "-u", win_local],
                    stdin=subprocess.DEVNULL,
                    timeout=15,
                ).decode("utf-8").strip()
                candidates.append(Path(wsl_local) / "Programs" / "Inno Setup 6" / "ISCC.exe")
        except Exception:
            pass
        candidates.extend(sorted(Path("/mnt/c/Users").glob("*/AppData/Local/Programs/Inno Setup 6/ISCC.exe")))
        candidates.append(Path("/mnt/c/Program Files (x86)/Inno Setup 6/ISCC.exe"))
        candidates.append(Path("/mnt/c/Program Files/Inno Setup 6/ISCC.exe"))
    else:
        local_app = os.environ.get("LOCALAPPDATA")
        if local_app:
            candidates.append(Path(local_app) / "Programs" / "Inno Setup 6" / "ISCC.exe")
        candidates.append(Path(r"C:\Program Files (x86)\Inno Setup 6\ISCC.exe"))
        candidates.append(Path(r"C:\Program Files\Inno Setup 6\ISCC.exe"))

    for cand in candidates:
        if cand.is_file():
            return cand

    raise RuntimeError(
        "Inno Setup 6 compiler (ISCC.exe) not found. Install Inno Setup 6 or set LEGECLO_ISCC_BIN."
    )


def build_portable_zip(out_dir: Path, out_zip: Path, top_folder: str) -> Path:
    """Pack deterministic, clean portable ZIP wrapped under a single top-level directory."""
    _purge_stale_files(out_dir)
    out_zip.parent.mkdir(parents=True, exist_ok=True)
    tmp_zip = out_zip.with_suffix(".zip.tmp")
    if tmp_zip.exists():
        tmp_zip.unlink()

    files_to_pack: list[tuple[Path, str]] = []
    for root, dirs, files in os.walk(out_dir, followlinks=False):
        dirs.sort()
        files.sort()
        root_p = Path(root)
        for fn in files:
            fp = root_p / fn
            if fp.is_symlink():
                raise RuntimeError(f"Symlink forbidden in portable ZIP: {fp}")
            rel = fp.relative_to(out_dir).as_posix()
            low_name = fn.lower()
            if (low_name.endswith(".exe") and "setup" in low_name) or low_name.endswith((".log", ".ini", ".tmp")):
                raise RuntimeError(f"Forbidden artifact found in portable staging dir: {rel}")
            if rel in ("LegecloOffline.exe", "core_data.zip"):
                raise RuntimeError(f"Legacy root-level offline file forbidden in portable staging dir: {rel}")
            files_to_pack.append((fp, f"{top_folder}/{rel}"))

    files_to_pack.sort(key=lambda item: item[1])

    try:
        with zipfile.ZipFile(tmp_zip, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
            for fp, arcname in files_to_pack:
                zf.write(fp, arcname, compress_type=zipfile.ZIP_DEFLATED)
        tmp_zip.replace(out_zip)
    finally:
        if tmp_zip.exists():
            tmp_zip.unlink()

    print(f"[win] Packed portable ZIP {out_zip} ({out_zip.stat().st_size:,} B, {len(files_to_pack)} files)", flush=True)
    return out_zip


def build_windows_installer(
    out_dir: Path,
    installer_out_dir: Path,
    ico_path: Path,
    version: str = DEFAULT_RELEASE_VERSION,
) -> Path:
    """Compile Inno Setup 6 Windows x64 installer (legeclo-win64-setup.exe)."""
    _purge_stale_files(out_dir)
    iscc = _find_iscc()
    iss_path = REPO / "tools" / "windows_installer.iss"
    if not iss_path.is_file():
        raise RuntimeError(f"Missing Inno Setup script: {iss_path}")
    if not ico_path.is_file():
        raise RuntimeError(f"Missing official icon file for installer: {ico_path}")

    installer_out_dir.mkdir(parents=True, exist_ok=True)
    base_name = "legeclo-win64-setup"
    setup_exe = installer_out_dir / f"{base_name}.exe"

    cmd = [
        str(iscc),
        f"/DAppVersion={version}",
        f"/DSourceDir={_to_win_path(out_dir)}",
        f"/DOutputDir={_to_win_path(installer_out_dir)}",
        f"/DOutputBaseName={base_name}",
        f"/DIconFile={_to_win_path(ico_path)}",
        _to_win_path(iss_path),
    ]
    run(cmd, timeout=300)
    assert setup_exe.is_file() and setup_exe.stat().st_size > 1_000_000, f"Invalid installer output: {setup_exe}"
    print(f"[win] Built Inno Setup installer {setup_exe} ({setup_exe.stat().st_size:,} B)", flush=True)
    return setup_exe


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--release-version", default=DEFAULT_RELEASE_VERSION, help="Release version (default: 6.0.5)")
    ap.add_argument("--skip-dll", action="store_true")
    ap.add_argument("--launcher-only", action="store_true")
    ap.add_argument("--skip-zip", action="store_true")
    ap.add_argument("--skip-installer", action="store_true")
    ap.add_argument("--out", default=None, help="Output directory (default: out/windows_v<release-version>)")
    args = ap.parse_args()

    release_version = args.release_version.strip()
    _parse_pe_version(release_version)
    out_dir = Path(args.out) if args.out else (REPO / "out" / f"windows_v{release_version}")
    offline_dir = out_dir / "offline"
    tmp_dir = REPO / "out" / ".win_rsrc_tmp"
    if tmp_dir.exists():
        shutil.rmtree(tmp_dir, ignore_errors=True)
    tmp_dir.mkdir(parents=True, exist_ok=True)

    try:
        ico_path = tmp_dir / "legeclo.ico"
        if args.launcher_only:
            build_launcher_exe(
                offline_dir / "LegecloOffline.exe",
                version=release_version,
                out_dir=out_dir,
                tmp_dir=tmp_dir,
                ico_path=ico_path,
            )
            legacy_root_exe = out_dir / "LegecloOffline.exe"
            if legacy_root_exe.is_file():
                legacy_root_exe.unlink()
            print(f"[win] Launcher ready at {offline_dir / 'LegecloOffline.exe'}", flush=True)
            return

        if not args.skip_dll:
            build_version_dll(release_version)

        extract_official_icon(out_dir, ico_path)
        build_launcher_exe(
            offline_dir / "LegecloOffline.exe",
            version=release_version,
            out_dir=out_dir,
            tmp_dir=tmp_dir,
            ico_path=ico_path,
        )
        build_core_data_zip(offline_dir / "core_data.zip")
        sync_runtime_files(out_dir)

        if not args.skip_zip:
            portable_zip = out_dir.parent / "legeclo-win64-portable.zip"
            build_portable_zip(out_dir, portable_zip, "legeclo-win64")
        else:
            print("[win] Skipped portable ZIP packaging (--skip-zip)", flush=True)

        if not args.skip_installer:
            build_windows_installer(out_dir, out_dir.parent, ico_path, version=release_version)
        else:
            print("[win] Skipped Inno Setup installer build (--skip-installer)", flush=True)

        print(f"[win] Windows x64 v{release_version} release artifacts ready under {out_dir.parent}", flush=True)
    finally:
        shutil.rmtree(tmp_dir, ignore_errors=True)


if __name__ == "__main__":
    main()
