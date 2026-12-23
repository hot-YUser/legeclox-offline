package com.legeclo.offline.ui.screens

import android.content.res.Configuration
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.FolderOpen
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ElevatedCard
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearWavyProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.OfflineConfigData
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.SlotSummary
import com.legeclo.offline.ui.model.TranslationCoverage
import com.legeclo.offline.ui.model.TranslationsStatus
import com.legeclo.offline.ui.theme.LegecloOfflineTheme
import java.text.NumberFormat
import java.util.Locale

private const val PERCENT_SCALE = 100
private const val SAMPLE_RANK = 100
private const val SAMPLE_MR = 20
private const val SAMPLE_P1_CH = 152
private const val SAMPLE_P2_CH = 205
private const val SAMPLE_MAIN_CHARS = 301
private const val SAMPLE_SUPP_CHARS = 138
private const val SAMPLE_OFFICIAL_PCT = 85.4
private const val SAMPLE_AI_ENTRIES = 33_933
private const val SAMPLE_EFFECTIVE_PCT = 100.0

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
fun HomeScreen(
    uiState: ConsoleUiState,
    onGrantStorage: () -> Unit,
    onDownloadPacks: (String) -> Unit,
    onCancelDownload: () -> Unit,
    onLaunchGame: () -> Unit,
    onOpenSaveEditor: () -> Unit,
    onSelectGameLang: (String) -> Unit,
    onSelectTranslationMode: (String) -> Unit,
    onSelectSlot: (String) -> Unit,
    onToggleEconomy: (slotId: String, nextEconomy: String) -> Unit,
    onNewSlotClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val st = uiState.status
    val activeSlot = st.slots.firstOrNull { it.active } ?: st.slots.firstOrNull()
    val isDownloading = st.packs.state == "downloading" || st.packs.state == "extracting"

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        if (!st.hasStoragePermission) {
            item(key = "perm") { PermissionWarningCard(uiState = uiState, onGrantStorage = onGrantStorage) }
        }
        if (isDownloading) {
            item(key = "dl") {
                DownloadProgressCard(
                    packs = st.packs,
                    cancelLabel = uiState.t("btn_cancel_download", "取消下載"),
                    onCancel = onCancelDownload,
                )
            }
        } else if (st.hasStoragePermission && st.coreReady && !st.assetsBaseReady) {
            item(key = "missing") { MissingAssetsCard(uiState = uiState, onDownload = onDownloadPacks) }
        }
        item(key = "hero") {
            ActiveSaveHeroCard(
                uiState = uiState,
                activeSlot = activeSlot,
                onLaunchGame = onLaunchGame,
                onOpenSaveEditor = onOpenSaveEditor,
                onToggleEconomy = onToggleEconomy,
            )
        }
        item(key = "lang") {
            GameLanguageCard(
                uiState = uiState,
                onSelectLang = onSelectGameLang,
                onSelectTranslationMode = onSelectTranslationMode,
            )
        }
        item(key = "quick_slots") {
            QuickSlotSwitcherCard(
                title = uiState.t("section_quick_slots", "快速切換存檔"),
                newSlotLabel = uiState.t("btn_new_slot", "新增存檔"),
                slots = st.slots,
                onSelectSlot = onSelectSlot,
                onNewSlotClick = onNewSlotClick,
            )
        }
    }
}

@Composable
private fun PermissionWarningCard(uiState: ConsoleUiState, onGrantStorage: () -> Unit) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.errorContainer,
            contentColor = MaterialTheme.colorScheme.onErrorContainer,
        ),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Rounded.FolderOpen, contentDescription = null)
                Text(
                    text = uiState.t("perm_required_title", "需要共用儲存存取權限"),
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            Text(
                text = uiState.t("perm_required_msg", "請先開啟「所有檔案存取權」以讀取離線資源包。"),
                style = MaterialTheme.typography.bodyMedium,
            )
            Button(onClick = onGrantStorage) {
                Text(uiState.t("btn_grant_storage", "授予存取權限"))
            }
        }
    }
}

@Composable
private fun MissingAssetsCard(uiState: ConsoleUiState, onDownload: (String) -> Unit) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.tertiaryContainer,
            contentColor = MaterialTheme.colorScheme.onTertiaryContainer,
        ),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Rounded.CloudDownload, contentDescription = null)
                Text(
                    text = uiState.t("assets_missing_title", "尚未下載離線資源包"),
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            Text(
                text = uiState.t("assets_missing_msg", "請先下載必要資源包，或將離線資源放至共用下載目錄。"),
                style = MaterialTheme.typography.bodyMedium,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = { onDownload("required") }) {
                    Text(uiState.t("btn_download_required", "下載必要資源"))
                }
                FilledTonalButton(onClick = { onDownload("all") }) {
                    Text(uiState.t("btn_download_all", "下載全部資源"))
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun DownloadProgressCard(packs: PacksStatus, cancelLabel: String, onCancel: () -> Unit) {
    val progress = if (packs.totalBytes > 0L) {
        (packs.doneBytes.toFloat() / packs.totalBytes.toFloat()).coerceIn(0f, 1f)
    } else {
        0f
    }
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = packs.currentPack.ifEmpty { packs.state },
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                TextButton(onClick = onCancel) { Text(cancelLabel) }
            }
            LinearWavyProgressIndicator(progress = { progress }, modifier = Modifier.fillMaxWidth())
            Text(
                text = "${(progress * PERCENT_SCALE).toInt()}%",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun ActiveSaveHeroCard(
    uiState: ConsoleUiState,
    activeSlot: SlotSummary?,
    onLaunchGame: () -> Unit,
    onOpenSaveEditor: () -> Unit,
    onToggleEconomy: (slotId: String, nextEconomy: String) -> Unit,
) {
    val st = uiState.status
    val ecoLabel = if (st.economyMode == "normal") {
        uiState.t("eco_normal", "正常消耗")
    } else {
        uiState.t("eco_sandbox", "無限資源")
    }
    val targetSlotId = activeSlot?.id?.ifEmpty { null } ?: st.activeSlotId
    val nextEconomy = if (st.economyMode == "normal") "sandbox" else "normal"
    val rankText = if (st.masterRank > 0) "Lv.${st.rank} +${st.masterRank}" else "Lv.${st.rank}"
    val mainText = if (st.mainPart > 0) "P${st.mainPart}-${st.mainChapter}" else "0"
    val charsText = "${st.mainChars + st.suppChars}/439"

    ElevatedCard(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            HeroHeaderRow(
                slotName = activeSlot?.name ?: "Slot 1",
                playerName = activeSlot?.playerName.orEmpty(),
                ecoLabel = ecoLabel,
                enabled = st.coreReady && targetSlotId.isNotEmpty(),
                onToggleEconomy = {
                    if (targetSlotId.isNotEmpty()) {
                        onToggleEconomy(targetSlotId, nextEconomy)
                    }
                },
            )
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                HeroMetricTile(uiState.t("label_rank", "Rank"), rankText, Modifier.weight(1f))
                HeroMetricTile(uiState.t("label_main_story", "主線"), mainText, Modifier.weight(1f))
                HeroMetricTile(uiState.t("label_characters", "角色"), charsText, Modifier.weight(1f))
            }
            HeroActionButtons(
                launchLabel = uiState.t("btn_launch", "啟動遊戲"),
                editLabel = uiState.t("btn_edit_progress", "調整進度"),
                enabled = st.coreReady,
                onLaunchGame = onLaunchGame,
                onOpenSaveEditor = onOpenSaveEditor,
            )
        }
    }
}

@Composable
private fun HeroHeaderRow(
    slotName: String,
    playerName: String,
    ecoLabel: String,
    enabled: Boolean,
    onToggleEconomy: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = slotName,
                style = MaterialTheme.typography.headlineSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = playerName,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        AssistChip(
            onClick = onToggleEconomy,
            enabled = enabled,
            leadingIcon = { Icon(Icons.Rounded.SwapHoriz, contentDescription = null) },
            label = { Text(ecoLabel, maxLines = 1, overflow = TextOverflow.Ellipsis) },
        )
    }
}

@Composable
private fun HeroActionButtons(
    launchLabel: String,
    editLabel: String,
    enabled: Boolean,
    onLaunchGame: () -> Unit,
    onOpenSaveEditor: () -> Unit,
) {
    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Button(onClick = onLaunchGame, enabled = enabled, modifier = Modifier.weight(1f)) {
            Icon(Icons.Rounded.PlayArrow, contentDescription = null)
            Spacer(Modifier.width(6.dp))
            Text(launchLabel, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        FilledTonalButton(onClick = onOpenSaveEditor, enabled = enabled, modifier = Modifier.weight(1f)) {
            Icon(Icons.Rounded.Tune, contentDescription = null)
            Spacer(Modifier.width(6.dp))
            Text(editLabel, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun HeroMetricTile(label: String, value: String, modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier,
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        shape = MaterialTheme.shapes.medium,
    ) {
        Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
            Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(2.dp))
            Text(value, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun GameLanguageCard(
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
                    val intFmt = NumberFormat.getIntegerInstance(Locale.US)
                    val covText = uiState.t("trans_coverage_line", "官方 {official}% · 人工 {human} · AI {ai}")
                        .replace("{official}", String.format(Locale.US, "%.1f", tr.coverage.officialPct))
                        .replace("{human}", intFmt.format(tr.coverage.humanEntries))
                        .replace("{ai}", intFmt.format(tr.coverage.aiEntries))
                    Text(
                        text = covText,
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

@Composable
private fun QuickSlotSwitcherCard(
    title: String,
    newSlotLabel: String,
    slots: List<SlotSummary>,
    onSelectSlot: (String) -> Unit,
    onNewSlotClick: () -> Unit,
) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(text = title, style = MaterialTheme.typography.titleMedium)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                slots.forEach { slot ->
                    FilterChip(
                        selected = slot.active,
                        onClick = { if (!slot.active) onSelectSlot(slot.id) },
                        label = { Text("${slot.name} · R${slot.rank}") },
                    )
                }
                FilterChip(
                    selected = false,
                    onClick = onNewSlotClick,
                    leadingIcon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                    label = { Text(newSlotLabel) },
                )
            }
        }
    }
}

@Preview(name = "Home Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Home Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun HomeScreenPreview() {
    val sampleCov = TranslationCoverage(
        officialPct = SAMPLE_OFFICIAL_PCT,
        aiEntries = SAMPLE_AI_ENTRIES,
        totalMissing = SAMPLE_AI_ENTRIES,
        effectivePct = SAMPLE_EFFECTIVE_PCT,
    )
    val sample = ConsoleUiState(
        loading = false,
        status = ConsoleStatus(
            coreReady = true,
            hasStoragePermission = true,
            assetsBaseReady = true,
            config = OfflineConfigData(language = "zh-TW"),
            economyMode = "normal",
            rank = SAMPLE_RANK,
            mainPart = 1,
            mainChapter = SAMPLE_P1_CH,
            mainChars = SAMPLE_MAIN_CHARS,
            suppChars = SAMPLE_SUPP_CHARS,
            activeSlotId = "slot_2",
            translationMode = "ai",
            translations = TranslationsStatus(
                loaded = true,
                language = "zh-TW",
                supported = true,
                mode = "ai",
                coverage = sampleCov,
            ),
            slots = listOf(
                SlotSummary(
                    "slot_1", "全解鎖存檔", "full_max", "sandbox", "隊長",
                    SAMPLE_RANK, SAMPLE_MR, 2, SAMPLE_P2_CH, SAMPLE_MAIN_CHARS, SAMPLE_SUPP_CHARS, false,
                ),
                SlotSummary(
                    "slot_2", "第 1 部全破", "part1_clear", "normal", "隊長",
                    SAMPLE_RANK, 0, 1, SAMPLE_P1_CH, SAMPLE_MAIN_CHARS, SAMPLE_SUPP_CHARS, true,
                ),
            ),
        ),
    )
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            HomeScreen(
                uiState = sample,
                onGrantStorage = {},
                onDownloadPacks = {},
                onCancelDownload = {},
                onLaunchGame = {},
                onOpenSaveEditor = {},
                onSelectGameLang = {},
                onSelectTranslationMode = {},
                onSelectSlot = {},
                onToggleEconomy = { _, _ -> },
                onNewSlotClick = {},
            )
        }
    }
}
