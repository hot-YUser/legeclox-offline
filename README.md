# Legend Clover X Offline

《れじぇくろ！X指定／傳奇四葉草 X／Legend Clover X》單機離線版（`v6.0.1`），整合日文、繁體中文、英文官方內容，支援 Windows x64 與 Android ARM64 雙平台遊玩。

## 主要特色

- **日／繁／英三語內建與社群翻譯連動**：保留日、繁、英三語官方文本、貼圖、音效與影片，未涵蓋的新增段落維持日文原文。玩家也可於控制台連動社群翻譯倉 [legeclox-translations](https://github.com/hot-YUser/legeclox-translations)，一鍵下載或手動匯入翻譯包。
- **全功能單機遊玩**：支援「全解鎖」與「從零開荒」兩種預設模式，內建多格存檔管理、進度編輯器、角色與道具調整，並支援 JSON 匯出與匯入。
- **公會 Ex 年代切換與轉蛋篩選**：可切換各期公會 Ex 年代與活動狀態，並透過轉蛋篩選面板快速尋找與抽取常駐化轉蛋池。
- **分包按需下載**：遊戲資源拆分為 22 個 `.lcpack` 語義化資源包（標籤 `v6.0-assets`），雙端共用純資料與媒體，支援多連線續傳與按需下載。

## 快速開始

### Windows

本專案提供兩種發行包：

- **安裝版（`legeclo-v6.0.1-win64-setup.exe`）**：執行安裝精靈並建立桌面／開始選單捷徑，適合首次使用。
- **免安裝版（`legeclo-v6.0.1-win64-portable.zip`）**：完整解壓縮至無特殊權限的資料夾即可使用，升級時請保留存檔目錄。

使用步驟：

1. 雙擊 `legeclox_cl.exe` 啟動（會自動拉起本機離線核心與控制台視窗）。
2. 首次啟動於控制台下載 `v6.0-assets` 資源包，若已有本機資源可略過下載。
3. 選擇遊戲語言（日本語／繁體中文／English）與存檔模式，點擊 **啟動遊戲**。

### Android

本專案提供兩個 ARM64 套件：

- **標準版（`legeclo-v6.0.1-arm64.apk`）**：套件名稱 `jp.co.dmm.dmmgames.legeclox`。
- **共存版（`legeclo-v6.0.1-offline-arm64.apk`）**：套件名稱 `jp.co.dmm.dmmgames.legeclox.offline`，可與其他版本同時安裝。

使用步驟：

1. 安裝對應的 APK，首次開啟依畫面提示授予儲存權限。
2. 於控制台首頁或「資源」分頁下載 `v6.0-assets` 資源包。兩個套件共用外部唯讀資源，並各自隔離存檔。
3. 選擇語言與模式後點擊 **啟動遊戲**。遊玩時點擊右側半透明按鈕 `≡` 可返回控制台。

## 存檔與翻譯

- **多格存檔**：在控制台「存檔」分頁可建立、切換、刪除或匯出多組存檔槽，亦可隨時開啟進度編輯器調整角色、資源與通關狀態。
- **社群翻譯**：控制台預設支援官方模式，也可切換至社群翻譯層並輸入或同步 [legeclox-translations](https://github.com/hot-YUser/legeclox-translations) 發布的 `.lctrans.gz` 檔案。

## 開發與文件

- 建置環境變數、雙平台打包與發版檢查請參閱 [docs/BUILD.md](docs/BUILD.md)。
- 安全邊界與漏洞回報方式請參閱 [SECURITY.md](SECURITY.md)。
