#include "hook_platform.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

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
static fn_value_box p_value_box = NULL;
static fn_array_new p_array_new = NULL;
static fn_array_length p_array_length = NULL;
static fn_field_static_get_value p_field_static_get_value = NULL;
static fn_resolve_icall p_resolve_icall = NULL;
static void* g_cls_system_byte = NULL;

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
        *(void**)((uint8_t*)self + g_cfg_fields[i].offset) = s;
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

static void hook_LinkAccountSuccess(void* on_success, void* on_error, void* method) {
    (void)on_error; (void)method;
    plat_log("[v6hook] TitleUseCase.Link*Account bypassed -> invoking onSuccess");
    if (on_success && p_object_get_class && p_runtime_invoke) {
        void* cls = p_object_get_class(on_success);
        void* inv = cls ? p_class_get_method_from_name(cls, "Invoke", 0) : NULL;
        if (inv) {
            void* exc = NULL;
            p_runtime_invoke(inv, on_success, NULL, &exc);
            if (exc) plat_log("[v6hook] WARN Link*Account onSuccess exc=%p", exc);
        }
    }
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

static void refresh_active_slot_tag(int force);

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
        if (g_pim_off_pid) *(void**)((uint8_t*)self + g_pim_off_pid) = pid;
        if (g_pim_off_pwd) *(void**)((uint8_t*)self + g_pim_off_pwd) = pwd;
        if (g_pim_off_idt) *(void**)((uint8_t*)self + g_pim_off_idt) = idt;
        if (g_pim_off_acc) *(void**)((uint8_t*)self + g_pim_off_acc) = acc;
        return;
    }
    if (p_orig_pim_ctor) {
        p_orig_pim_ctor(self, pid, pwd, idt, acc, method);
        return;
    }
    *(void**)((uint8_t*)self + 0x10) = pid;
    *(void**)((uint8_t*)self + 0x18) = pwd;
    *(void**)((uint8_t*)self + 0x20) = idt;
    *(void**)((uint8_t*)self + 0x28) = acc;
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
                    elems[w++] = elems[i];
                }
                for (int32_t i = w; i < cnt; i++) elems[i] = NULL;
                *psize = w;
                remaining = w;
            }
        }
    }
    if (g_erb_off_viewmodel) {
        *(void**)((uint8_t*)self + g_erb_off_viewmodel) = model;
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
        p_alterbadge_set_visible(badge, g_hcfg.hide_red_dots ? 0 : visible, NULL);
    }
}

// ---- 2c2. LegendMasteryUseCase.AnyCanLegendEnhance(int) NRE Guard (fixes Character Hub stuck header) ----
typedef void* (*fn_lm_get_list)(int32_t group_id, void* method);
typedef uint8_t (*fn_lm_is_max_group)(int32_t group_id, void* method);
static fn_lm_get_list p_lm_get_list = NULL;
static fn_lm_is_max_group p_lm_is_max_group = NULL;

static uint8_t hook_LegendMastery_AnyCanLegendEnhance_1(int32_t group_id, void* method) {
    (void)method;
    if (g_hcfg.hide_red_dots) return 0;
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
typedef uint8_t (*fn_substate_is_state)(void* st, int32_t state, void* method);
typedef void (*fn_substate_set_state)(void* st, int32_t state, uint8_t force, void* method);

static void* g_cls_menu_plate = NULL;
static fn_base_get_state p_base_get_state = NULL;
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

// ---- 2d. Localized Opening PV Movie Hook (Common.Resource.PathUtility.GetOpeningMoviePath) ----
typedef void* (*fn_get_str_0)(void* method);
static fn_get_str_0 p_app_get_streaming_assets_path = NULL;
static int g_op_logged = 0;

static void* hook_PathUtility_GetOpeningMoviePath(void* method) {
    (void)method;
    int is_tw = (strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0);
    int is_en = (strcmp(g_hcfg.lang, "en") == 0 || strcmp(g_hcfg.lang, "EN") == 0);
    if (is_tw || is_en) {
        const char* suf = is_tw ? "zh_tw" : "en";
        char cand[1024];
        const char* roots[4] = {
            g_hcfg.assets_root,
            g_hcfg.assets_root,
            g_hcfg.data_dir,
            g_hcfg.archive_dir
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
                    plat_log("[v6hook] Opening PV redirected (%s) -> %s", g_hcfg.lang, cand);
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
    if (path_starts_with_dir(p, g_hcfg.assets_root)) return;
    if (path_starts_with_dir(p, g_hcfg.archive_dir)) return;
    if (path_starts_with_dir(p, g_hcfg.data_dir)) return;
    char root_suf[24];
    snprintf(root_suf, sizeof(root_suf), "/%s", g_hcfg.platform);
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

// ---- 2e0. Thread-Safe Scenario ID Capture & Live EVSC4.00 Binary Overlay ----
static volatile int g_adv_id_lock = 0;
static char g_cur_adv_id[128] = "";

static void adv_id_set(const char* id) {
    if (!id || id[0] == '\0') return;
    while (__sync_lock_test_and_set(&g_adv_id_lock, 1)) {}
    snprintf(g_cur_adv_id, sizeof(g_cur_adv_id), "%s", id);
    __sync_lock_release(&g_adv_id_lock);
}

static void adv_id_get(char* out, size_t out_sz) {
    if (!out || out_sz == 0) return;
    while (__sync_lock_test_and_set(&g_adv_id_lock, 1)) {}
    snprintf(out, out_sz, "%s", g_cur_adv_id);
    __sync_lock_release(&g_adv_id_lock);
}

static int is_valid_adv_id_char(char c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
           (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.';
}

static void capture_adv_id_from_path(const char* raw_path) {
    if (!raw_path || raw_path[0] == '\0') return;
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
    if (!marker || marker[0] == '\0') return;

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
        return; // Not an EVSC scenario asset
    }
    if (j == 0) return;
    for (size_t i = 0; i < j; i++) {
        if (!is_valid_adv_id_char(id[i])) return;
    }
    adv_id_set(id);
}

typedef void* (*fn_adv_load_req_text)(void* self, void* bundle_name, void* method);
typedef uint8_t (*fn_adv_evsc_set_data)(void* self, void* binary, void* method);
static fn_adv_load_req_text p_orig_adv_load_req_text = NULL;
static fn_adv_evsc_set_data p_orig_adv_evsc_set_data = NULL;

static void* hook_AdvBehaviourResourceDelegate_LoadRequestTextAsset(void* self, void* bundle_name, void* method) {
    if (bundle_name) {
        char path_buf[512];
        il2cpp_str_to_utf8(bundle_name, path_buf, sizeof(path_buf));
        capture_adv_id_from_path(path_buf);
    }
    return p_orig_adv_load_req_text ? p_orig_adv_load_req_text(self, bundle_name, method) : NULL;
}

static uint8_t hook_AdvEVSCData_setData(void* self, void* binary, void* method) {
    void* target_bin = binary;
    if (g_hcfg.lang[0] != '\0' && strcmp(g_hcfg.lang, "ja") != 0 &&
        binary != NULL && g_cls_system_byte != NULL && p_array_new != NULL) {
        char adv_id[128];
        adv_id_get(adv_id, sizeof(adv_id));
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

static int resolve_overlay_buf(const char* r, char* out, size_t out_sz) {
    while (*r == '/') r++;
    if (strchr(r, '/') == NULL) return 0;
    capture_adv_id_from_path(r);

    int is_tw = (strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0);
    int is_en = (strcmp(g_hcfg.lang, "en") == 0 || strcmp(g_hcfg.lang, "EN") == 0);
    const char* ov_sub = is_tw ? "tw_overlay" : (is_en ? "en_overlay" : NULL);
    int is_winr = (strcmp(g_hcfg.platform, "winr") == 0);

    // 1. Localized overlays (safe data extensions only, never font/)
    if (ov_sub && is_safe_overlay_rel(r)) {
        // 1a. Unified common localized scenarios (adv/scenario/*.evsc.bytes)
        if (g_hcfg.assets_root[0] != '\0' && strncmp(r, "adv/scenario/", 13) == 0) {
            const char* base = r + 13;
            snprintf(out, out_sz, "%s/common/scenario_%s/%s",
                     g_hcfg.assets_root, is_tw ? "zh_tw" : "en", base);
            if (plat_file_exists(out)) return 1;
        }
        // 1b. Unified platform GPU overlay (<assets_root>/<plat>/{tw,en}_overlay)
        if (g_hcfg.assets_root[0] != '\0') {
            snprintf(out, out_sz, "%s/%s/%s/%s", g_hcfg.assets_root, g_hcfg.platform, ov_sub, r);
            if (plat_file_exists(out)) return 1;
        }
        // 1c. Legacy / dev overlays (transplanted overlays ALWAYS take priority)
        if (is_winr && g_hcfg.data_dir[0] != '\0') {
            snprintf(out, out_sz, "%s/generated/winr_overlay/%s/%s", g_hcfg.data_dir, ov_sub, r);
            if (plat_file_exists(out)) return 1;
        } else if (!is_winr) {
            if (g_hcfg.data_dir[0] != '\0') {
                snprintf(out, out_sz, "%s/generated/dgs_overlay/%s/%s", g_hcfg.data_dir, ov_sub, r);
                if (plat_file_exists(out)) return 1;
            }
            if (g_hcfg.archive_dir[0] != '\0') {
                snprintf(out, out_sz, "%s/%s/%s", g_hcfg.archive_dir, ov_sub, r);
                if (plat_file_exists(out)) return 1;
            }
        }
    }

    // 2. Unified .lcpack asset tree: common/ then <platform>/
    if (g_hcfg.assets_root[0] != '\0') {
        snprintf(out, out_sz, "%s/common/%s", g_hcfg.assets_root, r);
        if (plat_file_exists(out)) return 1;
        snprintf(out, out_sz, "%s/%s/%s", g_hcfg.assets_root, g_hcfg.platform, r);
        if (plat_file_exists(out)) return 1;
    }

    // 3. Legacy archive / shared fallback
    if (g_hcfg.archive_dir[0] != '\0') {
        if (is_winr) {
            snprintf(out, out_sz, "%s/pc_jp/legeclox_cl/legeclox_cl_Data/resource/%s", g_hcfg.archive_dir, r);
            if (plat_file_exists(out)) return 1;
            snprintf(out, out_sz, "%s/legeclox_cl_Data/resource/%s", g_hcfg.archive_dir, r);
            if (plat_file_exists(out)) return 1;
        } else {
            snprintf(out, out_sz, "%s/jp_dgs/%s", g_hcfg.archive_dir, r);
            if (plat_file_exists(out)) return 1;
        }
    }

    // 4. Fallback for TW/EN-exclusive gacha banners when running in ja (or en missing a TW-only banner).
    //    Mirrors offline_core/assets.go Step 4 so AssetBundle.LoadFromFileAsync never opens a missing
    //    banner path and deadlocks ResourceCache.Update() on the gacha screen.
    if (strncmp(r, "ui/gacha/banner/", 16) == 0) {
        if (g_hcfg.assets_root[0] != '\0') {
            snprintf(out, out_sz, "%s/%s/tw_overlay/%s", g_hcfg.assets_root, g_hcfg.platform, r);
            if (plat_file_exists(out)) return 1;
        }
        if (g_hcfg.data_dir[0] != '\0') {
            snprintf(out, out_sz, "%s/generated/%s_overlay/tw_overlay/%s",
                     g_hcfg.data_dir, is_winr ? "winr" : "dgs", r);
            if (plat_file_exists(out)) return 1;
        }
        if (!is_winr && g_hcfg.archive_dir[0] != '\0') {
            snprintf(out, out_sz, "%s/tw_overlay/%s", g_hcfg.archive_dir, r);
            if (plat_file_exists(out)) return 1;
            snprintf(out, out_sz, "%s/android_tw_union/data/%s", g_hcfg.archive_dir, r);
            if (plat_file_exists(out)) return 1;
        }
    }
    return 0;
}

static void ensure_local_res_dir(void) {
    if (g_hcfg.local_res_dir[0] != '\0') return;
    if (g_mi_get_local_data_path && p_runtime_invoke) {
        void* exc = NULL;
        void* res = p_runtime_invoke(g_mi_get_local_data_path, NULL, NULL, &exc);
        if (!exc && res) {
            il2cpp_str_to_utf8(res, g_hcfg.local_res_dir, sizeof(g_hcfg.local_res_dir));
            size_t n = strlen(g_hcfg.local_res_dir);
            while (n > 1 && g_hcfg.local_res_dir[n - 1] == '/') g_hcfg.local_res_dir[--n] = '\0';
        }
    }
}

static int g_missing_res_warn_cnt = 0;

static void* resolve_overlay_path(const char* r, void* fallback_str) {
    char cand[1536];
    if (resolve_overlay_buf(r, cand, sizeof(cand))) return p_string_new(cand);
    if (r && strchr(r, '/') != NULL && g_missing_res_warn_cnt < 20) {
        g_missing_res_warn_cnt++;
        plat_log("[v6hook] WARN unresolved resource path (lang=%s plat=%s): %s", g_hcfg.lang, g_hcfg.platform, r);
    }
    if (fallback_str) return fallback_str;
    ensure_local_res_dir();
    while (*r == '/') r++;
    if (*r) snprintf(cand, sizeof(cand), "%s/%s", g_hcfg.local_res_dir, r);
    else snprintf(cand, sizeof(cand), "%s", g_hcfg.local_res_dir);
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
static time_t g_slot_prefs_last_poll = 0;
static int g_slot_prefs_inited = 0;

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

static void flush_playerprefs_cache(void) {
    if (!g_fld_prefs_cache || !p_field_static_get_value || !p_object_get_class || !p_runtime_invoke) return;
    void* dict = NULL;
    p_field_static_get_value(g_fld_prefs_cache, &dict);
    if (!dict) return;
    void* dcls = p_object_get_class(dict);
    void* m_clr = dcls ? p_class_get_method_from_name(dcls, "Clear", 0) : NULL;
    if (m_clr) {
        void* exc = NULL;
        p_runtime_invoke(m_clr, dict, NULL, &exc);
        if (!exc) plat_log("[v6hook] Flushed PlayerPrefsHelperMethod.Cache for slot switch (%s)", g_slot_prefs_tag);
    }
}

static void refresh_active_slot_tag(int force) {
    time_t now = time(NULL);
    if (!force && g_slot_prefs_inited && (now - g_slot_prefs_last_poll) < 2) return;
    g_slot_prefs_last_poll = now;
    char resp[512];
    int n = plat_http_local("GET", "/offline/slot/active", NULL, resp, sizeof(resp));
    if (n > 0 && resp[0] != '\0') {
        char sid[48];
        parse_json_str_field(resp, "slot_id", sid, sizeof(sid));
        int ep = parse_json_int_field(resp, "prefs_epoch", 1);
        if (ep <= 0) ep = 1;
        if (sid[0] == '\0') snprintf(sid, sizeof(sid), "slot_1");
        char next_tag[96];
        snprintf(next_tag, sizeof(next_tag), "s_%s_e%d", sid, ep);
        if (!g_slot_prefs_inited) {
            snprintf(g_slot_prefs_tag, sizeof(g_slot_prefs_tag), "%s", next_tag);
            g_slot_prefs_inited = 1;
            plat_log("[v6hook] Slot PlayerPrefs isolation active: prefix=%s", g_slot_prefs_tag);
        } else if (strcmp(g_slot_prefs_tag, next_tag) != 0) {
            snprintf(g_slot_prefs_tag, sizeof(g_slot_prefs_tag), "%s", next_tag);
            flush_playerprefs_cache();
        }
    }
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
    if (is_global_device_pref_key(type)) {
        return p_string_new(base_key);
    }
    if (type == 12 && p_tut_is_playing && p_tut_is_playing(NULL)) {
        // Tutorial battle guard: isolate BattleOption to a guaranteed-empty key
        return p_string_new("__tut_clean_BattleOption");
    }
    refresh_active_slot_tag(0);
    char scoped[224];
    snprintf(scoped, sizeof(scoped), "%s_%s", g_slot_prefs_tag, base_key);
    return p_string_new(scoped);
}

// ---- 2g. Alter.UI.ItemConsumptionPopupBehaviour.Initialize (TW official word order + EN spacing) ----
typedef void (*fn_popup_setup_close)(void* self, void* ua, void* method);
typedef void (*fn_btn_change_normal)(void* btn, void* method);
typedef void (*fn_btn_set_listener)(void* btn, int32_t sound_type, void* ua_arr, void* method);
typedef void (*fn_ua_ctor)(void* ua, void* target, intptr_t method_ptr, void* method);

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
    *(void**)((uint8_t*)arr + 32) = ua;
    return arr;
}

static void hook_ItemConsumptionPopup_Initialize(
    void* self, void* item_name, int32_t item_count, void* decide_cb, void* cancel_cb, void* method) {
    (void)method;
    if (!self) return;
    if (g_icp_off_decide) *(void**)((uint8_t*)self + g_icp_off_decide) = decide_cb;
    if (g_icp_off_cancel) *(void**)((uint8_t*)self + g_icp_off_cancel) = cancel_cb;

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
        if (strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0) {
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
        if (m_go && *(void**)m_go) p_comp_get_go = (fn_comp_get_go)(*(void**)m_go);
        if (m_sa && *(void**)m_sa) p_go_set_active = (fn_go_set_active)(*(void**)m_sa);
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
        const char* true_fns[4] = {
            "HasPlayerAccount",
            "HasAgreedPrivacyPolicy",
            "HasAgreedTerms",
            "HasAgreedGameCurrency"
        };
        for (int i = 0; i < 4; i++) {
            void* mi = p_class_get_method_from_name(title_cls, true_fns[i], 0);
            if (mi && *(void**)mi) plat_patch_ret1(*(void**)mi);
        }
        const char* link_fns[2] = { "LinkPlayerAccountForDmmGamePlayer", "LinkDmmGamesPlayerAccount" };
        for (int i = 0; i < 2; i++) {
            void* lmi = p_class_get_method_from_name(title_cls, link_fns[i], 2);
            if (lmi && *(void**)lmi) plat_patch_jmp(*(void**)lmi, (void*)hook_LinkAccountSuccess);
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
            void* m_is = p_class_get_method_from_name(ss_cls, "IsState", 1);
            void* m_ss = p_class_get_method_from_name(ss_cls, "SetState", 2);
            if (m_is && *(void**)m_is) p_substate_is_state = (fn_substate_is_state)(*(void**)m_is);
            if (m_ss && *(void**)m_ss) p_substate_set_state = (fn_substate_set_state)(*(void**)m_ss);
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
        if (core_img && p_resolve_icall) {
            void* app_cls = p_class_from_name(core_img, "UnityEngine", "Application");
            void* m_url = app_cls ? p_class_get_method_from_name(app_cls, "OpenURL", 1) : NULL;
            if (m_url && *(void**)m_url) {
                int ok = plat_patch_jmp(*(void**)m_url, (void*)hook_Application_OpenURL);
                plat_log("[v6hook] Hooked UnityEngine.Application.OpenURL(1) (dead external URL guard) ok=%d", ok);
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
        if (dmp && *(void**)dmp) plat_patch_jmp(*(void**)dmp, (void*)hook_LinkAccountSuccess);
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
            if (m_ip && *(void**)m_ip) p_tut_is_playing = (fn_bool_0)(*(void**)m_ip);
        }
        void* ppte_cls = p_class_from_name(img, "Common.CommonEnum", "PlayerPrefsTypeExtend");
        if (ppte_cls && g_cls_prefs_type && g_mi_enum_tostring && p_value_box) {
            void* m_gk = p_class_get_method_from_name(ppte_cls, "GetKey", 1);
            if (m_gk && *(void**)m_gk) {
                refresh_active_slot_tag(1);
                int ok = plat_patch_jmp(*(void**)m_gk, (void*)hook_PlayerPrefsTypeExtend_GetKey);
                plat_log("[v6hook] Hooked PlayerPrefsTypeExtend.GetKey (slot prefs isolation + tutorial guard) ok=%d tag=%s",
                         ok, g_slot_prefs_tag);
            }
        }
    }

    // F1c) ItemConsumptionPopupBehaviour.Initialize localized wording (TW reordered official text + EN spacing)
    if (strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0 ||
        strcmp(g_hcfg.lang, "en") == 0 || strcmp(g_hcfg.lang, "EN") == 0) {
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
                int ok = plat_patch_jmp(*(void**)m_init, (void*)hook_ItemConsumptionPopup_Initialize);
                plat_log("[v6hook] Hooked ItemConsumptionPopupBehaviour.Initialize (%s) ok=%d", g_hcfg.lang, ok);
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

    // F2) Native In-Game UI & Dynamic Guild Quest Ex (1-57 + Era Lock) / Event Switcher (125) / Mission Entrances
    ingame_ui_install_hooks(img, core_img);

    // G) Platform-specific hooks (Win64 DGP args / Android DMM NavigationDrawer)
    plat_install_os_hooks(img);

    plat_log("[v6hook] All unified %s hooks installed cleanly on Unity main thread.", g_hcfg.platform);
}
