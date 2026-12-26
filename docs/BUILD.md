# 建置與發版指南

本文件說明如何從原始碼建置 Windows x64 與 Android ARM64 發行產物。所有建置腳本皆透過環境變數與 `PATH` 解析工具位置，不包含固定本機路徑。

## 必要環境變數

建置時請依平台設定以下環境變數：

| 變數名稱 | 用途 | 必填時機 |
| --- | --- | --- |
| `LEGECLO_ARCHIVE_DIR` | 原始遊戲歸檔根目錄 | 打包資源、同步 Windows 執行檔或建置 APK 時 |
| `LEGECLO_TOOLS_ROOT` | 選用的工具根目錄（可放置 `go/`、`ndk/`、`apktool.jar`、`fonts/subset_cache`） | 工具未加入 `PATH` 時 |
| `LEGECLO_GO_BIN` | Go 編譯器可執行檔路徑 | 不使用系統 `PATH` 中的 `go` 時 |
| `LEGECLO_NDK_DIR` | Android NDK 根目錄（亦相容 `ANDROID_NDK_HOME`、`ANDROID_NDK_ROOT`） | 建置 Android 原生函式庫時 |
| `LEGECLO_KEYSTORE_PATH` | Android 簽章 `.jks` 金鑰庫路徑 | 建置並簽署 APK 時 |
| `LEGECLO_KEYSTORE_PASS` | 金鑰庫密碼（禁止寫入程式碼或提交至 Git） | 建置並簽署 APK 時 |
| `LEGECLO_KEYSTORE_PASS_FILE` | 存放金鑰庫密碼的本機純文字檔路徑（與上一項擇一） | 建置並簽署 APK 時 |
| `LEGECLO_KEY_ALIAS` | 選用的簽章金鑰別名 | 金鑰庫含多把金鑰時 |
| `LEGECLO_ISCC_BIN` | Inno Setup 6 `ISCC.exe` 路徑 | 不使用預設安裝位置或 `PATH` 時 |
| `LEGECLO_FONT_CACHE` | 字型快取目錄 | 建置內建 `data.unity3d` 時 |
| `LEGECLO_APKTOOL_JAR` | `apktool.jar` 路徑 | 建置 APK 時 |
| `LEGECLO_GRADLE_BAT` | Windows `gradle.bat` 路徑 | 從 WSL 呼叫 Gradle 建置控制台時 |
| `LEGECLO_WIN_JAVA_HOME` | Windows JDK 17/21/23 目錄 | 從 WSL 呼叫 Gradle 建置控制台時 |

Windows 原生編譯另外需要 MSYS2 UCRT64 工具鏈（預設 `C:\msys64\ucrt64\bin`，可透過 `LEGECLO_MSYS2_BIN` 覆寫）與 Inno Setup 6。

## 前置檢查與測試

```bash
go vet ./offline_core/...
go test -race ./offline_core/...
```

## 建置資料層

需先準備 `LEGECLO_ARCHIVE_DIR` 指向合法的本機歸檔目錄：

```bash
export LEGECLO_ARCHIVE_DIR=/path/to/archive

python3 tools/build_localized_metadata.py
python3 tools/build_localized_unity3d.py
python3 tools/build_winr_overlay.py
python3 tools/build_asset_union.py
python3 tools/build_master_i18n.py
python3 tools/build_server_seed.py
python3 tools/build_lcpacks.py --manifest-only
```

需要重新輸出 API 清單供開發參考時，可執行：

```bash
python3 tools/extract_api_schema.py --out out/api_catalog.json
```

## 建置 Windows x64 發行包

`tools/build_windows.py` 會在 Go 建置階段加上 `-trimpath`，並在 C 編譯階段加上 `-ffile-prefix-map` 與 `-fmacro-prefix-map`，確保輸出二進位不夾帶本機建置路徑。

```bash
python3 tools/build_windows.py --release-version 6.0.4
```

產物位於 `out/`：

- `out/windows_v6.0.4/`：執行期工作目錄
- `out/legeclo-win64-portable.zip`：免安裝版壓縮包
- `out/legeclo-win64-setup.exe`：Inno Setup 6 安裝程式

## 建置 Android ARM64 雙套件 APK

`tools/build_apk.py` 會對 `libv6hook.so` 與 `liblegeclo_core.so` 套用路徑前綴遮蔽與 `-trimpath`，並將版號傳入 `apktool.yml` 與 Gradle。

```bash
LEGECLO_KEYSTORE_PATH=/path/to/release.jks \
LEGECLO_KEYSTORE_PASS_FILE=/path/to/keystore.pass \
python3 tools/build_apk.py --release-version 6.0.4 --version-code 186004
```

產物位於 `out/`：

- `out/legeclo-arm64.apk`：標準版
- `out/legeclo-offline-arm64.apk`：共存版

## 發行驗證與雜湊產出

```bash
# 快速發版（x.y.z 修補版 .z）：建置 APK 可加 --fast（或未改 android_console 時加 --skip-gradle），僅驗關鍵產物、版號、簽章、權限與隱私閘門
python3 tools/verify_release.py --release-version 6.0.4 --fast

# 完整驗證（升級 .y 版本或調整 Master／翻譯層／資源包時執行全部 7 項回歸）
python3 tools/verify_release.py --release-version 6.0.4

# 產出主程式 SHA256SUMS.txt 與繁體中文 Release Notes 草稿
python3 tools/prepare_release.py --release-version 6.0.4 --out-dir out

# 若同時備妥 22 包 .lcpack，可一併驗證並產出 SHA256SUMS-assets.txt
python3 tools/prepare_release.py --release-version 6.0.4 --assets-dir /path/to/lcpacks --out-dir out
```
