#!/usr/bin/env python3
"""Prepare release artifacts: preflight checks, SHA-256 sums, optional asset pack check, and release notes draft."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
EXPECTED_ASSET_TAG = "v6.0-assets"
COMMUNITY_TRANS_URL = "https://github.com/hot-YUser/legeclox-translations"


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _check_versions(release_version: str) -> list[str]:
    issues: list[str] = []
    expected_tag = f"v{release_version}"

    state_go = REPO / "offline_core" / "state.go"
    if state_go.is_file():
        m = re.search(r'ReleaseVersion\s*=\s*"([^"]+)"', state_go.read_text(encoding="utf-8", errors="ignore"))
        if not m:
            issues.append("offline_core/state.go 缺少 ReleaseVersion 常數")
        elif m.group(1) != release_version:
            issues.append(f"offline_core/state.go ReleaseVersion={m.group(1)!r} != {release_version!r}")

    for lang in ("zh-TW", "zh-CN", "ja", "en"):
        cj = REPO / "locales" / lang / "console.json"
        if cj.is_file():
            data = json.loads(cj.read_text(encoding="utf-8"))
            if data.get("version_label") != expected_tag:
                issues.append(f"locales/{lang}/console.json version_label={data.get('version_label')!r} != {expected_tag!r}")

    gradle_ktx = REPO / "android_console" / "app" / "build.gradle.kts"
    if gradle_ktx.is_file():
        gt = gradle_ktx.read_text(encoding="utf-8", errors="ignore")
        m_vn = re.search(
            r'val\s+releaseVersionName\s*=\s*.*?\?:\s*"([^"]+)"',
            gt,
            re.DOTALL,
        ) or re.search(
            r'versionName\s*=\s*(?:providers\.gradleProperty\([^)]+\)\.orElse\("([^"]+)"\)\.get\(\)|"([^"]+)")',
            gt,
        )
        if not m_vn:
            issues.append("android_console/app/build.gradle.kts 缺少預設 releaseVersionName / versionName")
        else:
            vn = m_vn.group(1) or (m_vn.group(2) if m_vn.lastindex and m_vn.lastindex >= 2 else None)
            if vn != release_version:
                issues.append(f"android_console/app/build.gradle.kts 預設 versionName={vn!r} != {release_version!r}")
        m_vc = re.search(
            r'val\s+releaseVersionCode\s*=\s*.*?\?:\s*(\S+)',
            gt,
            re.DOTALL,
        ) or re.search(r'versionCode\s*=\s*(\S+)', gt)
        if not m_vc:
            issues.append("android_console/app/build.gradle.kts 缺少預設 releaseVersionCode / versionCode")
        elif not re.fullmatch(r"\d+", m_vc.group(1)):
            issues.append(f"android_console/app/build.gradle.kts 預設 versionCode={m_vc.group(1)!r} 不是整數")

    iss_file = REPO / "tools" / "windows_installer.iss"
    if iss_file.is_file():
        it = iss_file.read_text(encoding="utf-8-sig", errors="ignore")
        m_iss = re.search(r'#define\s+AppVersion\s+"([^"]+)"', it)
        if not m_iss:
            issues.append("tools/windows_installer.iss 缺少 AppVersion 定義")
        elif m_iss.group(1) != release_version:
            issues.append(f"tools/windows_installer.iss AppVersion={m_iss.group(1)!r} != {release_version!r}")

    hooks_c = REPO / "hook_common" / "il2cpp_hooks.c"
    if hooks_c.is_file():
        m_hc = re.search(
            r'#define\s+LEGECLO_APP_VERSION\s+"([^"]+)"',
            hooks_c.read_text(encoding="utf-8", errors="ignore"),
        )
        if not m_hc:
            issues.append("hook_common/il2cpp_hooks.c 缺少預設 LEGECLO_APP_VERSION 巨集")
        elif m_hc.group(1) != release_version:
            issues.append(f"hook_common/il2cpp_hooks.c 預設 LEGECLO_APP_VERSION={m_hc.group(1)!r} != {release_version!r}")

    for py_name in ("build_windows.py", "build_apk.py", "verify_release.py"):
        py_path = REPO / "tools" / py_name
        if py_path.is_file():
            m_py = re.search(r'DEFAULT_RELEASE_VERSION\s*=\s*"([^"]+)"', py_path.read_text(encoding="utf-8"))
            if not m_py:
                issues.append(f"tools/{py_name} 缺少 DEFAULT_RELEASE_VERSION 常數")
            elif m_py.group(1) != release_version:
                issues.append(f"tools/{py_name} DEFAULT_RELEASE_VERSION={m_py.group(1)!r} != {release_version!r}")

    lc_manifest = REPO / "generated" / "asset_union" / "lcpack_manifest.json"
    if lc_manifest.is_file():
        mf = json.loads(lc_manifest.read_text(encoding="utf-8"))
        if mf.get("asset_tag") != EXPECTED_ASSET_TAG:
            issues.append(f"lcpack_manifest.json asset_tag={mf.get('asset_tag')!r} != {EXPECTED_ASSET_TAG!r}")

    lc_go = REPO / "offline_core" / "lcpack_manager.go"
    if lc_go.is_file():
        m_url = re.search(r'defaultAssetsReleaseURL\s*=\s*"([^"]+)"', lc_go.read_text(encoding="utf-8", errors="ignore"))
        if not m_url or not m_url.group(1).endswith(f"/{EXPECTED_ASSET_TAG}"):
            got = m_url.group(1) if m_url else "<missing>"
            issues.append(f"offline_core/lcpack_manager.go defaultAssetsReleaseURL={got!r} 未指向 /{EXPECTED_ASSET_TAG}")

    return issues


def _iter_scannable_files() -> list[Path]:
    skip_dirs = {".git", ".agents", "out", "generated", "assets_rescued", "__pycache__", "build", ".gradle"}
    skip_exts = {".so", ".dll", ".exe", ".apk", ".png", ".jpg", ".webp", ".ico", ".zip", ".gz", ".unity3d", ".syso"}
    skip_names = {"verify_release.py", "prepare_release.py", "GEMINI.md"}

    files: list[Path] = []
    try:
        res = subprocess.run(
            ["git", "ls-files", "-co", "--exclude-standard", "-z"],
            cwd=str(REPO),
            stdin=subprocess.DEVNULL,
            capture_output=True,
            timeout=15,
        )
        if res.returncode == 0:
            for raw_rel in res.stdout.decode("utf-8", errors="ignore").split("\0"):
                if not raw_rel:
                    continue
                p = REPO / raw_rel
                if not p.is_file():
                    continue
                if any(part in skip_dirs for part in Path(raw_rel).parts):
                    continue
                if p.suffix.lower() in skip_exts or p.name in skip_names:
                    continue
                files.append(p)
            return files
    except Exception:
        pass

    for root, dirs, fnames in os.walk(REPO):
        dirs[:] = [d for d in dirs if d not in skip_dirs]
        for fn in fnames:
            p = Path(root) / fn
            if p.suffix.lower() in skip_exts or p.name in skip_names:
                continue
            files.append(p)
    return files


def _check_sensitive_strings() -> list[str]:
    issues: list[str] = []
    # Construct patterns dynamically so this script does not contain literal sensitive tokens.
    pats = [
        ("cross_project_tool", re.compile("".join(["love", "live", "_tools"]), re.IGNORECASE)),
        ("legacy_ks_env", re.compile("".join(["LINKLIKE", "_KS_PASS"]), re.IGNORECASE)),
        ("personal_user", re.compile(r"(?<![A-Za-z0-9-])" + "".join(["Y", "User"]) + r"(?![A-Za-z0-9])")),
        ("device_hostname", re.compile("".join(["DESK", "TOP-"]) + r"[A-Z0-9]{4,}")),
        ("local_wsl_archive", re.compile("/mnt/d/" + "".join(["legeclox_", "archive"]), re.IGNORECASE)),
        ("local_wsl_repo", re.compile("/mnt/d/" + "".join(["legeclox_", "offline"]), re.IGNORECASE)),
        ("local_win_repo", re.compile(r"D:\\" + "".join(["legeclox_", "offline"]), re.IGNORECASE)),
    ]

    for p in _iter_scannable_files():
        txt = p.read_text(encoding="utf-8", errors="ignore")
        for name, pat in pats:
            if pat.search(txt):
                issues.append(f"{p.relative_to(REPO)} 含敏感或本機路徑樣式 ({name})")
    return issues


def _check_git_untracked_private() -> list[str]:
    issues: list[str] = []
    try:
        res = subprocess.run(
            ["git", "ls-files", ".agents", "GEMINI.md"],
            cwd=str(REPO),
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=15,
        )
        if res.returncode == 0 and res.stdout.strip():
            tracked = ", ".join(res.stdout.strip().splitlines())
            issues.append(f"Git 索引仍追蹤私人開發檔（提交前請先 git rm --cached）：{tracked}")
    except Exception as exc:
        issues.append(f"無法執行 git ls-files 檢查：{exc}")
    return issues


def _verify_assets_dir(assets_dir: Path, out_dir: Path) -> tuple[list[tuple[str, int, str]], Path]:
    manifest_path = assets_dir / "lcpack_manifest.json"
    if not manifest_path.is_file():
        manifest_path = REPO / "generated" / "asset_union" / "lcpack_manifest.json"
    if not manifest_path.is_file():
        raise FileNotFoundError(f"找不到 lcpack_manifest.json：{assets_dir}")

    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    packs = manifest.get("packs", [])
    if len(packs) != 22:
        raise AssertionError(f"預期 22 包 .lcpack，實際為 {len(packs)}")

    rows: list[tuple[str, int, str]] = []
    m_sha = _sha256_file(manifest_path)
    rows.append(("lcpack_manifest.json", manifest_path.stat().st_size, m_sha))

    for pack in packs:
        fname = pack["file"]
        fpath = assets_dir / fname
        if not fpath.is_file():
            raise FileNotFoundError(f"缺少資源包：{fpath}")
        actual_sz = fpath.stat().st_size
        if actual_sz != pack["size"]:
            raise AssertionError(f"{fname} 大小不符：實際 {actual_sz} != 預期 {pack['size']}")
        actual_sha = _sha256_file(fpath)
        if actual_sha.lower() != pack["sha256"].lower():
            raise AssertionError(f"{fname} SHA-256 不符：實際 {actual_sha} != 預期 {pack['sha256']}")
        rows.append((fname, actual_sz, actual_sha))

    sums_path = out_dir / "SHA256SUMS-assets.txt"
    sums_path.write_text("".join(f"{sha}  {name}\n" for name, _, sha in rows), encoding="utf-8")
    return rows, sums_path


def _render_release_notes(
    release_version: str,
    main_rows: list[tuple[str, int, str]],
    assets_count: int | None,
) -> str:
    lines = [
        f"# Legend Clover X Offline v{release_version}",
        "",
        "## 發行檔案",
        "",
        "| 檔案名稱 | 大小 | SHA-256 |",
        "| --- | ---: | --- |",
    ]
    for name, sz, sha in main_rows:
        mib = sz / (1024 * 1024)
        lines.append(f"| `{name}` | {mib:.2f} MiB ({sz:,} B) | `{sha}` |")

    lines.extend(
        [
            "",
            "## 資源包說明",
            "",
            f"- 本版本沿用 `{EXPECTED_ASSET_TAG}` 的 22 包 `.lcpack` 資源包；已安裝過資源包的玩家可直接升級主程式。",
        ]
    )
    if assets_count is not None:
        lines.append(f"- 已於本機驗證 {assets_count} 份資源包與索引檔 SHA-256，清單輸出於 `SHA256SUMS-assets.txt`。")

    lines.extend(
        [
            "",
            "## 社群翻譯",
            "",
            f"- 遊戲內建日文、繁體中文、英文官方內容。需要補譯或修訂文本的玩家可前往社群翻譯倉：{COMMUNITY_TRANS_URL}",
            "",
            "## 升級與使用提醒",
            "",
            "- Windows 安裝版與免安裝版雙擊 `legeclox_cl.exe` 或 `offline/LegecloOffline.exe` 即可開啟控制台；覆蓋更新免安裝版時請保留個人存檔目錄。",
            "- Android 標準版與共存版可依需求二擇一或同時安裝，兩者皆將資源與存檔獨立存放於各自的 App 內部私有目錄，免額外儲存權限且不影響系統相簿。",
            "",
        ]
    )
    return "\n".join(lines)


def main() -> int:
    ap = argparse.ArgumentParser(description="Prepare release checksums, preflight checks, and release notes draft.")
    ap.add_argument("--release-version", default="6.0.5", help="Release version (default: 6.0.5)")
    ap.add_argument("--assets-dir", default=None, help="Optional directory containing the 22 .lcpack files")
    ap.add_argument("--out-dir", default="out", help="Directory containing release artifacts (default: out)")
    ap.add_argument("--notes-out", default=None, help="Output path for Release Notes markdown draft")
    ap.add_argument("--allow-missing-artifacts", action="store_true", help="Run preflight checks even if binaries are not yet built")
    args = ap.parse_args()

    ver = args.release_version.strip()
    out_dir = Path(args.out_dir)
    if not out_dir.is_absolute():
        out_dir = REPO / out_dir

    print(f"[prepare] 1/4 執行發版前預檢 (v{ver})...")
    issues: list[str] = []
    issues.extend(_check_versions(ver))
    issues.extend(_check_sensitive_strings())
    issues.extend(_check_git_untracked_private())
    if issues:
        print("[prepare] 預檢發現以下項目：")
        for item in issues:
            print(f"  - {item}")
        if not args.allow_missing_artifacts:
            return 1
    else:
        print("  PASS: 版號一致、無敏感字樣或本機路徑、Git 未追蹤私人記憶檔")

    print("[prepare] 2/4 計算主程式 SHA-256...")
    main_names = [
        "legeclo-win64-setup.exe",
        "legeclo-win64-portable.zip",
        "legeclo-arm64.apk",
        "legeclo-offline-arm64.apk",
    ]
    main_rows: list[tuple[str, int, str]] = []
    missing = [n for n in main_names if not (out_dir / n).is_file()]
    if missing:
        if args.allow_missing_artifacts:
            print(f"  SKIP: 尚無以下主程式發行檔：{', '.join(missing)}")
        else:
            print(f"  ERROR: 缺少主程式發行檔：{', '.join(missing)}", file=sys.stderr)
            return 1
    else:
        out_dir.mkdir(parents=True, exist_ok=True)
        for name in main_names:
            fp = out_dir / name
            main_rows.append((name, fp.stat().st_size, _sha256_file(fp)))
        sums_main = out_dir / "SHA256SUMS.txt"
        sums_main.write_text("".join(f"{sha}  {name}\n" for name, _, sha in main_rows), encoding="utf-8")
        print(f"  Wrote {sums_main} ({len(main_rows)} files)")

    assets_count: int | None = None
    if args.assets_dir:
        print("[prepare] 3/4 驗證 22 包 .lcpack 與 lcpack_manifest.json...")
        asset_rows, sums_assets = _verify_assets_dir(Path(args.assets_dir), out_dir)
        assets_count = len(asset_rows)
        print(f"  PASS: {assets_count} files verified -> {sums_assets}")
    else:
        print("[prepare] 3/4 未指定 --assets-dir，跳過資源包雜湊驗證")

    print("[prepare] 4/4 生成繁體中文 Release Notes 草稿...")
    notes_path = Path(args.notes_out) if args.notes_out else (out_dir / f"RELEASE_NOTES_v{ver}.md")
    notes_path.parent.mkdir(parents=True, exist_ok=True)
    notes_path.write_text(_render_release_notes(ver, main_rows, assets_count), encoding="utf-8")
    print(f"  Wrote {notes_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
