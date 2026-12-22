package com.legeclo.offline;

import android.util.Log;

public final class NativeHook {
    private static final String TAG = "LegecloOffline";
    private static volatile boolean loaded = false;
    private static volatile boolean armed = false;

    public static boolean isArmed() {
        return armed;
    }

    private static synchronized boolean ensureLoaded() {
        if (loaded) return true;
        try {
            System.loadLibrary("v6hook");
            loaded = true;
            return true;
        } catch (Throwable t) {
            Log.e(TAG, "Failed to load libv6hook.so", t);
            return false;
        }
    }

    public static synchronized void armForUnity(
            int port,
            String lang,
            String extDir,
            boolean hideRedDots,
            boolean skipOpeningMovie,
            String il2cppPath,
            String unityPath,
            String apkPath,
            String langCoreZip) {
        if (!ensureLoaded()) return;
        try {
            armUnityInit(
                    port,
                    lang != null ? lang : "ja",
                    extDir != null ? extDir : "/sdcard/Download/LegecloOffline",
                    hideRedDots ? 1 : 0,
                    skipOpeningMovie ? 1 : 0,
                    il2cppPath != null ? il2cppPath : "",
                    unityPath != null ? unityPath : "",
                    apkPath != null ? apkPath : "",
                    langCoreZip != null ? langCoreZip : "");
            armed = true;
        } catch (Throwable t) {
            Log.e(TAG, "NativeHook.armUnityInit failed", t);
        }
    }

    public static void syncConfig(String lang, boolean hideRedDots, boolean skipOpeningMovie) {
        if (!loaded) return;
        try {
            updateConfig(
                    lang != null ? lang : "ja",
                    hideRedDots ? 1 : 0,
                    skipOpeningMovie ? 1 : 0);
        } catch (Throwable ignored) {
        }
    }

    private static native void armUnityInit(
            int port, String lang, String extDir,
            int hideRedDots, int skipOpeningMovie,
            String il2cppPath, String unityPath, String apkPath, String langCoreZip);

    private static native void updateConfig(
            String lang, int hideRedDots, int skipOpeningMovie);
}
