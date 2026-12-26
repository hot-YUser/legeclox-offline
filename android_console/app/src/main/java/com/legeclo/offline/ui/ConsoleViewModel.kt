package com.legeclo.offline.ui

import android.app.Application
import android.content.ContentResolver
import android.net.Uri
import android.util.Log
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.legeclo.offline.OfflineBootstrap
import com.legeclo.offline.OfflineConfig
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleJsonParser
import com.legeclo.offline.ui.model.ConsoleRoute
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiEvent
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.TranslationsStatus
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException

class ConsoleViewModel(app: Application) : AndroidViewModel(app) {
    private val repo = ConsoleRepository(OfflineConfig.resolvePort(app))
    private val _state = MutableStateFlow(ConsoleUiState())
    val state: StateFlow<ConsoleUiState> = _state.asStateFlow()

    private val _events = Channel<ConsoleUiEvent>(Channel.BUFFERED)
    val events: Flow<ConsoleUiEvent> = _events.receiveAsFlow()

    private var packPollJob: Job? = null
    private var langSwitchJob: Job? = null
    private var lastReportedPackErrorSig: String = ""

    fun bootstrapAndRefresh(forceRestartCore: Boolean = false) {
        viewModelScope.launch {
            val ctx = getApplication<Application>()
            val hasPerm = OfflineConfig.hasStorageAccess()
            _state.update { it.copy(loading = true) }
            withContext(Dispatchers.IO) {
                OfflineBootstrap.bindCoreService(ctx, forceRestartCore)
                OfflineBootstrap.ensureCoreReady(ctx, CORE_READY_TIMEOUT_MS)
            }
            refreshInternal(hasPerm)
        }
    }

    fun refreshQuietly() {
        viewModelScope.launch { refreshInternal(OfflineConfig.hasStorageAccess()) }
    }

    fun clearSnackbar() {
        _state.update { it.copy(snackbarMessage = null) }
    }

    fun dispatch(action: ConsoleAction) {
        when {
            action is ConsoleAction.SelectTab -> _state.update { it.copy(tab = action.tab, route = ConsoleRoute.MAIN) }
            action is ConsoleAction.OpenSettings -> _state.update { it.copy(route = ConsoleRoute.SETTINGS) }
            action is ConsoleAction.NavigateBack -> {
                _state.update { it.copy(route = ConsoleRoute.MAIN) }
                refreshQuietly()
            }
            action is ConsoleAction.OpenSaveEditor -> openSaveEditor(action.slotId)
            action is ConsoleAction.UpdateConfig -> launchAction("msg_saved") {
                repo.postConfig(_state.value.status.config, action.patch)
                "msg_saved"
            }
            action is ConsoleAction.ChangeGameLanguage -> {
                langSwitchJob = maybeLaunchGameLanguageChange(
                    currentJob = langSwitchJob,
                    ctx = LanguageChangeContext(
                        scope = viewModelScope,
                        stateFlow = _state,
                        events = _events,
                        repo = repo,
                        onRefresh = { refreshInternal(OfflineConfig.hasStorageAccess()) },
                    ),
                    action = action,
                )
            }
            action is ConsoleAction.StartPackDownload -> {
                lastReportedPackErrorSig = ""
                launchAction("msg_saved", action) {
                    repo.postJson("/console/api/packs/download", JSONObject().put("scope", action.scope))
                    "msg_saved"
                }
            }
            action is ConsoleAction.CancelPackDownload -> launchAction("msg_saved") {
                repo.postJson("/console/api/packs/cancel", JSONObject())
                "msg_saved"
            }
            isTranslationAction(action) -> launchTranslationAction(
                scope = viewModelScope,
                stateFlow = _state,
                repo = repo,
                resolver = getApplication<Application>().contentResolver,
                action = action,
            )
            action is ConsoleAction.MutateSave -> runSaveMutation(
                path = "/console/api/save/mutate",
                body = buildMutateSaveBody(_state.value, action),
                successKey = "msg_saved",
            )
            action is ConsoleAction.UndoSaveEdit -> runSaveMutation(
                path = "/console/api/save/undo",
                body = JSONObject().put("slot_id", _state.value.inspector?.slotId ?: _state.value.status.activeSlotId),
                successKey = "msg_undo_done",
            )
            else -> launchAction("msg_saved", action) { repo.performSlotAction(action) }
        }
    }

    fun exportSlotToUri(slotId: String, uri: Uri) {
        viewModelScope.launch {
            _state.update { it.copy(busy = true) }
            val ok = withContext(Dispatchers.IO) {
                try {
                    repo.exportSlot(getApplication<Application>().contentResolver, slotId, uri)
                    true
                } catch (e: IOException) {
                    Log.w(TAG, "exportSlot failed: ${e.message}")
                    false
                } catch (e: SecurityException) {
                    Log.w(TAG, "exportSlot denied: ${e.message}")
                    false
                }
            }
            _state.update {
                it.copy(busy = false, snackbarMessage = if (ok) it.t("msg_saved") else it.t("msg_import_err"))
            }
        }
    }

    fun importSlotFromUri(slotId: String, uri: Uri) {
        viewModelScope.launch {
            _state.update { it.copy(busy = true) }
            val ok = withContext(Dispatchers.IO) {
                try {
                    repo.importSlot(getApplication<Application>().contentResolver, slotId, uri)
                } catch (e: IOException) {
                    Log.w(TAG, "importSlot failed: ${e.message}")
                    false
                } catch (e: SecurityException) {
                    Log.w(TAG, "importSlot denied: ${e.message}")
                    false
                }
            }
            refreshInternal(OfflineConfig.hasStorageAccess())
            _state.update {
                it.copy(busy = false, snackbarMessage = if (ok) it.t("msg_import_ok") else it.t("msg_import_err"))
            }
        }
    }

    private suspend fun refreshInternal(hasPerm: Boolean) {
        try {
            val (parsed, i18n) = withContext(Dispatchers.IO) { repo.fetchStatusAndI18n(hasPerm) }
            _state.update { it.copy(loading = false, status = parsed, i18n = i18n) }
            managePackPolling(parsed.packs)
        } catch (e: IOException) {
            Log.w(TAG, "refreshInternal io error: ${e.message}")
            _state.update { it.copy(loading = false, status = it.status.copy(hasStoragePermission = hasPerm)) }
        } catch (e: JSONException) {
            Log.w(TAG, "refreshInternal json error: ${e.message}")
            _state.update { it.copy(loading = false, status = it.status.copy(hasStoragePermission = hasPerm)) }
        }
    }

    private fun managePackPolling(packs: PacksStatus) {
        if (packs.isActiveTransfer()) {
            lastReportedPackErrorSig = ""
            if (packPollJob == null) {
                packPollJob = viewModelScope.launch {
                    var keepPolling = true
                    while (keepPolling) {
                        delay(PACK_POLL_INTERVAL_MS)
                        val pk = fetchPacksOrNull(repo)
                        if (pk == null) {
                            keepPolling = false
                        } else {
                            lastReportedPackErrorSig = applyPackSnapshot(_state, pk, lastReportedPackErrorSig)
                            keepPolling = pk.isActiveTransfer()
                        }
                    }
                    packPollJob = null
                    refreshQuietly()
                }
            }
        } else {
            packPollJob?.cancel()
            packPollJob = null
            lastReportedPackErrorSig = reportPackErrorIfNew(_state, packs, lastReportedPackErrorSig)
        }
    }

    private fun openSaveEditor(slotId: String?) {
        val targetSlot = slotId?.ifEmpty { null } ?: _state.value.status.activeSlotId
        viewModelScope.launch {
            _state.update { it.copy(busy = true, route = ConsoleRoute.SAVE_EDITOR) }
            try {
                val (insp, cat) = withContext(Dispatchers.IO) {
                    repo.fetchEditorData(targetSlot, _state.value.catalog)
                }
                _state.update { it.copy(busy = false, inspector = insp, catalog = cat) }
            } catch (e: IOException) {
                _state.update { it.copy(busy = false, snackbarMessage = e.message) }
            } catch (e: JSONException) {
                _state.update { it.copy(busy = false, snackbarMessage = e.message) }
            }
        }
    }

    private fun runSaveMutation(path: String, body: JSONObject, successKey: String) {
        viewModelScope.launch {
            _state.update { it.copy(busy = true) }
            try {
                val res = withContext(Dispatchers.IO) { repo.postSaveWithStatus(path, body) }
                if (res.statusCode == HTTP_OK && res.json.optBoolean("ok", false)) {
                    val inspObj = res.json.optJSONObject("inspector")
                    val insp = inspObj?.let(ConsoleJsonParser::parseInspector) ?: _state.value.inspector
                    _state.update { it.copy(busy = false, inspector = insp, snackbarMessage = it.t(successKey)) }
                    refreshQuietly()
                } else {
                    val errCode = res.json.optString("code", res.json.optString("error", ""))
                    val errFallback = res.json.optString("error", "Error ${res.statusCode}")
                    val fallbackMsg = res.json.optString("message", errFallback)
                    _state.update {
                        it.copy(
                            busy = false,
                            snackbarMessage = localizeSaveError(it, errCode, fallbackMsg),
                        )
                    }
                }
            } catch (e: IOException) {
                _state.update { it.copy(busy = false, snackbarMessage = e.message) }
            } catch (e: JSONException) {
                _state.update { it.copy(busy = false, snackbarMessage = e.message) }
            }
        }
    }

    private fun launchAction(
        defaultSuccessKey: String,
        action: ConsoleAction? = null,
        block: () -> String?,
    ) {
        viewModelScope.launch {
            _state.update { it.copy(busy = true) }
            var resolvedKey: String? = defaultSuccessKey
            val err = withContext(Dispatchers.IO) {
                try {
                    resolvedKey = block() ?: defaultSuccessKey
                    null
                } catch (e: IOException) {
                    Log.w(TAG, "action io error: ${e.message}")
                    e.message ?: "Error"
                } catch (e: JSONException) {
                    Log.w(TAG, "action json error: ${e.message}")
                    e.message ?: "Error"
                }
            }
            refreshInternal(OfflineConfig.hasStorageAccess())
            _state.update { cur ->
                val base = if (err == null && action != null) applyPostActionState(cur, action) else cur
                val msg = resolveActionSnackbar(base, err, action, resolvedKey ?: defaultSuccessKey)
                base.copy(busy = false, snackbarMessage = msg)
            }
        }
    }

    private companion object {
        const val TAG = "ConsoleViewModel"
        const val HTTP_OK = 200
        const val CORE_READY_TIMEOUT_MS = 8000
        const val PACK_POLL_INTERVAL_MS = 1000L
    }
}

private const val TRANS_HTTP_OK = 200
private const val ERR_COMMUNITY_URL_NOT_CONFIGURED = "COMMUNITY_URL_NOT_CONFIGURED"

private fun localizeSaveError(state: ConsoleUiState, code: String, fallback: String): String = when (code) {
    "TUTORIAL_ACTIVE" -> state.t("err_tutorial_active", fallback)
    "PREREQUISITE_LOCKED" -> fallback.ifEmpty { state.t("err_prereq_locked") }
    else -> fallback.ifEmpty { code.ifEmpty { "Error" } }
}

private fun localizeTransError(state: ConsoleUiState, code: String): String = when (code) {
    "LAYER_MISMATCH" -> state.t("err_trans_layer_mismatch", code)
    "LAYER_MISMATCH_AI_REJECTED" -> state.t("err_trans_layer_ai_rejected", code)
    "LANG_MISMATCH" -> state.t("err_trans_lang_mismatch", code)
    "INVALID_PACK" -> state.t("err_trans_invalid_pack", code)
    "INVALID_GZIP" -> state.t("err_trans_invalid_gzip", code)
    "SHA256_MISMATCH" -> state.t("err_trans_sha256_mismatch", code)
    else -> code
}

private data class TranslationOutcome(
    val translations: TranslationsStatus? = null,
    val messageKey: String? = null,
    val messageDetail: String = "",
    val isRawError: Boolean = false,
    val updatedCommunityUrl: String? = null,
)

private fun launchTranslationAction(
    scope: CoroutineScope,
    stateFlow: MutableStateFlow<ConsoleUiState>,
    repo: ConsoleRepository,
    resolver: ContentResolver,
    action: ConsoleAction,
) {
    val showBusy = action !is ConsoleAction.RefreshTranslations
    scope.launch {
        if (showBusy) stateFlow.update { it.copy(busy = true) }
        val outcome = withContext(Dispatchers.IO) {
            executeTranslationAction(
                repo = repo,
                resolver = resolver,
                action = action,
                curStatus = stateFlow.value.status,
            )
        }
        stateFlow.update { cur ->
            val nextStatus = (outcome.translations?.let { tr ->
                cur.status.copy(translationMode = tr.mode, translations = tr)
            } ?: cur.status).let { st ->
                val url = outcome.updatedCommunityUrl
                if (url != null) {
                    st.copy(translations = st.translations.copy(communityUrl = url))
                } else {
                    st
                }
            }
            val msg = formatTranslationMessage(cur, outcome)
            cur.copy(
                busy = if (showBusy) false else cur.busy,
                status = nextStatus,
                snackbarMessage = msg ?: cur.snackbarMessage,
            )
        }
    }
}

private fun executeTranslationAction(
    repo: ConsoleRepository,
    resolver: ContentResolver,
    action: ConsoleAction,
    curStatus: ConsoleStatus,
): TranslationOutcome = if (action is ConsoleAction.RefreshTranslations) {
    TranslationOutcome(
        translations = repo.fetchTranslationsStatus(curStatus.config.language, curStatus.translationMode),
    )
} else {
    try {
        val res = repo.performTranslationRequest(action, resolver)
        mapTranslationResponse(action, curStatus.config.language, res)
    } catch (e: IOException) {
        mapTranslationFailure(action, e.message.orEmpty())
    } catch (e: SecurityException) {
        mapTranslationFailure(action, e.message.orEmpty())
    } catch (e: JSONException) {
        mapTranslationFailure(action, e.message.orEmpty())
    }
}

private fun translationSuccessKey(action: ConsoleAction): String? = when (action) {
    is ConsoleAction.SetTranslationMode -> "msg_trans_mode_updated"
    ConsoleAction.SyncTranslations -> "msg_trans_sync_ok"
    is ConsoleAction.SaveCommunityTransUrl -> "msg_trans_url_saved"
    is ConsoleAction.ImportTranslation -> "msg_trans_import_ok"
    is ConsoleAction.ImportAiTranslation -> "msg_trans_import_ai_ok"
    is ConsoleAction.ClearTranslations -> "msg_trans_clear_ok"
    else -> null
}

private fun mapTranslationResponse(
    action: ConsoleAction,
    lang: String,
    res: com.legeclo.offline.CoreApiClient.HttpResult?,
): TranslationOutcome {
    val errCode = res?.json?.optString("error").orEmpty()
    return when {
        res != null && res.statusCode == TRANS_HTTP_OK -> {
            val fallbackMode = (action as? ConsoleAction.SetTranslationMode)?.mode.orEmpty()
            val payload = res.json.optJSONObject("translations") ?: res.json
            val tr = ConsoleJsonParser.parseTranslations(payload, lang, fallbackMode)
            val updatedUrl = (action as? ConsoleAction.SaveCommunityTransUrl)?.url
            TranslationOutcome(
                translations = tr,
                messageKey = translationSuccessKey(action),
                updatedCommunityUrl = updatedUrl,
            )
        }
        action is ConsoleAction.SyncTranslations && errCode == ERR_COMMUNITY_URL_NOT_CONFIGURED ->
            TranslationOutcome(messageKey = "msg_trans_sync_unconfigured")
        else -> {
            val detail = errCode.ifEmpty { res?.let { "Error ${it.statusCode}" }.orEmpty() }
            mapTranslationFailure(action, detail)
        }
    }
}

private fun mapTranslationFailure(action: ConsoleAction, detail: String): TranslationOutcome = when (action) {
    ConsoleAction.SyncTranslations -> TranslationOutcome(messageKey = "msg_trans_sync_err", messageDetail = detail)
    is ConsoleAction.ImportTranslation,
    is ConsoleAction.ImportAiTranslation,
    -> TranslationOutcome(messageKey = "msg_trans_import_err", messageDetail = detail)
    is ConsoleAction.ClearTranslations -> TranslationOutcome(
        messageKey = "msg_trans_clear_err",
        messageDetail = detail,
    )
    else -> TranslationOutcome(messageDetail = detail.ifEmpty { "Error" }, isRawError = true)
}

private fun formatTranslationMessage(state: ConsoleUiState, outcome: TranslationOutcome): String? = when {
    outcome.isRawError -> outcome.messageDetail.ifEmpty { null }
    outcome.messageKey == null -> null
    outcome.messageDetail.isNotEmpty() ->
        "${state.t(outcome.messageKey)}: ${localizeTransError(state, outcome.messageDetail)}"
    else -> state.t(outcome.messageKey)
}

private fun applyPostActionState(state: ConsoleUiState, action: ConsoleAction): ConsoleUiState =
    if (action is ConsoleAction.ToggleEconomy && state.inspector?.slotId == action.slotId) {
        state.copy(inspector = state.inspector.copy(economyMode = action.nextEconomy))
    } else {
        state
    }
