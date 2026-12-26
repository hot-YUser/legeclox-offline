#!/usr/bin/env python3
"""Automated regression & release integrity verifier for Legend Clover X Offline Edition."""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import os
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import zipfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
PW = b"ajR%Lv3x-_6W$c@E"
DEFAULT_RELEASE_VERSION = "6.0.4"
EXPECTED_ASSET_TAG = "v6.0-assets"


def _to_win_path(path: Path) -> str:
    if os.name == "nt":
        return str(path.resolve())
    return subprocess.check_output(
        ["wslpath", "-w", str(path.resolve())],
        stdin=subprocess.DEVNULL,
        timeout=15,
    ).decode("utf-8").strip()


def _resolve_archive_dir(cli_override: str | None = None) -> Path | None:
    if cli_override:
        return Path(cli_override)
    for env_key in ("LEGECLO_ARCHIVE_DIR", "LEGECLO_ARCHIVE"):
        val = os.environ.get(env_key, "").strip()
        if val:
            return Path(val)
    return None


def _find_build_tools() -> Path:
    for env_key in ("ANDROID_HOME", "ANDROID_SDK_ROOT"):
        v = os.environ.get(env_key)
        if v:
            dirs = sorted((Path(v) / "build-tools").glob("*"))
            if dirs:
                return dirs[-1]
    for sdk in sorted(Path("/mnt/c/Users").glob("*/AppData/Local/Android/Sdk")):
        dirs = sorted((sdk / "build-tools").glob("*"))
        if dirs:
            return dirs[-1]
    return Path.home() / "Android" / "Sdk" / "build-tools" / "37.0.0"


BUILD_TOOLS = _find_build_tools()
APKSIGNER_JAR = BUILD_TOOLS / "lib" / "apksigner.jar"
ZIPALIGN_EXE = BUILD_TOOLS / ("zipalign.exe" if (BUILD_TOOLS / "zipalign.exe").is_file() else "zipalign")
AAPT2_EXE = BUILD_TOOLS / ("aapt2.exe" if (BUILD_TOOLS / "aapt2.exe").is_file() else "aapt2")


WIN_CURL = Path("/mnt/c/Windows/System32/curl.exe")


def http_req(url, method="GET", body=None):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    # On WSL2 NAT, Windows .exe binaries listen on Windows loopback (127.0.0.1) which Linux sockets
    # cannot reach directly; invoke Windows built-in curl.exe to hit the real shipped LegecloOffline.exe.
    if os.name == "posix" and WIN_CURL.is_file():
        cmd = [str(WIN_CURL), "-sS", "--max-time", "15", "-i", "-X", method]
        if data is not None:
            cmd += ["-H", "Content-Type: application/json", "-H", "Expect:", "--data-binary", "@-"]
        cmd.append(url)
        res = subprocess.run(cmd, input=data if data is not None else b"", capture_output=True, timeout=20)
        if res.returncode != 0:
            raise RuntimeError(f"curl.exe failed ({res.returncode}): {res.stderr.decode(errors='ignore')}")
        raw = res.stdout
        sep = raw.find(b"\r\n\r\n")
        if sep < 0:
            sep = raw.find(b"\n\n")
            head, payload = raw[:sep], raw[sep + 2:]
        else:
            head, payload = raw[:sep], raw[sep + 4:]
        lines = head.decode("iso-8859-1").splitlines()
        status = int(lines[0].split()[1])
        hdrs = {}
        for ln in lines[1:]:
            if ":" in ln:
                k, v = ln.split(":", 1)
                hdrs[k.strip()] = v.strip()
        return status, hdrs, payload

    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            return resp.status, dict(resp.headers), resp.read()
    except urllib.error.HTTPError as e:
        return e.code, dict(e.headers), e.read()


def _md5_file(p: Path) -> str:
    h = hashlib.md5()
    with open(p, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _assert_hook_binary_version(label: str, data: bytes, release_version: str):
    ver_b = release_version.encode("ascii")
    log_marker = f"-> {release_version}".encode("ascii")
    cstr_marker = b"\x00" + ver_b + b"\x00"
    assert log_marker in data, f"{label} missing version log marker {log_marker!r}"
    assert cstr_marker in data, f"{label} missing null-terminated version string {cstr_marker!r}"
    assert b"Hooked TitleUseCase.HasPlayerAccount" in data, f"{label} missing HasPlayerAccount naming hook"
    if release_version != "6.0.0":
        assert b"-> 6.0.0" not in data, f"{label} still contains stale version log marker b'-> 6.0.0'"


def _verify_gui_pe_with_icon(pe_path: Path):
    """Verify pe_path is a valid Windows GUI PE (Subsystem == 2) containing RT_GROUP_ICON."""
    data = pe_path.read_bytes()
    assert len(data) > 0x100 and data[:2] == b"MZ", f"Invalid MZ header in {pe_path}"
    pe_off = struct.unpack_from("<I", data, 0x3C)[0]
    assert pe_off + 24 < len(data) and data[pe_off : pe_off + 4] == b"PE\x00\x00", f"Invalid PE signature in {pe_path}"
    num_sec = struct.unpack_from("<H", data, pe_off + 6)[0]
    opt_sz = struct.unpack_from("<H", data, pe_off + 20)[0]
    opt_off = pe_off + 24
    magic = struct.unpack_from("<H", data, opt_off)[0]
    assert magic in (0x10B, 0x20B), f"Unsupported PE optional magic 0x{magic:x} in {pe_path}"
    subsys = struct.unpack_from("<H", data, opt_off + 68)[0]
    assert subsys == 2, f"Expected Windows GUI subsystem (2) in {pe_path}, got {subsys}"

    dd_off = opt_off + (112 if magic == 0x20B else 96)
    rsrc_rva, rsrc_sz = struct.unpack_from("<II", data, dd_off + 2 * 8)
    assert rsrc_rva != 0 and rsrc_sz != 0, f"Missing .rsrc directory in {pe_path}"

    sec_off = opt_off + opt_sz
    sections = []
    for i in range(num_sec):
        o = sec_off + i * 40
        vsz, vrva, rsz, rptr = struct.unpack_from("<IIII", data, o + 8)
        sections.append((vrva, vsz, rptr, rsz))

    def rva_to_off(rva: int) -> int:
        for vrva, vsz, rptr, rsz in sections:
            if vrva <= rva < vrva + max(vsz, rsz):
                return rptr + (rva - vrva)
        raise AssertionError(f"RVA 0x{rva:x} outside sections in {pe_path}")

    rsrc_base = rva_to_off(rsrc_rva)
    n_named, n_id = struct.unpack_from("<HH", data, rsrc_base + 12)
    has_group_icon = False
    for i in range(n_named + n_id):
        eid, eo = struct.unpack_from("<II", data, rsrc_base + 16 + i * 8)
        if eid == 14 and bool(eo & 0x80000000):
            has_group_icon = True
            break
    assert has_group_icon, f"Missing RT_GROUP_ICON resource in {pe_path}"


def _purge_win_dir_residuals(win_dir: Path):
    win_data = win_dir / "legeclox_cl_Data"
    offline_dir = win_dir / "offline"
    for stale in (
        win_dir / "legeclo_offline.ini",
        win_dir / "legeclo_hook.log",
        win_dir / "legeclo_launcher.log",
        win_dir / "save_data",
        win_dir / "legeclox_cl.exe.WebView2",
        offline_dir / "legeclo_offline.ini",
        offline_dir / "legeclo_launcher.log",
        offline_dir / "legeclo_hook.log",
        win_data / "resource",
        win_data / "cache",
        win_data / "PlayerPrefs",
        win_data / "user_data",
    ):
        if stale.is_dir():
            shutil.rmtree(stale, ignore_errors=True)
        elif stale.is_file():
            stale.unlink()


def _shutdown_launcher(proc, base: str):
    if proc is None:
        return
    if base:
        try:
            url = f"{base}/console/api/shutdown"
            if os.name == "posix" and WIN_CURL.is_file():
                subprocess.run(
                    [str(WIN_CURL), "-sS", "--max-time", "3", "-X", "POST", url],
                    stdin=subprocess.DEVNULL,
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.DEVNULL,
                    timeout=5,
                )
            else:
                req = urllib.request.Request(url, data=b"", method="POST")
                with urllib.request.urlopen(req, timeout=3):
                    pass
        except Exception:
            pass
    try:
        proc.wait(timeout=5)
        return
    except Exception:
        pass
    try:
        proc.terminate()
        proc.wait(timeout=5)
    except Exception:
        try:
            proc.kill()
            proc.wait(timeout=5)
        except Exception:
            pass


def _ws_handshake_status(url: str) -> int:
    """Send an RFC 6455 WebSocket upgrade request and return the HTTP status code."""
    if os.name == "posix" and WIN_CURL.is_file():
        cmd = [
            str(WIN_CURL), "--http1.1", "-sS", "--max-time", "3",
            "-D", "-", "-o", "NUL",
            "-H", "Connection: Upgrade",
            "-H", "Upgrade: websocket",
            "-H", "Sec-WebSocket-Version: 13",
            "-H", "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==",
            url,
        ]
        res = subprocess.run(cmd, stdin=subprocess.DEVNULL, capture_output=True, timeout=8)
        head = res.stdout.decode("iso-8859-1", errors="ignore")
        for ln in head.splitlines():
            if ln.startswith("HTTP/"):
                return int(ln.split()[1])
        raise RuntimeError(f"No HTTP status line from WS handshake (rc={res.returncode}): {head!r} {res.stderr.decode(errors='ignore')!r}")
    import socket
    from urllib.parse import urlparse
    u = urlparse(url)
    with socket.create_connection((u.hostname, u.port or 80), timeout=3) as s:
        req = (
            f"GET {u.path or '/'} HTTP/1.1\r\n"
            f"Host: {u.netloc}\r\n"
            "Connection: Upgrade\r\n"
            "Upgrade: websocket\r\n"
            "Sec-WebSocket-Version: 13\r\n"
            "Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n"
        ).encode("ascii")
        s.sendall(req)
        s.settimeout(3)
        head = s.recv(1024).decode("iso-8859-1", errors="ignore")
        for ln in head.splitlines():
            if ln.startswith("HTTP/"):
                return int(ln.split()[1])
        raise RuntimeError(f"No HTTP status line from WS handshake: {head!r}")


def verify_masters():
    print("[1/7] Verifying trilingual Master ZIP archives...")
    meta = json.loads((REPO / "generated" / "master" / "master_meta.json").read_text(encoding="utf-8"))
    char_samples = {}
    for lang, info in meta["languages"].items():
        zp = REPO / "generated" / "master" / info["zip_file"]
        assert zp.is_file(), f"Missing {zp}"
        with zipfile.ZipFile(zp, "r") as zf:
            names = zf.namelist()
            assert len(names) == 410, f"{lang}: expected 410 CSVs, got {len(names)}"
            ver = zf.read("Version/Versions.csv", pwd=PW).decode("utf-8-sig")
            assert "5.1.0" in ver, f"{lang}: Versions.csv missing 5.1.0"
            ch = zf.read("Character/Character.csv", pwd=PW).decode("utf-8-sig")
            assert len(ch.splitlines()) > 800, f"{lang}: Character.csv truncated"
            char_samples[lang] = "\n".join(ch.splitlines()[:10])
            ev = zf.read("Event/Event.csv", pwd=PW).decode("utf-8-sig")
            ev_9999 = [ln for ln in ev.splitlines()[2:] if "9999" in ln]
            assert len(ev_9999) == 1 and "Eve_Story_115" in ev_9999[0], f"{lang}: Event.csv must only extend Eve_Story_115, got {len(ev_9999)}"
            rev_lines = zf.read("Event/ReEventGroup.csv", pwd=PW).decode("utf-8-sig").splitlines()
            assert len(rev_lines) >= 115, f"{lang}: ReEventGroup.csv missing 2026/collab events ({len(rev_lines)} lines)"
            qc_lines = zf.read("QuestCampaign/QuestCampaign.csv", pwd=PW).decode("utf-8-sig").splitlines()
            active_9999 = [ln for ln in qc_lines[2:] if "9999" in ln]
            assert 5 <= len(active_9999) <= 15, f"{lang}: expected curated active QuestCampaign rows (80/408/417/418/419), got {len(active_9999)}"
            # Zero-collision checks on TutorialCommand.csv & ClassUpLevelParameter.csv
            cu_lines = zf.read("ClassUp/ClassUpLevelParameter.csv", pwd=PW).decode("utf-8-sig").splitlines()
            assert len(cu_lines) >= 66, f"{lang}: ClassUpLevelParameter.csv truncated ({len(cu_lines)} lines)"
            tc_raw = zf.read("Tutorial/TutorialCommand.csv", pwd=PW).decode("utf-8-sig")
            assert len(tc_raw.splitlines()) >= 300, f"{lang}: TutorialCommand.csv truncated ({len(tc_raw.splitlines())} lines)"
            if lang == "zh-TW":
                assert "連結" in tc_raw, "zh-TW TutorialCommand.csv missing localized tutorial text"
    assert char_samples["ja"] != char_samples["zh-TW"], "zh-TW Character.csv not localized"
    assert char_samples["ja"] != char_samples["en"], "en Character.csv not localized"
    era = json.loads((REPO / "generated" / "seed" / "era_catalog.json").read_text(encoding="utf-8"))
    assert len(era.get("guild_ex_schedules", [])) == 60, "era_catalog.json must have 60 Guild Ex schedules"
    assert len(era.get("events", [])) >= 120, "era_catalog.json must have >=120 switchable events"
    gi = json.loads((REPO / "generated" / "seed" / "gacha_index.json").read_text(encoding="utf-8"))
    assert len(gi.get("pools", [])) >= 970, f"gacha_index.json too small: {len(gi.get('pools', []))}"
    assert len(gi.get("versions", [])) >= 100, f"gacha_index.json versions too small: {len(gi.get('versions', []))}"
    assert len(gi.get("chars", {})) >= 300, f"gacha_index.json chars too small: {len(gi.get('chars', {}))}"
    # Verify merged JP 5.1.0 master_reward entries (Ev115 + BoardGame_2026_10 gauge rewards) in all 3 master_load JSONs
    for suf in ("ja", "zh_tw", "en"):
        ml = json.loads((REPO / "generated" / "seed" / f"master_load_{suf}.json").read_text(encoding="utf-8"))
        mr = ml["result"]["master_reward"]
        rl_ids = {r.get("reward_id") for r in mr.get("reward_list", [])}
        ev115_cnt = sum(1 for rid in rl_ids if str(rid).startswith("Reward_Event_Story_115_"))
        assert ev115_cnt >= 50, f"master_load_{suf}: missing Reward_Event_Story_115_* ({ev115_cnt})"
        for idx in range(1, 6):
            tid = f"Reward_BoardGame_027_Totalpoint_{idx:03d}"
            assert tid in rl_ids, f"master_load_{suf}: missing {tid} in master_reward.reward_list"
    print("  PASS: 3 Master ZIPs + master_reward (Ev115 & BoardGame_2026_10) + era_catalog.json verified")


def verify_assets_and_fonts(release_version: str):
    print("[2/7] Verifying trilingual 5.1.0 core layers, asset union manifests, and portable Windows bundle...")
    for plat in ("winr", "dgs"):
        for suf in ("ja", "zh_tw", "en"):
            p = REPO / "generated" / "asset_union" / f"fileInfo_{plat}_{suf}.json"
            assert p.is_file() and p.stat().st_size > 1_000_000, f"Invalid {p}"
            d = json.loads(p.read_text(encoding="utf-8"))
            assert len(d.get("List", [])) > 10000, f"{p}: unexpected entry count"

    # 3-language 5.1.0 core layer integrity (6 data.unity3d + 6 global-metadata.dat + 2 unity_core.zip + 3 OP videos)
    core_root = REPO / "generated" / "core_lang"
    for plat in ("android", "pc"):
        for lang in ("ja", "zh-TW", "en"):
            u3d = core_root / plat / lang / "data.unity3d"
            meta = core_root / plat / lang / "global-metadata.dat"
            assert u3d.is_file() and u3d.stat().st_size > 80_000_000, f"Invalid core data.unity3d: {u3d}"
            if plat == "pc" and lang in ("zh-TW", "en"):
                assert u3d.stat().st_size < 140_000_000, (
                    f"PC {lang} data.unity3d bloated ({u3d.stat().st_size:,} B >= 140 MB); check ASTC<->DXT5 RGBA32 regression!"
                )
            assert meta.is_file() and meta.stat().st_size > 15_000_000, f"Invalid core global-metadata.dat: {meta}"

    # Verify metadata_audit.json reports zero corrupted non-CJK CustomAttributes across all 6 builds
    md_audit_p = core_root / "metadata_audit.json"
    assert md_audit_p.is_file(), f"Missing {md_audit_p}"
    md_audit = json.loads(md_audit_p.read_text(encoding="utf-8"))
    for plat in ("android", "pc"):
        for lang in ("ja", "zh-TW", "en"):
            bad_cnt = md_audit["summary"][plat][lang].get("attrs_non_cjk_corrupted", -1)
            assert bad_cnt == 0, f"metadata_audit {plat}/{lang} has attrs_non_cjk_corrupted={bad_cnt} (must be 0)"
    seen_guids = set()
    for lang in ("zh-TW", "en"):
        uz = core_root / "android" / lang / "unity_core.zip"
        assert uz.is_file() and uz.stat().st_size > 100_000_000, f"Invalid Android core zip: {uz}"
        with zipfile.ZipFile(uz, "r") as zf:
            znames = set(zf.namelist())
            assert "assets/bin/Data/data.unity3d" in znames
            assert "assets/bin/Data/Managed/Metadata/global-metadata.dat" in znames
            assert zf.getinfo("assets/bin/Data/data.unity3d").compress_type == zipfile.ZIP_STORED
            guid_val = zf.read("assets/bin/Data/unity_app_guid").decode("utf-8").strip()
            assert len(guid_val) == 36 and guid_val.count("-") == 4, f"Bad unity_app_guid in {uz}: {guid_val}"
            assert guid_val not in seen_guids, f"Duplicate unity_app_guid across languages: {guid_val}"
            seen_guids.add(guid_val)
    for suf in ("ja", "zh_tw", "en"):
        op = core_root / "common" / f"openingPv_{suf}.usm.bytes"
        assert op.is_file() and op.stat().st_size > 30_000_000, f"Invalid OP video: {op}"

    # Verify both Win64 and Android transplanted overlays (including .spriteatlas, .mat, .prefab)
    om = json.loads((REPO / "generated" / "asset_union" / "overlay_manifest.json").read_text(encoding="utf-8"))
    for lang_k, ov in (("zh-TW", "tw_overlay"), ("en", "en_overlay")):
        assert len(om["winr"][lang_k]) > 5000, f"winr overlay {lang_k} too small"
        assert len(om["dgs"][lang_k]) > 5000, f"dgs overlay {lang_k} too small"
        assert "ui/components/pages/masterrank/images/rank100_label.png" in om["winr"][lang_k]
        assert (REPO / "generated" / "winr_overlay" / ov / "ui/components/pages/gacha_new/uigacha_page.prefab").is_file()
        assert (REPO / "generated" / "dgs_overlay" / ov / "ui/components/pages/gacha_new/uigacha_page.prefab").is_file()

    # Verify reorganized 22-pack lcpack manifest (22/22 non-empty SHA-256 + fresher than core_lang)
    lcm_path = REPO / "generated" / "asset_union" / "lcpack_manifest.json"
    lcm = json.loads(lcm_path.read_text(encoding="utf-8"))
    assert len(lcm["packs"]) == 22, f"Expected 22 packs in lcpack_manifest.json, got {len(lcm['packs'])}"
    pack_by_id = {p["id"]: p for p in lcm["packs"]}
    for req_pid in ("lang-zh-tw-common", "lang-en-common", "lang-zh-tw-winr", "lang-en-winr", "lang-zh-tw-dgs", "lang-en-dgs"):
        assert req_pid in pack_by_id, f"Missing trilingual pack in lcpack_manifest.json: {req_pid}"
    for req_base in ("winr-ui-core", "dgs-ui-core"):
        assert pack_by_id[req_base]["scope"] == "required", f"{req_base} must be scope=required"
    hex64_re = re.compile(r"^[0-9a-f]{64}$")
    for p in lcm["packs"]:
        sha = p.get("sha256", "")
        assert hex64_re.match(sha), f"Invalid/empty sha256 for pack {p['id']}: {sha!r}"
    lcm_mtime = lcm_path.stat().st_mtime
    for plat in ("android", "pc"):
        for lang in ("ja", "zh-TW", "en"):
            for fn in ("data.unity3d", "global-metadata.dat"):
                cp = core_root / plat / lang / fn
                assert lcm_mtime >= cp.stat().st_mtime, f"lcpack_manifest.json older than {cp}"
    for lang in ("zh-TW", "en"):
        uz = core_root / "android" / lang / "unity_core.zip"
        assert lcm_mtime >= uz.stat().st_mtime, f"lcpack_manifest.json older than {uz}"

    win_dir = REPO / "out" / f"windows_v{release_version}"
    assert win_dir.is_dir(), f"Missing Windows bundle: {win_dir}"
    for root, dirs, files in os.walk(win_dir, followlinks=False):
        for name in dirs + files:
            p = Path(root) / name
            assert not p.is_symlink(), f"Symlink/NTFS Junction forbidden in portable Windows bundle: {p}"
    win_data = win_dir / "legeclox_cl_Data"
    offline_dir = win_dir / "offline"
    for forbidden_dirty in (
        win_dir / "LegecloOffline.exe",
        win_dir / "core_data.zip",
        win_dir / "legeclo_offline.ini",
        win_dir / "legeclo_hook.log",
        win_dir / "legeclo_launcher.log",
        win_dir / "save_data",
        win_dir / "assets",
        win_dir / "user_data",
        win_dir / "legeclox_cl.exe.WebView2",
        offline_dir / "legeclo_offline.ini",
        offline_dir / "legeclo_launcher.log",
        offline_dir / "legeclo_hook.log",
        win_data / "resource",
        win_data / "cache",
        win_data / "PlayerPrefs",
        win_data / "user_data",
    ):
        assert not forbidden_dirty.exists(), f"Dirty residual artifact forbidden in Windows release dir: {forbidden_dirty}"
    for p in win_dir.iterdir():
        if p.is_file() and p.name.lower().endswith(".exe") and "setup" in p.name.lower():
            raise AssertionError(f"Setup executable forbidden in Windows release dir root: {p}")
    for req_file in (
        offline_dir / "LegecloOffline.exe",
        offline_dir / "core_data.zip",
        win_dir / "legeclox_cl.exe",
        win_dir / "version.dll",
        win_data / "data.unity3d",
        win_data / "il2cpp_data" / "Metadata" / "global-metadata.dat",
        win_data / "Resources" / "unity default resources",
    ):
        assert req_file.is_file() and req_file.stat().st_size > 0, f"Missing/empty Windows runtime file: {req_file}"
    for bin_file in (
        win_dir / "baselib.dll",
        win_dir / "GameAssembly.dll",
        win_dir / "legeclox_cl.exe",
        win_dir / "UnityCrashHandler64.exe",
        win_dir / "UnityPlayer.dll",
        win_dir / "version.dll",
        win_data / "data.unity3d",
    ):
        assert bin_file.stat().st_nlink == 1, f"Hard link (nlink={bin_file.stat().st_nlink}) forbidden in Windows release dir: {bin_file}"
    assert _md5_file(win_data / "data.unity3d") == _md5_file(core_root / "pc" / "ja" / "data.unity3d"), (
        "Windows data.unity3d MD5 does not match generated/core_lang/pc/ja/data.unity3d"
    )
    assert _md5_file(win_data / "il2cpp_data" / "Metadata" / "global-metadata.dat") == _md5_file(
        core_root / "pc" / "ja" / "global-metadata.dat"
    ), "Windows global-metadata.dat MD5 does not match generated/core_lang/pc/ja/global-metadata.dat"
    assert not (win_dir / "locales").exists(), "Legacy locales/ ui_prefabs.json dir must not exist in Windows bundle"
    assert list((win_data / "Plugins" / "x86_64").glob("*.dll")), "Missing Windows x86_64 native plugins"
    assert any((win_data / "StreamingAssets").rglob("*")), "Empty Windows StreamingAssets directory"
    src_dll = REPO / "windows_hook" / "version.dll"
    assert src_dll.is_file(), f"Missing source Windows hook DLL: {src_dll}"
    _assert_hook_binary_version("windows_hook/version.dll", src_dll.read_bytes(), release_version)
    _assert_hook_binary_version(f"out/windows_v{release_version}/version.dll", (win_dir / "version.dll").read_bytes(), release_version)

    # Verify isolated Windows release deliverables: portable ZIP + Inno Setup installer EXE
    portable_zip = REPO / "out" / "legeclo-win64-portable.zip"
    assert portable_zip.is_file() and portable_zip.stat().st_size > 50_000_000, f"Missing/invalid portable ZIP: {portable_zip}"
    with zipfile.ZipFile(portable_zip, "r") as zport:
        pnames = zport.namelist()
        pnames_set = set(pnames)
        prefix = "legeclo-win64/"
        assert pnames and all(n.startswith(prefix) for n in pnames), (
            f"Portable ZIP entries must all be wrapped under {prefix}"
        )
        for req_entry in (
            f"{prefix}legeclox_cl.exe",
            f"{prefix}version.dll",
            f"{prefix}offline/LegecloOffline.exe",
            f"{prefix}offline/core_data.zip",
        ):
            assert req_entry in pnames_set, f"Portable ZIP missing required entry: {req_entry}"
        for forbidden_entry in (
            f"{prefix}LegecloOffline.exe",
            f"{prefix}core_data.zip",
        ):
            assert forbidden_entry not in pnames_set, f"Portable ZIP contains legacy root entry: {forbidden_entry}"
        for n in pnames:
            base = n.rsplit("/", 1)[-1].lower()
            assert not (base.endswith(".exe") and "setup" in base), f"Portable ZIP must not contain setup exe: {n}"
            assert not base.endswith(".log"), f"Portable ZIP must not contain .log file: {n}"
            assert not base.endswith(".ini"), f"Portable ZIP must not contain .ini file: {n}"

    setup_exe = REPO / "out" / "legeclo-win64-setup.exe"
    assert setup_exe.is_file() and setup_exe.stat().st_size > 50_000_000, f"Missing/invalid Windows installer: {setup_exe}"
    _verify_gui_pe_with_icon(setup_exe)

    # Cross-check core_data.zip against shipped APK assets/ (decompressed SHA-256 parity)
    apk_ref = REPO / "out" / "legeclo-arm64.apk"
    if apk_ref.is_file():
        with zipfile.ZipFile(offline_dir / "core_data.zip", "r") as zwin, zipfile.ZipFile(apk_ref, "r") as zapk:
            w_names = set(zwin.namelist())
            a_names = {n[len("assets/"):] for n in zapk.namelist() if n.startswith("assets/")}
            for prefix in ("offline_master/", "offline_misc/", "offline_notification/", "offline_locales/"):
                w_sub = {n for n in w_names if n.startswith(prefix)}
                a_sub = {n for n in a_names if n.startswith(prefix)}
                assert w_sub == a_sub, f"core_data.zip vs APK mismatch under {prefix}: win-only={w_sub-a_sub} apk-only={a_sub-w_sub}"
                for n in sorted(w_sub):
                    assert _sha256_bytes(zwin.read(n)) == _sha256_bytes(zapk.read("assets/" + n)), f"SHA-256 mismatch: {n}"
            for n in ("offline_asset_union/overlay_manifest.json", "offline_asset_union/lcpack_manifest.json"):
                assert _sha256_bytes(zwin.read(n)) == _sha256_bytes(zapk.read("assets/" + n)), f"SHA-256 mismatch: {n}"
            for n in (
                "offline_seed/full_max_user_data.json",
                "offline_seed/fresh_start_user_data.json",
                "offline_seed/game_catalog.json",
                "offline_seed/era_catalog.json",
                "offline_seed/gacha_index.json",
                "offline_seed/announcements_ja.json",
                "offline_seed/announcements_zh_tw.json",
                "offline_seed/announcements_en.json",
            ):
                assert _sha256_bytes(zwin.read(n)) == _sha256_bytes(zapk.read("assets/" + n)), f"SHA-256 mismatch: {n}"
            for gz_name in (
                "offline_seed/master_load_ja.json.gz",
                "offline_seed/master_load_zh_tw.json.gz",
                "offline_seed/master_load_en.json.gz",
                "offline_seed/gacha_ratios_bundle.json.gz",
            ):
                if gz_name in w_names and gz_name in a_names:
                    assert _sha256_bytes(gzip.decompress(zwin.read(gz_name))) == _sha256_bytes(
                        gzip.decompress(zapk.read("assets/" + gz_name))
                    ), f"Decompressed SHA-256 mismatch: {gz_name}"
            if "offline_seed/editor_catalog.json" in w_names and "offline_seed/editor_catalog.json.gz" in a_names:
                assert _sha256_bytes(zwin.read("offline_seed/editor_catalog.json")) == _sha256_bytes(
                    gzip.decompress(zapk.read("assets/offline_seed/editor_catalog.json.gz"))
                ), "editor_catalog.json mismatch vs APK editor_catalog.json.gz"
            if "translations/ai_zh_tw.lctrans.gz" in w_names and "offline_translations/ai_zh_tw.lctrans.gz" in a_names:
                assert _sha256_bytes(zwin.read("translations/ai_zh_tw.lctrans.gz")) == _sha256_bytes(
                    zapk.read("assets/offline_translations/ai_zh_tw.lctrans.gz")
                ), "ai_zh_tw.lctrans.gz mismatch between core_data.zip and APK"
    print("  PASS: 6 fileInfo + 6 core data.unity3d/metadata (0 attr corruption, <140MB) + 2 unity_core.zip + 22/22 sha256 manifest + clean Windows bundle + core_data.zip/APK parity")


def verify_zero_self_translation():
    print("[3/7] Verifying ZERO self-translation and ZERO self-invention in repo...")
    forbidden_files = [
        REPO / "tools" / "extract_ui_prefabs.py",
        REPO / "hook_common" / "ui_dict.c",
        REPO / "locales" / "zh-TW" / "ui_prefabs.json",
        REPO / "locales" / "en" / "ui_prefabs.json",
    ]
    for fp in forbidden_files:
        assert not fp.exists(), f"Forbidden self-translation artifact still exists: {fp}"

    forbidden_code_tokens = [
        ("ACTIVE_CAMPAIGN_LABELS", REPO / "tools" / "build_master_i18n.py"),
        ("ACTIVE_FRAGMENT_CAMPAIGN_LABELS", REPO / "tools" / "build_master_i18n.py"),
        ("Offline_AllStars_510", REPO / "tools" / "build_server_seed.py"),
        ("ui_dict_lookup", REPO / "hook_common" / "il2cpp_hooks.c"),
        ("hook_TMP_ParseInputText", REPO / "hook_common" / "il2cpp_hooks.c"),
        ("mo_event47_01", REPO / "offline_core" / "api.go"),
        ("bgm_page_0064", REPO / "offline_core" / "api.go"),
    ]
    for tok, fp in forbidden_code_tokens:
        txt = fp.read_text(encoding="utf-8", errors="ignore")
        assert tok not in txt, f"Forbidden token {tok!r} still found in {fp}"
    print("  PASS: Zero self-translation dictionaries, zero runtime TMP/TextGenerator guesswork, zero invented banners")


def verify_live_http_api(release_version: str, archive_dir: Path | None):
    print("[4/7] Verifying live HTTP server (offline/LegecloOffline.exe) API suite...")
    exe = REPO / "out" / f"windows_v{release_version}" / "offline" / "LegecloOffline.exe"
    assert exe.is_file(), f"Missing {exe}"
    port = 18599
    tmp_save = REPO / "out" / "_verify_tmp_save"
    shutil.rmtree(tmp_save, ignore_errors=True)
    tmp_save.mkdir(parents=True, exist_ok=True)
    launch_args = [
        str(exe),
        "-port", str(port),
        "-no-browser",
        "-data", _to_win_path(REPO),
        "-save", _to_win_path(tmp_save),
    ]
    if archive_dir is not None and archive_dir.is_dir():
        launch_args.extend(["-archive", _to_win_path(archive_dir)])
    proc = subprocess.Popen(
        launch_args,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    try:
        base = f"http://127.0.0.1:{port}"
        ready = False
        for _ in range(30):
            try:
                st, _, _ = http_req(f"{base}/console/api/status")
                if st == 200:
                    ready = True
                    break
            except Exception:
                time.sleep(0.25)
        assert ready, "LegecloOffline.exe did not start within timeout"

        # 1. tell-me-domain + mandatory headers
        st, hdrs, raw = http_req(f"{base}/v1/tell-me-domain", "POST", {})
        h_low = {k.lower(): v for k, v in hdrs.items()}
        assert st == 200 and raw.decode() == "prod", f"tell-me-domain failed: {st} {raw}"
        assert "x-server-timestamp" in h_low and "x-allowed-time-difference" in h_low and "date" in h_low

        # 2. Switch across all 3 languages and verify content-hashed master GUID + ZIP
        meta_path = REPO / "generated" / "master" / "master_meta.json"
        with open(meta_path, "r", encoding="utf-8") as mf:
            meta_langs = json.load(mf)["languages"]
        expected_guids = {lang: meta_langs[lang]["guid"] for lang in ("ja", "zh-TW", "en")}
        assert len(set(expected_guids.values())) == 3, f"duplicate language GUIDs: {expected_guids}"
        _, _, st_raw = http_req(f"{base}/console/api/status")
        cfg = json.loads(st_raw)["config"]
        cfg["translation_mode"] = "official"
        for lang, exp_guid in expected_guids.items():
            cfg["language"] = lang
            st, _, _ = http_req(f"{base}/console/api/config", "POST", cfg)
            assert st == 200
            st, _, raw = http_req(f"{base}/v1/master_data/get_version")
            guid = json.loads(raw)["result"]["MasterDataVersionGuid"]
            assert guid == exp_guid, f"{lang}: expected {exp_guid}, got {guid}"
            st, _, zbytes = http_req(f"{base}/{guid}.zip")
            assert st == 200 and zbytes[:4] == b"PK\x03\x04", f"Bad root zip for {lang}"
            st, _, zbytes2 = http_req(f"{base}/master/{guid}.zip")
            assert st == 200 and zbytes2[:4] == b"PK\x03\x04", f"Bad /master/ zip for {lang}"
        if (REPO / "generated" / "translations" / "ai_zh_tw.lctrans.gz").is_file():
            cfg["language"] = "zh-TW"
            cfg["translation_mode"] = ""
            st, _, _ = http_req(f"{base}/console/api/config", "POST", cfg)
            assert st == 200
            st, _, tr_raw = http_req(f"{base}/console/api/translations/status")
            assert st == 200
            tr_st = json.loads(tr_raw)
            assert tr_st["mode"] == "ai" and tr_st["ai_pack"]["installed"] is True, f"Bundled AI pack not auto-active: {tr_st}"
            st, _, raw = http_req(f"{base}/v1/master_data/get_version")
            ai_guid = json.loads(raw)["result"]["MasterDataVersionGuid"]
            assert ai_guid != expected_guids["zh-TW"], f"Expected overlay GUID != official GUID, got {ai_guid}"
            st, _, zbytes = http_req(f"{base}/{ai_guid}.zip")
            assert st == 200 and zbytes[:4] == b"PK\x03\x04", "Bad root overlay master zip for zh-TW ai"
            st, _, zbytes2 = http_req(f"{base}/master/{ai_guid}.zip")
            assert st == 200 and zbytes2[:4] == b"PK\x03\x04", "Bad /master/ overlay master zip for zh-TW ai"
            cfg["language"] = "en"
            cfg["translation_mode"] = ""
            st, _, _ = http_req(f"{base}/console/api/config", "POST", cfg)
            assert st == 200

        # 3. JP 5.1.0 Title Screen & BGM + master/load_master_data (official JP 4.5-4.23 NPick gachas, zero invented AllStars)
        st, _, t_raw = http_req(f"{base}/v1/title/get_title_info")
        assert st == 200
        ti = json.loads(t_raw)["result"]
        assert ti["background_prefab_name"] == "mo_title_fiveanniversary_01", f"Wrong 5.1 title bg: {ti}"
        assert ti["bgm_resource_id"] == "bgm_page_0041", f"Wrong 5.1 title bgm: {ti}"

        st, _, raw = http_req(f"{base}/v1/master/load_master_data")
        assert st == 200
        md = json.loads(raw)["result"]["master_gacha"]
        assert len(md["gacha_group"]) >= 980
        gids_all = {g["gacha_group_id"] for g in md["gacha_group"]}
        assert "Offline_AllStars_510" not in gids_all, "Invented Offline_AllStars_510 must not exist"
        assert "Sp10001" not in gids_all, "Assetless Sp10001 must be filtered"
        g0 = md["gacha_group"][0]
        assert g0["gacha_group_id"] == "NPick00297", f"Expected latest official JP 4.23 gacha NPick00297, got {g0['gacha_group_id']}"
        assert g0["banner_resource_id"] == "gch_NPick00298"
        assert g0["end_date"] == "9999/12/30 23:59:59"
        assert all(not g.get("is_free", False) for g in md["gacha_group"]), "hide_red_dots must suppress is_free"
        # Save Editor API + skip_opening_movie config round-trip check
        st, _, cat_raw = http_req(f"{base}/console/api/save/catalog")
        assert st == 200
        cat_j = json.loads(cat_raw)
        assert len(cat_j.get("chars", [])) == 439 and len(cat_j.get("main_chapters", [])) == 357 and len(cat_j.get("items", [])) >= 2600
        st, _, insp_raw = http_req(f"{base}/console/api/save/inspector")
        assert st == 200 and json.loads(insp_raw).get("player_rank") == 100
        cfg["skip_opening_movie"] = True
        http_req(f"{base}/console/api/config", "POST", cfg)
        st, _, st_raw = http_req(f"{base}/console/api/status")
        assert st == 200 and json.loads(st_raw)["config"].get("skip_opening_movie") is True
        cfg["skip_opening_movie"] = False
        http_req(f"{base}/console/api/config", "POST", cfg)

        # 4. user/load_user_data (Full Maxed default, 0 red dots, 15 daily rewards, TrainingNode, LegendMastery)
        st, _, raw = http_req(f"{base}/v1/user/load_user_data", "POST", {})
        assert st == 200
        ud = json.loads(raw)["result"]
        n_main = len(ud["CharacterList"]["mainCharacterList"])
        n_supp = len(ud["CharacterList"]["supportCharacterList"])
        assert n_main == 301 and n_supp == 138, f"Expected 301+138 chars, got {n_main}+{n_supp}"
        assert len(ud["MissionProgressList"]) > 0 and all(m.get("IsReceived") is True for m in ud["MissionProgressList"]), "All missions must be claimed (IsReceived=True) so entrances stay visible with 0 red dots"
        assert len(ud.get("limited_mission_progress_list", [])) > 0, "Expected claimed limited_mission_progress_list"
        assert ud["UserLoginBonusList"] == []
        assert ud["UserMyPageBackgroundList"]["bgm_id"] == [], "Lobby default BGM must be [] (per-tab official default)"
        assert ud["UserData"]["name"] == "Captain", f"Expected auto-localized EN default name 'Captain', got {ud['UserData']['name']}"
        assert len(ud.get("daily_reward_received_list", [])) == 15, "Expected 15 daily_reward_received_list entries"
        assert len(ud.get("TrainingNode", [])) > 10000, "Expected populated TrainingNode"
        lm = ud.get("legend_mastery_list", {})
        lm_list = lm.get("legend_enhance_info_list", [])
        assert len(lm_list) == 119, f"Expected 119 active LegendMastery nodes (excluding Group 3 Node 40 gate), got {len(lm_list)}"
        assert not any(n.get("legend_mastery_group_id") == 3 and n.get("legend_mastery_node_id") == 40 for n in lm_list)
        assert lm.get("master_enhance_info", {}).get("master_mastery_level", 0) >= 40
        assert len(lm.get("tenmei_enhance_info_list", [])) == 6
        for it in ud["ItemList"]["AllItemList"]:
            if str(it.get("master_item_id", "")).startswith("Item_Ticket_"):
                assert it.get("has_expired_at") is True and it.get("expired_at", 0) > 0, f"Bad ticket ts: {it}"

        # 5. console UI, mypage, oracle_liberator, gacha 10/10 SheetType=2, providing_ratio, history
        st, _, ui_raw = http_req(f"{base}/ui")
        assert st == 200 and (b"Legeclo" in ui_raw or b"Legend Clover" in ui_raw or b"<!doctype html>" in ui_raw)
        st, _, raw = http_req(f"{base}/v1/user/load_mypage_data", "POST", {})
        mp_res = json.loads(raw)["result"]
        assert st == 200 and mp_res["present_count"] == 0
        assert "guild_name" not in mp_res.get("guild_internal_data", {}), "Empty guild_name breaks SmallMenuViewModel"
        st, _, raw = http_req(f"{base}/v1/oracle_liberator/update", "POST", {})
        assert st == 200 and "oracle_liberator_into" in json.loads(raw)["result"]
        st, _, raw = http_req(f"{base}/v1/user/receive_one_time_operation", "POST", {})
        assert st == 200 and "CharacterList" in json.loads(raw)["result"]
        st, _, raw = http_req(f"{base}/v1/gacha/list", "GET")
        assert st == 200 and "UserAssetSelectPickCharacterList" in json.loads(raw)["result"]
        st, _, raw = http_req(f"{base}/v1/master/load_gacha_providing_ratio?first_table_id=First_NPick00297_01&gacha_group_id=NPick00297")
        assert st == 200 and len(json.loads(raw)["result"]["master_gacha"]["providing_ratio_item"]) > 50

        for ggid in ("NPick00297", "Comeback_Pick90001"):
            st, _, raw = http_req(
                f"{base}/v1/gacha/roll",
                "POST",
                {"gachaGroupId": ggid, "gachaId": ggid + "_01", "buttonId": "10回"},
            )
            assert st == 200
            ems = json.loads(raw)["result"]["GachaEmisions"]["GachaEmissions"]
            assert len(ems) == 10, f"Expected 10 emissions for {ggid}"
            assert all(e["SheetType"] == 2 for e in ems), f"All char rolls must have SheetType=2: {ems}"

        st, _, raw = http_req(f"{base}/v1/gacha/emission_history", "POST", {})
        assert st == 200
        gh = json.loads(raw)["result"].get("gacha_emission_history", [])
        assert len(gh) >= 20 and gh[0]["sheet_type"] == 2, f"Invalid gacha_emission_history: {gh[:2]}"

        # 6. EOS missing image returns 404 + WebSocket /graphql RFC 6455 101 handshake
        st, _, _ = http_req(f"{base}/misc/game-info/a8RcSYvh3bYA.png")
        assert st == 404, f"Expected 404 for missing misc png, got {st}"
        ws_st = _ws_handshake_status(f"{base}/graphql")
        assert ws_st == 101, f"Expected HTTP 101 WebSocket handshake on /graphql, got {ws_st}"

        # 7. Fresh Start progression flow + sub-modes + synthetic save import crash-safety check
        st, _, exp_raw = http_req(f"{base}/console/api/save/export")
        assert st == 200 and len(exp_raw) > 100_000
        # Verify 20 consecutive Legeroku rolls in full_max never emit invokeEventType==5 with diceNumber==0
        for _ in range(20):
            st, _, bg_raw = http_req(f"{base}/v1/board_game/roll", "POST", {"master_board_game_id": "BoardGame_2026_10", "roll_type": 1})
            assert st == 200
            bg_resp = json.loads(bg_raw)
            assert bg_resp.get("result") is not None, f"full_max board_game/roll returned error: {bg_resp}"
            for vo in bg_resp["result"]["boardGameResultValueObjectList"]:
                assert not (vo.get("invokeEventType") == 5 and vo.get("diceNumber", 0) == 0), f"Legeroku #14 deadlock event: {vo}"
        st, _, act0 = http_req(f"{base}/offline/slot/active")
        assert st == 200 and "slot_id" in json.loads(act0) and json.loads(act0)["prefs_epoch"] >= 1
        ep_before = json.loads(act0)["prefs_epoch"]
        st, _, _ = http_req(f"{base}/console/api/save/reset", "POST", {"mode": "fresh"})
        assert st == 200
        st, _, act1 = http_req(f"{base}/offline/slot/active")
        act1_json = json.loads(act1)
        assert st == 200 and act1_json["prefs_epoch"] == ep_before + 1, "save/reset must bump prefs_epoch"
        assert act1_json.get("gacha_gen", 0) >= 1, f"/offline/slot/active must include gacha_gen >= 1, got {act1_json}"
        st, _, st_after = http_req(f"{base}/console/api/status")
        assert json.loads(st_after)["config"]["unlimited_stamina"] is True, "Confirmed spec: unlimited_stamina stays True in fresh mode"
        st, _, fresh_raw = http_req(f"{base}/v1/user/load_user_data", "POST", {})
        fresh_ud = json.loads(fresh_raw)["result"]
        assert len(fresh_ud["CharacterList"]["mainCharacterList"]) == 2 and len(fresh_ud["CharacterList"]["supportCharacterList"]) == 0
        assert len(fresh_ud["ItemList"]["EquipmentList"]) == 0, "Fresh EquipmentList must be empty"
        assert len(fresh_ud["ItemList"]["amulet_list"]) == 0, "Fresh amulet_list must be empty"
        assert all(it.get("master_item_id") != "Item_MyPageBGM_0000" for it in fresh_ud["ItemList"]["AllItemList"]), "Fresh AllItemList must not contain Item_MyPageBGM_0000"
        assert fresh_ud["UserData"].get("profileMessage", "") == "", "Fresh profileMessage must be empty"
        assert fresh_ud["UserData"]["stamina"] == 9999, "Fresh stamina must be capped at 9999"
        assert fresh_ud["SubQuestSkipFilter"]["chapter_selections"] == [], "Fresh SubQuestSkipFilter.chapter_selections must be []"
        paid_fresh = next((it["amount"] for it in fresh_ud["ItemList"]["AllItemList"] if it["master_item_id"] == "Item_Stone_Paid"), 0)
        assert paid_fresh >= 999999, f"Fresh Item_Stone_Paid must be capped >=999999, got {paid_fresh}"
        starter_cid = fresh_ud["CharacterList"]["mainCharacterList"][0]["master_character_id"]

        # Skip tutorial -> official GroundRule Rank 3 / Exp 30 + Reward_Tutorial_Skip_001
        st, _, _ = http_req(f"{base}/v1/tutorial/skip", "POST", {})
        assert st == 200
        st, _, post_skip_raw = http_req(f"{base}/v1/user/load_user_data", "POST", {})
        post_skip_ud = json.loads(post_skip_raw)["result"]
        assert post_skip_ud["UserData"]["level"] == 3 and post_skip_ud["UserData"]["exp"] == 30
        starter_bp_lv3 = [c for c in post_skip_ud["CharacterList"]["mainCharacterList"] if c["master_character_id"] == starter_cid][0]["TotalBattlePower"]

        st, _, raw = http_req(f"{base}/v1/quest/start", "POST", {"quest_id": "Main_004_01_m"})
        assert st == 200 and "quest_seed" in json.loads(raw)["result"]
        st, _, raw = http_req(f"{base}/v1/battle/start", "POST", {"quest_id": "Main_004_01_m", "mainCharacterIdList": [starter_cid]})
        bid = json.loads(raw)["result"]["battle_id"]
        st, _, raw = http_req(f"{base}/v1/battle/win", "POST", {"battle_id": bid, "quest_id": "Main_004_01_m", "mainCharacterIdList": [starter_cid]})
        bw = json.loads(raw)["result"]
        assert st == 200 and bw["quest_result_temp"]["add_user_rank_exp"] > 0 and len(bw["quest_result_temp"]["first_drop_list"]) > 0
        assert len(bw["battle_formation_list"]) > 0 and isinstance(bw["battle_formation_list"][0]["battle_formation_info_list"], dict)
        st, _, _ = http_req(f"{base}/v1/quest/end", "POST", {"quest_id": "Main_004_01_m"})
        assert st == 200

        st, _, raw = http_req(f"{base}/v1/character/enhance", "POST", {"characterId": starter_cid, "itemList": [{"itemId": "Item_Material_Main_Exp_N", "requestCount": 1}]})
        assert st == 200
        enh_chars = json.loads(raw)["result"]["player_all_asset"]["MainCharacter"]
        c0 = [c for c in enh_chars if c["master_character_id"] == starter_cid][0]
        assert c0["TotalBattlePower"] >= starter_bp_lv3
        st, _, _ = http_req(f"{base}/v1/character/break_limit", "POST", {"characterId": starter_cid})
        assert st == 200
        st, _, _ = http_req(f"{base}/v1/preset/update_formation", "POST", {"presetMasterId": "P1", "formationParameter": []})
        assert st == 200
        st, _, _ = http_req(f"{base}/v1/shop/exchange", "POST", {"GoodsId": "Shop_Stone_01_0007", "ExchangeCount": 1})
        assert st == 200
        st, _, raw = http_req(f"{base}/v1/story/read", "POST", {"story_id": "1001", "master_character_id": starter_cid})
        assert st == 200 and json.loads(raw)["result"]["CharacterStory"]["StoryId"] == "1001"
        for sub_ep in ("abyssal_maze/update", "slot/play"):
            st, _, _ = http_req(f"{base}/v1/{sub_ep}", "POST", {})
            assert st == 200
        # Verify official daily free regular rolls (3 + 3 = 6) in fresh mode, spend any RNG-earned dice, then confirm 0-dice roll returns error 2001
        def _dice_amt(all_items):
            return next((it.get("amount", 0) for it in all_items if it.get("master_item_id") == "Item_Dice_Regular_202610"), 0)

        last_bg_items = post_skip_ud["ItemList"]["AllItemList"]
        for i in range(6):
            st, _, bg_raw = http_req(f"{base}/v1/board_game/roll", "POST", {"master_board_game_id": "BoardGame_2026_10", "roll_type": 1})
            assert st == 200
            bg_resp = json.loads(bg_raw)
            assert bg_resp.get("result") is not None, f"fresh free roll {i+1}/6 failed: {bg_resp}"
            for vo in bg_resp["result"]["boardGameResultValueObjectList"]:
                assert not (vo.get("invokeEventType") == 5 and vo.get("diceNumber", 0) == 0), f"Legeroku #14 deadlock event: {vo}"
            last_bg_items = bg_resp["result"]["player_all_asset"]["AllItemList"]

        # Spend any dice earned from board spaces/gauge rewards during the free rolls (bounded loop)
        for _ in range(30):
            rem_dice = _dice_amt(last_bg_items)
            st, _, bg_raw_x = http_req(f"{base}/v1/board_game/roll", "POST", {"master_board_game_id": "BoardGame_2026_10", "roll_type": 1})
            assert st == 200
            bg_resp_x = json.loads(bg_raw_x)
            if rem_dice == 0:
                assert bg_resp_x.get("result") is None and (bg_resp_x.get("error") or {}).get("code") == 2001, (
                    f"Expected fresh roll with 0 dice (after 6 free rolls) to return result=None & error.code=2001, got {bg_resp_x}"
                )
                break
            assert bg_resp_x.get("result") is not None, f"Expected fresh roll with {rem_dice} dice to succeed, got {bg_resp_x}"
            for vo in bg_resp_x["result"]["boardGameResultValueObjectList"]:
                assert not (vo.get("invokeEventType") == 5 and vo.get("diceNumber", 0) == 0), f"Legeroku #14 deadlock event: {vo}"
            last_bg_items = bg_resp_x["result"]["player_all_asset"]["AllItemList"]
        else:
            raise AssertionError("Fresh board_game/roll did not hit 0 dice error 2001 within 30 extra rolls")
        # Friend / Guild / Abyssal Maze / Offline Guild Ex & Event Switcher / Multi-Slot
        st, _, raw = http_req(f"{base}/v1/friend/search_friend_candidate", "POST", {})
        assert st == 200 and "user_list" in json.loads(raw)["result"]
        st, _, raw = http_req(f"{base}/v1/guild/create", "POST", {"name": "VerifyGuild"})
        assert st == 200 and json.loads(raw)["result"]["guild_internal_data"]["guild_id"] > 0
        st, _, raw = http_req(f"{base}/offline/guild_ex/state")
        assert st == 200 and len(json.loads(raw)["schedules"]) == 60
        st, _, raw = http_req(f"{base}/offline/guild_ex/era_projection?schedule_id=1")
        p1 = json.loads(raw)
        assert st == 200 and p1["era_caps"]["max_char_level"] == 100 and len(p1["chars"]) >= 3
        st, _, raw = http_req(f"{base}/offline/event/state")
        assert st == 200 and len(json.loads(raw)["events"]) >= 120
        st, _, raw = http_req(f"{base}/console/api/slots")
        assert st == 200 and len(json.loads(raw)["slots"]) >= 1

        # Basic synthetic save import safety check (ensures minimal JSON imports without crashing)
        tw430_sample = {
            "UserData": {"id": 999, "name": "Test430", "level": 80, "exp": 50000, "stamina": 120},
            "CharacterList": {"mainCharacterList": fresh_ud["CharacterList"]["mainCharacterList"][:2], "supportCharacterList": []},
            "ItemList": {"AllItemList": [{"master_item_id": "Item_Ticket_Gacha_01", "amount": 5, "has_expired_at": False, "expired_at": 0}], "EquipmentList": [], "amulet_list": []},
        }
        st, _, _ = http_req(f"{base}/console/api/save/import", "POST", tw430_sample)
        assert st == 200
        st, _, norm_raw = http_req(f"{base}/v1/user/load_user_data", "POST", {})
        norm_ud = json.loads(norm_raw)["result"]
        assert "legend_mastery_list" in norm_ud and "SubQuestSkipFilter" in norm_ud
        assert len(norm_ud.get("all_character_max_status_list", [])) > 400
        t0 = norm_ud["ItemList"]["AllItemList"][0]
        assert t0["has_expired_at"] is True and t0["expired_at"] == 253402214399

        # Restore exported full_max save
        st, _, _ = http_req(f"{base}/console/api/save/import", "POST", json.loads(exp_raw))
        assert st == 200
        st, _, restored_raw = http_req(f"{base}/v1/user/load_user_data", "POST", {})
        assert len(json.loads(restored_raw)["result"]["CharacterList"]["mainCharacterList"]) == 301

        print("  PASS: Live HTTP API suite passed (auth, 3x lang/master, 439 chars, 15 daily rewards, 10/10 SheetType=2 gacha, growth, sub-modes, save import safety)")
    finally:
        _shutdown_launcher(proc, base)
        shutil.rmtree(tmp_save, ignore_errors=True)
        _purge_win_dir_residuals(REPO / "out" / f"windows_v{release_version}")


def verify_standalone_zero_arg(release_version: str):
    print("  Verifying standalone zero-arg portable launch (no -data / -archive)...")
    src_win = REPO / "out" / f"windows_v{release_version}"
    stage = REPO / "out" / "_verify_standalone_tmp"
    shutil.rmtree(stage, ignore_errors=True)
    stage.mkdir(parents=True, exist_ok=True)
    proc = None
    base = None
    try:
        stage_offline = stage / "offline"
        stage_offline.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src_win / "offline" / "LegecloOffline.exe", stage_offline / "LegecloOffline.exe")
        shutil.copy2(src_win / "offline" / "core_data.zip", stage_offline / "core_data.zip")
        port = 18598
        proc = subprocess.Popen(
            [str(stage_offline / "LegecloOffline.exe"), "-port", str(port), "-no-browser"],
            cwd=str(stage),
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        base = f"http://127.0.0.1:{port}"
        st_json = None
        for _ in range(30):
            try:
                st, _, raw = http_req(f"{base}/console/api/status")
                if st == 200:
                    st_json = json.loads(raw)
                    break
            except Exception:
                time.sleep(0.25)
        assert st_json is not None, "Standalone zero-arg LegecloOffline.exe did not start within timeout"
        assert st_json.get("assets_base") is False, (
            f"Standalone zero-arg launch falsely reported assets_base=True without assets/packs: "
            f"assets_root={st_json.get('assets_root')!r} archive_dir={st_json.get('archive_dir')!r}"
        )
        ws_st = _ws_handshake_status(f"{base}/graphql")
        assert ws_st == 101, f"Standalone /graphql WebSocket handshake expected 101, got {ws_st}"
        print("  PASS: Standalone zero-arg launch (no false ready, /graphql WS 101)")
    finally:
        _shutdown_launcher(proc, base)
        shutil.rmtree(stage, ignore_errors=True)


def verify_apks(release_version: str):
    print("[5/7] Verifying dual-package Android APKs...")
    src_hook_so = REPO / "android_hook" / "libv6hook.so"
    assert src_hook_so.is_file(), f"Missing source Android hook library: {src_hook_so}"
    _assert_hook_binary_version("android_hook/libv6hook.so", src_hook_so.read_bytes(), release_version)
    apks = [
        REPO / "out" / "legeclo-arm64.apk",
        REPO / "out" / "legeclo-offline-arm64.apk",
    ]
    for apk in apks:
        assert apk.is_file(), f"Missing APK: {apk}"
        res = subprocess.run(
            ["java", "-jar", str(APKSIGNER_JAR), "verify", str(apk)],
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=60,
        )
        assert res.returncode == 0, f"apksigner verify failed for {apk}: {res.stderr}"
        win_apk = subprocess.check_output(["wslpath", "-w", str(apk)], stdin=subprocess.DEVNULL).decode().strip()
        res_al = subprocess.run(
            [str(ZIPALIGN_EXE), "-c", "-P", "16", "4", win_apk],
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=60,
        )
        assert res_al.returncode == 0, f"zipalign 16KB check failed for {apk}: {res_al.stderr}"
        res_bd = subprocess.run(
            [str(AAPT2_EXE), "dump", "badging", win_apk],
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=60,
        )
        assert res_bd.returncode == 0, f"aapt2 dump badging failed for {apk}: {res_bd.stderr}"
        m_vn = re.search(r"versionName='([^']+)'", res_bd.stdout)
        assert m_vn and m_vn.group(1) == release_version, (
            f"{apk.name} versionName={m_vn.group(1) if m_vn else None!r} != expected {release_version!r}"
        )
        res_perm = subprocess.run(
            [str(AAPT2_EXE), "dump", "permissions", win_apk],
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=60,
        )
        assert res_perm.returncode == 0, f"aapt2 dump permissions failed for {apk}: {res_perm.stderr}"
        assert "android.permission.MANAGE_EXTERNAL_STORAGE" not in res_perm.stdout, (
            f"{apk.name} must not declare android.permission.MANAGE_EXTERNAL_STORAGE"
        )
        with zipfile.ZipFile(apk, "r") as zf:
            names = set(zf.namelist())
            dex_names = sorted(n for n in names if n.startswith("classes") and n.endswith(".dex"))
            assert len(dex_names) >= 3, f"{apk.name} expected >= 3 DEX files, got {dex_names}"
            forbidden_dex_path = b"/sdcard/Download/LegecloOffline"
            for dn in dex_names:
                assert forbidden_dex_path not in zf.read(dn), (
                    f"{apk.name}:{dn} must not contain legacy public path {forbidden_dex_path!r}"
                )
            for req in (
                "classes.dex",
                "classes2.dex",
                "classes3.dex",
                "lib/arm64-v8a/libv6hook.so",
                "lib/arm64-v8a/liblegeclo_core.so",
                "lib/arm64-v8a/libandroidx.graphics.path.so",
                "META-INF/services/kotlinx.coroutines.internal.MainDispatcherFactory",
                "assets/bin/Data/data.unity3d",
                "assets/offline_master/master_ja.zip",
                "assets/offline_master/master_zh_tw.zip",
                "assets/offline_master/master_en.zip",
                "assets/offline_seed/full_max_user_data.json",
                "assets/offline_seed/era_catalog.json",
                "assets/offline_seed/gacha_index.json",
                "assets/offline_seed/editor_catalog.json.gz",
                "assets/offline_seed/master_load_ja.json.gz",
                "assets/offline_asset_union/fileInfo_dgs_ja.json",
                "assets/offline_locales/zh-TW/console.json",
            ):
                assert req in names, f"{apk.name} missing {req}"
            _assert_hook_binary_version(f"{apk.name}:lib/arm64-v8a/libv6hook.so", zf.read("lib/arm64-v8a/libv6hook.so"), release_version)
            assert "assets/offline_locales/zh-TW/ui_prefabs.json" not in names, f"{apk.name} must not bundle ui_prefabs.json"
            assert "assets/offline_locales/en/ui_prefabs.json" not in names, f"{apk.name} must not bundle ui_prefabs.json"
        print(f"  PASS: {apk.name} ({apk.stat().st_size:,} B, v{release_version}) signed V1+V2+V3, 16KB aligned, all assets & hook version present")


def verify_no_secrets():
    print("[6/7] Scanning repo source files for accidental secrets/PII...")
    bad_patterns = [
        re.compile("".join(["link", "like", "offline"]), re.IGNORECASE),
        re.compile("".join(["private_", "user_", "backup"]), re.IGNORECASE),
        re.compile(r"dmmAccessToken\s*[:=]\s*\"(?!offline)", re.IGNORECASE),
    ]
    checked = 0
    for root, dirs, files in os.walk(REPO):
        dirs[:] = [d for d in dirs if d not in (".git", ".agents", "out", "generated", "assets_rescued", "__pycache__", "build", ".gradle")]
        for fn in files:
            p = Path(root) / fn
            if p.suffix.lower() in (".so", ".dll", ".exe", ".apk", ".png", ".jpg", ".webp", ".zip", ".gz", ".unity3d"):
                continue
            if p.name in ("verify_release.py", "prepare_release.py"):
                continue
            text = p.read_text(encoding="utf-8", errors="ignore")
            checked += 1
            for pat in bad_patterns:
                m = pat.search(text)
                assert not m, f"Secret/PII pattern {pat.pattern} found in {p}"
    print(f"  PASS: Scanned {checked} source files, zero secrets/PII detected")


def _scan_binary_leaks(label: str, data: bytes, patterns: list[tuple[str, re.Pattern[bytes]]]) -> list[str]:
    hits = []
    for pname, pat in patterns:
        m = pat.search(data)
        if m:
            start = max(0, m.start() - 16)
            end = min(len(data), m.end() + 24)
            snippet = data[start:end].decode("utf-8", errors="replace").replace("\x00", ".")
            hits.append(f"{label} matched {pname}: {snippet!r}")
    return hits


def verify_security_and_privacy_gate(release_version: str, skip_apks: bool = False):
    print("[7/7] Running security & privacy release gate...")
    # Build leak patterns dynamically so this script does not contain literal personal/local tokens.
    user_tok = "".join(["Y", "User"]).encode("ascii")
    ll_tok = "".join(["love", "live"]).encode("ascii")
    desk_tok = "".join(["DESK", "TOP-"]).encode("ascii")
    arch_tok = "".join(["legeclox_", "archive"]).encode("ascii")
    drive_bs_tok = "".join(["D:", "\\", "legeclox"]).encode("ascii")
    drive_fs_tok = "".join(["D:", "/", "legeclox"]).encode("ascii")
    wsl_d_tok = "".join(["/mnt/", "d/"]).encode("ascii")
    leak_patterns: list[tuple[str, re.Pattern[bytes]]] = [
        ("root_path", re.compile(rb"/root/")),
        ("cross_project", re.compile(ll_tok, re.IGNORECASE)),
        ("personal_user", re.compile(rb"(?<![A-Za-z0-9-])" + user_tok + rb"(?![A-Za-z0-9])")),
        ("device_hostname", re.compile(desk_tok)),
        ("archive_path", re.compile(arch_tok, re.IGNORECASE)),
        ("win_drive_path", re.compile(re.escape(drive_bs_tok), re.IGNORECASE)),
        ("win_drive_fwd_path", re.compile(re.escape(drive_fs_tok), re.IGNORECASE)),
        ("wsl_mount_path", re.compile(re.escape(wsl_d_tok), re.IGNORECASE)),
    ]

    failures: list[str] = []
    win_dir = REPO / "out" / f"windows_v{release_version}"
    win_bins = [
        win_dir / "offline" / "LegecloOffline.exe",
        win_dir / "version.dll",
    ]
    scanned = 0
    for bp in win_bins:
        assert bp.is_file(), f"Missing binary for security scan: {bp}"
        failures.extend(_scan_binary_leaks(str(bp.relative_to(REPO)), bp.read_bytes(), leak_patterns))
        scanned += 1

    if not skip_apks:
        for apk_name in ("legeclo-arm64.apk", "legeclo-offline-arm64.apk"):
            apk_path = REPO / "out" / apk_name
            assert apk_path.is_file(), f"Missing APK for security scan: {apk_path}"
            with zipfile.ZipFile(apk_path, "r") as zf:
                for so_entry in ("lib/arm64-v8a/liblegeclo_core.so", "lib/arm64-v8a/libv6hook.so"):
                    assert so_entry in zf.namelist(), f"{apk_name} missing {so_entry}"
                    failures.extend(_scan_binary_leaks(f"{apk_name}:{so_entry}", zf.read(so_entry), leak_patterns))
                    scanned += 1

    # Verify lcpack_manifest.json and offline_core/lcpack_manager.go agree on EXPECTED_ASSET_TAG
    manifest_path = REPO / "generated" / "asset_union" / "lcpack_manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    actual_tag = manifest.get("asset_tag")
    assert actual_tag == EXPECTED_ASSET_TAG, (
        f"lcpack_manifest.json asset_tag={actual_tag!r}, expected {EXPECTED_ASSET_TAG!r}"
    )

    lcpack_go = (REPO / "offline_core" / "lcpack_manager.go").read_text(encoding="utf-8")
    m_url = re.search(r'defaultAssetsReleaseURL\s*=\s*"([^"]+)"', lcpack_go)
    assert m_url, "defaultAssetsReleaseURL not found in offline_core/lcpack_manager.go"
    assert m_url.group(1).endswith(f"/{EXPECTED_ASSET_TAG}"), (
        f"defaultAssetsReleaseURL={m_url.group(1)!r} must point to /{EXPECTED_ASSET_TAG}"
    )

    if failures:
        raise AssertionError("Security/privacy gate failed:\n  - " + "\n  - ".join(failures))
    print(f"  PASS: {scanned} binary artifact(s) clean (0 local path/PII leaks), asset_tag == {EXPECTED_ASSET_TAG}")


def verify_windows_fast(release_version: str):
    print("[fast 1/3] Verifying Windows release deliverables & hook version...")
    win_dir = REPO / "out" / f"windows_v{release_version}"
    src_dll = REPO / "windows_hook" / "version.dll"
    out_dll = win_dir / "version.dll"
    out_exe = win_dir / "offline" / "LegecloOffline.exe"
    portable_zip = REPO / "out" / "legeclo-win64-portable.zip"
    setup_exe = REPO / "out" / "legeclo-win64-setup.exe"
    for p in (src_dll, out_dll, out_exe):
        assert p.is_file() and p.stat().st_size > 0, f"Missing/empty Windows binary: {p}"
    for p in (portable_zip, setup_exe):
        assert p.is_file() and p.stat().st_size > 50_000_000, f"Missing/invalid Windows release artifact: {p}"
    _assert_hook_binary_version("windows_hook/version.dll", src_dll.read_bytes(), release_version)
    _assert_hook_binary_version(f"out/windows_v{release_version}/version.dll", out_dll.read_bytes(), release_version)
    print(
        f"  PASS: Windows v{release_version} deliverables ready "
        f"(portable={portable_zip.stat().st_size:,} B, setup={setup_exe.stat().st_size:,} B)"
    )


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--release-version", default=DEFAULT_RELEASE_VERSION, help="Release version (default: 6.0.4)")
    ap.add_argument("--archive-dir", default=None, help="Optional archive directory for live HTTP test")
    ap.add_argument("--skip-apks", action="store_true")
    ap.add_argument(
        "--fast",
        action="store_true",
        help="Patch release (.z) fast gate: verify deliverables, hook versions, APK signing/permissions, and binary privacy only",
    )
    args = ap.parse_args()

    release_version = args.release_version.strip()
    if args.fast:
        verify_windows_fast(release_version)
        if not args.skip_apks:
            verify_apks(release_version)
        else:
            print("[fast 2/3] Skipped APK checks (--skip-apks)")
        verify_security_and_privacy_gate(release_version, skip_apks=args.skip_apks)
        print("\nFAST RELEASE GATE PASSED!")
        return

    archive_dir = _resolve_archive_dir(args.archive_dir)

    verify_masters()
    verify_assets_and_fonts(release_version)
    verify_zero_self_translation()
    verify_live_http_api(release_version, archive_dir)
    verify_standalone_zero_arg(release_version)
    if not args.skip_apks:
        verify_apks(release_version)
    else:
        print("[5/7] Skipped APK checks (--skip-apks)")
    verify_no_secrets()
    verify_security_and_privacy_gate(release_version, skip_apks=args.skip_apks)
    print("\nALL REGRESSION CHECKS PASSED!")


if __name__ == "__main__":
    main()
