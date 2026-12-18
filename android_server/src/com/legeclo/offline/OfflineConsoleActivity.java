package com.legeclo.offline;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Typeface;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;
import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.InputStream;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class OfflineConsoleActivity extends Activity {
    private static final int REQ_IMPORT_SAVE = 6001;

    private final ExecutorService bg = Executors.newSingleThreadExecutor();
    private final Handler mainHandler = new Handler(Looper.getMainLooper());

    private int port;
    private M3Ui ui;
    private JSONObject statusJson = new JSONObject();
    private JSONObject cfgJson = new JSONObject();
    private JSONObject i18n = new JSONObject();
    private String loadedLocale = "";
    private boolean lastStoragePerm = false;
    private int currentTab = 0;
    private boolean pollingPacks = false;

    private FrameLayout contentHost;
    private LinearLayout navBar;
    private TextView titleView;

    // Live download progress widgets (updated in-place without rebuilding scroll view)
    private ProgressBar dlProgressBar;
    private TextView dlTitleTv;
    private TextView dlMetaTv;

    private final Runnable packPollTask = new Runnable() {
        @Override
        public void run() {
            if (!pollingPacks || isFinishing()) return;
            bg.execute(() -> {
                try {
                    JSONObject pk = CoreApiClient.getJson(port, "/console/api/packs/status");
                    mainHandler.post(() -> {
                        try {
                            statusJson.put("packs", pk);
                        } catch (Exception ignored) {
                        }
                        String st = pk.optString("state", "idle");
                        updateProgressWidgets(pk);
                        if ("downloading".equals(st) || "extracting".equals(st)) {
                            mainHandler.postDelayed(packPollTask, 1000);
                        } else {
                            pollingPacks = false;
                            refreshFromCore(false);
                        }
                    });
                } catch (Throwable ignored) {
                    if (pollingPacks && !isFinishing()) {
                        mainHandler.postDelayed(packPollTask, 1500);
                    }
                }
            });
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        port = OfflineConfig.resolvePort(this);
        ui = new M3Ui(this);
        lastStoragePerm = OfflineConfig.hasStorageAccess();
        OfflineBootstrap.startCoreService(this, false);

        Window win = getWindow();
        if (win != null) {
            win.setStatusBarColor(ui.surface);
            win.setNavigationBarColor(ui.surfaceContainer);
            if (Build.VERSION.SDK_INT >= 23) {
                View dec = win.getDecorView();
                dec.setSystemUiVisibility(dec.getSystemUiVisibility() | View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR);
            }
        }
        buildRoot();
        refreshFromCore(true);
    }

    @Override
    protected void onResume() {
        super.onResume();
        boolean curPerm = OfflineConfig.hasStorageAccess();
        boolean permChanged = (curPerm != lastStoragePerm);
        lastStoragePerm = curPerm;
        OfflineBootstrap.startCoreService(this, permChanged);
        refreshFromCore(permChanged);
    }

    @Override
    protected void onPause() {
        super.onPause();
        pollingPacks = false;
        mainHandler.removeCallbacks(packPollTask);
    }

    @Override
    protected void onDestroy() {
        pollingPacks = false;
        mainHandler.removeCallbacks(packPollTask);
        bg.shutdownNow();
        super.onDestroy();
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == REQ_IMPORT_SAVE && resultCode == RESULT_OK && data != null && data.getData() != null) {
            importSaveFromUri(data.getData());
        }
    }

    private String t(String key, String def) {
        return i18n != null ? i18n.optString(key, def) : def;
    }

    private void syncHookRuntime() {
        String lang = cfgJson.optString("language", OfflineConfig.detectSystemGameLang());
        boolean hideDots = cfgJson.optBoolean("hide_red_dots", true);
        NativeHook.syncConfig(lang, hideDots);
    }

    private void refreshFromCore(final boolean waitCore) {
        bg.execute(() -> {
            if (waitCore) {
                CoreApiClient.waitReady(port, 5000);
            }
            try {
                JSONObject st = CoreApiClient.getJson(port, "/console/api/status");
                JSONObject cfg = st.optJSONObject("config");
                if (cfg == null) cfg = new JSONObject();
                String clang = cfg.optString("console_lang", OfflineConfig.detectSystemConsoleLang());
                JSONObject loc = i18n;
                if (!clang.equals(loadedLocale) || loc == null || loc.length() == 0) {
                    try {
                        loc = CoreApiClient.getJson(port, "/console/api/locales?lang=" + URLEncoder.encode(clang, "UTF-8"));
                    } catch (Throwable ignored) {
                    }
                }
                final JSONObject fSt = st;
                final JSONObject fCfg = cfg;
                final JSONObject fLoc = loc;
                final String fClang = clang;
                mainHandler.post(() -> {
                    if (isFinishing()) return;
                    statusJson = fSt;
                    cfgJson = fCfg;
                    if (fLoc != null) {
                        i18n = fLoc;
                        loadedLocale = fClang;
                    }
                    if (titleView != null) {
                        titleView.setText(t("app_title", "Legend Clover X"));
                    }
                    renderTab(currentTab);
                    JSONObject pk = statusJson.optJSONObject("packs");
                    if (pk != null) {
                        String pst = pk.optString("state", "idle");
                        if (("downloading".equals(pst) || "extracting".equals(pst)) && !pollingPacks) {
                            pollingPacks = true;
                            mainHandler.postDelayed(packPollTask, 1000);
                        }
                    }
                });
            } catch (Throwable ignored) {
            }
        });
    }

    private void postConfig(JSONObject updated, boolean reloadLocale) {
        postConfig(updated, reloadLocale, false);
    }

    private void postConfig(JSONObject updated, boolean reloadLocale, boolean restartProcess) {
        final String payload = updated.toString();
        bg.execute(() -> {
            try {
                CoreApiClient.postJson(port, "/console/api/config", payload);
                if (reloadLocale) loadedLocale = "";
                mainHandler.post(() -> {
                    cfgJson = updated;
                    syncHookRuntime();
                    if (restartProcess) {
                        Intent relaunch = new Intent(this, OfflineConsoleActivity.class);
                        relaunch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
                        startActivity(relaunch);
                        finishAffinity();
                        android.os.Process.killProcess(android.os.Process.myPid());
                        return;
                    }
                    refreshFromCore(false);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Save failed", Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void openStoragePermissionSettings() {
        try {
            Intent it = new Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                    Uri.parse("package:" + getPackageName()));
            startActivity(it);
        } catch (Exception e) {
            try {
                startActivity(new Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION));
            } catch (Exception ignored) {
            }
        }
    }

    private void buildRoot() {
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(ui.surface);
        root.setFitsSystemWindows(true);

        LinearLayout topBar = new LinearLayout(this);
        topBar.setOrientation(LinearLayout.HORIZONTAL);
        topBar.setGravity(Gravity.CENTER_VERTICAL);
        topBar.setPadding(ui.dp(20), ui.dp(14), ui.dp(20), ui.dp(10));

        titleView = new TextView(this);
        titleView.setText(t("app_title", "Legend Clover X"));
        titleView.setTextColor(ui.onSurface);
        titleView.setTextSize(TypedValue.COMPLEX_UNIT_SP, 20);
        titleView.setTypeface(Typeface.DEFAULT_BOLD);
        titleView.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));

        TextView badge = new TextView(this);
        badge.setText("v6.0.0 · :" + port);
        badge.setTextColor(ui.onPrimaryContainer);
        badge.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        badge.setTypeface(Typeface.DEFAULT_BOLD);
        badge.setBackground(ui.roundedBg(ui.primaryContainer, 12));
        badge.setPadding(ui.dp(10), ui.dp(4), ui.dp(10), ui.dp(4));

        topBar.addView(titleView);
        topBar.addView(badge);
        root.addView(topBar);

        contentHost = new FrameLayout(this);
        contentHost.setLayoutParams(new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f));
        root.addView(contentHost);

        navBar = new LinearLayout(this);
        navBar.setOrientation(LinearLayout.HORIZONTAL);
        navBar.setBackgroundColor(ui.surfaceContainer);
        navBar.setPadding(ui.dp(8), ui.dp(8), ui.dp(8), ui.dp(10));
        root.addView(navBar);

        setContentView(root);
        renderTab(currentTab);
    }

    private void renderTab(int tab) {
        currentTab = tab;
        dlProgressBar = null;
        dlTitleTv = null;
        dlMetaTv = null;
        renderNavBar();
        contentHost.removeAllViews();

        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        body.setPadding(ui.dp(16), ui.dp(8), ui.dp(16), ui.dp(20));

        if (tab == 0) buildHomeTab(body);
        else if (tab == 1) buildOptionsTab(body);
        else if (tab == 2) buildSaveTab(body);
        else buildAssetsTab(body);

        scroll.addView(body);
        contentHost.addView(scroll);
    }

    private void renderNavBar() {
        navBar.removeAllViews();
        String[] labels = new String[] {
                t("tab_home", "首頁"),
                t("tab_options", "設定"),
                t("tab_save", "存檔"),
                t("tab_assets", "資源")
        };
        for (int i = 0; i < labels.length; i++) {
            final int idx = i;
            boolean active = (i == currentTab);
            TextView item = new TextView(this);
            item.setText(labels[i]);
            item.setGravity(Gravity.CENTER);
            item.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
            item.setTypeface(active ? Typeface.DEFAULT_BOLD : Typeface.DEFAULT);
            item.setTextColor(active ? ui.onPrimaryContainer : ui.onSurfaceVariant);
            item.setBackground(active ? ui.roundedBg(ui.primaryContainer, 18) : null);
            item.setPadding(ui.dp(8), ui.dp(10), ui.dp(8), ui.dp(10));
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
            lp.leftMargin = ui.dp(4);
            lp.rightMargin = ui.dp(4);
            item.setLayoutParams(lp);
            item.setOnClickListener(v -> renderTab(idx));
            navBar.addView(item);
        }
    }

    private void buildHomeTab(LinearLayout body) {
        boolean hasPerm = OfflineConfig.hasStorageAccess();
        boolean assetsReady = statusJson.optBoolean("assets_base", OfflineConfig.isBaseAssetsReady(this));
        JSONObject pk = statusJson.optJSONObject("packs");
        String dlState = pk != null ? pk.optString("state", "idle") : "idle";
        boolean busy = "downloading".equals(dlState) || "extracting".equals(dlState);

        if (!hasPerm) {
            LinearLayout warn = ui.card(this);
            warn.setBackground(ui.outlinedBg(0xFFFFF4E5, 0xFFE6A23C, 20));
            TextView wt = new TextView(this);
            wt.setText(t("perm_required_title", "需要共用儲存存取權限"));
            wt.setTextColor(0xFF7A4400);
            wt.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
            wt.setTypeface(Typeface.DEFAULT_BOLD);
            warn.addView(wt);

            Button pBtn = ui.filledButton(this, t("btn_grant_storage", "授予共用儲存存取權限"));
            LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            plp.topMargin = ui.dp(10);
            pBtn.setLayoutParams(plp);
            pBtn.setOnClickListener(v -> openStoragePermissionSettings());
            warn.addView(pBtn);
            body.addView(warn);
        } else if (busy && pk != null) {
            body.addView(buildProgressCard(pk));
        } else if (!assetsReady) {
            LinearLayout warn = ui.card(this);
            warn.setBackground(ui.outlinedBg(0xFFFFF4E5, 0xFFE6A23C, 20));
            TextView wt = new TextView(this);
            wt.setText(t("assets_missing_title", "未偵測到離線資源包"));
            wt.setTextColor(0xFF7A4400);
            wt.setTextSize(TypedValue.COMPLEX_UNIT_SP, 14);
            wt.setTypeface(Typeface.DEFAULT_BOLD);
            warn.addView(wt);

            if (pk != null && pk.optJSONArray("packs") != null && pk.optJSONArray("packs").length() > 0) {
                LinearLayout row = new LinearLayout(this);
                row.setOrientation(LinearLayout.HORIZONTAL);
                LinearLayout.LayoutParams rlp = new LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
                rlp.topMargin = ui.dp(10);
                row.setLayoutParams(rlp);

                Button reqBtn = ui.filledButton(this, "下載必裝包");
                LinearLayout.LayoutParams b1 = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
                b1.rightMargin = ui.dp(6);
                reqBtn.setLayoutParams(b1);
                reqBtn.setOnClickListener(v -> startPackDownload("required"));

                Button allBtn = ui.tonalButton(this, "下載全量");
                allBtn.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
                allBtn.setOnClickListener(v -> startPackDownload("all"));

                row.addView(reqBtn);
                row.addView(allBtn);
                warn.addView(row);
            } else {
                TextView wp = new TextView(this);
                wp.setText(OfflineConfig.resolveSharedRoot(this).getAbsolutePath());
                wp.setTextColor(ui.onSurfaceVariant);
                wp.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
                wp.setPadding(0, ui.dp(4), 0, 0);
                warn.addView(wp);
            }
            body.addView(warn);
        }

        int totalChars = statusJson.optInt("main_chars", 0) + statusJson.optInt("supp_chars", 0);
        int stories = statusJson.optInt("stories", 0);
        String curLang = cfgJson.optString("language", "ja");

        LinearLayout hero = ui.card(this);
        LinearLayout metrics = new LinearLayout(this);
        metrics.setOrientation(LinearLayout.HORIZONTAL);
        metrics.addView(metricTile(String.valueOf(totalChars), t("label_characters", "持有角色")));
        metrics.addView(metricTile(String.valueOf(stories), t("label_stories", "解鎖劇情")));
        metrics.addView(metricTile(curLang, t("section_language", "顯示語言")));
        hero.addView(metrics);

        Button launch = ui.filledButton(this, t("btn_launch", "啟動遊戲"));
        LinearLayout.LayoutParams llp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        llp.topMargin = ui.dp(14);
        launch.setLayoutParams(llp);
        launch.setOnClickListener(v -> launchGame());
        hero.addView(launch);
        body.addView(hero);

        LinearLayout langCard = ui.card(this);
        langCard.addView(ui.sectionTitle(this, t("section_language", "顯示語言")));
        LinearLayout langRow = new LinearLayout(this);
        langRow.setOrientation(LinearLayout.HORIZONTAL);
        String[][] langs = new String[][] {{"ja", "日本語"}, {"zh-TW", "繁體中文"}, {"en", "English"}};
        for (String[] pair : langs) {
            TextView c = ui.chip(this, pair[1], pair[0].equals(curLang));
            c.setOnClickListener(v -> {
                if (pair[0].equals(curLang)) return;
                try {
                    JSONObject nc = new JSONObject(cfgJson.toString());
                    nc.put("language", pair[0]);
                    postConfig(nc, false, NativeHook.isArmed());
                } catch (Exception ignored) {
                }
            });
            langRow.addView(c);
        }
        langCard.addView(langRow);
        body.addView(langCard);

        String curMode = cfgJson.optString("save_mode", "full_max");
        LinearLayout modeCard = ui.card(this);
        modeCard.addView(ui.sectionTitle(this, t("section_mode", "存檔模式")));
        LinearLayout modeRow = new LinearLayout(this);
        modeRow.setOrientation(LinearLayout.HORIZONTAL);
        String[][] modes = new String[][] {
                {"full_max", t("mode_full_max", "全解鎖")},
                {"fresh", t("mode_fresh", "從零開荒")}
        };
        for (String[] pair : modes) {
            TextView c = ui.chip(this, pair[1], pair[0].equals(curMode));
            c.setOnClickListener(v -> {
                if (!pair[0].equals(curMode)) {
                    confirmResetMode(pair[0], pair[1]);
                }
            });
            modeRow.addView(c);
        }
        modeCard.addView(modeRow);
        body.addView(modeCard);
    }

    private LinearLayout buildProgressCard(JSONObject pk) {
        LinearLayout card = ui.card(this);
        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);

        dlTitleTv = new TextView(this);
        dlTitleTv.setTextColor(ui.onSurface);
        dlTitleTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 14);
        dlTitleTv.setTypeface(Typeface.DEFAULT_BOLD);
        dlTitleTv.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));

        Button cancelBtn = ui.tonalButton(this, t("btn_cancel", "取消"));
        cancelBtn.setPadding(ui.dp(12), ui.dp(6), ui.dp(12), ui.dp(6));
        cancelBtn.setOnClickListener(v -> cancelPackDownload());

        top.addView(dlTitleTv);
        top.addView(cancelBtn);
        card.addView(top);

        dlProgressBar = new ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal);
        dlProgressBar.setMax(1000);
        LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, ui.dp(8));
        plp.topMargin = ui.dp(10);
        plp.bottomMargin = ui.dp(6);
        dlProgressBar.setLayoutParams(plp);
        card.addView(dlProgressBar);

        dlMetaTv = new TextView(this);
        dlMetaTv.setTextColor(ui.onSurfaceVariant);
        dlMetaTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        card.addView(dlMetaTv);

        updateProgressWidgets(pk);
        return card;
    }

    private void updateProgressWidgets(JSONObject pk) {
        if (dlProgressBar == null || dlTitleTv == null || dlMetaTv == null || pk == null) return;
        String st = pk.optString("state", "idle");
        String act = pk.optString("active_pack", "");
        int done = pk.optInt("completed_packs", 0);
        int queued = pk.optInt("queued_packs", 0);
        long dl = pk.optLong("downloaded_bytes", 0);
        long tot = pk.optLong("total_bytes", 0);
        long spd = pk.optLong("speed_bps", 0);

        int permille = tot > 0 ? (int) Math.min(1000, (dl * 1000L) / tot) : 0;
        dlProgressBar.setProgress(permille);
        String prefix = "extracting".equals(st) ? "解包中 " : "下載中 ";
        dlTitleTv.setText(prefix + act + " (" + done + "/" + queued + ")");
        String meta = fmtBytes(dl) + " / " + fmtBytes(tot) + String.format(Locale.US, " (%.1f%%)", permille / 10.0);
        if (spd > 0) meta += " · " + fmtBytes(spd) + "/s";
        dlMetaTv.setText(meta);
    }

    private LinearLayout metricTile(String value, String label) {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        box.setBackground(ui.roundedBg(ui.surface, 14));
        box.setPadding(ui.dp(8), ui.dp(10), ui.dp(8), ui.dp(10));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
        lp.rightMargin = ui.dp(8);
        box.setLayoutParams(lp);

        TextView v = new TextView(this);
        v.setText(value);
        v.setTextColor(ui.primary);
        v.setTextSize(TypedValue.COMPLEX_UNIT_SP, 18);
        v.setTypeface(Typeface.DEFAULT_BOLD);

        TextView l = new TextView(this);
        l.setText(label);
        l.setTextColor(ui.onSurfaceVariant);
        l.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);

        box.addView(v);
        box.addView(l);
        return box;
    }

    private void buildOptionsTab(LinearLayout body) {
        LinearLayout swCard = ui.card(this);
        swCard.addView(ui.sectionTitle(this, t("section_toggles", "離線功能")));
        addToggle(swCard, t("toggle_hide_red_dots", "隱藏紅點提示"), "hide_red_dots", true);
        swCard.addView(ui.divider(this));
        addToggle(swCard, t("toggle_all_gachas", "顯示全部卡池 (993池)"), "show_all_gachas", true);
        swCard.addView(ui.divider(this));
        addToggle(swCard, t("toggle_unlimited_stamina", "無限體力"), "unlimited_stamina", true);
        swCard.addView(ui.divider(this));
        addToggle(swCard, t("toggle_console_shortcut", "浮動控制台捷徑 (≡)"), "show_console_shortcut", false);
        swCard.addView(ui.divider(this));
        addToggle(swCard, "按需自動下載語音／影片", "auto_download", true);
        body.addView(swCard);

        String curClang = cfgJson.optString("console_lang", OfflineConfig.detectSystemConsoleLang());
        LinearLayout clCard = ui.card(this);
        clCard.addView(ui.sectionTitle(this, t("section_console_lang", "控制台語言")));
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        String[][] clangs = new String[][] {{"zh-TW", "繁中"}, {"ja", "日本語"}, {"en", "EN"}, {"zh-CN", "简中"}};
        for (String[] pair : clangs) {
            TextView c = ui.chip(this, pair[1], pair[0].equals(curClang));
            c.setOnClickListener(v -> {
                try {
                    JSONObject nc = new JSONObject(cfgJson.toString());
                    nc.put("console_lang", pair[0]);
                    postConfig(nc, true);
                } catch (Exception ignored) {
                }
            });
            row.addView(c);
        }
        clCard.addView(row);
        body.addView(clCard);
    }

    private void addToggle(LinearLayout parent, String label, String key, boolean defVal) {
        parent.addView(ui.switchRow(this, label, cfgJson.optBoolean(key, defVal), (b, ck) -> {
            try {
                JSONObject nc = new JSONObject(cfgJson.toString());
                nc.put(key, ck);
                postConfig(nc, false);
            } catch (Exception ignored) {
            }
        }));
    }

    private void buildSaveTab(LinearLayout body) {
        LinearLayout card = ui.card(this);
        card.addView(ui.sectionTitle(this, t("section_save_actions", "存檔管理")));

        TextView pathTv = new TextView(this);
        pathTv.setText(statusJson.optString("save_dir", OfflineConfig.resolveSaveDir(this).getAbsolutePath()));
        pathTv.setTextColor(ui.onSurfaceVariant);
        pathTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        card.addView(pathTv);

        Button expBtn = ui.tonalButton(this, t("btn_export_save", "匯出存檔"));
        LinearLayout.LayoutParams lp1 = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp1.topMargin = ui.dp(12);
        expBtn.setLayoutParams(lp1);
        expBtn.setOnClickListener(v -> exportSave());
        card.addView(expBtn);

        Button impBtn = ui.outlinedButton(this, t("btn_import_save", "匯入存檔 (.json)"), ui.primary);
        LinearLayout.LayoutParams lp2 = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp2.topMargin = ui.dp(8);
        impBtn.setLayoutParams(lp2);
        impBtn.setOnClickListener(v -> pickOrImportSave());
        card.addView(impBtn);

        Button rstFull = ui.outlinedButton(this, t("btn_reset_full", "重置為全解鎖"), ui.error);
        LinearLayout.LayoutParams lp3 = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp3.topMargin = ui.dp(14);
        rstFull.setLayoutParams(lp3);
        rstFull.setOnClickListener(v -> confirmResetMode("full_max", t("mode_full_max", "全解鎖")));
        card.addView(rstFull);

        Button rstFresh = ui.outlinedButton(this, t("btn_reset_fresh", "重置為從零開荒"), ui.error);
        LinearLayout.LayoutParams lp4 = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp4.topMargin = ui.dp(8);
        rstFresh.setLayoutParams(lp4);
        rstFresh.setOnClickListener(v -> confirmResetMode("fresh", t("mode_fresh", "從零開荒")));
        card.addView(rstFresh);

        body.addView(card);
    }

    private void buildAssetsTab(LinearLayout body) {
        File root = OfflineConfig.resolveSharedRoot(this);
        LinearLayout card = ui.card(this);
        card.addView(ui.sectionTitle(this, t("label_storage_path", "儲存路徑")));
        addInfoRow(card, "Package", getPackageName());
        addInfoRow(card, "Core API", "http://127.0.0.1:" + port + " (Go :core)");
        addInfoRow(card, "Save Dir", statusJson.optString("save_dir", OfflineConfig.resolveSaveDir(this).getAbsolutePath()));
        addInfoRow(card, "Assets Root", statusJson.optString("assets_root", root.getAbsolutePath()));
        addInfoRow(card, "Base Ready", statusJson.optBoolean("assets_base", false) ? "Ready" : "Missing");
        addInfoRow(card, "TW Overlay", statusJson.optBoolean("overlay_tw", false) ? "Ready" : "Missing");
        addInfoRow(card, "EN Overlay", statusJson.optBoolean("overlay_en", false) ? "Ready" : "Missing");
        if (!OfflineConfig.hasStorageAccess()) {
            Button permBtn = ui.tonalButton(this, t("btn_grant_storage", "授予共用儲存存取權限"));
            LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
            plp.topMargin = ui.dp(10);
            permBtn.setLayoutParams(plp);
            permBtn.setOnClickListener(v -> openStoragePermissionSettings());
            card.addView(permBtn);
        }
        body.addView(card);

        JSONObject pk = statusJson.optJSONObject("packs");
        if (pk != null) {
            String dlState = pk.optString("state", "idle");
            if ("downloading".equals(dlState) || "extracting".equals(dlState)) {
                body.addView(buildProgressCard(pk));
            }
            JSONArray packs = pk.optJSONArray("packs");
            if (packs != null && packs.length() > 0) {
                LinearLayout pCard = ui.card(this);
                pCard.addView(ui.sectionTitle(this, ".lcpack 資源分包"));
                LinearLayout btnRow = new LinearLayout(this);
                btnRow.setOrientation(LinearLayout.HORIZONTAL);
                Button bReq = ui.tonalButton(this, "下載必裝");
                LinearLayout.LayoutParams lp1 = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
                lp1.rightMargin = ui.dp(6);
                bReq.setLayoutParams(lp1);
                bReq.setOnClickListener(v -> startPackDownload("required"));
                Button bAll = ui.tonalButton(this, "下載全量");
                bAll.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
                bAll.setOnClickListener(v -> startPackDownload("all"));
                btnRow.addView(bReq);
                btnRow.addView(bAll);
                pCard.addView(btnRow);

                for (int i = 0; i < packs.length(); i++) {
                    JSONObject it = packs.optJSONObject(i);
                    if (it == null) continue;
                    String id = it.optString("id");
                    String st = it.optBoolean("installed", false) ? "已就緒" : it.optString("scope", "optional");
                    addInfoRow(pCard, id, fmtBytes(it.optLong("size", 0)) + " · " + st);
                }
                body.addView(pCard);
            }
        }

        LinearLayout logCard = ui.card(this);
        logCard.addView(ui.sectionTitle(this, "API Logs"));
        JSONArray logs = statusJson.optJSONArray("logs");
        StringBuilder sb = new StringBuilder();
        if (logs != null) {
            int start = Math.max(0, logs.length() - 15);
            for (int i = logs.length() - 1; i >= start; i--) {
                JSONObject e = logs.optJSONObject(i);
                if (e != null) {
                    sb.append(e.optString("time")).append(' ')
                      .append(e.optString("method")).append(' ')
                      .append(e.optString("path")).append(" [")
                      .append(e.optInt("status")).append("]\n");
                }
            }
        }
        TextView logTv = new TextView(this);
        logTv.setText(sb.length() == 0 ? "-" : sb.toString().trim());
        logTv.setTextColor(ui.onSurfaceVariant);
        logTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
        logTv.setTypeface(Typeface.MONOSPACE);
        logCard.addView(logTv);
        body.addView(logCard);
    }

    private void startPackDownload(String scope) {
        if (!OfflineConfig.hasStorageAccess()) {
            openStoragePermissionSettings();
            return;
        }
        bg.execute(() -> {
            try {
                CoreApiClient.postJson(port, "/console/api/packs/download", "{\"scope\":\"" + scope + "\"}");
                mainHandler.post(() -> {
                    pollingPacks = true;
                    refreshFromCore(false);
                    mainHandler.postDelayed(packPollTask, 1000);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Download error: " + e.getMessage(), Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void cancelPackDownload() {
        bg.execute(() -> {
            try {
                CoreApiClient.postJson(port, "/console/api/packs/cancel", "{}");
            } catch (Throwable ignored) {
            }
            mainHandler.post(() -> {
                pollingPacks = false;
                refreshFromCore(false);
            });
        });
    }

    private void addInfoRow(LinearLayout parent, String k, String v) {
        LinearLayout r = new LinearLayout(this);
        r.setOrientation(LinearLayout.HORIZONTAL);
        r.setPadding(0, ui.dp(4), 0, ui.dp(4));
        TextView kt = new TextView(this);
        kt.setText(k);
        kt.setTextColor(ui.onSurfaceVariant);
        kt.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        kt.setLayoutParams(new LinearLayout.LayoutParams(ui.dp(120), LinearLayout.LayoutParams.WRAP_CONTENT));
        TextView vt = new TextView(this);
        vt.setText(v);
        vt.setTextColor(ui.onSurface);
        vt.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        r.addView(kt);
        r.addView(vt);
        parent.addView(r);
    }

    private static String fmtBytes(long n) {
        if (n <= 0) return "0 B";
        if (n >= 1_000_000_000L) return String.format(Locale.US, "%.2f GB", n / 1e9);
        if (n >= 1_000_000L) return String.format(Locale.US, "%.1f MB", n / 1e6);
        return String.format(Locale.US, "%.0f KB", n / 1e3);
    }

    private void confirmResetMode(String mode, String label) {
        new AlertDialog.Builder(this)
                .setTitle(label)
                .setMessage(t("confirm_reset", "切換存檔模式將覆寫目前離線存檔，確定繼續？"))
                .setPositiveButton("OK", (d, w) -> bg.execute(() -> {
                    try {
                        CoreApiClient.postJson(port, "/console/api/save/reset", "{\"mode\":\"" + mode + "\"}");
                        mainHandler.post(() -> {
                            Toast.makeText(this, label, Toast.LENGTH_SHORT).show();
                            refreshFromCore(false);
                        });
                    } catch (Throwable e) {
                        mainHandler.post(() -> Toast.makeText(this, "Reset failed", Toast.LENGTH_SHORT).show());
                    }
                }))
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void exportSave() {
        bg.execute(() -> {
            try {
                byte[] data = CoreApiClient.getBytes(port, "/console/api/save/export", 15000);
                String ts = new SimpleDateFormat("yyyyMMdd_HHmmss", Locale.US).format(new Date());
                File out = new File(OfflineConfig.resolveSaveDir(this), "export_" + ts + ".json");
                OfflineConfig.writeAtomic(out, data);
                mainHandler.post(() -> Toast.makeText(this, out.getName(), Toast.LENGTH_SHORT).show());
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Export failed", Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void pickOrImportSave() {
        try {
            Intent it = new Intent(Intent.ACTION_OPEN_DOCUMENT);
            it.addCategory(Intent.CATEGORY_OPENABLE);
            it.setType("*/*");
            it.putExtra(Intent.EXTRA_MIME_TYPES, new String[]{"application/json", "text/plain", "application/octet-stream"});
            startActivityForResult(it, REQ_IMPORT_SAVE);
        } catch (Exception e) {
            importFallbackFile();
        }
    }

    private void importSaveFromUri(Uri uri) {
        bg.execute(() -> {
            try {
                InputStream is = getContentResolver().openInputStream(uri);
                if (is == null) throw new Exception("null stream");
                ByteArrayOutputStream bos = new ByteArrayOutputStream();
                try {
                    byte[] buf = new byte[16384];
                    int n;
                    while ((n = is.read(buf)) > 0) bos.write(buf, 0, n);
                } finally {
                    is.close();
                }
                CoreApiClient.postBytes(port, "/console/api/save/import", bos.toByteArray());
                mainHandler.post(() -> {
                    Toast.makeText(this, t("msg_import_ok", "已匯入"), Toast.LENGTH_SHORT).show();
                    refreshFromCore(false);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, t("msg_import_err", "匯入失敗"), Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void importFallbackFile() {
        bg.execute(() -> {
            try {
                File f = new File(OfflineConfig.resolveSaveDir(this), "import.json");
                if (!f.exists()) {
                    mainHandler.post(() -> Toast.makeText(this, "import.json not found", Toast.LENGTH_SHORT).show());
                    return;
                }
                CoreApiClient.postBytes(port, "/console/api/save/import", OfflineConfig.readBytes(f));
                mainHandler.post(() -> {
                    Toast.makeText(this, t("msg_import_ok", "已匯入"), Toast.LENGTH_SHORT).show();
                    refreshFromCore(false);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, t("msg_import_err", "匯入失敗"), Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void launchGame() {
        if (!OfflineConfig.hasStorageAccess()) {
            new AlertDialog.Builder(this)
                    .setTitle(t("perm_required_title", "需要共用儲存存取權限"))
                    .setMessage(t("perm_required_msg", "請先開啟「所有檔案存取權」以讀取離線資源包。"))
                    .setPositiveButton(t("btn_grant_storage", "前往授權"), (d, w) -> openStoragePermissionSettings())
                    .setNegativeButton(t("btn_cancel", "取消"), null)
                    .show();
            return;
        }
        if (!statusJson.optBoolean("assets_base", OfflineConfig.isBaseAssetsReady(this))) {
            new AlertDialog.Builder(this)
                    .setTitle(t("assets_missing_title", "未偵測到離線資源"))
                    .setMessage(OfflineConfig.resolveSharedRoot(this).getAbsolutePath())
                    .setPositiveButton("OK", null)
                    .show();
            return;
        }
        try {
            OfflineBootstrap.seedRootManifest(this, OfflineConfig.resolveSharedRoot(this));
            Class<?> unityCls = Class.forName("com.unity3d.player.UnityPlayerActivity");
            Intent it = new Intent(this, unityCls);
            startActivity(it);
        } catch (Throwable t) {
            Toast.makeText(this, "Launch failed: " + t.getMessage(), Toast.LENGTH_LONG).show();
        }
    }
}
