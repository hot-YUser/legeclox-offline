package com.legeclo.offline.ui

import android.util.Log
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleUiEvent
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PacksStatus
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException

private const val HELPER_TAG = "ConsoleViewModel"

internal fun PacksStatus.isActiveTransfer(): Boolean =
    state == "downloading" || state == "verifying" || state == "extracting"

internal fun PacksStatus.errorSignature(): String =
    if (state == "error" && error.isNotBlank()) "$currentPack|$error" else ""

internal fun formatPackErrorMessage(state: ConsoleUiState, packs: PacksStatus): String {
    val label = packs.activePackLabel.ifEmpty { packs.currentPack }
    val detail = if (label.isNotEmpty()) {
        "$label: ${packs.error}"
    } else {
        packs.error
    }
    return "${state.t("pack_download_failed", "資源包下載失敗")}: $detail"
}

internal suspend fun fetchPacksOrNull(repo: ConsoleRepository): PacksStatus? = try {
    withContext(Dispatchers.IO) { repo.fetchPacks() }
} catch (_: IOException) {
    null
} catch (_: JSONException) {
    null
}

internal fun applyPackSnapshot(
    stateFlow: MutableStateFlow<ConsoleUiState>,
    pk: PacksStatus,
    lastSig: String,
): String {
    val errSig = pk.errorSignature()
    val shouldNotify = errSig.isNotEmpty() && errSig != lastSig
    stateFlow.update { cur ->
        cur.copy(
            status = cur.status.copy(
                packs = pk,
                assetsReady = pk.ready,
            ),
            snackbarMessage = if (shouldNotify) formatPackErrorMessage(cur, pk) else cur.snackbarMessage,
        )
    }
    return if (shouldNotify) errSig else lastSig
}

internal fun reportPackErrorIfNew(
    stateFlow: MutableStateFlow<ConsoleUiState>,
    packs: PacksStatus,
    lastSig: String,
): String {
    val errSig = packs.errorSignature()
    return when {
        errSig.isEmpty() -> ""
        errSig == lastSig -> lastSig
        else -> {
            stateFlow.update { cur -> cur.copy(snackbarMessage = formatPackErrorMessage(cur, packs)) }
            errSig
        }
    }
}

internal fun resolveActionSnackbar(
    state: ConsoleUiState,
    err: String?,
    action: ConsoleAction?,
    successKey: String,
): String {
    val isPackFail = err == null &&
        action is ConsoleAction.StartPackDownload &&
        state.status.packs.errorSignature().isNotEmpty()
    return when {
        err != null -> err
        isPackFail -> formatPackErrorMessage(state, state.status.packs)
        else -> state.t(successKey)
    }
}

internal fun isTranslationAction(action: ConsoleAction): Boolean = when (action) {
    is ConsoleAction.SetTranslationMode,
    ConsoleAction.SyncTranslations,
    is ConsoleAction.SaveCommunityTransUrl,
    ConsoleAction.RefreshTranslations,
    is ConsoleAction.ImportTranslation,
    is ConsoleAction.ImportAiTranslation,
    is ConsoleAction.ClearTranslations,
    -> true
    else -> false
}

internal fun buildMutateSaveBody(state: ConsoleUiState, action: ConsoleAction.MutateSave): JSONObject =
    JSONObject()
        .put("slot_id", state.inspector?.slotId ?: state.status.activeSlotId)
        .put("op", action.op)
        .put("auto_unlock_prereqs", action.autoUnlock)
        .put("params", action.params)

internal data class LanguageChangeContext(
    val scope: CoroutineScope,
    val stateFlow: MutableStateFlow<ConsoleUiState>,
    val events: Channel<ConsoleUiEvent>,
    val repo: ConsoleRepository,
    val onRefresh: suspend () -> Unit,
)

internal fun maybeLaunchGameLanguageChange(
    currentJob: Job?,
    ctx: LanguageChangeContext,
    action: ConsoleAction.ChangeGameLanguage,
): Job? {
    val curLang = ctx.stateFlow.value.status.config.language
    return if (currentJob?.isActive == true || action.langCode == curLang) {
        currentJob
    } else {
        ctx.scope.launch {
            ctx.stateFlow.update { it.copy(busy = true) }
            val err = withContext(Dispatchers.IO) {
                try {
                    ctx.repo.postConfig(ctx.stateFlow.value.status.config) { put("language", action.langCode) }
                    null
                } catch (e: IOException) {
                    Log.w(HELPER_TAG, "changeGameLanguage io error: ${e.message}")
                    e.message ?: "Error"
                } catch (e: JSONException) {
                    Log.w(HELPER_TAG, "changeGameLanguage json error: ${e.message}")
                    e.message ?: "Error"
                }
            }
            when {
                err != null -> {
                    ctx.stateFlow.update { it.copy(busy = false, snackbarMessage = err) }
                    ctx.events.send(ConsoleUiEvent.ShowErrorToast(err))
                }
                action.needsProcessRestart -> {
                    ctx.stateFlow.update { it.copy(busy = false) }
                    ctx.events.send(ConsoleUiEvent.RelaunchProcess)
                }
                else -> {
                    ctx.onRefresh()
                    ctx.stateFlow.update { it.copy(busy = false, snackbarMessage = it.t("msg_saved")) }
                }
            }
        }
    }
}
