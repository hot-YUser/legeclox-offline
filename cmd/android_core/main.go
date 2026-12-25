package main

/*
#include <jni.h>
#include <stdlib.h>
#include <android/log.h>

static void alog_i(const char* msg) {
	__android_log_print(ANDROID_LOG_INFO, "LegecloCore", "%s", msg);
}
static void alog_e(const char* msg) {
	__android_log_print(ANDROID_LOG_ERROR, "LegecloCore", "%s", msg);
}
static const char* jstr_to_c(JNIEnv* env, jstring s) {
	if (!s) return NULL;
	return (*env)->GetStringUTFChars(env, s, NULL);
}
static void jstr_rel(JNIEnv* env, jstring s, const char* c) {
	if (s && c) (*env)->ReleaseStringUTFChars(env, s, c);
}
*/
import "C"

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
	"unsafe"

	offlinecore "legeclox_offline/offline_core"
)

var (
	srvMu  sync.Mutex
	srvObj *http.Server
	gsObj  *offlinecore.GameState
)

func logInfo(msg string) {
	cs := C.CString(msg)
	defer C.free(unsafe.Pointer(cs))
	C.alog_i(cs)
}

func logErr(msg string) {
	cs := C.CString(msg)
	defer C.free(unsafe.Pointer(cs))
	C.alog_e(cs)
}

func jstringToGo(env *C.JNIEnv, js C.jstring) string {
	cs := C.jstr_to_c(env, js)
	if cs == nil {
		return ""
	}
	out := C.GoString(cs)
	C.jstr_rel(env, js, cs)
	return out
}

//export Java_com_legeclo_offline_CoreBridge_nativeStart
func Java_com_legeclo_offline_CoreBridge_nativeStart(
	env *C.JNIEnv,
	cls C.jclass,
	port C.jint,
	apkPath C.jstring,
	sharedRoot C.jstring,
	saveDir C.jstring,
	localResDir C.jstring,
	sysGameLang C.jstring,
	sysConsoleLang C.jstring,
) C.jint {
	srvMu.Lock()
	defer srvMu.Unlock()
	if srvObj != nil {
		return 1
	}

	p := int(port)
	apk := jstringToGo(env, apkPath)
	shared := jstringToGo(env, sharedRoot)
	save := jstringToGo(env, saveDir)
	localRes := jstringToGo(env, localResDir)
	gl := jstringToGo(env, sysGameLang)
	cl := jstringToGo(env, sysConsoleLang)

	gs, err := offlinecore.NewGameState(offlinecore.Options{
		Platform:          "dgs",
		Port:              p,
		CoreDataSource:    apk,
		AssetsRoot:        shared,
		ArchiveDir:        shared,
		SaveDir:           save,
		LocalResDir:       localRes,
		ClientResourceDir: localRes,
		SysGameLang:       gl,
		SysConsoleLang:    cl,
	})
	if err != nil {
		logErr(fmt.Sprintf("NewGameState failed: %v", err))
		return 0
	}

	addr := fmt.Sprintf("127.0.0.1:%d", p)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		logErr(fmt.Sprintf("Listen %s failed: %v", addr, err))
		_ = gs.Close()
		return 0
	}

	srv := &http.Server{
		Handler:           gs.NewHandler(),
		ReadHeaderTimeout: 15 * time.Second,
	}
	gsObj = gs
	srvObj = srv

	go func() {
		logInfo(fmt.Sprintf("Unified Go core listening on %s (lang=%s mode=%s shared=%s save=%s)",
			addr, gs.Cfg.Language, gs.Cfg.SaveMode, shared, save))
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			logErr(fmt.Sprintf("HTTP serve error: %v", err))
		}
	}()
	return 1
}

//export Java_com_legeclo_offline_CoreBridge_nativeStop
func Java_com_legeclo_offline_CoreBridge_nativeStop(env *C.JNIEnv, cls C.jclass) {
	srvMu.Lock()
	srv := srvObj
	gs := gsObj
	srvObj = nil
	gsObj = nil
	srvMu.Unlock()

	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	if gs != nil {
		_ = gs.Close()
	}
	logInfo("Unified Go core stopped")
}

func main() {}
