package com.legeclo.offline.ui.screens

import android.content.res.Configuration
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.SettingsEthernet
import androidx.compose.material.icons.rounded.Storage
import androidx.compose.material.icons.rounded.Translate
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.OfflineConfigData
import com.legeclo.offline.ui.model.PackEntry
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.TranslationPackInfo
import com.legeclo.offline.ui.model.TranslationsStatus
import com.legeclo.offline.ui.theme.LegecloOfflineTheme
import java.text.NumberFormat
import java.util.Locale

private const val BYTES_PER_MB = 1_048_576.0
private const val MAX_VISIBLE_LOGS = 12
private const val SAMPLE_PACK_SIZE_BYTES = 524_288_000L
private const val SAMPLE_AI_SCENARIO_LINES = 20_040
private const val SAMPLE_AI_MASTER_CELLS = 13_409
private const val SAMPLE_AI_GACHA_FIELDS = 484

@Composable
fun AssetsScreen(
    uiState: ConsoleUiState,
    onToggleAutoDownload: (Boolean) -> Unit,
    onDownloadPacks: (String) -> Unit,
    onSyncTranslations: () -> Unit,
    onImportTranslation: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val st = uiState.status
    val readyText = uiState.t("status_ready", "就緒")
    val missingText = uiState.t("status_missing", "未配置")

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "status_card") {
            AssetsOverviewCard(
                uiState = uiState,
                readyText = readyText,
                missingText = missingText,
                onToggleAutoDownload = onToggleAutoDownload,
            )
        }
        item(key = "translation_packs") {
            TranslationPacksCard(
                uiState = uiState,
                onSync = onSyncTranslations,
                onImport = onImportTranslation,
            )
        }
        item(key = "pack_actions") {
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                FilledTonalButton(onClick = { onDownloadPacks("required") }, modifier = Modifier.weight(1f)) {
                    Text(uiState.t("btn_download_required", "下載必要資源"))
                }
                OutlinedButton(onClick = { onDownloadPacks("all") }, modifier = Modifier.weight(1f)) {
                    Text(uiState.t("btn_download_all", "下載全部資源"))
                }
            }
        }
        items(st.packs.packs, key = { it.id }) { pack ->
            PackStatusCard(pack = pack, readyText = readyText, missingText = missingText)
        }
    }
}

@Composable
private fun AssetsOverviewCard(
    uiState: ConsoleUiState,
    readyText: String,
    missingText: String,
    onToggleAutoDownload: (Boolean) -> Unit,
) {
    val st = uiState.status
    val overlayText = buildList {
        if (st.overlayTw) add("TW")
        if (st.overlayEn) add("EN")
    }.joinToString(" / ").ifEmpty { missingText }

    Card(modifier = Modifier.fillMaxWidth()) {
        Column {
            ListItem(
                supportingContent = { Text(st.assetsRoot.ifEmpty { "-" }) },
                leadingContent = { Icon(Icons.Rounded.Storage, contentDescription = null) },
                trailingContent = {
                    Text(
                        text = if (st.assetsBaseReady) readyText else missingText,
                        style = MaterialTheme.typography.labelLarge,
                        color = if (st.assetsBaseReady) {
                            MaterialTheme.colorScheme.primary
                        } else {
                            MaterialTheme.colorScheme.error
                        },
                    )
                },
            ) { Text(uiState.t("label_assets_base", "JP 5.1.0 基底資源")) }
            HorizontalDivider()
            ListItem(
                leadingContent = { Icon(Icons.Rounded.Translate, contentDescription = null) },
                trailingContent = { Text(overlayText, style = MaterialTheme.typography.labelLarge) },
            ) { Text(uiState.t("label_assets_overlay", "多語覆蓋層")) }
            HorizontalDivider()
            ListItem(
                supportingContent = {
                    Text(uiState.t("toggle_auto_download_desc", "使用行動數據且未安裝完整分包時可關閉"))
                },
                leadingContent = { Icon(Icons.Rounded.CloudDownload, contentDescription = null) },
                trailingContent = {
                    Switch(checked = st.config.autoDownload, onCheckedChange = onToggleAutoDownload)
                },
            ) { Text(uiState.t("toggle_auto_download", "缺檔時按需自動補載語音／影片")) }
        }
    }
}

@Composable
private fun TranslationPacksCard(
    uiState: ConsoleUiState,
    onSync: () -> Unit,
    onImport: () -> Unit,
) {
    val tr = uiState.status.translations
    val langSuffix = if (tr.supported && tr.language.isNotEmpty()) " · ${tr.language}" else ""

    Card(modifier = Modifier.fillMaxWidth()) {
        Column {
            Text(
                text = uiState.t("section_translation_packs", "翻譯包") + langSuffix,
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(start = 16.dp, top = 14.dp, end = 16.dp, bottom = 4.dp),
            )
            TranslationPackRow(
                title = uiState.t("label_trans_ai_pack", "AI 機翻包"),
                pack = tr.aiPack,
                uiState = uiState,
                icon = Icons.Rounded.AutoAwesome,
            )
            HorizontalDivider()
            TranslationPackRow(
                title = uiState.t("label_trans_community_pack", "社群人工包"),
                pack = tr.communityPack,
                uiState = uiState,
                icon = Icons.Rounded.Groups,
            )
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                FilledTonalButton(
                    onClick = onSync,
                    enabled = !uiState.busy,
                    modifier = Modifier.weight(1f),
                ) {
                    Text(
                        text = uiState.t("btn_trans_sync", "檢查社群翻譯更新"),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                OutlinedButton(
                    onClick = onImport,
                    enabled = !uiState.busy,
                    modifier = Modifier.weight(1f),
                ) {
                    Text(
                        text = uiState.t("btn_trans_import", "匯入翻譯檔"),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun TranslationPackRow(
    title: String,
    pack: TranslationPackInfo,
    uiState: ConsoleUiState,
    icon: ImageVector,
) {
    val statusLabel = if (pack.installed) {
        uiState.t("trans_pack_installed", "已安裝")
    } else {
        uiState.t("trans_pack_uninstalled", "未安裝")
    }
    val subtitle = if (pack.installed) {
        val count = NumberFormat.getIntegerInstance(Locale.US).format(pack.totalEntries)
        val entries = uiState.t("trans_pack_entries", "{n} 條").replace("{n}", count)
        if (pack.version.isNotEmpty()) "${pack.version} · $entries" else entries
    } else {
        null
    }
    ListItem(
        supportingContent = subtitle?.let { text -> { Text(text) } },
        leadingContent = { Icon(icon, contentDescription = null) },
        trailingContent = {
            Text(
                text = statusLabel,
                style = MaterialTheme.typography.labelLarge,
                color = if (pack.installed) {
                    MaterialTheme.colorScheme.primary
                } else {
                    MaterialTheme.colorScheme.onSurfaceVariant
                },
            )
        },
    ) { Text(title) }
}

@Composable
private fun PackStatusCard(pack: PackEntry, readyText: String, missingText: String) {
    val mb = String.format(Locale.US, "%.1f MB", pack.sizeBytes / BYTES_PER_MB)
    Card(modifier = Modifier.fillMaxWidth()) {
        ListItem(
            supportingContent = { Text(mb) },
            trailingContent = {
                Text(
                    text = if (pack.installed) readyText else missingText,
                    style = MaterialTheme.typography.labelMedium,
                    color = if (pack.installed) {
                        MaterialTheme.colorScheme.primary
                    } else {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    },
                )
            },
        ) { Text(pack.id) }
    }
}

@Composable
fun SettingsScreen(
    uiState: ConsoleUiState,
    onToggleSkipOpening: (Boolean) -> Unit,
    onSelectConsoleLang: (String) -> Unit,
    onSaveSocialServerUrl: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val st = uiState.status
    var showLangSheet by remember { mutableStateOf(false) }
    var advancedExpanded by remember { mutableStateOf(false) }
    var socialUrl by remember(st.config.socialServerUrl) { mutableStateOf(st.config.socialServerUrl) }

    val consoleLangOptions = listOf(
        "auto" to uiState.t("lang_auto", "跟隨系統"),
        "zh-TW" to "繁體中文",
        "ja" to "日本語",
        "en" to "English",
        "zh-CN" to "简体中文",
    )
    val currentLangLabel = consoleLangOptions.firstOrNull { it.first == st.config.consoleLang }?.second
        ?: uiState.t("lang_auto", "跟隨系統")

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "main_settings") {
            SettingsMainCard(
                uiState = uiState,
                currentLangLabel = currentLangLabel,
                advancedExpanded = advancedExpanded,
                onToggleSkipOpening = onToggleSkipOpening,
                onClickConsoleLang = { showLangSheet = true },
                onToggleDiagnostics = { advancedExpanded = !advancedExpanded },
            )
        }
        if (advancedExpanded) {
            item(key = "advanced_panel") {
                AdvancedDiagnosticsCard(
                    uiState = uiState,
                    socialUrl = socialUrl,
                    onSocialUrlChange = { socialUrl = it },
                    onSaveSocialUrl = { onSaveSocialServerUrl(socialUrl.trim()) },
                )
            }
        }
    }

    if (showLangSheet) {
        ConsoleLangSheet(
            options = consoleLangOptions,
            selectedCode = st.config.consoleLang,
            onDismiss = { showLangSheet = false },
            onSelect = { code ->
                showLangSheet = false
                onSelectConsoleLang(code)
            },
        )
    }
}

@Composable
private fun SettingsMainCard(
    uiState: ConsoleUiState,
    currentLangLabel: String,
    advancedExpanded: Boolean,
    onToggleSkipOpening: (Boolean) -> Unit,
    onClickConsoleLang: () -> Unit,
    onToggleDiagnostics: () -> Unit,
) {
    val st = uiState.status
    Card(modifier = Modifier.fillMaxWidth()) {
        Column {
            ListItem(
                supportingContent = {
                    Text(uiState.t("toggle_skip_op_desc", "冷啟動遊戲時略過片頭影片，直接進入標題畫面"))
                },
                leadingContent = { Icon(Icons.Rounded.Movie, contentDescription = null) },
                trailingContent = {
                    Switch(checked = st.config.skipOpeningMovie, onCheckedChange = onToggleSkipOpening)
                },
            ) { Text(uiState.t("toggle_skip_op", "跳過啟動片頭動畫")) }
            HorizontalDivider()
            ListItem(
                onClick = onClickConsoleLang,
                supportingContent = { Text(currentLangLabel) },
                leadingContent = { Icon(Icons.Rounded.Language, contentDescription = null) },
            ) { Text(uiState.t("section_console_lang", "控制台語言")) }
            HorizontalDivider()
            ListItem(
                onClick = onToggleDiagnostics,
                supportingContent = { Text("127.0.0.1:${st.port}") },
                leadingContent = { Icon(Icons.Rounded.SettingsEthernet, contentDescription = null) },
                trailingContent = {
                    Icon(
                        if (advancedExpanded) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                        contentDescription = null,
                    )
                },
            ) { Text(uiState.t("section_advanced", "進階與診斷")) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConsoleLangSheet(
    options: List<Pair<String, String>>,
    selectedCode: String,
    onDismiss: () -> Unit,
    onSelect: (String) -> Unit,
) {
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(modifier = Modifier.padding(bottom = 20.dp)) {
            options.forEach { (code, label) ->
                ListItem(
                    onClick = { onSelect(code) },
                    trailingContent = {
                        if (selectedCode == code) Icon(Icons.Rounded.Check, contentDescription = null)
                    },
                ) { Text(label) }
            }
        }
    }
}

@Composable
private fun AdvancedDiagnosticsCard(
    uiState: ConsoleUiState,
    socialUrl: String,
    onSocialUrlChange: (String) -> Unit,
    onSaveSocialUrl: () -> Unit,
) {
    val st = uiState.status
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            OutlinedTextField(
                value = socialUrl,
                onValueChange = onSocialUrlChange,
                label = { Text(uiState.t("label_private_server", "社群私服位址")) },
                placeholder = { Text(uiState.t("hint_private_server_empty", "留空即維持純離線模式")) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
            FilledTonalButton(onClick = onSaveSocialUrl) { Text(uiState.t("btn_apply", "套用")) }
            HorizontalDivider()
            Text(
                text = "${uiState.t("label_port", "監聽埠號")}: ${st.port}",
                style = MaterialTheme.typography.bodySmall,
            )
            Text(
                text = "${uiState.t("label_storage_path", "資料儲存路徑")}: ${st.saveDir}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (st.logs.isNotEmpty()) {
                Spacer(Modifier.height(4.dp))
                Text(uiState.t("label_recent_logs", "近期 API 日誌"), style = MaterialTheme.typography.titleSmall)
                st.logs.take(MAX_VISIBLE_LOGS).forEach { log ->
                    Text(
                        text = "[${log.time}] ${log.method} ${log.path} -> ${log.status}",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Preview(name = "Assets Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Assets Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun AssetsScreenPreview() {
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            AssetsScreen(
                uiState = ConsoleUiState(
                    loading = false,
                    status = ConsoleStatus(
                        assetsBaseReady = true,
                        overlayTw = true,
                        overlayEn = true,
                        assetsRoot = "/sdcard/Download/LegecloOffline",
                        translations = TranslationsStatus(
                            loaded = true,
                            language = "zh-TW",
                            supported = true,
                            mode = "ai",
                            aiPack = TranslationPackInfo(
                                installed = true,
                                source = "local",
                                version = "v6.0.0-ai1",
                                scenarioLines = SAMPLE_AI_SCENARIO_LINES,
                                masterCells = SAMPLE_AI_MASTER_CELLS,
                                gachaFields = SAMPLE_AI_GACHA_FIELDS,
                            ),
                        ),
                        packs = PacksStatus(packs = listOf(PackEntry("dgs-core", SAMPLE_PACK_SIZE_BYTES, true))),
                    ),
                ),
                onToggleAutoDownload = {},
                onDownloadPacks = {},
                onSyncTranslations = {},
                onImportTranslation = {},
            )
        }
    }
}

@Preview(name = "Settings Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Settings Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun SettingsScreenPreview() {
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            SettingsScreen(
                uiState = ConsoleUiState(
                    loading = false,
                    status = ConsoleStatus(config = OfflineConfigData(skipOpeningMovie = true)),
                ),
                onToggleSkipOpening = {},
                onSelectConsoleLang = {},
                onSaveSocialServerUrl = {},
            )
        }
    }
}
