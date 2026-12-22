#!/usr/bin/env python3
"""Build Legend Clover X v6.0.0 dual-package Android APKs (standard & .offline)."""

import argparse
import gzip
import os
import re
import shutil
import subprocess
import sys
import zipfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
ARCHIVE = Path(os.environ.get("LEGECLO_ARCHIVE", "$LEGECLO_ARCHIVE_DIR"))
BASE_APK = ARCHIVE / "server_data" / "apks" / "jp_dmm_x_5.1.0.apk"


def _find_android_sdk() -> Path:
    for env_key in ("ANDROID_HOME", "ANDROID_SDK_ROOT"):
        v = os.environ.get(env_key)
        if v and Path(v).is_dir():
            return Path(v)
    for cand in sorted(Path("/mnt/c/Users").glob("*/AppData/Local/Android/Sdk")):
        if cand.is_dir():
            return cand
    return Path.home() / "Android" / "Sdk"


def _find_cache_tool(env_key: str, filename: str) -> Path:
    v = os.environ.get(env_key)
    if v:
        return Path(v)
    cache_root = Path.home() / ".cache"
    for cand in sorted(cache_root.glob(f"*/{filename}")):
        if cand.is_file():
            return cand
    return cache_root / "legeclo_tools" / filename


ANDROID_SDK = _find_android_sdk()
APKTOOL_JAR = _find_cache_tool("LEGECLO_APKTOOL_JAR", "apktool.jar")
KEYSTORE = _find_cache_tool("LEGECLO_KEYSTORE", "offline_release.jks")
_platforms = sorted((ANDROID_SDK / "platforms").glob("android-*"))
ANDROID_JAR = _platforms[-1] / "android.jar" if _platforms else ANDROID_SDK / "platforms" / "android-36" / "android.jar"
_bt_dirs = sorted((ANDROID_SDK / "build-tools").glob("*"))
BUILD_TOOLS = _bt_dirs[-1] if _bt_dirs else ANDROID_SDK / "build-tools" / "37.0.0"
D8_JAR = BUILD_TOOLS / "lib" / "d8.jar"
APKSIGNER_JAR = BUILD_TOOLS / "lib" / "apksigner.jar"
ZIPALIGN_EXE = BUILD_TOOLS / ("zipalign.exe" if (BUILD_TOOLS / "zipalign.exe").is_file() else "zipalign")

WORK_ROOT = Path("/tmp/legeclo_apk_build")
LINUX_GO = Path("$LEGECLO_TOOLS_ROOT/go/bin/go")
NDK_CLANG = Path("$LEGECLO_TOOLS_ROOT/ndk/android-ndk-r27c/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android29-clang")


def build_native_libs():
    """Compile unified Android ARM64 native libraries (libv6hook.so + liblegeclo_core.so), both 16KB aligned."""
    if not NDK_CLANG.is_file():
        raise FileNotFoundError(f"Android NDK clang not found: {NDK_CLANG}")

    # 1. libv6hook.so (android_hook/v6hook.c + hook_common/*.c)
    hook_so = REPO / "android_hook" / "libv6hook.so"
    run(
        [
            str(NDK_CLANG),
            "-shared", "-fPIC", "-O2",
            "-Wall", "-Wextra", "-Werror",
            "-Wl,-z,max-page-size=16384",
            "-o", str(hook_so),
            str(REPO / "android_hook" / "v6hook.c"),
            str(REPO / "hook_common" / "il2cpp_hooks.c"),
            str(REPO / "hook_common" / "ingame_ui.c"),
            "-llog", "-ldl", "-s",
        ],
        timeout=90,
    )
    print(f"[native] Built {hook_so} ({hook_so.stat().st_size:,} B)", flush=True)

    # 2. liblegeclo_core.so (unified Go core -> Android ARM64 c-shared, 16KB aligned)
    if not LINUX_GO.is_file():
        raise FileNotFoundError(f"Cached Linux Go toolchain not found: {LINUX_GO}")
    core_so = REPO / "android_hook" / "liblegeclo_core.so"
    env = os.environ.copy()
    env["CGO_ENABLED"] = "1"
    env["GOOS"] = "android"
    env["GOARCH"] = "arm64"
    env["CC"] = str(NDK_CLANG)
    print(f"+ {LINUX_GO} build -buildmode=c-shared -o {core_so} ./cmd/android_core", flush=True)
    res = subprocess.run(
        [
            str(LINUX_GO),
            "build",
            "-buildmode=c-shared",
            "-ldflags=-s -w -extldflags=-Wl,-z,max-page-size=16384",
            "-o", str(core_so),
            "./cmd/android_core",
        ],
        cwd=str(REPO),
        env=env,
        stdin=subprocess.DEVNULL,
        timeout=180,
    )
    if res.returncode != 0:
        raise RuntimeError(f"Go android_core build failed ({res.returncode})")
    hdr = core_so.with_suffix(".h")
    if hdr.exists():
        hdr.unlink()
    print(f"[native] Built {core_so} ({core_so.stat().st_size:,} B)", flush=True)


def run(cmd, cwd=None, timeout=180):
    safe = []
    redact_next = False
    for c in cmd:
        s = str(c)
        if redact_next:
            safe.append("***")
            redact_next = False
        elif s in ("--ks-pass", "--key-pass"):
            safe.append(s)
            redact_next = True
        elif s.startswith("pass:"):
            safe.append("pass:***")
        else:
            safe.append(s)
    print("+", " ".join(safe), flush=True)
    res = subprocess.run(
        [str(c) for c in cmd],
        cwd=str(cwd) if cwd else None,
        stdin=subprocess.DEVNULL,
        timeout=timeout,
    )
    if res.returncode != 0:
        raise RuntimeError(f"Command failed ({res.returncode}): {' '.join(safe)}")


def to_win_path(p: Path) -> str:
    s = str(p.resolve())
    if s.startswith("/mnt/") and len(s) > 6 and s[6] == "/":
        drive = s[5].upper()
        rest = s[7:].replace("/", "\\")
        return f"{drive}:\\{rest}"
    # Fallback via wslpath
    out = subprocess.check_output(["wslpath", "-w", s], stdin=subprocess.DEVNULL).decode().strip()
    return out


def compile_java_to_dex(out_dex: Path):
    javac_dir = WORK_ROOT / "javac_out"
    dex_dir = WORK_ROOT / "dex_out"
    shutil.rmtree(javac_dir, ignore_errors=True)
    shutil.rmtree(dex_dir, ignore_errors=True)
    javac_dir.mkdir(parents=True, exist_ok=True)
    dex_dir.mkdir(parents=True, exist_ok=True)

    java_files = sorted((REPO / "android_server" / "src" / "com" / "legeclo" / "offline").glob("*.java"))
    if not java_files:
        raise FileNotFoundError("No Java files found under android_server/src/com/legeclo/offline")

    run(
        [
            "javac",
            "-source", "11",
            "-target", "11",
            "-encoding", "UTF-8",
            "-cp", str(ANDROID_JAR),
            "-d", str(javac_dir),
            *[str(f) for f in java_files],
        ],
        timeout=60,
    )

    class_files = sorted(javac_dir.rglob("*.class"))
    run(
        [
            "java",
            "-cp", str(D8_JAR),
            "com.android.tools.r8.D8",
            "--min-api", "28",
            "--lib", str(ANDROID_JAR),
            "--output", str(dex_dir),
            *[str(c) for c in class_files],
        ],
        timeout=90,
    )
    produced = dex_dir / "classes.dex"
    if not produced.is_file():
        raise FileNotFoundError("d8 did not produce classes.dex")
    shutil.copy2(produced, out_dex)
    print(f"[dex] Built {out_dex} ({out_dex.stat().st_size:,} B)", flush=True)


def replace_smali_method(text: str, sig_prefix: str, new_body: str) -> str:
    pattern = re.compile(
        r"(\.method [^\n]*" + re.escape(sig_prefix) + r"[^\n]*\n)(.*?)(\n\.end method)",
        re.DOTALL,
    )
    m = pattern.search(text)
    if not m:
        raise RuntimeError(f"Smali method not found: {sig_prefix}")
    return text[: m.start()] + m.group(1) + new_body.strip("\n") + m.group(3) + text[m.end() :]


def patch_smali(base_dir: Path):
    # 1. UnityPlayerActivity.onCreate -> invoke OfflineBootstrap.onUnityActivityCreate(this) before UnityPlayer init
    #    UnityPlayerActivity.onResume -> invoke OfflineBootstrap.onUnityActivityResume(this) to keep :core BIND_IMPORTANT alive
    upa = base_dir / "smali_classes2" / "com" / "unity3d" / "player" / "UnityPlayerActivity.smali"
    s = upa.read_text(encoding="utf-8")
    hook_call = "    invoke-static {p0}, Lcom/legeclo/offline/OfflineBootstrap;->onUnityActivityCreate(Landroid/content/Context;)V\n\n"
    if "OfflineBootstrap;->onUnityActivityCreate" not in s:
        target = "    new-instance p1, Lcom/unity3d/player/UnityPlayer;"
        if target not in s:
            raise RuntimeError("UnityPlayer instantiation not found in UnityPlayerActivity.smali")
        s = s.replace(target, hook_call + target, 1)
    resume_hook = "    invoke-static {p0}, Lcom/legeclo/offline/OfflineBootstrap;->onUnityActivityResume(Landroid/content/Context;)V\n\n"
    if "OfflineBootstrap;->onUnityActivityResume" not in s:
        m_res = re.search(r"(\.method [^\n]* onResume\(\)V\n.*?invoke-super \{p0\}, Landroid/app/Activity;->onResume\(\)V\n)", s, re.DOTALL)
        if not m_res:
            raise RuntimeError("UnityPlayerActivity.onResume() super call not found in UnityPlayerActivity.smali")
        s = s[: m_res.end()] + "\n" + resume_hook + s[m_res.end() :]
    upa.write_text(s, encoding="utf-8")
    print("[smali] Patched UnityPlayerActivity.smali (onCreate + onResume)", flush=True)

    # 2. DmmGamesSdkBasement -> always initialized offline adult account, no outbound telemetry
    base_sdk = base_dir / "smali" / "com" / "dmm" / "games" / "android" / "sdk" / "basement" / "DmmGamesSdkBasement.smali"
    s = base_sdk.read_text(encoding="utf-8")
    s = replace_smali_method(s, "isInitialized()Z", "    .locals 1\n    const/4 v0, 0x1\n    return v0")
    s = replace_smali_method(s, "isAdult()Z", "    .locals 1\n    const/4 v0, 0x1\n    return v0")
    s = replace_smali_method(s, "getGamesId()Ljava/lang/String;", '    .locals 1\n    const-string v0, "100001"\n    return-object v0')
    s = replace_smali_method(s, "getOpenId()Ljava/lang/String;", '    .locals 1\n    const-string v0, "100001"\n    return-object v0')
    s = replace_smali_method(s, "getUniqueId()Ljava/lang/String;", '    .locals 1\n    const-string v0, "100001"\n    return-object v0')
    s = replace_smali_method(s, "getAccessToken()Ljava/lang/String;", '    .locals 1\n    const-string v0, "offline-access-token-v600"\n    return-object v0')
    s = replace_smali_method(s, "getSecureId()Ljava/lang/String;", '    .locals 1\n    const-string v0, "offline-secure-id-v600"\n    return-object v0')
    s = re.sub(
        r"    invoke-static/range \{[^\}]+\}, Lcom/dmm/games/log/usage/UsageLogSender;->sendInitLog\([^\n]+\n",
        "    nop\n",
        s,
    )
    base_sdk.write_text(s, encoding="utf-8")
    print("[smali] Patched DmmGamesSdkBasement.smali", flush=True)

    # 3. DmmGamesStoreSdkBridgeActivity.launchActivity -> short-circuit INIT straight to onActivityResult(-1)
    bridge_act = base_dir / "smali" / "com" / "dmm" / "games" / "android" / "bridge" / "sdk" / "store" / "DmmGamesStoreSdkBridgeActivity.smali"
    s = bridge_act.read_text(encoding="utf-8")
    old_block = """    iget p2, v0, Lcom/dmm/games/android/bridge/sdk/store/DmmGamesStoreSdkBridgeActivity$Kind;->requestCode:I

    invoke-virtual {p0, p1, p2}, Lcom/dmm/games/android/bridge/sdk/store/DmmGamesStoreSdkBridgeActivity;->startActivityForResult(Landroid/content/Intent;I)V"""
    new_block = """    iget p2, v0, Lcom/dmm/games/android/bridge/sdk/store/DmmGamesStoreSdkBridgeActivity$Kind;->requestCode:I

    const/4 v1, -0x1

    const/4 p1, 0x0

    invoke-virtual {p0, p2, v1, p1}, Lcom/dmm/games/android/bridge/sdk/store/DmmGamesStoreSdkBridgeActivity;->onActivityResult(IILandroid/content/Intent;)V"""
    if old_block not in s:
        raise RuntimeError("INIT startActivityForResult block not found in DmmGamesStoreSdkBridgeActivity.smali")
    s = s.replace(old_block, new_block, 1)
    bridge_act.write_text(s, encoding="utf-8")
    print("[smali] Patched DmmGamesStoreSdkBridgeActivity.smali", flush=True)


def inject_assets_and_libs(base_dir: Path):
    # Network security config -> permit localhost cleartext
    nsc = base_dir / "res" / "xml" / "network_security_config.xml"
    nsc.parent.mkdir(parents=True, exist_ok=True)
    nsc.write_text(
        '<?xml version="1.0" encoding="utf-8"?>\n'
        "<network-security-config>\n"
        '    <base-config cleartextTrafficPermitted="true" />\n'
        '    <domain-config cleartextTrafficPermitted="true">\n'
        '        <domain includeSubdomains="true">127.0.0.1</domain>\n'
        '        <domain includeSubdomains="true">localhost</domain>\n'
        '        <domain includeSubdomains="true">dmm.com</domain>\n'
        '        <domain includeSubdomains="true">dmm.co.jp</domain>\n'
        "    </domain-config>\n"
        "</network-security-config>\n",
        encoding="utf-8",
    )

    # Native libraries: libv6hook.so (IL2CPP hook) + liblegeclo_core.so (unified Go core)
    lib_dst = base_dir / "lib" / "arm64-v8a" / "libv6hook.so"
    shutil.copy2(REPO / "android_hook" / "libv6hook.so", lib_dst)
    core_dst = base_dir / "lib" / "arm64-v8a" / "liblegeclo_core.so"
    shutil.copy2(REPO / "android_hook" / "liblegeclo_core.so", core_dst)

    # Verbatim JP 5.1.0 data.unity3d (TW/EN cores mounted dynamically via libunity.so VFS hook)
    data_dst = base_dir / "assets" / "bin" / "Data" / "data.unity3d"
    shutil.copy2(REPO / "generated" / "core_lang" / "android" / "ja" / "data.unity3d", data_dst)

    # Master ZIPs + meta
    m_dst = base_dir / "assets" / "offline_master"
    m_dst.mkdir(parents=True, exist_ok=True)
    for fn in ("master_ja.zip", "master_zh_tw.zip", "master_en.zip", "master_meta.json"):
        shutil.copy2(REPO / "generated" / "master" / fn, m_dst / fn)

    # Seeds (compress large master_load_*.json with gzip to save ~45 MB in APK)
    s_dst = base_dir / "assets" / "offline_seed"
    s_dst.mkdir(parents=True, exist_ok=True)
    for fn in (
        "full_max_user_data.json",
        "fresh_start_user_data.json",
        "game_catalog.json",
        "era_catalog.json",
        "gacha_index.json",
        "announcements_ja.json",
        "announcements_zh_tw.json",
        "announcements_en.json",
    ):
        shutil.copy2(REPO / "generated" / "seed" / fn, s_dst / fn)

    for suffix in ("ja", "zh_tw", "en"):
        src_json = REPO / "generated" / "seed" / f"master_load_{suffix}.json"
        dst_gz = s_dst / f"master_load_{suffix}.json.gz"
        with open(src_json, "rb") as fin, gzip.open(dst_gz, "wb", compresslevel=6) as fout:
            shutil.copyfileobj(fin, fout)

    ratios_src = REPO / "generated" / "seed" / "gacha_ratios_bundle.json"
    if ratios_src.is_file():
        with open(ratios_src, "rb") as fin, gzip.open(s_dst / "gacha_ratios_bundle.json.gz", "wb", compresslevel=6) as fout:
            shutil.copyfileobj(fin, fout)

    # Official rescued trilingual misc static pages (jp_misc + el_tw_misc + el_en_misc, excluding large webfonts)
    for sub, src_dir in (
        ("jp_misc", REPO / "assets_rescued" / "jp_misc"),
        ("el_tw_misc", ARCHIVE / "server_data" / "misc_static" / "el_tw_misc"),
        ("el_en_misc", ARCHIVE / "server_data" / "misc_static" / "el_en_misc"),
    ):
        if not src_dir.is_dir():
            continue
        misc_dst = base_dir / "assets" / "offline_misc" / sub
        for fp in sorted(src_dir.rglob("*")):
            if not fp.is_file():
                continue
            rel = fp.relative_to(src_dir)
            if rel.as_posix().startswith("contents/fonts/"):
                continue
            dst_f = misc_dst / rel
            dst_f.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(fp, dst_f)

    # Official rescued JP in-game announcement HTMLs (30 KB total)
    jp_notif_dir = REPO / "assets_rescued" / "jp_notifications" / "notification.legend-clover.net"
    if jp_notif_dir.is_dir():
        notif_dst = base_dir / "assets" / "offline_notification" / "jp_notifications"
        for fp in sorted(jp_notif_dir.rglob("*")):
            if not fp.is_file():
                continue
            rel = fp.relative_to(jp_notif_dir.parent)
            dst_f = notif_dst / rel
            dst_f.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(fp, dst_f)

    # Asset union dgs manifests + lcpack_manifest
    u_dst = base_dir / "assets" / "offline_asset_union"
    u_dst.mkdir(parents=True, exist_ok=True)
    for fn in ("fileInfo_dgs_ja.json", "fileInfo_dgs_zh_tw.json", "fileInfo_dgs_en.json", "overlay_manifest.json"):
        shutil.copy2(REPO / "generated" / "asset_union" / fn, u_dst / fn)
    lc_man = REPO / "generated" / "asset_union" / "lcpack_manifest.json"
    if lc_man.is_file():
        shutil.copy2(lc_man, u_dst / "lcpack_manifest.json")

    # Console locales only (no runtime UI string-guessing dictionaries)
    l_dst = base_dir / "assets" / "offline_locales"
    for lang in ("ja", "zh-TW", "en", "zh-CN"):
        (l_dst / lang).mkdir(parents=True, exist_ok=True)
        shutil.copy2(REPO / "locales" / lang / "console.json", l_dst / lang / "console.json")

    # Update apktool.yml versionCode / versionName
    yml_path = base_dir / "apktool.yml"
    yml = yml_path.read_text(encoding="utf-8")
    yml = re.sub(r"versionCode:\s*\d+", "versionCode: 186000", yml)
    yml = re.sub(r"versionName:\s*[^\n]+", "versionName: 6.0.0", yml)
    yml_path.write_text(yml, encoding="utf-8")
    print("[assets] Injected libv6hook.so, patched data.unity3d, trilingual masters, seeds, locales", flush=True)


def patch_manifest(manifest_path: Path, pkg_name: str, app_label: str):
    xml = manifest_path.read_text(encoding="utf-8")
    # 1. Fix installLocation to internalOnly (prevents Android container errors) & add MANAGE_EXTERNAL_STORAGE
    xml = xml.replace('android:installLocation="preferExternal"', 'android:installLocation="internalOnly"')
    if "MANAGE_EXTERNAL_STORAGE" not in xml:
        xml = xml.replace(
            '<uses-permission android:name="android.permission.INTERNET"/>',
            '<uses-permission android:name="android.permission.INTERNET"/>\n    <uses-permission android:name="android.permission.MANAGE_EXTERNAL_STORAGE"/>',
            1,
        )

    # 2. Permit cleartext traffic + largeHeap (prevents ART OOM on full_max saves & large Unity assets)
    if "android:usesCleartextTraffic" not in xml:
        xml = xml.replace("<application ", '<application android:usesCleartextTraffic="true" ', 1)
    if "android:largeHeap" not in xml:
        xml = xml.replace("<application ", '<application android:largeHeap="true" ', 1)

    # 3. Move LAUNCHER filter to OfflineConsoleActivity; keep UnityPlayerActivity exported
    launcher_filter = (
        "            <intent-filter>\n"
        '                <category android:name="android.intent.category.LAUNCHER"/>\n'
        '                <category android:name="android.intent.category.LEANBACK_LAUNCHER"/>\n'
        '                <action android:name="android.intent.action.MAIN"/>\n'
        "            </intent-filter>"
    )
    if launcher_filter not in xml:
        raise RuntimeError("Expected LAUNCHER intent-filter not found in AndroidManifest.xml")

    console_activity = (
        f'        <activity android:exported="true" android:label="{app_label}" '
        'android:name="com.legeclo.offline.OfflineConsoleActivity" '
        'android:screenOrientation="portrait" '
        'android:theme="@android:style/Theme.Material.Light.NoActionBar">\n'
        "            <intent-filter>\n"
        '                <action android:name="android.intent.action.MAIN"/>\n'
        '                <category android:name="android.intent.category.LAUNCHER"/>\n'
        "            </intent-filter>\n"
        "        </activity>\n"
        '        <service android:exported="false" '
        'android:name="com.legeclo.offline.OfflineCoreService" '
        'android:process=":core"/>\n'
    )
    xml = xml.replace(launcher_filter, "", 1)
    xml = xml.replace("</application>", console_activity + "    </application>", 1)

    # 4. Rename package + all authorities/permissions for .offline coexist variant
    if pkg_name != "jp.co.dmm.dmmgames.legeclox":
        xml = xml.replace("jp.co.dmm.dmmgames.legeclox", pkg_name)
        xml = xml.replace('android:label="@string/app_name"', f'android:label="{app_label}"')

    manifest_path.write_text(xml, encoding="utf-8")
    print(f"[manifest] Configured package={pkg_name} label={app_label}", flush=True)


def build_variant(base_dir: Path, dex_path: Path, pkg_name: str, app_label: str, out_apk: Path, ks_pass: str):
    manifest_path = base_dir / "AndroidManifest.xml"
    orig_manifest = manifest_path.read_text(encoding="utf-8")
    try:
        patch_manifest(manifest_path, pkg_name, app_label)

        unsigned_apk = WORK_ROOT / f"{out_apk.stem}_unsigned.apk"
        aligned_apk = WORK_ROOT / f"{out_apk.stem}_aligned.apk"
        for f in (unsigned_apk, aligned_apk):
            if f.exists():
                f.unlink()

        run(["java", "-Xmx4g", "-jar", str(APKTOOL_JAR), "b", str(base_dir), "-o", str(unsigned_apk)], timeout=240)

        # Append classes3.dex into unsigned APK
        with zipfile.ZipFile(unsigned_apk, "a", compression=zipfile.ZIP_DEFLATED) as zf:
            if "classes3.dex" in zf.namelist():
                raise RuntimeError("Unexpected classes3.dex already exists in base APK")
            zf.write(dex_path, "classes3.dex")

        # zipalign with 16KB page alignment (-P 16) for modern Pixel / Android 15-17 devices
        # Copy to a Windows-accessible staging directory so zipalign.exe runs cleanly
        stage_dir = REPO / "out" / "_apk_stage"
        stage_dir.mkdir(parents=True, exist_ok=True)
        stage_in = stage_dir / f"{out_apk.stem}_in.apk"
        stage_al = stage_dir / f"{out_apk.stem}_al.apk"
        shutil.copy2(unsigned_apk, stage_in)

        run(
            [str(ZIPALIGN_EXE), "-f", "-P", "16", "4", to_win_path(stage_in), to_win_path(stage_al)],
            timeout=120,
        )

        out_apk.parent.mkdir(parents=True, exist_ok=True)
        run(
            [
                "java",
                "-jar", str(APKSIGNER_JAR),
                "sign",
                "--ks", str(KEYSTORE),
                "--ks-pass", f"pass:{ks_pass}",
                "--key-pass", f"pass:{ks_pass}",
                "--v1-signing-enabled", "true",
                "--v2-signing-enabled", "true",
                "--v3-signing-enabled", "true",
                "--out", str(out_apk),
                str(stage_al),
            ],
            timeout=120,
        )
        run(["java", "-jar", str(APKSIGNER_JAR), "verify", "--print-certs", str(out_apk)], timeout=60)
        shutil.rmtree(stage_dir, ignore_errors=True)
        print(f"[apk] Built & signed {out_apk} ({out_apk.stat().st_size:,} B)", flush=True)
    finally:
        manifest_path.write_text(orig_manifest, encoding="utf-8")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--keep-work", action="store_true")
    args = parser.parse_args()

    ks_pass = os.environ.get("LEGECLO_KS_PASS") or os.environ.get("LEGECLO_KEYSTORE_PASS")
    if not ks_pass:
        raise RuntimeError("Set LEGECLO_KS_PASS (or LEGECLO_KEYSTORE_PASS) environment variable for signing")

    shutil.rmtree(WORK_ROOT, ignore_errors=True)
    WORK_ROOT.mkdir(parents=True, exist_ok=True)

    build_native_libs()
    dex_path = WORK_ROOT / "classes3.dex"
    compile_java_to_dex(dex_path)

    base_dir = WORK_ROOT / "base"
    run(["java", "-Xmx4g", "-jar", str(APKTOOL_JAR), "d", "-f", "-o", str(base_dir), str(BASE_APK)], timeout=240)
    patch_smali(base_dir)
    inject_assets_and_libs(base_dir)

    out_dir = REPO / "out"
    build_variant(
        base_dir,
        dex_path,
        pkg_name="jp.co.dmm.dmmgames.legeclox",
        app_label="れじぇくろ！X",
        out_apk=out_dir / "legeclo-v6.0.0-arm64.apk",
        ks_pass=ks_pass,
    )
    build_variant(
        base_dir,
        dex_path,
        pkg_name="jp.co.dmm.dmmgames.legeclox.offline",
        app_label="れじぇくろ！X Offline",
        out_apk=out_dir / "legeclo-v6.0.0-offline-arm64.apk",
        ks_pass=ks_pass,
    )

    if not args.keep_work:
        shutil.rmtree(WORK_ROOT, ignore_errors=True)
    print("ALL DUAL-PACKAGE v6.0.0 APKs BUILT SUCCESSFULLY!", flush=True)


if __name__ == "__main__":
    main()
