package com.legeclo.offline.ui

import android.app.Application
import android.net.Uri
import android.util.Log
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.legeclo.offline.OfflineBootstrap
import com.legeclo.offline.OfflineConfig
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleJsonParser
import com.legeclo.offline.ui.model.ConsoleRoute
import com.legeclo.offline.ui.model.ConsoleUiState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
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

    private var packPollJob: Job? = null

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
        when (action) {
            is ConsoleAction.SelectTab -> _state.update { it.copy(tab = action.tab, route = ConsoleRoute.MAIN) }
            ConsoleAction.OpenSettings -> _state.update { it.copy(route = ConsoleRoute.SETTINGS) }
            ConsoleAction.NavigateBack -> {
                _state.update { it.copy(route = ConsoleRoute.MAIN) }
                refreshQuietly()
            }
            is ConsoleAction.OpenSaveEditor -> openSaveEditor(action.slotId)
            is ConsoleAction.UpdateConfig -> launchAction("msg_saved") {
                repo.postConfig(_state.value.status.config, action.patch)
                "msg_saved"
            }
            is ConsoleAction.StartPackDownload -> launchAction("msg_saved") {
                repo.postJson("/console/api/packs/download", JSONObject().put("scope", action.scope))
                "msg_saved"
            }
            ConsoleAction.CancelPackDownload -> launchAction("msg_saved") {
                repo.postJson("/console/api/packs/cancel", JSONObject())
                "msg_saved"
            }
            is ConsoleAction.MutateSave -> runSaveMutation(
                path = "/console/api/save/mutate",
                body = JSONObject()
                    .put("slot_id", _state.value.inspector?.slotId ?: _state.value.status.activeSlotId)
                    .put("op", action.op)
                    .put("auto_unlock_prereqs", action.autoUnlock)
                    .put("params", action.params),
                successKey = "msg_saved",
            )
            ConsoleAction.UndoSaveEdit -> runSaveMutation(
                path = "/console/api/save/undo",
                body = JSONObject().put(
                    "slot_id",
                    _state.value.inspector?.slotId ?: _state.value.status.activeSlotId,
                ),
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
            managePackPolling(parsed.packs.state)
        } catch (e: IOException) {
            Log.w(TAG, "refreshInternal io error: ${e.message}")
            _state.update { it.copy(loading = false, status = it.status.copy(hasStoragePermission = hasPerm)) }
        } catch (e: JSONException) {
            Log.w(TAG, "refreshInternal json error: ${e.message}")
            _state.update { it.copy(loading = false, status = it.status.copy(hasStoragePermission = hasPerm)) }
        }
    }

    private fun managePackPolling(packState: String) {
        val active = packState == "downloading" || packState == "extracting"
        if (active && packPollJob == null) {
            packPollJob = viewModelScope.launch {
                var keepPolling = true
                while (keepPolling) {
                    delay(PACK_POLL_INTERVAL_MS)
                    val pk = try {
                        withContext(Dispatchers.IO) { repo.fetchPacks() }
                    } catch (_: IOException) {
                        null
                    } catch (_: JSONException) {
                        null
                    }
                    if (pk == null) {
                        keepPolling = false
                    } else {
                        _state.update { it.copy(status = it.status.copy(packs = pk)) }
                        keepPolling = pk.state == "downloading" || pk.state == "extracting"
                    }
                }
                packPollJob = null
                refreshQuietly()
            }
        } else if (!active) {
            packPollJob?.cancel()
            packPollJob = null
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
                    val errMsg = res.json.optString("error", "Error ${res.statusCode}")
                    _state.update { it.copy(busy = false, snackbarMessage = errMsg) }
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
                base.copy(busy = false, snackbarMessage = err ?: base.t(resolvedKey ?: defaultSuccessKey))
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

private fun applyPostActionState(state: ConsoleUiState, action: ConsoleAction): ConsoleUiState =
    if (action is ConsoleAction.ToggleEconomy && state.inspector?.slotId == action.slotId) {
        state.copy(inspector = state.inspector.copy(economyMode = action.nextEconomy))
    } else {
        state
    }
