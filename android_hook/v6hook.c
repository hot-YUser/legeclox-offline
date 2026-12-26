// Legend Clover X v6.0.0 Offline - Android AArch64 Platform Hook Shell (libv6hook.so)
// Thin ARM64 platform adapter over hook_common/il2cpp_hooks.c + libunity.so APK VFS switcher.
#define _GNU_SOURCE
#include <android/log.h>
#include <arpa/inet.h>
#include <dlfcn.h>
#include <elf.h>
#include <errno.h>
#include <fcntl.h>
#include <jni.h>
#include <link.h>
#include <netinet/in.h>
#include <netinet/tcp.h>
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

extern void hook_common_on_config_updated(void);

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

// Trampoline pool for ARM64 inline hooks that call the original function.
// Each 64B slot holds: 4 relocated prologue insns (16B) + ldr x16,#8; br x16; .quad resume (16B)
// + up to 4 relocated 64-bit ADRP/ADR literal targets (32B).
static pthread_mutex_t g_tramp_mu = PTHREAD_MUTEX_INITIALIZER;
static uint8_t* g_tramp_pool = NULL;
static size_t   g_tramp_pool_sz = 0;
static size_t   g_tramp_used = 0;

int plat_patch_hook(void* target, void* detour, void** orig_out) {
    if (!target || !detour || !orig_out) return 0;
    *orig_out = NULL;

    const uint32_t* orig = (const uint32_t*)target;
    uint32_t tramp_insns[6];
    uint64_t lits[4] = { 0, 0, 0, 0 };
    int lit_cnt = 0;

    for (int i = 0; i < 4; i++) {
        uint32_t insn = orig[i];
        // Refuse < 16B leaf/thunk functions (RET / RETAA / RETAB anywhere in first 16B)
        if (insn == 0xD65F03C0U || insn == 0xD65F0FFFU || insn == 0xD65F0BFFU) {
            plat_log("[v6hook] REFUSED hook at %p: function < 16B (RET at +%d)", target, i * 4);
            return 0;
        }
        // Relocate ADRP / ADR into PC-relative literal load LDR Xd, [PC, #delta]
        if ((insn & 0x9F000000U) == 0x90000000U || (insn & 0x9F000000U) == 0x10000000U) {
            int is_adrp = ((insn & 0x80000000U) != 0);
            uint32_t rd = insn & 0x1FU;
            if (rd == 31U) {
                tramp_insns[i] = 0xD503201FU; // NOP
            } else {
                uint32_t immlo = (insn >> 29) & 0x3U;
                uint32_t immhi = (insn >> 5) & 0x7FFFFU;
                int64_t imm21 = (int64_t)((immhi << 2) | immlo);
                if (imm21 & (1LL << 20)) imm21 |= ~((1LL << 21) - 1);
                uint64_t pc = (uint64_t)(uintptr_t)target + (uint64_t)(i * 4);
                uint64_t abs_addr = is_adrp
                    ? ((pc & ~0xFFFULL) + (uint64_t)(imm21 << 12))
                    : (pc + (uint64_t)imm21);
                int lit_idx = lit_cnt++;
                lits[lit_idx] = abs_addr;
                // Literal sits at byte offset (32 + lit_idx * 8); instruction sits at (i * 4)
                uint32_t delta_words = (uint32_t)((32 + lit_idx * 8 - i * 4) / 4);
                tramp_insns[i] = 0x58000000U | ((delta_words & 0x7FFFFU) << 5) | rd;
            }
            continue;
        }
        // Refuse unsupported PC-relative branches or literal loads in first 16B
        if ((insn & 0x7C000000U) == 0x14000000U || // B / BL
            (insn & 0xFF000010U) == 0x54000000U || // B.cond
            (insn & 0x7E000000U) == 0x34000000U || // CBZ / CBNZ
            (insn & 0x7E000000U) == 0x36000000U || // TBZ / TBNZ
            (insn & 0x3B000000U) == 0x18000000U) { // LDR (literal)
            plat_log("[v6hook] REFUSED hook at %p: unsupported PC-relative insn 0x%08x at +%d",
                     target, insn, i * 4);
            return 0;
        }
        tramp_insns[i] = insn;
    }

    pthread_mutex_lock(&g_tramp_mu);
    long page = sysconf(_SC_PAGESIZE);
    if (page <= 0) page = 4096;
    if (!g_tramp_pool) {
        void* p = mmap(NULL, (size_t)page, PROT_READ | PROT_WRITE | PROT_EXEC,
                       MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (p == MAP_FAILED) {
            pthread_mutex_unlock(&g_tramp_mu);
            plat_log("[v6hook] mmap trampoline pool failed");
            return 0;
        }
        g_tramp_pool = (uint8_t*)p;
        g_tramp_pool_sz = (size_t)page;
        g_tramp_used = 0;
    }
    if (g_tramp_used + 64 > g_tramp_pool_sz) {
        pthread_mutex_unlock(&g_tramp_mu);
        plat_log("[v6hook] trampoline pool exhausted");
        return 0;
    }

    uint8_t* slot = g_tramp_pool + g_tramp_used;
    // Keep PROT_EXEC intact while writing so concurrent threads executing earlier trampolines never SIGSEGV.
    if (mprotect(g_tramp_pool, g_tramp_pool_sz, PROT_READ | PROT_WRITE | PROT_EXEC) != 0) {
        pthread_mutex_unlock(&g_tramp_mu);
        plat_log("[v6hook] mprotect RWX trampoline pool failed");
        return 0;
    }
    tramp_insns[4] = 0x58000050U; // ldr x16, #8
    tramp_insns[5] = 0xD61F0200U; // br x16
    uint64_t resume_va = (uint64_t)(uintptr_t)target + 16ULL;
    memcpy(slot, tramp_insns, 24);
    memcpy(slot + 24, &resume_va, 8);
    memcpy(slot + 32, lits, 32);
    __builtin___clear_cache((char*)slot, (char*)slot + 64);
    if (mprotect(g_tramp_pool, g_tramp_pool_sz, PROT_READ | PROT_EXEC) != 0) {
        pthread_mutex_unlock(&g_tramp_mu);
        plat_log("[v6hook] mprotect RX trampoline pool failed");
        return 0;
    }

    if (!plat_patch_jmp(target, detour)) {
        pthread_mutex_unlock(&g_tramp_mu);
        return 0;
    }
    g_tramp_used += 64;
    pthread_mutex_unlock(&g_tramp_mu);
    *orig_out = (void*)slot;
    return 1;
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

static pthread_mutex_t g_cfg_mu = PTHREAD_MUTEX_INITIALIZER;

void plat_cfg_lock(void) {
    pthread_mutex_lock(&g_cfg_mu);
}

void plat_cfg_unlock(void) {
    pthread_mutex_unlock(&g_cfg_mu);
}

void plat_get_hcfg_snapshot(HookConfig* out) {
    if (!out) return;
    pthread_mutex_lock(&g_cfg_mu);
    memcpy(out, &g_hcfg, sizeof(HookConfig));
    pthread_mutex_unlock(&g_cfg_mu);
}

static int get_cfg_port(void) {
    pthread_mutex_lock(&g_cfg_mu);
    int port = g_hcfg.port;
    pthread_mutex_unlock(&g_cfg_mu);
    return port;
}

static int send_all_posix(int fd, const void* buf, size_t len) {
    const uint8_t* data = (const uint8_t*)buf;
    int flags = 0;
#ifdef MSG_NOSIGNAL
    flags = MSG_NOSIGNAL;
#endif
    size_t sent = 0;
    while (sent < len) {
        ssize_t n = send(fd, data + sent, len - sent, flags);
        if (n < 0) {
            if (errno == EINTR) continue;
            return 0;
        }
        if (n == 0) return 0;
        sent += (size_t)n;
    }
    return 1;
}

static int parse_http_status_code(const char* raw, size_t hdr_len) {
    size_t p = 0;
    while (p < hdr_len && raw[p] != ' ' && raw[p] != '\r' && raw[p] != '\n') p++;
    while (p < hdr_len && raw[p] == ' ') p++;
    if (p >= hdr_len || raw[p] < '0' || raw[p] > '9') return -1;
    int sc = 0;
    while (p < hdr_len && raw[p] >= '0' && raw[p] <= '9') {
        sc = sc * 10 + (int)(raw[p] - '0');
        p++;
    }
    return sc;
}

int plat_http_local(const char* method, const char* path, const char* body_json, char* resp_buf, size_t resp_cap) {
    if (!method || !path || !resp_buf || resp_cap == 0) return -1;
    resp_buf[0] = '\0';
    int port = get_cfg_port();
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    int nodelay = 1;
    setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &nodelay, sizeof(nodelay));
    struct timeval tv;
    tv.tv_sec = 2;
    tv.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((uint16_t)port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(fd, (struct sockaddr*)&addr, sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }
    size_t blen = body_json ? strlen(body_json) : 0;
    char req[2048];
    int n = snprintf(req, sizeof(req),
        "%s %s HTTP/1.0\r\nHost: 127.0.0.1:%d\r\nContent-Type: application/json\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n",
        method, path, port, blen);
    if (n <= 0 || (size_t)n >= sizeof(req) ||
        !send_all_posix(fd, req, (size_t)n) ||
        (blen > 0 && !send_all_posix(fd, body_json, blen))) {
        close(fd);
        return -1;
    }

    size_t cap = resp_cap + 2048;
    char* raw = (char*)malloc(cap);
    if (!raw) { close(fd); return -1; }
    size_t tot = 0;
    while (tot + 1 < cap) {
        ssize_t r = recv(fd, raw + tot, cap - 1 - tot, 0);
        if (r < 0) {
            if (errno == EINTR) continue;
            break;
        }
        if (r == 0) break;
        tot += (size_t)r;
    }
    raw[tot] = '\0';
    close(fd);

    char* body = strstr(raw, "\r\n\r\n");
    if (!body) { free(raw); return -1; }
    int status = parse_http_status_code(raw, (size_t)(body - raw));
    if (status < 200 || status >= 300) {
        free(raw);
        return -1;
    }
    body += 4;
    size_t out_len = tot - (size_t)(body - raw);
    if (out_len >= resp_cap) out_len = resp_cap - 1;
    memcpy(resp_buf, body, out_len);
    resp_buf[out_len] = '\0';
    free(raw);
    return (int)out_len;
}

int plat_http_post_bin(const char* path, const uint8_t* in_body, size_t in_len, uint8_t** out_body, size_t* out_len) {
    if (out_body) *out_body = NULL;
    if (out_len) *out_len = 0;
    if (!path || (in_len > 0 && !in_body)) return -1;

    int port = get_cfg_port();
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    int nodelay = 1;
    setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &nodelay, sizeof(nodelay));
    struct timeval tv;
    tv.tv_sec = 3;
    tv.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((uint16_t)port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(fd, (struct sockaddr*)&addr, sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }

    char hdr[1024];
    int hlen = snprintf(hdr, sizeof(hdr),
        "POST %s HTTP/1.0\r\nHost: 127.0.0.1:%d\r\nContent-Type: application/octet-stream\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n",
        path, port, in_len);
    if (hlen <= 0 || (size_t)hlen >= sizeof(hdr) ||
        !send_all_posix(fd, hdr, (size_t)hlen) ||
        (in_len > 0 && !send_all_posix(fd, in_body, in_len))) {
        close(fd);
        return -1;
    }

    const size_t max_cap = 16U * 1024U * 1024U;
    size_t cap = 8192;
    uint8_t* raw = (uint8_t*)malloc(cap);
    if (!raw) { close(fd); return -1; }

    size_t tot = 0;
    int hdr_parsed = 0;
    size_t body_off = 0;
    int status = -1;
    int has_clen = 0;
    size_t clen = 0;

    for (;;) {
        if (tot == cap) {
            if (cap >= max_cap) { free(raw); close(fd); return -1; }
            size_t next_cap = cap * 2;
            if (next_cap > max_cap) next_cap = max_cap;
            uint8_t* nb = (uint8_t*)realloc(raw, next_cap);
            if (!nb) { free(raw); close(fd); return -1; }
            raw = nb;
            cap = next_cap;
        }
        ssize_t r = recv(fd, raw + tot, cap - tot, 0);
        if (r < 0) {
            if (errno == EINTR) continue;
            break;
        }
        if (r == 0) break;
        tot += (size_t)r;

        if (!hdr_parsed && tot >= 4) {
            for (size_t i = 0; i + 3 < tot; i++) {
                if (raw[i] == '\r' && raw[i + 1] == '\n' && raw[i + 2] == '\r' && raw[i + 3] == '\n') {
                    size_t hdr_end = i;
                    body_off = i + 4;
                    hdr_parsed = 1;
                    // Parse status code from first line
                    status = parse_http_status_code((const char*)raw, hdr_end);
                    // Parse Content-Length header case-insensitively
                    size_t ls = 0;
                    while (ls < hdr_end) {
                        size_t le = ls;
                        while (le < hdr_end && raw[le] != '\r' && raw[le] != '\n') le++;
                        if (le - ls >= 15 && STRNCASECMP((const char*)(raw + ls), "Content-Length:", 15) == 0) {
                            size_t q = ls + 15;
                            while (q < le && (raw[q] == ' ' || raw[q] == '\t')) q++;
                            size_t val = 0;
                            int any = 0;
                            while (q < le && raw[q] >= '0' && raw[q] <= '9') {
                                any = 1;
                                if (val > (max_cap / 10)) { val = max_cap + 1; break; }
                                val = val * 10 + (size_t)(raw[q] - '0');
                                q++;
                            }
                            if (any && val <= max_cap) {
                                has_clen = 1;
                                clen = val;
                            }
                        }
                        ls = le;
                        while (ls < hdr_end && (raw[ls] == '\r' || raw[ls] == '\n')) ls++;
                    }
                    break;
                }
            }
        }
        if (hdr_parsed && has_clen && (tot - body_off) >= clen) {
            break;
        }
    }
    close(fd);

    if (!hdr_parsed || status <= 0) {
        free(raw);
        return -1;
    }
    size_t body_len = tot - body_off;
    if (has_clen) {
        if (body_len < clen) {
            free(raw);
            return -1;
        }
        body_len = clen;
    }
    if (status == 200 && body_len > 0 && out_body && out_len) {
        if (body_off > 0) memmove(raw, raw + body_off, body_len);
        *out_body = raw;
        *out_len = body_len;
        return status;
    }
    free(raw);
    return status;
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
        char lang_snap[sizeof(g_hcfg.lang)];
        pthread_mutex_lock(&g_cfg_mu);
        memcpy(lang_snap, g_hcfg.lang, sizeof(lang_snap));
        pthread_mutex_unlock(&g_cfg_mu);
        lang_snap[sizeof(lang_snap) - 1] = '\0';
        plat_log("[v6hook] libunity VFS stays on native JP base.apk (lang=%s core_zip=%s)",
                 lang_snap, core_zip ? core_zip : "");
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
    char lang_buf[sizeof(g_hcfg.lang)] = "";
    char ext_buf[sizeof(g_hcfg.assets_root)] = "";
    apply_str_arg(env, lang, lang_buf, sizeof(lang_buf), 0);
    apply_str_arg(env, extDir, ext_buf, sizeof(ext_buf), 1);
    lang_buf[sizeof(lang_buf) - 1] = '\0';
    ext_buf[sizeof(ext_buf) - 1] = '\0';

    char lang_snap[sizeof(g_hcfg.lang)] = "";
    pthread_mutex_lock(&g_cfg_mu);
    snprintf(g_hcfg.platform, sizeof(g_hcfg.platform), "dgs");
    if (port > 0 && port < 65536) g_hcfg.port = (int)port;
    if (lang_buf[0] != '\0') memcpy(g_hcfg.lang, lang_buf, sizeof(g_hcfg.lang));
    if (ext_buf[0] != '\0') {
        memcpy(g_hcfg.assets_root, ext_buf, sizeof(g_hcfg.assets_root));
        memcpy(g_hcfg.archive_dir, ext_buf, sizeof(g_hcfg.archive_dir));
    }
    g_hcfg.hide_red_dots = hideRedDots ? 1 : 0;
    g_hcfg.skip_opening_movie = skipOpeningMovie ? 1 : 0;
    memcpy(lang_snap, g_hcfg.lang, sizeof(lang_snap));
    pthread_mutex_unlock(&g_cfg_mu);
    hook_common_on_config_updated();

    if (hook_common_is_installed()) {
        plat_log("[v6hook] Hooks already installed; refreshed runtime config lang=%s hide_red_dots=%d skip_op=%d",
                 lang_snap, hideRedDots ? 1 : 0, skipOpeningMovie ? 1 : 0);
        return;
    }

    if (!__sync_bool_compare_and_swap(&g_armed, 0, 1)) return;

    char unity_buf[512] = "";
    char apk_buf[512] = "";
    char zip_buf[512] = "";
    apply_str_arg(env, unityPath, unity_buf, sizeof(unity_buf), 0);
    apply_str_arg(env, apkPath, apk_buf, sizeof(apk_buf), 0);
    apply_str_arg(env, langCoreZip, zip_buf, sizeof(zip_buf), 0);
    if (strcmp(lang_snap, "ja") != 0 && zip_buf[0] != '\0') {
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
    char lang_buf[sizeof(g_hcfg.lang)] = "";
    apply_str_arg(env, lang, lang_buf, sizeof(lang_buf), 0);
    lang_buf[sizeof(lang_buf) - 1] = '\0';

    char lang_snap[sizeof(g_hcfg.lang)] = "";
    int hide_val = hideRedDots ? 1 : 0;
    int skip_val = skipOpeningMovie ? 1 : 0;
    pthread_mutex_lock(&g_cfg_mu);
    if (lang_buf[0] != '\0') memcpy(g_hcfg.lang, lang_buf, sizeof(g_hcfg.lang));
    g_hcfg.hide_red_dots = hide_val;
    g_hcfg.skip_opening_movie = skip_val;
    memcpy(lang_snap, g_hcfg.lang, sizeof(lang_snap));
    pthread_mutex_unlock(&g_cfg_mu);
    hook_common_on_config_updated();

    plat_log("[v6hook] Updated runtime config -> lang=%s hide_red_dots=%d skip_op=%d",
             lang_snap, hide_val, skip_val);
}
