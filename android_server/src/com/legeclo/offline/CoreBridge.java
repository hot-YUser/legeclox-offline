package com.legeclo.offline;

import android.util.Log;

public final class CoreBridge {
    private static final String TAG = "LegecloCore";
    private static volatile boolean loaded = false;

    private static synchronized boolean ensureLoaded() {
        if (loaded) return true;
        try {
            System.loadLibrary("legeclo_core");
            loaded = true;
            return true;
        } catch (Throwable t) {
            Log.e(TAG, "Failed to load liblegeclo_core.so", t);
            return false;
        }
    }

    public static boolean start(
            int port,
            String apkPath,
            String sharedRoot,
            String saveDir,
            String localResDir,
            String sysGameLang,
            String sysConsoleLang) {
        if (!ensureLoaded()) return false;
        return nativeStart(port, apkPath, sharedRoot, saveDir, localResDir, sysGameLang, sysConsoleLang) != 0;
    }

    public static void stop() {
        if (!loaded) return;
        try {
            nativeStop();
        } catch (Throwable t) {
            Log.w(TAG, "nativeStop warning: " + t.getMessage());
        }
    }

    private static native int nativeStart(
            int port,
            String apkPath,
            String sharedRoot,
            String saveDir,
            String localResDir,
            String sysGameLang,
            String sysConsoleLang);

    private static native void nativeStop();
}
