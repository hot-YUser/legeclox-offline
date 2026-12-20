package com.legeclo.offline;

import android.app.Activity;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.ServiceConnection;
import android.graphics.drawable.GradientDrawable;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.Parcel;
import android.util.Log;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.TextView;
import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.lang.ref.WeakReference;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;

public final class OfflineBootstrap {
    private static final String TAG = "LegecloOffline";
    private static final ExecutorService IO_EXEC = Executors.newSingleThreadExecutor();
    private static volatile WeakReference<Activity> sUnityActivity = new WeakReference<>(null);
    private static volatile Context sAppContext = null;
    private static volatile boolean sCoreBound = false;
    private static volatile IBinder sCoreBinder = null;
    private static volatile boolean sPendingForceRestart = false;

    private static final ServiceConnection sCoreConn = new ServiceConnection() {
        @Override
        public void onServiceConnected(ComponentName name, IBinder service) {
            sCoreBound = true;
            sCoreBinder = service;
            Log.i(TAG, "Bound to OfflineCoreService (:core foreground priority active)");
            if (sPendingForceRestart) {
                sPendingForceRestart = false;
                IO_EXEC.execute(() -> transactEnsureStarted(true));
            }
        }

        @Override
        public void onServiceDisconnected(ComponentName name) {
            sCoreBound = false;
            sCoreBinder = null;
            Log.w(TAG, "OfflineCoreService disconnected; will rebind on resume");
        }

        @Override
        public void onBindingDied(ComponentName name) {
            sCoreBound = false;
            sCoreBinder = null;
            Log.w(TAG, "OfflineCoreService binding died; will rebind");
        }

        @Override
        public void onNullBinding(ComponentName name) {
            sCoreBound = false;
            sCoreBinder = null;
            Log.w(TAG, "OfflineCoreService null binding");
        }
    };

    private static boolean transactEnsureStarted(boolean forceRestart) {
        IBinder b = sCoreBinder;
        if (b == null || !b.pingBinder()) {
            return false;
        }
        Parcel data = Parcel.obtain();
        Parcel reply = Parcel.obtain();
        try {
            data.writeInt(forceRestart ? 1 : 0);
            b.transact(OfflineCoreService.TRANSACT_ENSURE_STARTED, data, reply, 0);
            reply.readException();
            return reply.readInt() != 0;
        } catch (Throwable t) {
            Log.w(TAG, "transactEnsureStarted failed: " + t.getMessage());
            return false;
        } finally {
            data.recycle();
            reply.recycle();
        }
    }

    public static void bindCoreService(Context ctx) {
        bindCoreService(ctx, false);
    }

    public static void bindCoreService(Context ctx, boolean forceRestart) {
        if (ctx == null) return;
        Context app = ctx.getApplicationContext();
        sAppContext = app;
        seedRootManifest(app, OfflineConfig.resolveSharedRoot(app));

        IBinder b = sCoreBinder;
        if (sCoreBound && b != null && b.pingBinder()) {
            if (forceRestart) {
                IO_EXEC.execute(() -> transactEnsureStarted(true));
            }
            return;
        }
        if (sCoreBound) {
            try {
                app.unbindService(sCoreConn);
            } catch (Throwable ignored) {
            }
            sCoreBound = false;
            sCoreBinder = null;
        }
        if (forceRestart) {
            sPendingForceRestart = true;
        }
        try {
            Intent it = new Intent(app, OfflineCoreService.class);
            boolean ok = app.bindService(it, sCoreConn, Context.BIND_AUTO_CREATE | Context.BIND_IMPORTANT);
            Log.i(TAG, "bindCoreService(BIND_IMPORTANT) ok=" + ok + " forceRestart=" + forceRestart);
        } catch (Throwable t) {
            Log.e(TAG, "Failed to bind OfflineCoreService", t);
        }
    }

    public static boolean ensureCoreReady(Context ctx, int timeoutMs) {
        if (ctx == null) return false;
        Context app = ctx.getApplicationContext();
        int port = OfflineConfig.resolvePort(app);
        if (CoreApiClient.waitReady(port, 300)) {
            return true;
        }
        bindCoreService(app, false);
        transactEnsureStarted(false);
        return CoreApiClient.waitReady(port, Math.max(500, timeoutMs));
    }

    public static void onUnityActivityResume(Context ctx) {
        try {
            if (ctx instanceof Activity) {
                sUnityActivity = new WeakReference<>((Activity) ctx);
            }
            Context app = ctx.getApplicationContext();
            sAppContext = app;
            bindCoreService(app, false);
            int port = OfflineConfig.resolvePort(app);
            Future<Boolean> fut = IO_EXEC.submit(() -> {
                if (CoreApiClient.waitReady(port, 500)) {
                    return true;
                }
                transactEnsureStarted(false);
                return CoreApiClient.waitReady(port, 2800);
            });
            try {
                boolean ready = fut.get(3600, TimeUnit.MILLISECONDS);
                if (!ready) {
                    Log.w(TAG, "onUnityActivityResume: :core port " + port + " not ready within timeout");
                }
            } catch (Throwable t) {
                Log.w(TAG, "onUnityActivityResume waitReady interrupted: " + t.getMessage());
            }
        } catch (Throwable t) {
            Log.e(TAG, "onUnityActivityResume failed", t);
        }
    }

    public static void openConsoleFromNative() {
        new Handler(Looper.getMainLooper()).post(() -> {
            try {
                Activity act = sUnityActivity != null ? sUnityActivity.get() : null;
                if (act != null && !act.isFinishing()) {
                    Intent it = new Intent(act, OfflineConsoleActivity.class);
                    it.addFlags(Intent.FLAG_ACTIVITY_REORDER_TO_FRONT);
                    act.startActivity(it);
                    return;
                }
                Context app = sAppContext;
                if (app != null) {
                    Intent it = new Intent(app, OfflineConsoleActivity.class);
                    it.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_REORDER_TO_FRONT);
                    app.startActivity(it);
                }
            } catch (Throwable t) {
                Log.e(TAG, "openConsoleFromNative failed", t);
            }
        });
    }

    public static void startCoreService(Context ctx, boolean forceRestart) {
        // Pure bound service (BIND_AUTO_CREATE | BIND_IMPORTANT) prevents Android 14/15 idle-kill.
        bindCoreService(ctx, forceRestart);
    }

    public static JSONObject ensureStartedAndFetchConfig(Context ctx) {
        Context app = ctx.getApplicationContext();
        int port = OfflineConfig.resolvePort(app);
        bindCoreService(app, false);
        Future<JSONObject> fut = IO_EXEC.submit(() -> {
            if (!CoreApiClient.waitReady(port, 5000)) {
                transactEnsureStarted(false);
                if (!CoreApiClient.waitReady(port, 2000)) {
                    return null;
                }
            }
            try {
                JSONObject st = CoreApiClient.getJson(port, "/console/api/status");
                return st.optJSONObject("config");
            } catch (Throwable t) {
                Log.w(TAG, "Fetch config failed: " + t.getMessage());
                return null;
            }
        });
        try {
            return fut.get(6, TimeUnit.SECONDS);
        } catch (Throwable t) {
            Log.w(TAG, "ensureStartedAndFetchConfig timeout: " + t.getMessage());
            return null;
        }
    }

    public static void onUnityActivityCreate(Context ctx) {
        try {
            if (ctx instanceof Activity) {
                sUnityActivity = new WeakReference<>((Activity) ctx);
            }
            Context app = ctx.getApplicationContext();
            sAppContext = app;
            bindCoreService(app);
            int port = OfflineConfig.resolvePort(app);
            JSONObject cfg = ensureStartedAndFetchConfig(app);
            String rawLang = cfg != null ? cfg.optString("language", OfflineConfig.detectSystemGameLang()) : OfflineConfig.detectSystemGameLang();
            String lang = OfflineConfig.normalizeGameLang(rawLang);
            boolean hideDots = cfg == null || cfg.optBoolean("hide_red_dots", true);
            boolean showShortcut = cfg != null && cfg.optBoolean("show_console_shortcut", false);

            File sharedRoot = OfflineConfig.resolveSharedRoot(app);
            purgeStaleCachedOverlayFiles(app, sharedRoot, lang);
            String nativeDir = app.getApplicationInfo().nativeLibraryDir;
            String il2cppPath = nativeDir + "/libil2cpp.so";
            String unityPath = nativeDir + "/libunity.so";
            String apkPath = app.getPackageCodePath();
            String langCoreZip = resolveLangCoreZip(sharedRoot, lang);
            NativeHook.armForUnity(
                    port,
                    lang,
                    sharedRoot.getAbsolutePath(),
                    hideDots,
                    il2cppPath,
                    unityPath,
                    apkPath,
                    langCoreZip);
            if (ctx instanceof Activity && showShortcut) {
                attachConsoleShortcut((Activity) ctx);
            }
        } catch (Throwable t) {
            Log.e(TAG, "onUnityActivityCreate failed", t);
        }
    }

    public static String resolveLangCoreZip(File sharedRoot, String normLang) {
        if (sharedRoot == null || normLang == null || "ja".equals(normLang)) {
            return "";
        }
        String folder = "en".equals(normLang) ? "en" : "zh-TW";
        File[] cands = new File[] {
                new File(new File(new File(new File(sharedRoot, "dgs"), "core_lang"), folder), "unity_core.zip"),
                new File(new File(new File(new File(sharedRoot, "core_lang"), "dgs"), folder), "unity_core.zip"),
                new File(new File(new File(new File(sharedRoot, "core_lang"), "android"), folder), "unity_core.zip"),
        };
        for (File c : cands) {
            if (c.isFile() && c.length() > 10_000_000L && c.canRead()) {
                return c.getAbsolutePath();
            }
        }
        Log.w(TAG, "Localized unity_core.zip not found for " + folder + " under " + sharedRoot);
        return "";
    }

    private static void attachConsoleShortcut(final Activity act) {
        try {
            View decor = act.getWindow() != null ? act.getWindow().getDecorView() : null;
            if (!(decor instanceof ViewGroup)) return;
            final ViewGroup root = (ViewGroup) decor;
            root.post(() -> {
                try {
                    if (root.findViewWithTag("legeclo_console_pill") != null) return;
                    float d = act.getResources().getDisplayMetrics().density;
                    int sz = Math.round(30 * d);
                    int margin = Math.round(8 * d);

                    TextView pill = new TextView(act);
                    pill.setTag("legeclo_console_pill");
                    pill.setText("≡");
                    pill.setTextColor(0xE6FFFFFF);
                    pill.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
                    pill.setGravity(Gravity.CENTER);
                    pill.setAlpha(0.42f);

                    GradientDrawable bg = new GradientDrawable();
                    bg.setShape(GradientDrawable.OVAL);
                    bg.setColor(0x991C2430);
                    bg.setStroke(Math.max(1, Math.round(d)), 0x66FFFFFF);
                    pill.setBackground(bg);

                    FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(sz, sz);
                    lp.gravity = Gravity.END | Gravity.CENTER_VERTICAL;
                    lp.rightMargin = margin;
                    pill.setLayoutParams(lp);
                    pill.setOnClickListener(v -> {
                        Intent it = new Intent(act, OfflineConsoleActivity.class);
                        it.addFlags(Intent.FLAG_ACTIVITY_REORDER_TO_FRONT);
                        act.startActivity(it);
                    });
                    root.addView(pill);
                } catch (Throwable ignored) {
                }
            });
        } catch (Throwable ignored) {
        }
    }

    public static void seedRootManifest(Context app, File sharedRoot) {
        if (!OfflineConfig.hasStorageAccess()) return;
        try {
            File[] cands = new File[] {
                    new File(new File(sharedRoot, "dgs"), "dgs"),
                    new File(new File(sharedRoot, "jp_dgs"), "dgs"),
                    new File(new File(sharedRoot, "data"), "dgs"),
            };
            File src = null;
            for (File c : cands) {
                if (c.isFile() && c.length() > 0 && c.canRead()) {
                    src = c;
                    break;
                }
            }
            if (src == null) return;
            File resDir = new File(app.getFilesDir(), "resource");
            if (!resDir.exists()) resDir.mkdirs();
            File dst = new File(resDir, "dgs");
            if (dst.isFile() && dst.length() == src.length()) return;
            FileInputStream in = new FileInputStream(src);
            FileOutputStream out = new FileOutputStream(dst);
            try {
                byte[] buf = new byte[65536];
                int n;
                while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
            } finally {
                in.close();
                out.close();
            }
            Log.i(TAG, "Seeded local dgs manifest (" + dst.length() + " B)");
        } catch (Throwable t) {
            Log.w(TAG, "seedRootManifest skipped: " + t.getMessage());
        }
    }

    public static void purgeStaleCachedOverlayFiles(Context app, File sharedRoot, String normLang) {
        if (app == null || sharedRoot == null || !OfflineConfig.hasStorageAccess()) return;
        try {
            File marker = new File(new File(sharedRoot, "dgs"), ".invalidate_cache.txt");
            if (!marker.isFile() || !marker.canRead()) return;
            File resDir = new File(app.getFilesDir(), "resource");
            if (!resDir.isDirectory()) return;
            String sub = "en".equals(normLang) ? "en_overlay" : "tw_overlay";
            File ovRoot = new File(new File(sharedRoot, "dgs"), sub);
            byte[] raw = new byte[(int) Math.min(marker.length(), 262144L)];
            FileInputStream in = new FileInputStream(marker);
            int n = 0;
            try {
                while (n < raw.length) {
                    int r = in.read(raw, n, raw.length - n);
                    if (r <= 0) break;
                    n += r;
                }
            } finally {
                in.close();
            }
            int purged = 0;
            String text = new String(raw, 0, n, "UTF-8");
            for (String line : text.split("\n")) {
                String rel = line.trim();
                if (rel.isEmpty() || rel.contains("..")) continue;
                File cached = new File(resDir, rel);
                if (!cached.isFile()) continue;
                File ov = new File(ovRoot, rel);
                if ("ja".equals(normLang) || (ov.isFile() && cached.length() != ov.length())) {
                    if (cached.delete()) purged++;
                }
            }
            if (purged > 0) {
                Log.i(TAG, "Purged " + purged + " stale cached overlay file(s) from internal resource cache");
            }
        } catch (Throwable t) {
            Log.w(TAG, "purgeStaleCachedOverlayFiles skipped: " + t.getMessage());
        }
    }
}
