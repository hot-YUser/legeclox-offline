package com.legeclo.offline.ui.model

import android.net.Uri
import androidx.compose.runtime.Immutable
import org.json.JSONArray
import org.json.JSONObject

private const val DEFAULT_PORT = 18592
private const val DEFAULT_HTTP_STATUS = 200
private const val MAX_RECENT_LOGS = 30
private const val DEFAULT_TUTORIAL_STAGE = 100
private const val TOTAL_OFFICIAL_CHARS = 439
private const val DEFAULT_CHAR_RARITY = 4
private const val DEFAULT_ITEM_MAX = 9_999_999

@Immutable
data class OfflineConfigData(
    val language: String = "ja",
    val consoleLang: String = "auto",
    val saveMode: String = "full_max",
    val skipOpeningMovie: Boolean = false,
    val socialServerUrl: String = "",
)

@Immutable
data class SlotSummary(
    val id: String,
    val name: String,
    val mode: String,
    val economyMode: String,
    val playerName: String,
    val rank: Int,
    val masterRank: Int,
    val mainPart: Int,
    val mainChapter: Int,
    val mainChars: Int,
    val suppChars: Int,
    val active: Boolean,
    val updatedAt: Long = 0L,
)

@Immutable
data class PackEntry(
    val id: String,
    val file: String = "",
    val platform: String = "",
    val lang: String = "",
    val label: String = "",
    val sizeBytes: Long = 0L,
    val fileCount: Int = 0,
    val installed: Boolean = false,
)

@Immutable
data class PacksStatus(
    val state: String = "idle",
    val ready: Boolean = false,
    val legacyAssets: Boolean = false,
    val currentPack: String = "",
    val activePackLabel: String = "",
    val activePackProgress: Double = 0.0,
    val installedPacks: Int = 0,
    val totalPacks: Int = 0,
    val installedBytes: Long = 0L,
    val overallDownloadedBytes: Long = 0L,
    val overallTotalBytes: Long = 0L,
    val remainingBytes: Long = 0L,
    val doneBytes: Long = 0L,
    val totalBytes: Long = 0L,
    val speedBps: Long = 0L,
    val etaSeconds: Long = -1L,
    val error: String = "",
    val packs: List<PackEntry> = emptyList(),
)

@Immutable
data class LogEntry(
    val time: String,
    val method: String,
    val path: String,
    val status: Int,
)

@Immutable
data class TranslationPackInfo(
    val installed: Boolean = false,
    val source: String = "none",
    val version: String = "",
    val scenarioFiles: Int = 0,
    val scenarioLines: Int = 0,
    val masterCells: Int = 0,
    val gachaFields: Int = 0,
    val updatedAt: String = "",
) {
    val totalEntries: Int
        get() = scenarioLines + masterCells + gachaFields
}

@Immutable
data class TranslationCoverage(
    val officialPct: Double = 0.0,
    val humanEntries: Int = 0,
    val aiEntries: Int = 0,
    val totalMissing: Int = 0,
    val effectivePct: Double = 0.0,
)

@Immutable
data class TranslationsStatus(
    val loaded: Boolean = false,
    val language: String = "ja",
    val supported: Boolean = false,
    val mode: String = "ai",
    val configuredMode: String = "",
    val communityUrl: String = "",
    val aiPack: TranslationPackInfo = TranslationPackInfo(),
    val communityPack: TranslationPackInfo = TranslationPackInfo(),
    val coverage: TranslationCoverage = TranslationCoverage(),
)

@Immutable
data class ConsoleStatus(
    val coreReady: Boolean = false,
    val hasStoragePermission: Boolean = true,
    val port: Int = DEFAULT_PORT,
    val resolvedConsoleLang: String = "zh-TW",
    val config: OfflineConfigData = OfflineConfigData(),
    val economyMode: String = "sandbox",
    val rank: Int = 1,
    val masterRank: Int = 0,
    val mainPart: Int = 0,
    val mainChapter: Int = 0,
    val tutorialDone: Boolean = true,
    val mainChars: Int = 0,
    val suppChars: Int = 0,
    val stories: Int = 0,
    val activeSlotId: String = "",
    val saveDir: String = "",
    val assetsRoot: String = "",
    val assetsReady: Boolean = false,
    val slots: List<SlotSummary> = emptyList(),
    val packs: PacksStatus = PacksStatus(),
    val translationMode: String = "",
    val translations: TranslationsStatus = TranslationsStatus(),
    val logs: List<LogEntry> = emptyList(),
)

@Immutable
data class UnlockRule(
    val unlocked: Boolean,
    val reqPart: Int,
    val reqChapter: Int,
    val reqRank: Int,
    val label: String,
)

@Immutable
data class OwnedCharState(
    val id: String,
    val isSupport: Boolean,
    val level: Int,
    val breakLimit: Int,
    val favorability: Int,
    val classLevel: Int,
    val boardMax: Int,
    val engaged: Boolean,
)

@Immutable
data class SaveInspector(
    val slotId: String = "",
    val slotName: String = "",
    val slotMode: String = "full_max",
    val economyMode: String = "sandbox",
    val canUndo: Boolean = false,
    val tutorialDone: Boolean = true,
    val tutorialStage: Int = DEFAULT_TUTORIAL_STAGE,
    val playerRank: Int = 1,
    val masterRank: Int = 0,
    val charLevelCap: Int = 1,
    val mainPart: Int = 0,
    val mainChapter: Int = 0,
    val worldMapNodeId: String = "1",
    val towerHighestFloor: Int = 0,
    val activeLegendPass: Boolean = false,
    val mainCharsCount: Int = 0,
    val suppCharsCount: Int = 0,
    val totalChars: Int = TOTAL_OFFICIAL_CHARS,
    val equipmentsCount: Int = 0,
    val amuletsCount: Int = 0,
    val subQuestsCount: Int = 0,
    val spQuestsCount: Int = 0,
    val eventQuestsCount: Int = 0,
    val memoryBookLvAvg: Int = 0,
    val legendMasteryGroups: Int = 0,
    val tenmeiMaxLv: Int = 0,
    val masterMasteryLv: Int = 0,
    val freeStone: Int = 0,
    val gold: Int = 0,
    val unlocks: Map<String, UnlockRule> = emptyMap(),
    val ownedChars: Map<String, OwnedCharState> = emptyMap(),
    val itemAmounts: Map<String, Int> = emptyMap(),
)

@Immutable
data class EditorCharMeta(
    val id: String,
    val isSupport: Boolean,
    val rarity: Int,
    val ver: String,
    val engageable: Boolean,
    val ja: String,
    val tw: String,
    val en: String,
) {
    fun localizedName(lang: String): String = when (lang) {
        "ja" -> ja.ifEmpty { tw }
        "en" -> en.ifEmpty { ja }
        else -> tw.ifEmpty { ja }
    }
}

@Immutable
data class EditorChapterMeta(
    val part: Int,
    val chapter: Int,
    val nodeId: String,
    val ja: String,
    val tw: String,
    val en: String,
) {
    fun localizedName(lang: String): String = when (lang) {
        "ja" -> ja.ifEmpty { tw }
        "en" -> en.ifEmpty { ja }
        else -> tw.ifEmpty { ja }
    }
}

@Immutable
data class EditorItemMeta(
    val id: String,
    val group: String,
    val rarity: Int,
    val max: Int,
    val ja: String,
    val tw: String,
    val en: String,
) {
    fun localizedName(lang: String): String = when (lang) {
        "ja" -> ja.ifEmpty { tw }
        "en" -> en.ifEmpty { ja }
        else -> tw.ifEmpty { ja }
    }
}

@Immutable
data class EditorCatalogData(
    val chars: List<EditorCharMeta> = emptyList(),
    val chapters: List<EditorChapterMeta> = emptyList(),
    val items: List<EditorItemMeta> = emptyList(),
)

enum class PrimaryTab { HOME, SAVES, ASSETS }

enum class ConsoleRoute { MAIN, SETTINGS, SAVE_EDITOR }

@Immutable
data class ConsoleHostCallbacks(
    val onGrantStorage: () -> Unit,
    val onLaunchGame: () -> Unit,
    val onExportSlot: (String) -> Unit,
    val onImportSlot: (String) -> Unit,
    val onImportTranslation: () -> Unit,
    val onImportAiTranslation: () -> Unit,
    val onGameLanguageChanged: (String) -> Unit,
)

sealed interface ConsoleUiEvent {
    data object RelaunchProcess : ConsoleUiEvent
    data class ShowErrorToast(val message: String) : ConsoleUiEvent
}

sealed interface ConsoleAction {
    data class SelectTab(val tab: PrimaryTab) : ConsoleAction
    data object OpenSettings : ConsoleAction
    data object NavigateBack : ConsoleAction
    data class OpenSaveEditor(val slotId: String?) : ConsoleAction
    data class UpdateConfig(val patch: JSONObject.() -> Unit) : ConsoleAction
    data class ChangeGameLanguage(val langCode: String, val needsProcessRestart: Boolean) : ConsoleAction
    data class CreateSlot(val mode: String, val name: String) : ConsoleAction
    data class SelectSlot(val slotId: String) : ConsoleAction
    data class DuplicateSlot(val slotId: String) : ConsoleAction
    data class ToggleEconomy(val slotId: String, val nextEconomy: String) : ConsoleAction
    data class RenameSlot(val slotId: String, val newName: String) : ConsoleAction
    data class ResetSlot(val slotId: String, val mode: String) : ConsoleAction
    data class DeleteSlot(val slotId: String) : ConsoleAction
    data object StartPackDownload : ConsoleAction
    data object CancelPackDownload : ConsoleAction
    data class SetTranslationMode(val mode: String) : ConsoleAction
    data object SyncTranslations : ConsoleAction
    data class SaveCommunityTransUrl(val url: String) : ConsoleAction
    data object RefreshTranslations : ConsoleAction
    data class ImportTranslation(val uri: Uri) : ConsoleAction
    data class ImportAiTranslation(val uri: Uri) : ConsoleAction
    data class ClearTranslations(val layer: String) : ConsoleAction
    data class MutateSave(val op: String, val params: JSONObject, val autoUnlock: Boolean) : ConsoleAction
    data object UndoSaveEdit : ConsoleAction
}

@Immutable
data class ConsoleUiState(
    val route: ConsoleRoute = ConsoleRoute.MAIN,
    val tab: PrimaryTab = PrimaryTab.HOME,
    val loading: Boolean = true,
    val busy: Boolean = false,
    val status: ConsoleStatus = ConsoleStatus(),
    val i18n: Map<String, String> = emptyMap(),
    val inspector: SaveInspector? = null,
    val catalog: EditorCatalogData? = null,
    val snackbarMessage: String? = null,
) {
    fun t(key: String, fallback: String = key): String = i18n[key].orEmpty().ifEmpty { fallback }
}

internal object ConsoleJsonParser {
    fun parseStatus(obj: JSONObject, hasPerm: Boolean): ConsoleStatus {
        val cfgObj = obj.optJSONObject("config") ?: JSONObject()
        val cfg = OfflineConfigData(
            language = cfgObj.optString("language", "ja"),
            consoleLang = cfgObj.optString("console_lang", "auto"),
            saveMode = cfgObj.optString("save_mode", "full_max"),
            skipOpeningMovie = cfgObj.optBoolean("skip_opening_movie", false),
            socialServerUrl = cfgObj.optString("social_server_url", ""),
        )
        val translationMode = obj.optString("translation_mode", "")
        val translations = parseTranslations(
            obj = obj.optJSONObject("translations"),
            fallbackLang = cfg.language,
            fallbackMode = translationMode,
        )
        return ConsoleStatus(
            coreReady = true,
            hasStoragePermission = hasPerm,
            port = obj.optInt("port", DEFAULT_PORT),
            resolvedConsoleLang = obj.optString("resolved_console_lang", "zh-TW"),
            config = cfg,
            economyMode = obj.optString("economy_mode", "sandbox"),
            rank = obj.optInt("rank", 1),
            masterRank = obj.optInt("master_rank", 0),
            mainPart = obj.optInt("main_part", 0),
            mainChapter = obj.optInt("main_chapter", 0),
            tutorialDone = obj.optBoolean("tutorial_done", true),
            mainChars = obj.optInt("main_chars", 0),
            suppChars = obj.optInt("supp_chars", 0),
            stories = obj.optInt("stories", 0),
            activeSlotId = obj.optString("active_slot_id", ""),
            saveDir = obj.optString("save_dir", ""),
            assetsRoot = obj.optString("assets_root", ""),
            assetsReady = if (obj.has("assets_ready")) {
                obj.optBoolean("assets_ready", false)
            } else {
                obj.optBoolean("assets_base", false)
            },
            slots = parseSlots(obj.optJSONArray("slots")),
            packs = parsePacks(obj.optJSONObject("packs")),
            translationMode = translationMode.ifEmpty { translations.mode },
            translations = translations,
            logs = parseLogs(obj.optJSONArray("logs")),
        )
    }

    fun parseTranslations(
        obj: JSONObject?,
        fallbackLang: String = "ja",
        fallbackMode: String = "",
    ): TranslationsStatus {
        if (obj == null) {
            return TranslationsStatus(
                loaded = false,
                language = fallbackLang,
                supported = fallbackLang == "zh-TW" || fallbackLang == "en",
                mode = fallbackMode.ifEmpty { "ai" },
            )
        }
        val lang = obj.optString("language", fallbackLang).ifEmpty { fallbackLang }
        val mode = obj.optString("mode", fallbackMode).ifEmpty { fallbackMode.ifEmpty { "ai" } }
        return TranslationsStatus(
            loaded = true,
            language = lang,
            supported = obj.optBoolean("supported", lang == "zh-TW" || lang == "en"),
            mode = mode,
            configuredMode = obj.optString("configured_mode", ""),
            communityUrl = obj.optString("community_url", ""),
            aiPack = parseTranslationPack(obj.optJSONObject("ai_pack")),
            communityPack = parseTranslationPack(obj.optJSONObject("community_pack")),
            coverage = parseTranslationCoverage(obj.optJSONObject("coverage")),
        )
    }

    private fun parseSlots(arr: JSONArray?): List<SlotSummary> {
        if (arr == null) return emptyList()
        return buildList(arr.length()) {
            for (i in 0 until arr.length()) {
                val s = arr.optJSONObject(i) ?: continue
                add(
                    SlotSummary(
                        id = s.optString("id"),
                        name = s.optString("name"),
                        mode = s.optString("mode", "full_max"),
                        economyMode = s.optString("economy_mode", "sandbox"),
                        playerName = s.optString("player_name"),
                        rank = s.optInt("rank", 1),
                        masterRank = s.optInt("master_rank", 0),
                        mainPart = s.optInt("main_part", 0),
                        mainChapter = s.optInt("main_chapter", 0),
                        mainChars = s.optInt("main_chars", 0),
                        suppChars = s.optInt("supp_chars", 0),
                        active = s.optBoolean("active", false),
                        updatedAt = s.optLong("updated_at", 0L),
                    )
                )
            }
        }
    }

    fun parsePacks(obj: JSONObject?): PacksStatus {
        if (obj == null) return PacksStatus()
        val arr = obj.optJSONArray("packs")
        val list = buildList {
            if (arr != null) {
                for (i in 0 until arr.length()) {
                    val p = arr.optJSONObject(i) ?: continue
                    add(
                        PackEntry(
                            id = p.optString("id"),
                            file = p.optString("file"),
                            platform = p.optString("platform"),
                            lang = p.optString("lang"),
                            label = p.optString("label"),
                            sizeBytes = p.optLong("size", 0L),
                            fileCount = p.optInt("file_count", 0),
                            installed = p.optBoolean("installed", false),
                        )
                    )
                }
            }
        }
        val computedTotalBytes = list.sumOf { it.sizeBytes }
        val computedInstalledBytes = list.filter { it.installed }.sumOf { it.sizeBytes }
        val overallTotalBytes = obj.optLong("overall_total_bytes", computedTotalBytes)
        val installedBytes = obj.optLong("installed_bytes", computedInstalledBytes)
        val defaultRemaining = (overallTotalBytes - installedBytes).coerceAtLeast(0L)
        return PacksStatus(
            state = obj.optString("state", "idle"),
            ready = obj.optBoolean("ready", obj.optBoolean("base_ready", false)),
            legacyAssets = obj.optBoolean("legacy_assets", false),
            currentPack = obj.optString("active_pack", ""),
            activePackLabel = obj.optString("active_pack_label", ""),
            activePackProgress = safeOptDouble(obj, "active_pack_progress").coerceIn(0.0, 1.0),
            installedPacks = obj.optInt("installed_packs", list.count { it.installed }),
            totalPacks = obj.optInt("total_packs", list.size),
            installedBytes = installedBytes,
            overallDownloadedBytes = obj.optLong("overall_downloaded_bytes", installedBytes),
            overallTotalBytes = overallTotalBytes,
            remainingBytes = obj.optLong("remaining_bytes", defaultRemaining),
            doneBytes = obj.optLong("downloaded_bytes", 0L),
            totalBytes = obj.optLong("total_bytes", 0L),
            speedBps = obj.optLong("speed_bps", 0L),
            etaSeconds = obj.optLong("eta_seconds", -1L),
            error = obj.optString("error", ""),
            packs = list,
        )
    }

    private fun parseLogs(arr: JSONArray?): List<LogEntry> {
        if (arr == null) return emptyList()
        val start = (arr.length() - MAX_RECENT_LOGS).coerceAtLeast(0)
        return buildList {
            for (i in arr.length() - 1 downTo start) {
                val l = arr.optJSONObject(i) ?: continue
                add(
                    LogEntry(
                        time = l.optString("time"),
                        method = l.optString("method"),
                        path = l.optString("path"),
                        status = l.optInt("status", DEFAULT_HTTP_STATUS),
                    )
                )
            }
        }
    }

    fun parseI18n(obj: JSONObject): Map<String, String> = buildMap {
        val keys = obj.keys()
        while (keys.hasNext()) {
            val k = keys.next()
            put(k, obj.optString(k, ""))
        }
    }

    fun parseInspector(obj: JSONObject): SaveInspector {
        val counts = obj.optJSONObject("counts") ?: JSONObject()
        val cur = obj.optJSONObject("currencies") ?: JSONObject()
        return SaveInspector(
            slotId = obj.optString("slot_id"),
            slotName = obj.optString("slot_name"),
            slotMode = obj.optString("slot_mode", "full_max"),
            economyMode = obj.optString("economy_mode", "sandbox"),
            canUndo = obj.optBoolean("can_undo", false),
            tutorialDone = obj.optBoolean("tutorial_done", true),
            tutorialStage = obj.optInt("tutorial_stage", DEFAULT_TUTORIAL_STAGE),
            playerRank = obj.optInt("player_rank", 1),
            masterRank = obj.optInt("master_rank", 0),
            charLevelCap = obj.optInt("char_level_cap", 1),
            mainPart = obj.optInt("main_part", 0),
            mainChapter = obj.optInt("main_chapter", 0),
            worldMapNodeId = obj.optString("world_map_node_id", "1"),
            towerHighestFloor = obj.optInt("tower_highest_floor", 0),
            activeLegendPass = obj.optBoolean("active_legend_pass", false),
            mainCharsCount = counts.optInt("main_chars", 0),
            suppCharsCount = counts.optInt("supp_chars", 0),
            totalChars = counts.optInt("total_chars", TOTAL_OFFICIAL_CHARS),
            equipmentsCount = counts.optInt("equipments", 0),
            amuletsCount = counts.optInt("amulets", 0),
            subQuestsCount = counts.optInt("sub_quests", 0),
            spQuestsCount = counts.optInt("sp_quests", 0),
            eventQuestsCount = counts.optInt("event_quests", 0),
            memoryBookLvAvg = counts.optInt("memory_book_lv_avg", 0),
            legendMasteryGroups = counts.optInt("legend_mastery_groups", 0),
            tenmeiMaxLv = counts.optInt("tenmei_max_lv", 0),
            masterMasteryLv = counts.optInt("master_mastery_lv", 0),
            freeStone = cur.optInt("free_stone", 0),
            gold = cur.optInt("gold", 0),
            unlocks = parseUnlocks(obj.optJSONObject("unlocks")),
            ownedChars = parseOwnedChars(obj.optJSONArray("owned_chars")),
            itemAmounts = parseItemAmounts(obj.optJSONObject("item_amounts")),
        )
    }

    private fun parseUnlocks(unlocksObj: JSONObject?): Map<String, UnlockRule> {
        if (unlocksObj == null) return emptyMap()
        return buildMap {
            val keys = unlocksObj.keys()
            while (keys.hasNext()) {
                val k = keys.next()
                val u = unlocksObj.optJSONObject(k) ?: continue
                put(
                    k,
                    UnlockRule(
                        unlocked = u.optBoolean("unlocked", false),
                        reqPart = u.optInt("req_part", 0),
                        reqChapter = u.optInt("req_chapter", 0),
                        reqRank = u.optInt("req_rank", 0),
                        label = u.optString("label", k),
                    )
                )
            }
        }
    }

    private fun parseOwnedChars(ownedArr: JSONArray?): Map<String, OwnedCharState> {
        if (ownedArr == null) return emptyMap()
        return buildMap {
            for (i in 0 until ownedArr.length()) {
                val c = ownedArr.optJSONObject(i) ?: continue
                val id = c.optString("id")
                if (id.isNotEmpty()) {
                    put(
                        id,
                        OwnedCharState(
                            id = id,
                            isSupport = c.optBoolean("is_support", false),
                            level = c.optInt("level", 1),
                            breakLimit = c.optInt("break_limit", 1),
                            favorability = c.optInt("favorability", 1),
                            classLevel = c.optInt("class_level", 0),
                            boardMax = c.optInt("board_max", 0),
                            engaged = c.optBoolean("engaged", false),
                        )
                    )
                }
            }
        }
    }

    private fun parseItemAmounts(itemsObj: JSONObject?): Map<String, Int> {
        if (itemsObj == null) return emptyMap()
        return buildMap {
            val keys = itemsObj.keys()
            while (keys.hasNext()) {
                val k = keys.next()
                put(k, itemsObj.optInt(k, 0))
            }
        }
    }

    fun parseCatalog(obj: JSONObject): EditorCatalogData {
        val cArr = obj.optJSONArray("chars")
        val chars = buildList {
            if (cArr != null) {
                for (i in 0 until cArr.length()) {
                    val c = cArr.optJSONObject(i) ?: continue
                    add(
                        EditorCharMeta(
                            id = c.optString("id"),
                            isSupport = c.optBoolean("is_support", false),
                            rarity = c.optInt("rarity", DEFAULT_CHAR_RARITY),
                            ver = c.optString("ver", "1.0.0"),
                            engageable = c.optBoolean("engageable", false),
                            ja = c.optString("ja"),
                            tw = c.optString("tw"),
                            en = c.optString("en"),
                        )
                    )
                }
            }
        }
        val chArr = obj.optJSONArray("main_chapters")
        val chapters = buildList {
            if (chArr != null) {
                for (i in 0 until chArr.length()) {
                    val c = chArr.optJSONObject(i) ?: continue
                    add(
                        EditorChapterMeta(
                            part = c.optInt("part", 1),
                            chapter = c.optInt("chapter", 1),
                            nodeId = c.optString("node_id"),
                            ja = c.optString("ja"),
                            tw = c.optString("tw"),
                            en = c.optString("en"),
                        )
                    )
                }
            }
        }
        val iArr = obj.optJSONArray("items")
        val items = buildList {
            if (iArr != null) {
                for (i in 0 until iArr.length()) {
                    val it = iArr.optJSONObject(i) ?: continue
                    add(
                        EditorItemMeta(
                            id = it.optString("id"),
                            group = it.optString("group", "other"),
                            rarity = it.optInt("rarity", 1),
                            max = it.optInt("max", DEFAULT_ITEM_MAX),
                            ja = it.optString("ja"),
                            tw = it.optString("tw"),
                            en = it.optString("en"),
                        )
                    )
                }
            }
        }
        return EditorCatalogData(chars = chars, chapters = chapters, items = items)
    }
}

private fun parseTranslationPack(obj: JSONObject?): TranslationPackInfo {
    if (obj == null) return TranslationPackInfo()
    return TranslationPackInfo(
        installed = obj.optBoolean("installed", false),
        source = obj.optString("source", "none"),
        version = obj.optString("version", ""),
        scenarioFiles = obj.optInt("scenario_files", 0),
        scenarioLines = obj.optInt("scenario_lines", 0),
        masterCells = obj.optInt("master_cells", 0),
        gachaFields = obj.optInt("gacha_fields", 0),
        updatedAt = obj.optString("updated_at", ""),
    )
}

private fun parseTranslationCoverage(obj: JSONObject?): TranslationCoverage {
    if (obj == null) return TranslationCoverage()
    return TranslationCoverage(
        officialPct = safeOptDouble(obj, "official_pct"),
        humanEntries = obj.optInt("human_entries", 0),
        aiEntries = obj.optInt("ai_entries", 0),
        totalMissing = obj.optInt("total_missing", 0),
        effectivePct = safeOptDouble(obj, "effective_pct"),
    )
}

private fun safeOptDouble(obj: JSONObject, key: String): Double =
    obj.optDouble(key, 0.0).let { if (it.isNaN()) 0.0 else it }
