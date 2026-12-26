// Legend Clover X v6 Offline - Windows x64 Platform Hook Shell (version.dll)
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

// ---- 1. Forward all 17 system version.dll exports (lazy, thread-safe, no LoadLibrary in DllMain) ----
static HMODULE g_real_version = NULL;
static INIT_ONCE g_real_ver_once = INIT_ONCE_STATIC_INIT;

#define DEFINE_PROXY(name) \
    void* volatile orig_##name = NULL; \
    __attribute__((naked)) void proxy_##name(void) { \
        __asm__ volatile( \
            "movq orig_" #name "(%%rip), %%rax\n\t" \
            "testq %%rax, %%rax\n\t" \
            "jz 1f\n\t" \
            "jmp *%%rax\n\t" \
            "1:\n\t" \
            "pushq %%rcx\n\t" \
            "pushq %%rdx\n\t" \
            "pushq %%r8\n\t" \
            "pushq %%r9\n\t" \
            "subq $0x28, %%rsp\n\t" \
            "call legeclo_ensure_real_version\n\t" \
            "addq $0x28, %%rsp\n\t" \
            "popq %%r9\n\t" \
            "popq %%r8\n\t" \
            "popq %%rdx\n\t" \
            "popq %%rcx\n\t" \
            "movq orig_" #name "(%%rip), %%rax\n\t" \
            "testq %%rax, %%rax\n\t" \
            "jz 2f\n\t" \
            "jmp *%%rax\n\t" \
            "2:\n\t" \
            "xorl %%eax, %%eax\n\t" \
            "ret\n\t" \
            ::: "memory" \
        ); \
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

static BOOL CALLBACK init_real_version_cb(PINIT_ONCE once, PVOID param, PVOID* ctx) {
    (void)once; (void)param; (void)ctx;
    wchar_t sysdir[MAX_PATH];
    UINT n = GetSystemDirectoryW(sysdir, MAX_PATH);
    if (n == 0 || n + 16 >= MAX_PATH) return TRUE;
    wcscat(sysdir, L"\\version.dll");
    HMODULE h = LoadLibraryW(sysdir);
    if (!h) return TRUE;
    g_real_version = h;
#define LOAD_FN(name) InterlockedExchangePointer((PVOID*)&orig_##name, (PVOID)GetProcAddress(h, #name))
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
    return TRUE;
}

void __attribute__((noinline, used)) legeclo_ensure_real_version(void) {
    InitOnceExecuteOnce(&g_real_ver_once, init_real_version_cb, NULL, NULL);
}

// ---- 2. UTF-8 <-> Wide Helpers, Logging & Platform Primitives ----
static char g_base_dir[1024] = {0};
static wchar_t g_base_dir_w[1024] = {0};
static HINSTANCE g_self_hinst = NULL;
static FILE* g_log = NULL;
static SRWLOCK g_log_lock = SRWLOCK_INIT;
static SRWLOCK g_cfg_lock = SRWLOCK_INIT;
static volatile LONG g_log_shutting_down = 0;

void plat_cfg_lock(void) {
    AcquireSRWLockExclusive(&g_cfg_lock);
}

void plat_cfg_unlock(void) {
    ReleaseSRWLockExclusive(&g_cfg_lock);
}

void plat_get_hcfg_snapshot(HookConfig* out) {
    if (!out) return;
    AcquireSRWLockShared(&g_cfg_lock);
    memcpy(out, &g_hcfg, sizeof(HookConfig));
    ReleaseSRWLockShared(&g_cfg_lock);
}

static int utf8_to_wide(const char* src, wchar_t* dst, int dst_cnt) {
    if (!dst || dst_cnt <= 0) return 0;
    dst[0] = L'\0';
    if (!src || src[0] == '\0') return 0;
    int n = MultiByteToWideChar(CP_UTF8, 0, src, -1, dst, dst_cnt);
    if (n <= 0) {
        dst[0] = L'\0';
        return 0;
    }
    return n - 1;
}

static int utf8_to_wide_path(const char* src, wchar_t* dst, int dst_cnt) {
    int n = utf8_to_wide(src, dst, dst_cnt);
    if (n <= 0) return 0;
    for (int i = 0; i < n; i++) {
        if (dst[i] == L'/') dst[i] = L'\\';
    }
    return n;
}

static int wide_to_utf8(const wchar_t* src, char* dst, int dst_cnt) {
    if (!dst || dst_cnt <= 0) return 0;
    dst[0] = '\0';
    if (!src || src[0] == L'\0') return 0;
    int n = WideCharToMultiByte(CP_UTF8, 0, src, -1, dst, dst_cnt, NULL, NULL);
    if (n <= 0) {
        dst[0] = '\0';
        return 0;
    }
    return n - 1;
}

void plat_log(const char* fmt, ...) {
    if (InterlockedCompareExchange(&g_log_shutting_down, 0, 0) != 0) return;
    AcquireSRWLockExclusive(&g_log_lock);
    if (!g_log_shutting_down && g_log) {
        va_list ap;
        va_start(ap, fmt);
        vfprintf(g_log, fmt, ap);
        fprintf(g_log, "\n");
        fflush(g_log);
        va_end(ap);
    }
    ReleaseSRWLockExclusive(&g_log_lock);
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

// Decode one x86_64 instruction length for <12B short-function safety scanning.
// Returns: >0 = instruction byte length; -2 = function terminator (RET/RETF/INT3/UD2); 0 = unrecognized.
static int x64_scan_insn_len(const uint8_t* p) {
    int idx = 0;
    int has_66 = 0;
    int rex = 0;
    // Consume legacy prefixes
    for (int k = 0; k < 4; k++) {
        uint8_t b = p[idx];
        if (b == 0x66) { has_66 = 1; idx++; }
        else if (b == 0x67 || b == 0xF2 || b == 0xF3 || b == 0xF0 ||
                 b == 0x2E || b == 0x3E || b == 0x26 || b == 0x36 || b == 0x64 || b == 0x65) {
            idx++;
        } else {
            break;
        }
    }
    if ((p[idx] & 0xF0) == 0x40) { rex = p[idx++]; }
    uint8_t op = p[idx++];

    // Function terminators / inter-function padding
    if (op == 0xC3 || op == 0xC2 || op == 0xCB || op == 0xCA || op == 0xCC) {
        return -2;
    }
    if (op >= 0x50 && op <= 0x5F) return idx; // push/pop r64
    if (op == 0x90) return idx;               // nop
    if (op >= 0xB0 && op <= 0xB7) return idx + 1;
    if (op >= 0xB8 && op <= 0xBF) {
        return idx + ((rex & 0x08) ? 8 : (has_66 ? 2 : 4));
    }
    if ((op >= 0x70 && op <= 0x7F) || op == 0xEB || op == 0x6A || op == 0xA8) return idx + 1;
    if (op == 0xE8 || op == 0xE9 || op == 0x68 || op == 0xA9) return idx + 4;

    int imm_bytes = -1;
    int need_modrm = 0;
    if (op == 0x0F) {
        uint8_t op2 = p[idx++];
        if (op2 == 0x0B) return -2; // ud2
        if (op2 >= 0x80 && op2 <= 0x8F) return idx + 4; // jcc rel32
        if (op2 == 0x1F || op2 == 0x10 || op2 == 0x11 || op2 == 0x28 || op2 == 0x29 ||
            op2 == 0x2E || op2 == 0x2F || op2 == 0x57 || op2 == 0xAF ||
            op2 == 0xB6 || op2 == 0xB7 || op2 == 0xBE || op2 == 0xBF ||
            (op2 >= 0x40 && op2 <= 0x4F) || (op2 >= 0x90 && op2 <= 0x9F)) {
            need_modrm = 1;
            imm_bytes = 0;
        } else {
            return 0;
        }
    } else if (op == 0x89 || op == 0x8B || op == 0x85 || op == 0x84 || op == 0x88 || op == 0x8A ||
               op == 0x8D || op == 0x63 || op == 0x00 || op == 0x01 || op == 0x02 || op == 0x03 ||
               op == 0x08 || op == 0x09 || op == 0x0A || op == 0x0B || op == 0x20 || op == 0x21 ||
               op == 0x22 || op == 0x23 || op == 0x28 || op == 0x29 || op == 0x2A || op == 0x2B ||
               op == 0x30 || op == 0x31 || op == 0x32 || op == 0x33 || op == 0x38 || op == 0x39 ||
               op == 0x3A || op == 0x3B || op == 0xD1 || op == 0xD3 || op == 0xFE || op == 0xFF) {
        need_modrm = 1;
        imm_bytes = 0;
    } else if (op == 0x80 || op == 0x83 || op == 0xC0 || op == 0xC1 || op == 0xC6 || op == 0x6B) {
        need_modrm = 1;
        imm_bytes = 1;
    } else if (op == 0x81 || op == 0xC7 || op == 0x69) {
        need_modrm = 1;
        imm_bytes = has_66 ? 2 : 4;
    } else if (op == 0xF6 || op == 0xF7) {
        need_modrm = 1;
        uint8_t reg_op = (p[idx] >> 3) & 7;
        if (reg_op == 0 || reg_op == 1) {
            imm_bytes = (op == 0xF6) ? 1 : (has_66 ? 2 : 4);
        } else {
            imm_bytes = 0;
        }
    }

    if (!need_modrm || imm_bytes < 0) return 0;
    uint8_t modrm = p[idx++];
    uint8_t mod = (modrm >> 6) & 3;
    uint8_t rm  = modrm & 7;
    if (mod == 0 && rm == 5) {
        idx += 4; // RIP-relative disp32 (fine for length scan)
    } else {
        if (mod != 3 && rm == 4) {
            uint8_t sib = p[idx++];
            if (mod == 0 && (sib & 7) == 5) idx += 4;
        }
        if (mod == 1) idx += 1;
        else if (mod == 2) idx += 4;
    }
    return idx + imm_bytes;
}

int plat_patch_jmp(void* target, void* detour) {
    if (!target || !detour) return 0;
    // Guard against overwriting past the end of a <12-byte Win64 leaf/thunk function
    const uint8_t* orig = (const uint8_t*)target;
    int off = 0;
    while (off < 12) {
        int ilen = x64_scan_insn_len(orig + off);
        if (ilen == -2) {
            plat_log("[v6hook] REFUSED 12B patch at %p: function < 12B (0x%02x at +%d)",
                     target, orig[off], off);
            return 0;
        }
        if (ilen <= 0) break;
        off += ilen;
    }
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
static volatile LONG g_tramp_lock = 0;

int plat_patch_hook(void* target, void* detour, void** orig_out) {
    if (!target || !detour || !orig_out) return 0;
    *orig_out = NULL;

    const uint8_t* src = (const uint8_t*)target;
    uint8_t tramp_buf[50]; // 64B slot - 14B absolute JMP epilogue
    int stolen = 0;
    int tramp_len = 0;
    while (stolen < 12) {
        // Relocate IL2CPP init-guard: cmp byte ptr [rip+disp32], imm8 (80 3D <disp32> <imm8>, 7B)
        // -> push rax; mov rax, abs_addr; cmp byte ptr [rax], imm8; pop rax (15B, preserves RAX & RFLAGS)
        if (src[stolen] == 0x80 && src[stolen + 1] == 0x3D) {
            if (stolen + 7 > 32 || tramp_len + 15 > (int)sizeof(tramp_buf)) {
                plat_log("[v6hook] REFUSED Win64 hook at %p: RIP-rel CMP overflow at +%d", target, stolen);
                return 0;
            }
            int32_t disp = 0;
            memcpy(&disp, src + stolen + 2, 4);
            uint8_t imm = src[stolen + 6];
            uint64_t abs_addr = (uint64_t)(uintptr_t)(src + stolen + 7) + (uint64_t)(int64_t)disp;
            tramp_buf[tramp_len++] = 0x50; // push rax
            tramp_buf[tramp_len++] = 0x48; // mov rax, imm64
            tramp_buf[tramp_len++] = 0xB8;
            memcpy(tramp_buf + tramp_len, &abs_addr, 8);
            tramp_len += 8;
            tramp_buf[tramp_len++] = 0x80; // cmp byte ptr [rax], imm8
            tramp_buf[tramp_len++] = 0x38;
            tramp_buf[tramp_len++] = imm;
            tramp_buf[tramp_len++] = 0x58; // pop rax
            stolen += 7;
            continue;
        }
        int ilen = x64_prologue_insn_len(src + stolen);
        if (ilen <= 0 || stolen + ilen > 32 || tramp_len + ilen > (int)sizeof(tramp_buf)) {
            plat_log("[v6hook] REFUSED Win64 hook at %p: unsupported prologue byte 0x%02x at +%d",
                     target, src[stolen], stolen);
            return 0;
        }
        memcpy(tramp_buf + tramp_len, src + stolen, (size_t)ilen);
        tramp_len += ilen;
        stolen += ilen;
    }

    while (InterlockedCompareExchange(&g_tramp_lock, 1, 0) != 0) {}

    if (!g_tramp_pool) {
        void* p = VirtualAlloc(NULL, 4096, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE);
        if (!p) {
            InterlockedExchange(&g_tramp_lock, 0);
            plat_log("[v6hook] VirtualAlloc trampoline pool failed");
            return 0;
        }
        g_tramp_pool = (uint8_t*)p;
        g_tramp_pool_sz = 4096;
        g_tramp_used = 0;
    }
    if (g_tramp_used + 64 > g_tramp_pool_sz) {
        InterlockedExchange(&g_tramp_lock, 0);
        plat_log("[v6hook] trampoline pool exhausted");
        return 0;
    }

    DWORD old_prot = 0;
    if (!VirtualProtect(g_tramp_pool, g_tramp_pool_sz, PAGE_EXECUTE_READWRITE, &old_prot)) {
        InterlockedExchange(&g_tramp_lock, 0);
        plat_log("[v6hook] VirtualProtect RWX trampoline pool failed err=%lu", GetLastError());
        return 0;
    }

    uint8_t* slot = g_tramp_pool + g_tramp_used;
    memcpy(slot, tramp_buf, (size_t)tramp_len);
    // jmp qword ptr [rip+0] (14B) - preserves all registers cleanly
    slot[tramp_len + 0] = 0xFF;
    slot[tramp_len + 1] = 0x25;
    slot[tramp_len + 2] = 0x00;
    slot[tramp_len + 3] = 0x00;
    slot[tramp_len + 4] = 0x00;
    slot[tramp_len + 5] = 0x00;
    uint64_t resume_va = (uint64_t)(uintptr_t)target + (uint64_t)stolen;
    memcpy(slot + tramp_len + 6, &resume_va, 8);
    FlushInstructionCache(GetCurrentProcess(), slot, (size_t)tramp_len + 14);

    if (!VirtualProtect(g_tramp_pool, g_tramp_pool_sz, PAGE_EXECUTE_READ, &old_prot)) {
        InterlockedExchange(&g_tramp_lock, 0);
        plat_log("[v6hook] VirtualProtect RX trampoline pool failed err=%lu", GetLastError());
        return 0;
    }

    uint8_t patch[32];
    patch[0] = 0x48; // mov rax, imm64
    patch[1] = 0xB8;
    uint64_t dst = (uint64_t)(uintptr_t)detour;
    memcpy(patch + 2, &dst, 8);
    patch[10] = 0xFF; // jmp rax
    patch[11] = 0xE0;
    for (int i = 12; i < stolen; i++) patch[i] = 0x90; // nop padding
    if (!patch_bytes(target, patch, (size_t)stolen)) {
        InterlockedExchange(&g_tramp_lock, 0);
        return 0;
    }
    g_tramp_used += 64;
    InterlockedExchange(&g_tramp_lock, 0);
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
    wchar_t wpath[1024];
    if (!utf8_to_wide_path(path, wpath, 1024)) return 0;
    DWORD a = GetFileAttributesW(wpath);
    return (a != INVALID_FILE_ATTRIBUTES) && !(a & FILE_ATTRIBUTE_DIRECTORY);
}

void plat_delete_file(const char* path) {
    wchar_t wpath[1024];
    if (!utf8_to_wide_path(path, wpath, 1024)) return;
    DeleteFileW(wpath);
}

static volatile LONG g_wsa_state = 0;

static int ensure_winsock(void) {
    if (g_wsa_state == 2) return 1;
    if (InterlockedCompareExchange(&g_wsa_state, 1, 0) == 0) {
        WSADATA wd;
        if (WSAStartup(MAKEWORD(2, 2), &wd) == 0) {
            InterlockedExchange(&g_wsa_state, 2);
            return 1;
        }
        InterlockedExchange(&g_wsa_state, 0);
        return 0;
    }
    while (g_wsa_state == 1) { SwitchToThread(); }
    return (g_wsa_state == 2);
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

static int connect_loopback_timeout(SOCKET s, int port, DWORD timeout_ms) {
    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((u_short)port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);

    u_long nb = 1;
    if (ioctlsocket(s, FIONBIO, &nb) != 0) {
        return connect(s, (struct sockaddr*)&addr, sizeof(addr)) == 0;
    }

    int rc = connect(s, (struct sockaddr*)&addr, sizeof(addr));
    if (rc != 0) {
        int err = WSAGetLastError();
        if (err != WSAEWOULDBLOCK && err != WSAEINPROGRESS) {
            return 0;
        }
        fd_set wfds;
        fd_set efds;
        FD_ZERO(&wfds);
        FD_SET(s, &wfds);
        FD_ZERO(&efds);
        FD_SET(s, &efds);
        struct timeval tv;
        tv.tv_sec = (long)(timeout_ms / 1000);
        tv.tv_usec = (long)((timeout_ms % 1000) * 1000);
        int sel = select(0, NULL, &wfds, &efds, &tv);
        if (sel <= 0 || FD_ISSET(s, &efds) || !FD_ISSET(s, &wfds)) {
            return 0;
        }
        int so_err = 0;
        int so_len = (int)sizeof(so_err);
        if (getsockopt(s, SOL_SOCKET, SO_ERROR, (char*)&so_err, &so_len) != 0 || so_err != 0) {
            return 0;
        }
    }

    nb = 0;
    ioctlsocket(s, FIONBIO, &nb);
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

static int http_local_request(
    int port, DWORD timeout_ms,
    const char* method, const char* path, const char* body_json,
    char* resp_buf, size_t resp_cap, int* out_status) {
    if (out_status) *out_status = -1;
    if (resp_buf && resp_cap > 0) resp_buf[0] = '\0';
    if (port <= 0 || port >= 65536 || !method || !path) return -1;
    if (!ensure_winsock()) return -1;

    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) return -1;
    int nodelay = 1;
    setsockopt(s, IPPROTO_TCP, TCP_NODELAY, (const char*)&nodelay, sizeof(nodelay));
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char*)&timeout_ms, sizeof(timeout_ms));
    setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, (const char*)&timeout_ms, sizeof(timeout_ms));

    if (!connect_loopback_timeout(s, port, timeout_ms)) {
        closesocket(s);
        return -1;
    }
    size_t blen = body_json ? strlen(body_json) : 0;
    char req[2048];
    int n = snprintf(req, sizeof(req),
        "%s %s HTTP/1.0\r\nHost: 127.0.0.1:%d\r\nContent-Type: application/json\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n",
        method, path, port, blen);
    if (n <= 0 || (size_t)n >= sizeof(req) ||
        !send_all_win(s, (const uint8_t*)req, (size_t)n) ||
        (blen > 0 && !send_all_win(s, (const uint8_t*)body_json, blen))) {
        closesocket(s);
        return -1;
    }

    size_t cap = (resp_cap > 0 ? resp_cap : 256) + 2048;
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
    int status = parse_http_status_code(raw, (size_t)(body - raw));
    if (status <= 0) { free(raw); return -1; }
    if (out_status) *out_status = status;

    body += 4;
    size_t out_len = tot - (size_t)(body - raw);
    if (resp_buf && resp_cap > 0) {
        if (out_len >= resp_cap) out_len = resp_cap - 1;
        memcpy(resp_buf, body, out_len);
        resp_buf[out_len] = '\0';
    } else {
        out_len = 0;
    }
    free(raw);
    return (int)out_len;
}

void plat_open_console(void) {
    int port = g_hcfg.port;
    if (port <= 0 || port >= 65536) port = 18590;
    char resp[256];
    int status = -1;
    if (http_local_request(port, 800, "POST", "/console/api/focus", "{}", resp, sizeof(resp), &status) >= 0 &&
        status == 200) {
        return;
    }
    wchar_t wurl[128];
    swprintf(wurl, 128, L"http://127.0.0.1:%d/ui", port);
    ShellExecuteW(NULL, L"open", wurl, NULL, NULL, SW_SHOWNORMAL);
}

int plat_http_local(const char* method, const char* path, const char* body_json, char* resp_buf, size_t resp_cap) {
    if (!method || !path || !resp_buf || resp_cap == 0) return -1;
    int status = -1;
    int n = http_local_request(g_hcfg.port, 2000, method, path, body_json, resp_buf, resp_cap, &status);
    if (n < 0 || status < 200 || status >= 300) {
        resp_buf[0] = '\0';
        return -1;
    }
    return n;
}

int plat_http_post_bin(const char* path, const uint8_t* in_body, size_t in_len, uint8_t** out_body, size_t* out_len) {
    if (out_body) *out_body = NULL;
    if (out_len) *out_len = 0;
    if (!path || (in_len > 0 && !in_body)) return -1;

    ensure_winsock();
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) return -1;
    int nodelay = 1;
    setsockopt(s, IPPROTO_TCP, TCP_NODELAY, (const char*)&nodelay, sizeof(nodelay));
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
typedef void (*fn_win_gc_wbarrier_set_field)(void* obj, void** targetAddress, void* value);
static fn_win_gc_wbarrier_set_field p_win_gc_wbarrier_set_field = NULL;
static size_t g_dgp_off_openid = 0;
static size_t g_dgp_off_token = 0;
static HMODULE g_ga_module = NULL;

static inline void win_set_managed_field(void* obj, void** slot, void* val) {
    if (!slot) return;
    if (p_win_gc_wbarrier_set_field && obj) {
        p_win_gc_wbarrier_set_field(obj, slot, val);
    } else {
        *slot = val;
    }
}

static void hook_DmmGamesPlayerCommandLineArgs_Parse(void* self, void* args, void* prefix, void* method) {
    (void)args; (void)prefix; (void)method;
    if (!self) return;
    if (g_dgp_off_openid) win_set_managed_field(self, (void**)((uint8_t*)self + g_dgp_off_openid), p_string_new("100001"));
    if (g_dgp_off_token)  win_set_managed_field(self, (void**)((uint8_t*)self + g_dgp_off_token),  p_string_new("offline-token"));
    plat_log("[v6hook] DmmGamesPlayerCommandLineArgs.Parse populated offline OpenId/AccessToken");
}

void plat_install_os_hooks(void* app_img) {
    if (!p_win_gc_wbarrier_set_field && g_ga_module) {
        p_win_gc_wbarrier_set_field = (fn_win_gc_wbarrier_set_field)plat_dlsym((void*)g_ga_module, "il2cpp_gc_wbarrier_set_field");
    }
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
static wchar_t g_w_data_u3d[1024] = {0};
static wchar_t g_w_global_meta[1024] = {0};
static int g_logged_u3d = 0;
static int g_logged_meta = 0;

static void norm_slashes(char* s) {
    for (char* p = s; *p; p++) if (*p == '\\') *p = '/';
    size_t n = strlen(s);
    while (n > 1 && s[n - 1] == '/') s[--n] = '\0';
}

static void resolve_pc_core_file(const char* folder, const char* filename, wchar_t* out_w, size_t out_cnt) {
    out_w[0] = L'\0';
    char cand[1536];
    const char* roots[3] = { g_hcfg.assets_root, g_base_dir, g_hcfg.data_dir };
    const char* fmts[3] = {
        "%s/winr/core_lang/%s/%s",
        "%score_lang/pc/%s/%s",
        "%s/generated/core_lang/pc/%s/%s"
    };
    for (int i = 0; i < 3; i++) {
        if (!roots[i] || roots[i][0] == '\0') continue;
        snprintf(cand, sizeof(cand), fmts[i], roots[i], folder, filename);
        if (utf8_to_wide_path(cand, out_w, (int)out_cnt) > 0) {
            DWORD a = GetFileAttributesW(out_w);
            if (a != INVALID_FILE_ATTRIBUTES && !(a & FILE_ATTRIBUTE_DIRECTORY)) {
                plat_log("[v6hook] Localized PC core %s (%s) -> %s", filename, folder, cand);
                return;
            }
            out_w[0] = L'\0';
        }
    }
    plat_log("[v6hook] WARN localized PC core %s not found for %s (using JP 5.1.0)", filename, folder);
}

static void init_base_dir(HMODULE self) {
    if (g_base_dir_w[0] != L'\0') return;
    wchar_t wpath[1024];
    DWORD wlen = GetModuleFileNameW(self, wpath, 1024);
    if (wlen == 0 || wlen >= 1024) {
        wlen = GetModuleFileNameW(NULL, wpath, 1024);
    }
    if (wlen > 0 && wlen < 1024) {
        wchar_t* slash = wcsrchr(wpath, L'\\');
        wchar_t* fslash = wcsrchr(wpath, L'/');
        if (fslash && (!slash || fslash > slash)) slash = fslash;
        if (slash) *(slash + 1) = L'\0';
        size_t len = wcslen(wpath);
        if (len < 1024) {
            memcpy(g_base_dir_w, wpath, (len + 1) * sizeof(wchar_t));
        }
        wide_to_utf8(wpath, g_base_dir, (int)sizeof(g_base_dir));
    }
}

static int parse_valid_port_ascii(const char* s) {
    if (!s) return 0;
    while (*s == ' ' || *s == '\t') s++;
    if (*s < '0' || *s > '9') return 0;
    int val = 0;
    while (*s >= '0' && *s <= '9') {
        val = val * 10 + (int)(*s - '0');
        if (val > 65535) return 0;
        s++;
    }
    while (*s == ' ' || *s == '\t' || *s == '\r' || *s == '\n') s++;
    if (*s != '\0') return 0;
    return (val >= 1 && val <= 65535) ? val : 0;
}

static int parse_valid_port_wide(const wchar_t* s) {
    if (!s) return 0;
    while (*s == L' ' || *s == L'\t') s++;
    if (*s < L'0' || *s > L'9') return 0;
    int val = 0;
    while (*s >= L'0' && *s <= L'9') {
        val = val * 10 + (int)(*s - L'0');
        if (val > 65535) return 0;
        s++;
    }
    while (*s == L' ' || *s == L'\t' || *s == L'\r' || *s == L'\n') s++;
    if (*s != L'\0') return 0;
    return (val >= 1 && val <= 65535) ? val : 0;
}

static int join_base_dir_w(const wchar_t* rel, wchar_t* out, size_t out_cnt) {
    if (!out || out_cnt == 0) return 0;
    out[0] = L'\0';
    if (!rel || g_base_dir_w[0] == L'\0') return 0;
    size_t blen = wcslen(g_base_dir_w);
    size_t rlen = wcslen(rel);
    if (blen + rlen + 1 > out_cnt) return 0;
    memcpy(out, g_base_dir_w, blen * sizeof(wchar_t));
    memcpy(out + blen, rel, (rlen + 1) * sizeof(wchar_t));
    return 1;
}

static int is_regular_file_w(const wchar_t* path) {
    if (!path || path[0] == L'\0') return 0;
    DWORD attr = GetFileAttributesW(path);
    return (attr != INVALID_FILE_ATTRIBUTES) && !(attr & FILE_ATTRIBUTE_DIRECTORY);
}

static int has_offline_dir(void) {
    wchar_t wdir[1024];
    if (!join_base_dir_w(L"offline", wdir, 1024)) return 0;
    DWORD attr = GetFileAttributesW(wdir);
    return (attr != INVALID_FILE_ATTRIBUTES) && ((attr & FILE_ATTRIBUTE_DIRECTORY) != 0);
}

static FILE* open_offline_ini_read(void) {
    static const wchar_t* const cands[2] = {
        L"offline\\legeclo_offline.ini",
        L"legeclo_offline.ini"
    };
    wchar_t wini[1024];
    for (int i = 0; i < 2; i++) {
        if (join_base_dir_w(cands[i], wini, 1024) && is_regular_file_w(wini)) {
            FILE* f = _wfopen(wini, L"r");
            if (f) return f;
        }
    }
    return NULL;
}

static int resolve_guard_port(int* out_from_env) {
    if (out_from_env) *out_from_env = 0;
    wchar_t wenv[32];
    DWORD elen = GetEnvironmentVariableW(L"LEGECLO_CONSOLE_PORT", wenv, 32);
    if (elen > 0 && elen < 32) {
        int p = parse_valid_port_wide(wenv);
        if (p > 0) {
            if (out_from_env) *out_from_env = 1;
            return p;
        }
    }

    FILE* f = open_offline_ini_read();
    if (f) {
        char line[1024];
        int first = 1;
        int found = 0;
        while (fgets(line, sizeof(line), f)) {
            const char* p = line;
            if (first) {
                first = 0;
                if ((unsigned char)p[0] == 0xEF && (unsigned char)p[1] == 0xBB && (unsigned char)p[2] == 0xBF) {
                    p += 3;
                }
            }
            if (strncmp(p, "port=", 5) == 0) {
                int port = parse_valid_port_ascii(p + 5);
                if (port > 0) {
                    found = port;
                    break;
                }
            }
        }
        fclose(f);
        if (found > 0) return found;
    }
    return 18590;
}

static void init_config(HMODULE self, int override_port) {
    snprintf(g_hcfg.platform, sizeof(g_hcfg.platform), "winr");
    g_hcfg.port = 18590;
    snprintf(g_hcfg.lang, sizeof(g_hcfg.lang), "ja");
    g_hcfg.hide_red_dots = 1;
    g_hcfg.skip_opening_movie = 0;

    init_base_dir(self);
    wchar_t wlog_path[1024];
    const wchar_t* log_rel = has_offline_dir() ? L"offline\\legeclo_hook.log" : L"legeclo_hook.log";
    if (join_base_dir_w(log_rel, wlog_path, 1024)) {
        AcquireSRWLockExclusive(&g_log_lock);
        if (!g_log_shutting_down) {
            if (g_log) fclose(g_log);
            g_log = _wfopen(wlog_path, L"w");
        }
        ReleaseSRWLockExclusive(&g_log_lock);
    }

    snprintf(g_hcfg.assets_root, sizeof(g_hcfg.assets_root), "%.500sassets", g_base_dir);
    g_hcfg.archive_dir[0] = '\0';
    g_hcfg.data_dir[0] = '\0';
    {
        wchar_t wenv[512];
        DWORD elen = GetEnvironmentVariableW(L"LEGECLO_ARCHIVE_DIR", wenv, 512);
        if (elen > 0 && elen < 512) {
            wide_to_utf8(wenv, g_hcfg.archive_dir, (int)sizeof(g_hcfg.archive_dir));
        }
    }

    FILE* f = open_offline_ini_read();
    if (f) {
        char line[1024];
        int first = 1;
        while (fgets(line, sizeof(line), f)) {
            char* p = line;
            if (first) {
                first = 0;
                if ((unsigned char)p[0] == 0xEF && (unsigned char)p[1] == 0xBB && (unsigned char)p[2] == 0xBF) {
                    p += 3;
                }
            }
            char* nl = strpbrk(p, "\r\n");
            if (nl) *nl = '\0';
            if (strncmp(p, "port=", 5) == 0) {
                int port_val = atoi(p + 5);
                if (port_val > 0 && port_val < 65536) g_hcfg.port = port_val;
            } else if (strncmp(p, "lang=", 5) == 0) {
                snprintf(g_hcfg.lang, sizeof(g_hcfg.lang), "%.31s", p + 5);
            } else if (strncmp(p, "hide_red_dots=", 14) == 0) {
                g_hcfg.hide_red_dots = atoi(p + 14);
            } else if (strncmp(p, "skip_opening_movie=", 19) == 0) {
                g_hcfg.skip_opening_movie = atoi(p + 19) ? 1 : 0;
            } else if (strncmp(p, "assets_root=", 12) == 0) {
                snprintf(g_hcfg.assets_root, sizeof(g_hcfg.assets_root), "%.511s", p + 12);
            } else if (strncmp(p, "archive_dir=", 12) == 0) {
                snprintf(g_hcfg.archive_dir, sizeof(g_hcfg.archive_dir), "%.511s", p + 12);
            } else if (strncmp(p, "data_dir=", 9) == 0) {
                snprintf(g_hcfg.data_dir, sizeof(g_hcfg.data_dir), "%.511s", p + 9);
            }
        }
        fclose(f);
    }
    if (override_port > 0 && override_port < 65536) {
        g_hcfg.port = override_port;
    }
    norm_slashes(g_hcfg.assets_root);
    norm_slashes(g_hcfg.archive_dir);
    norm_slashes(g_hcfg.data_dir);
    snprintf(g_hcfg.local_res_dir, sizeof(g_hcfg.local_res_dir), "%.610slegeclox_cl_Data/resource", g_base_dir);
    norm_slashes(g_hcfg.local_res_dir);

    plat_log("[v6hook] init dir=%s port=%d lang=%s hide_red_dots=%d skip_op=%d assets=%s archive=%s data=%s",
             g_base_dir, g_hcfg.port, g_hcfg.lang, g_hcfg.hide_red_dots, g_hcfg.skip_opening_movie,
             g_hcfg.assets_root, g_hcfg.archive_dir, g_hcfg.data_dir);

    int is_tw = (strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0);
    int is_en = (strcmp(g_hcfg.lang, "en") == 0 || strcmp(g_hcfg.lang, "EN") == 0);
    if (is_tw || is_en) {
        const char* folder = is_tw ? "zh-TW" : "en";
        resolve_pc_core_file(folder, "data.unity3d", g_w_data_u3d, 1024);
        resolve_pc_core_file(folder, "global-metadata.dat", g_w_global_meta, 1024);
    }
}

// ---- 5. Synchronous IAT Hooks (UnityPlayer.dll + GameAssembly.dll) ----
typedef FARPROC (WINAPI *fn_GetProcAddress)(HMODULE, LPCSTR);
typedef int (*fn_il2cpp_init)(const char* domain_name);
typedef int (*fn_il2cpp_init_utf16)(const uint16_t* domain_name);

static fn_GetProcAddress g_real_GetProcAddress = NULL;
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

// ---- 6. Loader-Lock-Safe UnityMain2 Entry Guard (Zero Flash Window) ----
typedef int (WINAPI *fn_UnityMain)(HINSTANCE hInst, HINSTANCE hPrev, LPWSTR lpCmdLine, int nShowCmd);
typedef int (WINAPI *fn_MessageBoxW)(HWND hWnd, LPCWSTR lpText, LPCWSTR lpCaption, UINT uType);

static fn_UnityMain g_orig_UnityMain2 = NULL;
static volatile LONG g_guard_entered = 0;

static void show_guard_error_box(const wchar_t* msg) {
    HMODULE u32 = LoadLibraryW(L"user32.dll");
    if (!u32) return;
    fn_MessageBoxW pMessageBoxW = (fn_MessageBoxW)(void*)GetProcAddress(u32, "MessageBoxW");
    if (pMessageBoxW) {
        pMessageBoxW(NULL, msg, L"Legend Clover X Offline", MB_OK | MB_ICONERROR);
    }
}

static int is_safe_token_wchar(wchar_t c) {
    return (c >= L'0' && c <= L'9') ||
           (c >= L'A' && c <= L'Z') ||
           (c >= L'a' && c <= L'z') ||
           c == L'-' || c == L'_';
}

static int json_has_ok_true(const char* s) {
    if (!s) return 0;
    const char* p = s;
    while ((p = strstr(p, "\"ok\"")) != NULL) {
        p += 4;
        while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') p++;
        if (*p != ':') continue;
        p++;
        while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') p++;
        if (strncmp(p, "true", 4) == 0) {
            char next = p[4];
            if (next == '\0' || next == ',' || next == '}' || next == ']' ||
                next == ' ' || next == '\t' || next == '\r' || next == '\n') {
                return 1;
            }
        }
    }
    return 0;
}

static void activate_game_hooks(HMODULE self, int override_port) {
    init_config(self, override_port);
    HMODULE up = GetModuleHandleW(L"UnityPlayer.dll");
    int need_fs = (g_w_data_u3d[0] != L'\0' || g_w_global_meta[0] != L'\0');
    int slots = install_module_iat_hooks(up, 1, need_fs);
    plat_log("[v6hook] activate_game_hooks pid=%lu port=%d UnityPlayer=%p iat_slots=%d need_fs=%d",
             (unsigned long)GetCurrentProcessId(), g_hcfg.port, (void*)up, slots, need_fs);
}

static void handle_unauthorized_launch(int port) {
    // Step A: Try focusing an already-running console launcher window (short 800ms timeout)
    char resp[256];
    int status = -1;
    if (http_local_request(port, 800, "POST", "/console/api/focus", "{}", resp, sizeof(resp), &status) >= 0 &&
        status == 200) {
        ExitProcess(0);
    }

    // Step B: Launch <g_base_dir>\offline\LegecloOffline.exe (fallback: <g_base_dir>\LegecloOffline.exe);
    // otherwise show localized error
    static const wchar_t* const launcher_cands[2] = {
        L"offline\\LegecloOffline.exe",
        L"LegecloOffline.exe"
    };
    wchar_t launcher_exe[1024];
    launcher_exe[0] = L'\0';
    const wchar_t* launcher_label = NULL;
    for (int i = 0; i < 2; i++) {
        if (join_base_dir_w(launcher_cands[i], launcher_exe, 1024) && is_regular_file_w(launcher_exe)) {
            launcher_label = launcher_cands[i];
            break;
        }
        launcher_exe[0] = L'\0';
    }

    if (launcher_label) {
        wchar_t cmdline[1040];
        size_t plen = wcslen(launcher_exe);
        LPWSTR lp_cmd = NULL;
        if (plen + 3 <= 1040) {
            cmdline[0] = L'"';
            memcpy(cmdline + 1, launcher_exe, plen * sizeof(wchar_t));
            cmdline[plen + 1] = L'"';
            cmdline[plen + 2] = L'\0';
            lp_cmd = cmdline;
        }
        STARTUPINFOW si;
        PROCESS_INFORMATION pi;
        memset(&si, 0, sizeof(si));
        memset(&pi, 0, sizeof(pi));
        si.cb = sizeof(si);
        LPCWSTR work_dir = (g_base_dir_w[0] != L'\0') ? g_base_dir_w : NULL;
        if (CreateProcessW(launcher_exe, lp_cmd, NULL, NULL, FALSE, 0, NULL, work_dir, &si, &pi)) {
            CloseHandle(pi.hThread);
            CloseHandle(pi.hProcess);
            ExitProcess(0);
        }

        DWORD err = GetLastError();
        LANGID lid = GetUserDefaultUILanguage();
        wchar_t err_msg[256];
        if (PRIMARYLANGID(lid) == LANG_CHINESE) {
            WORD sub = SUBLANGID(lid);
            if (sub == SUBLANG_CHINESE_SIMPLIFIED || sub == SUBLANG_CHINESE_SINGAPORE) {
                swprintf(err_msg, 256,
                         L"\x65e0\x6cd5\x542f\x52a8 %ls\xff0c\x8bf7\x624b\x52a8\x8fd0\x884c %ls\xff08\x9519\x8bef\x7801\xff1a%lu\xff09\x3002",
                         launcher_label, launcher_label, (unsigned long)err);
            } else {
                swprintf(err_msg, 256,
                         L"\x7121\x6cd5\x555f\x52d5 %ls\xff0c\x8acb\x624b\x52d5\x57f7\x884c %ls\xff08\x932f\x8aa4\x78bc\xff1a%lu\xff09\x3002",
                         launcher_label, launcher_label, (unsigned long)err);
            }
        } else {
            swprintf(err_msg, 256,
                     L"Failed to launch %ls (error %lu). Please run %ls directly.",
                     launcher_label, (unsigned long)err, launcher_label);
        }
        show_guard_error_box(err_msg);
        ExitProcess(1);
    }

    LANGID lid = GetUserDefaultUILanguage();
    if (PRIMARYLANGID(lid) == LANG_CHINESE) {
        WORD sub = SUBLANGID(lid);
        if (sub == SUBLANG_CHINESE_SIMPLIFIED || sub == SUBLANG_CHINESE_SINGAPORE) {
            show_guard_error_box(
                L"\x627e\x4e0d\x5230 offline\\LegecloOffline.exe\xff0c\x8bf7\x786e\x8ba4\x5df2\x5b8c\x6574\x89e3\x538b\x79bb\x7ebf\x7248\x6587\x4ef6\x540e\xff0c\x518d\x4ece offline\\LegecloOffline.exe \x542f\x52a8\x6e38\x620f\x3002");
        } else {
            show_guard_error_box(
                L"\x627e\x4e0d\x5230 offline\\LegecloOffline.exe\xff0c\x8acb\x78ba\x8a8d\x5df2\x5b8c\x6574\x89e3\x58d3\x7e2e\x96e2\x7dda\x7248\x6a94\x6848\x5f8c\xff0c\x518d\x5f9e offline\\LegecloOffline.exe \x555f\x52d5\x904a\x6232\x3002");
        }
    } else {
        show_guard_error_box(
            L"offline\\LegecloOffline.exe was not found. Please make sure the offline package is fully extracted and launch the game via offline\\LegecloOffline.exe.");
    }
    ExitProcess(1);
}

static int WINAPI hook_UnityMain2(HINSTANCE hInst, HINSTANCE hPrev, LPWSTR lpCmdLine, int nShowCmd) {
    if (InterlockedCompareExchange(&g_guard_entered, 1, 0) != 0) {
        return g_orig_UnityMain2 ? g_orig_UnityMain2(hInst, hPrev, lpCmdLine, nShowCmd) : 0;
    }

    init_base_dir(g_self_hinst);
    int port_from_env = 0;
    int port = resolve_guard_port(&port_from_env);

    // Read launch token and immediately scrub from environment to prevent child inheritance / replay
    wchar_t wtoken[256];
    wtoken[0] = L'\0';
    DWORD tlen = GetEnvironmentVariableW(L"LEGECLO_LAUNCH_TOKEN", wtoken, 256);
    SetEnvironmentVariableW(L"LEGECLO_LAUNCH_TOKEN", NULL);

    int authorized = 0;
    if (tlen > 0 && tlen < 256) {
        char token_ascii[256];
        int valid = 1;
        for (DWORD i = 0; i < tlen; i++) {
            if (!is_safe_token_wchar(wtoken[i])) {
                valid = 0;
                break;
            }
            token_ascii[i] = (char)wtoken[i];
        }
        token_ascii[tlen] = '\0';

        if (valid) {
            char req_body[384];
            int rn = snprintf(req_body, sizeof(req_body),
                              "{\"token\":\"%s\",\"pid\":%lu}",
                              token_ascii, (unsigned long)GetCurrentProcessId());
            if (rn > 0 && (size_t)rn < sizeof(req_body)) {
                char resp[512];
                int status = -1;
                if (http_local_request(port, 2000, "POST", "/console/api/launch_ticket/consume",
                                       req_body, resp, sizeof(resp), &status) >= 0 &&
                    status == 200 && json_has_ok_true(resp)) {
                    authorized = 1;
                }
            }
        }
    }

    if (!authorized) {
        handle_unauthorized_launch(port);
    }

    // Ticket verified: initialize config, log, and UnityPlayer IAT hooks before entering UnityMain2
    activate_game_hooks(g_self_hinst, port_from_env ? port : 0);
    return g_orig_UnityMain2 ? g_orig_UnityMain2(hInst, hPrev, lpCmdLine, nShowCmd) : 0;
}

static int install_unity_main_iat_hook(void) {
    HMODULE exe_mod = GetModuleHandleW(NULL);
    if (!exe_mod) return 0;
    uint8_t* base = (uint8_t*)exe_mod;
    IMAGE_DOS_HEADER* dos = (IMAGE_DOS_HEADER*)base;
    if (dos->e_magic != IMAGE_DOS_SIGNATURE || dos->e_lfanew <= 0) return 0;
    IMAGE_NT_HEADERS* nt = (IMAGE_NT_HEADERS*)(base + dos->e_lfanew);
    if (nt->Signature != IMAGE_NT_SIGNATURE) return 0;
    IMAGE_DATA_DIRECTORY dir = nt->OptionalHeader.DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT];
    if (dir.VirtualAddress == 0 || dir.Size == 0) return 0;

    IMAGE_IMPORT_DESCRIPTOR* desc = (IMAGE_IMPORT_DESCRIPTOR*)(base + dir.VirtualAddress);
    IMAGE_THUNK_DATA* target_ft = NULL;
    for (; desc->Name != 0; desc++) {
        const char* dll_name = (const char*)(base + desc->Name);
        if (_stricmp(dll_name, "UnityPlayer.dll") != 0) continue;
        if (!desc->OriginalFirstThunk || !desc->FirstThunk) continue;
        IMAGE_THUNK_DATA* oft = (IMAGE_THUNK_DATA*)(base + desc->OriginalFirstThunk);
        IMAGE_THUNK_DATA* ft  = (IMAGE_THUNK_DATA*)(base + desc->FirstThunk);
        for (; oft->u1.AddressOfData != 0; oft++, ft++) {
            if (IMAGE_SNAP_BY_ORDINAL(oft->u1.Ordinal)) continue;
            IMAGE_IMPORT_BY_NAME* ibn = (IMAGE_IMPORT_BY_NAME*)(base + oft->u1.AddressOfData);
            const char* fn = (const char*)ibn->Name;
            if (strcmp(fn, "UnityMain2") == 0) {
                target_ft = ft;
                break;
            }
            if (!target_ft && strcmp(fn, "UnityMain") == 0) {
                target_ft = ft;
            }
        }
        if (target_ft) break;
    }

    if (!target_ft || target_ft->u1.Function == 0) return 0;
    g_orig_UnityMain2 = (fn_UnityMain)(uintptr_t)target_ft->u1.Function;
    DWORD old_prot = 0;
    if (!VirtualProtect(&target_ft->u1.Function, sizeof(target_ft->u1.Function), PAGE_READWRITE, &old_prot)) {
        g_orig_UnityMain2 = NULL;
        return 0;
    }
    target_ft->u1.Function = (ULONGLONG)(uintptr_t)hook_UnityMain2;
    VirtualProtect(&target_ft->u1.Function, sizeof(target_ft->u1.Function), old_prot, &old_prot);
    return 1;
}

static int is_game_process(void) {
    wchar_t wexe[1024];
    DWORD n = GetModuleFileNameW(NULL, wexe, 1024);
    if (n == 0 || n >= 1024) return 0;
    const wchar_t* base = wcsrchr(wexe, L'\\');
    const wchar_t* fbase = wcsrchr(wexe, L'/');
    if (fbase && (!base || fbase > base)) base = fbase;
    base = base ? (base + 1) : wexe;
    return (_wcsicmp(base, L"legeclox_cl.exe") == 0);
}

BOOL WINAPI DllMain(HINSTANCE hinst, DWORD reason, LPVOID reserved) {
    (void)reserved;
    if (reason == DLL_PROCESS_ATTACH) {
        g_self_hinst = hinst;
        DisableThreadLibraryCalls(hinst);
        if (is_game_process()) {
            if (!install_unity_main_iat_hook()) {
                // Defensive fallback if UnityMain2/UnityMain is absent from main module IAT
                activate_game_hooks(hinst, 0);
            }
        }
    } else if (reason == DLL_PROCESS_DETACH) {
        InterlockedExchange(&g_log_shutting_down, 1);
        if (reserved == NULL) {
            AcquireSRWLockExclusive(&g_log_lock);
            if (g_log) { fclose(g_log); g_log = NULL; }
            ReleaseSRWLockExclusive(&g_log_lock);
        } else {
            // Process terminating: avoid deadlock if a terminated thread held g_log_lock.
            if (TryAcquireSRWLockExclusive(&g_log_lock)) {
                if (g_log) { fclose(g_log); g_log = NULL; }
                ReleaseSRWLockExclusive(&g_log_lock);
            }
        }
    }
    return TRUE;
}
