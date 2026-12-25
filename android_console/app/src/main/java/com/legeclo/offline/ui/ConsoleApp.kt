package com.legeclo.offline.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.Undo
import androidx.compose.material.icons.outlined.CloudDownload
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.Inventory2
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.Inventory2
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LargeTopAppBar
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.nestedscroll.nestedScroll
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleHostCallbacks
import com.legeclo.offline.ui.model.ConsoleRoute
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PrimaryTab
import com.legeclo.offline.ui.screens.AssetsScreen
import com.legeclo.offline.ui.screens.HomeScreen
import com.legeclo.offline.ui.screens.PresetPickerSheet
import com.legeclo.offline.ui.screens.SaveEditorScreen
import com.legeclo.offline.ui.screens.SavesScreen
import com.legeclo.offline.ui.screens.SettingsScreen

private data class NavDestination(
    val tab: PrimaryTab,
    val labelKey: String,
    val fallbackLabel: String,
    val selectedIcon: ImageVector,
    val unselectedIcon: ImageVector,
)

private val PrimaryDestinations = listOf(
    NavDestination(PrimaryTab.HOME, "tab_home", "首頁", Icons.Rounded.Home, Icons.Outlined.Home),
    NavDestination(PrimaryTab.SAVES, "tab_save", "存檔", Icons.Rounded.Inventory2, Icons.Outlined.Inventory2),
    NavDestination(
        PrimaryTab.ASSETS,
        "tab_assets",
        "資源",
        Icons.Rounded.CloudDownload,
        Icons.Outlined.CloudDownload,
    ),
)

@Composable
fun ConsoleApp(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    onClearSnackbar: () -> Unit,
    host: ConsoleHostCallbacks,
    modifier: Modifier = Modifier,
) {
    val snackbarHostState = remember { SnackbarHostState() }
    val latestClearSnackbar by rememberUpdatedState(onClearSnackbar)
    val latestOnAction by rememberUpdatedState(onAction)
    var showNewSlotSheet by remember { mutableStateOf(false) }
    var observedGameLang by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(uiState.snackbarMessage) {
        val msg = uiState.snackbarMessage
        if (!msg.isNullOrEmpty()) {
            snackbarHostState.showSnackbar(msg)
            latestClearSnackbar()
        }
    }

    LaunchedEffect(uiState.status.coreReady, uiState.status.config.language) {
        if (uiState.status.coreReady) {
            val lang = uiState.status.config.language
            if (observedGameLang != null && observedGameLang != lang) {
                latestOnAction(ConsoleAction.RefreshTranslations)
            }
            observedGameLang = lang
        }
    }

    BackHandler(enabled = uiState.route != ConsoleRoute.MAIN) {
        onAction(ConsoleAction.NavigateBack)
    }

    Box(modifier = modifier.fillMaxSize()) {
        if (uiState.route == ConsoleRoute.MAIN) {
            MainNavigationScaffold(
                uiState = uiState,
                onAction = onAction,
                host = host,
                snackbarHostState = snackbarHostState,
                showNewSlotSheet = showNewSlotSheet,
                onShowNewSlotSheet = { showNewSlotSheet = true },
                onDismissNewSlotSheet = { showNewSlotSheet = false },
            )
        } else {
            SecondaryRouteScaffold(
                uiState = uiState,
                onAction = onAction,
                snackbarHostState = snackbarHostState,
            )
        }

        if (showNewSlotSheet && uiState.tab != PrimaryTab.SAVES) {
            PresetPickerSheet(
                uiState = uiState,
                title = uiState.t("btn_new_slot", "新增存檔"),
                showNameField = true,
                onDismiss = { showNewSlotSheet = false },
                onPick = { mode, name ->
                    showNewSlotSheet = false
                    onAction(ConsoleAction.CreateSlot(mode, name))
                },
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MainNavigationScaffold(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
    snackbarHostState: SnackbarHostState,
    showNewSlotSheet: Boolean,
    onShowNewSlotSheet: () -> Unit,
    onDismissNewSlotSheet: () -> Unit,
) {
    val scrollBehavior = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    val topTitle = when (uiState.tab) {
        PrimaryTab.HOME -> uiState.t("app_title", "傳奇四葉草 X Offline")
        PrimaryTab.SAVES -> uiState.t("section_slots", "存檔管理")
        PrimaryTab.ASSETS -> uiState.t("tab_assets", "資源")
    }

    NavigationSuiteScaffold(
        navigationSuiteItems = {
            PrimaryDestinations.forEach { dest ->
                val selected = uiState.tab == dest.tab
                val label = uiState.t(dest.labelKey, dest.fallbackLabel)
                item(
                    selected = selected,
                    onClick = { onAction(ConsoleAction.SelectTab(dest.tab)) },
                    icon = { Icon(if (selected) dest.selectedIcon else dest.unselectedIcon, label) },
                    label = { Text(label) },
                )
            }
        },
    ) {
        Scaffold(
            modifier = Modifier.nestedScroll(scrollBehavior.nestedScrollConnection),
            topBar = {
                LargeTopAppBar(
                    title = { Text(topTitle) },
                    actions = {
                        IconButton(onClick = { onAction(ConsoleAction.OpenSettings) }) {
                            Icon(Icons.Rounded.Settings, uiState.t("settings_title", "設定"))
                        }
                    },
                    scrollBehavior = scrollBehavior,
                )
            },
            floatingActionButton = {
                if (uiState.tab == PrimaryTab.SAVES) {
                    ExtendedFloatingActionButton(
                        onClick = onShowNewSlotSheet,
                        icon = { Icon(Icons.Rounded.Add, null) },
                        text = { Text(uiState.t("btn_new_slot", "新增存檔")) },
                    )
                }
            },
            snackbarHost = { SnackbarHost(snackbarHostState) },
        ) { innerPadding ->
            MainTabContent(
                uiState = uiState,
                onAction = onAction,
                host = host,
                showNewSlotSheet = showNewSlotSheet,
                onShowNewSlotSheet = onShowNewSlotSheet,
                onDismissNewSlotSheet = onDismissNewSlotSheet,
                modifier = Modifier.padding(innerPadding),
            )
        }
    }
}

@Composable
private fun MainTabContent(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
    showNewSlotSheet: Boolean,
    onShowNewSlotSheet: () -> Unit,
    onDismissNewSlotSheet: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(modifier = modifier.fillMaxSize()) {
        when (uiState.tab) {
            PrimaryTab.HOME -> HomeScreen(
                uiState = uiState,
                onGrantStorage = host.onGrantStorage,
                onDownloadPacks = { onAction(ConsoleAction.StartPackDownload(it)) },
                onCancelDownload = { onAction(ConsoleAction.CancelPackDownload) },
                onLaunchGame = host.onLaunchGame,
                onOpenSaveEditor = { onAction(ConsoleAction.OpenSaveEditor(null)) },
                onSelectGameLang = host.onGameLanguageChanged,
                onSelectTranslationMode = { onAction(ConsoleAction.SetTranslationMode(it)) },
                onSelectSlot = { onAction(ConsoleAction.SelectSlot(it)) },
                onToggleEconomy = { id, eco -> onAction(ConsoleAction.ToggleEconomy(id, eco)) },
                onNewSlotClick = onShowNewSlotSheet,
            )
            PrimaryTab.SAVES -> SavesScreen(
                uiState = uiState,
                showNewSlotSheet = showNewSlotSheet,
                onDismissNewSlotSheet = onDismissNewSlotSheet,
                onCreateSlot = { m, n -> onAction(ConsoleAction.CreateSlot(m, n)) },
                onSelectSlot = { onAction(ConsoleAction.SelectSlot(it)) },
                onOpenSaveEditor = { onAction(ConsoleAction.OpenSaveEditor(it)) },
                onDuplicateSlot = { onAction(ConsoleAction.DuplicateSlot(it)) },
                onToggleEconomy = { id, eco -> onAction(ConsoleAction.ToggleEconomy(id, eco)) },
                onRenameSlot = { id, name -> onAction(ConsoleAction.RenameSlot(id, name)) },
                onExportSlot = host.onExportSlot,
                onImportSlot = host.onImportSlot,
                onResetSlot = { id, m -> onAction(ConsoleAction.ResetSlot(id, m)) },
                onDeleteSlot = { onAction(ConsoleAction.DeleteSlot(it)) },
            )
            PrimaryTab.ASSETS -> AssetsScreen(
                uiState = uiState,
                onToggleAutoDownload = { enabled ->
                    onAction(ConsoleAction.UpdateConfig { put("auto_download", enabled) })
                },
                onDownloadPacks = { onAction(ConsoleAction.StartPackDownload(it)) },
                onSyncTranslations = { onAction(ConsoleAction.SyncTranslations) },
                onSaveCommunityTransUrl = { onAction(ConsoleAction.SaveCommunityTransUrl(it)) },
                onImportTranslation = host.onImportTranslation,
                onImportAiTranslation = host.onImportAiTranslation,
                onClearTranslations = { onAction(ConsoleAction.ClearTranslations(it)) },
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SecondaryRouteScaffold(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    snackbarHostState: SnackbarHostState,
) {
    val title = when (uiState.route) {
        ConsoleRoute.SETTINGS -> uiState.t("settings_title", "設定")
        ConsoleRoute.SAVE_EDITOR -> uiState.t("editor_title", "存檔進度調整")
        ConsoleRoute.MAIN -> ""
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(title) },
                navigationIcon = {
                    IconButton(onClick = { onAction(ConsoleAction.NavigateBack) }) {
                        Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = uiState.t("btn_cancel", "返回"))
                    }
                },
                actions = {
                    if (uiState.route == ConsoleRoute.SAVE_EDITOR && uiState.inspector?.canUndo == true) {
                        IconButton(onClick = { onAction(ConsoleAction.UndoSaveEdit) }) {
                            Icon(Icons.AutoMirrored.Rounded.Undo, contentDescription = uiState.t("btn_undo", "復原"))
                        }
                    }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbarHostState) },
    ) { innerPadding ->
        SecondaryRouteBody(
            uiState = uiState,
            onAction = onAction,
            modifier = Modifier.padding(innerPadding),
        )
    }
}

@Composable
private fun SecondaryRouteBody(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(modifier = modifier.fillMaxSize()) {
        when (uiState.route) {
            ConsoleRoute.SETTINGS -> SettingsScreen(
                uiState = uiState,
                onToggleSkipOpening = { skip ->
                    onAction(ConsoleAction.UpdateConfig { put("skip_opening_movie", skip) })
                },
                onSelectConsoleLang = { code ->
                    onAction(ConsoleAction.UpdateConfig { put("console_lang", code) })
                },
                onSaveSocialServerUrl = { url ->
                    onAction(ConsoleAction.UpdateConfig { put("social_server_url", url) })
                },
            )
            ConsoleRoute.SAVE_EDITOR -> SaveEditorScreen(
                uiState = uiState,
                onMutate = { op, params, auto -> onAction(ConsoleAction.MutateSave(op, params, auto)) },
                onSelectEconomy = { eco ->
                    val sid = uiState.inspector?.slotId?.ifEmpty { null } ?: uiState.status.activeSlotId
                    if (sid.isNotEmpty()) {
                        onAction(ConsoleAction.ToggleEconomy(sid, eco))
                    }
                },
            )
            ConsoleRoute.MAIN -> Unit
        }
    }
}
