package com.legeclo.offline.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.Undo
import androidx.compose.material.icons.outlined.Bookmarks
import androidx.compose.material.icons.outlined.CloudDownload
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.rounded.Bookmarks
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import com.legeclo.offline.ui.screens.SaveEditorScreen
import com.legeclo.offline.ui.screens.SaveManageScreen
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
    NavDestination(PrimaryTab.SAVES, "tab_save", "存檔", Icons.Rounded.Bookmarks, Icons.Outlined.Bookmarks),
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
            )
        } else {
            SecondaryRouteScaffold(
                uiState = uiState,
                onAction = onAction,
                snackbarHostState = snackbarHostState,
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
) {
    val scrollBehavior = TopAppBarDefaults.pinnedScrollBehavior()
    val topTitle = when (uiState.tab) {
        PrimaryTab.HOME -> uiState.t("app_title", "Legend Clover X")
        PrimaryTab.SAVES -> uiState.t("tab_save", "存檔")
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
                TopAppBar(
                    title = { Text(topTitle) },
                    actions = {
                        IconButton(onClick = { onAction(ConsoleAction.OpenSettings) }) {
                            Icon(Icons.Rounded.Settings, uiState.t("settings_title", "設定"))
                        }
                    },
                    scrollBehavior = scrollBehavior,
                )
            },
            snackbarHost = { SnackbarHost(snackbarHostState) },
        ) { innerPadding ->
            MainTabContent(
                uiState = uiState,
                onAction = onAction,
                host = host,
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
    modifier: Modifier = Modifier,
) {
    Box(modifier = modifier.fillMaxSize()) {
        when (uiState.tab) {
            PrimaryTab.HOME -> HomeScreen(
                uiState = uiState,
                onAction = onAction,
                host = host,
            )
            PrimaryTab.SAVES -> SaveManageScreen(
                uiState = uiState,
                onAction = onAction,
                host = host,
            )
            PrimaryTab.ASSETS -> AssetsScreen(
                uiState = uiState,
                onAction = onAction,
                host = host,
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
                        Icon(
                            Icons.AutoMirrored.Rounded.ArrowBack,
                            contentDescription = uiState.t("btn_back", "返回"),
                        )
                    }
                },
                actions = {
                    if (uiState.route == ConsoleRoute.SAVE_EDITOR && uiState.inspector?.canUndo == true) {
                        IconButton(onClick = { onAction(ConsoleAction.UndoSaveEdit) }) {
                            Icon(
                                Icons.AutoMirrored.Rounded.Undo,
                                contentDescription = uiState.t("btn_undo", "復原"),
                            )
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
