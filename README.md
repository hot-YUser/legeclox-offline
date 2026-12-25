# Legend Clover X v6.0.0 Offline Edition

《れじぇくろ！X指定 / 傳奇四葉草 X / Legend Clover X》真離線最終紀念版（`v6.0.0`），將純日服 `5.1.0`、繁中服（常規升版至 `5.1.0`）與英文服（常規升版至 `5.1.0`）合體為單一 Windows x64 可攜包與單一 Android APK（提供同包名與 `.offline` 共存雙套件）。

## 功能特色

- **三服純淨 5.1.0 單一合體**：日、繁、英三語皆使用各自官方來源的內建核心（`data.unity3d`、`global-metadata.dat`）、官方啟動免責聲明／音效提示／片頭影片、官方標題 Logo 與完整 UI 貼圖／Prefab，零自譯、零執行期文字替換。日服 4.4–5.1 領先內容（包含 61 個官方轉蛋）以日文官方原貌呈現。
- **原汁 5.1.0 標題與全功能離線**：還原日服 `5.1.0` 五週年動態標題畫面與專屬曲目；預設「全解鎖」模式（全 439 名角色滿等滿突滿好感、全強化盤／星力、全 1,294 篇劇情與親密動態演出、全 993 個官方轉蛋池常駐、零紅點提示），並可切換至「從零開荒」模式或以 JSON 匯出／匯入存檔。
- **無期限開放**：活動、轉蛋、商店、任務與道具期限延展至 `9999-12-30`，跟隨裝置現實時鐘。
- **雙端統一單一核心與 `.lcpack` 分包**：Windows 與 Android 100% 共用同一份 Go 核心引擎（`offline_core/`）與原生 Hook 核心（`hook_common/`）；22 包語義化 `.lcpack` 嚴格低於 1.95 GiB，純資料與媒體於雙端共用單一份，繁／英語言包拆為獨立 `lang-{zh-tw,en}-{common,winr,dgs}.lcpack`，支援 6 連線並行下載與按需邊玩邊載。
- **跨平台與雙套件隔離**：
  - Windows：`LegecloOffline.exe`（內建 Web 控制台與 `core_data.zip`，零依賴獨立可攜）搭配 `version.dll` 毫秒切換三語核心。
  - Android：獨立 `:core` 背景服務行程載入 `liblegeclo_core.so` 搭配原生 Material Design 3 控制台，單一 APK 動態掛載三語核心，提供同包名（`jp.co.dmm.dmmgames.legeclox`）與共存版（`jp.co.dmm.dmmgames.legeclox.offline`），共享唯讀外部資產並各自隔離存檔。

## 快速開始

### Windows

1. 取得 `out/windows_v6.0.0/`（獨立可攜目錄，含 `core_data.zip`）。
2. 執行 `LegecloOffline.exe`（監聽 `127.0.0.1:18590` 並自動開啟 `http://127.0.0.1:18590/ui`）。
3. 首次使用於控制台下載 `.lcpack` 資源包（或指定既有歸檔目錄 `-archive`），選擇 `日本語`、`繁體中文` 或 `English` 與存檔模式後點擊 **啟動遊戲**。
4. 升級覆蓋 Windows 版本時，請保留 `legeclox_cl_Data/PlayerPrefs/` 與 `legeclox_cl_Data/user_data/`（以及存檔目錄），避免遺失本地設定與登入狀態。

### Android

1. 安裝 `out/legeclo-v6.0.0-arm64.apk`（同包名）或 `out/legeclo-v6.0.0-offline-arm64.apk`（共存版）。
2. 首次開啟依首頁提示授予共用儲存存取權限，從控制台下載 `.lcpack` 資源包（或沿用已部署於 `/sdcard/Download/LegecloOffline/` 的既有資源）。
3. 選擇語言與模式後點擊 **啟動遊戲**；遊戲內隨時可點右側半透明 `≡` 返回控制台。

## 建置與驗證

```bash
# 1. 建置三語 5.1.0 內建核心、外部覆蓋層、最小聯集清單、Master、種子與 22 包 .lcpack 索引
python3 tools/build_localized_metadata.py
python3 tools/build_localized_unity3d.py
python3 tools/build_winr_overlay.py
python3 tools/build_asset_union.py
python3 tools/build_master_i18n.py
python3 tools/build_server_seed.py
python3 tools/build_lcpacks.py --manifest-only

# 2. 建置 Windows 可攜包與 Android 雙套件 APK
python3 tools/build_windows.py
LEGECLO_KS_PASS=<keystore_password> python3 tools/build_apk.py

# 3. 執行核心單元測試與完整 6 項發布驗證
go test -v ./offline_core/...
python3 tools/verify_release.py
```
