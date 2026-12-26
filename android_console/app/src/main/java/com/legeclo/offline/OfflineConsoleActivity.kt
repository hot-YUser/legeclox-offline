package com.legeclo.offline

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Process
import android.provider.Settings
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.runtime.getValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import com.legeclo.offline.ui.ConsoleApp
import com.legeclo.offline.ui.ConsoleViewModel
import com.legeclo.offline.ui.isActiveTransfer
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleHostCallbacks
import com.legeclo.offline.ui.model.ConsoleUiEvent
import com.legeclo.offline.ui.theme.LegecloOfflineTheme
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class OfflineConsoleActivity : ComponentActivity() {
    private val viewModel: ConsoleViewModel by viewModels()
    private var lastStoragePerm: Boolean = false
    private var pendingExportSlotId: String = ""
    private var pendingImportSlotId: String = ""

    private val exportLauncher = registerForActivityResult(
        ActivityResultContracts.CreateDocument("application/json")
    ) { uri: Uri? ->
        if (uri != null && pendingExportSlotId.isNotEmpty()) {
            viewModel.exportSlotToUri(pendingExportSlotId, uri)
        }
    }

    private val importLauncher = registerForActivityResult(
        ActivityResultContracts.OpenDocument()
    ) { uri: Uri? ->
        if (uri != null && pendingImportSlotId.isNotEmpty()) {
            viewModel.importSlotFromUri(pendingImportSlotId, uri)
        }
    }

    private val importTranslationLauncher = registerForActivityResult(
        ActivityResultContracts.OpenDocument()
    ) { uri: Uri? ->
        if (uri != null) {
            viewModel.dispatch(ConsoleAction.ImportTranslation(uri))
        }
    }

    private val importAiTranslationLauncher = registerForActivityResult(
        ActivityResultContracts.OpenDocument()
    ) { uri: Uri? ->
        if (uri != null) {
            viewModel.dispatch(ConsoleAction.ImportAiTranslation(uri))
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        lastStoragePerm = OfflineConfig.hasStorageAccess()
        viewModel.bootstrapAndRefresh(forceRestartCore = false)

        lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.STARTED) {
                viewModel.events.collect { event ->
                    when (event) {
                        ConsoleUiEvent.RelaunchProcess -> relaunchConsoleProcess()
                        is ConsoleUiEvent.ShowErrorToast ->
                            Toast.makeText(this@OfflineConsoleActivity, event.message, Toast.LENGTH_LONG).show()
                    }
                }
            }
        }

        val callbacks = ConsoleHostCallbacks(
            onGrantStorage = ::openStoragePermissionSettings,
            onLaunchGame = ::launchUnityGame,
            onExportSlot = ::startExportSlot,
            onImportSlot = ::startImportSlot,
            onImportTranslation = ::startImportTranslation,
            onImportAiTranslation = ::startImportAiTranslation,
            onGameLanguageChanged = ::changeGameLanguage,
        )

        setContent {
            val uiState by viewModel.state.collectAsStateWithLifecycle()
            LegecloOfflineTheme {
                ConsoleApp(
                    uiState = uiState,
                    onAction = viewModel::dispatch,
                    onClearSnackbar = viewModel::clearSnackbar,
                    host = callbacks,
                )
            }
        }
    }

    override fun onResume() {
        super.onResume()
        val curPerm = OfflineConfig.hasStorageAccess()
        val permChanged = curPerm != lastStoragePerm
        lastStoragePerm = curPerm
        if (permChanged) {
            viewModel.bootstrapAndRefresh(forceRestartCore = true)
        } else {
            viewModel.refreshQuietly()
        }
    }

    private fun openStoragePermissionSettings() {
        runCatching {
            startActivity(
                Intent(
                    Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                    Uri.parse("package:$packageName"),
                )
            )
        }.onFailure {
            runCatching {
                startActivity(Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION))
            }
        }
    }

    private fun startExportSlot(slotId: String) {
        pendingExportSlotId = slotId
        val ts = SimpleDateFormat("yyyyMMdd_HHmmss", Locale.US).format(Date())
        exportLauncher.launch("legeclo_${slotId}_$ts.json")
    }

    private fun startImportSlot(slotId: String) {
        pendingImportSlotId = slotId
        importLauncher.launch(arrayOf("application/json", "text/plain", "application/octet-stream"))
    }

    private fun startImportTranslation() {
        importTranslationLauncher.launch(arrayOf("*/*"))
    }

    private fun startImportAiTranslation() {
        importAiTranslationLauncher.launch(arrayOf("*/*"))
    }

    private fun changeGameLanguage(langCode: String) {
        val current = viewModel.state.value.status.config.language
        if (langCode == current) return
        viewModel.dispatch(
            ConsoleAction.ChangeGameLanguage(
                langCode = langCode,
                needsProcessRestart = NativeHook.isArmed(),
            )
        )
    }

    private fun relaunchConsoleProcess() {
        val relaunch = Intent(this, OfflineConsoleActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
        }
        startActivity(relaunch)
        finishAffinity()
        Process.killProcess(Process.myPid())
    }

    private fun launchUnityGame() {
        val uiState = viewModel.state.value
        val st = uiState.status
        if (!OfflineConfig.hasStorageAccess()) {
            openStoragePermissionSettings()
            return
        }
        if (!st.coreReady || !st.assetsReady || st.packs.isActiveTransfer()) {
            Toast.makeText(
                this,
                uiState.t("err_assets_not_ready", "請先下載完整資源包再啟動遊戲"),
                Toast.LENGTH_LONG,
            ).show()
            return
        }
        runCatching {
            val cfg = st.config
            NativeHook.syncConfig(cfg.language, true, cfg.skipOpeningMovie)
            OfflineBootstrap.seedRootManifest(this, OfflineConfig.resolveSharedRoot(this))
            val unityCls = Class.forName("com.unity3d.player.UnityPlayerActivity")
            startActivity(Intent(this, unityCls))
        }.onFailure { err ->
            Toast.makeText(this, "Launch failed: ${err.message}", Toast.LENGTH_LONG).show()
        }
    }
}
