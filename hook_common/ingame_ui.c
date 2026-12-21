// Legend Clover X v6.0.0 Offline - Unified Native In-Game UI & Schedule/Era/Event Hooks
// 100% shared C source compiled identically for Windows x64 (version.dll) and Android ARM64 (libv6hook.so).
//
// Features:
//   1. In-Game Guild Quest Ex Round (1-57 / 60 schedules) + Force (Zenith/Origin/Nadir) + Era-Lock ON/OFF
//      selector built natively with Unity uGUI & cloned AlterButtonSimple (zero external console needed).
//   2. Era-Authentic Roster Restriction (default ON, auto-derived from Master CSV Version):
//      filters Main Characters, Support Characters, Equipment, and Amulets inside Guild Quest Ex formation.
//   3. In-Game Active Event Switcher covering ALL 125 events (including Eve_Slot_001 & Ancient Ruins)
//      injected directly into EventQuestTopBehaviour (and SlotPageBehaviour).
//   4. Top-left MyPage Mission entrances preserved visible with 0 red dots (MissionUseCase hooks).

#include "hook_platform.h"

#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// ---- 1. IL2CPP Reflection Handles & Unity Helpers ----

typedef struct { float x, y; } Vec2;
typedef struct { float x, y, z; } Vec3;
typedef struct { float r, g, b, a; } Color4;

static fn_class_get_methods p_cls_get_methods = NULL;
static fn_method_get_name p_m_get_name = NULL;
static fn_method_get_param_count p_m_get_pcnt = NULL;
static fn_method_get_param p_m_get_param = NULL;
static fn_type_get_name p_t_get_name = NULL;
static fn_il2cpp_free p_il2_free = NULL;

typedef void* (*fn_class_get_elem_cls)(void* klass);
typedef int (*fn_class_is_vt)(void* klass);
typedef int32_t (*fn_arr_elem_size)(void* arr_klass);
typedef int32_t (*fn_cls_arr_elem_size)(void* klass);
typedef int32_t (*fn_cls_inst_size)(void* klass);
typedef void* (*fn_class_get_nested_types)(void* klass, void** iter);
typedef const char* (*fn_class_get_name)(void* klass);
typedef void* (*fn_method_get_ret_type)(void* method);
typedef void* (*fn_class_from_type)(void* type);
typedef void* (*fn_object_unbox)(void* obj);
typedef uint32_t (*fn_gchandle_new)(void* obj, uint8_t pinned);
typedef uint32_t (*fn_gchandle_new_weak)(void* obj, uint8_t track_resurrection);
typedef void* (*fn_gchandle_get_target)(uint32_t gchandle);
typedef void (*fn_gchandle_free)(uint32_t gchandle);
typedef void* (*fn_class_get_parent)(void* klass);
static fn_class_get_elem_cls p_cls_get_elem_cls = NULL;
static fn_class_get_parent p_cls_get_parent = NULL;
static fn_class_is_vt p_cls_is_vt = NULL;
static fn_arr_elem_size p_arr_elem_size = NULL;
static fn_cls_arr_elem_size p_cls_arr_elem_size = NULL;
static fn_cls_inst_size p_cls_inst_size = NULL;
static fn_class_get_nested_types p_cls_get_nested = NULL;
static fn_class_get_name p_cls_get_name = NULL;
static fn_method_get_ret_type p_m_get_ret_type = NULL;
static fn_class_from_type p_cls_from_type = NULL;
static fn_object_unbox p_obj_unbox = NULL;
static fn_gchandle_new p_gch_new = NULL;
static fn_gchandle_new_weak p_gch_new_weak = NULL;
static fn_gchandle_get_target p_gch_get_target = NULL;
static fn_gchandle_free p_gch_free = NULL;

// UnityEngine Core / UI / TMP method infos (invoked via p_runtime_invoke or direct ABI-safe _Injected fns)
static void* g_cls_gameobject = NULL;
static void* g_cls_recttransform = NULL;
static void* g_cls_image = NULL;
static void* g_cls_tmp_text = NULL;
static void* g_mi_go_ctor1 = NULL;
static void* g_mi_go_addcomp = NULL;
static void* g_mi_go_getcomp = NULL;
static void* g_mi_go_get_tr = NULL;
static void* g_mi_go_set_layer = NULL;
static void* g_mi_comp_get_tr = NULL;
static void* g_mi_tr_set_parent = NULL;
static void* g_mi_tr_get_parent = NULL;
static void* g_mi_tr_set_last = NULL;
static void* g_mi_obj_inst1 = NULL;
static void* g_mi_obj_destroy = NULL;
static void* g_mi_obj_get_name = NULL;
static void* g_mi_img_set_color = NULL;
static void* g_mi_tmp_set_text = NULL;
static void* g_mi_tmp_set_wrap = NULL;
static void* g_mi_tmp_set_auto = NULL;
static void* g_mi_tmp_set_fmin = NULL;
static void* g_mi_tmp_set_fmax = NULL;
static void* g_mi_tmp_set_ovf = NULL;
static void* g_mi_btn_set_text_all = NULL;
static void* g_mi_btn_play_se = NULL;
static void* g_mi_btn_get_short = NULL;
static int g_gx_panel_open = 0;
static int g_ev_panel_open = 0;

typedef void (*fn_set_vec2_inj)(void* rt, Vec2* v, void* method);
typedef void (*fn_set_vec3_inj)(void* tr, Vec3* v, void* method);
typedef int32_t (*fn_tr_child_cnt)(void* tr, void* method);
typedef void* (*fn_tr_get_child)(void* tr, int32_t idx, void* method);
static fn_set_vec2_inj p_rt_set_amin = NULL;
static fn_set_vec2_inj p_rt_set_amax = NULL;
static fn_set_vec2_inj p_rt_set_pivot = NULL;
static fn_set_vec2_inj p_rt_set_apos = NULL;
static fn_set_vec2_inj p_rt_set_sdelta = NULL;
static fn_set_vec3_inj p_tr_set_scale = NULL;
static fn_set_vec3_inj p_tr_set_lpos = NULL;
static fn_tr_child_cnt p_tr_child_cnt = NULL;
static fn_tr_get_child p_tr_get_child = NULL;

static size_t g_off_btn_suspend = 0;
static size_t g_off_btn_state = 0;
static size_t g_off_btn_short_ev = 0;

static void format_ym(const char* src, char* out, size_t cap) {
    if (!out || cap == 0) return;
    out[0] = '\0';
    if (!src || !src[0]) return;
    int y = 0, m = 0;
    if ((sscanf(src, "%d-%d", &y, &m) == 2 || sscanf(src, "%d/%d", &y, &m) == 2)
        && y >= 1900 && y <= 9999 && m >= 1 && m <= 12) {
        snprintf(out, cap, "%04d-%02d", y, m);
    } else {
        snprintf(out, cap, "%.7s", src);
    }
}

static void* find_method_by_param_substr(void* klass, const char* name, int pcnt, const char* param0_substr) {
    if (!klass || !p_cls_get_methods || !p_m_get_name || !p_m_get_pcnt) {
        return p_class_get_method_from_name ? p_class_get_method_from_name(klass, name, pcnt) : NULL;
    }
    void* iter = NULL;
    void* m = NULL;
    void* fallback = NULL;
    while ((m = p_cls_get_methods(klass, &iter)) != NULL) {
        const char* mn = p_m_get_name(m);
        if (!mn || strcmp(mn, name) != 0) continue;
        if ((int)p_m_get_pcnt(m) != pcnt) continue;
        if (!fallback) fallback = m;
        if (!param0_substr || !p_m_get_param || !p_t_get_name) return m;
        if (pcnt > 0) {
            void* pt = p_m_get_param(m, 0);
            char* tn = pt ? p_t_get_name(pt) : NULL;
            int hit = (tn && strstr(tn, param0_substr) != NULL);
            if (tn && p_il2_free) p_il2_free(tn);
            if (hit) return m;
        }
    }
    return fallback;
}

static void* invoke_0(void* mi, void* obj) {
    if (!mi || !p_runtime_invoke) return NULL;
    void* exc = NULL;
    void* res = p_runtime_invoke(mi, obj, NULL, &exc);
    if (exc) plat_log("[v6ui] WARN invoke_0 exc=%p", exc);
    return exc ? NULL : res;
}

static void* invoke_1(void* mi, void* obj, void* a0) {
    if (!mi || !p_runtime_invoke) return NULL;
    void* params[1] = { a0 };
    void* exc = NULL;
    void* res = p_runtime_invoke(mi, obj, params, &exc);
    if (exc) plat_log("[v6ui] WARN invoke_1 exc=%p", exc);
    return exc ? NULL : res;
}

static void* invoke_2(void* mi, void* obj, void* a0, void* a1) {
    if (!mi || !p_runtime_invoke) return NULL;
    void* params[2] = { a0, a1 };
    void* exc = NULL;
    void* res = p_runtime_invoke(mi, obj, params, &exc);
    if (exc) plat_log("[v6ui] WARN invoke_2 exc=%p", exc);
    return exc ? NULL : res;
}

static void set_rect(void* rt, float ax0, float ay0, float ax1, float ay1, float px, float py, float x, float y, float w, float h) {
    if (!rt) return;
    Vec2 v;
    if (p_rt_set_amin) { v.x = ax0; v.y = ay0; p_rt_set_amin(rt, &v, NULL); }
    if (p_rt_set_amax) { v.x = ax1; v.y = ay1; p_rt_set_amax(rt, &v, NULL); }
    if (p_rt_set_pivot) { v.x = px; v.y = py; p_rt_set_pivot(rt, &v, NULL); }
    if (p_rt_set_apos) { v.x = x; v.y = y; p_rt_set_apos(rt, &v, NULL); }
    if (p_rt_set_sdelta && w >= 0.0f && h >= 0.0f) { v.x = w; v.y = h; p_rt_set_sdelta(rt, &v, NULL); }
}

static void set_btn_label(void* btn, const char* utf8) {
    if (!btn || !g_mi_btn_set_text_all || !p_string_new) return;
    invoke_1(g_mi_btn_set_text_all, btn, p_string_new(utf8 ? utf8 : ""));
}

static void* get_comp_transform(void* comp) {
    return (comp && g_mi_comp_get_tr) ? invoke_0(g_mi_comp_get_tr, comp) : NULL;
}

static void fix_cloned_button_subtree(void* tr, int depth, float max_font_sz) {
    if (!tr || depth > 5 || !p_tr_child_cnt || !p_tr_get_child) return;
    int32_t cnt = p_tr_child_cnt(tr, NULL);
    if (cnt <= 0 || cnt > 32) return;
    void* tmp_type = (g_cls_tmp_text && p_class_get_type && p_type_get_object)
        ? p_type_get_object(p_class_get_type(g_cls_tmp_text)) : NULL;

    for (int32_t i = 0; i < cnt; i++) {
        void* ctr = p_tr_get_child(tr, i, NULL);
        if (!ctr) continue;
        void* cgo = p_comp_get_go ? p_comp_get_go(ctr, NULL) : NULL;
        char cname[64] = "";
        if (g_mi_obj_get_name) {
            void* ns = invoke_0(g_mi_obj_get_name, ctr);
            if (ns) hook_common_str_to_utf8(ns, cname, sizeof(cname));
        }
        if (strcmp(cname, "DisplayObject") == 0 || strcmp(cname, "Button") == 0) {
            set_rect(ctr, 0.0f, 0.0f, 1.0f, 1.0f, 0.5f, 0.5f, 0.0f, 0.0f, 0.0f, 0.0f);
        } else if (strcmp(cname, "Icon") == 0 && cgo && p_go_set_active) {
            p_go_set_active(cgo, 0, NULL);
            continue;
        }
        if (cgo && tmp_type && g_mi_go_getcomp) {
            void* tmp = invoke_1(g_mi_go_getcomp, cgo, tmp_type);
            if (tmp) {
                // Stretch TMP text rect across full button interior and enable single-line auto-fit
                set_rect(ctr, 0.04f, 0.06f, 0.96f, 0.94f, 0.5f, 0.5f, 0.0f, 0.0f, 0.0f, 0.0f);
                if (g_mi_tmp_set_wrap) { uint8_t b = 0; invoke_1(g_mi_tmp_set_wrap, tmp, &b); }
                if (g_mi_tmp_set_auto) { uint8_t b = 1; invoke_1(g_mi_tmp_set_auto, tmp, &b); }
                if (g_mi_tmp_set_fmin) { float f = 10.0f; invoke_1(g_mi_tmp_set_fmin, tmp, &f); }
                if (g_mi_tmp_set_fmax) { float f = max_font_sz; invoke_1(g_mi_tmp_set_fmax, tmp, &f); }
                if (g_mi_tmp_set_ovf)  { int32_t m = 1; invoke_1(g_mi_tmp_set_ovf, tmp, &m); }
            }
        }
        fix_cloned_button_subtree(ctr, depth + 1, max_font_sz);
    }
}

static void* create_panel_go(const char* name, void* parent_tr, float w, float h, float r, float g, float b, float a, void** out_rt) {
    if (out_rt) *out_rt = NULL;
    if (!g_cls_gameobject || !g_mi_go_ctor1 || !g_mi_go_addcomp || !p_object_new || !p_class_get_type || !p_type_get_object) {
        return NULL;
    }
    void* go = p_object_new(g_cls_gameobject);
    if (!go) return NULL;
    invoke_1(g_mi_go_ctor1, go, p_string_new(name));
    if (g_mi_go_set_layer) {
        int32_t ui_layer = 5;
        invoke_1(g_mi_go_set_layer, go, &ui_layer);
    }

    void* rt_type = p_type_get_object(p_class_get_type(g_cls_recttransform));
    void* rt = invoke_1(g_mi_go_addcomp, go, rt_type);
    if (!rt && g_mi_go_get_tr) rt = invoke_0(g_mi_go_get_tr, go);

    if (parent_tr && rt && g_mi_tr_set_parent) {
        uint8_t world_pos = 0;
        invoke_2(g_mi_tr_set_parent, rt, parent_tr, &world_pos);
    }
    if (p_tr_set_lpos && rt) {
        Vec3 z0 = { 0.0f, 0.0f, 0.0f };
        p_tr_set_lpos(rt, &z0, NULL);
    }
    set_rect(rt, 0.5f, 0.5f, 0.5f, 0.5f, 0.5f, 0.5f, 0.0f, 0.0f, w, h);
    if (p_tr_set_scale && rt) {
        Vec3 s = { 1.0f, 1.0f, 1.0f };
        p_tr_set_scale(rt, &s, NULL);
    }
    if (g_cls_image && g_mi_img_set_color) {
        void* img_type = p_type_get_object(p_class_get_type(g_cls_image));
        void* img = invoke_1(g_mi_go_addcomp, go, img_type);
        if (img) {
            Color4 col = { r, g, b, a };
            invoke_1(g_mi_img_set_color, img, &col);
            if (!rt) rt = get_comp_transform(img);
        }
    }
    if (rt && g_mi_tr_set_last) invoke_0(g_mi_tr_set_last, rt);
    if (out_rt) *out_rt = rt;
    return go;
}

static void* clone_button(void* template_btn, void* parent_tr, float x, float y, float w, float h, float scale_xy, const char* label) {
    if (!template_btn || !parent_tr || !g_mi_obj_inst1) return NULL;
    void* btn = invoke_1(g_mi_obj_inst1, NULL, template_btn);
    if (!btn) return NULL;
    void* tr = get_comp_transform(btn);
    if (tr) {
        if (g_mi_tr_set_parent) {
            uint8_t world_pos = 0;
            invoke_2(g_mi_tr_set_parent, tr, parent_tr, &world_pos);
        }
        if (p_tr_set_lpos) {
            Vec3 p0 = { x, y, 0.0f };
            p_tr_set_lpos(tr, &p0, NULL);
        }
        set_rect(tr, 0.5f, 0.5f, 0.5f, 0.5f, 0.5f, 0.5f, x, y, w, h);
        if (p_tr_set_scale) {
            Vec3 sc = { scale_xy, scale_xy, 1.0f };
            p_tr_set_scale(tr, &sc, NULL);
        }
        fix_cloned_button_subtree(tr, 0, (h >= 54.0f) ? 21.0f : 19.0f);
        if (g_mi_tr_set_last) invoke_0(g_mi_tr_set_last, tr);
    }
    if (p_comp_get_go && p_go_set_active) {
        void* go = p_comp_get_go(btn, NULL);
        if (go) p_go_set_active(go, 1, NULL);
    }
    set_btn_label(btn, label);
    return btn;
}

// ---- 2. Minimal Zero-Dependency JSON Parser for /offline/* ----

static const char* json_find_key(const char* src, const char* key) {
    if (!src || !key) return NULL;
    char pat[128];
    snprintf(pat, sizeof(pat), "\"%s\"", key);
    const char* p = strstr(src, pat);
    if (!p) return NULL;
    p += strlen(pat);
    while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') p++;
    if (*p != ':') return NULL;
    p++;
    while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') p++;
    return p;
}

static int json_get_int(const char* src, const char* key, int def_val) {
    const char* p = json_find_key(src, key);
    if (!p) return def_val;
    if (*p == '-' || isdigit((unsigned char)*p)) return atoi(p);
    return def_val;
}

static int json_get_bool(const char* src, const char* key, int def_val) {
    const char* p = json_find_key(src, key);
    if (!p) return def_val;
    if (strncmp(p, "true", 4) == 0) return 1;
    if (strncmp(p, "false", 5) == 0) return 0;
    return def_val;
}

static const char* json_read_str_val(const char* p, char* out, size_t cap) {
    if (!p || *p != '"' || !out || cap == 0) { if (out && cap) out[0] = '\0'; return p; }
    p++;
    size_t j = 0;
    while (*p && *p != '"') {
        if (*p == '\\' && p[1]) {
            p++;
            char c = *p;
            if (c == 'n') c = ' ';
            else if (c == 't') c = ' ';
            if (j + 1 < cap) out[j++] = c;
            p++;
        } else {
            if (j + 1 < cap) out[j++] = *p;
            p++;
        }
    }
    out[j] = '\0';
    if (*p == '"') p++;
    return p;
}

static int json_get_str(const char* src, const char* key, char* out, size_t cap) {
    const char* p = json_find_key(src, key);
    if (!p || *p != '"') { if (out && cap) out[0] = '\0'; return 0; }
    json_read_str_val(p, out, cap);
    return 1;
}

static int json_read_str_array(const char* src, const char* key, char* flat_out, int max_items, int stride) {
    const char* p = json_find_key(src, key);
    if (!p || *p != '[') return -1;
    p++;
    int cnt = 0;
    while (*p && *p != ']' && cnt < max_items) {
        while (*p && *p != '"' && *p != ']') p++;
        if (*p != '"') break;
        p = json_read_str_val(p, flat_out + (size_t)cnt * (size_t)stride, (size_t)stride);
        cnt++;
    }
    return cnt;
}

static int json_read_int6(const char* src, const char* key, int out[6]) {
    for (int i = 0; i < 6; i++) out[i] = 0;
    const char* p = json_find_key(src, key);
    if (!p || *p != '[') return 0;
    p++;
    int cnt = 0;
    while (*p && *p != ']' && cnt < 6) {
        while (*p && *p != '-' && !isdigit((unsigned char)*p) && *p != ']') p++;
        if (*p == ']' || !*p) break;
        out[cnt++] = atoi(p);
        if (*p == '-') p++;
        while (isdigit((unsigned char)*p)) p++;
    }
    return cnt;
}

// ---- 3. Runtime Cached State (Guild Ex 1-57 + Era Whitelists + 125 Events) ----

typedef struct {
    int  schedule_id;
    int  round_no;
    char version[16];
    char start[24];
    char end[24];
    int  era_chars;
    int  best_total;
} GxScheduleInfo;

typedef struct {
    char event_id[48];
    int  pattern;
    char version[16];
    char start[24];
    char name[128];
} EvItemInfo;

#define MAX_GX_SCHEDS 64
#define MAX_ALLOWED_CHARS 640
#define MAX_ALLOWED_EQUIPS 512
#define MAX_ALLOWED_AMULETS 64
#define STR_CHAR_STRIDE 24
#define STR_ITEM_STRIDE 40
#define MAX_EVENTS 140

static int g_gx_loaded = 0;
static int g_gx_schedule_id = 60;
static int g_gx_round_no = 57;
static int g_gx_force_type = 1;
static int g_gx_era_lock = 1;
static char g_gx_version[16] = "4.24.0";
static int g_gx_best_total = 0;
static int g_gx_scores[4] = { 0, 0, 0, 0 };
static GxScheduleInfo g_gx_scheds[MAX_GX_SCHEDS];
static int g_gx_sched_count = 0;

static char g_allowed_chars[MAX_ALLOWED_CHARS][STR_CHAR_STRIDE];
static int  g_allowed_chars_cnt = 0;
static char g_allowed_equips[MAX_ALLOWED_EQUIPS][STR_ITEM_STRIDE];
static int  g_allowed_equips_cnt = 0;
static char g_allowed_amulets[MAX_ALLOWED_AMULETS][STR_ITEM_STRIDE];
static int  g_allowed_amulets_cnt = 0;
static char g_allowed_engages[MAX_ALLOWED_CHARS][STR_CHAR_STRIDE];
static int  g_allowed_engages_cnt = 0;

// Complete 8-system Guild Quest Ex era caps & read-only per-character projection cache
typedef struct {
    char  id[STR_CHAR_STRIDE];
    int   is_main;
    int   lv, cl, sc, en, al, bp;
    int   tot[6], lvs[6], bls[6], tbv[6], tbp[6], mbp[6], fav[6], cls[6], tbs[6];
    void* cached_status_orig;
    void* cached_status_clone;
    void* cached_char_orig;
    void* cached_char_clone;
} GxCharProj;

static int g_gx_max_char_lv = 120;
static int g_gx_class_caps[9] = { 0, 4, 4, 4, 4, 4, 4, 4, 4 };
static int g_gx_allow_add_link = 1;
static int g_gx_allow_mb_class_attr = 1;
static int g_gx_allow_super_enchant = 1;

static GxCharProj g_gx_projs[MAX_ALLOWED_CHARS];
static int g_gx_proj_cnt = 0;
static int g_gx_proj_sched_id = -1;
#define MAX_GX_PINS 2048
static uint32_t g_gx_pins[MAX_GX_PINS];
static int g_gx_pin_cnt = 0;

static void*  g_cached_amulet_orig = NULL;
static void*  g_cached_amulet_filt = NULL;
static int    g_cached_amulet_sched = -1;

static void gx_pin_obj(void* obj) {
    if (!obj || !p_gch_new || g_gx_pin_cnt >= MAX_GX_PINS) return;
    uint32_t h = p_gch_new(obj, 0);
    if (h) g_gx_pins[g_gx_pin_cnt++] = h;
}

static void gx_clear_proj_clones(void) {
    if (p_gch_free) {
        for (int i = 0; i < g_gx_pin_cnt; i++) {
            if (g_gx_pins[i]) p_gch_free(g_gx_pins[i]);
        }
    }
    g_gx_pin_cnt = 0;
    g_cached_amulet_orig = NULL;
    g_cached_amulet_filt = NULL;
    g_cached_amulet_sched = -1;
    for (int i = 0; i < g_gx_proj_cnt; i++) {
        g_gx_projs[i].cached_status_orig = NULL;
        g_gx_projs[i].cached_status_clone = NULL;
        g_gx_projs[i].cached_char_orig = NULL;
        g_gx_projs[i].cached_char_clone = NULL;
    }
}

static int cmp_str_char(const void* a, const void* b);

static int cmp_gx_proj(const void* a, const void* b) {
    return strcmp(((const GxCharProj*)a)->id, ((const GxCharProj*)b)->id);
}

static GxCharProj* find_gx_proj(const char* cid) {
    if (!cid || !cid[0] || g_gx_proj_cnt <= 0) return NULL;
    GxCharProj key;
    snprintf(key.id, sizeof(key.id), "%s", cid);
    return (GxCharProj*)bsearch(&key, g_gx_projs, (size_t)g_gx_proj_cnt, sizeof(GxCharProj), cmp_gx_proj);
}

static void parse_era_caps_json(const char* buf) {
    const char* ec = json_find_key(buf, "era_caps");
    if (!ec || *ec != '{') return;
    g_gx_max_char_lv = json_get_int(ec, "max_char_level", g_gx_max_char_lv);
    if (g_gx_max_char_lv < 100 || g_gx_max_char_lv > 120) g_gx_max_char_lv = 120;
    g_gx_allow_add_link = json_get_bool(ec, "allow_additional_link", g_gx_allow_add_link);
    g_gx_allow_mb_class_attr = json_get_bool(ec, "allow_memory_book_class_attr", g_gx_allow_mb_class_attr);
    g_gx_allow_super_enchant = json_get_bool(ec, "allow_super_enchant", g_gx_allow_super_enchant);
    const char* cc = json_find_key(ec, "class_up_caps");
    if (cc && *cc == '{') {
        const char* cb = strchr(cc, '}');
        char cc_buf[128];
        size_t clen = cb ? (size_t)(cb - cc + 1) : strlen(cc);
        if (clen >= sizeof(cc_buf)) clen = sizeof(cc_buf) - 1;
        memcpy(cc_buf, cc, clen);
        cc_buf[clen] = '\0';
        for (int st = 1; st <= 8; st++) {
            char ks[4];
            snprintf(ks, sizeof(ks), "%d", st);
            g_gx_class_caps[st] = json_get_int(cc_buf, ks, 4);
        }
    }
}

static void sync_gx_era_projection(void) {
    char* buf = (char*)malloc(262144);
    if (!buf) return;
    int n = plat_http_local("GET", "/offline/guild_ex/era_projection", NULL, buf, 262144);
    if (n > 0) {
        const char* s = buf;
        while (*s == ' ' || *s == '\t' || *s == '\r' || *s == '\n') s++;
        if (s[0] == '{') {
            gx_clear_proj_clones();
            parse_era_caps_json(s);
            int ng = json_read_str_array(s, "allowed_engages", (char*)g_allowed_engages, MAX_ALLOWED_CHARS, STR_CHAR_STRIDE);
            if (ng >= 0) {
                g_allowed_engages_cnt = ng;
                if (ng > 1) qsort(g_allowed_engages, (size_t)ng, STR_CHAR_STRIDE, cmp_str_char);
            }
            g_gx_proj_cnt = 0;
            const char* p = json_find_key(s, "chars");
            if (p && *p == '[') {
                p++;
                while (*p && *p != ']' && g_gx_proj_cnt < MAX_ALLOWED_CHARS) {
                    const char* ob = strchr(p, '{');
                    if (!ob) break;
                    const char* cb = strchr(ob, '}');
                    if (!cb) break;
                    size_t len = (size_t)(cb - ob + 1);
                    char item[768];
                    if (len >= sizeof(item)) len = sizeof(item) - 1;
                    memcpy(item, ob, len);
                    item[len] = '\0';
                    GxCharProj* cp = &g_gx_projs[g_gx_proj_cnt];
                    memset(cp, 0, sizeof(*cp));
                    json_get_str(item, "id", cp->id, sizeof(cp->id));
                    if (cp->id[0] != '\0') {
                        cp->is_main = json_get_int(item, "m", 1);
                        cp->lv = json_get_int(item, "lv", 100);
                        cp->cl = json_get_int(item, "cl", 0);
                        cp->sc = json_get_int(item, "sc", 5);
                        cp->en = json_get_int(item, "en", 0);
                        cp->al = json_get_int(item, "al", 0);
                        cp->bp = json_get_int(item, "bp", 1000);
                        json_read_int6(item, "tot", cp->tot);
                        json_read_int6(item, "lvs", cp->lvs);
                        json_read_int6(item, "bls", cp->bls);
                        json_read_int6(item, "tbv", cp->tbv);
                        json_read_int6(item, "tbp", cp->tbp);
                        json_read_int6(item, "mbp", cp->mbp);
                        json_read_int6(item, "fav", cp->fav);
                        json_read_int6(item, "cls", cp->cls);
                        json_read_int6(item, "tbs", cp->tbs);
                        g_gx_proj_cnt++;
                    }
                    p = cb + 1;
                    while (*p == ',' || *p == ' ' || *p == '\r' || *p == '\n') p++;
                    if (*p == ']') break;
                }
                if (g_gx_proj_cnt > 1) {
                    qsort(g_gx_projs, (size_t)g_gx_proj_cnt, sizeof(GxCharProj), cmp_gx_proj);
                }
            }
            g_gx_proj_sched_id = g_gx_schedule_id;
            plat_log("[v6ui] Synced era_projection sched=%d v%s Lv%d projs=%d engages=%d link=%d mbAttr=%d superEnch=%d",
                     g_gx_schedule_id, g_gx_version, g_gx_max_char_lv, g_gx_proj_cnt, g_allowed_engages_cnt,
                     g_gx_allow_add_link, g_gx_allow_mb_class_attr, g_gx_allow_super_enchant);
        }
    }
    free(buf);
}

static int g_ev_loaded = 0;
static char g_active_event_id[48] = "Eve_Story_115";
static EvItemInfo g_events[MAX_EVENTS];
static int g_event_count = 0;

static int cmp_str_char(const void* a, const void* b) {
    return strcmp((const char*)a, (const char*)b);
}

static int is_in_sorted_list(const char* needle, const char* base, int count, int stride) {
    if (!needle || needle[0] == '\0' || count <= 0) return 0;
    return bsearch(needle, base, (size_t)count, (size_t)stride, cmp_str_char) != NULL;
}

static void parse_gx_state_json(const char* buf, int parse_schedules) {
    if (!buf) return;
    while (*buf == ' ' || *buf == '\t' || *buf == '\r' || *buf == '\n') buf++;
    if (buf[0] != '{') return;
    g_gx_schedule_id = json_get_int(buf, "schedule_id", g_gx_schedule_id);
    if (g_gx_schedule_id < 1 || g_gx_schedule_id > 60) g_gx_schedule_id = 60;
    g_gx_round_no = json_get_int(buf, "round_no", g_gx_round_no);
    g_gx_force_type = json_get_int(buf, "force_type", g_gx_force_type);
    if (g_gx_force_type < 1 || g_gx_force_type > 3) g_gx_force_type = 1;
    g_gx_era_lock = json_get_bool(buf, "era_lock", g_gx_era_lock);
    g_gx_best_total = json_get_int(buf, "best_total", g_gx_best_total);
    const char* sc = json_find_key(buf, "scores");
    if (sc && *sc == '{') {
        g_gx_scores[1] = json_get_int(sc, "1", 0);
        g_gx_scores[2] = json_get_int(sc, "2", 0);
        g_gx_scores[3] = json_get_int(sc, "3", 0);
    }

    parse_era_caps_json(buf);

    int nc = json_read_str_array(buf, "allowed_chars", (char*)g_allowed_chars, MAX_ALLOWED_CHARS, STR_CHAR_STRIDE);
    if (nc >= 0) {
        g_allowed_chars_cnt = nc;
        if (nc > 1) qsort(g_allowed_chars, (size_t)nc, STR_CHAR_STRIDE, cmp_str_char);
    }
    int ne = json_read_str_array(buf, "allowed_equips", (char*)g_allowed_equips, MAX_ALLOWED_EQUIPS, STR_ITEM_STRIDE);
    if (ne >= 0) {
        g_allowed_equips_cnt = ne;
        if (ne > 1) qsort(g_allowed_equips, (size_t)ne, STR_ITEM_STRIDE, cmp_str_char);
    }
    int na = json_read_str_array(buf, "allowed_amulets", (char*)g_allowed_amulets, MAX_ALLOWED_AMULETS, STR_ITEM_STRIDE);
    if (na >= 0) {
        g_allowed_amulets_cnt = na;
        if (na > 1) qsort(g_allowed_amulets, (size_t)na, STR_ITEM_STRIDE, cmp_str_char);
    }
    int ng = json_read_str_array(buf, "allowed_engages", (char*)g_allowed_engages, MAX_ALLOWED_CHARS, STR_CHAR_STRIDE);
    if (ng >= 0) {
        g_allowed_engages_cnt = ng;
        if (ng > 1) qsort(g_allowed_engages, (size_t)ng, STR_CHAR_STRIDE, cmp_str_char);
    }

    if (parse_schedules) {
        const char* p = json_find_key(buf, "schedules");
        if (p && *p == '[') {
            g_gx_sched_count = 0;
            while (*p && *p != ']' && g_gx_sched_count < MAX_GX_SCHEDS) {
                const char* ob = strchr(p, '{');
                if (!ob) break;
                const char* cb = strchr(ob, '}');
                if (!cb) break;
                size_t len = (size_t)(cb - ob + 1);
                char item[512];
                if (len >= sizeof(item)) len = sizeof(item) - 1;
                memcpy(item, ob, len);
                item[len] = '\0';
                GxScheduleInfo* si = &g_gx_scheds[g_gx_sched_count];
                memset(si, 0, sizeof(*si));
                si->schedule_id = json_get_int(item, "schedule_id", 0);
                si->round_no = json_get_int(item, "round_no", si->schedule_id);
                json_get_str(item, "version", si->version, sizeof(si->version));
                json_get_str(item, "start", si->start, sizeof(si->start));
                json_get_str(item, "end", si->end, sizeof(si->end));
                si->era_chars = json_get_int(item, "era_char_count", 0);
                si->best_total = json_get_int(item, "best_total", 0);
                if (si->schedule_id > 0) g_gx_sched_count++;
                p = cb + 1;
                if (*p == ']') break;
            }
        }
    }
    // Always derive exact active version & round_no from matched schedule entry (not schedules[0])
    int matched = 0;
    for (int i = 0; i < g_gx_sched_count; i++) {
        if (g_gx_scheds[i].schedule_id == g_gx_schedule_id) {
            g_gx_round_no = g_gx_scheds[i].round_no;
            snprintf(g_gx_version, sizeof(g_gx_version), "%s", g_gx_scheds[i].version);
            g_gx_scheds[i].best_total = g_gx_best_total;
            matched = 1;
            break;
        }
    }
    if (!matched) {
        json_get_str(buf, "version", g_gx_version, sizeof(g_gx_version));
    }
    g_gx_loaded = 1;
}

static void sync_guild_ex_state(void) {
    char* buf = (char*)malloc(196608);
    if (!buf) return;
    int n = plat_http_local("GET", "/offline/guild_ex/state", NULL, buf, 196608);
    if (n > 0) parse_gx_state_json(buf, 1);
    free(buf);
}

static void post_guild_ex_select(int sched_id, int force_type, int era_lock) {
    char req[192];
    snprintf(req, sizeof(req), "{\"schedule_id\":%d,\"force_type\":%d,\"era_lock\":%s}",
             sched_id, force_type, era_lock ? "true" : "false");
    char* buf = (char*)malloc(131072);
    if (!buf) return;
    int n = plat_http_local("POST", "/offline/guild_ex/select", req, buf, 131072);
    if (n > 0) parse_gx_state_json(buf, 0);
    free(buf);
}

static void sync_event_state(void) {
    char* buf = (char*)malloc(131072);
    if (!buf) return;
    int n = plat_http_local("GET", "/offline/event/state", NULL, buf, 131072);
    const char* s = buf;
    while (*s == ' ' || *s == '\t' || *s == '\r' || *s == '\n') s++;
    if (n > 0 && s[0] == '{') {
        json_get_str(s, "active_event_id", g_active_event_id, sizeof(g_active_event_id));
        if (g_active_event_id[0] == '\0') snprintf(g_active_event_id, sizeof(g_active_event_id), "Eve_Story_115");
        const char* p = json_find_key(s, "events");
        if (p && *p == '[') {
            g_event_count = 0;
            while (*p && *p != ']' && g_event_count < MAX_EVENTS) {
                const char* ob = strchr(p, '{');
                if (!ob) break;
                const char* cb = strchr(ob, '}');
                if (!cb) break;
                size_t len = (size_t)(cb - ob + 1);
                char item[512];
                if (len >= sizeof(item)) len = sizeof(item) - 1;
                memcpy(item, ob, len);
                item[len] = '\0';
                EvItemInfo* ei = &g_events[g_event_count];
                memset(ei, 0, sizeof(*ei));
                json_get_str(item, "event_id", ei->event_id, sizeof(ei->event_id));
                ei->pattern = json_get_int(item, "pattern", 1);
                json_get_str(item, "version", ei->version, sizeof(ei->version));
                json_get_str(item, "start", ei->start, sizeof(ei->start));
                json_get_str(item, "name", ei->name, sizeof(ei->name));
                if (ei->event_id[0] != '\0') g_event_count++;
                p = cb + 1;
                if (*p == ']') break;
            }
        }
        g_ev_loaded = 1;
    }
    free(buf);
}

static void post_event_select(const char* event_id) {
    if (!event_id || !event_id[0]) return;
    char req[160];
    snprintf(req, sizeof(req), "{\"event_id\":\"%s\"}", event_id);
    char buf[512];
    int n = plat_http_local("POST", "/offline/event/select", req, buf, sizeof(buf));
    if (n > 0) {
        snprintf(g_active_event_id, sizeof(g_active_event_id), "%s", event_id);
    }
}

// ---- 4. Zero-GC Button Click Registry (AlterButtonSimple.InvokeOnShortPointerClick) ----

enum {
    ACT_GX_TOGGLE_PANEL = 1,
    ACT_GX_SET_FORCE    = 2,
    ACT_GX_TOGGLE_ERA   = 3,
    ACT_GX_PICK_ROW     = 4,
    ACT_GX_PREV_PAGE    = 5,
    ACT_GX_NEXT_PAGE    = 6,
    ACT_GX_CLOSE_PANEL  = 7,
    ACT_EV_TOGGLE_PANEL = 11,
    ACT_EV_SET_CAT      = 12,
    ACT_EV_PICK_ROW     = 13,
    ACT_EV_PREV_PAGE    = 14,
    ACT_EV_NEXT_PAGE    = 15,
    ACT_EV_CLOSE_PANEL  = 16
};

typedef struct {
    void* btn;
    int   owner_tag; // 1=GuildEx, 2=EventTop
    int   action;
    int   arg;
} InjectedBtn;

#define MAX_INJECTED_BTNS 64
static InjectedBtn g_btn_reg[MAX_INJECTED_BTNS];
static int g_btn_reg_cnt = 0;

static void clear_btns_for_owner(int owner_tag) {
    int w = 0;
    for (int i = 0; i < g_btn_reg_cnt; i++) {
        if (g_btn_reg[i].owner_tag != owner_tag) {
            g_btn_reg[w++] = g_btn_reg[i];
        }
    }
    g_btn_reg_cnt = w;
}

static void reg_btn(void* btn, int owner_tag, int action, int arg) {
    if (!btn || g_btn_reg_cnt >= MAX_INJECTED_BTNS) return;
    g_btn_reg[g_btn_reg_cnt].btn = btn;
    g_btn_reg[g_btn_reg_cnt].owner_tag = owner_tag;
    g_btn_reg[g_btn_reg_cnt].action = action;
    g_btn_reg[g_btn_reg_cnt].arg = arg;
    g_btn_reg_cnt++;
}

static void dispatch_injected_click(int action, int arg);

static void hook_AlterButtonSimple_InvokeOnShortPointerClick(void* self, void* method) {
    (void)method;
    if (!self) return;
    if (g_off_btn_suspend && *(uint8_t*)((uint8_t*)self + g_off_btn_suspend)) return;

    // 1. Check our injected button registry first (zero GC / zero managed delegate)
    for (int i = 0; i < g_btn_reg_cnt; i++) {
        if (g_btn_reg[i].btn == self) {
            if (g_mi_btn_play_se) invoke_0(g_mi_btn_play_se, self);
            dispatch_injected_click(g_btn_reg[i].action, g_btn_reg[i].arg);
            return;
        }
    }

    // 2. Original AlterButtonSimple click dispatch (verbatim IL2CPP logic)
    if (!g_mi_btn_get_short || !p_object_get_class) return;
    void* btn_ev = invoke_0(g_mi_btn_get_short, self);
    if (!btn_ev) return;
    void* be_cls = p_object_get_class(btn_ev);
    void* m_get_arr = be_cls ? p_class_get_method_from_name(be_cls, "GetListenerArray", 1) : NULL;
    if (!m_get_arr) return;
    int32_t st = g_off_btn_state ? *(int32_t*)((uint8_t*)self + g_off_btn_state) : 0;
    void* arr = invoke_1(m_get_arr, btn_ev, &st);
    if (!arr) return;
    int32_t len = *(int32_t*)((uint8_t*)arr + 24);
    if (len <= 0) return;
    if (g_mi_btn_play_se) invoke_0(g_mi_btn_play_se, self);
    void** elems = (void**)((uint8_t*)arr + 32);
    for (int32_t i = 0; i < len; i++) {
        void* act = elems[i];
        if (!act || !p_object_get_class) continue;
        void* acls = p_object_get_class(act);
        void* inv = acls ? p_class_get_method_from_name(acls, "Invoke", 0) : NULL;
        if (inv) invoke_0(inv, act);
    }
}

// ---- 5. Guild Quest Ex In-Game UI Panel & Schedule/Era Hooks ----

static volatile int g_in_guild_ex_page = 0;
static void* g_cur_gx_beh = NULL;
static void* g_gx_tpl = NULL;
static void* g_gx_root_tr = NULL;
static void* g_gx_panel_go = NULL;
static void* g_gx_panel_rt = NULL;
static int   g_gx_modal_built = 0;
static void* g_gx_btn_round = NULL;
static void* g_gx_btn_force[4] = { NULL, NULL, NULL, NULL };
static void* g_gx_btn_era = NULL;
static void* g_gx_btn_rows[10] = { NULL };
static void* g_gx_btn_prev = NULL;
static void* g_gx_btn_page_info = NULL;
static void* g_gx_btn_next = NULL;
static void* g_gx_btn_close = NULL;
static int   g_gx_page = 0; // 0..5 (10 rows per page = 60 schedules)

static size_t g_off_gx_period_txt = 0;
static size_t g_off_gx_detail_btn = 0;
static size_t g_off_gx_join_guild = 0;
static void*  g_mi_gx_dmg_init = NULL;
static void*  g_mi_gx_rank_init = NULL;
static void*  g_mi_ucb_ondestroy = NULL;

// Keep the live shared GuildInternalDataModel.GuildQuestExData in sync with the active round's
// persisted scores so switching rounds updates both GuildQuestExBehaviour and the formation popup instantly.
static void sync_join_guild_ex_scores(void* beh) {
    if (!beh || !g_off_gx_join_guild || !p_object_get_class || !p_class_get_field_from_name || !p_field_get_offset) return;
    void* jg = *(void**)((uint8_t*)beh + g_off_gx_join_guild);
    if (!jg) return;
    void* jg_cls = p_object_get_class(jg);
    void* f_gxd = jg_cls ? p_class_get_field_from_name(jg_cls, "<GuildQuestExData>k__BackingField") : NULL;
    if (!f_gxd) return;
    void* gxd = *(void**)((uint8_t*)jg + p_field_get_offset(f_gxd));
    if (!gxd) return;
    void* gxd_cls = p_object_get_class(gxd);
    if (!gxd_cls) return;
    void* f_rank = p_class_get_field_from_name(gxd_cls, "<Rank>k__BackingField");
    void* f_score = p_class_get_field_from_name(gxd_cls, "<Score>k__BackingField");
    void* f_mems = p_class_get_field_from_name(gxd_cls, "<MembersScoreList>k__BackingField");
    if (f_rank) *(int32_t*)((uint8_t*)gxd + p_field_get_offset(f_rank)) = (g_gx_best_total > 0) ? 1 : 0;
    if (f_score) *(int64_t*)((uint8_t*)gxd + p_field_get_offset(f_score)) = (int64_t)g_gx_best_total;
    if (!f_mems) return;
    void* mem_arr = *(void**)((uint8_t*)gxd + p_field_get_offset(f_mems));
    if (!mem_arr) return;
    int32_t mem_len = *(int32_t*)((uint8_t*)mem_arr + 24);
    void** mems = (void**)((uint8_t*)mem_arr + 32);
    for (int32_t i = 0; i < mem_len; i++) {
        void* m = mems[i];
        if (!m) continue;
        void* m_cls = p_object_get_class(m);
        void* f_syms = m_cls ? p_class_get_field_from_name(m_cls, "<SymbolScoreList>k__BackingField") : NULL;
        if (!f_syms) continue;
        void* sym_arr = *(void**)((uint8_t*)m + p_field_get_offset(f_syms));
        if (!sym_arr) continue;
        int32_t sym_len = *(int32_t*)((uint8_t*)sym_arr + 24);
        void** syms = (void**)((uint8_t*)sym_arr + 32);
        for (int32_t j = 0; j < sym_len; j++) {
            void* s = syms[j];
            if (!s) continue;
            void* s_cls = p_object_get_class(s);
            if (!s_cls) continue;
            void* f_id = p_class_get_field_from_name(s_cls, "<Id>k__BackingField");
            void* f_bs = p_class_get_field_from_name(s_cls, "<BestScore>k__BackingField");
            if (!f_id || !f_bs) continue;
            int32_t sid = *(int32_t*)((uint8_t*)s + p_field_get_offset(f_id));
            if (sid >= 1 && sid <= 3) {
                *(int64_t*)((uint8_t*)s + p_field_get_offset(f_bs)) = (int64_t)g_gx_scores[sid];
            }
        }
    }
}

static int is_tw_lang(void) { return strcmp(g_hcfg.lang, "zh-TW") == 0 || strcmp(g_hcfg.lang, "zh_tw") == 0; }
static int is_en_lang(void) { return strcmp(g_hcfg.lang, "en") == 0 || strcmp(g_hcfg.lang, "EN") == 0; }

static void set_comp_active(void* comp, int active, int bring_front) {
    if (!comp) return;
    if (p_comp_get_go && p_go_set_active) {
        void* go = p_comp_get_go(comp, NULL);
        if (go) p_go_set_active(go, (uint8_t)(active ? 1 : 0), NULL);
    }
    if (active && bring_front && g_mi_tr_set_last) {
        void* tr = get_comp_transform(comp);
        if (tr) invoke_0(g_mi_tr_set_last, tr);
    }
}

static void refresh_gx_ui_labels(void) {
    char buf[160];
    if (g_gx_btn_round) {
        if (is_en_lang()) snprintf(buf, sizeof(buf), "Ex #%02d (v%s) \xE2\x96\xBC", g_gx_round_no, g_gx_version);
        else snprintf(buf, sizeof(buf), "\xE7\xAC\xAC%02d\xE5\x9B\x9E (v%s) \xE2\x96\xBC", g_gx_round_no, g_gx_version);
        set_btn_label(g_gx_btn_round, buf);
    }
    const char* fnames_en[4] = { "", "Zenith", "Origin", "Nadir" };
    const char* fnames_tw[4] = { "", "\xE5\xB7\x94\xE5\xB3\xB0", "\xE8\xB5\xB7\xE6\xBA\x90", "\xE5\x85\x89\xE6\x98\x8E" };
    const char* fnames_ja[4] = { "", "\xE3\x82\xBC\xE3\x83\x8B\xE3\x82\xB9", "\xE3\x82\xAA\xE3\x83\xAA\xE3\x82\xB8\xE3\x83\xB3", "\xE3\x83\x8A\xE3\x83\x87\xE3\x82\xA3\xE3\x83\xAB" };
    const char** fnames = is_en_lang() ? fnames_en : (is_tw_lang() ? fnames_tw : fnames_ja);
    for (int f = 1; f <= 3; f++) {
        if (!g_gx_btn_force[f]) continue;
        if (f == g_gx_force_type) snprintf(buf, sizeof(buf), "\xE2\x98\x85 %s", fnames[f]);
        else snprintf(buf, sizeof(buf), "%s", fnames[f]);
        set_btn_label(g_gx_btn_force[f], buf);
    }
    if (g_gx_btn_era) {
        if (g_gx_era_lock) {
            if (is_en_lang()) snprintf(buf, sizeof(buf), "Era: ON Lv%d", g_gx_max_char_lv);
            else if (is_tw_lang()) snprintf(buf, sizeof(buf), "\xE7\x95\xB6\xE6\x99\x82\xE7\x92\xB0\xE5\xA2\x83: ON Lv%d", g_gx_max_char_lv);
            else snprintf(buf, sizeof(buf), "\xE5\xBD\x93\xE6\x99\x82\xE7\x92\xB0\xE5\xA2\x83: ON Lv%d", g_gx_max_char_lv);
        } else {
            if (is_en_lang()) snprintf(buf, sizeof(buf), "Era Lock: OFF");
            else if (is_tw_lang()) snprintf(buf, sizeof(buf), "\xE7\x95\xB6\xE6\x99\x82\xE7\x92\xB0\xE5\xA2\x83: OFF");
            else snprintf(buf, sizeof(buf), "\xE5\xBD\x93\xE6\x99\x82\xE7\x92\xB0\xE5\xA2\x83: OFF");
        }
        set_btn_label(g_gx_btn_era, buf);
    }
    int max_page = (g_gx_sched_count > 0) ? ((g_gx_sched_count - 1) / 10) : 0;
    if (g_gx_page < 0) g_gx_page = 0;
    if (g_gx_page > max_page) g_gx_page = max_page;
    if (g_gx_btn_page_info) {
        snprintf(buf, sizeof(buf), "%d / %d", g_gx_page + 1, max_page + 1);
        set_btn_label(g_gx_btn_page_info, buf);
    }
    for (int i = 0; i < 10; i++) {
        if (!g_gx_btn_rows[i]) continue;
        int idx = g_gx_page * 10 + i;
        if (g_gx_panel_open && idx < g_gx_sched_count) {
            set_comp_active(g_gx_btn_rows[i], 1, 0);
            const GxScheduleInfo* si = &g_gx_scheds[idx];
            char ym[10] = "";
            format_ym(si->start, ym, sizeof(ym));
            const char* mark = (si->schedule_id == g_gx_schedule_id) ? "\xE2\x98\x85 " : "";
            if (is_en_lang()) {
                snprintf(buf, sizeof(buf), "%s#%02d (S%02d) v%s | %s | %d Ch | Best:%d",
                         mark, si->round_no, si->schedule_id, si->version, ym, si->era_chars, si->best_total);
            } else {
                snprintf(buf, sizeof(buf), "%s\xE7\xAC\xAC%02d\xE5\x9B\x9E(S%02d) v%s | %s | %d\xE4\xBA\xBA | Best:%d",
                         mark, si->round_no, si->schedule_id, si->version, ym, si->era_chars, si->best_total);
            }
            set_btn_label(g_gx_btn_rows[i], buf);
        } else {
            set_comp_active(g_gx_btn_rows[i], 0, 0);
        }
    }
}

static void ensure_gx_modal_built(void) {
    if (g_gx_modal_built || !g_gx_tpl || !g_gx_root_tr) return;
    // Parent backdrop AND all modal buttons directly onto proven root_tr in strict sibling order!
    g_gx_panel_rt = NULL;
    g_gx_panel_go = create_panel_go("OfflineGuildExPanel", g_gx_root_tr, 1040.0f, 540.0f, 0.06f, 0.08f, 0.14f, 0.94f, &g_gx_panel_rt);
    for (int i = 0; i < 10; i++) {
        float col_x = (i < 5) ? -248.0f : 248.0f;
        float row_y = 148.0f - (float)(i % 5) * 72.0f;
        g_gx_btn_rows[i] = clone_button(g_gx_tpl, g_gx_root_tr, col_x, row_y, 470.0f, 56.0f, 0.94f, "");
        reg_btn(g_gx_btn_rows[i], 1, ACT_GX_PICK_ROW, i);
    }
    g_gx_btn_prev      = clone_button(g_gx_tpl, g_gx_root_tr, -220.0f, -218.0f, 150.0f, 44.0f, 0.94f, "< Prev");
    g_gx_btn_page_info = clone_button(g_gx_tpl, g_gx_root_tr,    0.0f, -218.0f, 130.0f, 44.0f, 0.94f, "1 / 6");
    g_gx_btn_next      = clone_button(g_gx_tpl, g_gx_root_tr,  220.0f, -218.0f, 150.0f, 44.0f, 0.94f, "Next >");
    g_gx_btn_close     = clone_button(g_gx_tpl, g_gx_root_tr,  458.0f,  226.0f,  76.0f, 40.0f, 0.94f, "X");
    reg_btn(g_gx_btn_prev,  1, ACT_GX_PREV_PAGE, 0);
    reg_btn(g_gx_btn_next,  1, ACT_GX_NEXT_PAGE, 0);
    reg_btn(g_gx_btn_close, 1, ACT_GX_CLOSE_PANEL, 0);
    g_gx_modal_built = 1;
    plat_log("[v6ui] Built Guild Quest Ex modal on root_tr (panel=%p row0=%p close=%p)", g_gx_panel_go, g_gx_btn_rows[0], g_gx_btn_close);
}

static void set_gx_modal_visible(int open) {
    g_gx_panel_open = open ? 1 : 0;
    if (open) ensure_gx_modal_built();
    if (g_gx_panel_go && p_go_set_active) {
        p_go_set_active(g_gx_panel_go, (uint8_t)g_gx_panel_open, NULL);
        if (open && g_gx_panel_rt && g_mi_tr_set_last) {
            invoke_0(g_mi_tr_set_last, g_gx_panel_rt);
        }
    }
    set_comp_active(g_gx_btn_prev,      g_gx_panel_open, open);
    set_comp_active(g_gx_btn_page_info, g_gx_panel_open, open);
    set_comp_active(g_gx_btn_next,      g_gx_panel_open, open);
    set_comp_active(g_gx_btn_close,     g_gx_panel_open, open);
    for (int i = 0; i < 10; i++) {
        if (open && g_gx_btn_rows[i] && g_mi_tr_set_last) {
            void* tr = get_comp_transform(g_gx_btn_rows[i]);
            if (tr) invoke_0(g_mi_tr_set_last, tr);
        }
        if (!open) set_comp_active(g_gx_btn_rows[i], 0, 0);
    }
    refresh_gx_ui_labels();
}

static void build_gx_ingame_ui(void* beh) {
    if (!beh || !g_off_gx_detail_btn) return;
    void* tpl = *(void**)((uint8_t*)beh + g_off_gx_detail_btn);
    if (!tpl) return;
    void* root_tr = get_comp_transform(beh);
    if (!root_tr) return;

    clear_btns_for_owner(1);
    g_gx_tpl = tpl;
    g_gx_root_tr = root_tr;
    g_gx_panel_go = NULL;
    g_gx_modal_built = 0;
    g_gx_panel_open = 0;
    g_gx_btn_round = NULL;
    g_gx_btn_era = NULL;
    g_gx_btn_prev = NULL;
    g_gx_btn_page_info = NULL;
    g_gx_btn_next = NULL;
    g_gx_btn_close = NULL;
    for (int f = 1; f <= 3; f++) g_gx_btn_force[f] = NULL;
    for (int i = 0; i < 10; i++) g_gx_btn_rows[i] = NULL;

    // Compact top control bar placed cleanly in the open header strip above GuildQuestEx Logo
    g_gx_btn_round    = clone_button(tpl, root_tr, -240.0f, 316.0f, 215.0f, 40.0f, 0.94f, "Ex #57");
    g_gx_btn_force[1] = clone_button(tpl, root_tr,  -65.0f, 316.0f, 108.0f, 40.0f, 0.92f, "Zenith");
    g_gx_btn_force[2] = clone_button(tpl, root_tr,   50.0f, 316.0f, 108.0f, 40.0f, 0.92f, "Origin");
    g_gx_btn_force[3] = clone_button(tpl, root_tr,  165.0f, 316.0f, 108.0f, 40.0f, 0.92f, "Nadir");
    g_gx_btn_era      = clone_button(tpl, root_tr,  332.0f, 316.0f, 204.0f, 40.0f, 0.92f, "Era: ON");

    reg_btn(g_gx_btn_round,    1, ACT_GX_TOGGLE_PANEL, 0);
    reg_btn(g_gx_btn_force[1], 1, ACT_GX_SET_FORCE, 1);
    reg_btn(g_gx_btn_force[2], 1, ACT_GX_SET_FORCE, 2);
    reg_btn(g_gx_btn_force[3], 1, ACT_GX_SET_FORCE, 3);
    reg_btn(g_gx_btn_era,      1, ACT_GX_TOGGLE_ERA, 0);

    g_gx_page = (g_gx_schedule_id > 0) ? ((g_gx_schedule_id - 1) / 10) : 5;
    refresh_gx_ui_labels();
    plat_log("[v6ui] Injected Guild Quest Ex in-game selector (sched=%d round=%d ver=%s total=%d era=%d)",
             g_gx_schedule_id, g_gx_round_no, g_gx_version, g_gx_sched_count, g_gx_era_lock);
}

static volatile int g_in_gx_battle = 0;
static uint32_t g_gx_battle_weak_gch = 0;
static uint32_t g_gx_battle_ctrl_weak_gch = 0;

static void clear_gx_battle_state(void) {
    g_in_gx_battle = 0;
    if (g_gx_battle_weak_gch && p_gch_free) {
        p_gch_free(g_gx_battle_weak_gch);
    }
    g_gx_battle_weak_gch = 0;
    if (g_gx_battle_ctrl_weak_gch && p_gch_free) {
        p_gch_free(g_gx_battle_ctrl_weak_gch);
    }
    g_gx_battle_ctrl_weak_gch = 0;
}

static void hook_GuildQuestExBehaviour_PeriodInitialize(void* self, void* method) {
    (void)method;
    if (!self) return;
    clear_gx_battle_state();
    g_in_guild_ex_page = 1;
    sync_guild_ex_state();
    sync_gx_era_projection();
    sync_join_guild_ex_scores(self);

    if (g_cur_gx_beh != self) {
        g_cur_gx_beh = self;
        build_gx_ingame_ui(self);
    } else {
        refresh_gx_ui_labels();
    }

    if (g_off_gx_period_txt && g_mi_tmp_set_text) {
        void* ptxt = *(void**)((uint8_t*)self + g_off_gx_period_txt);
        if (ptxt) {
            const GxScheduleInfo* cur = NULL;
            for (int i = 0; i < g_gx_sched_count; i++) {
                if (g_gx_scheds[i].schedule_id == g_gx_schedule_id) { cur = &g_gx_scheds[i]; break; }
            }
            char line[192];
            if (cur) {
                char ym[12] = "";
                format_ym(cur->start, ym, sizeof(ym));
                snprintf(line, sizeof(line), "#%02d (v%s) %s",
                         cur->round_no, cur->version, ym);
            } else {
                snprintf(line, sizeof(line), "#%02d (v%s)", g_gx_round_no, g_gx_version);
            }
            invoke_1(g_mi_tmp_set_text, ptxt, p_string_new(line));
        }
    }
}

static size_t g_off_obj_cached_ptr = 0;

static int is_gx_page_active(void) {
    if (!g_in_guild_ex_page || !g_cur_gx_beh) return 0;
    if (g_off_obj_cached_ptr && *(void**)((uint8_t*)g_cur_gx_beh + g_off_obj_cached_ptr) == NULL) {
        g_cur_gx_beh = NULL;
        g_gx_tpl = NULL;
        g_gx_root_tr = NULL;
        g_gx_panel_go = NULL;
        g_gx_modal_built = 0;
        g_gx_panel_open = 0;
        g_in_guild_ex_page = 0;
        clear_btns_for_owner(1);
        return 0;
    }
    return 1;
}

// ---- 6. GuildDataStore Schedule Hooks (Dynamic Rounds 1-57 + Force 1-3) ----

static size_t g_off_gds_sched_dict = 0;
static size_t g_off_gds_day_list = 0;
static size_t g_off_gxd_force = 0;

static void* hook_GuildDataStore_GetCurrentGuildQuestExSchedule(void* self, void* method) {
    (void)method;
    if (!self || !g_off_gds_sched_dict) return NULL;
    if (!g_gx_loaded) sync_guild_ex_state();
    void* dict = *(void**)((uint8_t*)self + g_off_gds_sched_dict);
    if (!dict || !p_object_get_class || !p_runtime_invoke) return NULL;
    void* dcls = p_object_get_class(dict);
    void* m_get = dcls ? p_class_get_method_from_name(dcls, "get_Item", 1) : NULL;
    if (!m_get) return NULL;

    int32_t cands[3] = { g_gx_schedule_id, 60, 1 };
    for (int i = 0; i < 3; i++) {
        int32_t key = cands[i];
        if (key <= 0) continue;
        void* params[1] = { &key };
        void* exc = NULL;
        void* val = p_runtime_invoke(m_get, dict, params, &exc);
        if (!exc && val) return val;
    }
    return NULL;
}

static void* hook_GuildDataStore_GetCurrentGuildQuestExDaySchedule(void* self, void* method) {
    (void)method;
    if (!self || !g_off_gds_day_list) return NULL;
    if (!g_gx_loaded) sync_guild_ex_state();
    void* list = *(void**)((uint8_t*)self + g_off_gds_day_list);
    if (!list || !p_object_get_class) return NULL;
    void* lcls = p_object_get_class(list);
    void* f_items = lcls ? p_class_get_field_from_name(lcls, "_items") : NULL;
    void* f_size  = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
    if (!f_items || !f_size) return NULL;
    void* arr = *(void**)((uint8_t*)list + p_field_get_offset(f_items));
    int32_t cnt = *(int32_t*)((uint8_t*)list + p_field_get_offset(f_size));
    if (!arr || cnt <= 0) return NULL;
    void** elems = (void**)((uint8_t*)arr + 32);
    void* fallback = NULL;
    for (int32_t i = 0; i < cnt; i++) {
        if (!elems[i]) continue;
        if (!fallback) fallback = elems[i];
        if (g_off_gxd_force) {
            int32_t ft = *(int32_t*)((uint8_t*)elems[i] + g_off_gxd_force);
            if (ft == g_gx_force_type) return elems[i];
        }
    }
    return fallback;
}

// ---- 7. Guild Quest Ex Era-Authentic Roster Filters (Main / Support / Equipment / Amulet) ----

static size_t g_off_ca_char_id = 0;
static size_t g_off_eqa_eq_id = 0;
static size_t g_off_ama_am_id = 0;

static void filter_list_by_str_field(void* list, size_t elem_str_off, const char* sorted_base, int sorted_cnt, int stride, const char* tag) {
    if (!list || !elem_str_off || !p_object_get_class) return;
    void* lcls = p_object_get_class(list);
    void* f_items = lcls ? p_class_get_field_from_name(lcls, "_items") : NULL;
    void* f_size  = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
    if (!f_items || !f_size) return;
    void* arr = *(void**)((uint8_t*)list + p_field_get_offset(f_items));
    int32_t* psize = (int32_t*)((uint8_t*)list + p_field_get_offset(f_size));
    int32_t cnt = *psize;
    if (!arr || cnt <= 0 || cnt > 4096) return;

    void* acls = p_object_get_class(arr);
    void* ecls = (acls && p_cls_get_elem_cls) ? p_cls_get_elem_cls(acls) : NULL;
    int is_vt = (ecls && p_cls_is_vt) ? p_cls_is_vt(ecls) : 0;

    if (is_vt) {
        int32_t esz = (acls && p_arr_elem_size) ? p_arr_elem_size(acls) : 0;
        if (esz <= 0 && ecls && p_cls_arr_elem_size) esz = p_cls_arr_elem_size(ecls);
        if (esz < (int32_t)sizeof(void*) || esz > 4096) return;
        size_t uoff = (elem_str_off >= 2 * sizeof(void*)) ? (elem_str_off - 2 * sizeof(void*)) : elem_str_off;
        if (uoff + sizeof(void*) > (size_t)esz) return;

        uint8_t* data = (uint8_t*)arr + 32;
        int32_t w = 0;
        if (sorted_cnt > 0 && sorted_base) {
            for (int32_t i = 0; i < cnt; i++) {
                uint8_t* slot = data + (size_t)i * (size_t)esz;
                void* id_str = *(void**)(slot + uoff);
                if (!id_str) continue;
                char buf[64];
                hook_common_str_to_utf8(id_str, buf, sizeof(buf));
                if (is_in_sorted_list(buf, sorted_base, sorted_cnt, stride)) {
                    if (w != i) memmove(data + (size_t)w * (size_t)esz, slot, (size_t)esz);
                    w++;
                }
            }
        }
        if (w < cnt) memset(data + (size_t)w * (size_t)esz, 0, (size_t)(cnt - w) * (size_t)esz);
        *psize = w;
        plat_log("[v6ui] Era filter [%s] (vt esz=%d uoff=%zu): %d -> %d (v%s)",
                 tag ? tag : "?", esz, uoff, cnt, w, g_gx_version);
        return;
    }

    void** elems = (void**)((uint8_t*)arr + 32);
    int32_t w = 0;
    if (sorted_cnt > 0 && sorted_base) {
        for (int32_t i = 0; i < cnt; i++) {
            void* el = elems[i];
            if (!el) continue;
            void* id_str = *(void**)((uint8_t*)el + elem_str_off);
            char buf[64];
            hook_common_str_to_utf8(id_str, buf, sizeof(buf));
            if (is_in_sorted_list(buf, sorted_base, sorted_cnt, stride)) {
                elems[w++] = el;
            }
        }
    }
    for (int32_t i = w; i < cnt; i++) elems[i] = NULL;
    *psize = w;
    plat_log("[v6ui] Era filter [%s] (ref): %d -> %d (v%s)",
             tag ? tag : "?", cnt, w, g_gx_version);
}

// 7a. MainChangePopupBehaviour.GetCharacterList() & MainCharacterThumbnailList.GetSortAndFilterResult()
typedef void* (*fn_cuc_get_list)(int32_t char_type, uint8_t is_order, void* exclude_arr, void* method);
typedef void* (*fn_lcl_by_rec)(void* self, uint8_t is_rec, void* method);
typedef void* (*fn_as_sort_filt)(void* list, void* data, void* method);
static fn_cuc_get_list p_cuc_get_list = NULL;
static fn_lcl_by_rec   p_mctl_by_rec = NULL;
static fn_lcl_by_rec   p_lcl_by_rec = NULL;
static fn_as_sort_filt p_as_sort_filt = NULL;
static size_t g_off_mcp_is_abyss = 0;
static size_t g_off_mcp_is_event = 0;
static size_t g_off_mctl_is_abyss = 0;

static void* hook_MainChangePopup_GetCharacterList(void* self, void* method) {
    (void)method;
    if (!p_cuc_get_list) return NULL;
    void* list = p_cuc_get_list(1, 1, NULL, NULL);
    if (!self || !list || !is_gx_page_active() || !g_gx_era_lock) return list;
    uint8_t is_ab = g_off_mcp_is_abyss ? *(uint8_t*)((uint8_t*)self + g_off_mcp_is_abyss) : 0;
    uint8_t is_ev = g_off_mcp_is_event ? *(uint8_t*)((uint8_t*)self + g_off_mcp_is_event) : 0;
    if (!is_ab && !is_ev && g_allowed_chars_cnt > 0) {
        filter_list_by_str_field(list, g_off_ca_char_id, (const char*)g_allowed_chars, g_allowed_chars_cnt, STR_CHAR_STRIDE, "main_popup");
    }
    return list;
}

static void* hook_MainCharacterThumbnailList_GetSortAndFilterResult(void* self, void* csf_data, void* method) {
    (void)method;
    if (!self || !p_mctl_by_rec || !p_as_sort_filt) return NULL;
    void* rec = p_mctl_by_rec(self, 1, NULL);
    void* non = p_mctl_by_rec(self, 0, NULL);
    void* r1 = p_as_sort_filt(rec, csf_data, NULL);
    void* r2 = p_as_sort_filt(non, csf_data, NULL);
    if (r1 && r2 && p_object_get_class) {
        void* lcls = p_object_get_class(r1);
        void* m_ar = lcls ? p_class_get_method_from_name(lcls, "AddRange", 1) : NULL;
        if (m_ar) invoke_1(m_ar, r1, r2);
    }
    uint8_t is_ab = g_off_mctl_is_abyss ? *(uint8_t*)((uint8_t*)self + g_off_mctl_is_abyss) : 0;
    if (r1 && !is_ab && is_gx_page_active() && g_gx_era_lock && g_allowed_chars_cnt > 0) {
        filter_list_by_str_field(r1, g_off_ca_char_id, (const char*)g_allowed_chars, g_allowed_chars_cnt, STR_CHAR_STRIDE, "main");
    }
    return r1;
}

// 7b. LinkCharacterList.GetSortAndFilterResult(CommonSortAndFilterData)
static size_t g_off_lcl_sort_type = 0;
static size_t g_off_csf_sort_list = 0;

static void* hook_LinkCharacterList_GetSortAndFilterResult(void* self, void* csf_data, void* method) {
    (void)method;
    if (!self || !p_lcl_by_rec || !p_as_sort_filt) return NULL;
    int32_t st = 4;
    if (csf_data && g_off_csf_sort_list) {
        void* sl = *(void**)((uint8_t*)csf_data + g_off_csf_sort_list);
        if (sl && p_object_get_class) {
            void* scls = p_object_get_class(sl);
            void* fi = scls ? p_class_get_field_from_name(scls, "_items") : NULL;
            void* fs = scls ? p_class_get_field_from_name(scls, "_size") : NULL;
            if (fi && fs) {
                int32_t cnt = *(int32_t*)((uint8_t*)sl + p_field_get_offset(fs));
                void* arr = *(void**)((uint8_t*)sl + p_field_get_offset(fi));
                if (arr && cnt > 0) st = *(int32_t*)((uint8_t*)arr + 32);
            }
        }
    }
    if (g_off_lcl_sort_type) *(int32_t*)((uint8_t*)self + g_off_lcl_sort_type) = st;

    void* rec = p_lcl_by_rec(self, 1, NULL);
    void* non = p_lcl_by_rec(self, 0, NULL);
    void* r1 = p_as_sort_filt(rec, csf_data, NULL);
    void* r2 = p_as_sort_filt(non, csf_data, NULL);
    if (r1 && r2 && p_object_get_class) {
        void* lcls = p_object_get_class(r1);
        void* m_ar = lcls ? p_class_get_method_from_name(lcls, "AddRange", 1) : NULL;
        if (m_ar) invoke_1(m_ar, r1, r2);
    }
    if (r1 && is_gx_page_active() && g_gx_era_lock && g_allowed_chars_cnt > 0) {
        filter_list_by_str_field(r1, g_off_ca_char_id, (const char*)g_allowed_chars, g_allowed_chars_cnt, STR_CHAR_STRIDE, "support");
    }
    return r1;
}

// 7c. Alter.UI.EquipmentChangePopupBehaviour.GetEquipmentAccessors() & GetAmuletAccessors()
typedef void* (*fn_eq_get_list)(void* main_cid, int32_t parts_type, void* method);
typedef void* (*fn_am_get_list)(int32_t am_type, void* method);
static fn_eq_get_list p_eq_get_list = NULL;
static fn_am_get_list p_am_get_list = NULL;
static size_t g_off_ecp_char_id = 0;
static size_t g_off_ecp_eq_type = 0;
static size_t g_off_ecp_am_type = 0;
static size_t g_off_ecp_fmax    = 0;
static size_t g_off_ecp_fcnt    = 0;

static int32_t list_get_size(void* list) {
    if (!list || !p_object_get_class) return 0;
    void* lcls = p_object_get_class(list);
    void* fs = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
    return fs ? *(int32_t*)((uint8_t*)list + p_field_get_offset(fs)) : 0;
}

static void* hook_EquipChangePopup_GetEquipmentAccessors(void* self, void* method) {
    (void)method;
    if (!self || !p_eq_get_list) return NULL;
    void* mcid = g_off_ecp_char_id ? *(void**)((uint8_t*)self + g_off_ecp_char_id) : NULL;
    int32_t pt = g_off_ecp_eq_type ? *(int32_t*)((uint8_t*)self + g_off_ecp_eq_type) : 0;
    void* list = p_eq_get_list(mcid, pt, NULL);
    if (list && is_gx_page_active() && g_gx_era_lock && g_allowed_equips_cnt > 0) {
        filter_list_by_str_field(list, g_off_eqa_eq_id, (const char*)g_allowed_equips, g_allowed_equips_cnt, STR_ITEM_STRIDE, "equip");
    }
    int32_t cnt = list_get_size(list);
    if (g_off_ecp_fmax) *(int32_t*)((uint8_t*)self + g_off_ecp_fmax) = cnt;
    if (g_off_ecp_fcnt) *(int32_t*)((uint8_t*)self + g_off_ecp_fcnt) = cnt;
    return list;
}

static void* hook_EquipChangePopup_GetAmuletAccessors(void* self, void* method) {
    (void)method;
    if (!self || !p_am_get_list) return NULL;
    int32_t at = g_off_ecp_am_type ? *(int32_t*)((uint8_t*)self + g_off_ecp_am_type) : 0;
    void* list = p_am_get_list(at, NULL);
    // NOTE: Must still filter when g_allowed_amulets_cnt == 0 (Rounds 1-3 had 0 amulets released!)
    if (list && is_gx_page_active() && g_gx_era_lock && g_gx_loaded) {
        filter_list_by_str_field(list, g_off_ama_am_id, (const char*)g_allowed_amulets, g_allowed_amulets_cnt, STR_ITEM_STRIDE, "amulet");
    }
    int32_t cnt = list_get_size(list);
    if (g_off_ecp_fmax) *(int32_t*)((uint8_t*)self + g_off_ecp_fmax) = cnt;
    if (g_off_ecp_fcnt) *(int32_t*)((uint8_t*)self + g_off_ecp_fcnt) = cnt;
    return list;
}

// ---- 7d. Complete 8-System Non-Destructive Guild Quest Ex Era Rollback Hooks ----
// Covers BOTH Guild Quest Ex formation UI and live BattleScene without mutating permanent player assets.

static void*  g_cls_guild_quest_master = NULL;
static size_t g_off_mr_quest_model = 0;
static size_t g_off_mr_book_attr_dict = 0;
static size_t g_off_qm_quest_type = 0;
static size_t g_off_gqm_guild_quest_type = 0;
static void*  g_cls_book_attr_val = NULL;
static void*  g_mi_book_attr_val_ctor = NULL;

static size_t g_off_uacs_dict = 0;
static size_t g_off_uamc_dict = 0;
static size_t g_off_uasc_dict = 0;
static size_t g_off_uaee_dict = 0;

static void*  g_cls_list_main_char = NULL;
static void*  g_mi_list_main_ctor = NULL;
static void*  g_mi_list_main_add = NULL;
static void*  g_cls_list_supp_char = NULL;
static void*  g_mi_list_supp_ctor = NULL;
static void*  g_mi_list_supp_add = NULL;
static void*  g_cls_list_enchant = NULL;
static void*  g_mi_list_enchant_ctor = NULL;
static void*  g_mi_list_enchant_add = NULL;
static void*  g_cls_list_engage_skill = NULL;
static void*  g_mi_list_engage_ctor = NULL;

// UserCharacterStatus & UserCharacterStatusList field offsets
static size_t g_off_ucs_hp = 0, g_off_ucs_patk = 0, g_off_ucs_pdef = 0;
static size_t g_off_ucs_matk = 0, g_off_ucs_mdef = 0, g_off_ucs_dex = 0;
static size_t g_off_ucsl_sub[9] = { 0 }; // tot, lvs, bls, tbv, tbp, mbp, fav, cls, tbs

// UserMainCharacter & UserSupportCharacter & UserEquipmentEnchantEffect field offsets
static size_t g_off_umc_cid = 0, g_off_umc_bp = 0, g_off_umc_lv = 0, g_off_umc_sc = 0;
static size_t g_off_umc_cl = 0, g_off_umc_eng = 0, g_off_umc_lock = 0, g_off_umc_new = 0;
static size_t g_off_usc_cid = 0, g_off_usc_link = 0, g_off_usc_bp = 0, g_off_usc_lv = 0;
static size_t g_off_usc_cl = 0, g_off_usc_new = 0, g_off_usc_addlink = 0;
static size_t g_off_uee_status_type = 0;

// ClassUp & Engage direct reflection helpers (zero trampoline required)
typedef void* (*fn_dsu_getter)(void* method);
typedef void* (*fn_cu_get_lvl_param)(void* ds, int32_t char_type, int32_t lv, int32_t soldier_type, void* method);
typedef void* (*fn_skill_get_acc)(void* skill_grp_id, int32_t lv, void* method);
typedef void* (*fn_eds_get_skills)(void* ds, void* char_id, void* method);
static fn_dsu_getter p_dsu_get_classup = NULL;
static fn_cu_get_lvl_param p_cu_get_lvl_param = NULL;
static fn_skill_get_acc p_skill_get_acc = NULL;
static size_t g_off_culpm_skill_grp_id = 0;
static fn_dsu_getter p_dsu_get_engage = NULL;
static fn_eds_get_skills p_eds_get_skills = NULL;
static fn_dsu_getter p_dsu_get_profile = NULL;
static size_t g_off_uapds_profile = 0;
static size_t g_off_upm_engaged_list = 0;

// Early BattleScene Guild Ex arming (BattleController.SetupModelRoot runs BEFORE ModelRoot.SetupPartyModel!)
static void*  g_cls_model_root = NULL;
static void*  g_cls_quest_cache = NULL;
static void*  g_mi_model_root_ctor2 = NULL;
static size_t g_off_bc_model_root = 0;
static void*  g_mi_core_get_cm = NULL;
static size_t g_off_cm_def_cache = 0;
static size_t g_off_qc_qtype = 0;
static size_t g_off_qc_qid = 0;
typedef void* (*fn_qds_get_quest)(void* ds, int32_t qtype, void* qid, void* method);
static fn_dsu_getter p_dsu_get_quest = NULL;
static fn_qds_get_quest p_qds_get_quest = NULL;

// Unified AmuletHelper.GetUserAmuletList era filter
static fn_dsu_getter p_dsu_get_amulet = NULL;
static size_t g_off_uaad_dict = 0;
static size_t g_off_ua_master_id = 0;
static void*  g_cls_dict_amulet = NULL;
static void*  g_mi_dict_amulet_ctor = NULL;
static void*  g_mi_dict_amulet_add = NULL;

// Adventure Movie double-scaling fix (prevents 20:9 AdjustScale + Utility.GetScreenRatio clipping burned-in TW/EN subtitles)
static void*  g_cls_adjust_scale = NULL;
static void*  g_mi_beh_set_enabled = NULL;
static void*  g_mi_asm_get_inst = NULL;
static void*  g_mi_asm_set_node = NULL;
static size_t g_off_abmd_kind = 0;
static size_t g_off_abmd_skip = 0;
static size_t g_off_abmd_coro = 0;
static void*  g_mi_abmd_play_coro = NULL;

static int is_gx_battle_active(void) {
    if (!g_in_gx_battle) return 0;
    if (g_gx_battle_ctrl_weak_gch && p_gch_get_target) {
        void* bc = p_gch_get_target(g_gx_battle_ctrl_weak_gch);
        if (!bc
            || (g_off_obj_cached_ptr && *(void**)((uint8_t*)bc + g_off_obj_cached_ptr) == NULL)
            || (g_off_bc_model_root && *(void**)((uint8_t*)bc + g_off_bc_model_root) == NULL)) {
            clear_gx_battle_state();
            return 0;
        }
    }
    if (g_gx_battle_weak_gch && p_gch_get_target && g_off_mr_quest_model) {
        void* mr = p_gch_get_target(g_gx_battle_weak_gch);
        if (!mr || *(void**)((uint8_t*)mr + g_off_mr_quest_model) == NULL) {
            clear_gx_battle_state();
            return 0;
        }
    }
    return 1;
}

static int is_gx_era_active(void) {
    return (is_gx_page_active() || is_gx_battle_active()) && g_gx_era_lock && g_gx_proj_cnt > 0;
}

static void* shallow_clone_il2cpp_obj(void* orig) {
    if (!orig || !p_object_get_class || !p_object_new || !p_cls_inst_size) return NULL;
    void* cls = p_object_get_class(orig);
    if (!cls) return NULL;
    int32_t isz = p_cls_inst_size(cls);
    if (isz <= (int32_t)(2 * sizeof(void*)) || isz > 4096) return NULL;
    void* cl = p_object_new(cls);
    if (!cl) return NULL;
    memcpy((uint8_t*)cl + 2 * sizeof(void*), (uint8_t*)orig + 2 * sizeof(void*), (size_t)isz - 2 * sizeof(void*));
    return cl;
}

static void* make_empty_obj(void* cls, void* ctor0) {
    if (!cls || !p_object_new) return NULL;
    void* obj = p_object_new(cls);
    if (obj && ctor0) invoke_0(ctor0, obj);
    return obj;
}

// Generic-safe O(1)/zero-AOT-stripping Dictionary<TKey, TValue> lookups via _entries/_count
typedef struct {
    void*   arr;
    int32_t cnt;
    int32_t esz;
    size_t  uoff_hc;
    size_t  uoff_key;
    size_t  uoff_val;
} DictEntriesView;

static int dict_open_entries(void* dict, DictEntriesView* out) {
    memset(out, 0, sizeof(*out));
    if (!dict || !p_object_get_class || !p_cls_get_elem_cls || !p_arr_elem_size) return 0;
    void* dcls = p_object_get_class(dict);
    void* f_ent = dcls ? p_class_get_field_from_name(dcls, "_entries") : NULL;
    void* f_cnt = dcls ? p_class_get_field_from_name(dcls, "_count") : NULL;
    if (!f_ent || !f_cnt) return 0;
    void* arr = *(void**)((uint8_t*)dict + p_field_get_offset(f_ent));
    int32_t cnt = *(int32_t*)((uint8_t*)dict + p_field_get_offset(f_cnt));
    if (!arr || cnt <= 0 || cnt > 65536) return 0;
    void* acls = p_object_get_class(arr);
    void* ecls = acls ? p_cls_get_elem_cls(acls) : NULL;
    if (!ecls) return 0;
    int32_t esz = p_arr_elem_size(acls);
    if (esz <= 0 && p_cls_arr_elem_size) esz = p_cls_arr_elem_size(ecls);
    void* f_hc  = p_class_get_field_from_name(ecls, "hashCode");
    void* f_key = p_class_get_field_from_name(ecls, "key");
    void* f_val = p_class_get_field_from_name(ecls, "value");
    if (esz <= 0 || !f_hc || !f_key || !f_val) return 0;
    size_t hdr = 2 * sizeof(void*);
    out->arr = arr;
    out->cnt = cnt;
    out->esz = esz;
    out->uoff_hc  = p_field_get_offset(f_hc)  >= hdr ? p_field_get_offset(f_hc)  - hdr : 0;
    out->uoff_key = p_field_get_offset(f_key) >= hdr ? p_field_get_offset(f_key) - hdr : 0;
    out->uoff_val = p_field_get_offset(f_val) >= hdr ? p_field_get_offset(f_val) - hdr : 0;
    return 1;
}

static void* dict_find_str(void* dict, void* key_str) {
    if (!dict || !key_str) return NULL;
    // Fast path: IL2CPP compiled ContainsKey + get_Item (O(1) hash lookup)
    if (p_object_get_class && p_runtime_invoke && p_obj_unbox) {
        void* dcls = p_object_get_class(dict);
        void* m_ck = dcls ? p_class_get_method_from_name(dcls, "ContainsKey", 1) : NULL;
        void* m_gi = dcls ? p_class_get_method_from_name(dcls, "get_Item", 1) : NULL;
        if (m_ck && m_gi) {
            void* boxed = invoke_1(m_ck, dict, key_str);
            if (!boxed || !*(uint8_t*)p_obj_unbox(boxed)) return NULL;
            return invoke_1(m_gi, dict, key_str);
        }
    }
    // Fallback: direct _entries scan (works even if ContainsKey was AOT-stripped)
    DictEntriesView dv;
    if (!dict_open_entries(dict, &dv)) return NULL;
    char want[64];
    hook_common_str_to_utf8(key_str, want, sizeof(want));
    uint8_t* data = (uint8_t*)dv.arr + 32;
    for (int32_t i = 0; i < dv.cnt; i++) {
        uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
        if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
        void* ks = *(void**)(slot + dv.uoff_key);
        if (!ks) continue;
        char cur[64];
        hook_common_str_to_utf8(ks, cur, sizeof(cur));
        if (strcmp(cur, want) == 0) return *(void**)(slot + dv.uoff_val);
    }
    return NULL;
}

static void* dict_find_i32(void* dict, int32_t key) {
    DictEntriesView dv;
    if (!dict_open_entries(dict, &dv)) return NULL;
    uint8_t* data = (uint8_t*)dv.arr + 32;
    for (int32_t i = 0; i < dv.cnt; i++) {
        uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
        if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
        if (*(int32_t*)(slot + dv.uoff_key) == key) return *(void**)(slot + dv.uoff_val);
    }
    return NULL;
}

static void* dict_find_i64(void* dict, int64_t key) {
    DictEntriesView dv;
    if (!dict_open_entries(dict, &dv)) return NULL;
    uint8_t* data = (uint8_t*)dv.arr + 32;
    for (int32_t i = 0; i < dv.cnt; i++) {
        uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
        if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
        if (*(int64_t*)(slot + dv.uoff_key) == key) return *(void**)(slot + dv.uoff_val);
    }
    return NULL;
}

static int is_qm_guild_quest_ex(void* qm) {
    if (!qm || !g_off_qm_quest_type || !g_off_gqm_guild_quest_type) return 0;
    if (*(int32_t*)((uint8_t*)qm + g_off_qm_quest_type) != 9) return 0;
    if (!p_object_get_class || !g_cls_guild_quest_master || p_object_get_class(qm) != g_cls_guild_quest_master) return 0;
    return *(int32_t*)((uint8_t*)qm + g_off_gqm_guild_quest_type) == 2;
}

static int detect_pending_gx_battle_from_cache(void) {
    if (!g_mi_core_get_cm || !g_off_cm_def_cache || !g_cls_quest_cache || !g_off_qc_qtype || !g_off_qc_qid || !p_dsu_get_quest || !p_qds_get_quest) {
        return 0;
    }
    void* cm = invoke_0(g_mi_core_get_cm, NULL);
    if (!cm) return 0;
    void* def_cache = *(void**)((uint8_t*)cm + g_off_cm_def_cache);
    if (!def_cache || !p_object_get_class) return 0;
    void* ccls = p_object_get_class(def_cache);
    void* f_dict = ccls ? p_class_get_field_from_name(ccls, "_caches") : NULL;
    if (!f_dict) return 0;
    void* dict = *(void**)((uint8_t*)def_cache + p_field_get_offset(f_dict));
    // Cache<CacheKey>._caches is Dictionary<string, object>; match QuestCache by exact runtime class.
    void* qc = NULL;
    DictEntriesView dv;
    if (dict_open_entries(dict, &dv)) {
        uint8_t* data = (uint8_t*)dv.arr + 32;
        for (int32_t i = 0; i < dv.cnt; i++) {
            uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
            if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
            void* val = *(void**)(slot + dv.uoff_val);
            if (val && p_object_get_class(val) == g_cls_quest_cache) {
                qc = val;
                break;
            }
        }
    }
    if (!qc) return 0;
    int32_t qtype = *(int32_t*)((uint8_t*)qc + g_off_qc_qtype);
    if (qtype != 9) return 0;
    void* qid = *(void**)((uint8_t*)qc + g_off_qc_qid);
    if (!qid) return 0;
    void* qds = p_dsu_get_quest(NULL);
    if (!qds) return 0;
    void* qm = p_qds_get_quest(qds, qtype, qid, NULL);
    return is_qm_guild_quest_ex(qm);
}

// 1a. BattleScene.BattleController.SetupModelRoot() — arms g_in_gx_battle BEFORE ModelRoot.SetupPartyModel() builds units!
static void hook_BattleController_SetupModelRoot(void* self, void* method) {
    (void)method;
    hook_common_on_battle_setup();
    clear_gx_battle_state();
    int is_gx = detect_pending_gx_battle_from_cache();
    if (is_gx) {
        g_in_gx_battle = 1;
        if (g_gx_proj_cnt == 0 || g_gx_proj_sched_id != g_gx_schedule_id) {
            sync_gx_era_projection();
        }
        plat_log("[v6ui] Armed Guild Quest Ex battle era BEFORE ModelRoot..ctor (sched=%d v%s era_lock=%d Lv%d)",
                 g_gx_schedule_id, g_gx_version, g_gx_era_lock, g_gx_max_char_lv);
    }
    if (!self || !g_cls_model_root || !g_mi_model_root_ctor2 || !p_object_new || !p_runtime_invoke) return;
    void* mr = p_object_new(g_cls_model_root);
    if (!mr) return;
    void* params[2] = { NULL, NULL };
    void* exc = NULL;
    p_runtime_invoke(g_mi_model_root_ctor2, mr, params, &exc);
    if (exc) plat_log("[v6ui] WARN ModelRoot..ctor exc=%p", exc);
    if (g_off_bc_model_root) {
        *(void**)((uint8_t*)self + g_off_bc_model_root) = mr;
    }
    if (g_in_gx_battle && p_gch_new_weak) {
        if (g_gx_battle_weak_gch && p_gch_free) {
            p_gch_free(g_gx_battle_weak_gch);
            g_gx_battle_weak_gch = 0;
        }
        if (g_gx_battle_ctrl_weak_gch && p_gch_free) {
            p_gch_free(g_gx_battle_ctrl_weak_gch);
            g_gx_battle_ctrl_weak_gch = 0;
        }
        g_gx_battle_weak_gch = p_gch_new_weak(mr, 0);
        g_gx_battle_ctrl_weak_gch = p_gch_new_weak(self, 0);
    }
}

// 1b. BattleScene.Model.ModelRoot.JudgeGuildQuestEx() — belt-and-suspenders lifecycle sync
static uint8_t hook_ModelRoot_JudgeGuildQuestEx(void* self, void* method) {
    (void)method;
    uint8_t is_gx = 0;
    if (self && g_off_mr_quest_model) {
        void* qm = *(void**)((uint8_t*)self + g_off_mr_quest_model);
        is_gx = is_qm_guild_quest_ex(qm) ? 1 : 0;
    }
    if (is_gx) {
        if (!g_in_gx_battle) {
            clear_gx_battle_state();
            g_in_gx_battle = 1;
            if (g_gx_proj_cnt == 0 || g_gx_proj_sched_id != g_gx_schedule_id) {
                sync_gx_era_projection();
            }
            plat_log("[v6ui] Entered Guild Quest Ex battle (sched=%d v%s era_lock=%d Lv%d)",
                     g_gx_schedule_id, g_gx_version, g_gx_era_lock, g_gx_max_char_lv);
        }
        if (p_gch_new_weak) {
            void* cur_mr = (g_gx_battle_weak_gch && p_gch_get_target) ? p_gch_get_target(g_gx_battle_weak_gch) : NULL;
            if (cur_mr != self) {
                if (g_gx_battle_weak_gch && p_gch_free) p_gch_free(g_gx_battle_weak_gch);
                g_gx_battle_weak_gch = p_gch_new_weak(self, 0);
            }
        }
    } else if (g_in_gx_battle) {
        clear_gx_battle_state();
    }
    return is_gx;
}

// 1c. Domains.User.Amulet.HelperMethod.AmuletHelper.GetUserAmuletList() — unified era amulet filter across all popups
static void* hook_AmuletHelper_GetUserAmuletList(void* method) {
    (void)method;
    if (!p_dsu_get_amulet || !g_off_uaad_dict) return NULL;
    void* ds = p_dsu_get_amulet(NULL);
    if (!ds) return NULL;
    void* orig = *(void**)((uint8_t*)ds + g_off_uaad_dict);
    if (!orig || !is_gx_era_active() || !g_cls_dict_amulet || !g_mi_dict_amulet_ctor || !g_mi_dict_amulet_add || !g_off_ua_master_id) {
        return orig;
    }
    if (g_cached_amulet_filt && g_cached_amulet_orig == orig && g_cached_amulet_sched == g_gx_proj_sched_id) {
        return g_cached_amulet_filt;
    }
    void* filt = make_empty_obj(g_cls_dict_amulet, g_mi_dict_amulet_ctor);
    if (!filt) return orig;
    if (g_allowed_amulets_cnt > 0) {
        DictEntriesView dv;
        if (dict_open_entries(orig, &dv)) {
            uint8_t* data = (uint8_t*)dv.arr + 32;
            for (int32_t i = 0; i < dv.cnt; i++) {
                uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
                if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
                int64_t key = *(int64_t*)(slot + dv.uoff_key);
                void* val = *(void**)(slot + dv.uoff_val);
                if (!val) continue;
                void* mid_s = *(void**)((uint8_t*)val + g_off_ua_master_id);
                if (!mid_s) continue;
                char mid[STR_ITEM_STRIDE];
                hook_common_str_to_utf8(mid_s, mid, sizeof(mid));
                if (is_in_sorted_list(mid, (const char*)g_allowed_amulets, g_allowed_amulets_cnt, STR_ITEM_STRIDE)) {
                    void* params[2] = { &key, val };
                    void* exc = NULL;
                    p_runtime_invoke(g_mi_dict_amulet_add, filt, params, &exc);
                }
            }
        }
    }
    gx_pin_obj(filt);
    g_cached_amulet_orig = orig;
    g_cached_amulet_filt = filt;
    g_cached_amulet_sched = g_gx_proj_sched_id;
    return filt;
}

// 1d. Common.AdvBehaviourMovieDelegate.{SetMoviePlayNode,PlayMovie} — fix 20:9 double-scaling that cropped burned-in TW/EN subtitles
static void hook_AdvBehaviourMovieDelegate_SetMoviePlayNode(void* self, void* node, void* method) {
    (void)self; (void)method;
    if (node && p_class_get_type && p_type_get_object && p_runtime_invoke) {
        if (g_cls_adjust_scale && g_mi_go_getcomp && g_mi_beh_set_enabled) {
            void* ty = p_type_get_object(p_class_get_type(g_cls_adjust_scale));
            void* adj = ty ? invoke_1(g_mi_go_getcomp, node, ty) : NULL;
            if (adj) {
                uint8_t en = 0;
                void* params[1] = { &en };
                void* exc = NULL;
                p_runtime_invoke(g_mi_beh_set_enabled, adj, params, &exc);
            }
        }
        if (g_cls_recttransform && g_mi_go_getcomp && p_rt_set_sdelta) {
            void* rty = p_type_get_object(p_class_get_type(g_cls_recttransform));
            void* rt = rty ? invoke_1(g_mi_go_getcomp, node, rty) : NULL;
            if (rt) {
                Vec2 sz = { 1280.0f, 720.0f };
                p_rt_set_sdelta(rt, &sz, NULL);
            }
        }
        if (g_mi_go_get_tr && p_tr_set_scale) {
            void* tr = invoke_0(g_mi_go_get_tr, node);
            if (tr) {
                Vec3 sc = { 1.0f, 1.0f, 1.0f };
                p_tr_set_scale(tr, &sc, NULL);
            }
        }
        plat_log("[v6ui] Normalized Adventure MoviePlayNode to 1280x720 (AdjustScale disabled, subtitle-safe)");
    }
    if (g_mi_asm_get_inst && g_mi_asm_set_node) {
        void* inst = invoke_0(g_mi_asm_get_inst, NULL);
        if (inst) invoke_1(g_mi_asm_set_node, inst, node);
    }
}

static void hook_AdvBehaviourMovieDelegate_PlayMovie(void* self, void* asset_bundle, int32_t adv_movie_kind, void* method) {
    (void)method;
    if (!self) return;
    if (g_off_abmd_kind) *(int32_t*)((uint8_t*)self + g_off_abmd_kind) = adv_movie_kind;
    if (g_off_abmd_skip) *(uint8_t*)((uint8_t*)self + g_off_abmd_skip) = (adv_movie_kind == 2) ? 1 : 0;
    if (!g_mi_abmd_play_coro || !g_off_abmd_coro || !p_runtime_invoke) return;
    uint8_t loop_flag = (adv_movie_kind == 1) ? 1 : 0;
    float ratio = 1.0f; // Avoid double-scaling (original Utility.GetScreenRatio() pushed burned-in subtitles off 20:9 screens)
    void* cparams[3] = { asset_bundle, &loop_flag, &ratio };
    void* exc = NULL;
    void* coro = p_runtime_invoke(g_mi_abmd_play_coro, self, cparams, &exc);
    if (exc || !coro) return;
    void* del = *(void**)((uint8_t*)self + g_off_abmd_coro);
    if (del && p_object_get_class) {
        void* dcls = p_object_get_class(del);
        void* m_inv = dcls ? p_class_get_method_from_name(dcls, "Invoke", 1) : NULL;
        if (m_inv) invoke_1(m_inv, del, coro);
    }
}

// 2. BattleScene.Model.ModelRoot.GetBookTotalClassAttributeEffectRate(PartyType) — disables <v1.42.0 class-attr book
static void* hook_ModelRoot_GetBookTotalClassAttributeEffectRate(void* self, int32_t party_type, void* method) {
    (void)method;
    if (is_gx_era_active() && !g_gx_allow_mb_class_attr) {
        return make_empty_obj(g_cls_book_attr_val, g_mi_book_attr_val_ctor);
    }
    if (self && g_off_mr_book_attr_dict) {
        void* dict = *(void**)((uint8_t*)self + g_off_mr_book_attr_dict);
        void* hit = dict_find_i32(dict, party_type);
        if (hit) return hit;
    }
    return make_empty_obj(g_cls_book_attr_val, g_mi_book_attr_val_ctor);
}

// 3. UserAssetCharacterStatusDataStore.GetUserCharacterStatusListByCharacterId(string)
static void write_ucs_vec(void* ucs, const int v[6]) {
    if (!ucs) return;
    if (g_off_ucs_hp)   *(int32_t*)((uint8_t*)ucs + g_off_ucs_hp)   = v[0];
    if (g_off_ucs_patk) *(int32_t*)((uint8_t*)ucs + g_off_ucs_patk) = v[1];
    if (g_off_ucs_pdef) *(int32_t*)((uint8_t*)ucs + g_off_ucs_pdef) = v[2];
    if (g_off_ucs_matk) *(int32_t*)((uint8_t*)ucs + g_off_ucs_matk) = v[3];
    if (g_off_ucs_mdef) *(int32_t*)((uint8_t*)ucs + g_off_ucs_mdef) = v[4];
    if (g_off_ucs_dex)  *(int32_t*)((uint8_t*)ucs + g_off_ucs_dex)  = v[5];
}

static void* get_or_make_era_status_clone(void* orig, const char* cid) {
    if (!orig) return NULL;
    GxCharProj* cp = find_gx_proj(cid);
    if (!cp) return orig;
    if (cp->cached_status_clone && cp->cached_status_orig == orig) {
        return cp->cached_status_clone;
    }
    void* cl = shallow_clone_il2cpp_obj(orig);
    if (!cl) return orig;
    const int* vecs[9] = { cp->tot, cp->lvs, cp->bls, cp->tbv, cp->tbp, cp->mbp, cp->fav, cp->cls, cp->tbs };
    for (int i = 0; i < 9; i++) {
        if (!g_off_ucsl_sub[i]) continue;
        void* sub_orig = *(void**)((uint8_t*)orig + g_off_ucsl_sub[i]);
        if (!sub_orig) continue;
        void* sub_cl = shallow_clone_il2cpp_obj(sub_orig);
        if (sub_cl) {
            write_ucs_vec(sub_cl, vecs[i]);
            *(void**)((uint8_t*)cl + g_off_ucsl_sub[i]) = sub_cl;
        }
    }
    gx_pin_obj(cl);
    cp->cached_status_orig = orig;
    cp->cached_status_clone = cl;
    return cl;
}

static void* hook_UACS_GetStatusListByCharId(void* self, void* char_id, void* method) {
    (void)method;
    if (!self || !char_id || !g_off_uacs_dict) return NULL;
    void* dict = *(void**)((uint8_t*)self + g_off_uacs_dict);
    void* orig = dict_find_str(dict, char_id);
    if (!orig || !is_gx_era_active()) return orig;
    char cid[STR_CHAR_STRIDE];
    hook_common_str_to_utf8(char_id, cid, sizeof(cid));
    return get_or_make_era_status_clone(orig, cid);
}

// 4. UserAssetMainCharacterDataStore.GetUserMainCharacter(string) & GetUserMainCharacterList()
static void* get_or_make_era_main_clone(void* orig, const char* cid) {
    if (!orig) return NULL;
    GxCharProj* cp = find_gx_proj(cid);
    if (!cp || !cp->is_main) return orig;
    if (cp->cached_char_clone && cp->cached_char_orig == orig) {
        // Keep mutable UI flags synced with live asset
        if (g_off_umc_lock) *(uint8_t*)((uint8_t*)cp->cached_char_clone + g_off_umc_lock) = *(uint8_t*)((uint8_t*)orig + g_off_umc_lock);
        if (g_off_umc_new)  *(uint8_t*)((uint8_t*)cp->cached_char_clone + g_off_umc_new)  = *(uint8_t*)((uint8_t*)orig + g_off_umc_new);
        return cp->cached_char_clone;
    }
    void* cl = shallow_clone_il2cpp_obj(orig);
    if (!cl) return orig;
    if (g_off_umc_lv)  *(int32_t*)((uint8_t*)cl + g_off_umc_lv)  = cp->lv;
    if (g_off_umc_cl)  *(int32_t*)((uint8_t*)cl + g_off_umc_cl)  = cp->cl;
    if (g_off_umc_sc)  *(int32_t*)((uint8_t*)cl + g_off_umc_sc)  = cp->sc;
    if (g_off_umc_eng) *(uint8_t*)((uint8_t*)cl + g_off_umc_eng) = (uint8_t)(cp->en ? 1 : 0);
    if (g_off_umc_bp)  *(int32_t*)((uint8_t*)cl + g_off_umc_bp)  = cp->bp;
    gx_pin_obj(cl);
    cp->cached_char_orig = orig;
    cp->cached_char_clone = cl;
    return cl;
}

static void* hook_UAMC_GetUserMainCharacter(void* self, void* char_id, void* method) {
    (void)method;
    if (!self || !char_id || !g_off_uamc_dict) return NULL;
    void* dict = *(void**)((uint8_t*)self + g_off_uamc_dict);
    void* orig = dict_find_str(dict, char_id);
    if (!orig || !is_gx_era_active()) return orig;
    char cid[STR_CHAR_STRIDE];
    hook_common_str_to_utf8(char_id, cid, sizeof(cid));
    return get_or_make_era_main_clone(orig, cid);
}

static void* hook_UAMC_GetUserMainCharacterList(void* self, void* method) {
    (void)method;
    void* list = make_empty_obj(g_cls_list_main_char, g_mi_list_main_ctor);
    if (!self || !list || !g_off_uamc_dict || !g_mi_list_main_add) return list;
    void* dict = *(void**)((uint8_t*)self + g_off_uamc_dict);
    DictEntriesView dv;
    if (!dict_open_entries(dict, &dv)) return list;
    int era_on = is_gx_era_active();
    uint8_t* data = (uint8_t*)dv.arr + 32;
    for (int32_t i = 0; i < dv.cnt; i++) {
        uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
        if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
        void* val = *(void**)(slot + dv.uoff_val);
        if (!val) continue;
        if (era_on) {
            void* ks = *(void**)(slot + dv.uoff_key);
            if (ks) {
                char cid[STR_CHAR_STRIDE];
                hook_common_str_to_utf8(ks, cid, sizeof(cid));
                val = get_or_make_era_main_clone(val, cid);
            }
        }
        invoke_1(g_mi_list_main_add, list, val);
    }
    return list;
}

// 5. UserAssetSupportCharacterDataStore.GetUserSupportCharacter(string) & GetUserSupportCharacterList()
static void* get_or_make_era_supp_clone(void* orig, const char* cid) {
    if (!orig) return NULL;
    GxCharProj* cp = find_gx_proj(cid);
    if (!cp || cp->is_main) return orig;
    if (cp->cached_char_clone && cp->cached_char_orig == orig) {
        if (g_off_usc_link) *(void**)((uint8_t*)cp->cached_char_clone + g_off_usc_link) = *(void**)((uint8_t*)orig + g_off_usc_link);
        if (g_off_usc_new)  *(uint8_t*)((uint8_t*)cp->cached_char_clone + g_off_usc_new) = *(uint8_t*)((uint8_t*)orig + g_off_usc_new);
        return cp->cached_char_clone;
    }
    void* cl = shallow_clone_il2cpp_obj(orig);
    if (!cl) return orig;
    if (g_off_usc_lv) *(int32_t*)((uint8_t*)cl + g_off_usc_lv) = cp->lv;
    if (g_off_usc_cl) *(int32_t*)((uint8_t*)cl + g_off_usc_cl) = cp->cl;
    if (g_off_usc_bp) *(int32_t*)((uint8_t*)cl + g_off_usc_bp) = cp->bp;
    if (!cp->al && g_off_usc_addlink) {
        void* orig_al = *(void**)((uint8_t*)orig + g_off_usc_addlink);
        if (orig_al && p_object_get_class) {
            void* al_cls = p_object_get_class(orig_al);
            void* al_ctor = al_cls ? p_class_get_method_from_name(al_cls, ".ctor", 0) : NULL;
            void* empty_al = make_empty_obj(al_cls, al_ctor);
            if (empty_al) *(void**)((uint8_t*)cl + g_off_usc_addlink) = empty_al;
        }
    }
    gx_pin_obj(cl);
    cp->cached_char_orig = orig;
    cp->cached_char_clone = cl;
    return cl;
}

static void* hook_UASC_GetUserSupportCharacter(void* self, void* char_id, void* method) {
    (void)method;
    if (!self || !char_id || !g_off_uasc_dict) return NULL;
    void* dict = *(void**)((uint8_t*)self + g_off_uasc_dict);
    void* orig = dict_find_str(dict, char_id);
    if (!orig || !is_gx_era_active()) return orig;
    char cid[STR_CHAR_STRIDE];
    hook_common_str_to_utf8(char_id, cid, sizeof(cid));
    return get_or_make_era_supp_clone(orig, cid);
}

static void* hook_UASC_GetUserSupportCharacterList(void* self, void* method) {
    (void)method;
    void* list = make_empty_obj(g_cls_list_supp_char, g_mi_list_supp_ctor);
    if (!self || !list || !g_off_uasc_dict || !g_mi_list_supp_add) return list;
    void* dict = *(void**)((uint8_t*)self + g_off_uasc_dict);
    DictEntriesView dv;
    if (!dict_open_entries(dict, &dv)) return list;
    int era_on = is_gx_era_active();
    uint8_t* data = (uint8_t*)dv.arr + 32;
    for (int32_t i = 0; i < dv.cnt; i++) {
        uint8_t* slot = data + (size_t)i * (size_t)dv.esz;
        if (*(int32_t*)(slot + dv.uoff_hc) < 0) continue;
        void* val = *(void**)(slot + dv.uoff_val);
        if (!val) continue;
        if (era_on) {
            void* ks = *(void**)(slot + dv.uoff_key);
            if (ks) {
                char cid[STR_CHAR_STRIDE];
                hook_common_str_to_utf8(ks, cid, sizeof(cid));
                val = get_or_make_era_supp_clone(val, cid);
            }
        }
        invoke_1(g_mi_list_supp_add, list, val);
    }
    return list;
}

// 6. ClassUpUseCase.GetMasterClassCharacteristic(int32 charType, int32 level, int32 soldierType)
static void* hook_ClassUpUseCase_GetMasterClassCharacteristic(int32_t char_type, int32_t level, int32_t soldier_type, void* method) {
    (void)method;
    if (is_gx_era_active() && soldier_type >= 1 && soldier_type <= 8) {
        int cap = g_gx_class_caps[soldier_type];
        if (level > cap) level = cap;
    }
    if (level <= 0 || !p_dsu_get_classup || !p_cu_get_lvl_param || !p_skill_get_acc || !g_off_culpm_skill_grp_id) {
        return NULL;
    }
    void* ds = p_dsu_get_classup(NULL);
    if (!ds) return NULL;
    void* model = p_cu_get_lvl_param(ds, char_type, level, soldier_type, NULL);
    if (!model) return NULL;
    void* sg_id = *(void**)((uint8_t*)model + g_off_culpm_skill_grp_id);
    if (!sg_id) return NULL;
    return p_skill_get_acc(sg_id, 1, NULL);
}

// 7. EngageUseCase.IsEngageCompleteCharacter(string) & GetSkillList(string)
static uint8_t hook_EngageUseCase_IsEngageCompleteCharacter(void* char_id, void* method) {
    (void)method;
    if (!char_id) return 0;
    char cid[STR_CHAR_STRIDE];
    hook_common_str_to_utf8(char_id, cid, sizeof(cid));
    if (cid[0] == '\0') return 0;
    if (is_gx_era_active()) {
        if (!is_in_sorted_list(cid, (const char*)g_allowed_engages, g_allowed_engages_cnt, STR_CHAR_STRIDE)) {
            return 0;
        }
    }
    if (!p_dsu_get_profile || !g_off_uapds_profile || !g_off_upm_engaged_list) return 0;
    void* pds = p_dsu_get_profile(NULL);
    if (!pds) return 0;
    void* prof = *(void**)((uint8_t*)pds + g_off_uapds_profile);
    if (!prof) return 0;
    void* list = *(void**)((uint8_t*)prof + g_off_upm_engaged_list);
    if (!list || !p_object_get_class) return 0;
    void* lcls = p_object_get_class(list);
    void* fi = lcls ? p_class_get_field_from_name(lcls, "_items") : NULL;
    void* fs = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
    if (!fi || !fs) return 0;
    void* arr = *(void**)((uint8_t*)list + p_field_get_offset(fi));
    int32_t cnt = *(int32_t*)((uint8_t*)list + p_field_get_offset(fs));
    if (!arr || cnt <= 0 || cnt > 2048) return 0;
    void** elems = (void**)((uint8_t*)arr + 32);
    for (int32_t i = 0; i < cnt; i++) {
        if (!elems[i]) continue;
        char cur[STR_CHAR_STRIDE];
        hook_common_str_to_utf8(elems[i], cur, sizeof(cur));
        if (strcmp(cur, cid) == 0) return 1;
    }
    return 0;
}

static void* hook_EngageUseCase_GetSkillList(void* char_id, void* method) {
    (void)method;
    if (char_id && is_gx_era_active()) {
        char cid[STR_CHAR_STRIDE];
        hook_common_str_to_utf8(char_id, cid, sizeof(cid));
        if (!is_in_sorted_list(cid, (const char*)g_allowed_engages, g_allowed_engages_cnt, STR_CHAR_STRIDE)) {
            return make_empty_obj(g_cls_list_engage_skill, g_mi_list_engage_ctor);
        }
    }
    if (p_dsu_get_engage && p_eds_get_skills) {
        void* ds = p_dsu_get_engage(NULL);
        if (ds) {
            void* res = p_eds_get_skills(ds, char_id, NULL);
            if (res) return res;
        }
    }
    return make_empty_obj(g_cls_list_engage_skill, g_mi_list_engage_ctor);
}

// 8. UserAssetEquipmentEnchantEffectDataStore.GetEquipmentEnchantEffectListByUserEquipmentId(int64)
static void* hook_UAEE_GetEnchantListByEquipId(void* self, int64_t user_equip_id, void* method) {
    (void)method;
    void* orig = NULL;
    if (self && g_off_uaee_dict) {
        void* dict = *(void**)((uint8_t*)self + g_off_uaee_dict);
        orig = dict_find_i64(dict, user_equip_id);
    }
    if (!orig) return make_empty_obj(g_cls_list_enchant, g_mi_list_enchant_ctor);
    if (!is_gx_era_active() || g_gx_allow_super_enchant || !g_off_uee_status_type || !g_mi_list_enchant_add) {
        return orig;
    }
    void* lcls = p_object_get_class ? p_object_get_class(orig) : NULL;
    void* fi = lcls ? p_class_get_field_from_name(lcls, "_items") : NULL;
    void* fs = lcls ? p_class_get_field_from_name(lcls, "_size") : NULL;
    if (!fi || !fs) return orig;
    void* arr = *(void**)((uint8_t*)orig + p_field_get_offset(fi));
    int32_t cnt = *(int32_t*)((uint8_t*)orig + p_field_get_offset(fs));
    if (!arr || cnt <= 0 || cnt > 64) return orig;

    // Fast check: if no Super Enchant stat (>= 13), return orig directly with zero allocation
    void** elems = (void**)((uint8_t*)arr + 32);
    int has_super = 0;
    for (int32_t i = 0; i < cnt; i++) {
        if (elems[i] && *(int32_t*)((uint8_t*)elems[i] + g_off_uee_status_type) >= 13) {
            has_super = 1;
            break;
        }
    }
    if (!has_super) return orig;

    void* out = make_empty_obj(g_cls_list_enchant, g_mi_list_enchant_ctor);
    if (!out) return orig;
    for (int32_t i = 0; i < cnt; i++) {
        if (elems[i] && *(int32_t*)((uint8_t*)elems[i] + g_off_uee_status_type) < 13) {
            invoke_1(g_mi_list_enchant_add, out, elems[i]);
        }
    }
    return out;
}

// ---- 8. Active Event Switcher (All 125 Events + Eve_Slot_001) ----

static void* g_cur_ev_beh = NULL;
static void* g_ev_tpl = NULL;
static void* g_ev_root_tr = NULL;
static void* g_ev_panel_go = NULL;
static void* g_ev_panel_rt = NULL;
static int   g_ev_modal_built = 0;
static void* g_ev_btn_toggle = NULL;
static void* g_ev_btn_cats[6] = { NULL };
static void* g_ev_btn_rows[10] = { NULL };
static void* g_ev_btn_prev = NULL;
static void* g_ev_btn_page_info = NULL;
static void* g_ev_btn_next = NULL;
static void* g_ev_btn_close = NULL;
static int   g_ev_cat = 0; // 0=All, 1=Story, 2=Collab, 3=Wandering, 4=Ruins(pat2), 5=Slot(pat3)
static int   g_ev_page = 0;
static int   g_ev_filtered[MAX_EVENTS];
static int   g_ev_filtered_cnt = 0;

static size_t g_off_ev_master = 0;
static size_t g_off_ev_rule_btn = 0;
static size_t g_off_ev_forge_info_btn = 0;
static size_t g_off_ev_plate_grp = 0;
static size_t g_off_ev_btn_grp = 0;
static size_t g_off_ev_artc = 0;
static size_t g_off_ev_btns[14] = { 0 };
static int    g_off_ev_btns_cnt = 0;
static size_t g_off_emm_bgm = 0;
static size_t g_off_emm_qg_id = 0;
static size_t g_off_emm_ev_id = 0;
static void*  g_mi_ev_setup = NULL;
static void*  g_mi_ev_dispbg = NULL;
static void*  g_mi_core_get_adx = NULL;
static void*  g_mi_adx_play_bgm = NULL;
static void*  g_mi_artc_dispose = NULL;

// Active Event vs Re-Event context separation (fixes 18 EventDataStore.IsReEvent callers)
static volatile int g_ev_ctx_active = 0;
static char g_active_ev_qg_id[96] = "";
static void*  g_cls_ev_top = NULL;
static void*  g_cls_re_ev_top = NULL;
static void*  g_cls_re_ev_idx_onloaded = NULL;
static size_t g_off_re_idx_this = 0;
static size_t g_off_re_ev_master = 0;
typedef void* (*fn_eds_get_str1)(void* self, void* str_arg, void* method);
static fn_eds_get_str1 p_eds_get_by_qg = NULL;
static fn_eds_get_str1 p_eds_get_re_model = NULL;

static int event_matches_cat(const EvItemInfo* ei, int cat) {
    if (cat == 0) return 1;
    if (cat == 4) return ei->pattern == 2;
    if (cat == 5) return ei->pattern == 3;
    int is_collab = (strstr(ei->name, "\xE3\x82\xB3\xE3\x83\xA9\xE3\x83\x9C") != NULL ||
                     strstr(ei->name, "\xE5\x90\x88\xE4\xBD\x9C") != NULL ||
                     strstr(ei->name, "\xE8\x81\xAF\xE5\x8B\x95") != NULL ||
                     strstr(ei->name, "Collab") != NULL ||
                     strcmp(ei->event_id, "Eve_Story_017") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_044") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_051") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_063") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_070") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_082") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_100") == 0);
    int is_wander = (strcmp(ei->event_id, "Eve_Story_030") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_032") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_034") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_036") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_038") == 0 ||
                     strcmp(ei->event_id, "Eve_Story_039") == 0);
    if (cat == 2) return is_collab;
    if (cat == 3) return is_wander;
    if (cat == 1) return (ei->pattern == 1 || ei->pattern == 4 || ei->pattern == 5 || ei->pattern == 6) && !is_collab && !is_wander;
    return 1;
}

static void rebuild_ev_filtered(void) {
    g_ev_filtered_cnt = 0;
    // Show newest first
    for (int i = g_event_count - 1; i >= 0; i--) {
        if (event_matches_cat(&g_events[i], g_ev_cat)) {
            g_ev_filtered[g_ev_filtered_cnt++] = i;
        }
    }
}

static void refresh_ev_ui_labels(void) {
    rebuild_ev_filtered();
    char buf[192];
    if (g_ev_btn_toggle) {
        if (is_en_lang()) snprintf(buf, sizeof(buf), "Switch Event (%d) \xE2\x96\xBC", g_event_count);
        else if (is_tw_lang()) snprintf(buf, sizeof(buf), "\xE6\xB4\xBB\xE5\x8B\x95\xE5\x88\x87\xE6\x8F\x9B (%d) \xE2\x96\xBC", g_event_count);
        else snprintf(buf, sizeof(buf), "\xE3\x82\xA4\xE3\x83\x99\xE3\x83\xB3\xE3\x83\x88\xE5\x88\x87\xE6\x9B\xBF (%d) \xE2\x96\xBC", g_event_count);
        set_btn_label(g_ev_btn_toggle, buf);
    }
    const char* cats_en[6] = { "All", "Story", "Collab", "Wander", "Ruins", "Slot" };
    const char* cats_tw[6] = { "\xE5\x85\xA8\xE9\x83\xA8", "\xE5\x8A\x87\xE6\x83\x85", "\xE8\x81\xAF\xE5\x8B\x95", "\xE6\x94\xBE\xE6\xB5\xAA\xE8\xA8\x98", "\xE5\xA4\xAA\xE5\x8F\xA4\xE9\x81\xBA\xE8\xB7\xA1", "\xE6\x8B\x89\xE9\x9C\xB8" };
    const char* cats_ja[6] = { "\xE5\x85\xA8\xE3\x81\xA6", "\xE3\x82\xB9\xE3\x83\x88\xE3\x83\xBC\xE3\x83\xAA\xE3\x83\xBC", "\xE3\x82\xB3\xE3\x83\xA9\xE3\x83\x9C", "\xE6\x94\xBE\xE6\xB5\xAA\xE8\xA8\x98", "\xE5\xA4\xAA\xE5\x8F\xA4\xE9\x81\xBA\xE8\xB7\xA1", "\xE3\x82\x8C\xE3\x81\x98\xE3\x81\x87\xE3\x82\xB9\xE3\x83\xAD" };
    const char** cats = is_en_lang() ? cats_en : (is_tw_lang() ? cats_tw : cats_ja);
    for (int c = 0; c < 6; c++) {
        if (!g_ev_btn_cats[c]) continue;
        snprintf(buf, sizeof(buf), "%s%s", (c == g_ev_cat) ? "\xE2\x98\x85 " : "", cats[c]);
        set_btn_label(g_ev_btn_cats[c], buf);
    }

    int max_page = (g_ev_filtered_cnt > 0) ? ((g_ev_filtered_cnt - 1) / 10) : 0;
    if (g_ev_page < 0) g_ev_page = 0;
    if (g_ev_page > max_page) g_ev_page = max_page;
    if (g_ev_btn_page_info) {
        snprintf(buf, sizeof(buf), "%d / %d", g_ev_page + 1, max_page + 1);
        set_btn_label(g_ev_btn_page_info, buf);
    }
    for (int i = 0; i < 10; i++) {
        if (!g_ev_btn_rows[i]) continue;
        int fi = g_ev_page * 10 + i;
        if (g_ev_panel_open && fi < g_ev_filtered_cnt) {
            set_comp_active(g_ev_btn_rows[i], 1, 0);
            const EvItemInfo* ei = &g_events[g_ev_filtered[fi]];
            const char* mark = (strcmp(ei->event_id, g_active_event_id) == 0) ? "\xE2\x98\x85 " : "";
            char ym[12] = "";
            format_ym(ei->start, ym, sizeof(ym));
            snprintf(buf, sizeof(buf), "%s[%s] %s", mark, ym, ei->name);
            set_btn_label(g_ev_btn_rows[i], buf);
        } else {
            set_comp_active(g_ev_btn_rows[i], 0, 0);
        }
    }
}

static void ensure_ev_modal_built(void) {
    if (g_ev_modal_built || !g_ev_tpl || !g_ev_root_tr) return;
    g_ev_panel_rt = NULL;
    g_ev_panel_go = create_panel_go("OfflineEventSwitcherPanel", g_ev_root_tr, 1060.0f, 550.0f, 0.06f, 0.08f, 0.14f, 0.94f, &g_ev_panel_rt);
    for (int c = 0; c < 6; c++) {
        float cx = -395.0f + (float)c * 145.0f;
        g_ev_btn_cats[c] = clone_button(g_ev_tpl, g_ev_root_tr, cx, 228.0f, 136.0f, 40.0f, 0.92f, "");
        reg_btn(g_ev_btn_cats[c], 2, ACT_EV_SET_CAT, c);
    }
    g_ev_btn_close = clone_button(g_ev_tpl, g_ev_root_tr, 470.0f, 228.0f, 74.0f, 40.0f, 0.92f, "X");
    reg_btn(g_ev_btn_close, 2, ACT_EV_CLOSE_PANEL, 0);

    for (int i = 0; i < 10; i++) {
        float col_x = (i < 5) ? -255.0f : 255.0f;
        float row_y = 142.0f - (float)(i % 5) * 70.0f;
        g_ev_btn_rows[i] = clone_button(g_ev_tpl, g_ev_root_tr, col_x, row_y, 488.0f, 56.0f, 0.94f, "");
        reg_btn(g_ev_btn_rows[i], 2, ACT_EV_PICK_ROW, i);
    }
    g_ev_btn_prev      = clone_button(g_ev_tpl, g_ev_root_tr, -220.0f, -224.0f, 150.0f, 44.0f, 0.94f, "< Prev");
    g_ev_btn_page_info = clone_button(g_ev_tpl, g_ev_root_tr,    0.0f, -224.0f, 130.0f, 44.0f, 0.94f, "1 / 13");
    g_ev_btn_next      = clone_button(g_ev_tpl, g_ev_root_tr,  220.0f, -224.0f, 150.0f, 44.0f, 0.94f, "Next >");
    reg_btn(g_ev_btn_prev, 2, ACT_EV_PREV_PAGE, 0);
    reg_btn(g_ev_btn_next, 2, ACT_EV_NEXT_PAGE, 0);
    g_ev_modal_built = 1;
    plat_log("[v6ui] Built Event Switcher modal on root_tr (panel=%p row0=%p close=%p)", g_ev_panel_go, g_ev_btn_rows[0], g_ev_btn_close);
}

static void set_ev_modal_visible(int open) {
    g_ev_panel_open = open ? 1 : 0;
    if (open) ensure_ev_modal_built();
    if (g_ev_panel_go && p_go_set_active) {
        p_go_set_active(g_ev_panel_go, (uint8_t)g_ev_panel_open, NULL);
        if (open && g_ev_panel_rt && g_mi_tr_set_last) {
            invoke_0(g_mi_tr_set_last, g_ev_panel_rt);
        }
    }
    for (int c = 0; c < 6; c++) set_comp_active(g_ev_btn_cats[c], g_ev_panel_open, open);
    set_comp_active(g_ev_btn_close,     g_ev_panel_open, open);
    set_comp_active(g_ev_btn_prev,      g_ev_panel_open, open);
    set_comp_active(g_ev_btn_page_info, g_ev_panel_open, open);
    set_comp_active(g_ev_btn_next,      g_ev_panel_open, open);
    for (int i = 0; i < 10; i++) {
        if (open && g_ev_btn_rows[i] && g_mi_tr_set_last) {
            void* tr = get_comp_transform(g_ev_btn_rows[i]);
            if (tr) invoke_0(g_mi_tr_set_last, tr);
        }
        if (!open) set_comp_active(g_ev_btn_rows[i], 0, 0);
    }
    refresh_ev_ui_labels();
}

static void build_ev_ingame_ui(void* beh) {
    if (!beh) return;
    void* tpl = g_off_ev_forge_info_btn ? *(void**)((uint8_t*)beh + g_off_ev_forge_info_btn) : NULL;
    if (!tpl && g_off_ev_rule_btn) tpl = *(void**)((uint8_t*)beh + g_off_ev_rule_btn);
    if (!tpl) return;
    void* root_tr = get_comp_transform(beh);
    if (!root_tr) return;

    clear_btns_for_owner(2);
    g_ev_tpl = tpl;
    g_ev_root_tr = root_tr;
    g_ev_panel_go = NULL;
    g_ev_modal_built = 0;
    g_ev_panel_open = 0;
    g_ev_btn_toggle = NULL;
    g_ev_btn_prev = NULL;
    g_ev_btn_page_info = NULL;
    g_ev_btn_next = NULL;
    g_ev_btn_close = NULL;
    for (int c = 0; c < 6; c++) g_ev_btn_cats[c] = NULL;
    for (int i = 0; i < 10; i++) g_ev_btn_rows[i] = NULL;

    // Place compact Switch Event button cleanly in the open header gap between title and ticket bar
    g_ev_btn_toggle = clone_button(tpl, root_tr, -255.0f, 322.0f, 225.0f, 40.0f, 0.94f, "Switch Event");
    reg_btn(g_ev_btn_toggle, 2, ACT_EV_TOGGLE_PANEL, 0);

    g_ev_cat = 0;
    g_ev_page = 0;
    refresh_ev_ui_labels();
    plat_log("[v6ui] Injected Event Switcher UI (events=%d active=%s)", g_event_count, g_active_event_id);
}

static void hook_EventQuestTop_PlayBgm(void* self, void* method) {
    (void)method;
    if (!self) return;
    void* cls = p_object_get_class ? p_object_get_class(self) : NULL;
    int is_re_top = (g_cls_re_ev_top && cls == g_cls_re_ev_top);
    size_t off_master = is_re_top ? g_off_re_ev_master : g_off_ev_master;

    // 1. Original 3-line PlayBgm body (EventQuestTopBehaviour & ReEventQuestTopBehaviour share identical body;
    //    runtime class dispatch makes this safe even when ARM64 Clang ICF merges both into one address)
    void* evm = off_master ? *(void**)((uint8_t*)self + off_master) : NULL;
    if (g_mi_core_get_adx && g_mi_adx_play_bgm && evm && g_off_emm_bgm) {
        void* adx = invoke_0(g_mi_core_get_adx, NULL);
        void* bgm = *(void**)((uint8_t*)evm + g_off_emm_bgm);
        if (adx && bgm) {
            uint8_t f0 = 0, f1 = 0;
            void* params[3] = { bgm, &f0, &f1 };
            void* exc = NULL;
            p_runtime_invoke(g_mi_adx_play_bgm, adx, params, &exc);
        }
    }

    // 2. Track Active Event vs Re-Event context for EventDataStore.IsReEvent
    if (is_re_top) {
        g_ev_ctx_active = 0;
        g_active_ev_qg_id[0] = '\0';
        return;
    }
    if (g_cls_ev_top && cls && cls != g_cls_ev_top) {
        return;
    }

    if (evm && g_off_emm_qg_id) {
        void* qg_str = *(void**)((uint8_t*)evm + g_off_emm_qg_id);
        if (qg_str) {
            hook_common_str_to_utf8(qg_str, g_active_ev_qg_id, sizeof(g_active_ev_qg_id));
            g_ev_ctx_active = (g_active_ev_qg_id[0] != '\0') ? 1 : 0;
        }
    }

    // 3. Inject in-game event switcher once per EventQuestTopBehaviour page instance
    if (!g_ev_loaded) sync_event_state();
    if (g_cur_ev_beh != self) {
        g_cur_ev_beh = self;
        build_ev_ingame_ui(self);
    } else {
        refresh_ev_ui_labels();
    }
}

static void* hook_ReEventIndexPage_OnLoaded(void* self, void* method) {
    (void)method;
    // Clear Active Event context BEFORE ReEventIndexPageBehaviour.Setup() -> SetupCounterParts() polls IsReEvent()
    g_ev_ctx_active = 0;
    g_active_ev_qg_id[0] = '\0';
    if (!g_cls_re_ev_idx_onloaded || !p_object_new) return NULL;
    void* coro = p_object_new(g_cls_re_ev_idx_onloaded);
    if (coro && g_off_re_idx_this) {
        *(void**)((uint8_t*)coro + g_off_re_idx_this) = self;
    }
    return coro;
}

static uint8_t hook_EventDataStore_IsReEvent(void* self, void* quest_group_id, void* method) {
    (void)method;
    if (!self || !quest_group_id) return 0;
    if (g_ev_ctx_active && g_active_ev_qg_id[0] != '\0') {
        char qg[96];
        hook_common_str_to_utf8(quest_group_id, qg, sizeof(qg));
        if (strcmp(qg, g_active_ev_qg_id) == 0) {
            return 0;
        }
    }
    if (!p_eds_get_by_qg || !p_eds_get_re_model || !g_off_emm_ev_id) return 0;
    void* evm = p_eds_get_by_qg(self, quest_group_id, NULL);
    if (!evm) return 0;
    void* ev_id = *(void**)((uint8_t*)evm + g_off_emm_ev_id);
    if (!ev_id) return 0;
    void* rem = p_eds_get_re_model(self, ev_id, NULL);
    return rem ? 1 : 0;
}

static void hook_EventQuestTop_OnDestroy(void* self, void* method) {
    (void)method;
    if (g_cur_ev_beh == self) {
        g_cur_ev_beh = NULL;
        g_ev_tpl = NULL;
        g_ev_root_tr = NULL;
        g_ev_panel_go = NULL;
        g_ev_modal_built = 0;
        g_ev_panel_open = 0;
        clear_btns_for_owner(2);
    }
    if (g_off_ev_artc && g_mi_artc_dispose) {
        void* artc = *(void**)((uint8_t*)self + g_off_ev_artc);
        if (artc) {
            invoke_0(g_mi_artc_dispose, artc);
            *(void**)((uint8_t*)self + g_off_ev_artc) = NULL;
        }
    }
    if (g_mi_ucb_ondestroy) invoke_0(g_mi_ucb_ondestroy, self);
}

static void* hook_EventDataStore_GetOpenEventId(void* self, uint8_t is_banner, void* method) {
    (void)self; (void)is_banner; (void)method;
    if (!g_ev_loaded) sync_event_state();
    return p_string_new(g_active_event_id[0] ? g_active_event_id : "Eve_Story_115");
}

// ---- 9. Unified Click Action Dispatcher ----

static void dispatch_injected_click(int action, int arg) {
    switch (action) {
    case ACT_GX_TOGGLE_PANEL:
        if (!g_gx_panel_open) {
            sync_guild_ex_state();
            set_gx_modal_visible(1);
        } else {
            set_gx_modal_visible(0);
        }
        break;
    case ACT_GX_CLOSE_PANEL:
        set_gx_modal_visible(0);
        break;
    case ACT_GX_PREV_PAGE:
        if (g_gx_page > 0) g_gx_page--;
        refresh_gx_ui_labels();
        break;
    case ACT_GX_NEXT_PAGE:
        if ((g_gx_page + 1) * 10 < g_gx_sched_count) g_gx_page++;
        refresh_gx_ui_labels();
        break;
    case ACT_GX_SET_FORCE:
        post_guild_ex_select(g_gx_schedule_id, arg, g_gx_era_lock);
        if (g_cur_gx_beh) {
            hook_GuildQuestExBehaviour_PeriodInitialize(g_cur_gx_beh, NULL);
            if (g_mi_gx_dmg_init) invoke_0(g_mi_gx_dmg_init, g_cur_gx_beh);
        }
        break;
    case ACT_GX_TOGGLE_ERA:
        post_guild_ex_select(g_gx_schedule_id, g_gx_force_type, !g_gx_era_lock);
        sync_gx_era_projection();
        refresh_gx_ui_labels();
        break;
    case ACT_GX_PICK_ROW: {
        int idx = g_gx_page * 10 + arg;
        if (idx >= 0 && idx < g_gx_sched_count) {
            post_guild_ex_select(g_gx_scheds[idx].schedule_id, g_gx_force_type, g_gx_era_lock);
            set_gx_modal_visible(0);
            if (g_cur_gx_beh) {
                hook_GuildQuestExBehaviour_PeriodInitialize(g_cur_gx_beh, NULL);
                if (g_mi_gx_rank_init) invoke_0(g_mi_gx_rank_init, g_cur_gx_beh);
                if (g_mi_gx_dmg_init) invoke_0(g_mi_gx_dmg_init, g_cur_gx_beh);
            }
        }
        break;
    }
    case ACT_EV_TOGGLE_PANEL:
        if (!g_ev_panel_open) {
            sync_event_state();
            set_ev_modal_visible(1);
        } else {
            set_ev_modal_visible(0);
        }
        break;
    case ACT_EV_CLOSE_PANEL:
        set_ev_modal_visible(0);
        break;
    case ACT_EV_SET_CAT:
        g_ev_cat = arg;
        g_ev_page = 0;
        refresh_ev_ui_labels();
        break;
    case ACT_EV_PREV_PAGE:
        if (g_ev_page > 0) g_ev_page--;
        refresh_ev_ui_labels();
        break;
    case ACT_EV_NEXT_PAGE:
        if ((g_ev_page + 1) * 10 < g_ev_filtered_cnt) g_ev_page++;
        refresh_ev_ui_labels();
        break;
    case ACT_EV_PICK_ROW: {
        int fi = g_ev_page * 10 + arg;
        if (fi >= 0 && fi < g_ev_filtered_cnt) {
            const EvItemInfo* ei = &g_events[g_ev_filtered[fi]];
            post_event_select(ei->event_id);
            set_ev_modal_visible(0);
            if (g_cur_ev_beh) {
                // Deactivate previous pattern plate & quest button groups so Setup() switches cleanly (including Pattern 3 Slot!)
                if (g_off_ev_plate_grp && p_comp_get_go && p_go_set_active) {
                    void* arr = *(void**)((uint8_t*)g_cur_ev_beh + g_off_ev_plate_grp);
                    if (arr) {
                        int32_t len = *(int32_t*)((uint8_t*)arr + 24);
                        void** elems = (void**)((uint8_t*)arr + 32);
                        for (int32_t k = 0; k < len && k < 16; k++) {
                            if (elems[k]) {
                                void* go = p_comp_get_go(elems[k], NULL);
                                if (go) p_go_set_active(go, 0, NULL);
                            }
                        }
                    }
                }
                if (g_off_ev_btn_grp && p_go_set_active) {
                    void* arr = *(void**)((uint8_t*)g_cur_ev_beh + g_off_ev_btn_grp);
                    if (arr) {
                        int32_t len = *(int32_t*)((uint8_t*)arr + 24);
                        void** elems = (void**)((uint8_t*)arr + 32);
                        for (int32_t k = 0; k < len && k < 16; k++) {
                            if (elems[k]) p_go_set_active(elems[k], 0, NULL);
                        }
                    }
                }
                // Clear existing AlterButtonSimple click listeners before re-calling Setup() (prevents AddListenerOnClick stacking!)
                if (g_off_btn_short_ev) {
                    for (int k = 0; k < g_off_ev_btns_cnt; k++) {
                        void* b = *(void**)((uint8_t*)g_cur_ev_beh + g_off_ev_btns[k]);
                        if (b) *(void**)((uint8_t*)b + g_off_btn_short_ev) = NULL;
                    }
                }
                if (g_mi_ev_setup) invoke_0(g_mi_ev_setup, g_cur_ev_beh);
                hook_EventQuestTop_PlayBgm(g_cur_ev_beh, NULL);
            }
            plat_log("[v6ui] Switched active event to %s (pat=%d)", ei->event_id, ei->pattern);
        }
        break;
    }
    }
}

// ---- 10. Installer Entry Point (called synchronously inside hook_common_install_all) ----

void ingame_ui_install_hooks(void* app_img, void* core_img) {
    void* il2 = NULL;
    (void)il2;
    // Resolve optional IL2CPP enumeration symbols if present (already bound in il2cpp_hooks.c? Fetch via plat_dlsym if needed)
    // Core Unity classes
    if (core_img) {
        g_cls_gameobject = p_class_from_name(core_img, "UnityEngine", "GameObject");
        g_cls_recttransform = p_class_from_name(core_img, "UnityEngine", "RectTransform");
        void* cls_comp = p_class_from_name(core_img, "UnityEngine", "Component");
        void* cls_tr   = p_class_from_name(core_img, "UnityEngine", "Transform");
        void* cls_obj  = p_class_from_name(core_img, "UnityEngine", "Object");

        if (g_cls_gameobject) {
            g_mi_go_ctor1     = p_class_get_method_from_name(g_cls_gameobject, ".ctor", 1);
            g_mi_go_addcomp   = find_method_by_param_substr(g_cls_gameobject, "AddComponent", 1, "Type");
            if (!g_mi_go_addcomp) g_mi_go_addcomp = p_class_get_method_from_name(g_cls_gameobject, "AddComponent", 1);
            g_mi_go_getcomp   = find_method_by_param_substr(g_cls_gameobject, "GetComponent", 1, "Type");
            g_mi_go_get_tr    = p_class_get_method_from_name(g_cls_gameobject, "get_transform", 0);
            g_mi_go_set_layer = p_class_get_method_from_name(g_cls_gameobject, "set_layer", 1);
        }
        if (cls_comp) g_mi_comp_get_tr = p_class_get_method_from_name(cls_comp, "get_transform", 0);
        if (cls_tr) {
            g_mi_tr_set_parent = p_class_get_method_from_name(cls_tr, "SetParent", 2);
            g_mi_tr_get_parent = p_class_get_method_from_name(cls_tr, "get_parent", 0);
            g_mi_tr_set_last   = p_class_get_method_from_name(cls_tr, "SetAsLastSibling", 0);
            void* m;
            if ((m = p_class_get_method_from_name(cls_tr, "set_localScale_Injected", 1)) && *(void**)m) p_tr_set_scale = (fn_set_vec3_inj)(*(void**)m);
            if ((m = p_class_get_method_from_name(cls_tr, "set_localPosition_Injected", 1)) && *(void**)m) p_tr_set_lpos = (fn_set_vec3_inj)(*(void**)m);
            if ((m = p_class_get_method_from_name(cls_tr, "get_childCount", 0)) && *(void**)m) p_tr_child_cnt = (fn_tr_child_cnt)(*(void**)m);
            if ((m = p_class_get_method_from_name(cls_tr, "GetChild", 1)) && *(void**)m) p_tr_get_child = (fn_tr_get_child)(*(void**)m);
        }
        if (cls_obj) {
            g_mi_obj_inst1    = find_method_by_param_substr(cls_obj, "Instantiate", 1, "Object");
            if (!g_mi_obj_inst1) g_mi_obj_inst1 = p_class_get_method_from_name(cls_obj, "Instantiate", 1);
            g_mi_obj_destroy  = p_class_get_method_from_name(cls_obj, "Destroy", 1);
            g_mi_obj_get_name = p_class_get_method_from_name(cls_obj, "get_name", 0);
        }
        void* cls_beh  = p_class_from_name(core_img, "UnityEngine", "Behaviour");
        if (cls_beh) g_mi_beh_set_enabled = p_class_get_method_from_name(cls_beh, "set_enabled", 1);
        if (g_cls_recttransform) {
            void* m;
            if ((m = p_class_get_method_from_name(g_cls_recttransform, "set_anchorMin_Injected", 1)) && *(void**)m) p_rt_set_amin = (fn_set_vec2_inj)(*(void**)m);
            if ((m = p_class_get_method_from_name(g_cls_recttransform, "set_anchorMax_Injected", 1)) && *(void**)m) p_rt_set_amax = (fn_set_vec2_inj)(*(void**)m);
            if ((m = p_class_get_method_from_name(g_cls_recttransform, "set_pivot_Injected", 1)) && *(void**)m) p_rt_set_pivot = (fn_set_vec2_inj)(*(void**)m);
            if ((m = p_class_get_method_from_name(g_cls_recttransform, "set_anchoredPosition_Injected", 1)) && *(void**)m) p_rt_set_apos = (fn_set_vec2_inj)(*(void**)m);
            if ((m = p_class_get_method_from_name(g_cls_recttransform, "set_sizeDelta_Injected", 1)) && *(void**)m) p_rt_set_sdelta = (fn_set_vec2_inj)(*(void**)m);
        }
    }

    void* ui_img = hook_common_find_image("UnityEngine.UI.dll");
    if (ui_img) {
        g_cls_image = p_class_from_name(ui_img, "UnityEngine.UI", "Image");
        void* cls_gfx = p_class_from_name(ui_img, "UnityEngine.UI", "Graphic");
        if (cls_gfx) g_mi_img_set_color = p_class_get_method_from_name(cls_gfx, "set_color", 1);
    }
    void* tmp_img = hook_common_find_image("Unity.TextMeshPro.dll");
    if (tmp_img) {
        g_cls_tmp_text = p_class_from_name(tmp_img, "TMPro", "TMP_Text");
        if (g_cls_tmp_text) {
            g_mi_tmp_set_text = p_class_get_method_from_name(g_cls_tmp_text, "set_text", 1);
            g_mi_tmp_set_wrap = p_class_get_method_from_name(g_cls_tmp_text, "set_enableWordWrapping", 1);
            g_mi_tmp_set_auto = p_class_get_method_from_name(g_cls_tmp_text, "set_enableAutoSizing", 1);
            g_mi_tmp_set_fmin = p_class_get_method_from_name(g_cls_tmp_text, "set_fontSizeMin", 1);
            g_mi_tmp_set_fmax = p_class_get_method_from_name(g_cls_tmp_text, "set_fontSizeMax", 1);
            g_mi_tmp_set_ovf  = p_class_get_method_from_name(g_cls_tmp_text, "set_overflowMode", 1);
        }
    }

    // 1. Hook AlterButtonSimple.InvokeOnShortPointerClick (zero-GC click router)
    void* cls_abs = p_class_from_name(app_img, "Common.UI.ButtonSimple", "AlterButtonSimple");
    if (cls_abs) {
        void* fs = p_class_get_field_from_name(cls_abs, "_isSuspendButton");
        void* ft = p_class_get_field_from_name(cls_abs, "_stateType");
        void* fe = p_class_get_field_from_name(cls_abs, "_onShortPointerClick");
        if (fs) g_off_btn_suspend = p_field_get_offset(fs);
        if (ft) g_off_btn_state = p_field_get_offset(ft);
        if (fe) g_off_btn_short_ev = p_field_get_offset(fe);
        g_mi_btn_set_text_all = p_class_get_method_from_name(cls_abs, "SetTextAll", 1);
        g_mi_btn_play_se      = p_class_get_method_from_name(cls_abs, "PlayButtonPressedSe", 0);
        g_mi_btn_get_short    = p_class_get_method_from_name(cls_abs, "get_onShortPointerClick", 0);
        void* m_inv = p_class_get_method_from_name(cls_abs, "InvokeOnShortPointerClick", 0);
        if (m_inv && *(void**)m_inv && g_mi_btn_get_short) {
            int ok = plat_patch_jmp(*(void**)m_inv, (void*)hook_AlterButtonSimple_InvokeOnShortPointerClick);
            plat_log("[v6ui] Hooked AlterButtonSimple.InvokeOnShortPointerClick ok=%d", ok);
        }
    }

    // Base UniqueComponentBaseBehaviour.OnDestroy (exact namespace Base.Component)
    void* cls_ucb = p_class_from_name(app_img, "Base.Component", "UniqueComponentBaseBehaviour");
    if (cls_ucb) g_mi_ucb_ondestroy = p_class_get_method_from_name(cls_ucb, "OnDestroy", 0);

    // 2. GuildDataStore dynamic schedule + force hooks (Rounds 1-57 / 60 schedules)
    void* cls_gds = p_class_from_name(app_img, "Domains.Master.DataStore", "GuildDataStore");
    void* cls_gxd = p_class_from_name(app_img, "Domains.Master.Model", "GuildQuestExDaySchedule");
    if (cls_gds && cls_gxd) {
        void* fd = p_class_get_field_from_name(cls_gds, "GuildQuestExScheduleDictionary");
        void* fl = p_class_get_field_from_name(cls_gds, "GuildQuestExDayScheduleList");
        void* ff = p_class_get_field_from_name(cls_gxd, "ForceType");
        if (fd) g_off_gds_sched_dict = p_field_get_offset(fd);
        if (fl) g_off_gds_day_list   = p_field_get_offset(fl);
        if (ff) g_off_gxd_force      = p_field_get_offset(ff);

        void* cls_obj = p_class_from_name(core_img, "UnityEngine", "Object");
        if (cls_obj) {
            void* f_cp = p_class_get_field_from_name(cls_obj, "m_CachedPtr");
            if (f_cp) g_off_obj_cached_ptr = p_field_get_offset(f_cp);
        }
        void* m1 = p_class_get_method_from_name(cls_gds, "GetCurrentGuildQuestExSchedule", 0);
        void* m3 = p_class_get_method_from_name(cls_gds, "GetCurrentGuildQuestExDaySchedule", 0);
        void* m4 = p_class_get_method_from_name(cls_gds, "IsOpenGuildQuestExSchedule", 1);
        // NOTE: get_CurrentGuildQuestExSchedule & get_IsOpenGuildQuestEx are 12B tail-call wrappers
        // that delegate directly to GetCurrentGuildQuestExSchedule — never inline-patch <16B functions!
        if (m1 && *(void**)m1) plat_patch_jmp(*(void**)m1, (void*)hook_GuildDataStore_GetCurrentGuildQuestExSchedule);
        if (m3 && *(void**)m3) plat_patch_jmp(*(void**)m3, (void*)hook_GuildDataStore_GetCurrentGuildQuestExDaySchedule);
        if (m4 && *(void**)m4) plat_patch_ret1(*(void**)m4);
        plat_log("[v6ui] Hooked GuildDataStore dynamic GuildQuestEx (1-57 rounds + 3 forces)");
    }

    // 3. GuildQuestExBehaviour UI injection
    void* cls_gxb = p_class_from_name(app_img, "UI.Components.SubPages.Guild", "GuildQuestExBehaviour");
    if (cls_gxb) {
        void* fp = p_class_get_field_from_name(cls_gxb, "periodText");
        void* fd = p_class_get_field_from_name(cls_gxb, "detailButton");
        void* fj = p_class_get_field_from_name(cls_gxb, "_joinGuild");
        if (fp) g_off_gx_period_txt = p_field_get_offset(fp);
        if (fd) g_off_gx_detail_btn = p_field_get_offset(fd);
        if (fj) g_off_gx_join_guild = p_field_get_offset(fj);
        g_mi_gx_dmg_init  = p_class_get_method_from_name(cls_gxb, "BestDamageInitialize", 0);
        g_mi_gx_rank_init = p_class_get_method_from_name(cls_gxb, "RankingTextInitialize", 0);
        void* m_pi = p_class_get_method_from_name(cls_gxb, "PeriodInitialize", 0);
        // NOTE: GuildQuestExBehaviour.OnDestroy is a 12B tail-call thunk; liveness is tracked via m_CachedPtr!
        if (m_pi && *(void**)m_pi) plat_patch_jmp(*(void**)m_pi, (void*)hook_GuildQuestExBehaviour_PeriodInitialize);
    }

    // 4. Guild Quest Ex Era-Authentic Roster Filters (Main / Support / Equipment / Amulet)
    void* cls_ca  = p_class_from_name(app_img, "Domains.Accessor.Character", "CharacterAccessor");
    void* cls_eqa = p_class_from_name(app_img, "Domains.Accessor.Equipment", "EquipmentAccessor");
    void* cls_ama = p_class_from_name(app_img, "Domains.Accessor.Amulet", "AmuletAccessor");
    if (cls_ca)  { void* f = p_class_get_field_from_name(cls_ca,  "CharacterId");    if (f) g_off_ca_char_id = p_field_get_offset(f); }
    if (cls_eqa) { void* f = p_class_get_field_from_name(cls_eqa, "equipmentId");    if (f) g_off_eqa_eq_id  = p_field_get_offset(f); }
    if (cls_ama) { void* f = p_class_get_field_from_name(cls_ama, "masterAmuletId"); if (f) g_off_ama_am_id  = p_field_get_offset(f); }

    void* cls_cuc = p_class_from_name(app_img, "Domains.UseCase.Character.UseCase", "CharacterUseCase");
    void* cls_mcp = p_class_from_name(app_img, "UI.Components.Popups.Guild", "MainChangePopupBehaviour");
    if (cls_cuc && cls_mcp && g_off_ca_char_id) {
        void* m_gl = p_class_get_method_from_name(cls_cuc, "GetCharacterList", 3);
        void* m_mc = p_class_get_method_from_name(cls_mcp, "GetCharacterList", 0);
        void* f1 = p_class_get_field_from_name(cls_mcp, "_isAbyssalMaze");
        void* f2 = p_class_get_field_from_name(cls_mcp, "_isEventQuest");
        if (f1) g_off_mcp_is_abyss = p_field_get_offset(f1);
        if (f2) g_off_mcp_is_event = p_field_get_offset(f2);
        if (m_gl && *(void**)m_gl && m_mc && *(void**)m_mc) {
            p_cuc_get_list = (fn_cuc_get_list)(*(void**)m_gl);
            plat_patch_jmp(*(void**)m_mc, (void*)hook_MainChangePopup_GetCharacterList);
            plat_log("[v6ui] Hooked MainChangePopupBehaviour.GetCharacterList (era filter)");
        }
    }

    void* cls_mctl = p_class_from_name(app_img, "Alter.UI", "MainCharacterThumbnailList");
    void* cls_lcl  = p_class_from_name(app_img, "Alter.UI", "LinkCharacterList");
    void* cls_as   = p_class_from_name(app_img, "Common.UI.Sort", "AlterSort");
    void* cls_csf  = p_class_from_name(app_img, "Alter.UI", "CommonSortAndFilterData");
    if (cls_as) {
        void* m_as = p_class_get_method_from_name(cls_as, "SortAndFiltering", 2);
        if (m_as && *(void**)m_as) p_as_sort_filt = (fn_as_sort_filt)(*(void**)m_as);
    }
    if (cls_mctl && p_as_sort_filt && g_off_ca_char_id) {
        void* m_rec = p_class_get_method_from_name(cls_mctl, "GetCharacterListByRecommend", 1);
        void* m_sf  = p_class_get_method_from_name(cls_mctl, "GetSortAndFilterResult", 1);
        void* fab   = p_class_get_field_from_name(cls_mctl, "_isAbyssalMaze");
        if (fab) g_off_mctl_is_abyss = p_field_get_offset(fab);
        if (m_rec && *(void**)m_rec && m_sf && *(void**)m_sf) {
            p_mctl_by_rec = (fn_lcl_by_rec)(*(void**)m_rec);
            plat_patch_jmp(*(void**)m_sf, (void*)hook_MainCharacterThumbnailList_GetSortAndFilterResult);
            plat_log("[v6ui] Hooked MainCharacterThumbnailList.GetSortAndFilterResult (era main filter)");
        }
    }
    if (cls_lcl && p_as_sort_filt && g_off_ca_char_id) {
        void* m_rec = p_class_get_method_from_name(cls_lcl, "GetCharacterListByRecommend", 1);
        void* m_sf  = p_class_get_method_from_name(cls_lcl, "GetSortAndFilterResult", 1);
        void* fst   = p_class_get_field_from_name(cls_lcl, "_sortType");
        if (fst) g_off_lcl_sort_type = p_field_get_offset(fst);
        if (cls_csf) {
            void* fsl = p_class_get_field_from_name(cls_csf, "SortTypeList");
            if (fsl) g_off_csf_sort_list = p_field_get_offset(fsl);
        }
        if (m_rec && *(void**)m_rec && m_sf && *(void**)m_sf) {
            p_lcl_by_rec = (fn_lcl_by_rec)(*(void**)m_rec);
            plat_patch_jmp(*(void**)m_sf, (void*)hook_LinkCharacterList_GetSortAndFilterResult);
            plat_log("[v6ui] Hooked LinkCharacterList.GetSortAndFilterResult (era support filter)");
        }
    }

    void* cls_ecp = p_class_from_name(app_img, "Alter.UI", "EquipmentChangePopupBehaviour");
    void* cls_equ = p_class_from_name(app_img, "Domains.UseCase.Equipment", "EquipmentUseCase");
    void* cls_amu = p_class_from_name(app_img, "Domains.UseCase.Amulet", "AmuletUseCase");
    if (cls_ecp && cls_equ && cls_amu) {
        void* f;
        if ((f = p_class_get_field_from_name(cls_ecp, "m_selectCharacterId")))   g_off_ecp_char_id = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_ecp, "m_selectEquipmentType"))) g_off_ecp_eq_type = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_ecp, "m_selectAmuletType")))    g_off_ecp_am_type = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_ecp, "m_filterItemCountMax")))  g_off_ecp_fmax    = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_ecp, "m_filterItemCount")))     g_off_ecp_fcnt    = p_field_get_offset(f);

        void* m_eq_u = p_class_get_method_from_name(cls_equ, "GetEquipmentAccessorList", 2);
        void* m_eq_g = p_class_get_method_from_name(cls_ecp, "GetEquipmentAccessors", 0);
        if (m_eq_u && *(void**)m_eq_u && m_eq_g && *(void**)m_eq_g && g_off_eqa_eq_id) {
            p_eq_get_list = (fn_eq_get_list)(*(void**)m_eq_u);
            plat_patch_jmp(*(void**)m_eq_g, (void*)hook_EquipChangePopup_GetEquipmentAccessors);
            plat_log("[v6ui] Hooked EquipmentChangePopupBehaviour.GetEquipmentAccessors (era filter)");
        }
        void* m_am_u = find_method_by_param_substr(cls_amu, "GetAmuletAccessorList", 1, "AmuletType");
        void* m_am_g = p_class_get_method_from_name(cls_ecp, "GetAmuletAccessors", 0);
        if (m_am_u && *(void**)m_am_u && m_am_g && *(void**)m_am_g && g_off_ama_am_id) {
            p_am_get_list = (fn_am_get_list)(*(void**)m_am_u);
            plat_patch_jmp(*(void**)m_am_g, (void*)hook_EquipChangePopup_GetAmuletAccessors);
            plat_log("[v6ui] Hooked EquipmentChangePopupBehaviour.GetAmuletAccessors (era filter)");
        }
    }

    // 4b. Complete 8-System Guild Quest Ex Era Rollback Hooks (Formation UI + BattleScene)
    {
        void* cls_mr  = p_class_from_name(app_img, "BattleScene.Model", "ModelRoot");
        void* cls_bc  = p_class_from_name(app_img, "BattleScene", "BattleController");
        void* cls_qmb = p_class_from_name(app_img, "Domains.Master.Model", "QuestMasterModelBase");
        void* cls_gqm = p_class_from_name(app_img, "Domains.Master.Model", "GuildQuestMasterModel");
        void* cls_cor0 = p_class_from_name(app_img, "System", "Core");
        void* cls_cm  = p_class_from_name(app_img, "Cache", "CacheManager");
        void* cls_qc  = p_class_from_name(app_img, "Cache", "QuestCache");
        void* cls_qds = p_class_from_name(app_img, "Domains.Master.DataStore", "QuestDataStore");
        void* cls_dsu0 = p_class_from_name(app_img, "Domains.Utility.DataStore", "DataStoreUtility");
        g_cls_model_root = cls_mr;
        g_cls_quest_cache = cls_qc;
        g_cls_guild_quest_master = cls_gqm;
        if (cls_qmb) { void* f = p_class_get_field_from_name(cls_qmb, "_questType"); if (f) g_off_qm_quest_type = p_field_get_offset(f); }
        if (cls_gqm) { void* f = p_class_get_field_from_name(cls_gqm, "GuildQuestType"); if (f) g_off_gqm_guild_quest_type = p_field_get_offset(f); }
        if (cls_cor0) g_mi_core_get_cm = p_class_get_method_from_name(cls_cor0, "get_cacheManager", 0);
        if (cls_cm) { void* f = p_class_get_field_from_name(cls_cm, "_defaultCache"); if (f) g_off_cm_def_cache = p_field_get_offset(f); }
        if (cls_qc) {
            void* f1 = p_class_get_field_from_name(cls_qc, "QuestType");
            void* f2 = p_class_get_field_from_name(cls_qc, "QuestId");
            if (f1) g_off_qc_qtype = p_field_get_offset(f1);
            if (f2) g_off_qc_qid   = p_field_get_offset(f2);
        }
        if (cls_dsu0) { void* m = p_class_get_method_from_name(cls_dsu0, "GetQuestDataStore", 0); if (m && *(void**)m) p_dsu_get_quest = (fn_dsu_getter)(*(void**)m); }
        if (cls_qds)  { void* m = p_class_get_method_from_name(cls_qds, "GetQuest", 2); if (m && *(void**)m) p_qds_get_quest = (fn_qds_get_quest)(*(void**)m); }
        if (cls_mr) {
            g_mi_model_root_ctor2 = p_class_get_method_from_name(cls_mr, ".ctor", 2);
            void* f1 = p_class_get_field_from_name(cls_mr, "_questModel");
            void* f2 = p_class_get_field_from_name(cls_mr, "_bookTotalClassAttributeEffectRateList");
            if (f1) g_off_mr_quest_model = p_field_get_offset(f1);
            if (f2) g_off_mr_book_attr_dict = p_field_get_offset(f2);
            if (cls_bc) {
                void* fb = p_class_get_field_from_name(cls_bc, "_modelRoot");
                if (fb) g_off_bc_model_root = p_field_get_offset(fb);
                void* m_smr = p_class_get_method_from_name(cls_bc, "SetupModelRoot", 0);
                if (m_smr && *(void**)m_smr && g_mi_model_root_ctor2 && g_off_bc_model_root) {
                    plat_patch_jmp(*(void**)m_smr, (void*)hook_BattleController_SetupModelRoot);
                    plat_log("[v6ui] Hooked BattleController.SetupModelRoot (early battle era arming before SetupPartyModel)");
                }
            }
            void* m_jg = p_class_get_method_from_name(cls_mr, "JudgeGuildQuestEx", 0);
            if (m_jg && *(void**)m_jg && g_off_mr_quest_model && g_off_qm_quest_type && g_off_gqm_guild_quest_type) {
                plat_patch_jmp(*(void**)m_jg, (void*)hook_ModelRoot_JudgeGuildQuestEx);
                plat_log("[v6ui] Hooked ModelRoot.JudgeGuildQuestEx (battle era lifecycle)");
            }
            void* m_ba = p_class_get_method_from_name(cls_mr, "GetBookTotalClassAttributeEffectRate", 1);
            if (m_ba && *(void**)m_ba && g_off_mr_book_attr_dict && p_m_get_ret_type && p_cls_from_type) {
                void* rt = p_m_get_ret_type(m_ba);
                g_cls_book_attr_val = rt ? p_cls_from_type(rt) : NULL;
                g_mi_book_attr_val_ctor = g_cls_book_attr_val ? p_class_get_method_from_name(g_cls_book_attr_val, ".ctor", 0) : NULL;
                if (g_cls_book_attr_val) {
                    plat_patch_jmp(*(void**)m_ba, (void*)hook_ModelRoot_GetBookTotalClassAttributeEffectRate);
                    plat_log("[v6ui] Hooked ModelRoot.GetBookTotalClassAttributeEffectRate (MemoryBook class-attr era)");
                }
            }
        }

        // AmuletHelper.GetUserAmuletList (unified era filter across ShowAmuletPopup, GuildExPartySetParts, FormationSaveAllChange, EquipmentChangePopup)
        void* cls_ah   = p_class_from_name(app_img, "Domains.User.Amulet.HelperMethod", "AmuletHelper");
        void* cls_uaad = p_class_from_name(app_img, "Domains.User.Equipment.DataStore", "UserAssetAmuletDataStore");
        void* cls_ua   = p_class_from_name(app_img, "Domains.User.Amulet.Model", "UserAmulet");
        if (!cls_ua) cls_ua = p_class_from_name(app_img, "Domains.User.Equipment.Model", "UserAmulet");
        if (cls_dsu0 && cls_ah && cls_uaad && cls_ua) {
            void* m_ad = p_class_get_method_from_name(cls_dsu0, "GetUserAssetAmuletDataStore", 0);
            void* f_ad = p_class_get_field_from_name(cls_uaad, "_amuletDictionary");
            void* f_am = p_class_get_field_from_name(cls_ua, "masterAmuletId");
            void* m_al = p_class_get_method_from_name(cls_ah, "GetUserAmuletList", 0);
            if (m_ad && *(void**)m_ad) p_dsu_get_amulet = (fn_dsu_getter)(*(void**)m_ad);
            if (f_ad) g_off_uaad_dict = p_field_get_offset(f_ad);
            if (f_am) g_off_ua_master_id = p_field_get_offset(f_am);
            if (m_al && *(void**)m_al && p_dsu_get_amulet && g_off_uaad_dict && g_off_ua_master_id && p_m_get_ret_type && p_cls_from_type) {
                void* rt = p_m_get_ret_type(m_al);
                g_cls_dict_amulet     = rt ? p_cls_from_type(rt) : NULL;
                g_mi_dict_amulet_ctor = g_cls_dict_amulet ? p_class_get_method_from_name(g_cls_dict_amulet, ".ctor", 0) : NULL;
                g_mi_dict_amulet_add  = g_cls_dict_amulet ? p_class_get_method_from_name(g_cls_dict_amulet, "Add", 2) : NULL;
                if (g_cls_dict_amulet && g_mi_dict_amulet_ctor && g_mi_dict_amulet_add) {
                    plat_patch_jmp(*(void**)m_al, (void*)hook_AmuletHelper_GetUserAmuletList);
                    plat_log("[v6ui] Hooked AmuletHelper.GetUserAmuletList (unified era amulet filter)");
                }
            }
        }

        // Adventure movie subtitle-safe scaling (prevents 20:9 AdjustScale + GetScreenRatio double-zoom)
        g_cls_adjust_scale = p_class_from_name(app_img, "Alter.UI", "AdjustScale");
        void* cls_abmd = p_class_from_name(app_img, "Common", "AdvBehaviourMovieDelegate");
        void* cls_asm  = p_class_from_name(app_img, "Common.Movie", "AlterSofdecManager");
        if (cls_asm) {
            g_mi_asm_set_node = p_class_get_method_from_name(cls_asm, "SetMoviePlayNode", 1);
            void* cur_c = cls_asm;
            while (cur_c && !g_mi_asm_get_inst) {
                g_mi_asm_get_inst = p_class_get_method_from_name(cur_c, "get_Instance", 0);
                cur_c = p_cls_get_parent ? p_cls_get_parent(cur_c) : NULL;
            }
        }
        if (cls_abmd) {
            void* f1 = p_class_get_field_from_name(cls_abmd, "_advMovieKind");
            void* f2 = p_class_get_field_from_name(cls_abmd, "_canSkipMovie");
            void* f3 = p_class_get_field_from_name(cls_abmd, "_advCoroutine");
            if (f1) g_off_abmd_kind = p_field_get_offset(f1);
            if (f2) g_off_abmd_skip = p_field_get_offset(f2);
            if (f3) g_off_abmd_coro = p_field_get_offset(f3);
            g_mi_abmd_play_coro = p_class_get_method_from_name(cls_abmd, "PlayAdvMovieCoroutine", 3);
            void* m_sn = p_class_get_method_from_name(cls_abmd, "SetMoviePlayNode", 1);
            void* m_pm = p_class_get_method_from_name(cls_abmd, "PlayMovie", 2);
            if (m_sn && *(void**)m_sn && g_mi_asm_get_inst && g_mi_asm_set_node) {
                plat_patch_jmp(*(void**)m_sn, (void*)hook_AdvBehaviourMovieDelegate_SetMoviePlayNode);
                plat_log("[v6ui] Hooked AdvBehaviourMovieDelegate.SetMoviePlayNode (subtitle-safe 1280x720)");
            }
            if (m_pm && *(void**)m_pm && g_mi_abmd_play_coro && g_off_abmd_coro) {
                plat_patch_jmp(*(void**)m_pm, (void*)hook_AdvBehaviourMovieDelegate_PlayMovie);
                plat_log("[v6ui] Hooked AdvBehaviourMovieDelegate.PlayMovie (ratio=1.0 subtitle-safe)");
            }
        }

        // CharacterStatusList & CharacterStatus field offsets
        void* cls_ucs  = p_class_from_name(app_img, "Domains.User.Character.Model", "UserCharacterStatus");
        void* cls_ucsl = p_class_from_name(app_img, "Domains.User.Character.Model", "UserCharacterStatusList");
        void* cls_uacs = p_class_from_name(app_img, "Domains.User.Character.DataStore", "UserAssetCharacterStatusDataStore");
        if (cls_ucs) {
            void* f;
            if ((f = p_class_get_field_from_name(cls_ucs, "hp")))              g_off_ucs_hp   = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_ucs, "physicalAttack")))  g_off_ucs_patk = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_ucs, "physicalDefence"))) g_off_ucs_pdef = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_ucs, "magicalAttack")))   g_off_ucs_matk = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_ucs, "magicalDefence")))  g_off_ucs_mdef = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_ucs, "technique")))       g_off_ucs_dex  = p_field_get_offset(f);
        }
        if (cls_ucsl) {
            static const char* sub_names[9] = {
                "totalStatus", "levelStatus", "breakLimitStatus",
                "trainingBoardStatusValue", "trainingBoardStatusPercent", "memoryBookStatusPercent",
                "favorabilityStatus", "classUpStatus", "totalBaseStatus"
            };
            for (int i = 0; i < 9; i++) {
                void* f = p_class_get_field_from_name(cls_ucsl, sub_names[i]);
                if (f) g_off_ucsl_sub[i] = p_field_get_offset(f);
            }
        }
        if (cls_uacs && g_off_ucs_hp && g_off_ucsl_sub[0]) {
            void* f = p_class_get_field_from_name(cls_uacs, "_dictionary");
            if (f) g_off_uacs_dict = p_field_get_offset(f);
            void* m = p_class_get_method_from_name(cls_uacs, "GetUserCharacterStatusListByCharacterId", 1);
            if (m && *(void**)m && g_off_uacs_dict) {
                plat_patch_jmp(*(void**)m, (void*)hook_UACS_GetStatusListByCharId);
                plat_log("[v6ui] Hooked UserAssetCharacterStatusDataStore.GetUserCharacterStatusListByCharacterId");
            }
        }

        // UserMainCharacter & UserAssetMainCharacterDataStore
        void* cls_umc  = p_class_from_name(app_img, "Domains.User.Character.Model", "UserMainCharacter");
        void* cls_uamc = p_class_from_name(app_img, "Domains.User.Character.DataStore", "UserAssetMainCharacterDataStore");
        if (cls_umc) {
            void* f;
            if ((f = p_class_get_field_from_name(cls_umc, "characterId")))      g_off_umc_cid  = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "totalBattlePower"))) g_off_umc_bp   = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "level")))            g_off_umc_lv   = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "skillMaxCost")))     g_off_umc_sc   = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "classMasterLevel"))) g_off_umc_cl   = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "isEngaged")))        g_off_umc_eng  = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "isLock")))           g_off_umc_lock = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_umc, "isNew")))            g_off_umc_new  = p_field_get_offset(f);
        }
        if (cls_uamc && g_off_umc_lv) {
            void* f = p_class_get_field_from_name(cls_uamc, "_userMainCharacterDict");
            if (f) g_off_uamc_dict = p_field_get_offset(f);
            void* m1 = p_class_get_method_from_name(cls_uamc, "GetUserMainCharacter", 1);
            void* m2 = p_class_get_method_from_name(cls_uamc, "GetUserMainCharacterList", 0);
            if (m1 && *(void**)m1 && g_off_uamc_dict) {
                plat_patch_jmp(*(void**)m1, (void*)hook_UAMC_GetUserMainCharacter);
            }
            if (m2 && *(void**)m2 && g_off_uamc_dict && p_m_get_ret_type && p_cls_from_type) {
                void* rt = p_m_get_ret_type(m2);
                g_cls_list_main_char = rt ? p_cls_from_type(rt) : NULL;
                g_mi_list_main_ctor  = g_cls_list_main_char ? p_class_get_method_from_name(g_cls_list_main_char, ".ctor", 0) : NULL;
                g_mi_list_main_add   = g_cls_list_main_char ? p_class_get_method_from_name(g_cls_list_main_char, "Add", 1) : NULL;
                if (g_cls_list_main_char && g_mi_list_main_ctor && g_mi_list_main_add) {
                    plat_patch_jmp(*(void**)m2, (void*)hook_UAMC_GetUserMainCharacterList);
                }
            }
            plat_log("[v6ui] Hooked UserAssetMainCharacterDataStore (era Lv/Class/Cost/Engage/BP)");
        }

        // UserSupportCharacter & UserAssetSupportCharacterDataStore
        void* cls_usc  = p_class_from_name(app_img, "Domains.User.Character.Model", "UserSupportCharacter");
        void* cls_uasc = p_class_from_name(app_img, "Domains.User.Character.DataStore", "UserAssetSupportCharacterDataStore");
        if (cls_usc) {
            void* f;
            if ((f = p_class_get_field_from_name(cls_usc, "characterId")))                   g_off_usc_cid     = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_usc, "linkedCharacterId")))             g_off_usc_link    = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_usc, "charaBattlePower")))              g_off_usc_bp      = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_usc, "level")))                         g_off_usc_lv      = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_usc, "classMasterLevel")))              g_off_usc_cl      = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_usc, "isNew")))                         g_off_usc_new     = p_field_get_offset(f);
            if ((f = p_class_get_field_from_name(cls_usc, "additionalLinkSoldierTypeList"))) g_off_usc_addlink = p_field_get_offset(f);
        }
        if (cls_uasc && g_off_usc_lv) {
            void* f = p_class_get_field_from_name(cls_uasc, "_userSupportCharacterDict");
            if (f) g_off_uasc_dict = p_field_get_offset(f);
            void* m1 = p_class_get_method_from_name(cls_uasc, "GetUserSupportCharacter", 1);
            void* m2 = p_class_get_method_from_name(cls_uasc, "GetUserSupportCharacterList", 0);
            if (m1 && *(void**)m1 && g_off_uasc_dict) {
                plat_patch_jmp(*(void**)m1, (void*)hook_UASC_GetUserSupportCharacter);
            }
            if (m2 && *(void**)m2 && g_off_uasc_dict && p_m_get_ret_type && p_cls_from_type) {
                void* rt = p_m_get_ret_type(m2);
                g_cls_list_supp_char = rt ? p_cls_from_type(rt) : NULL;
                g_mi_list_supp_ctor  = g_cls_list_supp_char ? p_class_get_method_from_name(g_cls_list_supp_char, ".ctor", 0) : NULL;
                g_mi_list_supp_add   = g_cls_list_supp_char ? p_class_get_method_from_name(g_cls_list_supp_char, "Add", 1) : NULL;
                if (g_cls_list_supp_char && g_mi_list_supp_ctor && g_mi_list_supp_add) {
                    plat_patch_jmp(*(void**)m2, (void*)hook_UASC_GetUserSupportCharacterList);
                }
            }
            plat_log("[v6ui] Hooked UserAssetSupportCharacterDataStore (era Lv/Class/AdditionalLink/BP)");
        }

        // ClassUpUseCase.GetMasterClassCharacteristic
        void* cls_dsu   = p_class_from_name(app_img, "Domains.Utility.DataStore", "DataStoreUtility");
        void* cls_cuds  = p_class_from_name(app_img, "Domains.Master.DataStore", "ClassUpDataStore");
        void* cls_culpm = p_class_from_name(app_img, "Domains.Master.Model", "ClassUpLevelParameterModel");
        void* cls_sku   = p_class_from_name(app_img, "Domains.UseCase.Skill", "SkillUseCase");
        void* cls_cuuc  = p_class_from_name(app_img, "Domains.UseCase.ClassUp", "ClassUpUseCase");
        if (cls_dsu && cls_cuds && cls_culpm && cls_sku && cls_cuuc) {
            void* m_ds = p_class_get_method_from_name(cls_dsu, "GetClassUpDataStore", 0);
            void* m_lp = p_class_get_method_from_name(cls_cuds, "GetLevelParameterModel", 3);
            void* m_sa = p_class_get_method_from_name(cls_sku, "GetSkillAccessor", 2);
            void* f_sg = p_class_get_field_from_name(cls_culpm, "SkillGroupID");
            void* m_mc = p_class_get_method_from_name(cls_cuuc, "GetMasterClassCharacteristic", 3);
            if (m_ds && *(void**)m_ds) p_dsu_get_classup = (fn_dsu_getter)(*(void**)m_ds);
            if (m_lp && *(void**)m_lp) p_cu_get_lvl_param = (fn_cu_get_lvl_param)(*(void**)m_lp);
            if (m_sa && *(void**)m_sa) p_skill_get_acc = (fn_skill_get_acc)(*(void**)m_sa);
            if (f_sg) g_off_culpm_skill_grp_id = p_field_get_offset(f_sg);
            if (m_mc && *(void**)m_mc && p_dsu_get_classup && p_cu_get_lvl_param && p_skill_get_acc && g_off_culpm_skill_grp_id) {
                plat_patch_jmp(*(void**)m_mc, (void*)hook_ClassUpUseCase_GetMasterClassCharacteristic);
                plat_log("[v6ui] Hooked ClassUpUseCase.GetMasterClassCharacteristic (era class cap)");
            }
        }

        // EngageUseCase.IsEngageCompleteCharacter & GetSkillList
        void* cls_euc   = p_class_from_name(app_img, "Domains.UseCase.Engage", "EngageUseCase");
        void* cls_eds2  = p_class_from_name(app_img, "Domains.Master.DataStore", "EngageDataStore");
        void* cls_uapds = p_class_from_name(app_img, "Domains.User.Profile.DataStore", "UserAssetProfileDataStore");
        void* cls_upm   = p_class_from_name(app_img, "Domains.User.Profile.Model", "UserProfileModel");
        if (cls_dsu && cls_euc && cls_eds2 && cls_uapds && cls_upm) {
            void* m_ed = p_class_get_method_from_name(cls_dsu, "GetEngageDataStore", 0);
            void* m_pd = p_class_get_method_from_name(cls_dsu, "GetUserAssetProfileDataStore", 0);
            void* m_es = p_class_get_method_from_name(cls_eds2, "GetEngageSkillMasterList", 1);
            void* f_pr = p_class_get_field_from_name(cls_uapds, "_userProfile");
            void* f_el = p_class_get_field_from_name(cls_upm, "engagedCharacterIdList");
            if (m_ed && *(void**)m_ed) p_dsu_get_engage = (fn_dsu_getter)(*(void**)m_ed);
            if (m_pd && *(void**)m_pd) p_dsu_get_profile = (fn_dsu_getter)(*(void**)m_pd);
            if (m_es && *(void**)m_es) p_eds_get_skills = (fn_eds_get_skills)(*(void**)m_es);
            if (f_pr) g_off_uapds_profile = p_field_get_offset(f_pr);
            if (f_el) g_off_upm_engaged_list = p_field_get_offset(f_el);
            void* m_ic = p_class_get_method_from_name(cls_euc, "IsEngageCompleteCharacter", 1);
            void* m_gs = p_class_get_method_from_name(cls_euc, "GetSkillList", 1);
            if (m_ic && *(void**)m_ic && p_dsu_get_profile && g_off_uapds_profile && g_off_upm_engaged_list) {
                plat_patch_jmp(*(void**)m_ic, (void*)hook_EngageUseCase_IsEngageCompleteCharacter);
            }
            if (m_gs && *(void**)m_gs && p_dsu_get_engage && p_eds_get_skills && p_m_get_ret_type && p_cls_from_type) {
                void* rt = p_m_get_ret_type(m_gs);
                g_cls_list_engage_skill = rt ? p_cls_from_type(rt) : NULL;
                g_mi_list_engage_ctor   = g_cls_list_engage_skill ? p_class_get_method_from_name(g_cls_list_engage_skill, ".ctor", 0) : NULL;
                if (g_cls_list_engage_skill) {
                    plat_patch_jmp(*(void**)m_gs, (void*)hook_EngageUseCase_GetSkillList);
                }
            }
            plat_log("[v6ui] Hooked EngageUseCase.{IsEngageCompleteCharacter,GetSkillList} (era engage cap)");
        }

        // UserAssetEquipmentEnchantEffectDataStore.GetEquipmentEnchantEffectListByUserEquipmentId (Super Enchant filter)
        void* cls_uaee = p_class_from_name(app_img, "Domains.User.Equipment.DataStore", "UserAssetEquipmentEnchantEffectDataStore");
        void* cls_uee  = p_class_from_name(app_img, "Domains.User.Equipment.Model", "UserEquipmentEnchantEffect");
        if (cls_uaee && cls_uee) {
            void* f1 = p_class_get_field_from_name(cls_uaee, "_equipmentEnchantEffectList");
            void* f2 = p_class_get_field_from_name(cls_uee, "enumCharacterStatusType");
            if (f1) g_off_uaee_dict = p_field_get_offset(f1);
            if (f2) g_off_uee_status_type = p_field_get_offset(f2);
            void* m_ge = p_class_get_method_from_name(cls_uaee, "GetEquipmentEnchantEffectListByUserEquipmentId", 1);
            if (m_ge && *(void**)m_ge && g_off_uaee_dict && g_off_uee_status_type && p_m_get_ret_type && p_cls_from_type) {
                void* rt = p_m_get_ret_type(m_ge);
                g_cls_list_enchant      = rt ? p_cls_from_type(rt) : NULL;
                g_mi_list_enchant_ctor  = g_cls_list_enchant ? p_class_get_method_from_name(g_cls_list_enchant, ".ctor", 0) : NULL;
                g_mi_list_enchant_add   = g_cls_list_enchant ? p_class_get_method_from_name(g_cls_list_enchant, "Add", 1) : NULL;
                if (g_cls_list_enchant && g_mi_list_enchant_ctor && g_mi_list_enchant_add) {
                    plat_patch_jmp(*(void**)m_ge, (void*)hook_UAEE_GetEnchantListByEquipId);
                    plat_log("[v6ui] Hooked UserAssetEquipmentEnchantEffectDataStore (Super Enchant era filter)");
                }
            }
        }
    }

    // 5. EventDataStore.{GetOpenEventId,IsReEvent} & EventQuestTop/ReEvent context hooks
    void* cls_eds = p_class_from_name(app_img, "Domains.Master.DataStore", "EventDataStore");
    void* cls_evb = p_class_from_name(app_img, "Alter.UI", "EventQuestTopBehaviour");
    void* cls_rev = p_class_from_name(app_img, "Alter.UI", "ReEventQuestTopBehaviour");
    void* cls_rei = p_class_from_name(app_img, "Alter.UI", "ReEventIndexPageBehaviour");
    void* cls_emm = p_class_from_name(app_img, "Domains.Master.Model", "EventMasterModel");
    void* cls_cor = p_class_from_name(app_img, "System", "Core");
    void* cls_adx = p_class_from_name(app_img, "Common.Sound", "AlterAdx2Manager");
    void* cls_art = p_class_from_name(app_img, "Graphics.RenderTexture", "AlterRenderTextureController");
    g_cls_ev_top = cls_evb;
    g_cls_re_ev_top = cls_rev;
    if (cls_cor) g_mi_core_get_adx = p_class_get_method_from_name(cls_cor, "get_alterAdx2Manager", 0);
    if (cls_adx) g_mi_adx_play_bgm = p_class_get_method_from_name(cls_adx, "PlayBgm", 3);
    if (cls_art) g_mi_artc_dispose = p_class_get_method_from_name(cls_art, "Dispose", 0);
    if (cls_emm) {
        void* f;
        if ((f = p_class_get_field_from_name(cls_emm, "BgmResourceId"))) g_off_emm_bgm   = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_emm, "QuestGroupId")))  g_off_emm_qg_id = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_emm, "EventId")))       g_off_emm_ev_id = p_field_get_offset(f);
    }
    if (cls_eds) {
        void* m_oe = p_class_get_method_from_name(cls_eds, "GetOpenEventId", 1);
        if (m_oe && *(void**)m_oe) {
            plat_patch_jmp(*(void**)m_oe, (void*)hook_EventDataStore_GetOpenEventId);
            plat_log("[v6ui] Hooked EventDataStore.GetOpenEventId (all 125 events switchable)");
        }
        void* m_qg  = p_class_get_method_from_name(cls_eds, "GetEventMasterModeByQuestGroupId", 1);
        void* m_rem = p_class_get_method_from_name(cls_eds, "GetReEventMasterModel", 1);
        void* m_ire = p_class_get_method_from_name(cls_eds, "IsReEvent", 1);
        if (m_qg && *(void**)m_qg)   p_eds_get_by_qg    = (fn_eds_get_str1)(*(void**)m_qg);
        if (m_rem && *(void**)m_rem) p_eds_get_re_model = (fn_eds_get_str1)(*(void**)m_rem);
        if (m_ire && *(void**)m_ire && p_eds_get_by_qg && p_eds_get_re_model && g_off_emm_ev_id && g_off_emm_qg_id) {
            int ok = plat_patch_jmp(*(void**)m_ire, (void*)hook_EventDataStore_IsReEvent);
            plat_log("[v6ui] Hooked EventDataStore.IsReEvent ok=%d (active/re-event context separation)", ok);
        }
    }
    void* ev_bgm_addr = NULL;
    if (cls_evb) {
        void* f;
        if ((f = p_class_get_field_from_name(cls_evb, "_eventMaster")))                 g_off_ev_master         = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_evb, "ruleButton")))                   g_off_ev_rule_btn       = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_evb, "forgingInfoButton")))            g_off_ev_forge_info_btn = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_evb, "eventPlateDetailGroup")))        g_off_ev_plate_grp      = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_evb, "eventQuestButtonGroup")))        g_off_ev_btn_grp        = p_field_get_offset(f);
        if ((f = p_class_get_field_from_name(cls_evb, "_alterRenderTextureController"))) g_off_ev_artc          = p_field_get_offset(f);
        static const char* ev_btn_names[14] = {
            "ruleButton", "pickUpDetailButton", "equipmentDetailButton", "rewardButton",
            "exchangeButton", "forgingInfoButton", "forgingButton", "eventQuestButton",
            "eventStoryButton", "challengeQuestButton", "equipmentEventQuestButton",
            "goldEventQuestButton", "scoreAttackButton", "eventBonusButton"
        };
        g_off_ev_btns_cnt = 0;
        for (int i = 0; i < 14; i++) {
            void* bf = p_class_get_field_from_name(cls_evb, ev_btn_names[i]);
            if (bf) g_off_ev_btns[g_off_ev_btns_cnt++] = p_field_get_offset(bf);
        }
        g_mi_ev_setup  = p_class_get_method_from_name(cls_evb, "Setup", 0);
        g_mi_ev_dispbg = p_class_get_method_from_name(cls_evb, "DispBackground", 0);
        void* m_bgm = p_class_get_method_from_name(cls_evb, "PlayBgm", 0);
        void* m_od  = p_class_get_method_from_name(cls_evb, "OnDestroy", 0);
        if (m_bgm && *(void**)m_bgm) {
            ev_bgm_addr = *(void**)m_bgm;
            plat_patch_jmp(ev_bgm_addr, (void*)hook_EventQuestTop_PlayBgm);
        }
        if (m_od && *(void**)m_od && g_mi_ucb_ondestroy) plat_patch_jmp(*(void**)m_od, (void*)hook_EventQuestTop_OnDestroy);
    }
    if (cls_rev) {
        void* f = p_class_get_field_from_name(cls_rev, "_eventMaster");
        if (f) g_off_re_ev_master = p_field_get_offset(f);
        void* m_re_bgm = p_class_get_method_from_name(cls_rev, "PlayBgm", 0);
        if (m_re_bgm && *(void**)m_re_bgm) {
            void* re_bgm_addr = *(void**)m_re_bgm;
            if (re_bgm_addr != ev_bgm_addr) {
                int ok = plat_patch_jmp(re_bgm_addr, (void*)hook_EventQuestTop_PlayBgm);
                plat_log("[v6ui] Hooked ReEventQuestTopBehaviour.PlayBgm (distinct addr) ok=%d", ok);
            } else {
                plat_log("[v6ui] ReEventQuestTopBehaviour.PlayBgm ICF-merged with EventQuestTopBehaviour (class-dispatched)");
            }
        }
    }
    if (cls_rei && p_cls_get_nested && p_cls_get_name) {
        void* niter = NULL;
        void* ncls = NULL;
        while ((ncls = p_cls_get_nested(cls_rei, &niter)) != NULL) {
            const char* nn = p_cls_get_name(ncls);
            if (nn && strncmp(nn, "<OnLoaded>d__", 13) == 0) {
                void* ft = p_class_get_field_from_name(ncls, "<>4__this");
                if (ft) {
                    g_cls_re_ev_idx_onloaded = ncls;
                    g_off_re_idx_this = p_field_get_offset(ft);
                }
                break;
            }
        }
        void* m_ol = p_class_get_method_from_name(cls_rei, "OnLoaded", 0);
        if (m_ol && *(void**)m_ol && g_cls_re_ev_idx_onloaded && g_off_re_idx_this) {
            int ok = plat_patch_jmp(*(void**)m_ol, (void*)hook_ReEventIndexPage_OnLoaded);
            plat_log("[v6ui] Hooked ReEventIndexPageBehaviour.OnLoaded ok=%d (clears active-event ctx)", ok);
        }
    }

    // 6. Keep MyPage top-left BeginnerMission & LimitedMission entrances visible (0 red dots),
    //    and keep completed active LimitedMission groups visible as claimed inside LimitedMissionPageBehaviour.
    void* cls_mu = p_class_from_name(app_img, "Domains.UseCase.Mission", "MissionUseCase");
    if (cls_mu) {
        void* m1 = p_class_get_method_from_name(cls_mu, "IsBeginnerMissionDisp", 0);
        void* m2 = p_class_get_method_from_name(cls_mu, "IsLimitedMissionDisp", 0);
        if (m1 && *(void**)m1) plat_patch_ret1(*(void**)m1);
        if (m2 && *(void**)m2) plat_patch_ret1(*(void**)m2);
        int patched_lm_keep = 0;
        if (p_cls_get_nested && p_cls_get_name) {
            void* niter = NULL;
            void* ncls = NULL;
            while ((ncls = p_cls_get_nested(cls_mu, &niter)) != NULL) {
                const char* nn = p_cls_get_name(ncls);
                if (nn && strcmp(nn, "<>c") == 0) {
                    void* m3 = p_class_get_method_from_name(ncls, "<GetLimitedMissionPageInfoList>b__13_3", 1);
                    if (m3 && *(void**)m3) {
                        plat_patch_ret1(*(void**)m3);
                        patched_lm_keep = 1;
                    }
                    break;
                }
            }
        }
        plat_log("[v6ui] Hooked MissionUseCase Disp -> true, keepCompletedLimited=%d (0 red dots)", patched_lm_keep);
    }
}

void ingame_ui_bind_extra_symbols(void* il2cpp_lib) {
    if (!il2cpp_lib) return;
    p_cls_get_methods   = (fn_class_get_methods)plat_dlsym(il2cpp_lib, "il2cpp_class_get_methods");
    p_m_get_name        = (fn_method_get_name)plat_dlsym(il2cpp_lib, "il2cpp_method_get_name");
    p_m_get_pcnt        = (fn_method_get_param_count)plat_dlsym(il2cpp_lib, "il2cpp_method_get_param_count");
    p_m_get_param       = (fn_method_get_param)plat_dlsym(il2cpp_lib, "il2cpp_method_get_param");
    p_t_get_name        = (fn_type_get_name)plat_dlsym(il2cpp_lib, "il2cpp_type_get_name");
    p_il2_free          = (fn_il2cpp_free)plat_dlsym(il2cpp_lib, "il2cpp_free");
    p_cls_get_elem_cls  = (fn_class_get_elem_cls)plat_dlsym(il2cpp_lib, "il2cpp_class_get_element_class");
    p_cls_get_parent    = (fn_class_get_parent)plat_dlsym(il2cpp_lib, "il2cpp_class_get_parent");
    p_cls_is_vt         = (fn_class_is_vt)plat_dlsym(il2cpp_lib, "il2cpp_class_is_valuetype");
    p_arr_elem_size     = (fn_arr_elem_size)plat_dlsym(il2cpp_lib, "il2cpp_array_element_size");
    p_cls_arr_elem_size = (fn_cls_arr_elem_size)plat_dlsym(il2cpp_lib, "il2cpp_class_array_element_size");
    p_cls_inst_size     = (fn_cls_inst_size)plat_dlsym(il2cpp_lib, "il2cpp_class_instance_size");
    p_cls_get_nested    = (fn_class_get_nested_types)plat_dlsym(il2cpp_lib, "il2cpp_class_get_nested_types");
    p_cls_get_name      = (fn_class_get_name)plat_dlsym(il2cpp_lib, "il2cpp_class_get_name");
    p_m_get_ret_type    = (fn_method_get_ret_type)plat_dlsym(il2cpp_lib, "il2cpp_method_get_return_type");
    p_cls_from_type     = (fn_class_from_type)plat_dlsym(il2cpp_lib, "il2cpp_class_from_type");
    p_obj_unbox         = (fn_object_unbox)plat_dlsym(il2cpp_lib, "il2cpp_object_unbox");
    p_gch_new           = (fn_gchandle_new)plat_dlsym(il2cpp_lib, "il2cpp_gchandle_new");
    p_gch_new_weak      = (fn_gchandle_new_weak)plat_dlsym(il2cpp_lib, "il2cpp_gchandle_new_weakref");
    p_gch_get_target    = (fn_gchandle_get_target)plat_dlsym(il2cpp_lib, "il2cpp_gchandle_get_target");
    p_gch_free          = (fn_gchandle_free)plat_dlsym(il2cpp_lib, "il2cpp_gchandle_free");
}
