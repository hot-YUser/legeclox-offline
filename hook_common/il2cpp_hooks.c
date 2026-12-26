#include "hook_platform.h"

#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#else
#include <pthread.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#ifndef LEGECLO_APP_VERSION
#define LEGECLO_APP_VERSION "6.0.2"
#endif

// ---- 0. Cross-Platform Synchronization & Safe Config Copy ----
#ifdef _WIN32
typedef CRITICAL_SECTION HookMutex;
static HookMutex g_adv_id_mu;
static HookMutex g_slot_mu;
static HookMutex g_ov_cache_mu;
static INIT_ONCE g_hook_mu_once = INIT_ONCE_STATIC_INIT;

static BOOL CALLBACK init_hook_mutexes_cb(PINIT_ONCE once, PVOID param, PVOID* ctx) {
    (void)once; (void)param; (void)ctx;
    InitializeCriticalSection(&g_adv_id_mu);
    InitializeCriticalSection(&g_slot_mu);
    InitializeCriticalSection(&g_ov_cache_mu);
    return TRUE;
}

static inline void ensure_hook_mutexes(void) {
    InitOnceExecuteOnce(&g_hook_mu_once, init_hook_mutexes_cb, NULL, NULL);
}
static inline void hook_mutex_lock(HookMutex* m)   { ensure_hook_mutexes(); EnterCriticalSection(m); }
static inline void hook_mutex_unlock(HookMutex* m) { LeaveCriticalSection(m); }
static inline uintptr_t hook_current_tid(void)     { return (uintptr_t)GetCurrentThreadId(); }
static inline uint64_t hook_monotonic_ms(void)     { return (uint64_t)GetTickCount64(); }

static int hook_dir_exists(const char* path) {
    if (!path || path[0] == '\0') return 0;
    wchar_t wpath[1024];
    int n = MultiByteToWideChar(CP_UTF8, 0, path, -1, wpath, 1024);
    if (n <= 1) return 0;
    for (int i = 0; i < n - 1; i++) {
        if (wpath[i] == L'/') wpath[i] = L'\\';
    }
    DWORD a = GetFileAttributesW(wpath);
    return (a != INVALID_FILE_ATTRIBUTES) && ((a & FILE_ATTRIBUTE_DIRECTORY) != 0);
}
#else
typedef pthread_mutex_t HookMutex;
static HookMutex g_adv_id_mu   = PTHREAD_MUTEX_INITIALIZER;
static HookMutex g_slot_mu     = PTHREAD_MUTEX_INITIALIZER;
static HookMutex g_ov_cache_mu = PTHREAD_MUTEX_INITIALIZER;

static inline void ensure_hook_mutexes(void)       {}
static inline void hook_mutex_lock(HookMutex* m)   { pthread_mutex_lock(m); }
static inline void hook_mutex_unlock(HookMutex* m) { pthread_mutex_unlock(m); }
static inline uintptr_t hook_current_tid(void)     { return (uintptr_t)pthread_self(); }
static inline uint64_t hook_monotonic_ms(void) {
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts) == 0) {
        return (uint64_t)ts.tv_sec * 1000ULL + (uint64_t)(ts.tv_nsec / 1000000L);
    }
    return 0;
}

static int hook_dir_exists(const char* path) {
    if (!path || path[0] == '\0') return 0;
    struct stat st;
    return (stat(path, &st) == 0 && S_ISDIR(st.st_mode));
}
#endif

extern void plat_cfg_lock(void);
extern void plat_cfg_unlock(void);
extern void plat_get_hcfg_snapshot(HookConfig* out);

static void copy_cfg_lang(char* out, size_t out_sz) {
    if (!out || out_sz == 0) return;
    plat_cfg_lock();
    size_t n = sizeof(g_hcfg.lang);
    if (n > out_sz) n = out_sz;
    if (n > 1) memcpy(out, g_hcfg.lang, n - 1);
    out[n - 1] = '\0';
    plat_cfg_unlock();
}

HookConfig g_hcfg = {
    18590,
    "ja",
    1,
    0,
    "winr",
    "",
    "",
    "",
    ""
};

// ---- 1. Shared IL2CPP Reflection Bindings ----
static fn_domain_get p_domain_get = NULL;
static fn_domain_get_assemblies p_domain_get_assemblies = NULL;
static fn_assembly_get_image p_assembly_get_image = NULL;
static fn_image_get_name p_image_get_name = NULL;
fn_class_from_name p_class_from_name = NULL;
static fn_class_get_nested_types p_class_get_nested_types = NULL;
static fn_class_get_name p_class_get_name = NULL;
fn_class_get_method_from_name p_class_get_method_from_name = NULL;
fn_class_get_field_from_name p_class_get_field_from_name = NULL;
fn_field_get_offset p_field_get_offset = NULL;
fn_string_new p_string_new = NULL;
fn_string_new_utf16 p_string_new_utf16 = NULL;
fn_string_chars p_string_chars = NULL;
fn_string_length p_string_length = NULL;
fn_object_get_class p_object_get_class = NULL;
fn_object_new p_object_new = NULL;
fn_class_get_type p_class_get_type = NULL;
fn_type_get_object p_type_get_object = NULL;
fn_runtime_invoke p_runtime_invoke = NULL;
fn_comp_get_go p_comp_get_go = NULL;
fn_go_set_active p_go_set_active = NULL;

typedef void* (*fn_value_box)(void* klass, void* data);
typedef void* (*fn_array_new)(void* elem_cls, uintptr_t len);
typedef uint32_t (*fn_array_length)(void* arr);
typedef void  (*fn_field_static_get_value)(void* field, void* value);
typedef void* (*fn_resolve_icall)(const char* name);
typedef void  (*fn_gc_wbarrier_set_field)(void* obj, void** targetAddress, void* value);
static fn_value_box p_value_box = NULL;
static fn_array_new p_array_new = NULL;
static fn_array_length p_array_length = NULL;
static fn_field_static_get_value p_field_static_get_value = NULL;
static fn_resolve_icall p_resolve_icall = NULL;
static fn_gc_wbarrier_set_field p_gc_wbarrier_set_field = NULL;
static void* g_cls_system_byte = NULL;

static inline void set_managed_field(void* obj, void** slot, void* val) {
    if (!slot) return;
    if (p_gc_wbarrier_set_field && obj) {
        p_gc_wbarrier_set_field(obj, slot, val);
    } else {
        *slot = val;
    }
}

static void* find_nested_type(void* parent_cls, const char* target_name) {
    if (!parent_cls || !target_name || !p_class_get_nested_types || !p_class_get_name) return NULL;
    void* iter = NULL;
    void* nested = NULL;
    while ((nested = p_class_get_nested_types(parent_cls, &iter)) != NULL) {
        const char* nname = p_class_get_name(nested);
        if (nname && strcmp(nname, target_name) == 0) return nested;
    }
    return NULL;
}

typedef struct {
    void* klass;
    void* monitor;
    int32_t length;
    uint16_t chars[1];
} Il2CppStringObj;

static int il2cpp_str_to_utf8_impl(void* obj, char* out, size_t out_sz, int norm_slash, int strip_cr) {
    if (!obj || out_sz == 0) { if (out_sz) out[0] = '\0'; return 0; }
    Il2CppStringObj* s = (Il2CppStringObj*)obj;
    int32_t n = s->length;
    if (n <= 0) { out[0] = '\0'; return 0; }
    size_t j = 0;
    for (int32_t i = 0; i < n && j + 4 < out_sz; i++) {
        uint16_t ch = s->chars[i];
        if (norm_slash && ch == '\\') ch = '/';
        if (strip_cr && ch == '\r') continue;
        if (ch < 0x80) {
            out[j++] = (char)ch;
        } else if (ch < 0x800) {
            out[j++] = (char)(0xC0 | (ch >> 6));
            out[j++] = (char)(0x80 | (ch & 0x3F));
        } else {
            out[j++] = (char)(0xE0 | (ch >> 12));
            out[j++] = (char)(0x80 | ((ch >> 6) & 0x3F));
            out[j++] = (char)(0x80 | (ch & 0x3F));
        }
    }
    out[j] = '\0';
    return (int)j;
}

static int il2cpp_str_to_utf8(void* obj, char* out, size_t out_sz) {
    return il2cpp_str_to_utf8_impl(obj, out, out_sz, 1, 0);
}

int hook_common_str_to_utf8(void* il2cpp_str, char* out, size_t out_sz) {
    return il2cpp_str_to_utf8_impl(il2cpp_str, out, out_sz, 0, 0);
}

// Encodes an Il2CppString (UTF-16) into a JSON-escaped UTF-8 string.
// Handles ASCII, BMP (CJK/JP 3-byte UTF-8), UTF-16 surrogate pairs (4-byte UTF-8),
// replaces lone surrogates with U+FFFD, escapes JSON special/control characters,
// and never truncates mid-character or mid-escape. Returns 0 if empty or whitespace-only.
static int il2cpp_str_to_json_escaped_utf8(void* obj, char* out, size_t out_sz) {
    if (!out || out_sz == 0) return -1;
    out[0] = '\0';
    if (!obj) return 0;

    int32_t len = p_string_length ? p_string_length(obj) : ((Il2CppStringObj*)obj)->length;
    const uint16_t* chars = p_string_chars ? p_string_chars(obj) : ((Il2CppStringObj*)obj)->chars;
    if (len <= 0 || !chars) return 0;

    size_t j = 0;
    int has_non_ws = 0;
    for (int32_t i = 0; i < len; i++) {
        uint32_t cp = (uint32_t)chars[i];
        if (cp >= 0xD800U && cp <= 0xDBFFU) {
            if (i + 1 < len) {
                uint32_t lo = (uint32_t)chars[i + 1];
                if (lo >= 0xDC00U && lo <= 0xDFFFU) {
                    cp = 0x10000U + (((cp - 0xD800U) << 10) | (lo - 0xDC00U));
                    i++;
                } else {
                    cp = 0xFFFDU;
                }
            } else {
                cp = 0xFFFDU;
            }
        } else if (cp >= 0xDC00U && cp <= 0xDFFFU) {
            cp = 0xFFFDU;
        }

        if (cp != ' ' && cp != '\t' && cp != '\r' && cp != '\n' &&
            cp != '\v' && cp != '\f' && cp != 0x00A0U && cp != 0x3000U) {
            has_non_ws = 1;
        }

        char tmp[8];
        size_t tlen = 0;
        if (cp == '"') {
            tmp[0] = '\\'; tmp[1] = '"'; tlen = 2;
        } else if (cp == '\\') {
            tmp[0] = '\\'; tmp[1] = '\\'; tlen = 2;
        } else if (cp == '\b') {
            tmp[0] = '\\'; tmp[1] = 'b'; tlen = 2;
        } else if (cp == '\f') {
            tmp[0] = '\\'; tmp[1] = 'f'; tlen = 2;
        } else if (cp == '\n') {
            tmp[0] = '\\'; tmp[1] = 'n'; tlen = 2;
        } else if (cp == '\r') {
            tmp[0] = '\\'; tmp[1] = 'r'; tlen = 2;
        } else if (cp == '\t') {
            tmp[0] = '\\'; tmp[1] = 't'; tlen = 2;
        } else if (cp < 0x20U) {
            int n = snprintf(tmp, sizeof(tmp), "\\u%04x", (unsigned)cp);
            if (n <= 0 || (size_t)n >= sizeof(tmp)) continue;
            tlen = (size_t)n;
        } else if (cp < 0x80U) {
            tmp[0] = (char)cp;
            tlen = 1;
        } else if (cp < 0x800U) {
            tmp[0] = (char)(0xC0U | (cp >> 6));
            tmp[1] = (char)(0x80U | (cp & 0x3FU));
            tlen = 2;
        } else if (cp < 0x10000U) {
            tmp[0] = (char)(0xE0U | (cp >> 12));
            tmp[1] = (char)(0x80U | ((cp >> 6) & 0x3FU));
            tmp[2] = (char)(0x80U | (cp & 0x3FU));
            tlen = 3;
        } else if (cp <= 0x10FFFFU) {
            tmp[0] = (char)(0xF0U | (cp >> 18));
            tmp[1] = (char)(0x80U | ((cp >> 12) & 0x3FU));
            tmp[2] = (char)(0x80U | ((cp >> 6) & 0x3FU));
            tmp[3] = (char)(0x80U | (cp & 0x3FU));
            tlen = 4;
        } else {
            continue;
        }

        if (j + tlen >= out_sz) break;
        memcpy(out + j, tmp, tlen);
        j += tlen;
    }

    if (!has_non_ws) {
        out[0] = '\0';
        return 0;
    }
    out[j] = '\0';
    return (int)j;
}

static int is_il2cpp_str_empty(void* obj) {
    if (!obj) return 1;
    int32_t len = *(int32_t*)((uint8_t*)obj + 16);
    return len <= 0;
}

static int str_contains_ci(const char* hay, const char* needle) {
    size_t nlen = strlen(needle);
    if (nlen == 0) return 1;
    for (; *hay; hay++) {
        if (STRNCASECMP(hay, needle, nlen) == 0) return 1;
    }
    return 0;
}

static int ends_with_ci(const char* s, const char* suf) {
    size_t sl = strlen(s), fl = strlen(suf);
    if (sl < fl) return 0;
    return STRCASECMP(s + sl - fl, suf) == 0;
}

static int is_safe_overlay_rel(const char* r) {
    if (strncmp(r, "font/", 5) == 0) {
        // Allow ONLY verified JP 5.1.0 native-skeleton transplanted TMP FontAsset bundles (.asset)
        if (strncmp(r, "font/textmeshpro/fontasset/", 27) == 0 && ends_with_ci(r, ".asset")) {
            return 1;
        }
        return 0;
    }
    return ends_with_ci(r, ".spriteatlas") || ends_with_ci(r, ".png")
        || ends_with_ci(r, ".jpg") || ends_with_ci(r, ".jpeg")
        || ends_with_ci(r, ".bytes") || ends_with_ci(r, ".mat")
        || ends_with_ci(r, ".prefab") || ends_with_ci(r, ".controller")
        || ends_with_ci(r, ".asset");
}

// ---- 2. Shared Detours ----
typedef struct {
    const char* backing_name;
    size_t offset;
    char value[256];
} ConfigField;

static ConfigField g_cfg_fields[23];
static int g_cfg_field_count = 0;

static void add_cfg_field(void* klass, const char* prop_name, const char* val) {
    if (g_cfg_field_count >= 23) return;
    char fname[128];
    snprintf(fname, sizeof(fname), "<%s>k__BackingField", prop_name);
    void* fld = p_class_get_field_from_name(klass, fname);
    if (!fld) {
        plat_log("[v6hook] WARN missing field %s", fname);
        return;
    }
    ConfigField* cf = &g_cfg_fields[g_cfg_field_count++];
    cf->backing_name = prop_name;
    cf->offset = p_field_get_offset(fld);
    snprintf(cf->value, sizeof(cf->value), "%s", val);
}

static void hook_TellMeDomainProductionConfig_ctor(void* self, void* method) {
    (void)method;
    for (int i = 0; i < g_cfg_field_count; i++) {
        void* s = p_string_new(g_cfg_fields[i].value);
        set_managed_field(self, (void**)((uint8_t*)self + g_cfg_fields[i].offset), s);
    }
    plat_log("[v6hook] TellMeDomainProductionConfig..ctor redirected %d fields to 127.0.0.1:%d",
             g_cfg_field_count, g_hcfg.port);
}

static size_t g_pci_dmm_status_off = 0;
static size_t g_pci_mob_status_off = 0;
static size_t g_iap_status_off = 0;

static void hook_IapProvider_Initialize(void* self, void* product_list, void* flow_handler, void* method) {
    (void)product_list; (void)method;
    if (self && g_iap_status_off) {
        *(int32_t*)((uint8_t*)self + g_iap_status_off) = 2; // Initialized
    }
    plat_log("[v6hook] IapProvider.Initialize bypassed -> invoking flowHandler(Initialized)");
    if (flow_handler && p_object_get_class && p_runtime_invoke) {
        void* cls = p_object_get_class(flow_handler);
        void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 3) : NULL;
        if (inv) {
            int32_t st = 0; // IapFlowStatus.Initialized
            void* params[3] = { &st, NULL, NULL };
            void* exc = NULL;
            p_runtime_invoke(inv, flow_handler, params, &exc);
            if (exc) plat_log("[v6hook] WARN IapProvider flowHandler exc=%p", exc);
        }
    }
}

static void hook_PCI_Dmm_Begin(void* self, uint8_t need_prod, void* method) {
    (void)need_prod; (void)method;
    if (self && g_pci_dmm_status_off) *(int32_t*)((uint8_t*)self + g_pci_dmm_status_off) = 2;
}

static void hook_PCI_Dmm_Process(void* self, void* method) {
    (void)method;
    if (self && g_pci_dmm_status_off) *(int32_t*)((uint8_t*)self + g_pci_dmm_status_off) = 2;
}

static void hook_PCI_Mob_Begin(void* self, uint8_t need_prod, void* method) {
    (void)need_prod; (void)method;
    if (self && g_pci_mob_status_off) *(int32_t*)((uint8_t*)self + g_pci_mob_status_off) = 2;
}

static void hook_PCI_Mob_Process(void* self, void* method) {
    (void)method;
    if (self && g_pci_mob_status_off) *(int32_t*)((uint8_t*)self + g_pci_mob_status_off) = 2;
}

static int parse_json_bool_field(const char* json, const char* key, int def_val);
static void apply_active_slot_json(const char* resp);
static void refresh_active_slot_tag(int force);

static void invoke_action0(void* action, const char* tag) {
    if (!action || !p_object_get_class || !p_runtime_invoke) return;
    void* cls = p_object_get_class(action);
    void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 0) : NULL;
    if (inv) {
        void* exc = NULL;
        p_runtime_invoke(inv, action, NULL, &exc);
        if (exc) plat_log("[v6hook] WARN %s Invoke(0) exc=%p", tag, exc);
    } else {
        plat_log("[v6hook] WARN %s missing Invoke(0) method", tag);
    }
}

static void hook_GetDmmGamesMyProfileApi(void* on_success, void* on_error, void* method) {
    (void)on_error; (void)method;
    plat_log("[v6hook] UserProfileUseCase.GetDmmGamesMyProfileApi bypassed -> invoking onSuccess");
    invoke_action0(on_success, "GetDmmGamesMyProfileApi onSuccess");
}

static int query_active_slot_needs_player_name(void) {
    char resp[512];
    resp[0] = '\0';
    int n = plat_http_local("GET", "/offline/slot/active", NULL, resp, sizeof(resp));
    int needs_name = 0;
    if (n > 0 && resp[0] != '\0') {
        apply_active_slot_json(resp);
        needs_name = parse_json_bool_field(resp, "needs_player_name", 0);
    }
    refresh_active_slot_tag(1);
    return needs_name;
}

static uint8_t hook_HasPlayerAccount(void* method) {
    (void)method;
    int needs_name = query_active_slot_needs_player_name();
    uint8_t has_account = needs_name ? 0 : 1;
    plat_log("[v6hook] TitleUseCase.HasPlayerAccount -> %u (needs_player_name=%d)",
             (unsigned)has_account, needs_name);
    return has_account;
}

static void hook_LinkAccount(void* on_success, void* on_error, void* method) {
    (void)method;
    int needs_name = query_active_slot_needs_player_name();

    if (needs_name && on_error && p_object_get_class && p_runtime_invoke) {
        void* cls = p_object_get_class(on_error);
        void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 2) : NULL;
        if (inv) {
            uint8_t arg_has_no = 1;
            uint8_t arg_is_new = 1;
            void* params[2] = { &arg_has_no, &arg_is_new };
            void* exc = NULL;
            plat_log("[v6hook] TitleUseCase.Link*Account -> needs_player_name=true, invoking onError(true, true)");
            p_runtime_invoke(inv, on_error, params, &exc);
            if (!exc) return;
            plat_log("[v6hook] WARN Link*Account onError(true, true) exc=%p -> falling back to onSuccess", exc);
        } else {
            plat_log("[v6hook] WARN Link*Account onError missing Invoke(2) (cls=%p) -> falling back to onSuccess", cls);
        }
    }

    plat_log("[v6hook] TitleUseCase.Link*Account -> invoking onSuccess (needs_player_name=%d)", needs_name);
    invoke_action0(on_success, "Link*Account onSuccess");
}

static void hook_TitleUseCase_CreatePlayerAccount(void* user_name, void* on_success, void* on_error, void* method) {
    (void)method;
    char escaped_name[512];
    int elen = il2cpp_str_to_json_escaped_utf8(user_name, escaped_name, sizeof(escaped_name));
    if (elen <= 0 || escaped_name[0] == '\0') {
        plat_log("[v6hook] WARN TitleUseCase.CreatePlayerAccount received empty userName -> invoking onError");
        invoke_action0(on_error, "CreatePlayerAccount onError");
        return;
    }

    char req_json[640];
    int rlen = snprintf(req_json, sizeof(req_json), "{\"playerName\":\"%s\"}", escaped_name);
    if (rlen <= 0 || (size_t)rlen >= sizeof(req_json)) {
        plat_log("[v6hook] WARN TitleUseCase.CreatePlayerAccount request JSON overflow -> invoking onError");
        invoke_action0(on_error, "CreatePlayerAccount onError");
        return;
    }

    char resp[1024];
    resp[0] = '\0';
    int n = plat_http_local("POST", "/v1/user/create_player_account", req_json, resp, sizeof(resp));
    if (n > 0 && strstr(resp, "\"playerId\"") != NULL) {
        plat_log("[v6hook] TitleUseCase.CreatePlayerAccount succeeded -> invoking onSuccess");
        invoke_action0(on_success, "CreatePlayerAccount onSuccess");
        return;
    }

    plat_log("[v6hook] WARN TitleUseCase.CreatePlayerAccount failed (n=%d resp=%.128s) -> invoking onError",
             n, resp);
    invoke_action0(on_error, "CreatePlayerAccount onError");
}

static void hook_ReceiveDmmPremium(void* on_success, void* method) {
    (void)method;
    plat_log("[v6hook] TitleUseCase.ReceiveDmmPremium bypassed -> invoking onSuccess");
    if (on_success && p_object_get_class && p_runtime_invoke) {
        void* cls = p_object_get_class(on_success);
        void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 0) : NULL;
        if (inv) {
            void* exc = NULL;
            p_runtime_invoke(inv, on_success, NULL, &exc);
            if (exc) plat_log("[v6hook] WARN ReceiveDmmPremium onSuccess exc=%p", exc);
        }
    }
}

typedef void (*fn_pim_ctor)(void* self, void* pid, void* pwd, void* idt, void* acc, void* method);
static void* g_pim_cls = NULL;
static fn_pim_ctor p_orig_pim_ctor = NULL;
static size_t g_pim_off_pid = 0;
static size_t g_pim_off_pwd = 0;
static size_t g_pim_off_idt = 0;
static size_t g_pim_off_acc = 0;
static int g_pim_logged = 0;

static void hook_PlayerIdentifierModel_ctor(void* self, void* pid, void* pwd, void* idt, void* acc, void* method) {
    if (!self) return;
    // Guard against MSVC /OPT:ICF & LLD ICF folding PlayerIdentifierModel..ctor with other
    // 4-field constructors (e.g. AnnouncementPopupModel..ctor, SynergyMasterModel..ctor).
    // Calling through the trampoline preserves Unity's incremental GC write barrier for all peers.
    if (g_pim_cls && p_object_get_class && p_object_get_class(self) == g_pim_cls) {
        refresh_active_slot_tag(1);
        if (is_il2cpp_str_empty(pid)) pid = p_string_new("100001");
        if (is_il2cpp_str_empty(pwd)) pwd = p_string_new("offline-password-v600");
        if (is_il2cpp_str_empty(idt)) idt = p_string_new("offline-id-token-v600");
        if (is_il2cpp_str_empty(acc)) acc = p_string_new("offline-access-token-v600");
        if (!g_pim_logged) {
            g_pim_logged = 1;
            plat_log("[v6hook] PlayerIdentifierModel..ctor populated offline credentials");
        }
        if (p_orig_pim_ctor) {
            p_orig_pim_ctor(self, pid, pwd, idt, acc, method);
            return;
        }
        if (g_pim_off_pid) set_managed_field(self, (void**)((uint8_t*)self + g_pim_off_pid), pid);
        if (g_pim_off_pwd) set_managed_field(self, (void**)((uint8_t*)self + g_pim_off_pwd), pwd);
        if (g_pim_off_idt) set_managed_field(self, (void**)((uint8_t*)self + g_pim_off_idt), idt);
        if (g_pim_off_acc) set_managed_field(self, (void**)((uint8_t*)self + g_pim_off_acc), acc);
        return;
    }
    if (p_orig_pim_ctor) {
        p_orig_pim_ctor(self, pid, pwd, idt, acc, method);
        return;
    }
    set_managed_field(self, (void**)((uint8_t*)self + 0x10), pid);
    set_managed_field(self, (void**)((uint8_t*)self + 0x18), pwd);
    set_managed_field(self, (void**)((uint8_t*)self + 0x20), idt);
    set_managed_field(self, (void**)((uint8_t*)self + 0x28), acc);
}

static uint8_t hook_ServiceEndAnnouncement(void* close_action, void* skip_action, uint8_t is_force, uint8_t is_chk, void* method) {
    (void)is_force; (void)is_chk; (void)method;
    void* act = skip_action ? skip_action : close_action;
    plat_log("[v6hook] AnnouncementUseCase.ServiceEndAnnouncement skipped -> invoking action=%p", act);
    if (act && p_object_get_class && p_runtime_invoke) {
        void* cls = p_object_get_class(act);
        void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 0) : NULL;
        if (inv) {
            void* exc = NULL;
            p_runtime_invoke(inv, act, NULL, &exc);
            if (exc) plat_log("[v6hook] WARN ServiceEndAnnouncement action exc=%p", exc);
        }
    }
    return 0;
}

// ---- 2b. EventRotationBehaviour.Setup (EOS Banner Filter) ----
typedef void (*fn_void_self)(void* self, void* method);
static size_t g_erb_off_viewmodel = 0;
static fn_void_self p_erb_setup_picker = NULL;
static fn_void_self p_erb_setup_toggle = NULL;

static void hook_EventRotationBehaviour_Setup(void* self, void* model, void* method) {
    (void)method;
    if (!self) return;
    refresh_active_slot_tag(1);
    int remaining = 1;
    if (model && p_object_get_class) {
        void* vm_cls = p_object_get_class(model);
        void* fld = vm_cls ? p_class_get_field_from_name(vm_cls, "resourcePathList") : NULL;
        void* list = fld ? *(void**)((uint8_t*)model + p_field_get_offset(fld))
                         : *(void**)((uint8_t*)model + 16);
        if (list) {
            void* lcls = p_object_get_class(list);
            void* f_items = lcls ? p_class_get_field_from_name(lcls, "_items") : NULL;
            void* f_size  = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
            size_t off_items = f_items ? p_field_get_offset(f_items) : 16;
            size_t off_size  = f_size  ? p_field_get_offset(f_size)  : 24;
            void* arr = *(void**)((uint8_t*)list + off_items);
            int32_t* psize = (int32_t*)((uint8_t*)list + off_size);
            int32_t cnt = *psize;
            if (arr && cnt > 0 && cnt < 256) {
                void** elems = (void**)((uint8_t*)arr + 32);
                int32_t w = 0;
                for (int32_t i = 0; i < cnt; i++) {
                    char buf[256];
                    il2cpp_str_to_utf8(elems[i], buf, sizeof(buf));
                    if (str_contains_ci(buf, "service_end") || str_contains_ci(buf, "Event_TitleLogo_Story_0120")) {
                        plat_log("[v6hook] Filtered EOS banner from EventRotationBehaviour: %s", buf);
                        continue;
                    }
                    set_managed_field(arr, &elems[w], elems[i]);
                    w++;
                }
                for (int32_t i = w; i < cnt; i++) set_managed_field(arr, &elems[i], NULL);
                *psize = w;
                remaining = w;
            }
        }
    }
    if (g_erb_off_viewmodel) {
        set_managed_field(self, (void**)((uint8_t*)self + g_erb_off_viewmodel), model);
    }
    if (remaining <= 0) {
        if (p_comp_get_go && p_go_set_active) {
            void* go = p_comp_get_go(self, NULL);
            if (go) p_go_set_active(go, 0, NULL);
        }
        return;
    }
    if (p_erb_setup_picker) p_erb_setup_picker(self, NULL);
    if (p_erb_setup_toggle) p_erb_setup_toggle(self, NULL);
}

// ---- 2c. AlterButton.SetBadgeVisible ----
typedef void (*fn_badge_set_visible)(void* badge, uint8_t visible, void* method);
static size_t g_altbtn_off_badge = 0;
static fn_badge_set_visible p_alterbadge_set_visible = NULL;

static void hook_AlterButton_SetBadgeVisible(void* self, uint8_t visible, void* method) {
    (void)method;
    if (!self || !g_altbtn_off_badge || !p_alterbadge_set_visible) return;
    void* badge = *(void**)((uint8_t*)self + g_altbtn_off_badge);
    if (badge) {
        int hide = __atomic_load_n(&g_hcfg.hide_red_dots, __ATOMIC_RELAXED);
        p_alterbadge_set_visible(badge, hide ? 0 : visible, NULL);
    }
}

// ---- 2c2. LegendMasteryUseCase.AnyCanLegendEnhance(int) NRE Guard (fixes Character Hub stuck header) ----
typedef void* (*fn_lm_get_list)(int32_t group_id, void* method);
typedef uint8_t (*fn_lm_is_max_group)(int32_t group_id, void* method);
static fn_lm_get_list p_lm_get_list = NULL;
static fn_lm_is_max_group p_lm_is_max_group = NULL;

static uint8_t hook_LegendMastery_AnyCanLegendEnhance_1(int32_t group_id, void* method) {
    (void)method;
    if (__atomic_load_n(&g_hcfg.hide_red_dots, __ATOMIC_RELAXED)) return 0;
    if (group_id <= 0) return 0;
    if (p_lm_get_list) {
        void* lst = p_lm_get_list(group_id, NULL);
        if (!lst) return 0;
    }
    if (p_lm_is_max_group) {
        return p_lm_is_max_group(group_id, NULL) ? 0 : 1;
    }
    return 0;
}

// ---- 2c3. MenuPlatePageBehaviour menuSupportButton -> Open Offline Console (ICF-guarded) ----
typedef void* (*fn_base_get_state)(void* self, void* method);
typedef int32_t (*fn_substate_get_state)(void* st, void* method);
typedef uint8_t (*fn_substate_is_state)(void* st, int32_t state, void* method);
typedef void (*fn_substate_set_state)(void* st, int32_t state, uint8_t force, void* method);

static void* g_cls_menu_plate = NULL;
static fn_base_get_state p_base_get_state = NULL;
static fn_substate_get_state p_substate_get_state = NULL;
static fn_substate_is_state p_substate_is_state = NULL;
static fn_substate_set_state p_substate_set_state = NULL;

static void hook_MenuSupportButton_Click(void* self, void* method) {
    (void)method;
    if (self && g_cls_menu_plate && p_object_get_class &&
        p_object_get_class(self) == g_cls_menu_plate) {
        plat_log("[v6hook] Menu Support button tapped -> opening offline console");
        plat_open_console();
        return;
    }
    // MSVC /OPT:ICF peer fallback (LegendMasteryPageBehaviour Back, EventLoginBonusPopupBehaviour Close,
    // StaminaRecoveryPopupBehaviour): restore exact original state transition:
    //   if (this.get_state().IsState(0)) this.get_state().SetState(7, true);
    if (self && p_base_get_state && p_substate_is_state && p_substate_set_state) {
        void* st = p_base_get_state(self, NULL);
        if (st && p_substate_is_state(st, 0, NULL)) {
            void* st2 = p_base_get_state(self, NULL);
            if (st2) p_substate_set_state(st2, 7, 1, NULL);
        }
    }
}

// ---- 2c4. Block dead external URLs in UnityEngine.Application.OpenURL (covers WebPageUtility.OpenURL) ----
typedef void (*fn_app_open_url_icall)(void* url_str);
static fn_app_open_url_icall p_app_open_url_icall = NULL;

static int host_matches_domain(const char* host, const char* domain) {
    size_t hlen = strlen(host);
    size_t dlen = strlen(domain);
    if (hlen < dlen) return 0;
    if (hlen == dlen) return STRCASECMP(host, domain) == 0;
    return host[hlen - dlen - 1] == '.' && STRCASECMP(host + hlen - dlen, domain) == 0;
}

static int is_blocked_external_url(const char* url) {
    if (!url || url[0] == '\0') return 0;
    const char* sep = strstr(url, "://");
    if (!sep) return 0;
    const char* hstart = sep + 3;
    char host[256];
    size_t j = 0;
    if (*hstart == '[') {
        for (const char* p = hstart; *p && j + 1 < sizeof(host); p++) {
            host[j++] = *p;
            if (*p == ']') break;
        }
    } else {
        for (const char* p = hstart; *p && *p != '/' && *p != '?' && *p != '#' && *p != ':' && j + 1 < sizeof(host); p++) {
            host[j++] = *p;
        }
    }
    host[j] = '\0';
    if (host[0] == '\0') return 0;
    if (STRCASECMP(host, "127.0.0.1") == 0 ||
        STRCASECMP(host, "localhost") == 0 ||
        STRCASECMP(host, "[::1]") == 0) {
        return 0;
    }
    static const char* const k_blocked_domains[] = {
        "dmm.co.jp",
        "dmm.com",
        "dmmgames.com",
        "legend-clover.net"
    };
    for (size_t i = 0; i < sizeof(k_blocked_domains) / sizeof(k_blocked_domains[0]); i++) {
        if (host_matches_domain(host, k_blocked_domains[i])) return 1;
    }
    return 0;
}

static void hook_Application_OpenURL(void* url_str, void* method) {
    (void)method;
    if (!url_str) return;
    char url[1024];
    hook_common_str_to_utf8(url_str, url, sizeof(url));
    if (is_blocked_external_url(url)) {
        plat_log("[v6hook] Blocked dead external URL in Application.OpenURL: %s", url);
        return;
    }
    if (!p_app_open_url_icall && p_resolve_icall) {
        p_app_open_url_icall = (fn_app_open_url_icall)p_resolve_icall("UnityEngine.Application::OpenURL(System.String)");
    }
    if (p_app_open_url_icall) {
        p_app_open_url_icall(url_str);
    }
}

static void* hook_Application_get_version(void* method) {
    (void)method;
    return p_string_new(LEGECLO_APP_VERSION);
}

// ---- 2d. Localized Opening PV Movie Hook (Common.Resource.PathUtility.GetOpeningMoviePath) ----
typedef void* (*fn_get_str_0)(void* method);
static fn_get_str_0 p_app_get_streaming_assets_path = NULL;
static int g_op_logged = 0;

static void* hook_PathUtility_GetOpeningMoviePath(void* method) {
    (void)method;
    HookConfig cfg;
    plat_get_hcfg_snapshot(&cfg);
    int is_tw = (strcmp(cfg.lang, "zh-TW") == 0 || strcmp(cfg.lang, "zh_tw") == 0);
    int is_en = (strcmp(cfg.lang, "en") == 0 || strcmp(cfg.lang, "EN") == 0);
    if (is_tw || is_en) {
        const char* suf = is_tw ? "zh_tw" : "en";
        char cand[1024];
        const char* roots[4] = {
            cfg.assets_root,
            cfg.assets_root,
            cfg.data_dir,
            cfg.archive_dir
        };
        const char* patterns[4] = {
            "%s/common/core_lang/openingPv_%s.usm.bytes",
            "%s/core_lang/common/openingPv_%s.usm.bytes",
            "%s/generated/core_lang/common/openingPv_%s.usm.bytes",
            "%s/core_lang/common/openingPv_%s.usm.bytes"
        };
        for (int i = 0; i < 4; i++) {
            if (!roots[i] || roots[i][0] == '\0') continue;
            snprintf(cand, sizeof(cand), patterns[i], roots[i], suf);
            if (plat_file_exists(cand)) {
                if (!g_op_logged) {
                    g_op_logged = 1;
                    plat_log("[v6hook] Opening PV redirected (%s) -> %s", cfg.lang, cand);
                }
                return p_string_new(cand);
            }
        }
    }
    char base[1024] = "";
    if (p_app_get_streaming_assets_path) {
        void* sa = p_app_get_streaming_assets_path(NULL);
        il2cpp_str_to_utf8(sa, base, sizeof(base));
    }
    char def_path[1152];
    if (base[0] != '\0') {
        snprintf(def_path, sizeof(def_path), "%s/Movie/native/openingPv.usm.bytes", base);
    } else {
        snprintf(def_path, sizeof(def_path), "Movie/native/openingPv.usm.bytes");
    }
    return p_string_new(def_path);
}

// ---- 2d2. Optional Skip Opening PV Movie (Alter.UI.TitleMovieBehaviour) ----
static void* g_tmb_mi_finish = NULL;
static volatile int g_tmb_pending_skip = 0;

static void hook_TitleMovieBehaviour_Setup(void* self, void* method) {
    (void)method;
    if (!self) return;
    if (p_comp_get_go && p_go_set_active) {
        void* go = p_comp_get_go(self, NULL);
        if (go) p_go_set_active(go, 1, NULL);
    }
    g_tmb_pending_skip = 1;
    plat_log("[v6hook] TitleMovieBehaviour.Setup bypassed opening movie (skip_opening_movie=1)");
}

static void hook_TitleMovieBehaviour_Update(void* self, void* method) {
    (void)method;
    if (!self) return;
    if (!__sync_bool_compare_and_swap(&g_tmb_pending_skip, 1, 0)) return;
    if (g_tmb_mi_finish && p_runtime_invoke) {
        void* exc = NULL;
        p_runtime_invoke(g_tmb_mi_finish, self, NULL, &exc);
        if (exc) {
            plat_log("[v6hook] WARN TitleMovieBehaviour.<Update>b__11_1 exc=%p", exc);
        } else {
            plat_log("[v6hook] TitleMovieBehaviour jumped directly to Title screen");
        }
    }
}

// ---- 2e. Unified Zero-Copy Asset Overlay & Read-Only Archive Protection ----
static void* g_mi_get_local_data_path = NULL;
typedef void* (*fn_ab_load_async_internal)(void* path, uint32_t crc, uint64_t offset, void* method);
static fn_ab_load_async_internal p_ab_load_async_internal = NULL;

static int path_starts_with_dir(const char* p, const char* dir) {
    size_t dlen = strlen(dir);
    return dlen > 0 && STRNCASECMP(p, dir, dlen) == 0;
}

static void hook_FileDownLoader_DeleteFile(void* il2cpp_path, void* method) {
    (void)method;
    char p[1024];
    il2cpp_str_to_utf8(il2cpp_path, p, sizeof(p));
    HookConfig cfg;
    plat_get_hcfg_snapshot(&cfg);
    if (path_starts_with_dir(p, cfg.assets_root)) return;
    if (path_starts_with_dir(p, cfg.archive_dir)) return;
    if (path_starts_with_dir(p, cfg.data_dir)) return;
    char root_suf[24];
    snprintf(root_suf, sizeof(root_suf), "/%s", cfg.platform);
    if (ends_with_ci(p, root_suf)) return;
    if (p[0] != '\0') plat_delete_file(p);
}

static void* hook_FileInstaller_FileInstall(void* self, void* file_path, void* err_cb, void* method) {
    (void)self; (void)file_path; (void)method;
    if (err_cb && p_object_get_class && p_runtime_invoke) {
        void* cls = p_object_get_class(err_cb);
        void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 2) : NULL;
        if (inv) {
            int32_t err_code = 0;
            void* empty_str = p_string_new("");
            void* params[2] = { &err_code, empty_str };
            void* exc = NULL;
            p_runtime_invoke(inv, err_cb, params, &exc);
            if (exc) plat_log("[v6hook] WARN FileInstall cb exc=%p", exc);
        }
    }
    return NULL;
}

// ---- 2e0. Thread-Safe Scenario ID FIFO Ring & Live EVSC4.00 Binary Overlay (P1-9) ----
// Separates authoritative LoadRequestTextAsset FIFO queue from speculative resolve_overlay_buf
// fallback so preloading/path-probing scenario B never clobbers scenario A before AdvEVSCData.setData.
#define ADV_REQ_RING_CAP 16
static char g_adv_req_ring[ADV_REQ_RING_CAP][128];
static int  g_adv_req_head = 0;
static int  g_adv_req_count = 0;
static char g_adv_fallback_id[128] = "";

static int is_valid_adv_id_char(char c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
           (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.';
}

static int extract_adv_id_from_path(const char* raw_path, char* id_out, size_t id_sz) {
    if (!raw_path || raw_path[0] == '\0' || !id_out || id_sz == 0) return 0;
    id_out[0] = '\0';
    char norm[512];
    size_t len = 0;
    for (const char* s = raw_path; *s && len + 1 < sizeof(norm); s++) {
        norm[len++] = (*s == '\\') ? '/' : *s;
    }
    norm[len] = '\0';

    const char* marker = NULL;
    for (const char* p = norm; *p; p++) {
        if (STRNCASECMP(p, "adv/scenario/", 13) == 0) {
            marker = p + 13;
            break;
        }
    }
    if (!marker || marker[0] == '\0') return 0;

    char id[128];
    size_t j = 0;
    for (const char* p = marker; *p && *p != '/' && *p != '?' && j + 1 < sizeof(id); p++) {
        id[j++] = *p;
    }
    id[j] = '\0';

    if (j > 11 && STRCASECMP(id + j - 11, ".evsc.bytes") == 0) {
        j -= 11;
        id[j] = '\0';
    } else if (j > 5 && STRCASECMP(id + j - 5, ".evsc") == 0) {
        j -= 5;
        id[j] = '\0';
    } else {
        return 0; // Not an EVSC scenario asset
    }
    if (j == 0) return 0;
    for (size_t i = 0; i < j; i++) {
        if (!is_valid_adv_id_char(id[i])) return 0;
    }
    snprintf(id_out, id_sz, "%s", id);
    return 1;
}

static void adv_id_push_request(const char* id) {
    if (!id || id[0] == '\0') return;
    hook_mutex_lock(&g_adv_id_mu);
    if (g_adv_req_count >= ADV_REQ_RING_CAP) {
        g_adv_req_head = (g_adv_req_head + 1) % ADV_REQ_RING_CAP;
        g_adv_req_count--;
    }
    int tail = (g_adv_req_head + g_adv_req_count) % ADV_REQ_RING_CAP;
    snprintf(g_adv_req_ring[tail], sizeof(g_adv_req_ring[tail]), "%s", id);
    g_adv_req_count++;
    snprintf(g_adv_fallback_id, sizeof(g_adv_fallback_id), "%s", id);
    hook_mutex_unlock(&g_adv_id_mu);
}

static void adv_id_note_overlay_path(const char* id) {
    if (!id || id[0] == '\0') return;
    hook_mutex_lock(&g_adv_id_mu);
    snprintf(g_adv_fallback_id, sizeof(g_adv_fallback_id), "%s", id);
    hook_mutex_unlock(&g_adv_id_mu);
}

static void adv_id_consume_for_setdata(char* out, size_t out_sz) {
    if (!out || out_sz == 0) return;
    out[0] = '\0';
    hook_mutex_lock(&g_adv_id_mu);
    if (g_adv_req_count > 0) {
        snprintf(out, out_sz, "%s", g_adv_req_ring[g_adv_req_head]);
        snprintf(g_adv_fallback_id, sizeof(g_adv_fallback_id), "%s", g_adv_req_ring[g_adv_req_head]);
        g_adv_req_head = (g_adv_req_head + 1) % ADV_REQ_RING_CAP;
        g_adv_req_count--;
    } else if (g_adv_fallback_id[0] != '\0') {
        snprintf(out, out_sz, "%s", g_adv_fallback_id);
    }
    hook_mutex_unlock(&g_adv_id_mu);
}

typedef void* (*fn_adv_load_req_text)(void* self, void* bundle_name, void* method);
typedef uint8_t (*fn_adv_evsc_set_data)(void* self, void* binary, void* method);
static fn_adv_load_req_text p_orig_adv_load_req_text = NULL;
static fn_adv_evsc_set_data p_orig_adv_evsc_set_data = NULL;

static void* hook_AdvBehaviourResourceDelegate_LoadRequestTextAsset(void* self, void* bundle_name, void* method) {
    if (bundle_name) {
        char path_buf[512];
        char id_buf[128];
        il2cpp_str_to_utf8(bundle_name, path_buf, sizeof(path_buf));
        if (extract_adv_id_from_path(path_buf, id_buf, sizeof(id_buf))) {
            adv_id_push_request(id_buf);
        }
    }
    return p_orig_adv_load_req_text ? p_orig_adv_load_req_text(self, bundle_name, method) : NULL;
}

static uint8_t hook_AdvEVSCData_setData(void* self, void* binary, void* method) {
    void* target_bin = binary;
    char lang_buf[32];
    copy_cfg_lang(lang_buf, sizeof(lang_buf));
    if (lang_buf[0] != '\0' && strcmp(lang_buf, "ja") != 0 &&
        binary != NULL && g_cls_system_byte != NULL && p_array_new != NULL) {
        char adv_id[128];
        adv_id_consume_for_setdata(adv_id, sizeof(adv_id));
        if (adv_id[0] != '\0') {
            size_t in_len = p_array_length
                ? (size_t)p_array_length(binary)
                : (size_t)(*(uint32_t*)((uint8_t*)binary + 24));
            const uint8_t* in_data = (const uint8_t*)binary + 32;
            if (in_len >= 44 && memcmp(in_data, "EVSC4.00", 8) == 0) {
                char url[256];
                snprintf(url, sizeof(url), "/offline/i18n/evsc?id=%s", adv_id);
                uint8_t* out_buf = NULL;
                size_t out_len = 0;
                int status = plat_http_post_bin(url, in_data, in_len, &out_buf, &out_len);
                if (status == 200 && out_buf != NULL && out_len >= 44 &&
                    memcmp(out_buf, "EVSC4.00", 8) == 0) {
                    void* new_arr = p_array_new(g_cls_system_byte, (uintptr_t)out_len);
                    if (new_arr != NULL) {
                        memcpy((uint8_t*)new_arr + 32, out_buf, out_len);
                        target_bin = new_arr;
                        plat_log("[v6hook] EVSC live overlay applied id=%s (%zu -> %zu B)",
                                 adv_id, in_len, out_len);
                    }
                }
                if (out_buf) free(out_buf);
            }
        }
    }
    return p_orig_adv_evsc_set_data ? p_orig_adv_evsc_set_data(self, target_bin, method) : 0;
}

#define OV_CACHE_SLOTS 4096
#define OV_CACHE_MASK  (OV_CACHE_SLOTS - 1)
#define OV_PROBE_STEPS 4
#define OV_NEG_TTL_MS  3000ULL

typedef struct {
    uint64_t hash;
    uint32_t gen;
    uint8_t  state;         // 0 = empty, 1 = hit, 2 = miss
    uint64_t ts_ms;
    char     rel[256];
    char     resolved[512];
} OvCacheEntry;

typedef struct {
    uint32_t gen;
    int      exists;        // -1 = unknown, 0 = absent, 1 = exists
    uint64_t ts_ms;
    char     path[512];
} OvDirCache;

static OvCacheEntry* g_ov_cache = NULL;
static OvDirCache    g_ov_dir_cache[3]; // 0 = assets_root, 1 = data_dir, 2 = archive_dir
static volatile uint32_t g_ov_cfg_gen = 1;
static char g_ov_last_lang[32] = "";

void hook_common_on_config_updated(void) {
    __sync_add_and_fetch(&g_ov_cfg_gen, 1);
}

static uint64_t ov_fnv1a(const char* s) {
    uint64_t h = 14695981039346656037ULL;
    for (const unsigned char* p = (const unsigned char*)s; *p; p++) {
        h ^= (uint64_t)(*p);
        h *= 1099511628211ULL;
    }
    return h;
}

static int resolve_overlay_buf_uncached(const char* r, const HookConfig* cfg,
                                        int has_assets, int has_data, int has_archive,
                                        char* out, size_t out_sz) {
    int is_tw = (strcmp(cfg->lang, "zh-TW") == 0 || strcmp(cfg->lang, "zh_tw") == 0);
    int is_en = (strcmp(cfg->lang, "en") == 0 || strcmp(cfg->lang, "EN") == 0);
    const char* ov_sub = is_tw ? "tw_overlay" : (is_en ? "en_overlay" : NULL);
    int is_winr = (strcmp(cfg->platform, "winr") == 0);

    // 1. Localized overlays (safe data extensions only, never font/)
    if (ov_sub && is_safe_overlay_rel(r)) {
        // 1a. Unified common localized scenarios (adv/scenario/*.evsc.bytes)
        if (has_assets && strncmp(r, "adv/scenario/", 13) == 0) {
            const char* base = r + 13;
            snprintf(out, out_sz, "%s/common/scenario_%s/%s",
                     cfg->assets_root, is_tw ? "zh_tw" : "en", base);
            if (plat_file_exists(out)) return 1;
        }
        // 1b. Unified platform GPU overlay (<assets_root>/<plat>/{tw,en}_overlay)
        if (has_assets) {
            snprintf(out, out_sz, "%s/%s/%s/%s", cfg->assets_root, cfg->platform, ov_sub, r);
            if (plat_file_exists(out)) return 1;
        }
        // 1c. Legacy / dev overlays (transplanted overlays ALWAYS take priority)
        if (is_winr && has_data) {
            snprintf(out, out_sz, "%s/generated/winr_overlay/%s/%s", cfg->data_dir, ov_sub, r);
            if (plat_file_exists(out)) return 1;
        } else if (!is_winr) {
            if (has_data) {
                snprintf(out, out_sz, "%s/generated/dgs_overlay/%s/%s", cfg->data_dir, ov_sub, r);
                if (plat_file_exists(out)) return 1;
            }
            if (has_archive) {
                snprintf(out, out_sz, "%s/%s/%s", cfg->archive_dir, ov_sub, r);
                if (plat_file_exists(out)) return 1;
            }
        }
    }

    // 2. Unified .lcpack asset tree: common/ then <platform>/
    if (has_assets) {
        snprintf(out, out_sz, "%s/common/%s", cfg->assets_root, r);
        if (plat_file_exists(out)) return 1;
        snprintf(out, out_sz, "%s/%s/%s", cfg->assets_root, cfg->platform, r);
        if (plat_file_exists(out)) return 1;
    }

    // 3. Legacy archive / shared fallback
    if (has_archive) {
        if (is_winr) {
            snprintf(out, out_sz, "%s/pc_jp/legeclox_cl/legeclox_cl_Data/resource/%s", cfg->archive_dir, r);
            if (plat_file_exists(out)) return 1;
            snprintf(out, out_sz, "%s/legeclox_cl_Data/resource/%s", cfg->archive_dir, r);
            if (plat_file_exists(out)) return 1;
        } else {
            snprintf(out, out_sz, "%s/jp_dgs/%s", cfg->archive_dir, r);
            if (plat_file_exists(out)) return 1;
        }
    }

    // 4. Fallback for TW/EN-exclusive gacha banners when running in ja (or en missing a TW-only banner).
    //    Mirrors offline_core/assets.go Step 4 so AssetBundle.LoadFromFileAsync never opens a missing
    //    banner path and deadlocks ResourceCache.Update() on the gacha screen.
    if (strncmp(r, "ui/gacha/banner/", 16) == 0) {
        if (has_assets) {
            snprintf(out, out_sz, "%s/%s/tw_overlay/%s", cfg->assets_root, cfg->platform, r);
            if (plat_file_exists(out)) return 1;
        }
        if (has_data) {
            snprintf(out, out_sz, "%s/generated/%s_overlay/tw_overlay/%s",
                     cfg->data_dir, is_winr ? "winr" : "dgs", r);
            if (plat_file_exists(out)) return 1;
        }
        if (!is_winr && has_archive) {
            snprintf(out, out_sz, "%s/tw_overlay/%s", cfg->archive_dir, r);
            if (plat_file_exists(out)) return 1;
            snprintf(out, out_sz, "%s/android_tw_union/data/%s", cfg->archive_dir, r);
            if (plat_file_exists(out)) return 1;
        }
    }
    return 0;
}

static int resolve_overlay_buf(const char* r, char* out, size_t out_sz) {
    while (*r == '/') r++;
    if (strchr(r, '/') == NULL) return 0;
    {
        char ov_id[128];
        if (extract_adv_id_from_path(r, ov_id, sizeof(ov_id))) {
            adv_id_note_overlay_path(ov_id);
        }
    }

    char lang_buf[32];
    copy_cfg_lang(lang_buf, sizeof(lang_buf));
    uint64_t now_ms = hook_monotonic_ms();
    size_t rlen = strlen(r);
    int cacheable = (rlen > 0 && rlen < sizeof(((OvCacheEntry*)0)->rel));
    uint64_t h = cacheable ? ov_fnv1a(r) : 0;

    int dir_valid[3] = { 0, 0, 0 };
    int dir_exists[3] = { 0, 0, 0 };
    char dir_paths[3][512];

    // Lock #1: probe cache + snapshot root-dir cache entries in a single critical section
    hook_mutex_lock(&g_ov_cache_mu);
    if (strcmp(g_ov_last_lang, lang_buf) != 0) {
        snprintf(g_ov_last_lang, sizeof(g_ov_last_lang), "%s", lang_buf);
        __sync_add_and_fetch(&g_ov_cfg_gen, 1);
    }
    uint32_t cur_gen = __sync_fetch_and_add(&g_ov_cfg_gen, 0);
    if (cacheable && g_ov_cache) {
        uint32_t base = (uint32_t)(h & OV_CACHE_MASK);
        for (uint32_t k = 0; k < OV_PROBE_STEPS; k++) {
            OvCacheEntry* e = &g_ov_cache[(base + k) & OV_CACHE_MASK];
            if (e->gen == cur_gen && e->state != 0 && e->hash == h && strcmp(e->rel, r) == 0) {
                if (e->state == 1) {
                    snprintf(out, out_sz, "%s", e->resolved);
                    hook_mutex_unlock(&g_ov_cache_mu);
                    return 1;
                }
                if (e->state == 2 && (now_ms - e->ts_ms) < OV_NEG_TTL_MS) {
                    hook_mutex_unlock(&g_ov_cache_mu);
                    return 0;
                }
                break;
            }
        }
    }
    for (int i = 0; i < 3; i++) {
        OvDirCache* dc = &g_ov_dir_cache[i];
        if (dc->gen == cur_gen && dc->exists >= 0 &&
            (dc->exists == 1 || (now_ms - dc->ts_ms) < OV_NEG_TTL_MS)) {
            dir_valid[i] = 1;
            dir_exists[i] = dc->exists;
            snprintf(dir_paths[i], sizeof(dir_paths[i]), "%s", dc->path);
        } else {
            dir_paths[i][0] = '\0';
        }
    }
    hook_mutex_unlock(&g_ov_cache_mu);

    // Tear-free snapshot of HookConfig outside g_ov_cache_mu (no lock nesting)
    HookConfig cfg;
    plat_get_hcfg_snapshot(&cfg);
    const char* cfg_roots[3] = { cfg.assets_root, cfg.data_dir, cfg.archive_dir };
    int has_dir[3] = { 0, 0, 0 };
    int dir_dirty[3] = { 0, 0, 0 };
    int any_dir_dirty = 0;
    for (int i = 0; i < 3; i++) {
        if (cfg_roots[i][0] == '\0') {
            has_dir[i] = 0;
        } else if (dir_valid[i] && strcmp(dir_paths[i], cfg_roots[i]) == 0) {
            has_dir[i] = dir_exists[i];
        } else {
            has_dir[i] = hook_dir_exists(cfg_roots[i]) ? 1 : 0;
            dir_dirty[i] = 1;
            any_dir_dirty = 1;
        }
    }

    int found = resolve_overlay_buf_uncached(r, &cfg, has_dir[0], has_dir[1], has_dir[2], out, out_sz);

    int store_entry = (cacheable && (!found || strlen(out) < sizeof(((OvCacheEntry*)0)->resolved)));
    if (any_dir_dirty || store_entry) {
        // Lock #2: commit dir cache updates and overlay cache entry in one critical section
        hook_mutex_lock(&g_ov_cache_mu);
        if (__sync_fetch_and_add(&g_ov_cfg_gen, 0) == cur_gen) {
            if (any_dir_dirty) {
                for (int i = 0; i < 3; i++) {
                    if (!dir_dirty[i]) continue;
                    OvDirCache* dc = &g_ov_dir_cache[i];
                    dc->gen = cur_gen;
                    dc->exists = has_dir[i];
                    dc->ts_ms = now_ms;
                    snprintf(dc->path, sizeof(dc->path), "%s", cfg_roots[i]);
                }
            }
            if (store_entry) {
                if (!g_ov_cache) {
                    g_ov_cache = (OvCacheEntry*)calloc(OV_CACHE_SLOTS, sizeof(OvCacheEntry));
                }
                if (g_ov_cache) {
                    uint32_t base = (uint32_t)(h & OV_CACHE_MASK);
                    OvCacheEntry* dst = NULL;
                    for (uint32_t k = 0; k < OV_PROBE_STEPS; k++) {
                        OvCacheEntry* e = &g_ov_cache[(base + k) & OV_CACHE_MASK];
                        if (e->gen != cur_gen || e->state == 0 ||
                            (e->hash == h && strcmp(e->rel, r) == 0)) {
                            dst = e;
                            break;
                        }
                    }
                    if (!dst) dst = &g_ov_cache[base];
                    dst->hash  = h;
                    dst->gen   = cur_gen;
                    dst->ts_ms = now_ms;
                    memcpy(dst->rel, r, rlen + 1);
                    if (found) {
                        dst->state = 1;
                        snprintf(dst->resolved, sizeof(dst->resolved), "%s", out);
                    } else {
                        dst->state = 2;
                        dst->resolved[0] = '\0';
                    }
                }
            }
        }
        hook_mutex_unlock(&g_ov_cache_mu);
    }
    return found;
}

static void ensure_local_res_dir(char* out_dir, size_t out_sz) {
    if (!out_dir || out_sz == 0) return;
    plat_cfg_lock();
    snprintf(out_dir, out_sz, "%s", g_hcfg.local_res_dir);
    plat_cfg_unlock();
    if (out_dir[0] != '\0') return;
    if (g_mi_get_local_data_path && p_runtime_invoke) {
        void* exc = NULL;
        void* res = p_runtime_invoke(g_mi_get_local_data_path, NULL, NULL, &exc);
        if (!exc && res) {
            char tmp[sizeof(g_hcfg.local_res_dir)];
            il2cpp_str_to_utf8(res, tmp, sizeof(tmp));
            size_t n = strlen(tmp);
            while (n > 1 && tmp[n - 1] == '/') tmp[--n] = '\0';
            plat_cfg_lock();
            snprintf(g_hcfg.local_res_dir, sizeof(g_hcfg.local_res_dir), "%s", tmp);
            plat_cfg_unlock();
            snprintf(out_dir, out_sz, "%s", tmp);
        }
    }
}

static int g_missing_res_warn_cnt = 0;

static void* resolve_overlay_path(const char* r, void* fallback_str) {
    char cand[1536];
    if (resolve_overlay_buf(r, cand, sizeof(cand))) return p_string_new(cand);
    if (r && strchr(r, '/') != NULL && g_missing_res_warn_cnt < 20) {
        g_missing_res_warn_cnt++;
        char lang_buf[32];
        copy_cfg_lang(lang_buf, sizeof(lang_buf));
        plat_log("[v6hook] WARN unresolved resource path (lang=%s plat=%s): %s", lang_buf, g_hcfg.platform, r);
    }
    if (fallback_str) return fallback_str;
    char local_dir[sizeof(g_hcfg.local_res_dir)];
    ensure_local_res_dir(local_dir, sizeof(local_dir));
    while (*r == '/') r++;
    if (*r) snprintf(cand, sizeof(cand), "%s/%s", local_dir, r);
    else snprintf(cand, sizeof(cand), "%s", local_dir);
    return p_string_new(cand);
}

static void* resolve_full_path_str(void* path_str) {
    char buf[1024];
    il2cpp_str_to_utf8(path_str, buf, sizeof(buf));
    const char* marker = strstr(buf, "/resource/");
    if (!marker) marker = strstr(buf, "\\resource\\");
    if (marker) {
        char rel[512];
        size_t j = 0;
        for (const char* p = marker + 10; *p && j + 1 < sizeof(rel); p++) {
            rel[j++] = (*p == '\\') ? '/' : *p;
        }
        rel[j] = '\0';
        char cand[1536];
        if (resolve_overlay_buf(rel, cand, sizeof(cand))) return p_string_new(cand);
    }
    return path_str;
}

static void* hook_AssetBundle_LoadFromFileAsync(void* path_str, void* method) {
    (void)method;
    void* resolved = resolve_full_path_str(path_str);
    return p_ab_load_async_internal ? p_ab_load_async_internal(resolved, 0, 0, NULL) : NULL;
}

static void* hook_FilePathUtil_LocalFilePath(void* il2cpp_path, void* method) {
    (void)method;
    char rel[512];
    il2cpp_str_to_utf8(il2cpp_path, rel, sizeof(rel));
    return resolve_overlay_path(rel, NULL);
}

static void hook_ClientUseCase_SendError(void* code_str, void* msg_str, void* method) {
    (void)method;
    char code[128], msg[512];
    il2cpp_str_to_utf8(code_str, code, sizeof(code));
    il2cpp_str_to_utf8(msg_str, msg, sizeof(msg));
    plat_log("[v6hook] ClientUseCase.SendError code=%s msg=%s", code, msg);
}

// ---- 2f. Cross-Platform Save-Slot PlayerPrefs Isolation + Tutorial Standard-Battle Guard ----
// Hooks Common.CommonEnum.PlayerPrefsTypeExtend.GetKey(PlayerPrefsType) — identical on PC & Android!
//   - Device-level settings in GetIgnoreKeyList() (sound, graphics quality, review, etc.) remain shared.
//   - All gameplay preferences (BattleOption=12, SubQuestContent=87, sort/filters, etc.) are namespaced
//     by "s_<slot_id>_e<prefs_epoch>_" fetched from GET /offline/slot/active, flushing in-memory Cache on switch/reset.
//   - During tutorial (TutorialUseCase.IsPlaying()), BattleOption (12) is always isolated to an empty key
//     so simplified-battle/auto-battle settings from another slot can NEVER freeze tutorial battles.
typedef uint8_t (*fn_bool_0)(void* method);
typedef void (*fn_void_int32)(int32_t v, void* method);

static void* g_cls_prefs_type = NULL;
static void* g_mi_enum_tostring = NULL;
static void* g_fld_prefs_cache = NULL;
static fn_void_int32 p_prefs_delete_cache = NULL;
static fn_void_int32 p_prefs_delete_key = NULL;
static fn_bool_0 p_tut_is_playing = NULL;

static char g_slot_prefs_tag[96] = "s_slot_1_e1";
static int g_slot_prefs_inited = 0;
static int g_slot_prefs_dirty = 0;
static volatile uint32_t g_slot_gen = 1;
static volatile uint64_t g_gacha_gen = 0;
static volatile int g_slot_poller_started = 0;
static volatile int g_slot_poller_wake = 0;
static char g_pref_enum_cache[256][64];
static uint8_t g_pref_enum_cached[256];

uint32_t hook_common_get_slot_gen(void) {
    return __sync_fetch_and_add(&g_slot_gen, 0);
}

uint64_t hook_common_get_gacha_gen(void) {
    return __atomic_load_n(&g_gacha_gen, __ATOMIC_ACQUIRE);
}

void hook_common_note_gacha_gen(uint64_t gen) {
    if (gen == 0) return;
    uint64_t cur = __atomic_load_n(&g_gacha_gen, __ATOMIC_ACQUIRE);
    while (gen > cur) {
        if (__atomic_compare_exchange_n(&g_gacha_gen, &cur, gen, 0,
                                        __ATOMIC_RELEASE, __ATOMIC_ACQUIRE)) {
            break;
        }
    }
}

static int is_global_device_pref_key(int32_t t) {
    // Official PlayerPrefsHelperMethod.GetIgnoreKeyList() global device/UI preference keys
    switch (t) {
        case 14: case 32: case 33: case 34:
        case 42: case 44: case 46:
        case 70: case 71: case 73: case 74:
            return 1;
        default:
            return 0;
    }
}

static void parse_json_str_field(const char* json, const char* key, char* out, size_t out_sz) {
    if (!out || out_sz == 0) return;
    out[0] = '\0';
    if (!json || !key) return;
    char pat[64];
    snprintf(pat, sizeof(pat), "\"%s\"", key);
    const char* p = strstr(json, pat);
    if (!p) return;
    p += strlen(pat);
    while (*p == ' ' || *p == ':' || *p == '\t') p++;
    if (*p != '"') return;
    p++;
    size_t j = 0;
    while (*p && *p != '"' && j + 1 < out_sz) {
        char c = *p++;
        if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
            out[j++] = c;
        }
    }
    out[j] = '\0';
}

static int parse_json_int_field(const char* json, const char* key, int def_val) {
    if (!json || !key) return def_val;
    char pat[64];
    snprintf(pat, sizeof(pat), "\"%s\"", key);
    const char* p = strstr(json, pat);
    if (!p) return def_val;
    p += strlen(pat);
    while (*p == ' ' || *p == ':' || *p == '\t') p++;
    if (*p < '0' || *p > '9') return def_val;
    return atoi(p);
}

static uint64_t parse_json_u64_field(const char* json, const char* key, uint64_t def_val) {
    if (!json || !key) return def_val;
    char pat[64];
    snprintf(pat, sizeof(pat), "\"%s\"", key);
    const char* p = strstr(json, pat);
    if (!p) return def_val;
    p += strlen(pat);
    while (*p == ' ' || *p == ':' || *p == '\t') p++;
    if (*p < '0' || *p > '9') return def_val;
    uint64_t v = 0;
    while (*p >= '0' && *p <= '9') {
        v = v * 10ULL + (uint64_t)(*p - '0');
        p++;
    }
    return v;
}

static int parse_json_bool_field(const char* json, const char* key, int def_val) {
    if (!json || !key || key[0] == '\0') return def_val;
    char pat[64];
    int pat_len = snprintf(pat, sizeof(pat), "\"%s\"", key);
    if (pat_len <= 0 || (size_t)pat_len >= sizeof(pat)) return def_val;
    const char* p = json;
    while ((p = strstr(p, pat)) != NULL) {
        p += (size_t)pat_len;
        while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') p++;
        if (*p != ':') continue;
        p++;
        while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') p++;
        if (strncmp(p, "true", 4) == 0) {
            char c = p[4];
            if (c == '\0' || c == ',' || c == '}' || c == ']' ||
                c == ' ' || c == '\t' || c == '\r' || c == '\n') {
                return 1;
            }
        } else if (strncmp(p, "false", 5) == 0) {
            char c = p[5];
            if (c == '\0' || c == ',' || c == '}' || c == ']' ||
                c == ' ' || c == '\t' || c == '\r' || c == '\n') {
                return 0;
            }
        }
        return def_val;
    }
    return def_val;
}

static void flush_playerprefs_cache(const char* tag_for_log) {
    if (!g_fld_prefs_cache || !p_field_static_get_value || !p_object_get_class || !p_runtime_invoke) return;
    void* dict = NULL;
    p_field_static_get_value(g_fld_prefs_cache, &dict);
    if (!dict) return;
    void* dcls = p_object_get_class(dict);
    void* m_clr = dcls ? p_class_get_method_from_name(dcls, "Clear", 0) : NULL;
    if (m_clr) {
        void* exc = NULL;
        p_runtime_invoke(m_clr, dict, NULL, &exc);
        if (!exc) plat_log("[v6hook] Flushed PlayerPrefsHelperMethod.Cache for slot switch (%s)",
                           tag_for_log ? tag_for_log : "");
    }
}

static void apply_active_slot_json(const char* resp) {
    if (!resp || resp[0] == '\0') return;
    char sid[48];
    parse_json_str_field(resp, "slot_id", sid, sizeof(sid));
    int ep = parse_json_int_field(resp, "prefs_epoch", 1);
    if (ep <= 0) ep = 1;
    uint64_t gg = parse_json_u64_field(resp, "gacha_gen", 0);
    if (gg > 0) {
        hook_common_note_gacha_gen(gg);
    }
    if (sid[0] == '\0') snprintf(sid, sizeof(sid), "slot_1");
    char next_tag[96];
    snprintf(next_tag, sizeof(next_tag), "s_%s_e%d", sid, ep);

    int log_init = 0;
    int log_switch = 0;
    hook_mutex_lock(&g_slot_mu);
    if (!g_slot_prefs_inited) {
        snprintf(g_slot_prefs_tag, sizeof(g_slot_prefs_tag), "%s", next_tag);
        g_slot_prefs_inited = 1;
        __sync_add_and_fetch(&g_slot_gen, 1);
        log_init = 1;
    } else if (strcmp(g_slot_prefs_tag, next_tag) != 0) {
        snprintf(g_slot_prefs_tag, sizeof(g_slot_prefs_tag), "%s", next_tag);
        g_slot_prefs_dirty = 1;
        __sync_add_and_fetch(&g_slot_gen, 1);
        log_switch = 1;
    }
    hook_mutex_unlock(&g_slot_mu);

    if (log_init) {
        plat_log("[v6hook] Slot PlayerPrefs isolation active: prefix=%s", next_tag);
    } else if (log_switch) {
        plat_log("[v6hook] Slot switch detected -> prefix=%s (queued cache flush)", next_tag);
    }
}

// Performs HTTP GET /offline/slot/active off the UnityMain hot path (sync once at init, then bg thread).
static void poll_active_slot_once(void) {
    char resp[512];
    int n = plat_http_local("GET", "/offline/slot/active", NULL, resp, sizeof(resp));
    if (n <= 0 || resp[0] == '\0') return;
    apply_active_slot_json(resp);
}

#ifdef _WIN32
static DWORD WINAPI slot_prefs_poller_thread(LPVOID arg) {
    (void)arg;
    for (;;) {
        for (int i = 0; i < 20; i++) {
            Sleep(100);
            if (__sync_bool_compare_and_swap(&g_slot_poller_wake, 1, 0)) break;
        }
        poll_active_slot_once();
    }
    return 0;
}
#else
static void* slot_prefs_poller_thread(void* arg) {
    (void)arg;
    for (;;) {
        for (int i = 0; i < 20; i++) {
            usleep(100000);
            if (__sync_bool_compare_and_swap(&g_slot_poller_wake, 1, 0)) break;
        }
        poll_active_slot_once();
    }
    return NULL;
}
#endif

static void start_slot_prefs_poller(void) {
    if (!__sync_bool_compare_and_swap(&g_slot_poller_started, 0, 1)) return;
#ifdef _WIN32
    HANDLE h = CreateThread(NULL, 0, slot_prefs_poller_thread, NULL, 0, NULL);
    if (h) {
        CloseHandle(h);
    } else {
        g_slot_poller_started = 0;
        plat_log("[v6hook] WARN CreateThread for slot prefs poller failed");
    }
#else
    pthread_t tid;
    if (pthread_create(&tid, NULL, slot_prefs_poller_thread, NULL) == 0) {
        pthread_detach(tid);
    } else {
        g_slot_poller_started = 0;
        plat_log("[v6hook] WARN pthread_create for slot prefs poller failed");
    }
#endif
}

// Non-blocking UnityMain helper: reads cached slot tag & flushes managed cache if bg poller flagged dirty.
static void get_active_slot_tag_and_flush(char* out, size_t out_sz) {
    char local_tag[96];
    int dirty = 0;
    hook_mutex_lock(&g_slot_mu);
    snprintf(local_tag, sizeof(local_tag), "%s", g_slot_prefs_tag);
    if (g_slot_prefs_dirty) {
        dirty = 1;
        g_slot_prefs_dirty = 0;
    }
    hook_mutex_unlock(&g_slot_mu);
    if (dirty) {
        flush_playerprefs_cache(local_tag);
    }
    if (out && out_sz > 0) {
        snprintf(out, out_sz, "%s", local_tag);
    }
}

static void refresh_active_slot_tag(int force) {
    if (force) {
        __sync_lock_test_and_set(&g_slot_poller_wake, 1);
    }
    get_active_slot_tag_and_flush(NULL, 0);
}

void hook_common_on_battle_setup(void) {
    refresh_active_slot_tag(1);
    if (p_tut_is_playing && p_tut_is_playing(NULL)) {
        if (p_prefs_delete_key) {
            p_prefs_delete_key(12, NULL); // Delete __tut_clean_BattleOption + evict Cache[12]
        } else if (p_prefs_delete_cache) {
            p_prefs_delete_cache(12, NULL); // Fallback: evict BattleOption from Cache
        }
        plat_log("[v6hook] Tutorial battle detected -> cleared BattleOption (forcing standard animation)");
    }
}

static void* hook_PlayerPrefsTypeExtend_GetKey(int32_t type, void* method) {
    (void)method;
    char base_key[96];
    base_key[0] = '\0';
    if (type >= 0 && type < 256 && __atomic_load_n(&g_pref_enum_cached[type], __ATOMIC_ACQUIRE) != 0) {
        snprintf(base_key, sizeof(base_key), "%s", g_pref_enum_cache[type]);
    } else {
        if (g_cls_prefs_type && g_mi_enum_tostring && p_value_box && p_runtime_invoke) {
            int32_t tv = type;
            void* boxed = p_value_box(g_cls_prefs_type, &tv);
            if (boxed) {
                void* exc = NULL;
                void* s = p_runtime_invoke(g_mi_enum_tostring, boxed, NULL, &exc);
                if (!exc && s) il2cpp_str_to_utf8(s, base_key, sizeof(base_key));
            }
        }
        if (base_key[0] == '\0') {
            snprintf(base_key, sizeof(base_key), "PrefKey_%d", (int)type);
        }
        if (type >= 0 && type < 256) {
            hook_mutex_lock(&g_slot_mu);
            if (__atomic_load_n(&g_pref_enum_cached[type], __ATOMIC_RELAXED) == 0) {
                snprintf(g_pref_enum_cache[type], sizeof(g_pref_enum_cache[type]), "%s", base_key);
                __atomic_store_n(&g_pref_enum_cached[type], 1, __ATOMIC_RELEASE);
            }
            hook_mutex_unlock(&g_slot_mu);
        }
    }
    if (is_global_device_pref_key(type)) {
        return p_string_new(base_key);
    }
    if (type == 12 && p_tut_is_playing && p_tut_is_playing(NULL)) {
        // Tutorial battle guard: isolate BattleOption to a guaranteed-empty key
        return p_string_new("__tut_clean_BattleOption");
    }
    char tag_buf[96];
    get_active_slot_tag_and_flush(tag_buf, sizeof(tag_buf));
    char scoped[224];
    snprintf(scoped, sizeof(scoped), "%s_%s", tag_buf, base_key);
    return p_string_new(scoped);
}

// ---- 2g. Alter.UI.ItemConsumptionPopupBehaviour.Initialize (TW official word order + EN spacing, dynamic lang) ----
typedef void (*fn_icp_init)(void* self, void* item_name, int32_t item_count, void* decide_cb, void* cancel_cb, void* method);
typedef void (*fn_popup_setup_close)(void* self, void* ua, void* method);
typedef void (*fn_btn_change_normal)(void* btn, void* method);
typedef void (*fn_btn_set_listener)(void* btn, int32_t sound_type, void* ua_arr, void* method);
typedef void (*fn_ua_ctor)(void* ua, void* target, intptr_t method_ptr, void* method);

static fn_icp_init p_orig_icp_init = NULL;
static size_t g_icp_off_decide = 0;
static size_t g_icp_off_cancel = 0;
static size_t g_icp_off_btn_cancel = 0;
static size_t g_icp_off_btn_ok = 0;
static size_t g_icp_off_message = 0;
static void* g_icp_mi_b0 = NULL;
static void* g_icp_mi_b1 = NULL;
static void* g_icp_mi_b2 = NULL;
static void* g_cls_unity_action = NULL;
static fn_ua_ctor p_ua_ctor = NULL;
static fn_popup_setup_close p_popup_setup_close = NULL;
static fn_btn_change_normal p_btn_change_normal = NULL;
static fn_btn_set_listener p_btn_set_listener = NULL;
static void* g_mi_tmp_set_text_icp = NULL;

static void* make_unity_action_for(void* target, void* mi) {
    if (!g_cls_unity_action || !p_object_new || !p_ua_ctor || !mi) return NULL;
    void* ua = p_object_new(g_cls_unity_action);
    if (!ua) return NULL;
    p_ua_ctor(ua, target, (intptr_t)mi, NULL);
    return ua;
}

static void* make_unity_action_arr1(void* ua) {
    if (!g_cls_unity_action || !p_array_new || !ua) return NULL;
    void* arr = p_array_new(g_cls_unity_action, 1);
    if (!arr) return NULL;
    set_managed_field(arr, (void**)((uint8_t*)arr + 32), ua);
    return arr;
}

static void hook_ItemConsumptionPopup_Initialize(
    void* self, void* item_name, int32_t item_count, void* decide_cb, void* cancel_cb, void* method) {
    if (!self) return;
    char lang_buf[32];
    copy_cfg_lang(lang_buf, sizeof(lang_buf));
    int is_tw = (strcmp(lang_buf, "zh-TW") == 0 || strcmp(lang_buf, "zh_tw") == 0);
    int is_en = (strcmp(lang_buf, "en") == 0 || strcmp(lang_buf, "EN") == 0);
    if (!is_tw && !is_en && p_orig_icp_init) {
        p_orig_icp_init(self, item_name, item_count, decide_cb, cancel_cb, method);
        return;
    }
    if (g_icp_off_decide) set_managed_field(self, (void**)((uint8_t*)self + g_icp_off_decide), decide_cb);
    if (g_icp_off_cancel) set_managed_field(self, (void**)((uint8_t*)self + g_icp_off_cancel), cancel_cb);

    void* btn_cancel = g_icp_off_btn_cancel ? *(void**)((uint8_t*)self + g_icp_off_btn_cancel) : NULL;
    void* btn_ok     = g_icp_off_btn_ok     ? *(void**)((uint8_t*)self + g_icp_off_btn_ok)     : NULL;
    if (btn_cancel && p_btn_change_normal) p_btn_change_normal(btn_cancel, NULL);
    if (btn_ok     && p_btn_change_normal) p_btn_change_normal(btn_ok, NULL);

    if (p_popup_setup_close && g_icp_mi_b0) {
        void* ua0 = make_unity_action_for(self, g_icp_mi_b0);
        if (ua0) p_popup_setup_close(self, ua0, NULL);
    }
    if (btn_cancel && p_btn_set_listener && g_icp_mi_b1) {
        void* arr1 = make_unity_action_arr1(make_unity_action_for(self, g_icp_mi_b1));
        if (arr1) p_btn_set_listener(btn_cancel, 0, arr1, NULL);
    }
    if (btn_ok && p_btn_set_listener && g_icp_mi_b2) {
        void* arr2 = make_unity_action_arr1(make_unity_action_for(self, g_icp_mi_b2));
        if (arr2) p_btn_set_listener(btn_ok, 0, arr2, NULL);
    }

    void* msg_tmp = g_icp_off_message ? *(void**)((uint8_t*)self + g_icp_off_message) : NULL;
    if (msg_tmp && g_mi_tmp_set_text_icp && p_runtime_invoke) {
        char name_buf[256];
        hook_common_str_to_utf8(item_name, name_buf, sizeof(name_buf));
        char formatted[512];
        if (is_tw) {
            // Verbatim official TW 4.3.0 literals from ItemConsumptionPopupBehaviour::Initialize
            snprintf(formatted, sizeof(formatted), "將消耗%d個<color=#ff8c00>%s</color>。\n確定要出擊嗎?", (int)item_count, name_buf);
        } else {
            // Verbatim official EN 4.3.0 literals from ItemConsumptionPopupBehaviour::Initialize
            snprintf(formatted, sizeof(formatted), "<color=#ff8c00>%s</color> %d will be consumed.\nDo you really want to sortie?", name_buf, (int)item_count);
        }
        void* s = p_string_new(formatted);
        void* params[1] = { s };
        void* exc = NULL;
        p_runtime_invoke(g_mi_tmp_set_text_icp, msg_tmp, params, &exc);
    }

    if (p_base_get_state && p_substate_set_state) {
        void* st = p_base_get_state(self, NULL);
        if (st) p_substate_set_state(st, 2, 1, NULL);
    }
}

// ---- 2h. Wave 3A Native Deadlock & Race Guards ----

// ---- 2h1. P0-12: LoadingUiCanvas.EndLoadingScreen Inactive/Idle Guard (ICF-guarded) ----
// Prevents setting state=2 on an inactive LoadingUiCanvas (which causes IsLoadingScreen()==true forever
// and mis-parents PopupCanvas under LoadingController).
// On Win64 GameAssembly.dll, MSVC /OPT:ICF folds 57 identical "this.state.SetState(2, true)" methods
// to the same address; non-LoadingUiCanvas peers execute the exact original body untouched.
typedef uint8_t (*fn_go_get_active_self)(void* go, void* method);
static fn_go_get_active_self p_go_get_active_self = NULL;
static void* g_cls_loading_ui_canvas = NULL;

static void hook_LoadingUiCanvas_EndLoadingScreen(void* self, void* method) {
    (void)method;
    if (!self) return;
    if (g_cls_loading_ui_canvas && p_object_get_class &&
        p_object_get_class(self) == g_cls_loading_ui_canvas) {
        if (p_comp_get_go && p_go_get_active_self) {
            void* go = p_comp_get_go(self, NULL);
            if (!go || !p_go_get_active_self(go, NULL)) {
                return;
            }
        }
        if (p_base_get_state && p_substate_is_state) {
            void* st = p_base_get_state(self, NULL);
            if (!st || p_substate_is_state(st, 0, NULL)) {
                return;
            }
        }
    }
    if (p_base_get_state && p_substate_set_state) {
        void* st = p_base_get_state(self, NULL);
        if (st) p_substate_set_state(st, 2, 1, NULL);
    }
}

// ---- 2h2. P0-10 & P0-11: Tutorial Engine Re-Entry Reset & Retry-Zero Softlock Guards ----
typedef struct {
    void* state;
    void* ui_behaviour;
    uint8_t is_transition;
    uint8_t is_press;
    void* tutorial_id;
} StTutorialCommandParam;

_Static_assert(sizeof(StTutorialCommandParam) == 32, "StTutorialCommandParam ABI size must be 32 bytes");

typedef void*   (*fn_tut_get_commands)(void* self, void* tutorial_id, void* method);
typedef uint8_t (*fn_tut_cmd_execute)(void* self, StTutorialCommandParam param, void* method);
typedef void    (*fn_tut_set_can_input)(uint8_t can_input, void* method);

static fn_tut_get_commands p_orig_tut_get_commands = NULL;
static fn_tut_cmd_execute  p_orig_tut_btn_execute = NULL;
static fn_tut_cmd_execute  p_orig_tut_thumb_execute = NULL;
static fn_tut_cmd_execute  p_orig_tut_map_execute = NULL;
static fn_tut_set_can_input p_tut_set_can_input = NULL;

static void* g_cls_tut_btn = NULL;
static void* g_cls_tut_thumb = NULL;
static void* g_cls_tut_map = NULL;
static void* g_cls_tut_wait_tr = NULL;

static size_t g_tut_btn_off_clicked = 0;
static size_t g_tut_btn_off_retry = 0;
static size_t g_tut_thumb_off_retry = 0;
static size_t g_tut_thumb_off_tapwait = 0;
static size_t g_tut_map_off_retry = 0;
static size_t g_tut_wait_off_chkpopup = 0;

#define TUT_RETRY_SLOTS 32
typedef struct {
    void* inst;
    int32_t retries;
} TutRetrySlot;
static TutRetrySlot g_tut_retry_slots[TUT_RETRY_SLOTS];

static void tut_retry_clear(void* inst) {
    if (!inst) return;
    for (int i = 0; i < TUT_RETRY_SLOTS; i++) {
        if (g_tut_retry_slots[i].inst == inst) {
            g_tut_retry_slots[i].inst = NULL;
            g_tut_retry_slots[i].retries = 0;
        }
    }
}

static int32_t tut_retry_inc(void* inst) {
    if (!inst) return 1;
    int empty = -1;
    for (int i = 0; i < TUT_RETRY_SLOTS; i++) {
        if (g_tut_retry_slots[i].inst == inst) {
            g_tut_retry_slots[i].retries++;
            return g_tut_retry_slots[i].retries;
        }
        if (empty < 0 && g_tut_retry_slots[i].inst == NULL) empty = i;
    }
    int slot = (empty >= 0) ? empty : 0;
    g_tut_retry_slots[slot].inst = inst;
    g_tut_retry_slots[slot].retries = 1;
    return 1;
}

static void* hook_TutorialDataStore_GetTutorialCommands(void* self, void* tutorial_id, void* method) {
    void* list = p_orig_tut_get_commands ? p_orig_tut_get_commands(self, tutorial_id, method) : NULL;
    if (!list || !p_object_get_class) return list;

    // TutorialDataStore.GetTutorialCommands has only one caller (TutorialCommandController.StartTutorial),
    // so resetting mutable fields on cached command models here is 100% re-entry safe.
    void* lcls = p_object_get_class(list);
    void* f_items = lcls ? p_class_get_field_from_name(lcls, "_items") : NULL;
    void* f_size  = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
    if (!f_items || !f_size) return list;

    void* arr = *(void**)((uint8_t*)list + p_field_get_offset(f_items));
    int32_t cnt = *(int32_t*)((uint8_t*)list + p_field_get_offset(f_size));
    if (!arr || cnt <= 0 || cnt > 2048) return list;

    void** elems = (void**)((uint8_t*)arr + 32);
    for (int32_t i = 0; i < cnt; i++) {
        void* elem = elems[i];
        if (!elem) continue;
        void* ecls = p_object_get_class(elem);
        if (!ecls) continue;
        if (ecls == g_cls_tut_btn) {
            if (g_tut_btn_off_clicked) *(uint8_t*)((uint8_t*)elem + g_tut_btn_off_clicked) = 0;
            if (g_tut_btn_off_retry)   *(int32_t*)((uint8_t*)elem + g_tut_btn_off_retry) = 0;
            tut_retry_clear(elem);
        } else if (ecls == g_cls_tut_thumb) {
            if (g_tut_thumb_off_retry)   *(int32_t*)((uint8_t*)elem + g_tut_thumb_off_retry) = 0;
            if (g_tut_thumb_off_tapwait) *(uint8_t*)((uint8_t*)elem + g_tut_thumb_off_tapwait) = 0;
            tut_retry_clear(elem);
        } else if (ecls == g_cls_tut_map) {
            if (g_tut_map_off_retry) *(int32_t*)((uint8_t*)elem + g_tut_map_off_retry) = 0;
            tut_retry_clear(elem);
        } else if (ecls == g_cls_tut_wait_tr) {
            if (g_tut_wait_off_chkpopup) *(uint8_t*)((uint8_t*)elem + g_tut_wait_off_chkpopup) = 0;
        }
    }
    return list;
}

static uint8_t hook_TutDispButton_Execute(void* self, StTutorialCommandParam param, void* method) {
    int32_t st_before = (param.state && p_substate_get_state) ? p_substate_get_state(param.state, NULL) : -1;
    uint8_t ret = p_orig_tut_btn_execute ? p_orig_tut_btn_execute(self, param, method) : 0;
    if (!self) return ret;
    int32_t st_after = (param.state && p_substate_get_state) ? p_substate_get_state(param.state, NULL) : -1;

    if (st_before == 0 && st_after == 10 && !ret) {
        int32_t cnt = tut_retry_inc(self);
        if (g_tut_btn_off_retry) *(int32_t*)((uint8_t*)self + g_tut_btn_off_retry) = cnt;
        if (cnt >= 5) {
            tut_retry_clear(self);
            plat_log("[v6hook] P0-10 TutorialCommandUIDispButtonModel hit retry limit (%d) -> skipping missing button", (int)cnt);
            if (p_tut_set_can_input) p_tut_set_can_input(0, NULL);
            return 1;
        }
    } else if (ret || (st_before == 0 && st_after == 1)) {
        tut_retry_clear(self);
    }
    return ret;
}

static uint8_t hook_TutDispUnitThumb_Execute(void* self, StTutorialCommandParam param, void* method) {
    int32_t st_before = (param.state && p_substate_get_state) ? p_substate_get_state(param.state, NULL) : -1;
    uint8_t ret = p_orig_tut_thumb_execute ? p_orig_tut_thumb_execute(self, param, method) : 0;
    if (!self) return ret;
    int32_t st_after = (param.state && p_substate_get_state) ? p_substate_get_state(param.state, NULL) : -1;

    if ((st_before == 0 || st_before == 1) && st_after == 10 && !ret) {
        int32_t cnt = tut_retry_inc(self);
        if (g_tut_thumb_off_retry) *(int32_t*)((uint8_t*)self + g_tut_thumb_off_retry) = cnt;
        if (cnt >= 5) {
            tut_retry_clear(self);
            plat_log("[v6hook] P0-10 TutorialCommandUIDispUnitThumbModel hit retry limit (%d) -> skipping missing thumb", (int)cnt);
            if (p_tut_set_can_input) p_tut_set_can_input(0, NULL);
            return 1;
        }
    } else if (ret || (st_after >= 2 && st_after != 10)) {
        tut_retry_clear(self);
    }
    return ret;
}

static uint8_t hook_TutDispMapNode_Execute(void* self, StTutorialCommandParam param, void* method) {
    int32_t st_before = (param.state && p_substate_get_state) ? p_substate_get_state(param.state, NULL) : -1;
    uint8_t ret = p_orig_tut_map_execute ? p_orig_tut_map_execute(self, param, method) : 0;
    if (!self) return ret;
    int32_t st_after = (param.state && p_substate_get_state) ? p_substate_get_state(param.state, NULL) : -1;

    if (st_before == 0 && st_after == 10 && !ret) {
        int32_t cnt = tut_retry_inc(self);
        if (g_tut_map_off_retry) *(int32_t*)((uint8_t*)self + g_tut_map_off_retry) = cnt;
        if (cnt >= 5) {
            tut_retry_clear(self);
            plat_log("[v6hook] P0-10 TutorialCommandUIDispMapNodeModel hit retry limit (%d) -> advancing to hide state", (int)cnt);
            if (param.state && p_substate_set_state) {
                p_substate_set_state(param.state, 1, 1, NULL);
            }
            return 0;
        }
    } else if (ret || (st_before == 0 && st_after != 0 && st_after != 10)) {
        tut_retry_clear(self);
    }
    return ret;
}

// ---- 2h3. P0-8, P0-9, P1-3: PopupController Guards ----
typedef void    (*fn_bitflag_reset)(void* bf, void* method);
typedef uint8_t (*fn_bitflag_has)(void* bf, int32_t bit, void* method);
typedef void    (*fn_bitflag_bitop)(void* bf, int32_t bit, void* method);

static fn_bitflag_reset p_bitflag_reset = NULL;
static fn_bitflag_has   p_bitflag_has = NULL;
static fn_bitflag_bitop p_bitflag_add = NULL;
static fn_bitflag_bitop p_bitflag_del = NULL;

static fn_void_self p_orig_pc_release_all = NULL;
static fn_void_self p_orig_pc_update = NULL;
static fn_void_self p_orig_pc_load_cb = NULL;

static size_t g_pc_off_flag = 0;
static size_t g_pc_off_req_popup = 0;
static size_t g_pc_dc29_1_off_popup = 0;
static size_t g_pc_dc29_1_off_locals1 = 0;
static size_t g_pc_dc29_0_off_this = 0;

static int g_pc_deferred_open_bit0 = 0;

static void hook_PopupController_ReleaseAll(void* self, void* method) {
    if (p_orig_pc_release_all) p_orig_pc_release_all(self, method);
    g_pc_deferred_open_bit0 = 0;
    if (self && g_pc_off_flag && p_bitflag_reset) {
        void* flag = *(void**)((uint8_t*)self + g_pc_off_flag);
        if (flag) p_bitflag_reset(flag, NULL);
    }
}

static void hook_PopupController_LoadCb(void* self, void* method) {
    if (!self || !p_orig_pc_load_cb) return;
    void* closure_popup = g_pc_dc29_1_off_popup ? *(void**)((uint8_t*)self + g_pc_dc29_1_off_popup) : NULL;
    void* locals1 = g_pc_dc29_1_off_locals1 ? *(void**)((uint8_t*)self + g_pc_dc29_1_off_locals1) : NULL;
    void* controller = (locals1 && g_pc_dc29_0_off_this) ? *(void**)((uint8_t*)locals1 + g_pc_dc29_0_off_this) : NULL;

    if (!closure_popup || !controller || !g_pc_off_req_popup) {
        p_orig_pc_load_cb(self, method);
        return;
    }

    void** req_slot = (void**)((uint8_t*)controller + g_pc_off_req_popup);
    void* cur_req = *req_slot;
    if (cur_req == closure_popup) {
        // Fast path: no concurrent Open(B) overwrote _requestPopup during State 1 load
        p_orig_pc_load_cb(self, method);
        return;
    }

    // P0-8: _requestPopup was overwritten (or cleared) while this popup was loading!
    // Temporarily restore closure->popup so PopupController.cs:307 reads a non-null entity,
    // then restore pending_req and re-arm _flag bit 0 so popup B opens immediately after A.
    void* pending_req = cur_req;
    set_managed_field(controller, req_slot, closure_popup);
    p_orig_pc_load_cb(self, method);

    if (pending_req != NULL && (*req_slot == closure_popup || *req_slot == NULL)) {
        set_managed_field(controller, req_slot, pending_req);
        if (g_pc_off_flag && p_bitflag_add) {
            void* flag = *(void**)((uint8_t*)controller + g_pc_off_flag);
            if (flag) p_bitflag_add(flag, 0, NULL);
        }
        plat_log("[v6hook] P0-8 PopupController load guard preserved queued Open(B)=%p after load of A=%p",
                 pending_req, closure_popup);
    }
}

static void hook_PopupController_Update(void* self, void* method) {
    if (!self || !p_orig_pc_update) return;
    if (!g_pc_off_flag || !p_base_get_state || !p_substate_get_state ||
        !p_bitflag_has || !p_bitflag_add || !p_bitflag_del) {
        p_orig_pc_update(self, method);
        return;
    }

    void* st = p_base_get_state(self, NULL);
    void* flag = *(void**)((uint8_t*)self + g_pc_off_flag);
    int32_t cur_state = st ? p_substate_get_state(st, NULL) : -1;

    if (g_pc_deferred_open_bit0 && flag && (cur_state == 0 || cur_state == 3)) {
        p_bitflag_add(flag, 0, NULL);
        g_pc_deferred_open_bit0 = 0;
    }

    int hid_open_this_frame = 0;
    if (cur_state == 2 && flag && p_bitflag_has(flag, 0, NULL) && p_bitflag_has(flag, 1, NULL)) {
        // P0-9: Both Open (bit 0) and Close (bit 1) are pending while a popup is open (State 2).
        // Hide bit 0 for this Update so Close (bit 1) runs first (State 3), then restore bit 0.
        p_bitflag_del(flag, 0, NULL);
        g_pc_deferred_open_bit0 = 1;
        hid_open_this_frame = 1;
    }

    p_orig_pc_update(self, method);

    if (hid_open_this_frame && g_pc_deferred_open_bit0) {
        void* st_after = p_base_get_state(self, NULL);
        int32_t next_state = st_after ? p_substate_get_state(st_after, NULL) : -1;
        if (next_state == 3 || next_state == 0) {
            void* flag_after = *(void**)((uint8_t*)self + g_pc_off_flag);
            if (flag_after) p_bitflag_add(flag_after, 0, NULL);
            g_pc_deferred_open_bit0 = 0;
        }
    }
}

// ---- 2h4. P0-7: NetworkManager.ResolveApiList Finally1 Callback-Disable Guard (re-entry safe stack) ----
// Suppresses ONLY the single EventSystemUtility.Enable() inside <ResolveApiList>d__12.<>m__Finally1
// when the API's Finish() callback in the same MoveNext() invocation explicitly called Disable()
// (and did not re-Enable() before Finally1). Never alters global EventSystemUtility semantics.
typedef uint8_t (*fn_bool_self)(void* self, void* method);
typedef void    (*fn_void_static_0)(void* method);

static fn_bool_self     p_orig_ral_movenext = NULL;
static fn_void_self     p_orig_ral_finally1 = NULL;
static fn_void_static_0 p_orig_es_enable = NULL;
static fn_void_static_0 p_orig_es_disable = NULL;
static size_t           g_ral_off_state = 0;

#define RAL_MAX_DEPTH 8
typedef struct {
    void* self;
    int   armed;
    int   cb_disabled;
    int   in_finally1;
} RalFrame;

static uintptr_t g_ral_track_tid = 0;
static RalFrame  g_ral_stack[RAL_MAX_DEPTH];
static int       g_ral_depth = 0;

static uint8_t hook_ResolveApiList_MoveNext(void* self, void* method) {
    if (!p_orig_ral_movenext) return 0;
    int32_t st = (self && g_ral_off_state) ? *(int32_t*)((uint8_t*)self + g_ral_off_state) : -1;
    uintptr_t tid = hook_current_tid();

    int arm_now = (st == 1 || st == 2 || st == 3);
    int pushed_idx = -1;
    if (arm_now && (g_ral_depth == 0 || tid == g_ral_track_tid)) {
        if (g_ral_depth == 0) {
            g_ral_track_tid = tid;
        }
        if (g_ral_depth < RAL_MAX_DEPTH) {
            pushed_idx = g_ral_depth++;
            g_ral_stack[pushed_idx].self = self;
            g_ral_stack[pushed_idx].armed = 1;
            g_ral_stack[pushed_idx].cb_disabled = 0;
            g_ral_stack[pushed_idx].in_finally1 = 0;
        }
    }

    uint8_t res = p_orig_ral_movenext(self, method);

    if (pushed_idx >= 0 && tid == g_ral_track_tid) {
        if (g_ral_depth > pushed_idx) {
            g_ral_depth = pushed_idx;
        }
    }
    return res;
}

static void hook_ResolveApiList_Finally1(void* self, void* method) {
    if (!p_orig_ral_finally1) return;
    if (g_ral_depth > 0 && hook_current_tid() == g_ral_track_tid) {
        int match = -1;
        for (int i = g_ral_depth - 1; i >= 0; i--) {
            if (g_ral_stack[i].self == self && g_ral_stack[i].armed) {
                match = i;
                break;
            }
        }
        if (match >= 0) {
            int prev_fin = g_ral_stack[match].in_finally1;
            g_ral_stack[match].in_finally1 = 1;
            p_orig_ral_finally1(self, method);
            g_ral_stack[match].in_finally1 = prev_fin;
            if (prev_fin == 0) {
                // Disarm & pop immediately after terminal Finally1 so C++ exception unwind
                // past MoveNext's C epilogue can never leave a stale frame on the stack.
                g_ral_stack[match].cb_disabled = 0;
                g_ral_stack[match].armed = 0;
                if (g_ral_depth > match) {
                    g_ral_depth = match;
                }
            }
            return;
        }
    }
    p_orig_ral_finally1(self, method);
}

static void hook_EventSystemUtility_Disable(void* method) {
    if (g_ral_depth > 0 && hook_current_tid() == g_ral_track_tid) {
        RalFrame* top = &g_ral_stack[g_ral_depth - 1];
        if (top->armed && !top->in_finally1) {
            top->cb_disabled = 1;
        }
    }
    if (p_orig_es_disable) p_orig_es_disable(method);
}

static void hook_EventSystemUtility_Enable(void* method) {
    if (g_ral_depth > 0 && hook_current_tid() == g_ral_track_tid) {
        RalFrame* top = &g_ral_stack[g_ral_depth - 1];
        if (top->armed) {
            if (top->in_finally1) {
                int suppress = top->cb_disabled;
                top->cb_disabled = 0;
                top->in_finally1 = 0;
                top->armed = 0;
                if (suppress) {
                    plat_log("[v6hook] P0-7 Suppressed ResolveApiList.Finally1 Enable() overriding callback Disable()");
                    return;
                }
            } else {
                top->cb_disabled = 0;
            }
        }
    }
    if (p_orig_es_enable) p_orig_es_enable(method);
}

// ---- 3. Shared Synchronous Hook Installer ----
void* hook_common_find_image(const char* target_name) {
    if (!p_domain_get || !p_domain_get_assemblies) return NULL;
    void* dom = p_domain_get();
    if (!dom) return NULL;
    size_t count = 0;
    void** assemblies = p_domain_get_assemblies(dom, &count);
    if (!assemblies || count == 0) return NULL;
    for (size_t i = 0; i < count; i++) {
        void* img = p_assembly_get_image(assemblies[i]);
        if (!img) continue;
        const char* name = p_image_get_name(img);
        if (name && strcmp(name, target_name) == 0) return img;
    }
    return NULL;
}

static volatile int g_hooks_installed = 0;

int hook_common_is_installed(void) {
    return g_hooks_installed;
}

void hook_common_install_all(void* il2cpp_lib) {
    if (!__sync_bool_compare_and_swap(&g_hooks_installed, 0, 1)) return;
    ensure_hook_mutexes();
    if (!il2cpp_lib) {
        plat_log("[v6hook] ERROR hook_common_install_all called with NULL lib");
        return;
    }

    p_domain_get = (fn_domain_get)plat_dlsym(il2cpp_lib, "il2cpp_domain_get");
    p_domain_get_assemblies = (fn_domain_get_assemblies)plat_dlsym(il2cpp_lib, "il2cpp_domain_get_assemblies");
    p_assembly_get_image = (fn_assembly_get_image)plat_dlsym(il2cpp_lib, "il2cpp_assembly_get_image");
    p_image_get_name = (fn_image_get_name)plat_dlsym(il2cpp_lib, "il2cpp_image_get_name");
    p_class_from_name = (fn_class_from_name)plat_dlsym(il2cpp_lib, "il2cpp_class_from_name");
    p_class_get_nested_types = (fn_class_get_nested_types)plat_dlsym(il2cpp_lib, "il2cpp_class_get_nested_types");
    p_class_get_name = (fn_class_get_name)plat_dlsym(il2cpp_lib, "il2cpp_class_get_name");
    p_class_get_method_from_name = (fn_class_get_method_from_name)plat_dlsym(il2cpp_lib, "il2cpp_class_get_method_from_name");
    p_class_get_field_from_name = (fn_class_get_field_from_name)plat_dlsym(il2cpp_lib, "il2cpp_class_get_field_from_name");
    p_field_get_offset = (fn_field_get_offset)plat_dlsym(il2cpp_lib, "il2cpp_field_get_offset");
    p_string_new = (fn_string_new)plat_dlsym(il2cpp_lib, "il2cpp_string_new");
    p_string_new_utf16 = (fn_string_new_utf16)plat_dlsym(il2cpp_lib, "il2cpp_string_new_utf16");
    p_string_chars = (fn_string_chars)plat_dlsym(il2cpp_lib, "il2cpp_string_chars");
    p_string_length = (fn_string_length)plat_dlsym(il2cpp_lib, "il2cpp_string_length");
    p_object_get_class = (fn_object_get_class)plat_dlsym(il2cpp_lib, "il2cpp_object_get_class");
    p_object_new = (fn_object_new)plat_dlsym(il2cpp_lib, "il2cpp_object_new");
    p_class_get_type = (fn_class_get_type)plat_dlsym(il2cpp_lib, "il2cpp_class_get_type");
    p_type_get_object = (fn_type_get_object)plat_dlsym(il2cpp_lib, "il2cpp_type_get_object");
    p_runtime_invoke = (fn_runtime_invoke)plat_dlsym(il2cpp_lib, "il2cpp_runtime_invoke");
    p_value_box = (fn_value_box)plat_dlsym(il2cpp_lib, "il2cpp_value_box");
    p_array_new = (fn_array_new)plat_dlsym(il2cpp_lib, "il2cpp_array_new");
    p_array_length = (fn_array_length)plat_dlsym(il2cpp_lib, "il2cpp_array_length");
    p_field_static_get_value = (fn_field_static_get_value)plat_dlsym(il2cpp_lib, "il2cpp_field_static_get_value");
    p_resolve_icall = (fn_resolve_icall)plat_dlsym(il2cpp_lib, "il2cpp_resolve_icall");
    p_gc_wbarrier_set_field = (fn_gc_wbarrier_set_field)plat_dlsym(il2cpp_lib, "il2cpp_gc_wbarrier_set_field");
    ingame_ui_bind_extra_symbols(il2cpp_lib);

    if (!p_domain_get || !p_domain_get_assemblies || !p_assembly_get_image || !p_image_get_name ||
        !p_class_from_name || !p_class_get_method_from_name || !p_class_get_field_from_name ||
        !p_field_get_offset || !p_string_new) {
        plat_log("[v6hook] ERROR Missing required il2cpp_* export");
        return;
    }

    void* img = hook_common_find_image("Assembly-CSharp.dll");
    if (!img) {
        plat_log("[v6hook] ERROR Assembly-CSharp.dll image not found after il2cpp_init");
        return;
    }
    plat_log("[v6hook] Assembly-CSharp.dll image=%p (plat=%s port=%d)", img, g_hcfg.platform, g_hcfg.port);

    void* core_img = hook_common_find_image("UnityEngine.CoreModule.dll");
    if (core_img) {
        void* comp_cls = p_class_from_name(core_img, "UnityEngine", "Component");
        void* go_cls = p_class_from_name(core_img, "UnityEngine", "GameObject");
        void* m_go = comp_cls ? p_class_get_method_from_name(comp_cls, "get_gameObject", 0) : NULL;
        void* m_sa = go_cls ? p_class_get_method_from_name(go_cls, "SetActive", 1) : NULL;
        void* m_as = go_cls ? p_class_get_method_from_name(go_cls, "get_activeSelf", 0) : NULL;
        if (m_go && *(void**)m_go) p_comp_get_go = (fn_comp_get_go)(*(void**)m_go);
        if (m_sa && *(void**)m_sa) p_go_set_active = (fn_go_set_active)(*(void**)m_sa);
        if (m_as && *(void**)m_as) p_go_get_active_self = (fn_go_get_active_self)(*(void**)m_as);
    }

    // A) TellMeDomainProductionConfig..ctor
    void* cfg_cls = p_class_from_name(img, "Base.Environment.TellMe.Domain.Model", "TellMeDomainProductionConfig");
    if (cfg_cls) {
        char base[64], req_uri[96], asset_uri[96], back_uri[96], master_uri[96], pubsub_uri[96], misc_uri[96], notif_uri[96];
        snprintf(base, sizeof(base), "http://127.0.0.1:%d", g_hcfg.port);
        snprintf(req_uri, sizeof(req_uri), "http://127.0.0.1:%d/v1/tell-me-domain", g_hcfg.port);
        snprintf(asset_uri, sizeof(asset_uri), "http://127.0.0.1:%d/assets/{0}/", g_hcfg.port);
        snprintf(back_uri, sizeof(back_uri), "http://127.0.0.1:%d/v1/", g_hcfg.port);
        snprintf(master_uri, sizeof(master_uri), "http://127.0.0.1:%d/master/", g_hcfg.port);
        snprintf(pubsub_uri, sizeof(pubsub_uri), "ws://127.0.0.1:%d/graphql/", g_hcfg.port);
        snprintf(misc_uri, sizeof(misc_uri), "http://127.0.0.1:%d/misc/", g_hcfg.port);
        snprintf(notif_uri, sizeof(notif_uri), "http://127.0.0.1:%d/notification/", g_hcfg.port);

        add_cfg_field(cfg_cls, "REQUEST_BASE_URI", base);
        add_cfg_field(cfg_cls, "REQUEST_URI", req_uri);
        add_cfg_field(cfg_cls, "APP_NAME", "tell-me-domain");
        add_cfg_field(cfg_cls, "CLIENT_SECRET", "offline-secret");
        add_cfg_field(cfg_cls, "CLIENT_ID", "offline-client");
        add_cfg_field(cfg_cls, "SIGNATURE_BASE_FORMAT", "POST /v1/{0}?version={1}&platform={2} HTTP/1.1\n{3}\n{4}");
        add_cfg_field(cfg_cls, "AUTHORIZATION_HEADER_NAME", "Authorization");
        add_cfg_field(cfg_cls, "AUTHORIZATION_HEADER_FORMAT", "TELL-ME-DOMAIN client_id=\"{0}\", ts=\"{1}\", signature=\"{2}\"");
        add_cfg_field(cfg_cls, "VERSION_PLATFORM_JSON_FORMAT", "{{\"version\": \"{0}\", \"platform\": \"{1}\"}}");
        add_cfg_field(cfg_cls, "PRODUCTION_HOST_ENVIRONMENT_NAME", "prod");
        add_cfg_field(cfg_cls, "PRODUCTION_ASSETBUNDLE_BASE_URI", asset_uri);
        add_cfg_field(cfg_cls, "PRODUCTION_BACKEND_BASE_URI", back_uri);
        add_cfg_field(cfg_cls, "PRODUCTION_MASTER_BASE_URI", master_uri);
        add_cfg_field(cfg_cls, "PRODUCTION_PUBSUB_BASE_URI", pubsub_uri);
        add_cfg_field(cfg_cls, "PRODUCTION_MISC_BASE_URI", misc_uri);
        add_cfg_field(cfg_cls, "PRODUCTION_NOTIFICATION_BASE_URI", notif_uri);
        add_cfg_field(cfg_cls, "REVIEW_HOST_ENVIRONMENT_NAME", "review");
        add_cfg_field(cfg_cls, "REVIEW_ASSETBUNDLE_BASE_URI", asset_uri);
        add_cfg_field(cfg_cls, "REVIEW_BACKEND_BASE_URI", back_uri);
        add_cfg_field(cfg_cls, "REVIEW_MASTER_BASE_URI", master_uri);
        add_cfg_field(cfg_cls, "REVIEW_PUBSUB_BASE_URI", pubsub_uri);
        add_cfg_field(cfg_cls, "REVIEW_MISC_BASE_URI", misc_uri);
        add_cfg_field(cfg_cls, "REVIEW_NOTIFICATION_BASE_URI", notif_uri);

        void* ctor_mi = p_class_get_method_from_name(cfg_cls, ".ctor", 0);
        if (ctor_mi && *(void**)ctor_mi) {
            int ok = plat_patch_jmp(*(void**)ctor_mi, (void*)hook_TellMeDomainProductionConfig_ctor);
            plat_log("[v6hook] Hooked TellMeDomainProductionConfig..ctor ok=%d fields=%d", ok, g_cfg_field_count);
        }
    }

    // B) TitleUseCase auth + terms/privacy/currency
    void* title_cls = p_class_from_name(img, "Domains.UseCase.Title", "TitleUseCase");
    if (title_cls) {
        const char* false_fns[3] = {
            "RequiredDmmGamesAuthentication",
            "IsUpdateAgreedPrivacyOrTerms",
            "IsUpdateAgreedGameCurrency"
        };
        for (int i = 0; i < 3; i++) {
            void* mi = p_class_get_method_from_name(title_cls, false_fns[i], 0);
            if (mi && *(void**)mi) plat_patch_ret0(*(void**)mi);
        }
        const char* true_fns[3] = {
            "HasAgreedPrivacyPolicy",
            "HasAgreedTerms",
            "HasAgreedGameCurrency"
        };
        for (int i = 0; i < 3; i++) {
            void* mi = p_class_get_method_from_name(title_cls, true_fns[i], 0);
            if (mi && *(void**)mi) plat_patch_ret1(*(void**)mi);
        }
        void* hpa = p_class_get_method_from_name(title_cls, "HasPlayerAccount", 0);
        if (hpa && *(void**)hpa) {
            int ok = plat_patch_jmp(*(void**)hpa, (void*)hook_HasPlayerAccount);
            plat_log("[v6hook] Hooked TitleUseCase.HasPlayerAccount ok=%d", ok);
        }
        const char* link_fns[2] = { "LinkPlayerAccountForDmmGamePlayer", "LinkDmmGamesPlayerAccount" };
        for (int i = 0; i < 2; i++) {
            void* lmi = p_class_get_method_from_name(title_cls, link_fns[i], 2);
            if (lmi && *(void**)lmi) {
                int ok = plat_patch_jmp(*(void**)lmi, (void*)hook_LinkAccount);
                plat_log("[v6hook] Hooked TitleUseCase.%s ok=%d", link_fns[i], ok);
            }
        }
        void* cpa = p_class_get_method_from_name(title_cls, "CreatePlayerAccount", 3);
        if (cpa && *(void**)cpa) {
            int ok = plat_patch_jmp(*(void**)cpa, (void*)hook_TitleUseCase_CreatePlayerAccount);
            plat_log("[v6hook] Hooked TitleUseCase.CreatePlayerAccount ok=%d", ok);
        }
        void* prm = p_class_get_method_from_name(title_cls, "ReceiveDmmPremium", 1);
        if (prm && *(void**)prm) plat_patch_jmp(*(void**)prm, (void*)hook_ReceiveDmmPremium);
    }

    // B2) PlayerIdentifierModel..ctor(4) with ICF exact-class guard + trampoline (preserves GC write barrier)
    void* pim_cls = p_class_from_name(img, "Domains.User.Profile.Model", "PlayerIdentifierModel");
    if (pim_cls) {
        g_pim_cls = pim_cls;
        void* f1 = p_class_get_field_from_name(pim_cls, "playerId");
        void* f2 = p_class_get_field_from_name(pim_cls, "applicationUserPassword");
        void* f3 = p_class_get_field_from_name(pim_cls, "idToken");
        void* f4 = p_class_get_field_from_name(pim_cls, "accessToken");
        if (f1) g_pim_off_pid = p_field_get_offset(f1);
        if (f2) g_pim_off_pwd = p_field_get_offset(f2);
        if (f3) g_pim_off_idt = p_field_get_offset(f3);
        if (f4) g_pim_off_acc = p_field_get_offset(f4);
        void* ctor = p_class_get_method_from_name(pim_cls, ".ctor", 4);
        if (ctor && *(void**)ctor) {
            void* orig = NULL;
            int ok = plat_patch_hook(*(void**)ctor, (void*)hook_PlayerIdentifierModel_ctor, &orig);
            if (ok && orig) {
                p_orig_pim_ctor = (fn_pim_ctor)orig;
                plat_log("[v6hook] Hooked PlayerIdentifierModel..ctor (ICF-guarded trampoline) ok=1");
            } else {
                ok = plat_patch_jmp(*(void**)ctor, (void*)hook_PlayerIdentifierModel_ctor);
                plat_log("[v6hook] Hooked PlayerIdentifierModel..ctor (ICF-guarded jmp fallback) ok=%d", ok);
            }
        }
    }

    // C) ServiceEndState + ServiceEndAnnouncement + EventRotationBehaviour
    void* eos_cls = p_class_from_name(img, "Common.Network", "ServiceEndState");
    if (eos_cls) {
        void* mi1 = p_class_get_method_from_name(eos_cls, "SetServiceEnded", 0);
        if (mi1 && *(void**)mi1) plat_patch_ret_void(*(void**)mi1);
        void* mi2 = p_class_get_method_from_name(eos_cls, "set_IsServiceEnded", 1);
        if (mi2 && *(void**)mi2) plat_patch_ret_void(*(void**)mi2);
    }
    void* ann_cls = p_class_from_name(img, "Domains.UseCase.Information", "AnnouncementUseCase");
    if (ann_cls) {
        void* mi = p_class_get_method_from_name(ann_cls, "ServiceEndAnnouncement", 4);
        if (mi && *(void**)mi) plat_patch_jmp(*(void**)mi, (void*)hook_ServiceEndAnnouncement);
    }
    void* erb_cls = p_class_from_name(img, "Alter.UI", "EventRotationBehaviour");
    if (erb_cls) {
        void* f_vm = p_class_get_field_from_name(erb_cls, "m_viewModel");
        if (f_vm) g_erb_off_viewmodel = p_field_get_offset(f_vm);
        void* m_sp = p_class_get_method_from_name(erb_cls, "SetupPicker", 0);
        void* m_st = p_class_get_method_from_name(erb_cls, "SetupToggle", 0);
        void* m_su = p_class_get_method_from_name(erb_cls, "Setup", 1);
        if (m_sp && *(void**)m_sp) p_erb_setup_picker = (fn_void_self)(*(void**)m_sp);
        if (m_st && *(void**)m_st) p_erb_setup_toggle = (fn_void_self)(*(void**)m_st);
        if (m_su && *(void**)m_su && p_erb_setup_picker && p_erb_setup_toggle && g_erb_off_viewmodel) {
            int ok = plat_patch_jmp(*(void**)m_su, (void*)hook_EventRotationBehaviour_Setup);
            plat_log("[v6hook] Hooked EventRotationBehaviour.Setup ok=%d", ok);
        }
    }

    // C2) Zero Red Dots & Suppress 9999 Surprise Sale / Free Gacha / Quest Badges
    void* abtn_cls = p_class_from_name(img, "Common.UI", "AlterButton");
    void* abdg_cls = p_class_from_name(img, "Common.UI.Badge", "AlterBadge");
    if (abtn_cls && abdg_cls) {
        void* f_b = p_class_get_field_from_name(abtn_cls, "badge");
        void* m_sv = p_class_get_method_from_name(abdg_cls, "SetVisible", 1);
        void* m_bsv = p_class_get_method_from_name(abtn_cls, "SetBadgeVisible", 1);
        if (f_b && m_sv && *(void**)m_sv && m_bsv && *(void**)m_bsv) {
            g_altbtn_off_badge = p_field_get_offset(f_b);
            p_alterbadge_set_visible = (fn_badge_set_visible)(*(void**)m_sv);
            plat_patch_jmp(*(void**)m_bsv, (void*)hook_AlterButton_SetBadgeVisible);
        }
    }
    void* spd_cls = p_class_from_name(img, "Domains.Master.DataStore", "ShopProductDataStore");
    if (spd_cls) {
        void* m_rem = p_class_get_method_from_name(spd_cls, "GetRemainTimeNearestSurpriseSale", 0);
        if (m_rem && *(void**)m_rem) plat_patch_ret0(*(void**)m_rem);
        if (g_hcfg.hide_red_dots) {
            void* m = p_class_get_method_from_name(spd_cls, "CheckSurpriseSale", 0);
            if (m && *(void**)m) plat_patch_ret0(*(void**)m);
        }
    }
    if (g_hcfg.hide_red_dots) {
        void* gu_cls = p_class_from_name(img, "Domains.UseCase.Gacha", "GachaUseCase");
        if (gu_cls) {
            void* m = p_class_get_method_from_name(gu_cls, "CheckFreeGachaTryRollRight", 1);
            if (m && *(void**)m) plat_patch_ret0(*(void**)m);
        }
        void* fmv_cls = p_class_from_name(img, "Alter.UI", "FooterMenuView");
        if (fmv_cls) {
            void* m = p_class_get_method_from_name(fmv_cls, "IsEventQuestBadge", 0);
            if (m && *(void**)m) plat_patch_ret0(*(void**)m);
        }
        void* ow_cls = p_class_from_name(img, "Alter.UI", "OtherWorldCorridorQuestPrefs");
        if (ow_cls) {
            void* m = p_class_get_method_from_name(ow_cls, "IsVisibleQuestIndexBadge", 0);
            if (m && *(void**)m) plat_patch_ret0(*(void**)m);
        }
        void* sf_cls = p_class_from_name(img, "Domains.UseCase", "StarForceUseCase");
        if (sf_cls) {
            void* m = p_class_get_method_from_name(sf_cls, "IsVisibleQuestIndexBadge", 0);
            if (m && *(void**)m) plat_patch_ret0(*(void**)m);
        }
        void* cc_cls = p_class_from_name(img, "Domains.PlayerPrefsObject", "ClassChallengeContent");
        if (cc_cls) {
            void* m = p_class_get_method_from_name(cc_cls, "IsSeenAllQuests", 0);
            if (m && *(void**)m) plat_patch_ret1(*(void**)m);
        }
        void* fcn_cls = p_class_from_name(img, "Domains.Master.DataStore", "FooterCategoryNoticeDataStore");
        if (fcn_cls) {
            void* m = p_class_get_method_from_name(fcn_cls, "GetOpenMaster", 1);
            if (m && *(void**)m) plat_patch_ret_null(*(void**)m);
        }
    }

    // C3) Guard LegendMasteryUseCase.AnyCanLegendEnhance(int) against NRE when all 3 groups are maxed
    //     (prevents CharacterPageTopBehaviour.Setup from aborting before CommonHeaderViewModel.Build!)
    void* lm_cls = p_class_from_name(img, "Domains.UseCase", "LegendMasteryUseCase");
    if (lm_cls) {
        void* m_gl = p_class_get_method_from_name(lm_cls, "GetLegendMasteryMasterModelList", 1);
        void* m_im = p_class_get_method_from_name(lm_cls, "IsUserMaxNodeLevelGroup", 1);
        void* m_ac1 = p_class_get_method_from_name(lm_cls, "AnyCanLegendEnhance", 1);
        if (m_gl && *(void**)m_gl) p_lm_get_list = (fn_lm_get_list)(*(void**)m_gl);
        if (m_im && *(void**)m_im) p_lm_is_max_group = (fn_lm_is_max_group)(*(void**)m_im);
        if (m_ac1 && *(void**)m_ac1) {
            int ok = plat_patch_jmp(*(void**)m_ac1, (void*)hook_LegendMastery_AnyCanLegendEnhance_1);
            plat_log("[v6hook] Hooked LegendMasteryUseCase.AnyCanLegendEnhance(int) ok=%d", ok);
        }
    }

    // C4) Repurpose Menu -> Contact Support button as unified in-game Offline Console launcher
    //     Bind BaseBehaviour.get_state / SubState.{IsState,SetState} unconditionally so MSVC ICF peers
    //     (LegendMasteryPageBehaviour Back, EventLoginBonusPopupBehaviour Close, StaminaRecoveryPopupBehaviour)
    //     restore their exact original state transitions.
    {
        void* bb_cls = p_class_from_name(img, "Common", "BaseBehaviour");
        void* ss_cls = p_class_from_name(img, "Common.Utils", "SubState");
        if (bb_cls) {
            void* m_gs = p_class_get_method_from_name(bb_cls, "get_state", 0);
            if (m_gs && *(void**)m_gs) p_base_get_state = (fn_base_get_state)(*(void**)m_gs);
        }
        if (ss_cls) {
            void* m_gst = p_class_get_method_from_name(ss_cls, "GetState", 0);
            void* m_is  = p_class_get_method_from_name(ss_cls, "IsState", 1);
            void* m_ss  = p_class_get_method_from_name(ss_cls, "SetState", 2);
            if (m_gst && *(void**)m_gst) p_substate_get_state = (fn_substate_get_state)(*(void**)m_gst);
            if (m_is  && *(void**)m_is)  p_substate_is_state  = (fn_substate_is_state)(*(void**)m_is);
            if (m_ss  && *(void**)m_ss)  p_substate_set_state = (fn_substate_set_state)(*(void**)m_ss);
        }
    }
    void* mp_cls = p_class_from_name(img, "Alter.UI", "MenuPlatePageBehaviour");
    if (mp_cls) {
        void* m_sup = p_class_get_method_from_name(mp_cls, "<Setup>b__29_4", 0);
        void* m_sup_owner = mp_cls;
        if (!m_sup && p_class_get_nested_types && p_class_get_name) {
            void* iter = NULL;
            void* nested = NULL;
            while ((nested = p_class_get_nested_types(mp_cls, &iter)) != NULL) {
                const char* nname = p_class_get_name(nested);
                if (nname && strcmp(nname, "<>c") == 0) {
                    m_sup = p_class_get_method_from_name(nested, "<Setup>b__29_4", 0);
                    if (m_sup) m_sup_owner = nested;
                    break;
                }
            }
        }
        if (m_sup && *(void**)m_sup) {
            g_cls_menu_plate = m_sup_owner;
            int ok = plat_patch_jmp(*(void**)m_sup, (void*)hook_MenuSupportButton_Click);
            plat_log("[v6hook] Hooked MenuPlatePageBehaviour.<Setup>b__29_4 (ICF-guarded Contact -> Console) ok=%d", ok);
        } else {
            plat_log("[v6hook] WARN MenuPlatePageBehaviour.<Setup>b__29_4 not found");
        }
    }

    // C5) Disable dead external analytics/telemetry & block dead DMM/official URLs cross-platform
    {
        void* fbu_cls = p_class_from_name(img, "Common.FireBase", "FireBaseUtility");
        if (fbu_cls) {
            void* m_fb = p_class_get_method_from_name(fbu_cls, "SendFireBaseAnalyticsLog", 2);
            if (m_fb && *(void**)m_fb) {
                int ok = plat_patch_ret_void(*(void**)m_fb);
                plat_log("[v6hook] Disabled FireBaseUtility.SendFireBaseAnalyticsLog(2) ok=%d", ok);
            }
        }
        void* fb_img = hook_common_find_image("Firebase.Analytics.dll");
        if (fb_img) {
            void* fba_cls = p_class_from_name(fb_img, "Firebase.Analytics", "FirebaseAnalytics");
            void* m_le = fba_cls ? p_class_get_method_from_name(fba_cls, "LogEvent", 2) : NULL;
            if (m_le && *(void**)m_le) {
                int ok = plat_patch_ret_void(*(void**)m_le);
                plat_log("[v6hook] Disabled FirebaseAnalytics.LogEvent(2) ok=%d", ok);
            }
        }
        void* usa_img = hook_common_find_image("Unity.Services.Analytics.dll");
        if (usa_img) {
            void* disp_cls = p_class_from_name(usa_img, "Unity.Services.Analytics.Internal", "Dispatcher");
            if (disp_cls) {
                void* m_fl = p_class_get_method_from_name(disp_cls, "Flush", 0);
                void* m_fb2 = p_class_get_method_from_name(disp_cls, "FlushBufferToService", 0);
                int ok1 = (m_fl && *(void**)m_fl) ? plat_patch_ret_void(*(void**)m_fl) : 0;
                int ok2 = (m_fb2 && *(void**)m_fb2) ? plat_patch_ret_void(*(void**)m_fb2) : 0;
                plat_log("[v6hook] Disabled Unity.Services.Analytics Dispatcher.Flush=%d/%d", ok1, ok2);
            }
        }
        if (core_img) {
            void* app_cls = p_class_from_name(core_img, "UnityEngine", "Application");
            if (app_cls) {
                if (p_resolve_icall) {
                    void* m_url = p_class_get_method_from_name(app_cls, "OpenURL", 1);
                    if (m_url && *(void**)m_url) {
                        int ok = plat_patch_jmp(*(void**)m_url, (void*)hook_Application_OpenURL);
                        plat_log("[v6hook] Hooked UnityEngine.Application.OpenURL(1) (dead external URL guard) ok=%d", ok);
                    }
                }
                void* m_ver = p_class_get_method_from_name(app_cls, "get_version", 0);
                if (m_ver && *(void**)m_ver) {
                    int ok = plat_patch_jmp(*(void**)m_ver, (void*)hook_Application_get_version);
                    plat_log("[v6hook] Hooked UnityEngine.Application.get_version(0) -> " LEGECLO_APP_VERSION " ok=%d", ok);
                }
            }
        }
    }

    // D) Payment initializers, IapProvider, and XgInformation sub-frame loopback race fix
    void* pci_dmm = p_class_from_name(img, "Common.Payment.PlatformProcess", "PlatformProcessCommonInitializerDmmGames");
    if (pci_dmm) {
        void* sf = p_class_get_field_from_name(pci_dmm, "_status");
        if (sf) g_pci_dmm_status_off = p_field_get_offset(sf);
        void* mb = p_class_get_method_from_name(pci_dmm, "Begin", 1);
        void* mp = p_class_get_method_from_name(pci_dmm, "Process", 0);
        void* mf = p_class_get_method_from_name(pci_dmm, "IsFinished", 0);
        if (mb && *(void**)mb) plat_patch_jmp(*(void**)mb, (void*)hook_PCI_Dmm_Begin);
        if (mp && *(void**)mp) plat_patch_jmp(*(void**)mp, (void*)hook_PCI_Dmm_Process);
        if (mf && *(void**)mf) plat_patch_ret1(*(void**)mf);
    }
    void* pci_mob = p_class_from_name(img, "Common.Payment.PlatformProcess", "PlatformProcessCommonInitializerIosAndroid");
    if (pci_mob) {
        void* sf = p_class_get_field_from_name(pci_mob, "_status");
        if (sf) g_pci_mob_status_off = p_field_get_offset(sf);
        void* mb = p_class_get_method_from_name(pci_mob, "Begin", 1);
        void* mp = p_class_get_method_from_name(pci_mob, "Process", 0);
        void* mf = p_class_get_method_from_name(pci_mob, "IsFinished", 0);
        if (mb && *(void**)mb) plat_patch_jmp(*(void**)mb, (void*)hook_PCI_Mob_Begin);
        if (mp && *(void**)mp) plat_patch_jmp(*(void**)mp, (void*)hook_PCI_Mob_Process);
        if (mf && *(void**)mf) plat_patch_ret1(*(void**)mf);
    }
    void* iap_cls = p_class_from_name(img, "Base.ServiceProvider.Iap", "IapProvider");
    if (iap_cls) {
        void* sf = p_class_get_field_from_name(iap_cls, "<Status>k__BackingField");
        if (sf) g_iap_status_off = p_field_get_offset(sf);
        void* mi = p_class_get_method_from_name(iap_cls, "Initialize", 2);
        void* ms = p_class_get_method_from_name(iap_cls, "SetProductIcon", 2);
        if (mi && *(void**)mi) plat_patch_jmp(*(void**)mi, (void*)hook_IapProvider_Initialize);
        if (ms && *(void**)ms) plat_patch_ret_void(*(void**)ms);
    }
    void* pm_cls = p_class_from_name(img, "Common.Payment", "PaymentManager");
    if (pm_cls) {
        void* m_sdi = p_class_get_method_from_name(pm_cls, "SetDefaultIcons", 1);
        if (m_sdi && *(void**)m_sdi) plat_patch_ret_void(*(void**)m_sdi);
    }
    void* xgi_cls = p_class_from_name(img, "Alter.UI", "XgInformation");
    if (xgi_cls) {
        void* m_show = p_class_get_method_from_name(xgi_cls, "ShowInformation", 1);
        void* m_hide = p_class_get_method_from_name(xgi_cls, "HideInformation", 0);
        if (m_show && *(void**)m_show) plat_patch_ret_void(*(void**)m_show);
        if (m_hide && *(void**)m_hide) plat_patch_ret_void(*(void**)m_hide);
    }

    // E) Zero-Copy Asset Overlay & Capacity/Bulk-Download Bypass
    void* fi_cls = p_class_from_name(img, "Plugins.TxLib.FileManager", "FileInstaller");
    if (fi_cls) {
        void* m1 = p_class_get_method_from_name(fi_cls, "CheckTerminalCapacity", 1);
        if (m1 && *(void**)m1) plat_patch_ret1(*(void**)m1);
        void* m2 = p_class_get_method_from_name(fi_cls, "CheckInstallableCapacity", 1);
        if (m2 && *(void**)m2) plat_patch_ret1(*(void**)m2);
        void* m3 = p_class_get_method_from_name(fi_cls, "FileInstall", 2);
        if (m3 && *(void**)m3) plat_patch_jmp(*(void**)m3, (void*)hook_FileInstaller_FileInstall);
    }
    void* fdl_cls = p_class_from_name(img, "Plugins.TxLib.FileManager", "FileDownLoader");
    if (fdl_cls) {
        void* md = p_class_get_method_from_name(fdl_cls, "DeleteFile", 1);
        if (md && *(void**)md) plat_patch_jmp(*(void**)md, (void*)hook_FileDownLoader_DeleteFile);
    }
    void* up_cls = p_class_from_name(img, "Domains.UseCase.Profile", "UserProfileUseCase");
    if (up_cls) {
        void* dmp = p_class_get_method_from_name(up_cls, "GetDmmGamesMyProfileApi", 2);
        if (dmp && *(void**)dmp) plat_patch_jmp(*(void**)dmp, (void*)hook_GetDmmGamesMyProfileApi);
    }
    void* cli_cls = p_class_from_name(img, "Domains.UseCase.Client", "ClientUseCase");
    if (cli_cls) {
        void* se = p_class_get_method_from_name(cli_cls, "SendError", 2);
        if (se && *(void**)se) plat_patch_jmp(*(void**)se, (void*)hook_ClientUseCase_SendError);
    }
    void* flc_cls = p_class_from_name(img, "Plugins.TxLib.FileManager", "FileListController");
    if (flc_cls) {
        const char* zero_fns[3] = { "IsNeedDownLoad", "IsNeedInstall", "CalcDownloadSize" };
        for (int i = 0; i < 3; i++) {
            void* m = p_class_get_method_from_name(flc_cls, zero_fns[i], 1);
            if (m && *(void**)m) plat_patch_ret0(*(void**)m);
        }
    }
    void* fpu_cls = p_class_from_name(img, "Plugins.TxLib.FileManager", "FilePathUtil");
    if (fpu_cls) {
        g_mi_get_local_data_path = p_class_get_method_from_name(fpu_cls, "get_LocalDataPath", 0);
        void* m = p_class_get_method_from_name(fpu_cls, "LocalFilePath", 1);
        if (m && *(void**)m) plat_patch_jmp(*(void**)m, (void*)hook_FilePathUtil_LocalFilePath);
    }
    void* ab_img = hook_common_find_image("UnityEngine.AssetBundleModule.dll");
    if (ab_img) {
        void* ab_cls = p_class_from_name(ab_img, "UnityEngine", "AssetBundle");
        if (ab_cls) {
            void* m_int = p_class_get_method_from_name(ab_cls, "LoadFromFileAsync_Internal", 3);
            void* m_pub = p_class_get_method_from_name(ab_cls, "LoadFromFileAsync", 1);
            if (m_int && *(void**)m_int && m_pub && *(void**)m_pub) {
                p_ab_load_async_internal = (fn_ab_load_async_internal)(*(void**)m_int);
                plat_patch_jmp(*(void**)m_pub, (void*)hook_AssetBundle_LoadFromFileAsync);
            }
        }
    }

    // F) Localized Opening PV Movie Hook (Common.Resource.PathUtility.GetOpeningMoviePath)
    if (core_img) {
        void* app_cls = p_class_from_name(core_img, "UnityEngine", "Application");
        void* m_sa = app_cls ? p_class_get_method_from_name(app_cls, "get_streamingAssetsPath", 0) : NULL;
        if (m_sa && *(void**)m_sa) p_app_get_streaming_assets_path = (fn_get_str_0)(*(void**)m_sa);
    }
    void* pu_cls = p_class_from_name(img, "Common.Resource", "PathUtility");
    if (pu_cls) {
        void* m_op = p_class_get_method_from_name(pu_cls, "GetOpeningMoviePath", 0);
        if (m_op && *(void**)m_op) {
            int ok = plat_patch_jmp(*(void**)m_op, (void*)hook_PathUtility_GetOpeningMoviePath);
            plat_log("[v6hook] Hooked PathUtility.GetOpeningMoviePath ok=%d", ok);
        }
    }
    if (g_hcfg.skip_opening_movie) {
        void* tmb_cls = p_class_from_name(img, "Alter.UI", "TitleMovieBehaviour");
        if (tmb_cls) {
            void* m_su = p_class_get_method_from_name(tmb_cls, "Setup", 0);
            void* m_up = p_class_get_method_from_name(tmb_cls, "Update", 0);
            g_tmb_mi_finish = p_class_get_method_from_name(tmb_cls, "<Update>b__11_1", 0);
            if (m_su && *(void**)m_su && m_up && *(void**)m_up && g_tmb_mi_finish) {
                int ok1 = plat_patch_jmp(*(void**)m_su, (void*)hook_TitleMovieBehaviour_Setup);
                int ok2 = plat_patch_jmp(*(void**)m_up, (void*)hook_TitleMovieBehaviour_Update);
                plat_log("[v6hook] Hooked TitleMovieBehaviour skip_opening_movie ok=%d/%d", ok1, ok2);
            } else {
                plat_log("[v6hook] WARN TitleMovieBehaviour methods incomplete (su=%p up=%p fin=%p)",
                         m_su, m_up, g_tmb_mi_finish);
            }
        }
    }

    // F1b) Cross-Platform Save-Slot PlayerPrefs Isolation + Tutorial Battle Guard
    {
        void* mscorlib_img = hook_common_find_image("mscorlib.dll");
        g_cls_system_byte = mscorlib_img ? p_class_from_name(mscorlib_img, "System", "Byte") : NULL;
        void* enum_cls = mscorlib_img ? p_class_from_name(mscorlib_img, "System", "Enum") : NULL;
        g_mi_enum_tostring = enum_cls ? p_class_get_method_from_name(enum_cls, "ToString", 0) : NULL;
        g_cls_prefs_type = p_class_from_name(img, "Common.CommonEnum", "PlayerPrefsType");

        void* pphm_cls = p_class_from_name(img, "Domains.User.LocalPlayerSetting", "PlayerPrefsHelperMethod");
        if (pphm_cls) {
            g_fld_prefs_cache = p_class_get_field_from_name(pphm_cls, "Cache");
            void* m_dc = p_class_get_method_from_name(pphm_cls, "DeleteCache", 1);
            void* m_dk = p_class_get_method_from_name(pphm_cls, "DeleteKey", 1);
            if (m_dc && *(void**)m_dc) p_prefs_delete_cache = (fn_void_int32)(*(void**)m_dc);
            if (m_dk && *(void**)m_dk) p_prefs_delete_key = (fn_void_int32)(*(void**)m_dk);
        }
        void* tut_cls = p_class_from_name(img, "Domains.UseCase.Tutorial", "TutorialUseCase");
        if (tut_cls) {
            void* m_ip = p_class_get_method_from_name(tut_cls, "IsPlaying", 0);
            void* m_sci = p_class_get_method_from_name(tut_cls, "SetCanInput", 1);
            if (m_ip && *(void**)m_ip) p_tut_is_playing = (fn_bool_0)(*(void**)m_ip);
            if (m_sci && *(void**)m_sci) p_tut_set_can_input = (fn_tut_set_can_input)(*(void**)m_sci);
        }
        void* ppte_cls = p_class_from_name(img, "Common.CommonEnum", "PlayerPrefsTypeExtend");
        if (ppte_cls && g_cls_prefs_type && g_mi_enum_tostring && p_value_box) {
            void* m_gk = p_class_get_method_from_name(ppte_cls, "GetKey", 1);
            if (m_gk && *(void**)m_gk) {
                poll_active_slot_once();
                start_slot_prefs_poller();
                char init_tag[96];
                get_active_slot_tag_and_flush(init_tag, sizeof(init_tag));
                int ok = plat_patch_jmp(*(void**)m_gk, (void*)hook_PlayerPrefsTypeExtend_GetKey);
                plat_log("[v6hook] Hooked PlayerPrefsTypeExtend.GetKey (bg-polled slot isolation + tutorial guard) ok=%d tag=%s",
                         ok, init_tag);
            }
        }
    }

    // F1c) ItemConsumptionPopupBehaviour.Initialize localized wording (installed unconditionally for hot lang switch)
    {
        void* icp_cls = p_class_from_name(img, "Alter.UI", "ItemConsumptionPopupBehaviour");
        void* pop_cls = p_class_from_name(img, "Base.Component", "PopupComponentBehaviour");
        void* bb_cls  = p_class_from_name(img, "Common", "BaseBehaviour");
        void* ss_cls  = p_class_from_name(img, "Common.Utils", "SubState");
        void* abs_cls = p_class_from_name(img, "Common.UI.ButtonSimple", "AlterButtonSimple");
        void* tmp_img = hook_common_find_image("Unity.TextMeshPro.dll");
        void* tmp_cls = tmp_img ? p_class_from_name(tmp_img, "TMPro", "TMP_Text") : NULL;
        g_cls_unity_action = core_img ? p_class_from_name(core_img, "UnityEngine.Events", "UnityAction") : NULL;
        if (icp_cls && pop_cls && bb_cls && ss_cls && abs_cls && tmp_cls && g_cls_unity_action && p_array_new && p_object_new) {
            void* f_dec = p_class_get_field_from_name(icp_cls, "m_decideCallback");
            void* f_can = p_class_get_field_from_name(icp_cls, "m_cancelCallback");
            void* f_bc  = p_class_get_field_from_name(icp_cls, "cancelButton");
            void* f_bo  = p_class_get_field_from_name(icp_cls, "okButton");
            void* f_msg = p_class_get_field_from_name(icp_cls, "message");
            if (f_dec) g_icp_off_decide     = p_field_get_offset(f_dec);
            if (f_can) g_icp_off_cancel     = p_field_get_offset(f_can);
            if (f_bc)  g_icp_off_btn_cancel = p_field_get_offset(f_bc);
            if (f_bo)  g_icp_off_btn_ok     = p_field_get_offset(f_bo);
            if (f_msg) g_icp_off_message    = p_field_get_offset(f_msg);

            g_icp_mi_b0 = p_class_get_method_from_name(icp_cls, "<Initialize>b__12_0", 0);
            g_icp_mi_b1 = p_class_get_method_from_name(icp_cls, "<Initialize>b__12_1", 0);
            g_icp_mi_b2 = p_class_get_method_from_name(icp_cls, "<Initialize>b__12_2", 0);
            void* m_uac = p_class_get_method_from_name(g_cls_unity_action, ".ctor", 2);
            void* m_scb = p_class_get_method_from_name(pop_cls, "SetupCloseButton", 1);
            void* m_cn  = p_class_get_method_from_name(abs_cls, "ChangeNormal", 0);
            void* m_sl  = p_class_get_method_from_name(abs_cls, "SetListenerOnClick", 2);
            void* m_gs  = p_class_get_method_from_name(bb_cls, "get_state", 0);
            void* m_ss  = p_class_get_method_from_name(ss_cls, "SetState", 2);
            g_mi_tmp_set_text_icp = p_class_get_method_from_name(tmp_cls, "set_text", 1);
            void* m_init = p_class_get_method_from_name(icp_cls, "Initialize", 4);

            if (m_uac && *(void**)m_uac) p_ua_ctor = (fn_ua_ctor)(*(void**)m_uac);
            if (m_scb && *(void**)m_scb) p_popup_setup_close = (fn_popup_setup_close)(*(void**)m_scb);
            if (m_cn  && *(void**)m_cn)  p_btn_change_normal = (fn_btn_change_normal)(*(void**)m_cn);
            if (m_sl  && *(void**)m_sl)  p_btn_set_listener  = (fn_btn_set_listener)(*(void**)m_sl);
            if (m_gs  && *(void**)m_gs)  p_base_get_state    = (fn_base_get_state)(*(void**)m_gs);
            if (m_ss  && *(void**)m_ss)  p_substate_set_state = (fn_substate_set_state)(*(void**)m_ss);

            if (m_init && *(void**)m_init && g_icp_off_message && g_icp_mi_b0 && g_icp_mi_b1 && g_icp_mi_b2 &&
                p_ua_ctor && p_popup_setup_close && p_btn_change_normal && p_btn_set_listener &&
                p_base_get_state && p_substate_set_state && g_mi_tmp_set_text_icp) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_init, (void*)hook_ItemConsumptionPopup_Initialize, &orig);
                if (ok && orig) {
                    p_orig_icp_init = (fn_icp_init)orig;
                    plat_log("[v6hook] Hooked ItemConsumptionPopupBehaviour.Initialize (dynamic lang trampoline) ok=1");
                } else {
                    ok = plat_patch_jmp(*(void**)m_init, (void*)hook_ItemConsumptionPopup_Initialize);
                    plat_log("[v6hook] Hooked ItemConsumptionPopupBehaviour.Initialize (jmp fallback) ok=%d", ok);
                }
            }
        }
    }

    // F1d) Live Scenario EVSC4.00 Overlay (AdvBehaviourResourceDelegate.LoadRequestTextAsset + AdvEVSCData.setData)
    {
        void* abrd_cls = p_class_from_name(img, "Common", "AdvBehaviourResourceDelegate");
        if (abrd_cls) {
            void* m_lrta = p_class_get_method_from_name(abrd_cls, "LoadRequestTextAsset", 1);
            if (m_lrta && *(void**)m_lrta) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_lrta, (void*)hook_AdvBehaviourResourceDelegate_LoadRequestTextAsset, &orig);
                if (ok && orig) p_orig_adv_load_req_text = (fn_adv_load_req_text)orig;
                plat_log("[v6hook] Hooked AdvBehaviourResourceDelegate.LoadRequestTextAsset(1) ok=%d", ok);
            }
        }
        void* evsc_cls = p_class_from_name(img, "Adventure", "AdvEVSCData");
        if (evsc_cls && g_cls_system_byte && p_array_new) {
            void* m_sd = p_class_get_method_from_name(evsc_cls, "setData", 1);
            if (m_sd && *(void**)m_sd) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_sd, (void*)hook_AdvEVSCData_setData, &orig);
                if (ok && orig) p_orig_adv_evsc_set_data = (fn_adv_evsc_set_data)orig;
                plat_log("[v6hook] Hooked Adventure.AdvEVSCData.setData(1) ok=%d", ok);
            }
        }
    }

    // F1e) Wave 3A Cross-Platform Client Deadlock & Race Guards
    // 1. P0-12: LoadingUiCanvas.EndLoadingScreen inactive/state=0 guard (ICF-guarded jmp)
    {
        void* luc_cls = p_class_from_name(img, "Alter.UI", "LoadingUiCanvas");
        if (luc_cls && p_base_get_state && p_substate_is_state && p_substate_set_state &&
            p_comp_get_go && p_go_get_active_self) {
            void* m_els = p_class_get_method_from_name(luc_cls, "EndLoadingScreen", 0);
            if (m_els && *(void**)m_els) {
                g_cls_loading_ui_canvas = luc_cls;
                int ok = plat_patch_jmp(*(void**)m_els, (void*)hook_LoadingUiCanvas_EndLoadingScreen);
                plat_log("[v6hook] P0-12 Hooked LoadingUiCanvas.EndLoadingScreen (ICF-guarded) ok=%d", ok);
            }
        }
    }

    // 2. P0-11 & P0-10: TutorialDataStore.GetTutorialCommands reset + TutorialCommandUIDisp* retry guard
    {
        g_cls_tut_btn     = p_class_from_name(img, "Domains.Master.Model", "TutorialCommandUIDispButtonModel");
        g_cls_tut_thumb   = p_class_from_name(img, "Domains.Master.Model", "TutorialCommandUIDispUnitThumbModel");
        g_cls_tut_map     = p_class_from_name(img, "Domains.Master.Model", "TutorialCommandUIDispMapNodeModel");
        g_cls_tut_wait_tr = p_class_from_name(img, "Domains.Master.Model", "TutorialCommandWaitTransitionModel");

        if (g_cls_tut_btn) {
            void* f_clk = p_class_get_field_from_name(g_cls_tut_btn, "m_isClicked");
            void* f_ret = p_class_get_field_from_name(g_cls_tut_btn, "m_retryCount");
            if (f_clk) g_tut_btn_off_clicked = p_field_get_offset(f_clk);
            if (f_ret) g_tut_btn_off_retry   = p_field_get_offset(f_ret);
            void* m_ex = p_class_get_method_from_name(g_cls_tut_btn, "Execute", 1);
            if (m_ex && *(void**)m_ex && p_substate_get_state) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_ex, (void*)hook_TutDispButton_Execute, &orig);
                if (ok && orig) p_orig_tut_btn_execute = (fn_tut_cmd_execute)orig;
                plat_log("[v6hook] P0-10 Hooked TutorialCommandUIDispButtonModel.Execute ok=%d", ok);
            }
        }
        if (g_cls_tut_thumb) {
            void* f_ret = p_class_get_field_from_name(g_cls_tut_thumb, "m_retryCount");
            void* f_tw  = p_class_get_field_from_name(g_cls_tut_thumb, "_tapWait");
            if (f_ret) g_tut_thumb_off_retry   = p_field_get_offset(f_ret);
            if (f_tw)  g_tut_thumb_off_tapwait = p_field_get_offset(f_tw);
            void* m_ex = p_class_get_method_from_name(g_cls_tut_thumb, "Execute", 1);
            if (m_ex && *(void**)m_ex && p_substate_get_state) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_ex, (void*)hook_TutDispUnitThumb_Execute, &orig);
                if (ok && orig) p_orig_tut_thumb_execute = (fn_tut_cmd_execute)orig;
                plat_log("[v6hook] P0-10 Hooked TutorialCommandUIDispUnitThumbModel.Execute ok=%d", ok);
            }
        }
        if (g_cls_tut_map) {
            void* f_ret = p_class_get_field_from_name(g_cls_tut_map, "m_retryCount");
            if (f_ret) g_tut_map_off_retry = p_field_get_offset(f_ret);
            void* m_ex = p_class_get_method_from_name(g_cls_tut_map, "Execute", 1);
            if (m_ex && *(void**)m_ex && p_substate_get_state && p_substate_set_state) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_ex, (void*)hook_TutDispMapNode_Execute, &orig);
                if (ok && orig) p_orig_tut_map_execute = (fn_tut_cmd_execute)orig;
                plat_log("[v6hook] P0-10 Hooked TutorialCommandUIDispMapNodeModel.Execute ok=%d", ok);
            }
        }
        if (g_cls_tut_wait_tr) {
            void* f_cp = p_class_get_field_from_name(g_cls_tut_wait_tr, "m_isCheckPopup");
            if (f_cp) g_tut_wait_off_chkpopup = p_field_get_offset(f_cp);
        }

        void* tds_cls = p_class_from_name(img, "Domains.Master.DataStore", "TutorialDataStore");
        if (tds_cls) {
            void* m_gtc = p_class_get_method_from_name(tds_cls, "GetTutorialCommands", 1);
            if (m_gtc && *(void**)m_gtc) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_gtc, (void*)hook_TutorialDataStore_GetTutorialCommands, &orig);
                if (ok && orig) p_orig_tut_get_commands = (fn_tut_get_commands)orig;
                plat_log("[v6hook] P0-11 Hooked TutorialDataStore.GetTutorialCommands ok=%d", ok);
            }
        }
    }

    // 3. P1-3, P0-8, P0-9: PopupController ReleaseAll / LoadCb NRE / Update Open-vs-Close priority
    {
        void* bf_cls = p_class_from_name(img, "Common.Utils", "BitFlag");
        if (bf_cls) {
            void* m_rst = p_class_get_method_from_name(bf_cls, "ResetFlag", 0);
            void* m_has = p_class_get_method_from_name(bf_cls, "HasFlag", 1);
            void* m_add = p_class_get_method_from_name(bf_cls, "AddFlag", 1);
            void* m_del = p_class_get_method_from_name(bf_cls, "DelFlag", 1);
            if (m_rst && *(void**)m_rst) p_bitflag_reset = (fn_bitflag_reset)(*(void**)m_rst);
            if (m_has && *(void**)m_has) p_bitflag_has   = (fn_bitflag_has)(*(void**)m_has);
            if (m_add && *(void**)m_add) p_bitflag_add   = (fn_bitflag_bitop)(*(void**)m_add);
            if (m_del && *(void**)m_del) p_bitflag_del   = (fn_bitflag_bitop)(*(void**)m_del);
        }
        void* pc_cls = p_class_from_name(img, "Alter.UI", "PopupController");
        if (pc_cls) {
            void* f_flg = p_class_get_field_from_name(pc_cls, "_flag");
            void* f_req = p_class_get_field_from_name(pc_cls, "_requestPopup");
            if (f_flg) g_pc_off_flag      = p_field_get_offset(f_flg);
            if (f_req) g_pc_off_req_popup = p_field_get_offset(f_req);

            void* m_ra = p_class_get_method_from_name(pc_cls, "ReleaseAll", 0);
            if (m_ra && *(void**)m_ra && g_pc_off_flag && p_bitflag_reset) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_ra, (void*)hook_PopupController_ReleaseAll, &orig);
                if (ok && orig) p_orig_pc_release_all = (fn_void_self)orig;
                plat_log("[v6hook] P1-3 Hooked PopupController.ReleaseAll ok=%d", ok);
            }

            void* m_up = p_class_get_method_from_name(pc_cls, "Update", 0);
            if (m_up && *(void**)m_up && g_pc_off_flag && p_base_get_state && p_substate_get_state &&
                p_bitflag_has && p_bitflag_add && p_bitflag_del) {
                void* orig = NULL;
                int ok = plat_patch_hook(*(void**)m_up, (void*)hook_PopupController_Update, &orig);
                if (ok && orig) p_orig_pc_update = (fn_void_self)orig;
                plat_log("[v6hook] P0-9 Hooked PopupController.Update ok=%d", ok);
            }

            void* dc0 = find_nested_type(pc_cls, "<>c__DisplayClass29_0");
            void* dc1 = find_nested_type(pc_cls, "<>c__DisplayClass29_1");
            if (dc0 && dc1 && g_pc_off_req_popup) {
                void* f_this = p_class_get_field_from_name(dc0, "<>4__this");
                void* f_pop  = p_class_get_field_from_name(dc1, "popup");
                void* f_loc1 = p_class_get_field_from_name(dc1, "CS$<>8__locals1");
                void* m_cb   = p_class_get_method_from_name(dc1, "<Update>b__1", 0);
                if (f_this) g_pc_dc29_0_off_this    = p_field_get_offset(f_this);
                if (f_pop)  g_pc_dc29_1_off_popup   = p_field_get_offset(f_pop);
                if (f_loc1) g_pc_dc29_1_off_locals1 = p_field_get_offset(f_loc1);
                if (m_cb && *(void**)m_cb && g_pc_dc29_0_off_this && g_pc_dc29_1_off_popup && g_pc_dc29_1_off_locals1) {
                    void* orig = NULL;
                    int ok = plat_patch_hook(*(void**)m_cb, (void*)hook_PopupController_LoadCb, &orig);
                    if (ok && orig) p_orig_pc_load_cb = (fn_void_self)orig;
                    plat_log("[v6hook] P0-8 Hooked PopupController.<>c__DisplayClass29_1.<Update>b__1 ok=%d", ok);
                }
            }
        }
    }

    // 4. P0-7: NetworkManager.<ResolveApiList>d__12 Finally1 callback-Disable guard
    {
        void* nm_cls = p_class_from_name(img, "Common.Network", "NetworkManager");
        void* es_cls = p_class_from_name(img, "Plugins.TxLib", "EventSystemUtility");
        void* ral_cls = nm_cls ? find_nested_type(nm_cls, "<ResolveApiList>d__12") : NULL;
        if (ral_cls && es_cls) {
            void* f_st  = p_class_get_field_from_name(ral_cls, "<>1__state");
            void* m_mn  = p_class_get_method_from_name(ral_cls, "MoveNext", 0);
            void* m_fin = p_class_get_method_from_name(ral_cls, "<>m__Finally1", 0);
            void* m_en  = p_class_get_method_from_name(es_cls, "Enable", 0);
            void* m_dis = p_class_get_method_from_name(es_cls, "Disable", 0);
            if (f_st) g_ral_off_state = p_field_get_offset(f_st);
            if (g_ral_off_state && m_mn && *(void**)m_mn && m_fin && *(void**)m_fin &&
                m_en && *(void**)m_en && m_dis && *(void**)m_dis) {
                void *o_mn = NULL, *o_fin = NULL, *o_en = NULL, *o_dis = NULL;
                int ok_en  = plat_patch_hook(*(void**)m_en,  (void*)hook_EventSystemUtility_Enable,  &o_en);
                int ok_dis = plat_patch_hook(*(void**)m_dis, (void*)hook_EventSystemUtility_Disable, &o_dis);
                int ok_fin = plat_patch_hook(*(void**)m_fin, (void*)hook_ResolveApiList_Finally1,    &o_fin);
                int ok_mn  = plat_patch_hook(*(void**)m_mn,  (void*)hook_ResolveApiList_MoveNext,    &o_mn);
                if (ok_en  && o_en)  p_orig_es_enable    = (fn_void_static_0)o_en;
                if (ok_dis && o_dis) p_orig_es_disable   = (fn_void_static_0)o_dis;
                if (ok_fin && o_fin) p_orig_ral_finally1 = (fn_void_self)o_fin;
                if (ok_mn  && o_mn)  p_orig_ral_movenext = (fn_bool_self)o_mn;
                plat_log("[v6hook] P0-7 Hooked ResolveApiList Finally1 guard ok=%d/%d/%d/%d",
                         ok_en, ok_dis, ok_fin, ok_mn);
            }
        }
    }

    // F2) Native In-Game UI & Dynamic Guild Quest Ex (1-57 + Era Lock) / Event Switcher (125) / Mission Entrances
    ingame_ui_install_hooks(img, core_img);

    // G) Platform-specific hooks (Win64 DGP args / Android DMM NavigationDrawer)
    plat_install_os_hooks(img);

    plat_log("[v6hook] All unified %s hooks installed cleanly on Unity main thread.", g_hcfg.platform);
}
