// Legend Clover X v6.0.0 Offline - Windows x64 Platform Hook Shell (version.dll)
// Thin Win64 platform adapter over hook_common/il2cpp_hooks.c + localized core IAT VFS redirect.
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <shellapi.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "../hook_common/hook_platform.h"

// ---- 1. Forward all 17 system version.dll exports ----
#define DEFINE_PROXY(name) \
    void* orig_##name = NULL; \
    __attribute__((naked)) void proxy_##name(void) { \
        __asm__ volatile("jmp *orig_" #name "(%%rip)" ::: "memory"); \
    }

DEFINE_PROXY(GetFileVersionInfoA)
DEFINE_PROXY(GetFileVersionInfoByHandle)
DEFINE_PROXY(GetFileVersionInfoExA)
DEFINE_PROXY(GetFileVersionInfoExW)
DEFINE_PROXY(GetFileVersionInfoSizeA)
DEFINE_PROXY(GetFileVersionInfoSizeExA)
DEFINE_PROXY(GetFileVersionInfoSizeExW)
DEFINE_PROXY(GetFileVersionInfoSizeW)
DEFINE_PROXY(GetFileVersionInfoW)
DEFINE_PROXY(VerFindFileA)
DEFINE_PROXY(VerFindFileW)
DEFINE_PROXY(VerInstallFileA)
DEFINE_PROXY(VerInstallFileW)
DEFINE_PROXY(VerLanguageNameA)
DEFINE_PROXY(VerLanguageNameW)
DEFINE_PROXY(VerQueryValueA)
DEFINE_PROXY(VerQueryValueW)

static HMODULE g_real_version = NULL;

static void load_real_version(void) {
    if (g_real_version) return;
    wchar_t sysdir[MAX_PATH];
    UINT n = GetSystemDirectoryW(sysdir, MAX_PATH);
    if (n == 0 || n + 16 >= MAX_PATH) return;
    wcscat(sysdir, L"\\version.dll");
    g_real_version = LoadLibraryW(sysdir);
    if (!g_real_version) return;
#define LOAD_FN(name) orig_##name = (void*)GetProcAddress(g_real_version, #name)
    LOAD_FN(GetFileVersionInfoA);
    LOAD_FN(GetFileVersionInfoByHandle);
    LOAD_FN(GetFileVersionInfoExA);
    LOAD_FN(GetFileVersionInfoExW);
    LOAD_FN(GetFileVersionInfoSizeA);
    LOAD_FN(GetFileVersionInfoSizeExA);
    LOAD_FN(GetFileVersionInfoSizeExW);
    LOAD_FN(GetFileVersionInfoSizeW);
    LOAD_FN(GetFileVersionInfoW);
    LOAD_FN(VerFindFileA);
    LOAD_FN(VerFindFileW);
    LOAD_FN(VerInstallFileA);
    LOAD_FN(VerInstallFileW);
    LOAD_FN(VerLanguageNameA);
    LOAD_FN(VerLanguageNameW);
    LOAD_FN(VerQueryValueA);
    LOAD_FN(VerQueryValueW);
#undef LOAD_FN
}

// ---- 2. Logging & Platform Primitives ----
static char g_base_dir[512] = {0};
static FILE* g_log = NULL;

void plat_log(const char* fmt, ...) {
    if (!g_log) return;
    va_list ap;
    va_start(ap, fmt);
    vfprintf(g_log, fmt, ap);
    fprintf(g_log, "\n");
    fflush(g_log);
    va_end(ap);
}

void* plat_dlsym(void* lib, const char* name) {
    return (void*)GetProcAddress((HMODULE)lib, name);
}

static int patch_bytes(void* addr, const void* data, size_t len) {
    DWORD old_prot = 0;
    if (!VirtualProtect(addr, len, PAGE_EXECUTE_READWRITE, &old_prot)) {
        plat_log("[v6hook] VirtualProtect failed at %p err=%lu", addr, GetLastError());
        return 0;
    }
    memcpy(addr, data, len);
    FlushInstructionCache(GetCurrentProcess(), addr, len);
    VirtualProtect(addr, len, old_prot, &old_prot);
    return 1;
}

int plat_patch_jmp(void* target, void* detour) {
    uint8_t stub[12];
    stub[0] = 0x48; // mov rax, imm64
    stub[1] = 0xB8;
    uint64_t dst = (uint64_t)(uintptr_t)detour;
    memcpy(stub + 2, &dst, 8);
    stub[10] = 0xFF; // jmp rax
    stub[11] = 0xE0;
    return patch_bytes(target, stub, sizeof(stub));
}

// Minimal strict Win64 prologue instruction length decoder (no RIP-relative / branch / RET allowed)
static int x64_prologue_insn_len(const uint8_t* p) {
    int idx = 0;
    int has_66 = 0;
    if (p[idx] == 0x66) { has_66 = 1; idx++; }
    int rex = 0;
    if ((p[idx] & 0xF0) == 0x40) { rex = p[idx]; idx++; }
    uint8_t op = p[idx++];
    if (op >= 0x50 && op <= 0x5F) return idx; // push/pop r64
    if (op == 0x90) return idx;               // nop
    if (op >= 0xB8 && op <= 0xBF) {           // mov r32/r64, imm32/imm64
        return idx + ((rex & 0x08) ? 8 : (has_66 ? 2 : 4));
    }
    int imm_bytes = -1;
    if (op == 0x89 || op == 0x8B || op == 0x85 || op == 0x31 || op == 0x33 ||
        op == 0x8D || op == 0x01 || op == 0x03 || op == 0x29 || op == 0x2B) {
        imm_bytes = 0;
    } else if (op == 0x83 || op == 0xC1) {
        imm_bytes = 1;
    } else if (op == 0x81 || op == 0xC7) {
        imm_bytes = has_66 ? 2 : 4;
    }
    if (imm_bytes < 0) return -1;
    uint8_t modrm = p[idx++];
    uint8_t mod = (modrm >> 6) & 3;
    uint8_t rm  = modrm & 7;
    if (mod == 0 && rm == 5) return -1; // RIP-relative addressing not relocated
    if (mod != 3 && rm == 4) {
        uint8_t sib = p[idx++];
        if (mod == 0 && (sib & 7) == 5) idx += 4;
    }
    if (mod == 1) idx += 1;
    else if (mod == 2) idx += 4;
    return idx + imm_bytes;
}

static uint8_t* g_tramp_pool = NULL;
static size_t   g_tramp_pool_sz = 0;
static size_t   g_tramp_used = 0;

int plat_patch_hook(void* target, void* detour, void** orig_out) {
    if (!target || !detour || !orig_out) return 0;
    *orig_out = NULL;

    const uint8_t* src = (const uint8_t*)target;
    int stolen = 0;
    while (stolen < 12) {
        int ilen = x64_prologue_insn_len(src + stolen);
        if (ilen <= 0 || stolen + ilen > 32) {
            plat_log("[v6hook] REFUSED Win64 hook at %p: unsupported prologue byte 0x%02x at +%d",
                     target, src[stolen], stolen);
            return 0;
        }
        stolen += ilen;
    }

    if (!g_tramp_pool) {
        void* p = VirtualAlloc(NULL, 4096, MEM_COMMIT | MEM_RESERVE, PAGE_EXECUTE_READWRITE);
        if (!p) {
            plat_log("[v6hook] VirtualAlloc trampoline pool failed");
            return 0;
        }
        g_tramp_pool = (uint8_t*)p;
        g_tramp_pool_sz = 4096;
        g_tramp_used = 0;
    }
    if (g_tramp_used + 64 > g_tramp_pool_sz) {
        plat_log("[v6hook] trampoline pool exhausted");
        return 0;
    }

    uint8_t* slot = g_tramp_pool + g_tramp_used;
    memcpy(slot, src, (size_t)stolen);
    // jmp qword ptr [rip+0] (14B) - preserves all registers cleanly
    slot[stolen + 0] = 0xFF;
    slot[stolen + 1] = 0x25;
    slot[stolen + 2] = 0x00;
    slot[stolen + 3] = 0x00;
    slot[stolen + 4] = 0x00;
    slot[stolen + 5] = 0x00;
    uint64_t resume_va = (uint64_t)(uintptr_t)target + (uint64_t)stolen;
    memcpy(slot + stolen + 6, &resume_va, 8);
    FlushInstructionCache(GetCurrentProcess(), slot, (size_t)stolen + 14);

    uint8_t patch[32];
    patch[0] = 0x48; // mov rax, imm64
    patch[1] = 0xB8;
    uint64_t dst = (uint64_t)(uintptr_t)detour;
    memcpy(patch + 2, &dst, 8);
    patch[10] = 0xFF; // jmp rax
    patch[11] = 0xE0;
    for (int i = 12; i < stolen; i++) patch[i] = 0x90; // nop padding
    if (!patch_bytes(target, patch, (size_t)stolen)) {
        return 0;
    }
    g_tramp_used += 64;
    *orig_out = (void*)slot;
    return 1;
}

int plat_patch_ret0(void* target) {
    static const uint8_t insn[3] = { 0x31, 0xC0, 0xC3 }; // xor eax, eax; ret
    return patch_bytes(target, insn, sizeof(insn));
}

int plat_patch_ret1(void* target) {
    static const uint8_t insn[6] = { 0xB8, 0x01, 0x00, 0x00, 0x00, 0xC3 }; // mov eax, 1; ret
    return patch_bytes(target, insn, sizeof(insn));
}

int plat_patch_ret_null(void* target) {
    static const uint8_t insn[4] = { 0x48, 0x31, 0xC0, 0xC3 }; // xor rax, rax; ret
    return patch_bytes(target, insn, sizeof(insn));
}

int plat_patch_ret_void(void* target) {
    static const uint8_t insn = 0xC3; // ret
    return patch_bytes(target, &insn, 1);
}

int plat_file_exists(const char* path) {
    DWORD a = GetFileAttributesA(path);
    return (a != INVALID_FILE_ATTRIBUTES) && !(a & FILE_ATTRIBUTE_DIRECTORY);
}

void plat_delete_file(const char* path) {
    DeleteFileA(path);
}

void plat_open_console(void) {
    char url[128];
    snprintf(url, sizeof(url), "http://127.0.0.1:%d/", g_hcfg.port);
    ShellExecuteA(NULL, "open", url, NULL, NULL, SW_SHOWNORMAL);
}

int plat_http_local(const char* method, const char* path, const char* body_json, char* resp_buf, size_t resp_cap) {
    if (!resp_buf || resp_cap == 0) return -1;
    resp_buf[0] = '\0';
    static int wsa_ok = 0;
    if (!wsa_ok) {
        WSADATA wd;
        if (WSAStartup(MAKEWORD(2, 2), &wd) == 0) wsa_ok = 1;
    }
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) return -1;
    DWORD tv = 2000;
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char*)&tv, sizeof(tv));
    setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, (const char*)&tv, sizeof(tv));

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((u_short)g_hcfg.port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(s, (struct sockaddr*)&addr, sizeof(addr)) != 0) {
        closesocket(s);
        return -1;
    }
    size_t blen = body_json ? strlen(body_json) : 0;
    char req[2048];
    int n = snprintf(req, sizeof(req),
        "%s %s HTTP/1.0\r\nHost: 127.0.0.1:%d\r\nContent-Type: application/json\r\nContent-Length: %zu\r\n\r\n",
        method, path, g_hcfg.port, blen);
    if (n > 0) send(s, req, n, 0);
    if (blen > 0) send(s, body_json, (int)blen, 0);

    size_t cap = resp_cap + 2048;
    char* raw = (char*)malloc(cap);
    if (!raw) { closesocket(s); return -1; }
    size_t tot = 0;
    while (tot + 1 < cap) {
        int r = recv(s, raw + tot, (int)(cap - 1 - tot), 0);
        if (r <= 0) break;
        tot += (size_t)r;
    }
    raw[tot] = '\0';
    closesocket(s);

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

static int send_all_win(SOCKET s, const uint8_t* data, size_t len) {
    size_t sent = 0;
    while (sent < len) {
        size_t chunk = len - sent;
        if (chunk > 65536) chunk = 65536;
        int n = send(s, (const char*)(data + sent), (int)chunk, 0);
        if (n <= 0) return 0;
        sent += (size_t)n;
    }
    return 1;
}

int plat_http_post_bin(const char* path, const uint8_t* in_body, size_t in_len, uint8_t** out_body, size_t* out_len) {
    if (out_body) *out_body = NULL;
    if (out_len) *out_len = 0;
    if (!path || (in_len > 0 && !in_body)) return -1;

    static int wsa_bin_ok = 0;
    if (!wsa_bin_ok) {
        WSADATA wd;
        if (WSAStartup(MAKEWORD(2, 2), &wd) == 0) wsa_bin_ok = 1;
    }
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) return -1;
    DWORD tv = 3000;
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char*)&tv, sizeof(tv));
    setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, (const char*)&tv, sizeof(tv));

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((u_short)g_hcfg.port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(s, (struct sockaddr*)&addr, sizeof(addr)) != 0) {
        closesocket(s);
        return -1;
    }

    char hdr[1024];
    int hlen = snprintf(hdr, sizeof(hdr),
        "POST %s HTTP/1.0\r\nHost: 127.0.0.1:%d\r\nContent-Type: application/octet-stream\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n",
        path, g_hcfg.port, in_len);
    if (hlen <= 0 || (size_t)hlen >= sizeof(hdr) ||
        !send_all_win(s, (const uint8_t*)hdr, (size_t)hlen) ||
        (in_len > 0 && !send_all_win(s, in_body, in_len))) {
        closesocket(s);
        return -1;
    }

    const size_t max_cap = 16U * 1024U * 1024U;
    size_t cap = 8192;
    uint8_t* raw = (uint8_t*)malloc(cap);
    if (!raw) { closesocket(s); return -1; }

    size_t tot = 0;
    int hdr_parsed = 0;
    size_t body_off = 0;
    int status = -1;
    int has_clen = 0;
    size_t clen = 0;

    for (;;) {
        if (tot == cap) {
            if (cap >= max_cap) { free(raw); closesocket(s); return -1; }
            size_t next_cap = cap * 2;
            if (next_cap > max_cap) next_cap = max_cap;
            uint8_t* nb = (uint8_t*)realloc(raw, next_cap);
            if (!nb) { free(raw); closesocket(s); return -1; }
            raw = nb;
            cap = next_cap;
        }
        size_t avail = cap - tot;
        if (avail > 65536) avail = 65536;
        int r = recv(s, (char*)(raw + tot), (int)avail, 0);
        if (r <= 0) break;
        tot += (size_t)r;

        if (!hdr_parsed && tot >= 4) {
            for (size_t i = 0; i + 3 < tot; i++) {
                if (raw[i] == '\r' && raw[i + 1] == '\n' && raw[i + 2] == '\r' && raw[i + 3] == '\n') {
                    size_t hdr_end = i;
                    body_off = i + 4;
                    hdr_parsed = 1;
                    size_t p = 0;
                    while (p < hdr_end && raw[p] != ' ' && raw[p] != '\r' && raw[p] != '\n') p++;
                    while (p < hdr_end && raw[p] == ' ') p++;
                    if (p < hdr_end && raw[p] >= '0' && raw[p] <= '9') {
                        int sc = 0;
                        while (p < hdr_end && raw[p] >= '0' && raw[p] <= '9') {
                            sc = sc * 10 + (int)(raw[p] - '0');
                            p++;
                        }
                        status = sc;
                    }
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
    closesocket(s);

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

// ---- 3. Windows-Specific Hook: DmmGamesPlayerCommandLineArgs.Parse ----
static size_t g_dgp_off_openid = 0;
static size_t g_dgp_off_token = 0;

static void hook_DmmGamesPlayerCommandLineArgs_Parse(void* self, void* args, void* prefix, void* method) {
    (void)args; (void)prefix; (void)method;
    if (g_dgp_off_openid) *(void**)((uint8_t*)self + g_dgp_off_openid) = p_string_new("100001");
    if (g_dgp_off_token)  *(void**)((uint8_t*)self + g_dgp_off_token)  = p_string_new("offline-token");
    plat_log("[v6hook] DmmGamesPlayerCommandLineArgs.Parse populated offline OpenId/AccessToken");
}

void plat_install_os_hooks(void* app_img) {
    void* dgp_cls = p_class_from_name(app_img, "Base.ServiceProvider.Iap.Dgp", "DmmGamesPlayerCommandLineArgs");
    if (dgp_cls) {
        void* f1 = p_class_get_field_from_name(dgp_cls, "<OpenId>k__BackingField");
        void* f2 = p_class_get_field_from_name(dgp_cls, "<AccessToken>k__BackingField");
        if (f1) g_dgp_off_openid = p_field_get_offset(f1);
        if (f2) g_dgp_off_token  = p_field_get_offset(f2);
        void* mi = p_class_get_method_from_name(dgp_cls, "Parse", 2);
        if (mi && *(void**)mi) {
            int ok = plat_patch_jmp(*(void**)mi, (void*)hook_DmmGamesPlayerCommandLineArgs_Parse);
            plat_log("[v6hook] Hooked DmmGamesPlayerCommandLineArgs.Parse ok=%d", ok);
        }
    }
}

// ---- 4. INI Config & Localized Core File Resolver ----
static wchar_t g_w_data_u3d[MAX_PATH * 2] = {0};
static wchar_t g_w_global_meta[MAX_PATH * 2] = {0};
static int g_logged_u3d = 0;
static int g_logged_meta = 0;

static void norm_slashes(char* s) {
    for (char* p = s; *p; p++) if (*p == '\\') *p = '/';
    size_t n = strlen(s);
    while (n > 1 && s[n - 1] == '/') s[--n] = '\0';
}

static void resolve_pc_core_file(const char* folder, const char* filename, wchar_t* out_w, size_t out_cnt) {
    out_w[0] = L'\0';
    char cand[1024];
    const char* roots[3] = { g_hcfg.assets_root, g_base_dir, g_hcfg.data_dir };
    const char* fmts[3] = {
        "%s/winr/core_lang/%s/%s",
        "%score_lang/pc/%s/%s",
        "%s/generated/core_lang/pc/%s/%s"
    };
    for (int i = 0; i < 3; i++) {
        if (!roots[i] || roots[i][0] == '\0') continue;
        snprintf(cand, sizeof(cand), fmts[i], roots[i], folder, filename);
        for (char* p = cand; *p; p++) if (*p == '/') *p = '\\';
        if (plat_file_exists(cand)) {
            int n = MultiByteToWideChar(CP_UTF8, 0, cand, -1, out_w, (int)out_cnt);
            if (n > 0) {
                plat_log("[v6hook] Localized PC core %s (%s) -> %s", filename, folder, cand);
                return;
            }
        }
    }
    plat_log("[v6hook] WARN localized PC core %s not found for %s (using JP 5.1.0)", filename, folder);
}

static void init_config(HMODULE self) {
    snprintf(g_hcfg.platform, sizeof(g_hcfg.platform), "winr");
    g_hcfg.port = 18590;
    snprintf(g_hcfg.lang, sizeof(g_hcfg.lang), "ja");
    g_hcfg.hide_red_dots = 1;
    g_hcfg.skip_opening_movie = 0;

    char path[MAX_PATH];
    DWORD len = GetModuleFileNameA(self, path, MAX_PATH);
    if (len > 0 && len < MAX_PATH) {
        char* slash = strrchr(path, '\\');
        if (slash) *(slash + 1) = '\0';
        snprintf(g_base_dir, sizeof(g_base_dir), "%s", path);
    }
    char log_path[640];
    snprintf(log_path, sizeof(log_path), "%slegeclo_hook.log", g_base_dir);
    g_log = fopen(log_path, "w");

    snprintf(g_hcfg.assets_root, sizeof(g_hcfg.assets_root), "%.500sassets", g_base_dir);
    snprintf(g_hcfg.archive_dir, sizeof(g_hcfg.archive_dir), "$LEGECLO_ARCHIVE_DIR");
    snprintf(g_hcfg.data_dir, sizeof(g_hcfg.data_dir), "$LEGECLO_OFFLINE_DIR");

    char ini_path[640];
    snprintf(ini_path, sizeof(ini_path), "%slegeclo_offline.ini", g_base_dir);
    FILE* f = fopen(ini_path, "r");
    if (f) {
        char line[512];
        while (fgets(line, sizeof(line), f)) {
            char* nl = strpbrk(line, "\r\n");
            if (nl) *nl = '\0';
            if (strncmp(line, "port=", 5) == 0) {
                int p = atoi(line + 5);
                if (p > 0 && p < 65536) g_hcfg.port = p;
            } else if (strncmp(line, "lang=", 5) == 0) {
                snprintf(g_hcfg.lang, sizeof(g_hcfg.lang), "%.31s", line + 5);
            } else if (strncmp(line, "hide_red_dots=", 14) == 0) {
                g_hcfg.hide_red_dots = atoi(line + 14);
            } else if (strncmp(line, "skip_opening_movie=", 19) == 0) {
                g_hcfg.skip_opening_movie = atoi(line + 19) ? 1 : 0;
            } else if (strncmp(line, "assets_root=", 12) == 0) {
                snprintf(g_hcfg.assets_root, sizeof(g_hcfg.assets_root), "%.511s", line + 12);
            } else if (strncmp(line, "archive_dir=", 12) == 0) {
                snprintf(g_hcfg.archive_dir, sizeof(g_hcfg.archive_dir), "%.511s", line + 12);
            } else if (strncmp(line, "data_dir=", 9) == 0) {
                snprintf(g_hcfg.data_dir, sizeof(g_hcfg.data_dir), "%.511s", line + 9);
            }
        }
        fclose(f);
    }
    norm_slashes(g_hcfg.assets_root);
    norm_slashes(g_hcfg.archive_dir);
    norm_slashes(g_hcfg.data_dir);
    snprintf(g_hcfg.local_res_dir, sizeof(g_hcfg.local_res_dir), "%slegeclox_cl_Data/resource", g_base_dir);
    norm_slashes(g_hcfg.local_res_dir);

    plat_log("[v6hook] init dir=%s port=%d lang=%s hide_red_dots=%d skip_op=%d assets=%s archive=%s data=%s",
             g_base_dir, g_hcfg.port, g_hcfg.lang, g_hcfg.hide_red_dots, g_hcfg.skip_opening_movie,
             g_hcfg.assets_root, g_hcfg.archive_dir, g_hcfg.data_dir);

    int is_tw = (strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0);
    int is_en = (strcmp(g_hcfg.lang, "en") == 0 || strcmp(g_hcfg.lang, "EN") == 0);
    if (is_tw || is_en) {
        const char* folder = is_tw ? "zh-TW" : "en";
        resolve_pc_core_file(folder, "data.unity3d", g_w_data_u3d, MAX_PATH * 2);
        resolve_pc_core_file(folder, "global-metadata.dat", g_w_global_meta, MAX_PATH * 2);
    }
}

// ---- 5. Synchronous IAT Hooks (UnityPlayer.dll + GameAssembly.dll) ----
typedef FARPROC (WINAPI *fn_GetProcAddress)(HMODULE, LPCSTR);
typedef int (*fn_il2cpp_init)(const char* domain_name);
typedef int (*fn_il2cpp_init_utf16)(const uint16_t* domain_name);

static fn_GetProcAddress g_real_GetProcAddress = NULL;
static HMODULE g_ga_module = NULL;
static fn_il2cpp_init g_orig_il2cpp_init = NULL;
static fn_il2cpp_init_utf16 g_orig_il2cpp_init_utf16 = NULL;

static int wpath_ends_with_file(const wchar_t* path, const wchar_t* fname) {
    if (!path || !fname) return 0;
    size_t pl = wcslen(path);
    size_t fl = wcslen(fname);
    if (pl < fl) return 0;
    if (pl > fl) {
        wchar_t prev = path[pl - fl - 1];
        if (prev != L'\\' && prev != L'/') return 0;
    }
    return _wcsicmp(path + pl - fl, fname) == 0;
}

static const wchar_t* remap_core_wpath(const wchar_t* orig) {
    if (!orig) return orig;
    if (g_w_data_u3d[0] && wpath_ends_with_file(orig, L"data.unity3d")) {
        if (!g_logged_u3d) {
            g_logged_u3d = 1;
            plat_log("[v6hook] Redirected data.unity3d -> localized core (%s)", g_hcfg.lang);
        }
        return g_w_data_u3d;
    }
    if (g_w_global_meta[0] && wpath_ends_with_file(orig, L"global-metadata.dat")) {
        if (!g_logged_meta) {
            g_logged_meta = 1;
            plat_log("[v6hook] Redirected global-metadata.dat -> localized core (%s)", g_hcfg.lang);
        }
        return g_w_global_meta;
    }
    return orig;
}

static HANDLE WINAPI hook_CreateFileW(
    LPCWSTR lpFileName, DWORD dwDesiredAccess, DWORD dwShareMode,
    LPSECURITY_ATTRIBUTES lpSecurityAttributes, DWORD dwCreationDisposition,
    DWORD dwFlagsAndAttributes, HANDLE hTemplateFile) {
    return CreateFileW(remap_core_wpath(lpFileName), dwDesiredAccess, dwShareMode,
                       lpSecurityAttributes, dwCreationDisposition, dwFlagsAndAttributes, hTemplateFile);
}

static DWORD WINAPI hook_GetFileAttributesW(LPCWSTR lpFileName) {
    return GetFileAttributesW(remap_core_wpath(lpFileName));
}

static BOOL WINAPI hook_GetFileAttributesExW(LPCWSTR lpFileName, GET_FILEEX_INFO_LEVELS fInfoLevelId, LPVOID lpFileInformation) {
    return GetFileAttributesExW(remap_core_wpath(lpFileName), fInfoLevelId, lpFileInformation);
}

static int install_module_iat_hooks(HMODULE target_mod, int hook_gpa, int hook_fs);

static int hook_il2cpp_init(const char* domain_name) {
    if (g_ga_module && g_w_global_meta[0]) {
        int n = install_module_iat_hooks(g_ga_module, 0, 1);
        plat_log("[v6hook] GameAssembly.dll fs IAT patched slots=%d", n);
    }
    plat_log("[v6hook] il2cpp_init intercepted on tid=%lu", GetCurrentThreadId());
    int ret = g_orig_il2cpp_init ? g_orig_il2cpp_init(domain_name) : 0;
    if (ret) hook_common_install_all((void*)g_ga_module);
    return ret;
}

static int hook_il2cpp_init_utf16(const uint16_t* domain_name) {
    if (g_ga_module && g_w_global_meta[0]) {
        int n = install_module_iat_hooks(g_ga_module, 0, 1);
        plat_log("[v6hook] GameAssembly.dll fs IAT patched slots=%d", n);
    }
    plat_log("[v6hook] il2cpp_init_utf16 intercepted on tid=%lu", GetCurrentThreadId());
    int ret = g_orig_il2cpp_init_utf16 ? g_orig_il2cpp_init_utf16(domain_name) : 0;
    if (ret) hook_common_install_all((void*)g_ga_module);
    return ret;
}

static FARPROC WINAPI hook_GetProcAddress(HMODULE hMod, LPCSTR lpProcName) {
    FARPROC orig = g_real_GetProcAddress ? g_real_GetProcAddress(hMod, lpProcName) : GetProcAddress(hMod, lpProcName);
    if (!orig || ((uintptr_t)lpProcName >> 16) == 0) return orig;
    if (strcmp(lpProcName, "il2cpp_init_utf16") == 0) {
        g_ga_module = hMod;
        g_orig_il2cpp_init_utf16 = (fn_il2cpp_init_utf16)(void*)orig;
        return (FARPROC)(void*)hook_il2cpp_init_utf16;
    }
    if (strcmp(lpProcName, "il2cpp_init") == 0) {
        g_ga_module = hMod;
        g_orig_il2cpp_init = (fn_il2cpp_init)(void*)orig;
        return (FARPROC)(void*)hook_il2cpp_init;
    }
    return orig;
}

static int install_module_iat_hooks(HMODULE target_mod, int hook_gpa, int hook_fs) {
    if (!target_mod) return 0;
    uint8_t* base = (uint8_t*)target_mod;
    IMAGE_DOS_HEADER* dos = (IMAGE_DOS_HEADER*)base;
    if (dos->e_magic != IMAGE_DOS_SIGNATURE) return 0;
    IMAGE_NT_HEADERS* nt = (IMAGE_NT_HEADERS*)(base + dos->e_lfanew);
    if (nt->Signature != IMAGE_NT_SIGNATURE) return 0;
    IMAGE_DATA_DIRECTORY dir = nt->OptionalHeader.DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT];
    if (dir.VirtualAddress == 0 || dir.Size == 0) return 0;

    IMAGE_IMPORT_DESCRIPTOR* desc = (IMAGE_IMPORT_DESCRIPTOR*)(base + dir.VirtualAddress);
    int patched = 0;
    for (; desc->Name != 0; desc++) {
        const char* dll_name = (const char*)(base + desc->Name);
        if (_stricmp(dll_name, "KERNEL32.dll") != 0 &&
            _strnicmp(dll_name, "api-ms-win-core-libraryloader", 29) != 0 &&
            _strnicmp(dll_name, "api-ms-win-core-file", 20) != 0) {
            continue;
        }
        IMAGE_THUNK_DATA* oft = (IMAGE_THUNK_DATA*)(base + (desc->OriginalFirstThunk ? desc->OriginalFirstThunk : desc->FirstThunk));
        IMAGE_THUNK_DATA* ft  = (IMAGE_THUNK_DATA*)(base + desc->FirstThunk);
        for (; oft->u1.AddressOfData != 0; oft++, ft++) {
            if (IMAGE_SNAP_BY_ORDINAL(oft->u1.Ordinal)) continue;
            IMAGE_IMPORT_BY_NAME* ibn = (IMAGE_IMPORT_BY_NAME*)(base + oft->u1.AddressOfData);
            const char* fn = (const char*)ibn->Name;
            void* replacement = NULL;
            if (hook_gpa && strcmp(fn, "GetProcAddress") == 0) {
                if (!g_real_GetProcAddress) {
                    g_real_GetProcAddress = (fn_GetProcAddress)(uintptr_t)ft->u1.Function;
                }
                replacement = (void*)hook_GetProcAddress;
            } else if (hook_fs && strcmp(fn, "CreateFileW") == 0) {
                replacement = (void*)hook_CreateFileW;
            } else if (hook_fs && strcmp(fn, "GetFileAttributesW") == 0) {
                replacement = (void*)hook_GetFileAttributesW;
            } else if (hook_fs && strcmp(fn, "GetFileAttributesExW") == 0) {
                replacement = (void*)hook_GetFileAttributesExW;
            }
            if (replacement) {
                DWORD old_prot = 0;
                if (VirtualProtect(&ft->u1.Function, sizeof(ft->u1.Function), PAGE_READWRITE, &old_prot)) {
                    ft->u1.Function = (ULONGLONG)(uintptr_t)replacement;
                    VirtualProtect(&ft->u1.Function, sizeof(ft->u1.Function), old_prot, &old_prot);
                    patched++;
                }
            }
        }
    }
    return patched;
}

static int is_game_process(void) {
    char exe[MAX_PATH];
    DWORD n = GetModuleFileNameA(NULL, exe, MAX_PATH);
    if (n == 0 || n >= MAX_PATH) return 0;
    const char* base = strrchr(exe, '\\');
    base = base ? (base + 1) : exe;
    return (_stricmp(base, "legeclox_cl.exe") == 0);
}

BOOL WINAPI DllMain(HINSTANCE hinst, DWORD reason, LPVOID reserved) {
    (void)reserved;
    if (reason == DLL_PROCESS_ATTACH) {
        DisableThreadLibraryCalls(hinst);
        load_real_version();
        if (is_game_process()) {
            init_config(hinst);
            HMODULE up = GetModuleHandleW(L"UnityPlayer.dll");
            int need_fs = (g_w_data_u3d[0] != L'\0' || g_w_global_meta[0] != L'\0');
            int slots = install_module_iat_hooks(up, 1, need_fs);
            plat_log("[v6hook] DllMain UnityPlayer=%p iat_slots=%d need_fs=%d", (void*)up, slots, need_fs);
        }
    } else if (reason == DLL_PROCESS_DETACH) {
        if (g_log) { fclose(g_log); g_log = NULL; }
    }
    return TRUE;
}
