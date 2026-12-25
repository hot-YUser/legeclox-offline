package com.legeclo.offline.ui

import android.content.ContentResolver
import android.net.Uri
import com.legeclo.offline.CoreApiClient
import com.legeclo.offline.NativeHook
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleJsonParser
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.EditorCatalogData
import com.legeclo.offline.ui.model.OfflineConfigData
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.SaveInspector
import com.legeclo.offline.ui.model.TranslationsStatus
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException
import java.net.URLEncoder

private const val EXPORT_TIMEOUT_MS = 15_000

internal class ConsoleRepository(private val port: Int) {

    fun fetchStatusAndI18n(hasPerm: Boolean): Pair<ConsoleStatus, Map<String, String>> {
        val st = CoreApiClient.getJson(port, "/console/api/status")
        val cl = st.optJSONObject("config")?.optString("console_lang", "auto") ?: "auto"
        val loc = CoreApiClient.getJson(
            port,
            "/console/api/locales?lang=" + URLEncoder.encode(cl, "UTF-8"),
        )
        var parsed = ConsoleJsonParser.parseStatus(st, hasPerm)
        val needTransFetch = !parsed.translations.loaded ||
            parsed.translations.language != parsed.config.language
        if (needTransFetch) {
            val tr = fetchTranslationsStatus(parsed.config.language, parsed.translationMode)
            if (tr != null) {
                parsed = parsed.copy(translationMode = tr.mode, translations = tr)
            }
        }
        return parsed to ConsoleJsonParser.parseI18n(loc)
    }

    fun fetchTranslationsStatus(fallbackLang: String, fallbackMode: String = ""): TranslationsStatus? =
        try {
            val obj = CoreApiClient.getJson(port, "/console/api/translations/status")
            ConsoleJsonParser.parseTranslations(obj, fallbackLang, fallbackMode)
        } catch (_: IOException) {
            null
        } catch (_: JSONException) {
            null
        }

    fun performTranslationRequest(
        action: ConsoleAction,
        resolver: ContentResolver,
    ): CoreApiClient.HttpResult? = when (action) {
        is ConsoleAction.SetTranslationMode -> CoreApiClient.postJsonWithStatus(
            port,
            "/console/api/translations/mode",
            JSONObject().put("mode", action.mode).toString(),
        )
        ConsoleAction.SyncTranslations -> CoreApiClient.postJsonWithStatus(
            port,
            "/console/api/translations/sync",
            "{}",
        )
        is ConsoleAction.SaveCommunityTransUrl -> CoreApiClient.postJsonWithStatus(
            port,
            "/console/api/translations/config",
            JSONObject().put("community_trans_url", action.url).toString(),
        )
        is ConsoleAction.ImportTranslation -> importTranslationBytes(
            port = port,
            resolver = resolver,
            uri = action.uri,
            endpoint = "/console/api/translations/import?layer=community",
        )
        is ConsoleAction.ImportAiTranslation -> importTranslationBytes(
            port = port,
            resolver = resolver,
            uri = action.uri,
            endpoint = "/console/api/translations/import_ai",
        )
        is ConsoleAction.ClearTranslations -> CoreApiClient.postJsonWithStatus(
            port,
            "/console/api/translations/clear",
            JSONObject().put("layer", action.layer).toString(),
        )
        else -> null
    }

    fun fetchPacks(): PacksStatus =
        ConsoleJsonParser.parsePacks(CoreApiClient.getJson(port, "/console/api/packs/status"))

    fun postConfig(cur: OfflineConfigData, patch: JSONObject.() -> Unit) {
        val body = JSONObject().apply {
            put("language", cur.language)
            put("console_lang", cur.consoleLang)
            put("save_mode", cur.saveMode)
            put("skip_opening_movie", cur.skipOpeningMovie)
            put("auto_download", cur.autoDownload)
            put("social_server_url", cur.socialServerUrl)
            patch()
        }
        CoreApiClient.postJson(port, "/console/api/config", body.toString())
        NativeHook.syncConfig(
            body.optString("language", "ja"),
            true,
            body.optBoolean("skip_opening_movie", false),
        )
    }

    fun postJson(path: String, body: JSONObject) {
        CoreApiClient.postJson(port, path, body.toString())
    }

    fun performSlotAction(action: ConsoleAction): String? = when (action) {
        is ConsoleAction.CreateSlot -> {
            val b = JSONObject()
                .put("mode", action.mode)
                .put("name", action.name.trim())
                .put("switch", true)
            postJson("/console/api/slots/create", b)
            "msg_slot_created"
        }
        is ConsoleAction.SelectSlot -> {
            postJson("/console/api/slots/select", JSONObject().put("slot_id", action.slotId))
            "msg_slot_switched"
        }
        is ConsoleAction.DuplicateSlot -> {
            postJson("/console/api/slots/duplicate", JSONObject().put("slot_id", action.slotId))
            "msg_slot_duplicated"
        }
        is ConsoleAction.ToggleEconomy -> {
            val b = JSONObject().put("slot_id", action.slotId).put("economy_mode", action.nextEconomy)
            postJson("/console/api/slots/economy", b)
            "msg_economy_updated"
        }
        is ConsoleAction.RenameSlot -> {
            val trimmed = action.newName.trim()
            if (trimmed.isEmpty()) {
                null
            } else {
                val b = JSONObject().put("slot_id", action.slotId).put("name", trimmed)
                postJson("/console/api/slots/rename", b)
                "msg_saved"
            }
        }
        is ConsoleAction.ResetSlot -> {
            val b = JSONObject().put("slot_id", action.slotId).put("mode", action.mode)
            postJson("/console/api/slots/reset", b)
            "msg_reset_done"
        }
        is ConsoleAction.DeleteSlot -> {
            postJson("/console/api/slots/delete", JSONObject().put("slot_id", action.slotId))
            "msg_slot_deleted"
        }
        else -> null
    }

    fun fetchEditorData(slotId: String, existingCatalog: EditorCatalogData?): Pair<SaveInspector, EditorCatalogData> {
        val iObj = CoreApiClient.getJson(
            port,
            "/console/api/save/inspector?slot_id=" + URLEncoder.encode(slotId, "UTF-8"),
        )
        val cat = existingCatalog ?: ConsoleJsonParser.parseCatalog(
            CoreApiClient.getJson(port, "/console/api/save/catalog")
        )
        return ConsoleJsonParser.parseInspector(iObj) to cat
    }

    fun postSaveWithStatus(path: String, body: JSONObject): CoreApiClient.HttpResult =
        CoreApiClient.postJsonWithStatus(port, path, body.toString())

    fun exportSlot(resolver: ContentResolver, slotId: String, uri: Uri) {
        val raw = CoreApiClient.getBytes(
            port,
            "/console/api/slots/export?slot_id=" + URLEncoder.encode(slotId, "UTF-8"),
            EXPORT_TIMEOUT_MS,
        )
        resolver.openOutputStream(uri)?.use { os ->
            os.write(raw)
            os.flush()
        }
    }

    fun importSlot(resolver: ContentResolver, slotId: String, uri: Uri): Boolean {
        val bytes = resolver.openInputStream(uri)?.use { it.readBytes() } ?: return false
        CoreApiClient.postBytes(
            port,
            "/console/api/slots/import?slot_id=" + URLEncoder.encode(slotId, "UTF-8"),
            bytes,
        )
        return true
    }
}

private fun importTranslationBytes(
    port: Int,
    resolver: ContentResolver,
    uri: Uri,
    endpoint: String,
): CoreApiClient.HttpResult? {
    val bytes = resolver.openInputStream(uri)?.use { it.readBytes() } ?: return null
    return CoreApiClient.postRawBytesWithStatus(
        port,
        endpoint,
        bytes,
        "application/octet-stream",
    )
}
