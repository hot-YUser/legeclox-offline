#!/usr/bin/env python3
"""
Patch Unity data.unity3d (both Windows PC and Android APK) so the 4 built-in CJK fonts
(FOT-HummingStd-B, A-OTF-ShinMGoPro-Bold, NotoSansJP-Bold, NotoSansJP-Regular)
contain unified JP + Traditional Chinese + Simplified Chinese + Latin glyphs,
eliminating all tofu boxes when switching between ja / zh-TW / en / zh-CN.
"""
import argparse
import os
import shutil
import sys
import tempfile
import UnityPy

def _find_font_cache() -> str:
    env_dir = os.environ.get("LEGECLO_FONT_CACHE")
    if env_dir and os.path.isdir(env_dir):
        return env_dir
    cache_root = os.path.expanduser("~/.cache")
    if os.path.isdir(cache_root):
        for entry in sorted(os.listdir(cache_root)):
            cand = os.path.join(cache_root, entry, "fonts", "subset_cache")
            if os.path.isdir(cand):
                return cand
    return os.path.join(cache_root, "legeclo_tools", "fonts", "subset_cache")


FONT_CACHE = _find_font_cache()
DEFAULT_BOLD = os.path.join(FONT_CACHE, "NotoSansCJKjp-Bold_93f0a75edcaa35fb3e75d0a5.otf")
DEFAULT_REG = os.path.join(FONT_CACHE, "NotoSansCJKjp-Regular_ade60009d3637bb518165299.otf")

TARGET_FONTS = {
    "FOT-HummingStd-B": "bold",
    "A-OTF-ShinMGoPro-Bold": "bold",
    "FOT-UDMarugo_LargePr6N-B": "bold",
    "FOT-RodinProN-DB": "bold",
    "NotoSansJP-Bold": "bold",
    "NotoSansJP-Regular": "regular",
}


def patch_data_unity3d(src_path: str, dst_path: str, bold_otf: str = DEFAULT_BOLD, reg_otf: str = DEFAULT_REG):
    assert os.path.exists(src_path), f"Missing source: {src_path}"
    assert os.path.exists(bold_otf), f"Missing bold font: {bold_otf}"
    assert os.path.exists(reg_otf), f"Missing regular font: {reg_otf}"

    bold_bytes = open(bold_otf, "rb").read()
    reg_bytes = open(reg_otf, "rb").read()

    with tempfile.TemporaryDirectory(prefix="legeclo_font_") as td:
        tmp_in = os.path.join(td, "in.unity3d")
        tmp_out = os.path.join(td, "out.unity3d")
        shutil.copy2(src_path, tmp_in)

        env = UnityPy.load(tmp_in)
        patched = []
        for o in env.objects:
            if o.type.name == "Font":
                d = o.read()
                role = TARGET_FONTS.get(d.m_Name)
                if role:
                    old_len = len(getattr(d, "m_FontData", b"") or b"")
                    new_b = bold_bytes if role == "bold" else reg_bytes
                    d.m_FontData = new_b
                    d.save()
                    patched.append((o.path_id, d.m_Name, old_len, len(new_b)))

        assert len(patched) >= 2, f"Expected >=2 JP fonts, patched {len(patched)}: {patched}"
        with open(tmp_out, "wb") as f:
            f.write(env.file.save(packer="lz4"))

        venv = UnityPy.load(tmp_out)
        verified = 0
        patched_names = {x[1] for x in patched}
        for o in venv.objects:
            if o.type.name == "Font":
                d = o.read()
                if d.m_Name in patched_names:
                    sz = len(getattr(d, "m_FontData", b"") or b"")
                    assert sz > 10_000_000, f"Unexpected font size for {d.m_Name}: {sz}"
                    verified += 1
        assert verified == len(patched_names)

        os.makedirs(os.path.dirname(os.path.abspath(dst_path)), exist_ok=True)
        shutil.copy2(tmp_out, dst_path)
    print(f"Patched {dst_path} ({os.path.getsize(dst_path):,} B): {patched}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("src", help="Input data.unity3d")
    ap.add_argument("dst", help="Output patched data.unity3d")
    ap.add_argument("--bold", default=DEFAULT_BOLD)
    ap.add_argument("--reg", default=DEFAULT_REG)
    args = ap.parse_args()
    patch_data_unity3d(args.src, args.dst, args.bold, args.reg)


if __name__ == "__main__":
    main()
