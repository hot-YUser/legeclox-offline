package com.legeclo.offline.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.TranslationPackInfo
import com.legeclo.offline.ui.model.TranslationsStatus
import java.text.NumberFormat
import java.util.Locale

private val GameLanguages = listOf(
    "ja" to "日本語",
    "zh-TW" to "繁體中文",
    "en" to "English",
)

private val TranslationModes = listOf(
    Triple("official", "trans_mode_official", "僅官方"),
    Triple("community", "trans_mode_community", "官方＋人工"),
    Triple("ai", "trans_mode_ai", "＋AI機翻"),
)

@Composable
internal fun GameLanguageCard(
    uiState: ConsoleUiState,
    onSelectLang: (String) -> Unit,
    onSelectTranslationMode: (String) -> Unit,
) {
    val st = uiState.status
    val currentLang = st.config.language
    val showTranslationSource = currentLang == "zh-TW" || currentLang == "en"
    val tr = st.translations
    val activeMode = tr.mode.ifEmpty { tr.configuredMode.ifEmpty { st.translationMode.ifEmpty { "official" } } }

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                text = uiState.t("section_language", "遊戲顯示語言"),
                style = MaterialTheme.typography.titleMedium,
            )
            SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                GameLanguages.forEachIndexed { idx, (code, label) ->
                    SegmentedButton(
                        selected = currentLang == code,
                        onClick = { onSelectLang(code) },
                        shape = SegmentedButtonDefaults.itemShape(index = idx, count = GameLanguages.size),
                    ) {
                        Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            if (showTranslationSource) {
                SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                    TranslationModes.forEachIndexed { idx, (modeCode, labelKey, fallback) ->
                        SegmentedButton(
                            selected = activeMode == modeCode,
                            enabled = !uiState.busy,
                            onClick = { if (activeMode != modeCode) onSelectTranslationMode(modeCode) },
                            shape = SegmentedButtonDefaults.itemShape(index = idx, count = TranslationModes.size),
                        ) {
                            Text(uiState.t(labelKey, fallback), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
                if (tr.loaded) {
                    Text(
                        text = formatCoverageSummary(uiState, tr),
                        style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Text(
                text = uiState.t("btn_restart_notice", "切換語言後請重新啟動遊戲"),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

private fun formatCoverageSummary(uiState: ConsoleUiState, tr: TranslationsStatus): String {
    val intFmt = NumberFormat.getIntegerInstance(Locale.US)
    val eff = String.format(Locale.US, "%.1f", tr.coverage.effectivePct)
    val baseCov = uiState.t("trans_coverage_line", "官方 {official}% · 人工 {human} · AI {ai}")
        .replace("{official}", String.format(Locale.US, "%.1f", tr.coverage.officialPct))
        .replace("{human}", intFmt.format(tr.coverage.humanEntries))
        .replace("{ai}", intFmt.format(tr.coverage.aiEntries))
    val effCov = uiState.t("trans_coverage_effective", "有效覆蓋 {pct}%").replace("{pct}", eff)
    return "$baseCov · $effCov"
}

@Composable
internal fun TranslationPacksCard(
    uiState: ConsoleUiState,
    onSync: () -> Unit,
    onSaveCommunityUrl: (String) -> Unit,
    onImport: () -> Unit,
    onImportAi: () -> Unit,
    onClear: (String) -> Unit,
) {
    val tr = uiState.status.translations
    var showClearDialog by remember { mutableStateOf(false) }

    Card(modifier = Modifier.fillMaxWidth()) {
        Column {
            TranslationPackHeader(uiState = uiState, tr = tr)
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
            TranslationPackActions(
                uiState = uiState,
                onSync = onSync,
                onImport = onImport,
                onImportAi = onImportAi,
                onOpenClear = { showClearDialog = true },
            )
            HorizontalDivider()
            CommunityUrlEditorSection(
                uiState = uiState,
                initialUrl = tr.communityUrl,
                onSaveUrl = onSaveCommunityUrl,
            )
        }
    }

    if (showClearDialog) {
        ClearTranslationsDialog(
            uiState = uiState,
            onDismiss = { showClearDialog = false },
            onSelectLayer = { layer ->
                showClearDialog = false
                onClear(layer)
            },
        )
    }
}

@Composable
private fun TranslationPackHeader(uiState: ConsoleUiState, tr: TranslationsStatus) {
    val langSuffix = if (tr.supported && tr.language.isNotEmpty()) " · ${tr.language}" else ""
    Column(modifier = Modifier.padding(start = 16.dp, top = 14.dp, end = 16.dp, bottom = 4.dp)) {
        Text(
            text = uiState.t("section_translation_packs", "翻譯包") + langSuffix,
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun CommunityUrlEditorSection(
    uiState: ConsoleUiState,
    initialUrl: String,
    onSaveUrl: (String) -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    var commUrl by remember(initialUrl) { mutableStateOf(initialUrl) }

    Column {
        ListItem(
            onClick = { expanded = !expanded },
            trailingContent = {
                Icon(
                    if (expanded) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                    contentDescription = null,
                )
            },
        ) { Text(uiState.t("label_trans_community_url", "社群翻譯來源網址")) }
        if (expanded) {
            Column(
                modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = commUrl,
                    onValueChange = { commUrl = it },
                    placeholder = { Text(uiState.t("hint_trans_community_url", "留空以停用社群翻譯雲端同步")) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                FilledTonalButton(
                    onClick = { onSaveUrl(commUrl.trim()) },
                    enabled = !uiState.busy,
                ) { Text(uiState.t("btn_trans_save_url", "儲存網址")) }
            }
        }
    }
}

@Composable
private fun TranslationPackActions(
    uiState: ConsoleUiState,
    onSync: () -> Unit,
    onImport: () -> Unit,
    onImportAi: () -> Unit,
    onOpenClear: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            FilledTonalButton(onClick = onSync, enabled = !uiState.busy, modifier = Modifier.weight(1f)) {
                Text(
                    text = uiState.t("btn_trans_sync", "檢查社群翻譯更新"),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            OutlinedButton(onClick = onImport, enabled = !uiState.busy, modifier = Modifier.weight(1f)) {
                Text(
                    text = uiState.t("btn_trans_import", "匯入翻譯檔"),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            OutlinedButton(onClick = onImportAi, enabled = !uiState.busy, modifier = Modifier.weight(1f)) {
                Text(
                    text = uiState.t("btn_trans_import_ai", "匯入本機 AI 機翻包"),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            TextButton(onClick = onOpenClear, enabled = !uiState.busy, modifier = Modifier.weight(1f)) {
                Text(
                    text = uiState.t("btn_trans_clear", "清除自訂翻譯包"),
                    color = MaterialTheme.colorScheme.error,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun ClearTranslationsDialog(
    uiState: ConsoleUiState,
    onDismiss: () -> Unit,
    onSelectLayer: (String) -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(uiState.t("btn_trans_clear", "清除自訂翻譯包")) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = uiState.t("confirm_trans_clear", "確定清除所選的自訂翻譯包？此操作無法復原。"),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Spacer(Modifier.height(4.dp))
                OutlinedButton(onClick = { onSelectLayer("ai") }, modifier = Modifier.fillMaxWidth()) {
                    Text(uiState.t("btn_trans_clear_ai", "清除 AI 機翻包"))
                }
                OutlinedButton(onClick = { onSelectLayer("community") }, modifier = Modifier.fillMaxWidth()) {
                    Text(uiState.t("btn_trans_clear_community", "清除社群人工包"))
                }
                FilledTonalButton(onClick = { onSelectLayer("all") }, modifier = Modifier.fillMaxWidth()) {
                    Text(uiState.t("btn_trans_clear_all", "清除全部自訂翻譯包"))
                }
            }
        },
        confirmButton = {},
        dismissButton = { TextButton(onClick = onDismiss) { Text(uiState.t("btn_cancel", "取消")) } },
    )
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
        buildList {
            if (pack.version.isNotEmpty()) add(pack.version)
            add(entries)
            if (pack.source.isNotEmpty() && pack.source != "none") {
                add(uiState.t("trans_source_label", "來源：{src}").replace("{src}", pack.source))
            }
        }.joinToString(" · ")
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
