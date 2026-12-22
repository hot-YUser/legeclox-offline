// Legend Clover X v6.0.0 Offline - Android AArch64 Platform Hook Shell (libv6hook.so)
// Thin ARM64 platform adapter over hook_common/il2cpp_hooks.c + libunity.so APK VFS switcher.
#define _GNU_SOURCE
#include <android/log.h>
#include <arpa/inet.h>
#include <dlfcn.h>
#include <elf.h>
#include <fcntl.h>
#include <jni.h>
#include <link.h>
#include <netinet/in.h>
#include <pthread.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <unistd.h>

#include "../hook_common/hook_platform.h"

#define TAG "LegecloV6Hook"

// ---- 1. Logging & ARM64 Code Patching Primitives ----
void plat_log(const char* fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    __android_log_vprint(ANDROID_LOG_INFO, TAG, fmt, ap);
    va_end(ap);
}

void* plat_dlsym(void* lib, const char* name) {
    return dlsym(lib, name);
}

static int patch_code(void* addr, const void* data, size_t len) {
    long page = sysconf(_SC_PAGESIZE);
    if (page <= 0) page = 4096;
    uintptr_t start = (uintptr_t)addr & ~((uintptr_t)page - 1);
    uintptr_t end = ((uintptr_t)addr + len + (uintptr_t)page - 1) & ~((uintptr_t)page - 1);
    if (mprotect((void*)start, end - start, PROT_READ | PROT_WRITE | PROT_EXEC) != 0) {
        plat_log("[v6hook] mprotect failed at %p", addr);
        return 0;
    }
    memcpy(addr, data, len);
    __builtin___clear_cache((char*)addr, (char*)addr + len);
    mprotect((void*)start, end - start, PROT_READ | PROT_EXEC);
    return 1;
}

int plat_patch_jmp(void* target, void* detour) {
    // Guard against overwriting past the end of a <16-byte ARM64 leaf/thunk function
    const uint32_t* orig = (const uint32_t*)target;
    for (int i = 0; i < 3; i++) {
        uint32_t insn = orig[i];
        if (insn == 0xD65F03C0U || insn == 0xD65F0FFFU || insn == 0xD65F0BFFU) {
            plat_log("[v6hook] REFUSED 16B patch at %p: function < 16B (RET at +%d)", target, i * 4);
            return 0;
        }
    }
    uint32_t stub[4];
    stub[0] = 0x58000050U; // ldr x16, #8
    stub[1] = 0xD61F0200U; // br x16
    uint64_t dst = (uint64_t)(uintptr_t)detour;
    memcpy(&stub[2], &dst, 8);
    return patch_code(target, stub, sizeof(stub));
}

int plat_patch_ret0(void* target) {
    static const uint32_t insn[2] = { 0x52800000U, 0xD65F03C0U }; // mov w0, #0; ret
    return patch_code(target, insn, sizeof(insn));
}

int plat_patch_ret1(void* target) {
    static const uint32_t insn[2] = { 0x52800020U, 0xD65F03C0U }; // mov w0, #1; ret
    return patch_code(target, insn, sizeof(insn));
}

int plat_patch_ret_null(void* target) {
    static const uint32_t insn[2] = { 0xD2800000U, 0xD65F03C0U }; // mov x0, #0; ret
    return patch_code(target, insn, sizeof(insn));
}

int plat_patch_ret_void(void* target) {
    static const uint32_t insn = 0xD65F03C0U; // ret
    return patch_code(target, &insn, sizeof(insn));
}

int plat_file_exists(const char* path) {
    struct stat st;
    return (stat(path, &st) == 0 && S_ISREG(st.st_mode));
}

void plat_delete_file(const char* path) {
    unlink(path);
}

static JavaVM* g_jvm = NULL;
static jclass g_bootstrap_cls = NULL;
static jmethodID g_open_console_mid = NULL;

void plat_open_console(void) {
    if (!g_jvm || !g_bootstrap_cls || !g_open_console_mid) {
        plat_log("[v6hook] WARN plat_open_console: JNI bridge not initialized");
        return;
    }
    JNIEnv* env = NULL;
    int attached = 0;
    jint st = (*g_jvm)->GetEnv(g_jvm, (void**)&env, JNI_VERSION_1_6);
    if (st == JNI_EDETACHED) {
        if ((*g_jvm)->AttachCurrentThread(g_jvm, &env, NULL) == JNI_OK && env) {
            attached = 1;
        }
    }
    if (env) {
        (*env)->CallStaticVoidMethod(env, g_bootstrap_cls, g_open_console_mid);
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionClear(env);
            plat_log("[v6hook] WARN openConsoleFromNative threw Java exception");
        }
    }
    if (attached) {
        (*g_jvm)->DetachCurrentThread(g_jvm);
    }
}

int plat_http_local(const char* method, const char* path, const char* body_json, char* resp_buf, size_t resp_cap) {
    if (!resp_buf || resp_cap == 0) return -1;
    resp_buf[0] = '\0';
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    struct timeval tv;
    tv.tv_sec = 2;
    tv.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((uint16_t)g_hcfg.port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(fd, (struct sockaddr*)&addr, sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }
    size_t blen = body_json ? strlen(body_json) : 0;
    char req[2048];
    int n = snprintf(req, sizeof(req),
        "%s %s HTTP/1.0\r\nHost: 127.0.0.1:%d\r\nContent-Type: application/json\r\nContent-Length: %zu\r\n\r\n",
        method, path, g_hcfg.port, blen);
    if (n > 0) (void)send(fd, req, (size_t)n, 0);
    if (blen > 0) (void)send(fd, body_json, blen, 0);

    size_t cap = resp_cap + 2048;
    char* raw = (char*)malloc(cap);
    if (!raw) { close(fd); return -1; }
    size_t tot = 0;
    while (tot + 1 < cap) {
        ssize_t r = recv(fd, raw + tot, cap - 1 - tot, 0);
        if (r <= 0) break;
        tot += (size_t)r;
    }
    raw[tot] = '\0';
    close(fd);

    char* body = strstr(raw, "\r\n\r\n");
    if (!body) { free(raw); return -1; }
    body += 4;
    size_t out_len = strlen(body);
    if (out_len >= resp_cap) out_len = resp_cap - 1;
    memcpy(resp_buf, body, out_len);
    resp_buf[out_len] = '\0';
    free(raw);
    return (int)out_len;
}

// ---- 2. Android-Specific Hook: Hide DMM Floating 'D' NavigationDrawer ----
static void hook_NavigationDrawer_SetSlidAnimation(void* self, void* btn, void* method) {
    (void)self; (void)method;
    if (btn && p_comp_get_go && p_go_set_active) {
        void* go = p_comp_get_go(btn, NULL);
        if (go) {
            p_go_set_active(go, 0, NULL);
            plat_log("[v6hook] Hid Android DMM floating D button");
        }
    }
}

void plat_install_os_hooks(void* app_img) {
    (void)app_img;
    void* dmm_img = hook_common_find_image("dmm.games.unity.sdk.dll");
    if (dmm_img) {
        void* nd_cls = p_class_from_name(dmm_img, "Dmm.Games.Store", "NavigationDrawer");
        if (nd_cls) {
            void* m_sl = p_class_get_method_from_name(nd_cls, "SetSlidAnimation", 1);
            if (m_sl && *(void**)m_sl) {
                int ok = plat_patch_jmp(*(void**)m_sl, (void*)hook_NavigationDrawer_SetSlidAnimation);
                plat_log("[v6hook] Hooked Dmm.Games.Store.NavigationDrawer.SetSlidAnimation ok=%d", ok);
            }
        }
    }
}

// ---- 3. Surgical libunity.so .got.plt VFS Hook (Single-APK 3-Language Core Switcher) ----
static char g_apk_path[512] = "";
static char g_core_zip_path[512] = "";
static volatile int g_unity_vfs_hooked = 0;
static volatile int g_unity_vfs_logged = 0;

static const char* remap_apk_path(const char* path) {
    if (!path || g_core_zip_path[0] == '\0') return path;
    int match = 0;
    if (g_apk_path[0] != '\0' && strcmp(path, g_apk_path) == 0) {
        match = 1;
    } else {
        size_t len = strlen(path);
        if (len >= 9 && strcmp(path + len - 9, "/base.apk") == 0 && strstr(path, "legeclox") != NULL) {
            match = 1;
        }
    }
    if (match) {
        if (!__sync_lock_test_and_set(&g_unity_vfs_logged, 1)) {
            plat_log("[v6hook] Redirected libunity VFS apk %s -> %s", path, g_core_zip_path);
        }
        return g_core_zip_path;
    }
    return path;
}

static int hook_unity_open(const char* path, int flags, ...) {
    mode_t mode = 0;
    if ((flags & O_CREAT)
#ifdef O_TMPFILE
        || ((flags & O_TMPFILE) == O_TMPFILE)
#endif
    ) {
        va_list ap;
        va_start(ap, flags);
        mode = (mode_t)va_arg(ap, int);
        va_end(ap);
        return open(remap_apk_path(path), flags, mode);
    }
    return open(remap_apk_path(path), flags);
}

static FILE* hook_unity_fopen(const char* path, const char* mode) {
    return fopen(remap_apk_path(path), mode);
}

static int hook_unity_stat(const char* path, struct stat* st) {
    return stat(remap_apk_path(path), st);
}

static int hook_unity_lstat(const char* path, struct stat* st) {
    return lstat(remap_apk_path(path), st);
}

static int hook_unity_access(const char* path, int mode) {
    return access(remap_apk_path(path), mode);
}

static int patch_got_slot(void** slot, void* detour) {
    long page = sysconf(_SC_PAGESIZE);
    if (page <= 0) page = 4096;
    uintptr_t start = (uintptr_t)slot & ~((uintptr_t)page - 1);
    if (mprotect((void*)start, (size_t)page, PROT_READ | PROT_WRITE) != 0) {
        return 0;
    }
    *slot = detour;
    return 1;
}

static int patch_rela_table(Elf64_Addr base, const Elf64_Rela* rela, size_t rela_sz,
                            const Elf64_Sym* symtab, const char* strtab) {
    if (!rela || rela_sz == 0 || !symtab || !strtab) return 0;
    size_t n = rela_sz / sizeof(Elf64_Rela);
    int patched = 0;
    for (size_t i = 0; i < n; i++) {
        uint32_t rtype = ELF64_R_TYPE(rela[i].r_info);
        if (rtype != R_AARCH64_JUMP_SLOT && rtype != R_AARCH64_GLOB_DAT) continue;
        uint32_t sym_idx = ELF64_R_SYM(rela[i].r_info);
        const char* sname = strtab + symtab[sym_idx].st_name;
        void* detour = NULL;
        if (strcmp(sname, "open") == 0) detour = (void*)hook_unity_open;
        else if (strcmp(sname, "fopen") == 0) detour = (void*)hook_unity_fopen;
        else if (strcmp(sname, "stat") == 0) detour = (void*)hook_unity_stat;
        else if (strcmp(sname, "lstat") == 0) detour = (void*)hook_unity_lstat;
        else if (strcmp(sname, "access") == 0) detour = (void*)hook_unity_access;
        if (detour) {
            void** slot = (void**)(base + rela[i].r_offset);
            if (patch_got_slot(slot, detour)) {
                patched++;
            }
        }
    }
    return patched;
}

static int phdr_cb_patch_libunity(struct dl_phdr_info* info, size_t size, void* data) {
    (void)size;
    int* total_out = (int*)data;
    if (!info->dlpi_name) return 0;
    size_t nlen = strlen(info->dlpi_name);
    if (nlen < 11 || strcmp(info->dlpi_name + nlen - 11, "libunity.so") != 0) return 0;

    Elf64_Addr base = info->dlpi_addr;
    const Elf64_Dyn* dyn = NULL;
    for (int i = 0; i < info->dlpi_phnum; i++) {
        if (info->dlpi_phdr[i].p_type == PT_DYNAMIC) {
            dyn = (const Elf64_Dyn*)(base + info->dlpi_phdr[i].p_vaddr);
            break;
        }
    }
    if (!dyn) return 1;

    uintptr_t symtab_v = 0, strtab_v = 0, jmprel_v = 0, rela_v = 0;
    size_t pltrelsz = 0, relasz = 0;
    for (; dyn->d_tag != DT_NULL; dyn++) {
        switch (dyn->d_tag) {
            case DT_SYMTAB:   symtab_v = (uintptr_t)dyn->d_un.d_ptr; break;
            case DT_STRTAB:   strtab_v = (uintptr_t)dyn->d_un.d_ptr; break;
            case DT_JMPREL:   jmprel_v = (uintptr_t)dyn->d_un.d_ptr; break;
            case DT_PLTRELSZ: pltrelsz = (size_t)dyn->d_un.d_val; break;
            case DT_RELA:     rela_v   = (uintptr_t)dyn->d_un.d_ptr; break;
            case DT_RELASZ:   relasz   = (size_t)dyn->d_un.d_val; break;
            default: break;
        }
    }
    if (!symtab_v || !strtab_v) return 1;
    if (symtab_v < base) symtab_v += base;
    if (strtab_v < base) strtab_v += base;
    if (jmprel_v && jmprel_v < base) jmprel_v += base;
    if (rela_v && rela_v < base) rela_v += base;

    const Elf64_Sym* symtab = (const Elf64_Sym*)symtab_v;
    const char* strtab = (const char*)strtab_v;
    int cnt = 0;
    cnt += patch_rela_table(base, (const Elf64_Rela*)jmprel_v, pltrelsz, symtab, strtab);
    cnt += patch_rela_table(base, (const Elf64_Rela*)rela_v, relasz, symtab, strtab);
    *total_out = cnt;
    return 1;
}

static void arm_libunity_vfs_if_needed(const char* unity_path, const char* apk_path, const char* core_zip) {
    if (g_unity_vfs_hooked) return;
    if (!core_zip || core_zip[0] == '\0' || !plat_file_exists(core_zip)) {
        plat_log("[v6hook] libunity VFS stays on native JP base.apk (lang=%s core_zip=%s)",
                 g_hcfg.lang, core_zip ? core_zip : "");
        return;
    }
    snprintf(g_apk_path, sizeof(g_apk_path), "%s", apk_path ? apk_path : "");
    snprintf(g_core_zip_path, sizeof(g_core_zip_path), "%s", core_zip);

    void* uh = NULL;
    if (unity_path && unity_path[0] != '\0') uh = dlopen(unity_path, RTLD_NOW | RTLD_GLOBAL);
    if (!uh) uh = dlopen("libunity.so", RTLD_NOW | RTLD_GLOBAL);
    if (!uh) {
        plat_log("[v6hook] WARN dlopen libunity.so failed (%s): %s", unity_path ? unity_path : "", dlerror());
        return;
    }
    int patched = 0;
    dl_iterate_phdr(phdr_cb_patch_libunity, &patched);
    g_unity_vfs_hooked = (patched > 0) ? 1 : 0;
    plat_log("[v6hook] Patched %d libunity.so GOT/PLT slots (apk=%s -> core_zip=%s)",
             patched, g_apk_path, g_core_zip_path);
}

// ---- 4. One-Shot Synchronous il2cpp_init / il2cpp_init_utf16 Intercept ----
typedef int (*fn_il2cpp_init)(const char* domain_name);
typedef int (*fn_il2cpp_init_utf16)(const uint16_t* domain_name);

static pthread_mutex_t g_init_mu = PTHREAD_MUTEX_INITIALIZER;
static volatile int g_armed = 0;
static void* g_il2cpp_handle = NULL;
static void* g_fn_il2cpp_init = NULL;
static void* g_fn_il2cpp_init_utf16 = NULL;
static uint8_t g_orig_init_bytes[16];
static uint8_t g_orig_init16_bytes[16];
static int g_patched_init = 0;
static int g_patched_init16 = 0;

static void restore_il2cpp_init_prologues_locked(void) {
    if (g_patched_init && g_fn_il2cpp_init) {
        patch_code(g_fn_il2cpp_init, g_orig_init_bytes, sizeof(g_orig_init_bytes));
        g_patched_init = 0;
    }
    if (g_patched_init16 && g_fn_il2cpp_init_utf16) {
        patch_code(g_fn_il2cpp_init_utf16, g_orig_init16_bytes, sizeof(g_orig_init16_bytes));
        g_patched_init16 = 0;
    }
}

static int hook_il2cpp_init(const char* domain_name) {
    pthread_mutex_lock(&g_init_mu);
    restore_il2cpp_init_prologues_locked();
    pthread_mutex_unlock(&g_init_mu);
    plat_log("[v6hook] il2cpp_init intercepted synchronously on UnityMain");
    int ret = ((fn_il2cpp_init)g_fn_il2cpp_init)(domain_name);
    if (ret) hook_common_install_all(g_il2cpp_handle);
    return ret;
}

static int hook_il2cpp_init_utf16(const uint16_t* domain_name) {
    pthread_mutex_lock(&g_init_mu);
    restore_il2cpp_init_prologues_locked();
    pthread_mutex_unlock(&g_init_mu);
    plat_log("[v6hook] il2cpp_init_utf16 intercepted synchronously on UnityMain");
    int ret = ((fn_il2cpp_init_utf16)g_fn_il2cpp_init_utf16)(domain_name);
    if (ret) hook_common_install_all(g_il2cpp_handle);
    return ret;
}

static void apply_str_arg(JNIEnv* env, jstring js, char* dst, size_t dst_sz, int strip_slash) {
    if (!js) return;
    const char* s = (*env)->GetStringUTFChars(env, js, NULL);
    if (s) {
        if (s[0] != '\0') {
            snprintf(dst, dst_sz, "%s", s);
            if (strip_slash) {
                size_t len = strlen(dst);
                while (len > 1 && dst[len - 1] == '/') dst[--len] = '\0';
            }
        }
        (*env)->ReleaseStringUTFChars(env, js, s);
    }
}

JNIEXPORT void JNICALL Java_com_legeclo_offline_NativeHook_armUnityInit(
        JNIEnv* env, jclass cls, jint port, jstring lang, jstring extDir,
        jint hideRedDots, jint skipOpeningMovie, jstring il2cppPath, jstring unityPath, jstring apkPath, jstring langCoreZip) {
    (void)cls;
    if (!g_jvm && env) {
        (*env)->GetJavaVM(env, &g_jvm);
    }
    if (env && !g_bootstrap_cls) {
        jclass local = (*env)->FindClass(env, "com/legeclo/offline/OfflineBootstrap");
        if (local) {
            g_bootstrap_cls = (jclass)(*env)->NewGlobalRef(env, local);
            (*env)->DeleteLocalRef(env, local);
            if (g_bootstrap_cls) {
                g_open_console_mid = (*env)->GetStaticMethodID(env, g_bootstrap_cls, "openConsoleFromNative", "()V");
            }
        }
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionClear(env);
        }
    }
    snprintf(g_hcfg.platform, sizeof(g_hcfg.platform), "dgs");
    if (port > 0 && port < 65536) g_hcfg.port = (int)port;
    apply_str_arg(env, lang, g_hcfg.lang, sizeof(g_hcfg.lang), 0);
    apply_str_arg(env, extDir, g_hcfg.assets_root, sizeof(g_hcfg.assets_root), 1);
    snprintf(g_hcfg.archive_dir, sizeof(g_hcfg.archive_dir), "%s", g_hcfg.assets_root);
    g_hcfg.hide_red_dots = hideRedDots ? 1 : 0;
    g_hcfg.skip_opening_movie = skipOpeningMovie ? 1 : 0;

    if (hook_common_is_installed()) {
        plat_log("[v6hook] Hooks already installed; refreshed runtime config lang=%s hide_red_dots=%d skip_op=%d",
                 g_hcfg.lang, g_hcfg.hide_red_dots, g_hcfg.skip_opening_movie);
        return;
    }

    if (!__sync_bool_compare_and_swap(&g_armed, 0, 1)) return;

    char unity_buf[512] = "";
    char apk_buf[512] = "";
    char zip_buf[512] = "";
    apply_str_arg(env, unityPath, unity_buf, sizeof(unity_buf), 0);
    apply_str_arg(env, apkPath, apk_buf, sizeof(apk_buf), 0);
    apply_str_arg(env, langCoreZip, zip_buf, sizeof(zip_buf), 0);
    if (strcmp(g_hcfg.lang, "ja") != 0 && zip_buf[0] != '\0') {
        arm_libunity_vfs_if_needed(unity_buf, apk_buf, zip_buf);
    }

    char lib_buf[512] = "";
    apply_str_arg(env, il2cppPath, lib_buf, sizeof(lib_buf), 0);
    void* h = NULL;
    if (lib_buf[0] != '\0') h = dlopen(lib_buf, RTLD_NOW | RTLD_GLOBAL);
    if (!h) h = dlopen("libil2cpp.so", RTLD_NOW | RTLD_GLOBAL);
    if (!h) {
        plat_log("[v6hook] ERROR Failed to dlopen libil2cpp.so (%s): %s", lib_buf, dlerror());
        g_armed = 0;
        return;
    }
    g_il2cpp_handle = h;
    g_fn_il2cpp_init = dlsym(h, "il2cpp_init");
    g_fn_il2cpp_init_utf16 = dlsym(h, "il2cpp_init_utf16");

    pthread_mutex_lock(&g_init_mu);
    if (g_fn_il2cpp_init) {
        memcpy(g_orig_init_bytes, g_fn_il2cpp_init, sizeof(g_orig_init_bytes));
        g_patched_init = plat_patch_jmp(g_fn_il2cpp_init, (void*)hook_il2cpp_init);
    }
    if (g_fn_il2cpp_init_utf16) {
        memcpy(g_orig_init16_bytes, g_fn_il2cpp_init_utf16, sizeof(g_orig_init16_bytes));
        g_patched_init16 = plat_patch_jmp(g_fn_il2cpp_init_utf16, (void*)hook_il2cpp_init_utf16);
    }
    pthread_mutex_unlock(&g_init_mu);
    plat_log("[v6hook] Armed synchronous il2cpp_init=%p(ok=%d) utf16=%p(ok=%d)",
             g_fn_il2cpp_init, g_patched_init, g_fn_il2cpp_init_utf16, g_patched_init16);
}

JNIEXPORT void JNICALL Java_com_legeclo_offline_NativeHook_updateConfig(
        JNIEnv* env, jclass cls, jstring lang, jint hideRedDots, jint skipOpeningMovie) {
    (void)cls;
    apply_str_arg(env, lang, g_hcfg.lang, sizeof(g_hcfg.lang), 0);
    g_hcfg.hide_red_dots = hideRedDots ? 1 : 0;
    g_hcfg.skip_opening_movie = skipOpeningMovie ? 1 : 0;
    plat_log("[v6hook] Updated runtime config -> lang=%s hide_red_dots=%d skip_op=%d",
             g_hcfg.lang, g_hcfg.hide_red_dots, g_hcfg.skip_opening_movie);
}
