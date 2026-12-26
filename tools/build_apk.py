#!/usr/bin/env python3
"""Build Legend Clover X dual-package Android APKs (standard & .offline)."""

from __future__ import annotations

import argparse
import gzip
import os
import re
import shutil
import struct
import subprocess
import tempfile
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

ET.register_namespace("android", "http://schemas.android.com/apk/res/android")

REPO = Path(__file__).resolve().parent.parent
DEFAULT_RELEASE_VERSION = "6.0.2"
DEFAULT_VERSION_CODE = 186002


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


ARCHIVE = _resolve_archive_dir()
BASE_APK = (ARCHIVE / "server_data" / "apks" / "jp_dmm_x_5.1.0.apk") if ARCHIVE else None
CONSOLE_DIR = REPO / "android_console"
CONSOLE_RELEASE_APK = CONSOLE_DIR / "app" / "build" / "outputs" / "apk" / "release" / "app-release-unsigned.apk"


def _find_android_sdk() -> Path:
    for env_key in ("ANDROID_HOME", "ANDROID_SDK_ROOT"):
        v = os.environ.get(env_key)
        if v and Path(v).is_dir():
            return Path(v)
    for cand in sorted(Path("/mnt/c/Users").glob("*/AppData/Local/Android/Sdk")):
        if cand.is_dir():
            return cand
    return Path.home() / "Android" / "Sdk"


def _find_cache_tool(env_keys: str | tuple[str, ...], filename: str) -> Path:
    if isinstance(env_keys, str):
        env_keys = (env_keys,)
    for env_key in env_keys:
        v = os.environ.get(env_key, "").strip()
        if v:
            return Path(v)
    tools_root = os.environ.get("LEGECLO_TOOLS_ROOT", "").strip()
    if tools_root:
        cand = Path(tools_root) / filename
        if cand.is_file():
            return cand
    cache_root = Path.home() / ".cache"
    for cand in sorted(cache_root.glob(f"*/{filename}")):
        if cand.is_file():
            return cand
    return cache_root / "legeclo_tools" / filename


def _find_go_bin() -> Path:
    env_go = os.environ.get("LEGECLO_GO_BIN", "").strip()
    if env_go:
        p = Path(env_go)
        if p.is_file():
            return p
        raise FileNotFoundError(f"LEGECLO_GO_BIN does not exist: {env_go}")
    tools_root = os.environ.get("LEGECLO_TOOLS_ROOT", "").strip()
    if tools_root:
        cand = Path(tools_root) / "go" / "bin" / "go"
        if cand.is_file():
            return cand
    found = shutil.which("go")
    if found:
        return Path(found)
    raise FileNotFoundError("Go compiler not found. Install Go or set LEGECLO_GO_BIN / LEGECLO_TOOLS_ROOT.")


def _find_ndk_clang() -> Path:
    clang_rel = Path("toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android29-clang")
    for env_key in ("LEGECLO_NDK_DIR", "ANDROID_NDK_HOME", "ANDROID_NDK_ROOT"):
        val = os.environ.get(env_key, "").strip()
        if val:
            cand = Path(val) / clang_rel
            if cand.is_file():
                return cand
    tools_root = os.environ.get("LEGECLO_TOOLS_ROOT", "").strip()
    if tools_root:
        for cand in sorted((Path(tools_root) / "ndk").glob(f"*/{clang_rel}")):
            if cand.is_file():
                return cand
    for cand in sorted((ANDROID_SDK / "ndk").glob(f"*/{clang_rel}")):
        if cand.is_file():
            return cand
    found = shutil.which("aarch64-linux-android29-clang")
    if found:
        return Path(found)
    raise FileNotFoundError(
        "Android NDK aarch64 clang not found. Set LEGECLO_NDK_DIR or LEGECLO_TOOLS_ROOT."
    )


def _resolve_keystore_pass() -> str:
    env_pass = os.environ.get("LEGECLO_KEYSTORE_PASS") or os.environ.get("LEGECLO_KS_PASS")
    if env_pass:
        return env_pass
    pass_file = os.environ.get("LEGECLO_KEYSTORE_PASS_FILE", "").strip()
    if pass_file:
        p = Path(pass_file)
        if not p.is_file():
            raise FileNotFoundError(f"LEGECLO_KEYSTORE_PASS_FILE does not exist: {pass_file}")
        val = p.read_text(encoding="utf-8").strip()
        if val:
            return val
    raise RuntimeError(
        "Set LEGECLO_KEYSTORE_PASS (or LEGECLO_KEYSTORE_PASS_FILE) environment variable for APK signing."
    )


def _find_win_gradle_bat() -> str:
    env_bat = os.environ.get("LEGECLO_GRADLE_BAT")
    if env_bat:
        return env_bat
    for cand in sorted(Path("/mnt/c/Users").glob("*/.gradle/wrapper/dists/gradle-9.*/**/bin/gradle.bat")):
        if cand.is_file():
            return to_win_path(cand)
    raise FileNotFoundError("Windows gradle.bat (9.x) not found under C:\\Users\\*\\.gradle\\wrapper\\dists")


def _parse_jdk_major(jdk_dir: Path) -> int | None:
    rel_file = jdk_dir / "release"
    if not rel_file.is_file():
        return None
    try:
        text = rel_file.read_text(encoding="utf-8", errors="ignore")
    except OSError:
        return None
    m = re.search(r'^JAVA_VERSION="(\d+)(?:\.(\d+))?', text, re.M)
    if not m:
        return None
    major = int(m.group(1))
    if major == 1 and m.group(2):
        return int(m.group(2))
    return major


def _find_win_jdk_home() -> str:
    for env_key in ("LEGECLO_JAVA_HOME", "LEGECLO_WIN_JAVA_HOME", "JAVA_HOME"):
        env_jdk = os.environ.get(env_key, "").strip()
        if env_jdk:
            if os.name == "posix" and env_jdk.startswith("/"):
                return to_win_path(Path(env_jdk))
            return env_jdk
    preferred_vendors = ("bellsoft", "adoptium", "temurin", "microsoft", "corretto", "zulu", "java")
    ide_tokens = ("netbeans", "jetbrains", "intellij", "android studio")
    candidates: list[tuple[tuple[int, int, int, str], Path]] = []
    search_root = Path("/mnt/c/Program Files")
    if search_root.is_dir():
        for java_exe in sorted(search_root.glob("*/*/bin/java.exe")):
            jdk_dir = java_exe.parent.parent
            if not (jdk_dir / "bin" / "javac.exe").is_file():
                continue
            major = _parse_jdk_major(jdk_dir)
            if major is None or not (17 <= major <= 25):
                continue
            low = str(jdk_dir).lower()
            is_ide = 1 if any(tok in low for tok in ide_tokens) else 0
            is_pref = 0 if any(tok in low for tok in preferred_vendors) else 1
            candidates.append(((is_ide, is_pref, -major, low), jdk_dir))
    if candidates:
        candidates.sort(key=lambda item: item[0])
        return to_win_path(candidates[0][1])
    raise FileNotFoundError("Windows JDK 17-25 not found; set LEGECLO_JAVA_HOME or LEGECLO_WIN_JAVA_HOME")


ANDROID_SDK = _find_android_sdk()
APKTOOL_JAR = _find_cache_tool("LEGECLO_APKTOOL_JAR", "apktool.jar")
KEYSTORE = _find_cache_tool(("LEGECLO_KEYSTORE_PATH", "LEGECLO_KEYSTORE"), "offline_release.jks")
_bt_dirs = sorted((ANDROID_SDK / "build-tools").glob("*"))
BUILD_TOOLS = _bt_dirs[-1] if _bt_dirs else ANDROID_SDK / "build-tools" / "37.0.0"
APKSIGNER_JAR = BUILD_TOOLS / "lib" / "apksigner.jar"
ZIPALIGN_EXE = BUILD_TOOLS / ("zipalign.exe" if (BUILD_TOOLS / "zipalign.exe").is_file() else "zipalign")
AAPT2_EXE = BUILD_TOOLS / ("aapt2.exe" if (BUILD_TOOLS / "aapt2.exe").is_file() else "aapt2")

WORK_ROOT = Path("/tmp/legeclo_apk_build")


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
    out = subprocess.check_output(["wslpath", "-w", s], stdin=subprocess.DEVNULL).decode().strip()
    return out


def build_native_libs(release_version: str = DEFAULT_RELEASE_VERSION):
    """Compile unified Android ARM64 native libraries (libv6hook.so + liblegeclo_core.so), both 16KB aligned."""
    if not re.fullmatch(r"\d+\.\d+\.\d+(?:\.\d+)?", release_version):
        raise ValueError(f"Invalid release version {release_version!r}; expected X.Y.Z or X.Y.Z.W")
    ndk_clang = _find_ndk_clang()
    go_bin = _find_go_bin()
    repo_root_str = str(REPO.resolve())
    prefix_map_flags = [
        f"-ffile-prefix-map={repo_root_str}=.",
        f"-fmacro-prefix-map={repo_root_str}=.",
    ]

    hook_so = REPO / "android_hook" / "libv6hook.so"
    run(
        [
            str(ndk_clang),
            "-shared", "-fPIC", "-O2",
            "-Wall", "-Wextra", "-Werror",
            f'-DLEGECLO_APP_VERSION="{release_version}"',
            *prefix_map_flags,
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

    core_so = REPO / "android_hook" / "liblegeclo_core.so"
    env = os.environ.copy()
    env["CGO_ENABLED"] = "1"
    env["GOOS"] = "android"
    env["GOARCH"] = "arm64"
    env["CC"] = str(ndk_clang)
    cgo_prefix = " ".join(prefix_map_flags)
    env["CGO_CFLAGS"] = f"{env.get('CGO_CFLAGS', '')} {cgo_prefix}".strip()
    env["CGO_LDFLAGS"] = f"{env.get('CGO_LDFLAGS', '')} {cgo_prefix}".strip()
    print(f"+ {go_bin} build -trimpath -buildmode=c-shared -o {core_so} ./cmd/android_core", flush=True)
    res = subprocess.run(
        [
            str(go_bin),
            "build",
            "-trimpath",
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


def _run_win_cmd_script(lines: list[str], timeout: int = 300):
    """Run Windows batch lines via a temporary .cmd file under out/ to avoid WSL interop quote escaping."""
    if os.name == "nt":
        script_dir = Path(tempfile.gettempdir())
    else:
        script_dir = REPO / "out"
        script_dir.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(prefix=".win_gradle_", suffix=".cmd", dir=str(script_dir))
    tmp_cmd = Path(tmp_name)
    try:
        content = "@echo off\r\n" + "\r\n".join(lines) + "\r\nexit /b %ERRORLEVEL%\r\n"
        with os.fdopen(fd, "w", encoding="utf-8", newline="") as f:
            f.write(content)
        run(["cmd.exe", "/c", to_win_path(tmp_cmd)], timeout=timeout)
    finally:
        tmp_cmd.unlink(missing_ok=True)


def _gradle_cmd_lines(
    gradle_bat: str,
    jdk_home: str,
    sdk_win: str,
    console_win: str,
    release_version: str,
    version_code: int,
) -> list[str]:
    jdk_home_slash = jdk_home.replace("\\", "/")
    return [
        f'set "JAVA_HOME={jdk_home}"',
        f'set "ANDROID_HOME={sdk_win}"',
        f'cd /d "{console_win}"',
        "if errorlevel 1 exit /b %ERRORLEVEL%",
        (
            f'call "{gradle_bat}" "-Dorg.gradle.java.home={jdk_home_slash}" '
            f'-PlegecloVersionName={release_version} -PlegecloVersionCode={version_code} '
            "detekt testDebugUnitTest assembleRelease --no-daemon"
        ),
    ]


def build_android_console_apk(
    skip_gradle: bool = False,
    release_version: str = DEFAULT_RELEASE_VERSION,
    version_code: int = DEFAULT_VERSION_CODE,
) -> Path:
    """Run Phase 4 Gradle gate (detekt + Konsist tests + R8 release APK) for android_console/."""
    if not skip_gradle:
        gradle_bat = _find_win_gradle_bat()
        jdk_home = _find_win_jdk_home()
        sdk_win = to_win_path(ANDROID_SDK)
        console_win = to_win_path(CONSOLE_DIR)
        _run_win_cmd_script(
            _gradle_cmd_lines(gradle_bat, jdk_home, sdk_win, console_win, release_version, version_code),
            timeout=300,
        )
    if not CONSOLE_RELEASE_APK.is_file():
        raise FileNotFoundError(f"Compose release APK not found: {CONSOLE_RELEASE_APK}")
    print(f"[compose] Using {CONSOLE_RELEASE_APK} ({CONSOLE_RELEASE_APK.stat().st_size:,} B)", flush=True)
    return CONSOLE_RELEASE_APK


def _parse_public_xml(path: Path) -> dict[tuple[str, str], str]:
    root = ET.parse(path).getroot()
    out: dict[tuple[str, str], str] = {}
    for el in root.findall("public"):
        out[(el.attrib["type"], el.attrib["name"])] = el.attrib["id"].lower()
    return out


def _xml_elem_res_type(tag: str, fname: str) -> str:
    if tag == "item":
        return fname.removesuffix(".xml").rstrip("s")
    if tag == "declare-styleable":
        return "styleable"
    return tag


def _merge_values_xml(base_xml: Path, cons_xml: Path, allowed_new_names: set[tuple[str, str]] | None):
    """Merge non-conflicting resource elements from cons_xml into base_xml."""
    cons_tree = ET.parse(cons_xml)
    cons_root = cons_tree.getroot()
    if not base_xml.exists():
        base_xml.parent.mkdir(parents=True, exist_ok=True)
        if allowed_new_names is None:
            shutil.copy2(cons_xml, base_xml)
            return
        new_root = ET.Element(cons_root.tag, cons_root.attrib)
        added = 0
        for child in cons_root:
            name = child.attrib.get("name", "")
            rtype = child.attrib.get("type") or _xml_elem_res_type(child.tag, cons_xml.name)
            if (rtype, name) in allowed_new_names:
                new_root.append(child)
                added += 1
        if added > 0:
            ET.indent(new_root, space="    ")
            ET.ElementTree(new_root).write(base_xml, encoding="utf-8", xml_declaration=True)
        return

    base_tree = ET.parse(base_xml)
    base_root = base_tree.getroot()
    existing: set[tuple[str, str]] = set()
    for el in base_root:
        existing.add((el.tag, el.attrib.get("name", "")))
    changed = False
    for child in cons_root:
        key = (child.tag, child.attrib.get("name", ""))
        if key in existing:
            continue
        if allowed_new_names is not None:
            rtype = child.attrib.get("type") or _xml_elem_res_type(child.tag, cons_xml.name)
            if (rtype, key[1]) not in allowed_new_names:
                continue
        base_root.append(child)
        existing.add(key)
        changed = True
    if changed:
        ET.indent(base_root, space="    ")
        base_tree.write(base_xml, encoding="utf-8", xml_declaration=True)


def merge_compose_console(base_dir: Path, console_apk: Path) -> dict[str, tuple[str, str]]:
    """
    Merge Jetpack Compose M3 release APK into apktool-decoded base_dir:
      1. Merge missing file + values* resources and allocate deterministic non-colliding public.xml IDs.
      2. Remap all R$*.smali 0x7f resource IDs (including R$styleable array-data) and union any base R$ fields.
      3. Strip exact overlapping .smali classes from base_dir/smali* and install Compose smali as smali_classes3.
      4. Copy Compose native lib (libandroidx.graphics.path.so) + META-INF/services/* + kotlin builtins.
    Returns expected_res: dict[new_id_hex_lower, (type, name)] for hard post-build verification.
    """
    cons_dir = WORK_ROOT / "cons_dec"
    shutil.rmtree(cons_dir, ignore_errors=True)
    run(["java", "-Xmx3g", "-jar", str(APKTOOL_JAR), "d", "-f", "-o", str(cons_dir), str(console_apk)], timeout=180)

    # 1. Compute deterministic old_id -> new_id resource mapping
    base_pub_path = base_dir / "res" / "values" / "public.xml"
    cons_pub_path = cons_dir / "res" / "values" / "public.xml"
    base_pub = _parse_public_xml(base_pub_path)
    cons_pub = _parse_public_xml(cons_pub_path)

    next_id_by_type: dict[str, int] = {}
    for (rtype, _), id_hex in base_pub.items():
        val = int(id_hex, 16)
        next_id_by_type[rtype] = max(next_id_by_type.get(rtype, 0), val + 1)

    old_to_new: dict[str, str] = {}
    expected_res: dict[str, tuple[str, str]] = {}
    new_pub_entries: list[tuple[str, str, str]] = []
    only_new_keys: set[tuple[str, str]] = set()

    for (rtype, name), old_id in sorted(cons_pub.items()):
        if (rtype, name) in base_pub:
            new_id = base_pub[(rtype, name)]
        else:
            if rtype not in next_id_by_type:
                raise RuntimeError(f"Unexpected new resource type not present in base APK: {rtype}")
            nid = next_id_by_type[rtype]
            next_id_by_type[rtype] = nid + 1
            new_id = f"0x{nid:08x}"
            new_pub_entries.append((rtype, name, new_id))
            only_new_keys.add((rtype, name))
        old_to_new[old_id] = new_id
        expected_res[new_id] = (rtype, name)

    # Copy missing non-values resource files (color/, drawable*/, layout/)
    copied_files = 0
    for src in sorted((cons_dir / "res").rglob("*")):
        if not src.is_file():
            continue
        rel = src.relative_to(cons_dir / "res")
        if rel.parts[0].startswith("values"):
            continue
        dst = base_dir / "res" / rel
        if not dst.exists():
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dst)
            copied_files += 1

    # Merge values*/*.xml (skipping public.xml; only adding new keys so base game resources stay untouched)
    for vdir in sorted((cons_dir / "res").glob("values*")):
        if not vdir.is_dir():
            continue
        for xml_f in sorted(vdir.glob("*.xml")):
            if xml_f.name == "public.xml":
                continue
            dst_xml = base_dir / "res" / vdir.name / xml_f.name
            _merge_values_xml(dst_xml, xml_f, only_new_keys)

    # Append newly allocated IDs to base_dir/res/values/public.xml
    pub_tree = ET.parse(base_pub_path)
    pub_root = pub_tree.getroot()
    for rtype, name, new_id in new_pub_entries:
        ET.SubElement(pub_root, "public", {"type": rtype, "name": name, "id": new_id})
    ET.indent(pub_root, space="    ")
    pub_tree.write(base_pub_path, encoding="utf-8", xml_declaration=True)
    print(
        f"[compose-res] Merged {len(new_pub_entries)} new resources ({copied_files} files), "
        f"reused {len(cons_pub) - len(new_pub_entries)} shared base resources",
        flush=True,
    )

    # 2. Remap all 0x7fXXXXXX resource IDs inside Compose R$*.smali files
    cons_smali_dirs = sorted(cons_dir.glob("smali*"))
    hex_re = re.compile(r"\b(0x7f[0-9a-f]{6})\b", re.I)
    high16_re = re.compile(r"\bconst/high16(\s+[vp]\d+,\s*0x7f[0-9a-f]{6})\b", re.I)
    cons_rel_map: dict[str, Path] = {}
    remapped_hits = 0
    for sdir in cons_smali_dirs:
        for fp in sdir.rglob("*.smali"):
            rel = fp.relative_to(sdir).as_posix()
            cons_rel_map[rel] = fp
            if "/R$" in f"/{rel}":
                txt = fp.read_text(encoding="utf-8")

                def _sub(m: re.Match) -> str:
                    nonlocal remapped_hits
                    k = m.group(1).lower()
                    if k in old_to_new:
                        remapped_hits += 1
                        return old_to_new[k]
                    return m.group(0)

                new_txt = hex_re.sub(_sub, txt)
                # Dalvik const/high16 requires low 16 bits == 0; remapped IDs may have non-zero low 16 bits.
                new_txt = high16_re.sub(r"const\1", new_txt)
                if new_txt != txt:
                    fp.write_text(new_txt, encoding="utf-8")

    # 3. Strip overlapping .smali from base_dir/smali* (preserving any extra base R$ static int fields!)
    r_field_re = re.compile(r"^(\.field public static (?:final )?(\w+):I = (0x7f[0-9a-f]{6}))$", re.M)
    stripped = 0
    unioned_r_fields = 0
    for b_sdir in sorted(base_dir.glob("smali*")):
        for bfp in list(b_sdir.rglob("*.smali")):
            rel = bfp.relative_to(b_sdir).as_posix()
            if rel not in cons_rel_map:
                continue
            cfp = cons_rel_map[rel]
            if "/R$" in f"/{rel}" and not rel.endswith("R$styleable.smali"):
                b_txt = bfp.read_text(encoding="utf-8")
                c_txt = cfp.read_text(encoding="utf-8")
                existing_names = {m.group(2) for m in r_field_re.finditer(c_txt)}
                extra_lines = []
                for m in r_field_re.finditer(b_txt):
                    if m.group(2) not in existing_names:
                        extra_lines.append(m.group(1))
                        existing_names.add(m.group(2))
                if extra_lines:
                    anchor = "# static fields\n"
                    block = "\n".join(extra_lines) + "\n\n"
                    if anchor in c_txt:
                        c_txt = c_txt.replace(anchor, anchor + block, 1)
                    else:
                        c_txt = c_txt + "\n# static fields\n" + block
                    cfp.write_text(c_txt, encoding="utf-8")
                    unioned_r_fields += len(extra_lines)
            bfp.unlink()
            stripped += 1

    # Install Compose smali tree(s) as smali_classes3 (+ smali_classes4 if ever multi-dex)
    next_idx = 3
    while (base_dir / f"smali_classes{next_idx}").exists():
        next_idx += 1
    for sdir in cons_smali_dirs:
        dst_sdir = base_dir / f"smali_classes{next_idx}"
        shutil.copytree(sdir, dst_sdir)
        next_idx += 1

    # 4. Copy Compose arm64 native lib + META-INF/services/* + kotlin builtins
    gpath_so = cons_dir / "lib" / "arm64-v8a" / "libandroidx.graphics.path.so"
    if not gpath_so.is_file():
        raise FileNotFoundError(f"Expected Compose native library missing: {gpath_so}")
    shutil.copy2(gpath_so, base_dir / "lib" / "arm64-v8a" / "libandroidx.graphics.path.so")

    for sub in ("META-INF/services", "kotlin"):
        src_u = cons_dir / "unknown" / sub
        if src_u.is_dir():
            for fp in sorted(src_u.rglob("*")):
                if fp.is_file():
                    dst_u = base_dir / "unknown" / fp.relative_to(cons_dir / "unknown")
                    dst_u.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(fp, dst_u)

    print(
        f"[compose-dex] Installed {len(cons_rel_map)} Compose classes into smali_classes3 "
        f"(stripped {stripped} overlapping base classes, remapped {remapped_hits} R$ IDs, "
        f"unioned {unioned_r_fields} base R$ fields)",
        flush=True,
    )
    return expected_res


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
        m_res = re.search(
            r"(\.method [^\n]* onResume\(\)V\n.*?invoke-super \{p0\}, Landroid/app/Activity;->onResume\(\)V\n)",
            s,
            re.DOTALL,
        )
        if not m_res:
            raise RuntimeError("UnityPlayerActivity.onResume() super call not found in UnityPlayerActivity.smali")
        s = s[: m_res.end()] + "\n" + resume_hook + s[m_res.end() :]
    upa.write_text(s, encoding="utf-8")
    print("[smali] Patched UnityPlayerActivity.smali (onCreate + onResume)", flush=True)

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

    bridge_act = (
        base_dir / "smali" / "com" / "dmm" / "games" / "android" / "bridge" / "sdk" / "store" / "DmmGamesStoreSdkBridgeActivity.smali"
    )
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


def inject_assets_and_libs(
    base_dir: Path,
    release_version: str = DEFAULT_RELEASE_VERSION,
    version_code: int = DEFAULT_VERSION_CODE,
):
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

    shutil.copy2(REPO / "android_hook" / "libv6hook.so", base_dir / "lib" / "arm64-v8a" / "libv6hook.so")
    shutil.copy2(REPO / "android_hook" / "liblegeclo_core.so", base_dir / "lib" / "arm64-v8a" / "liblegeclo_core.so")

    data_dst = base_dir / "assets" / "bin" / "Data" / "data.unity3d"
    shutil.copy2(REPO / "generated" / "core_lang" / "android" / "ja" / "data.unity3d", data_dst)

    m_dst = base_dir / "assets" / "offline_master"
    m_dst.mkdir(parents=True, exist_ok=True)
    for fn in ("master_ja.zip", "master_zh_tw.zip", "master_en.zip", "master_meta.json"):
        shutil.copy2(REPO / "generated" / "master" / fn, m_dst / fn)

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
        with open(src_json, "rb") as fin, open(dst_gz, "wb") as fraw, gzip.GzipFile(
            filename="", mode="wb", compresslevel=6, fileobj=fraw, mtime=0
        ) as fout:
            shutil.copyfileobj(fin, fout)

    ratios_src = REPO / "generated" / "seed" / "gacha_ratios_bundle.json"
    if ratios_src.is_file():
        with open(ratios_src, "rb") as fin, open(s_dst / "gacha_ratios_bundle.json.gz", "wb") as fraw, gzip.GzipFile(
            filename="", mode="wb", compresslevel=6, fileobj=fraw, mtime=0
        ) as fout:
            shutil.copyfileobj(fin, fout)

    edcat_src = REPO / "generated" / "seed" / "editor_catalog.json"
    if not edcat_src.is_file():
        raise FileNotFoundError(f"editor_catalog.json missing: {edcat_src}")
    with open(edcat_src, "rb") as fin, open(s_dst / "editor_catalog.json.gz", "wb") as fraw, gzip.GzipFile(
        filename="", mode="wb", compresslevel=6, fileobj=fraw, mtime=0
    ) as fout:
        shutil.copyfileobj(fin, fout)

    misc_sources = [("jp_misc", REPO / "assets_rescued" / "jp_misc")]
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

    u_dst = base_dir / "assets" / "offline_asset_union"
    u_dst.mkdir(parents=True, exist_ok=True)
    for fn in ("fileInfo_dgs_ja.json", "fileInfo_dgs_zh_tw.json", "fileInfo_dgs_en.json", "overlay_manifest.json"):
        shutil.copy2(REPO / "generated" / "asset_union" / fn, u_dst / fn)
    lc_man = REPO / "generated" / "asset_union" / "lcpack_manifest.json"
    if lc_man.is_file():
        shutil.copy2(lc_man, u_dst / "lcpack_manifest.json")

    l_dst = base_dir / "assets" / "offline_locales"
    for lang in ("ja", "zh-TW", "en", "zh-CN"):
        (l_dst / lang).mkdir(parents=True, exist_ok=True)
        shutil.copy2(REPO / "locales" / lang / "console.json", l_dst / lang / "console.json")

    tr_src = REPO / "generated" / "translations"
    if tr_src.is_dir():
        tr_files = sorted(p for p in tr_src.glob("*.lctrans.gz") if p.is_file())
        if tr_files:
            tr_dst = base_dir / "assets" / "offline_translations"
            tr_dst.mkdir(parents=True, exist_ok=True)
            for fp in tr_files:
                shutil.copy2(fp, tr_dst / fp.name)
            print(f"[assets] Bundled {len(tr_files)} translation pack(s) into assets/offline_translations/", flush=True)

    yml_path = base_dir / "apktool.yml"
    yml = yml_path.read_text(encoding="utf-8")
    yml = re.sub(r"versionCode:\s*\d+", f"versionCode: {version_code}", yml)
    yml = re.sub(r"versionName:\s*[^\n]+", f"versionName: {release_version}", yml)
    yml_path.write_text(yml, encoding="utf-8")
    print("[assets] Injected libv6hook.so, liblegeclo_core.so, data.unity3d, masters, seeds, editor_catalog, locales", flush=True)


def patch_manifest(manifest_path: Path, pkg_name: str, app_label: str):
    xml = manifest_path.read_text(encoding="utf-8")
    xml = xml.replace('android:installLocation="preferExternal"', 'android:installLocation="internalOnly"')
    if "MANAGE_EXTERNAL_STORAGE" not in xml:
        xml = xml.replace(
            '<uses-permission android:name="android.permission.INTERNET"/>',
            '<uses-permission android:name="android.permission.INTERNET"/>\n    <uses-permission android:name="android.permission.MANAGE_EXTERNAL_STORAGE"/>',
            1,
        )

    if "android:usesCleartextTraffic" not in xml:
        xml = xml.replace("<application ", '<application android:usesCleartextTraffic="true" ', 1)
    if "android:largeHeap" not in xml:
        xml = xml.replace("<application ", '<application android:largeHeap="true" ', 1)

    launcher_filter = (
        "            <intent-filter>\n"
        '                <category android:name="android.intent.category.LAUNCHER"/>\n'
        '                <category android:name="android.intent.category.LEANBACK_LAUNCHER"/>\n'
        '                <action android:name="android.intent.action.MAIN"/>\n'
        "            </intent-filter>"
    )
    if launcher_filter not in xml:
        raise RuntimeError("Expected LAUNCHER intent-filter not found in AndroidManifest.xml")

    console_components = (
        f'        <activity android:exported="true" android:label="{app_label}" '
        'android:name="com.legeclo.offline.OfflineConsoleActivity" '
        'android:theme="@style/Theme.LegecloConsole">\n'
        "            <intent-filter>\n"
        '                <action android:name="android.intent.action.MAIN"/>\n'
        '                <category android:name="android.intent.category.LAUNCHER"/>\n'
        "            </intent-filter>\n"
        "        </activity>\n"
        '        <service android:exported="false" '
        'android:name="com.legeclo.offline.OfflineCoreService" '
        'android:process=":core"/>\n'
        '        <provider android:authorities="jp.co.dmm.dmmgames.legeclox.androidx-startup" '
        'android:exported="false" android:name="androidx.startup.InitializationProvider">\n'
        '            <meta-data android:name="androidx.emoji2.text.EmojiCompatInitializer" android:value="androidx.startup"/>\n'
        '            <meta-data android:name="androidx.lifecycle.ProcessLifecycleInitializer" android:value="androidx.startup"/>\n'
        '            <meta-data android:name="androidx.profileinstaller.ProfileInstallerInitializer" android:value="androidx.startup"/>\n'
        "        </provider>\n"
        '        <uses-library android:name="androidx.window.extensions" android:required="false"/>\n'
        '        <uses-library android:name="androidx.window.sidecar" android:required="false"/>\n'
    )
    xml = xml.replace(launcher_filter, "", 1)
    xml = xml.replace("</application>", console_components + "    </application>", 1)

    if pkg_name != "jp.co.dmm.dmmgames.legeclox":
        xml = xml.replace("jp.co.dmm.dmmgames.legeclox", pkg_name)
        xml = xml.replace('android:label="@string/app_name"', f'android:label="{app_label}"')

    manifest_path.write_text(xml, encoding="utf-8")
    print(f"[manifest] Configured package={pkg_name} label={app_label}", flush=True)


def _dex_class_descriptors(dex_bytes: bytes) -> set[str]:
    _, string_ids_off = struct.unpack_from("<II", dex_bytes, 56)
    _, type_ids_off = struct.unpack_from("<II", dex_bytes, 64)
    class_defs_size, class_defs_off = struct.unpack_from("<II", dex_bytes, 96)

    def _get_str(idx: int) -> str:
        p = struct.unpack_from("<I", dex_bytes, string_ids_off + idx * 4)[0]
        while dex_bytes[p] & 0x80:
            p += 1
        p += 1
        return dex_bytes[p : dex_bytes.index(0, p)].decode("utf-8", errors="replace")

    out: set[str] = set()
    for i in range(class_defs_size):
        cidx = struct.unpack_from("<I", dex_bytes, class_defs_off + i * 32)[0]
        didx = struct.unpack_from("<I", dex_bytes, type_ids_off + cidx * 4)[0]
        out.add(_get_str(didx))
    return out


def verify_built_apk(apk_path: Path, expected_res: dict[str, tuple[str, str]]):
    """Hard post-build integrity assertions: zero duplicate DEX classes, 100% Compose R IDs in resources.arsc, 16KB aligned."""
    seen: dict[str, str] = {}
    dups: list[tuple[str, str, str]] = []
    with zipfile.ZipFile(apk_path) as zf:
        names = set(zf.namelist())
        for req_entry in (
            "lib/arm64-v8a/libv6hook.so",
            "lib/arm64-v8a/liblegeclo_core.so",
            "lib/arm64-v8a/libandroidx.graphics.path.so",
            "META-INF/services/kotlinx.coroutines.internal.MainDispatcherFactory",
            "assets/offline_seed/editor_catalog.json.gz",
        ):
            if req_entry not in names:
                raise AssertionError(f"Missing required APK entry in {apk_path.name}: {req_entry}")

        dex_names = sorted(n for n in names if n.startswith("classes") and n.endswith(".dex"))
        if len(dex_names) < 3:
            raise AssertionError(f"Expected >= 3 DEX files in {apk_path.name}, got {dex_names}")
        for dn in dex_names:
            for desc in _dex_class_descriptors(zf.read(dn)):
                if desc in seen:
                    dups.append((desc, seen[desc], dn))
                else:
                    seen[desc] = dn

    if dups:
        sample = ", ".join(f"{d} ({a} & {b})" for d, a, b in dups[:10])
        raise AssertionError(f"Found {len(dups)} duplicate DEX classes in {apk_path.name}: {sample}")

    for must_cls in (
        "Lcom/legeclo/offline/OfflineConsoleActivity;",
        "Landroidx/compose/material3/AppBarKt;",
        "Lcom/unity3d/player/UnityPlayerActivity;",
    ):
        if must_cls not in seen:
            raise AssertionError(f"Required class missing from {apk_path.name}: {must_cls}")

    # Verify 100% of remapped Compose R$ resource IDs exist in final resources.arsc
    dump_out = subprocess.check_output(
        [str(AAPT2_EXE), "dump", "resources", to_win_path(apk_path)],
        stdin=subprocess.DEVNULL,
        timeout=90,
    ).decode("utf-8", errors="replace")
    arsc_map: dict[str, str] = {}
    for m in re.finditer(r"resource (0x7f[0-9a-f]{6}) (?:[^\s:]+:)?([^\s/]+/[^\s]+)", dump_out, re.I):
        arsc_map[m.group(1).lower()] = m.group(2)

    missing_res = []
    mismatched_res = []
    for res_id, (rtype, name) in expected_res.items():
        actual = arsc_map.get(res_id)
        if actual is None:
            missing_res.append(f"{res_id} ({rtype}/{name})")
        elif actual != f"{rtype}/{name}":
            mismatched_res.append(f"{res_id}: expected {rtype}/{name}, got {actual}")

    if missing_res or mismatched_res:
        raise AssertionError(
            f"Resource table mismatch in {apk_path.name}: missing={missing_res[:5]}, mismatched={mismatched_res[:5]}"
        )

    # Verify 16KB alignment
    run([str(ZIPALIGN_EXE), "-c", "-P", "16", "4", to_win_path(apk_path)], timeout=60)
    print(
        f"[verify] PASS {apk_path.name}: {len(seen)} unique classes across {len(dex_names)} DEX, "
        f"0 duplicates, {len(expected_res)}/{len(expected_res)} Compose R IDs verified in resources.arsc, 16KB aligned",
        flush=True,
    )


def build_variant(
    base_dir: Path,
    expected_res: dict[str, tuple[str, str]],
    pkg_name: str,
    app_label: str,
    out_apk: Path,
    ks_pass: str,
    key_alias: str | None = None,
):
    manifest_path = base_dir / "AndroidManifest.xml"
    orig_manifest = manifest_path.read_text(encoding="utf-8")
    try:
        patch_manifest(manifest_path, pkg_name, app_label)

        unsigned_apk = WORK_ROOT / f"{out_apk.stem}_unsigned.apk"
        if unsigned_apk.exists():
            unsigned_apk.unlink()

        run(["java", "-Xmx4g", "-jar", str(APKTOOL_JAR), "b", str(base_dir), "-o", str(unsigned_apk)], timeout=300)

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
        sign_cmd = [
            "java",
            "-jar", str(APKSIGNER_JAR),
            "sign",
            "--ks", str(KEYSTORE),
            "--ks-pass", f"pass:{ks_pass}",
            "--key-pass", f"pass:{ks_pass}",
        ]
        if key_alias:
            sign_cmd.extend(["--ks-key-alias", key_alias])
        sign_cmd.extend(
            [
                "--v1-signing-enabled", "true",
                "--v2-signing-enabled", "true",
                "--v3-signing-enabled", "true",
                "--out", str(out_apk),
                str(stage_al),
            ]
        )
        run(sign_cmd, timeout=120)
        run(["java", "-jar", str(APKSIGNER_JAR), "verify", "--print-certs", str(out_apk)], timeout=60)
        shutil.rmtree(stage_dir, ignore_errors=True)
        verify_built_apk(out_apk, expected_res)
        print(f"[apk] Built & signed {out_apk} ({out_apk.stat().st_size:,} B)", flush=True)
    finally:
        manifest_path.write_text(orig_manifest, encoding="utf-8")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--release-version", default=DEFAULT_RELEASE_VERSION, help="Release versionName (default: 6.0.2)")
    parser.add_argument("--version-code", type=int, default=DEFAULT_VERSION_CODE, help="Android versionCode (default: 186002)")
    parser.add_argument("--keep-work", action="store_true")
    parser.add_argument("--skip-gradle", action="store_true", help="Reuse existing android_console release APK")
    args = parser.parse_args()

    release_version = args.release_version.strip()
    version_code = args.version_code
    ks_pass = _resolve_keystore_pass()
    key_alias = os.environ.get("LEGECLO_KEY_ALIAS", "").strip() or None
    base_apk = _require_archive_dir() / "server_data" / "apks" / "jp_dmm_x_5.1.0.apk"

    shutil.rmtree(WORK_ROOT, ignore_errors=True)
    WORK_ROOT.mkdir(parents=True, exist_ok=True)

    build_native_libs(release_version=release_version)
    console_apk = build_android_console_apk(
        skip_gradle=args.skip_gradle,
        release_version=release_version,
        version_code=version_code,
    )

    base_dir = WORK_ROOT / "base"
    run(["java", "-Xmx4g", "-jar", str(APKTOOL_JAR), "d", "-f", "-o", str(base_dir), str(base_apk)], timeout=240)
    patch_smali(base_dir)
    expected_res = merge_compose_console(base_dir, console_apk)
    inject_assets_and_libs(base_dir, release_version=release_version, version_code=version_code)

    out_dir = REPO / "out"
    build_variant(
        base_dir,
        expected_res,
        pkg_name="jp.co.dmm.dmmgames.legeclox",
        app_label="れじぇくろ！X",
        out_apk=out_dir / "legeclo-arm64.apk",
        ks_pass=ks_pass,
        key_alias=key_alias,
    )
    build_variant(
        base_dir,
        expected_res,
        pkg_name="jp.co.dmm.dmmgames.legeclox.offline",
        app_label="れじぇくろ！X Offline",
        out_apk=out_dir / "legeclo-offline-arm64.apk",
        ks_pass=ks_pass,
        key_alias=key_alias,
    )

    if not args.keep_work:
        shutil.rmtree(WORK_ROOT, ignore_errors=True)
    print(f"ALL DUAL-PACKAGE v{release_version} APKs BUILT SUCCESSFULLY!", flush=True)


if __name__ == "__main__":
    main()
