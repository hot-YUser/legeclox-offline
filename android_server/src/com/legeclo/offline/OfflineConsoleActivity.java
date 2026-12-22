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
import android.text.Editable;
import android.text.TextWatcher;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.widget.ArrayAdapter;
import android.widget.BaseAdapter;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.Spinner;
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
import java.util.ArrayList;
import java.util.Date;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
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
    private String pendingImportSlotId = "";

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
        OfflineBootstrap.bindCoreService(this, false);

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
        OfflineBootstrap.bindCoreService(this, permChanged);
        refreshFromCore(true);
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
                OfflineBootstrap.ensureCoreReady(this, 3000);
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

        LinearLayout slotCard = ui.card(this);
        slotCard.addView(ui.sectionTitle(this, t("section_slots", "多格存檔")));
        HorizontalScrollView hsv = new HorizontalScrollView(this);
        hsv.setHorizontalScrollBarEnabled(false);
        LinearLayout slotRow = new LinearLayout(this);
        slotRow.setOrientation(LinearLayout.HORIZONTAL);
        JSONArray slots = statusJson.optJSONArray("slots");
        if (slots != null) {
            for (int i = 0; i < slots.length(); i++) {
                JSONObject sm = slots.optJSONObject(i);
                if (sm == null) continue;
                final String sid = sm.optString("id");
                final boolean isAct = sm.optBoolean("active", false);
                String modeShort = "fresh".equals(sm.optString("mode"))
                        ? t("mode_fresh", "從零開荒") : t("mode_full_max", "全解鎖");
                TextView c = buildWrapChip(sm.optString("name", sid) + " · " + modeShort, isAct);
                c.setOnClickListener(v -> {
                    if (!isAct) selectSlot(sid);
                });
                slotRow.addView(c);
            }
        }
        TextView addChip = buildWrapChip("+", false);
        addChip.setOnClickListener(v -> showCreateSlotDialog());
        slotRow.addView(addChip);
        hsv.addView(slotRow);
        slotCard.addView(hsv);
        body.addView(slotCard);
    }

    private TextView buildWrapChip(String label, boolean selected) {
        TextView tv = new TextView(this);
        tv.setText(label);
        tv.setGravity(Gravity.CENTER);
        tv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
        tv.setTypeface(selected ? Typeface.DEFAULT_BOLD : Typeface.DEFAULT);
        tv.setTextColor(selected ? ui.onPrimaryContainer : ui.onSurfaceVariant);
        tv.setBackground(selected
                ? ui.roundedBg(ui.primaryContainer, 16)
                : ui.outlinedBg(android.graphics.Color.TRANSPARENT, ui.outlineVariant, 16));
        tv.setPadding(ui.dp(14), ui.dp(8), ui.dp(14), ui.dp(8));
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.rightMargin = ui.dp(8);
        tv.setLayoutParams(lp);
        return tv;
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
        addToggle(swCard, t("toggle_all_gachas", "顯示全部卡池"), "show_all_gachas", true);
        swCard.addView(ui.divider(this));
        addToggle(swCard, t("toggle_unlimited_stamina", "無限體力"), "unlimited_stamina", true);
        swCard.addView(ui.divider(this));
        addToggle(swCard, t("toggle_console_shortcut", "浮動控制台捷徑 (≡)"), "show_console_shortcut", false);
        swCard.addView(ui.divider(this));
        addToggle(swCard, t("toggle_auto_download", "按需自動下載語音／影片"), "auto_download", true);
        body.addView(swCard);

        body.addView(buildGachaNavigatorCard());

        LinearLayout netCard = ui.card(this);
        netCard.addView(ui.sectionTitle(this, t("section_network", "私服連線")));
        String curSocialUrl = cfgJson.optString("social_server_url", "").trim();
        LinearLayout netRow = new LinearLayout(this);
        netRow.setOrientation(LinearLayout.HORIZONTAL);
        netRow.setGravity(Gravity.CENTER_VERTICAL);
        netRow.setPadding(0, ui.dp(4), 0, ui.dp(4));

        LinearLayout netCol = new LinearLayout(this);
        netCol.setOrientation(LinearLayout.VERTICAL);
        netCol.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        TextView netLbl = new TextView(this);
        netLbl.setText(t("label_private_server", "社群伺服器位址"));
        netLbl.setTextColor(ui.onSurface);
        netLbl.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
        TextView netVal = new TextView(this);
        netVal.setText(curSocialUrl.isEmpty() ? t("hint_private_server_empty", "留空即為純離線") : curSocialUrl);
        netVal.setTextColor(curSocialUrl.isEmpty() ? ui.onSurfaceVariant : ui.primary);
        netVal.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        netCol.addView(netLbl);
        netCol.addView(netVal);
        netRow.addView(netCol);
        netRow.setOnClickListener(v -> showPrivateServerDialog(curSocialUrl));
        netCard.addView(netRow);
        body.addView(netCard);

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

    private LinearLayout buildGachaNavigatorCard() {
        LinearLayout card = ui.card(this);
        card.addView(ui.sectionTitle(this, t("section_gacha_finder", "轉蛋卡池導航與置頂")));

        String curCat = cfgJson.optString("gacha_filter_category", "");
        String curVer = cfgJson.optString("gacha_filter_version", "");
        String curSort = cfgJson.optString("gacha_sort", "default");
        String curQ = cfgJson.optString("gacha_filter_query", "");
        String curJump = cfgJson.optString("gacha_jump_target_id", "");
        JSONArray pins = cfgJson.optJSONArray("gacha_pinned_ids");
        int pinCnt = pins != null ? pins.length() : 0;

        List<String> parts = new ArrayList<>();
        parts.add(curCat.isEmpty() ? t("gacha_cat_all", "全部") : gachaCatDisplay(curCat));
        parts.add(curVer.isEmpty() ? t("gacha_ver_all", "全部版本") : ("v" + curVer));
        parts.add(gachaSortDisplay(curSort));
        if (!curQ.isEmpty()) parts.add("\"" + curQ + "\"");
        if (pinCnt > 0) parts.add("★" + pinCnt);
        if (!curJump.isEmpty()) parts.add("→ " + curJump);

        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < parts.size(); i++) {
            if (i > 0) sb.append(" · ");
            sb.append(parts.get(i));
        }

        TextView sumTv = new TextView(this);
        sumTv.setText(sb.toString());
        sumTv.setTextColor(ui.onSurfaceVariant);
        sumTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
        sumTv.setPadding(0, 0, 0, ui.dp(10));
        card.addView(sumTv);

        LinearLayout btnRow = new LinearLayout(this);
        btnRow.setOrientation(LinearLayout.HORIZONTAL);

        Button filterBtn = ui.tonalButton(this, t("gacha_btn_filter_settings", "篩選與版本／排序"));
        LinearLayout.LayoutParams lp1 = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
        lp1.rightMargin = ui.dp(8);
        filterBtn.setLayoutParams(lp1);
        filterBtn.setOnClickListener(v -> openGachaDialog(false));

        Button searchBtn = ui.filledButton(this, t("gacha_btn_search_pin", "搜尋卡池與置頂"));
        searchBtn.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
        searchBtn.setOnClickListener(v -> openGachaDialog(true));

        btnRow.addView(filterBtn);
        btnRow.addView(searchBtn);
        card.addView(btnRow);
        return card;
    }

    private String gachaCatDisplay(String code) {
        if ("free".equals(code)) return t("gacha_cat_free", "免費");
        if ("npick".equals(code)) return t("gacha_cat_npick", "新角");
        if ("select".equals(code)) return t("gacha_cat_select", "自選");
        if ("pick".equals(code)) return t("gacha_cat_pick", "復刻");
        if ("step".equals(code)) return t("gacha_cat_step", "STEP");
        if ("ticket".equals(code)) return t("gacha_cat_ticket", "票券");
        if ("sp".equals(code)) return t("gacha_cat_sp", "特殊");
        return t("gacha_cat_all", "全部");
    }

    private String gachaSortDisplay(String code) {
        if ("newest".equals(code)) return t("gacha_sort_newest", "最新版本優先");
        if ("oldest".equals(code)) return t("gacha_sort_oldest", "最舊版本優先");
        if ("pinned".equals(code)) return t("gacha_sort_pinned", "僅看置頂");
        return t("gacha_sort_default", "預設順序");
    }

    private void openGachaDialog(final boolean searchMode) {
        bg.execute(() -> {
            try {
                JSONObject cat = CoreApiClient.getJson(port, "/console/api/gacha/catalog");
                mainHandler.post(() -> {
                    if (isFinishing()) return;
                    if (searchMode) showGachaSearchAndPinDialog(cat);
                    else showGachaFilterVersionDialog(cat);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Failed to load gacha catalog", Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void showGachaFilterVersionDialog(final JSONObject catalog) {
        JSONObject prefs = catalog.optJSONObject("prefs");
        if (prefs == null) prefs = new JSONObject();
        final String[] catCodes = new String[]{"", "free", "npick", "select", "pick", "step", "ticket", "sp"};
        String[] catLabels = new String[catCodes.length];
        int catSel = 0;
        String curCat = prefs.optString("cat", "");
        for (int i = 0; i < catCodes.length; i++) {
            catLabels[i] = gachaCatDisplay(catCodes[i]);
            if (catCodes[i].equals(curCat)) catSel = i;
        }

        final List<String> verCodes = new ArrayList<>();
        final List<String> verLabels = new ArrayList<>();
        verCodes.add("");
        verLabels.add(t("gacha_ver_all", "全部版本") + " (" + catalog.optInt("total_all", 0) + ")");
        for (int mj = 4; mj >= 1; mj--) {
            verCodes.add(mj + ".x");
            verLabels.add("v" + mj + ".x");
        }
        JSONArray vers = catalog.optJSONArray("versions");
        if (vers != null) {
            for (int i = 0; i < vers.length(); i++) {
                JSONObject ve = vers.optJSONObject(i);
                if (ve == null) continue;
                String v = ve.optString("v", "");
                int c = ve.optInt("c", 0);
                if (!v.isEmpty()) {
                    verCodes.add(v);
                    verLabels.add("v" + v + " (" + c + ")");
                }
            }
        }
        String curVer = prefs.optString("ver", "");
        int verSel = Math.max(0, verCodes.indexOf(curVer));

        final String[] sortCodes = new String[]{"default", "newest", "oldest", "pinned"};
        String[] sortLabels = new String[sortCodes.length];
        int sortSel = 0;
        String curSort = prefs.optString("sort", "default");
        for (int i = 0; i < sortCodes.length; i++) {
            sortLabels[i] = gachaSortDisplay(sortCodes[i]);
            if (sortCodes[i].equals(curSort)) sortSel = i;
        }

        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setPadding(ui.dp(20), ui.dp(12), ui.dp(20), ui.dp(8));

        Spinner spCat = new Spinner(this);
        spCat.setAdapter(new ArrayAdapter<>(this, android.R.layout.simple_spinner_dropdown_item, catLabels));
        spCat.setSelection(catSel);
        box.addView(spCat);

        Spinner spVer = new Spinner(this);
        spVer.setAdapter(new ArrayAdapter<>(this, android.R.layout.simple_spinner_dropdown_item, verLabels));
        spVer.setSelection(verSel);
        box.addView(spVer);

        Spinner spSort = new Spinner(this);
        spSort.setAdapter(new ArrayAdapter<>(this, android.R.layout.simple_spinner_dropdown_item, sortLabels));
        spSort.setSelection(sortSel);
        box.addView(spSort);

        new AlertDialog.Builder(this)
                .setTitle(t("gacha_btn_filter_settings", "篩選與版本／排序"))
                .setView(box)
                .setPositiveButton(t("btn_apply", "套用"), (d, w) -> {
                    try {
                        JSONObject req = new JSONObject();
                        req.put("cat", catCodes[spCat.getSelectedItemPosition()]);
                        req.put("ver", verCodes.get(spVer.getSelectedItemPosition()));
                        req.put("sort", sortCodes[spSort.getSelectedItemPosition()]);
                        postGachaPrefs(req, t("gacha_msg_applied", "已同步至遊戲轉蛋列表"));
                    } catch (Exception ignored) {
                    }
                })
                .setNeutralButton(t("gacha_btn_reset", "重設篩選"), (d, w) -> {
                    try {
                        JSONObject req = new JSONObject();
                        req.put("reset", true);
                        req.put("jump_target_id", "");
                        postGachaPrefs(req, t("gacha_msg_reset", "已重設轉蛋篩選（保留置頂）"));
                    } catch (Exception ignored) {
                    }
                })
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void showGachaSearchAndPinDialog(final JSONObject catalog) {
        final String lang = catalog.optString("lang", "ja");
        final JSONObject chars = catalog.optJSONObject("chars");
        final JSONArray poolsArr = catalog.optJSONArray("pools");
        final JSONObject prefs = catalog.optJSONObject("prefs");
        final List<String> pinnedList = new ArrayList<>();
        final Set<String> pinnedSet = new HashSet<>();
        if (prefs != null && prefs.optJSONArray("pinned_ids") != null) {
            JSONArray pa = prefs.optJSONArray("pinned_ids");
            for (int i = 0; i < pa.length(); i++) {
                String id = pa.optString(i, "");
                if (!id.isEmpty() && pinnedSet.add(id)) pinnedList.add(id);
            }
        }

        final List<JSONObject> allPools = new ArrayList<>();
        final List<String> allBlobs = new ArrayList<>();
        if (poolsArr != null) {
            for (int i = 0; i < poolsArr.length(); i++) {
                JSONObject p = poolsArr.optJSONObject(i);
                if (p == null) continue;
                allPools.add(p);
                StringBuilder b = new StringBuilder();
                b.append(p.optString("id")).append(' ')
                 .append(p.optString("version")).append(' ')
                 .append(p.optString("start_date")).append(' ')
                 .append(p.optString("cat")).append(' ')
                 .append(p.optString("name_ja")).append(' ')
                 .append(p.optString("name_tw")).append(' ')
                 .append(p.optString("name_en"));
                JSONArray cids = p.optJSONArray("char_ids");
                if (cids != null && chars != null) {
                    for (int k = 0; k < cids.length(); k++) {
                        JSONObject cn = chars.optJSONObject(cids.optString(k, ""));
                        if (cn != null) {
                            b.append(' ').append(cn.optString("ja"))
                             .append(' ').append(cn.optString("tw"))
                             .append(' ').append(cn.optString("en"));
                        }
                    }
                }
                allBlobs.add(b.toString().toLowerCase(Locale.ROOT));
            }
        }

        final List<JSONObject> shown = new ArrayList<>();
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setPadding(ui.dp(16), ui.dp(10), ui.dp(16), ui.dp(4));

        final EditText searchEt = new EditText(this);
        searchEt.setSingleLine(true);
        searchEt.setHint(t("gacha_search_placeholder", "搜尋池名、角色名、版號 (4.3.0)..."));
        root.addView(searchEt);

        final ListView lv = new ListView(this);
        lv.setLayoutParams(new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, ui.dp(360)));
        root.addView(lv);

        final AlertDialog[] dlgRef = new AlertDialog[1];
        final BaseAdapter adapter = new BaseAdapter() {
            @Override public int getCount() { return shown.size(); }
            @Override public Object getItem(int pos) { return shown.get(pos); }
            @Override public long getItemId(int pos) { return pos; }
            @Override
            public View getView(int pos, View convertView, ViewGroup parent) {
                LinearLayout row = new LinearLayout(OfflineConsoleActivity.this);
                row.setOrientation(LinearLayout.HORIZONTAL);
                row.setGravity(Gravity.CENTER_VERTICAL);
                row.setPadding(ui.dp(6), ui.dp(8), ui.dp(6), ui.dp(8));

                final JSONObject p = shown.get(pos);
                final String pid = p.optString("id");
                String nm = "zh-TW".equals(lang) ? p.optString("name_tw")
                        : ("en".equals(lang) ? p.optString("name_en") : p.optString("name_ja"));
                if (nm.isEmpty()) nm = p.optString("name_ja", pid);
                String ver = p.optString("version", "");

                LinearLayout col = new LinearLayout(OfflineConsoleActivity.this);
                col.setOrientation(LinearLayout.VERTICAL);
                col.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
                TextView tv1 = new TextView(OfflineConsoleActivity.this);
                tv1.setText("[v" + ver + "] " + nm);
                tv1.setTextColor(ui.onSurface);
                tv1.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
                tv1.setMaxLines(1);
                TextView tv2 = new TextView(OfflineConsoleActivity.this);
                tv2.setText(pid);
                tv2.setTextColor(ui.onSurfaceVariant);
                tv2.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
                col.addView(tv1);
                col.addView(tv2);
                col.setOnClickListener(v -> {
                    try {
                        JSONObject req = new JSONObject();
                        req.put("jump_target_id", pid);
                        postGachaPrefs(req, t("gacha_msg_jump_set", "已設定：下次進轉蛋頁將自動跳轉"));
                        if (dlgRef[0] != null) dlgRef[0].dismiss();
                    } catch (Exception ignored) {
                    }
                });

                boolean isPinned = pinnedSet.contains(pid);
                TextView star = new TextView(OfflineConsoleActivity.this);
                star.setText(isPinned ? "★" : "☆");
                star.setTextSize(TypedValue.COMPLEX_UNIT_SP, 20);
                star.setTextColor(isPinned ? 0xFFB45309 : ui.onSurfaceVariant);
                star.setPadding(ui.dp(12), ui.dp(4), ui.dp(8), ui.dp(4));
                star.setOnClickListener(v -> {
                    if (pinnedSet.contains(pid)) {
                        pinnedSet.remove(pid);
                        pinnedList.remove(pid);
                    } else {
                        pinnedSet.add(pid);
                        pinnedList.add(pid);
                    }
                    try {
                        JSONObject req = new JSONObject();
                        req.put("pinned_ids", new JSONArray(pinnedList));
                        postGachaPrefs(req, t("msg_saved", "已儲存"));
                    } catch (Exception ignored) {
                    }
                    notifyDataSetChanged();
                });

                row.addView(col);
                row.addView(star);
                return row;
            }
        };
        lv.setAdapter(adapter);

        final Runnable refilter = () -> {
            shown.clear();
            String q = searchEt.getText().toString().trim().toLowerCase(Locale.ROOT);
            String[] toks = q.isEmpty() ? new String[0] : q.split("\\s+");
            for (int i = 0; i < allPools.size(); i++) {
                JSONObject p = allPools.get(i);
                String blob = allBlobs.get(i);
                boolean ok = true;
                for (String tok : toks) {
                    String vt = tok.startsWith("v") ? tok.substring(1) : tok;
                    if (vt.matches("\\d+\\.\\d+\\.\\d+")) {
                        if (!vt.equals(p.optString("version"))) { ok = false; break; }
                    } else if (vt.matches("[1-4]\\.x")) {
                        if (p.optInt("major", 0) != (vt.charAt(0) - '0')) { ok = false; break; }
                    } else if (!blob.contains(tok)) {
                        ok = false; break;
                    }
                }
                if (ok) shown.add(p);
                if (shown.size() >= 120) break;
            }
            adapter.notifyDataSetChanged();
        };
        refilter.run();
        searchEt.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) { refilter.run(); }
            @Override public void afterTextChanged(Editable s) {}
        });

        dlgRef[0] = new AlertDialog.Builder(this)
                .setTitle(t("gacha_btn_search_pin", "搜尋卡池與置頂"))
                .setView(root)
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void postGachaPrefs(final JSONObject req, final String toastMsg) {
        final String payload = req.toString();
        bg.execute(() -> {
            try {
                CoreApiClient.postJson(port, "/console/api/gacha/prefs", payload);
                mainHandler.post(() -> {
                    Toast.makeText(this, toastMsg, Toast.LENGTH_SHORT).show();
                    refreshFromCore(false);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Update failed", Toast.LENGTH_SHORT).show());
            }
        });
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
        Button newBtn = ui.filledButton(this, t("btn_new_slot", "+ 新增存檔"));
        LinearLayout.LayoutParams nlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        nlp.bottomMargin = ui.dp(12);
        newBtn.setLayoutParams(nlp);
        newBtn.setOnClickListener(v -> showCreateSlotDialog());
        body.addView(newBtn);

        JSONArray slots = statusJson.optJSONArray("slots");
        int slotCount = slots != null ? slots.length() : 0;
        if (slots != null) {
            for (int i = 0; i < slotCount; i++) {
                JSONObject sm = slots.optJSONObject(i);
                if (sm == null) continue;
                final String sid = sm.optString("id");
                final String sname = sm.optString("name", sid);
                final String smode = sm.optString("mode", "full_max");
                final boolean isAct = sm.optBoolean("active", false);
                final String pname = sm.optString("player_name", "隊長");
                final int rank = sm.optInt("rank", 1);
                final int chars = sm.optInt("main_chars", 0) + sm.optInt("supp_chars", 0);

                LinearLayout card = ui.card(this);
                if (isAct) {
                    card.setBackground(ui.outlinedBg(ui.surfaceContainer, ui.primary, 20));
                }

                LinearLayout hdr = new LinearLayout(this);
                hdr.setOrientation(LinearLayout.HORIZONTAL);
                hdr.setGravity(Gravity.CENTER_VERTICAL);

                TextView nameTv = new TextView(this);
                nameTv.setText(sname);
                nameTv.setTextColor(ui.onSurface);
                nameTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 16);
                nameTv.setTypeface(Typeface.DEFAULT_BOLD);
                nameTv.setLayoutParams(new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f));
                hdr.addView(nameTv);

                String modeText = "fresh".equals(smode)
                        ? t("mode_fresh", "從零開荒") : t("mode_full_max", "全解鎖");
                TextView modeBadge = new TextView(this);
                modeBadge.setText(modeText);
                modeBadge.setTextColor(isAct ? ui.onPrimaryContainer : ui.onSurfaceVariant);
                modeBadge.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
                modeBadge.setTypeface(Typeface.DEFAULT_BOLD);
                modeBadge.setBackground(ui.roundedBg(isAct ? ui.primaryContainer : ui.surfaceContainerHigh, 10));
                modeBadge.setPadding(ui.dp(8), ui.dp(3), ui.dp(8), ui.dp(3));
                hdr.addView(modeBadge);

                if (isAct) {
                    TextView actBadge = new TextView(this);
                    actBadge.setText(t("slot_active", "使用中"));
                    actBadge.setTextColor(ui.onPrimary);
                    actBadge.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
                    actBadge.setTypeface(Typeface.DEFAULT_BOLD);
                    actBadge.setBackground(ui.roundedBg(ui.primary, 10));
                    actBadge.setPadding(ui.dp(8), ui.dp(3), ui.dp(8), ui.dp(3));
                    LinearLayout.LayoutParams alp = new LinearLayout.LayoutParams(
                            LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
                    alp.leftMargin = ui.dp(6);
                    actBadge.setLayoutParams(alp);
                    hdr.addView(actBadge);
                }
                card.addView(hdr);

                TextView metaTv = new TextView(this);
                metaTv.setText(pname + " · Rank " + rank + " · " + chars + " " + t("label_characters", "持有角色"));
                metaTv.setTextColor(ui.onSurfaceVariant);
                metaTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
                metaTv.setPadding(0, ui.dp(4), 0, ui.dp(10));
                card.addView(metaTv);

                LinearLayout actions = new LinearLayout(this);
                actions.setOrientation(LinearLayout.HORIZONTAL);
                if (!isAct) {
                    Button useBtn = ui.tonalButton(this, t("btn_apply", "套用"));
                    LinearLayout.LayoutParams ulp = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
                    ulp.rightMargin = ui.dp(8);
                    useBtn.setLayoutParams(ulp);
                    useBtn.setOnClickListener(v -> selectSlot(sid));
                    actions.addView(useBtn);
                } else {
                    Button expBtn = ui.tonalButton(this, t("btn_export_save", "匯出"));
                    LinearLayout.LayoutParams elp = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
                    elp.rightMargin = ui.dp(6);
                    expBtn.setLayoutParams(elp);
                    expBtn.setOnClickListener(v -> exportSlot(sid));
                    actions.addView(expBtn);

                    Button impBtn = ui.outlinedButton(this, t("btn_import_save", "匯入"), ui.primary);
                    LinearLayout.LayoutParams ilp = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
                    ilp.rightMargin = ui.dp(6);
                    impBtn.setLayoutParams(ilp);
                    impBtn.setOnClickListener(v -> pickOrImportSlot(sid));
                    actions.addView(impBtn);
                }

                final boolean canDelete = slotCount > 1;
                Button moreBtn = ui.outlinedButton(this, "⋯", ui.onSurfaceVariant);
                moreBtn.setLayoutParams(new LinearLayout.LayoutParams(ui.dp(48), LinearLayout.LayoutParams.WRAP_CONTENT));
                moreBtn.setOnClickListener(v -> showSlotActionsDialog(sid, sname, canDelete));
                actions.addView(moreBtn);
                card.addView(actions);

                body.addView(card);
            }
        }

        TextView pathTv = new TextView(this);
        pathTv.setText(statusJson.optString("save_dir", OfflineConfig.resolveSaveDir(this).getAbsolutePath()));
        pathTv.setTextColor(ui.onSurfaceVariant);
        pathTv.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
        pathTv.setTypeface(Typeface.MONOSPACE);
        pathTv.setPadding(ui.dp(4), ui.dp(4), ui.dp(4), ui.dp(8));
        body.addView(pathTv);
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

    private void relaunchConsoleIfUnityArmed() {
        if (!NativeHook.isArmed()) return;
        Intent relaunch = new Intent(this, OfflineConsoleActivity.class);
        relaunch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        startActivity(relaunch);
        finishAffinity();
        android.os.Process.killProcess(android.os.Process.myPid());
    }

    private void showPrivateServerDialog(String currentUrl) {
        EditText et = new EditText(this);
        et.setSingleLine(true);
        et.setHint("https://...");
        et.setText(currentUrl);
        int pad = ui.dp(20);
        FrameLayout box = new FrameLayout(this);
        box.setPadding(pad, ui.dp(8), pad, 0);
        box.addView(et);
        new AlertDialog.Builder(this)
                .setTitle(t("label_private_server", "社群伺服器位址"))
                .setView(box)
                .setPositiveButton("OK", (d, w) -> {
                    try {
                        JSONObject nc = new JSONObject(cfgJson.toString());
                        nc.put("social_server_url", et.getText().toString().trim());
                        postConfig(nc, false);
                    } catch (Exception ignored) {
                    }
                })
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void showCreateSlotDialog() {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setPadding(ui.dp(20), ui.dp(12), ui.dp(20), ui.dp(4));

        EditText nameEt = new EditText(this);
        nameEt.setSingleLine(true);
        nameEt.setHint(t("slot_name_hint", "存檔名稱"));
        box.addView(nameEt);

        final String[] chosenMode = new String[] {"full_max"};
        LinearLayout modeRow = new LinearLayout(this);
        modeRow.setOrientation(LinearLayout.HORIZONTAL);
        LinearLayout.LayoutParams mlp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        mlp.topMargin = ui.dp(12);
        modeRow.setLayoutParams(mlp);

        TextView cFull = ui.chip(this, t("mode_full_max", "全解鎖"), true);
        TextView cFresh = ui.chip(this, t("mode_fresh", "從零開荒"), false);
        cFull.setOnClickListener(v -> {
            chosenMode[0] = "full_max";
            cFull.setBackground(ui.roundedBg(ui.primaryContainer, 16));
            cFull.setTextColor(ui.onPrimaryContainer);
            cFresh.setBackground(ui.outlinedBg(android.graphics.Color.TRANSPARENT, ui.outlineVariant, 16));
            cFresh.setTextColor(ui.onSurfaceVariant);
        });
        cFresh.setOnClickListener(v -> {
            chosenMode[0] = "fresh";
            cFresh.setBackground(ui.roundedBg(ui.primaryContainer, 16));
            cFresh.setTextColor(ui.onPrimaryContainer);
            cFull.setBackground(ui.outlinedBg(android.graphics.Color.TRANSPARENT, ui.outlineVariant, 16));
            cFull.setTextColor(ui.onSurfaceVariant);
        });
        modeRow.addView(cFull);
        modeRow.addView(cFresh);
        box.addView(modeRow);

        new AlertDialog.Builder(this)
                .setTitle(t("btn_new_slot", "+ 新增存檔"))
                .setView(box)
                .setPositiveButton("OK", (d, w) -> createSlot(nameEt.getText().toString().trim(), chosenMode[0]))
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void createSlot(String name, String mode) {
        bg.execute(() -> {
            try {
                JSONObject req = new JSONObject();
                req.put("name", name);
                req.put("mode", mode);
                req.put("switch", true);
                CoreApiClient.postJson(port, "/console/api/slots/create", req.toString());
                mainHandler.post(() -> {
                    Toast.makeText(this, t("msg_slot_created", "已建立存檔"), Toast.LENGTH_SHORT).show();
                    if (NativeHook.isArmed()) {
                        relaunchConsoleIfUnityArmed();
                        return;
                    }
                    refreshFromCore(false);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Create failed", Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void selectSlot(String slotId) {
        bg.execute(() -> {
            try {
                JSONObject req = new JSONObject();
                req.put("slot_id", slotId);
                CoreApiClient.postJson(port, "/console/api/slots/select", req.toString());
                mainHandler.post(() -> {
                    Toast.makeText(this, t("msg_slot_switched", "已切換存檔"), Toast.LENGTH_SHORT).show();
                    if (NativeHook.isArmed()) {
                        relaunchConsoleIfUnityArmed();
                        return;
                    }
                    refreshFromCore(false);
                });
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Switch failed", Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void showSlotActionsDialog(String slotId, String curName, boolean canDelete) {
        java.util.ArrayList<String> items = new java.util.ArrayList<>();
        items.add(t("btn_rename", "改名"));
        items.add(t("btn_export_save", "匯出存檔"));
        items.add(t("btn_import_save", "匯入存檔"));
        items.add(t("btn_reset_full", "重置為全解鎖"));
        items.add(t("btn_reset_fresh", "重置為從零開荒"));
        if (canDelete) {
            items.add(t("btn_delete", "刪除"));
        }
        new AlertDialog.Builder(this)
                .setTitle(curName)
                .setItems(items.toArray(new String[0]), (d, which) -> {
                    if (which == 0) showRenameSlotDialog(slotId, curName);
                    else if (which == 1) exportSlot(slotId);
                    else if (which == 2) pickOrImportSlot(slotId);
                    else if (which == 3) confirmResetSlot(slotId, "full_max", t("mode_full_max", "全解鎖"));
                    else if (which == 4) confirmResetSlot(slotId, "fresh", t("mode_fresh", "從零開荒"));
                    else if (which == 5 && canDelete) confirmDeleteSlot(slotId, curName);
                })
                .show();
    }

    private void showRenameSlotDialog(String slotId, String curName) {
        EditText et = new EditText(this);
        et.setSingleLine(true);
        et.setText(curName);
        FrameLayout box = new FrameLayout(this);
        box.setPadding(ui.dp(20), ui.dp(8), ui.dp(20), 0);
        box.addView(et);
        new AlertDialog.Builder(this)
                .setTitle(t("btn_rename", "改名"))
                .setView(box)
                .setPositiveButton("OK", (d, w) -> {
                    String nn = et.getText().toString().trim();
                    if (nn.isEmpty()) return;
                    bg.execute(() -> {
                        try {
                            JSONObject req = new JSONObject();
                            req.put("slot_id", slotId);
                            req.put("name", nn);
                            CoreApiClient.postJson(port, "/console/api/slots/rename", req.toString());
                            mainHandler.post(() -> refreshFromCore(false));
                        } catch (Throwable ignored) {
                        }
                    });
                })
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void confirmDeleteSlot(String slotId, String curName) {
        new AlertDialog.Builder(this)
                .setTitle(curName)
                .setMessage(t("confirm_delete_slot", "確定刪除此存檔？"))
                .setPositiveButton(t("btn_delete", "刪除"), (d, w) -> bg.execute(() -> {
                    try {
                        JSONObject req = new JSONObject();
                        req.put("slot_id", slotId);
                        CoreApiClient.postJson(port, "/console/api/slots/delete", req.toString());
                        mainHandler.post(() -> {
                            Toast.makeText(this, t("msg_slot_deleted", "已刪除存檔"), Toast.LENGTH_SHORT).show();
                            refreshFromCore(false);
                        });
                    } catch (Throwable e) {
                        mainHandler.post(() -> Toast.makeText(this, "Delete failed", Toast.LENGTH_SHORT).show());
                    }
                }))
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void confirmResetSlot(String slotId, String mode, String label) {
        new AlertDialog.Builder(this)
                .setTitle(label)
                .setMessage(t("confirm_reset", "切換存檔模式將覆寫目前離線存檔，確定繼續？"))
                .setPositiveButton("OK", (d, w) -> bg.execute(() -> {
                    try {
                        JSONObject req = new JSONObject();
                        req.put("slot_id", slotId);
                        req.put("mode", mode);
                        CoreApiClient.postJson(port, "/console/api/slots/reset", req.toString());
                        mainHandler.post(() -> {
                            Toast.makeText(this, label, Toast.LENGTH_SHORT).show();
                            if (NativeHook.isArmed() && slotId.equals(statusJson.optString("active_slot_id"))) {
                                relaunchConsoleIfUnityArmed();
                                return;
                            }
                            refreshFromCore(false);
                        });
                    } catch (Throwable e) {
                        mainHandler.post(() -> Toast.makeText(this, "Reset failed", Toast.LENGTH_SHORT).show());
                    }
                }))
                .setNegativeButton(t("btn_cancel", "取消"), null)
                .show();
    }

    private void exportSlot(String slotId) {
        bg.execute(() -> {
            try {
                byte[] data = CoreApiClient.getBytes(port, "/console/api/slots/export?slot_id=" + URLEncoder.encode(slotId, "UTF-8"), 15000);
                String ts = new SimpleDateFormat("yyyyMMdd_HHmmss", Locale.US).format(new Date());
                File out = new File(OfflineConfig.resolveSaveDir(this), "export_" + slotId + "_" + ts + ".json");
                OfflineConfig.writeAtomic(out, data);
                mainHandler.post(() -> Toast.makeText(this, out.getName(), Toast.LENGTH_SHORT).show());
            } catch (Throwable e) {
                mainHandler.post(() -> Toast.makeText(this, "Export failed", Toast.LENGTH_SHORT).show());
            }
        });
    }

    private void pickOrImportSlot(String slotId) {
        pendingImportSlotId = slotId != null ? slotId : "";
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
        final String sid = pendingImportSlotId;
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
                String path = sid.isEmpty() ? "/console/api/save/import"
                        : "/console/api/slots/import?slot_id=" + URLEncoder.encode(sid, "UTF-8");
                CoreApiClient.postBytes(port, path, bos.toByteArray());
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
        final String sid = pendingImportSlotId;
        bg.execute(() -> {
            try {
                File f = new File(OfflineConfig.resolveSaveDir(this), "import.json");
                if (!f.exists()) {
                    mainHandler.post(() -> Toast.makeText(this, "import.json not found", Toast.LENGTH_SHORT).show());
                    return;
                }
                String path = sid.isEmpty() ? "/console/api/save/import"
                        : "/console/api/slots/import?slot_id=" + URLEncoder.encode(sid, "UTF-8");
                CoreApiClient.postBytes(port, path, OfflineConfig.readBytes(f));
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
