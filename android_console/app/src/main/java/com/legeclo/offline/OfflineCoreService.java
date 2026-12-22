package com.legeclo.offline;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.IBinder;
import android.os.Parcel;
import android.os.RemoteException;
import android.util.Log;

import java.io.File;

public final class OfflineCoreService extends Service {
    public static final String EXTRA_RESTART = "legeclo_restart";
    public static final int TRANSACT_ENSURE_STARTED = IBinder.FIRST_CALL_TRANSACTION + 1;
    private static final String TAG = "LegecloCoreService";

    private final Binder binder = new Binder() {
        @Override
        protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
            if (code == TRANSACT_ENSURE_STARTED) {
                boolean forceRestart = data != null && data.readInt() != 0;
                ensureCoreStarted(forceRestart);
                if (reply != null) {
                    reply.writeNoException();
                    reply.writeInt(running ? 1 : 0);
                }
                return true;
            }
            return super.onTransact(code, data, reply, flags);
        }
    };
    private volatile boolean startedWithPerm = false;
    private volatile boolean running = false;

    public synchronized void ensureCoreStarted(boolean forceRestart) {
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
    public void onRebind(Intent intent) {
        ensureCoreStarted(false);
    }

    @Override
    public boolean onUnbind(Intent intent) {
        return true;
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        boolean forceRestart = intent != null && intent.getBooleanExtra(EXTRA_RESTART, false);
        ensureCoreStarted(forceRestart);
        return START_NOT_STICKY;
    }

    @Override
    public void onDestroy() {
        CoreBridge.stop();
        running = false;
        super.onDestroy();
    }
}
