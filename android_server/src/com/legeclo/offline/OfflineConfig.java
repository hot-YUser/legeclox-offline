package com.legeclo.offline;

import android.content.Context;
import android.os.Build;
import android.os.Environment;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.util.Locale;

public final class OfflineConfig {
    public static int resolvePort(Context ctx) {
        String pkg = ctx.getPackageName();
        return pkg.endsWith(".offline") ? 18593 : 18592;
    }

    public static boolean hasStorageAccess() {
        return Build.VERSION.SDK_INT < 30 || Environment.isExternalStorageManager();
    }

    public static File resolveSharedRoot(Context ctx) {
        if (hasStorageAccess()) {
            File dl = new File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "LegecloOffline");
            if (!dl.exists()) {
                //noinspection ResultOfMethodCallIgnored
                dl.mkdirs();
            }
            if (dl.exists() && dl.canRead()) {
                return dl;
            }
        }
        File ext = ctx.getExternalFilesDir(null);
        return ext != null ? ext : ctx.getFilesDir();
    }

    public static boolean isBaseAssetsReady(Context ctx) {
        if (!hasStorageAccess()) return false;
        File root = resolveSharedRoot(ctx);
        File[] cands = new File[] {
                new File(new File(root, "dgs"), "dgs"),
                new File(new File(root, "jp_dgs"), "dgs"),
                new File(new File(root, "data"), "dgs"),
        };
        for (File f : cands) {
            if (f.isFile() && f.length() > 0 && f.canRead()) return true;
        }
        return false;
    }

    public static File resolveSaveDir(Context ctx) {
        String sub = ctx.getPackageName().endsWith(".offline")
                ? "LegecloOffline/save_offline"
                : "LegecloOffline/save_std";
        if (hasStorageAccess()) {
            File dl = new File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), sub);
            if ((dl.exists() || dl.mkdirs()) && dl.canWrite()) {
                return dl;
            }
        }
        File fallback = new File(ctx.getFilesDir(), "offline_save");
        //noinspection ResultOfMethodCallIgnored
        fallback.mkdirs();
        return fallback;
    }

    public static String detectSystemGameLang() {
        Locale loc = Locale.getDefault();
        String lang = loc != null ? loc.getLanguage().toLowerCase(Locale.US) : "";
        if ("zh".equals(lang)) return "zh-TW";
        if ("en".equals(lang)) return "en";
        return "ja";
    }

    public static String detectSystemConsoleLang() {
        Locale loc = Locale.getDefault();
        String lang = loc != null ? loc.getLanguage().toLowerCase(Locale.US) : "";
        String country = loc != null ? loc.getCountry().toUpperCase(Locale.US) : "";
        String script = (loc != null && Build.VERSION.SDK_INT >= 21) ? loc.getScript() : "";
        if ("zh".equals(lang)) {
            if ("CN".equals(country) || "SG".equals(country) || "Hans".equalsIgnoreCase(script)) {
                return "zh-CN";
            }
            return "zh-TW";
        }
        if ("en".equals(lang)) return "en";
        return "ja";
    }

    public static String normalizeGameLang(String l) {
        if ("zh-TW".equalsIgnoreCase(l) || "zh_tw".equalsIgnoreCase(l) || "tw".equalsIgnoreCase(l)) return "zh-TW";
        if ("en".equalsIgnoreCase(l)) return "en";
        return "ja";
    }

    public static byte[] readBytes(File f) throws Exception {
        FileInputStream fis = new FileInputStream(f);
        try {
            byte[] data = new byte[(int) f.length()];
            int off = 0;
            while (off < data.length) {
                int r = fis.read(data, off, data.length - off);
                if (r < 0) break;
                off += r;
            }
            return data;
        } finally {
            fis.close();
        }
    }

    public static void writeAtomic(File target, byte[] data) throws Exception {
        File parent = target.getParentFile();
        if (parent != null && !parent.exists()) {
            //noinspection ResultOfMethodCallIgnored
            parent.mkdirs();
        }
        File tmp = new File(target.getAbsolutePath() + ".tmp");
        FileOutputStream fos = new FileOutputStream(tmp);
        try {
            fos.write(data);
            fos.flush();
        } finally {
            fos.close();
        }
        //noinspection ResultOfMethodCallIgnored
        tmp.renameTo(target);
    }
}
