#ifndef LEGECLO_HOOK_PLATFORM_H
#define LEGECLO_HOOK_PLATFORM_H

#include <stddef.h>
#include <stdint.h>

#ifdef _WIN32
#define STRCASECMP  _stricmp
#define STRNCASECMP _strnicmp
#else
#include <strings.h>
#define STRCASECMP  strcasecmp
#define STRNCASECMP strncasecmp
#endif

typedef struct {
    int  port;
    char lang[32];
    int  hide_red_dots;
    int  skip_opening_movie;
    char platform[16];      // "winr" or "dgs"
    char assets_root[512];  // unified .lcpack root (common/, winr/ or dgs/)
    char archive_dir[512];  // legacy read-only archive / shared root
    char data_dir[512];     // legacy repo root (dev generated/{winr,dgs}_overlay & core_lang)
    char local_res_dir[640];// game-local writable resource dir
} HookConfig;

extern HookConfig g_hcfg;

// ---- Shared IL2CPP runtime reflection bindings ----
typedef void* (*fn_domain_get)(void);
typedef void** (*fn_domain_get_assemblies)(void* domain, size_t* size);
typedef void* (*fn_assembly_get_image)(void* assembly);
typedef const char* (*fn_image_get_name)(void* image);
typedef void* (*fn_class_from_name)(void* image, const char* ns, const char* name);
typedef void* (*fn_class_get_nested_types)(void* klass, void** iter);
typedef const char* (*fn_class_get_name)(void* klass);
typedef void* (*fn_class_get_method_from_name)(void* klass, const char* name, int args_count);
typedef void* (*fn_class_get_methods)(void* klass, void** iter);
typedef const char* (*fn_method_get_name)(void* method);
typedef uint32_t (*fn_method_get_param_count)(void* method);
typedef void* (*fn_method_get_param)(void* method, uint32_t idx);
typedef char* (*fn_type_get_name)(void* type);
typedef void (*fn_il2cpp_free)(void* ptr);
typedef void* (*fn_class_get_field_from_name)(void* klass, const char* name);
typedef size_t (*fn_field_get_offset)(void* field);
typedef void* (*fn_string_new)(const char* str);
typedef void* (*fn_string_new_utf16)(const uint16_t* text, int32_t len);
typedef uint16_t* (*fn_string_chars)(void* str);
typedef int32_t (*fn_string_length)(void* str);
typedef void* (*fn_object_get_class)(void* obj);
typedef void* (*fn_object_new)(void* klass);
typedef void* (*fn_class_get_type)(void* klass);
typedef void* (*fn_type_get_object)(void* type);
typedef void* (*fn_runtime_invoke)(void* method, void* obj, void** params, void** exc);
typedef void* (*fn_comp_get_go)(void* comp, void* method);
typedef void (*fn_go_set_active)(void* go, uint8_t active, void* method);

extern fn_class_from_name p_class_from_name;
extern fn_class_get_method_from_name p_class_get_method_from_name;
extern fn_class_get_field_from_name p_class_get_field_from_name;
extern fn_field_get_offset p_field_get_offset;
extern fn_string_new p_string_new;
extern fn_string_new_utf16 p_string_new_utf16;
extern fn_string_chars p_string_chars;
extern fn_string_length p_string_length;
extern fn_object_get_class p_object_get_class;
extern fn_object_new p_object_new;
extern fn_class_get_type p_class_get_type;
extern fn_type_get_object p_type_get_object;
extern fn_runtime_invoke p_runtime_invoke;
extern fn_comp_get_go p_comp_get_go;
extern fn_go_set_active p_go_set_active;

// ---- Shared IL2CPP helpers & hook installers ----
void* hook_common_find_image(const char* target_name);
void  hook_common_install_all(void* il2cpp_lib);
int   hook_common_is_installed(void);
int   hook_common_str_to_utf8(void* il2cpp_str, char* out, size_t out_sz);
void  hook_common_on_battle_setup(void);
void  ingame_ui_bind_extra_symbols(void* il2cpp_lib);
void  ingame_ui_install_hooks(void* app_img, void* core_img);

// ---- Platform primitives implemented by windows_hook/version.c & android_hook/v6hook.c ----
void  plat_log(const char* fmt, ...);
void* plat_dlsym(void* lib, const char* name);
int   plat_patch_jmp(void* target, void* detour);
int   plat_patch_hook(void* target, void* detour, void** orig_out);
int   plat_patch_ret0(void* target);
int   plat_patch_ret1(void* target);
int   plat_patch_ret_null(void* target);
int   plat_patch_ret_void(void* target);
int   plat_file_exists(const char* path);
void  plat_delete_file(const char* path);
void  plat_open_console(void);
int   plat_http_local(const char* method, const char* path, const char* body_json, char* resp_buf, size_t resp_cap);
int   plat_http_post_bin(const char* path, const uint8_t* in_body, size_t in_len, uint8_t** out_body, size_t* out_len);
void  plat_install_os_hooks(void* app_img);

#endif // LEGECLO_HOOK_PLATFORM_H
