package com.legeclo.offline;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.IBinder;
import android.util.Log;

import java.io.File;

public final class OfflineCoreService extends Service {
    public static final String EXTRA_RESTART = "legeclo_restart";
    private static final String TAG = "LegecloCoreService";

    public final class LocalBinder extends Binder {
        public OfflineCoreService getService() {
            return OfflineCoreService.this;
        }
    }

    private final IBinder binder = new LocalBinder();
    private volatile boolean startedWithPerm = false;
    private volatile boolean running = false;

    private synchronized void ensureCoreStarted(boolean forceRestart) {
        boolean curPerm = OfflineConfig.hasStorageAccess();
        if (running && !forceRestart && curPerm == startedWithPerm) {
            return;
        }
        if (running) {
            CoreBridge.stop();
            running = false;
        }

        int port = OfflineConfig.resolvePort(this);
        String apkPath = getApplicationInfo().sourceDir;
        File sharedRoot = OfflineConfig.resolveSharedRoot(this);
        File saveDir = OfflineConfig.resolveSaveDir(this);
        File localRes = new File(getFilesDir(), "resource");
        String sysGameLang = OfflineConfig.detectSystemGameLang();
        String sysConsoleLang = OfflineConfig.detectSystemConsoleLang();

        boolean ok = CoreBridge.start(
                port,
                apkPath,
                sharedRoot.getAbsolutePath(),
                saveDir.getAbsolutePath(),
                localRes.getAbsolutePath(),
                sysGameLang,
                sysConsoleLang);
        running = ok;
        startedWithPerm = curPerm;
        Log.i(TAG, "Core service start ok=" + ok + " port=" + port + " perm=" + curPerm + " save=" + saveDir);
    }

    @Override
    public IBinder onBind(Intent intent) {
        ensureCoreStarted(false);
        return binder;
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        boolean forceRestart = intent != null && intent.getBooleanExtra(EXTRA_RESTART, false);
        ensureCoreStarted(forceRestart);
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        CoreBridge.stop();
        running = false;
        super.onDestroy();
    }
}
