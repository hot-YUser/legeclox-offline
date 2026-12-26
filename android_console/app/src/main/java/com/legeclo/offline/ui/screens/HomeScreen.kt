package com.legeclo.offline.ui.screens

import android.content.res.Configuration
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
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
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.isActiveTransfer
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleHostCallbacks
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SlotSummary
import com.legeclo.offline.ui.theme.LegecloOfflineTheme

private val HomeGameLanguages = listOf(
    "ja" to "日本語",
    "zh-TW" to "繁體中文",
    "en" to "English",
)

private const val SAMPLE_RANK = 100
private const val SAMPLE_MR = 20
private const val SAMPLE_P1_CH = 152
private const val SAMPLE_P2_CH = 205
private const val SAMPLE_MAIN_CHARS = 301
private const val SAMPLE_SUPP_CHARS = 138
private const val SAMPLE_UPDATED_AT = 1_766_763_000L

@Composable
fun HomeScreen(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
    modifier: Modifier = Modifier,
) {
    val st = uiState.status
    val activeSlot = st.slots.firstOrNull { it.active } ?: st.slots.firstOrNull()

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        if (!st.hasStoragePermission) {
            item(key = "perm") { PermissionWarningCard(uiState = uiState, onGrantStorage = host.onGrantStorage) }
        }
        item(key = "launcher") {
            LauncherActionBar(
                uiState = uiState,
                activeSlot = activeSlot,
                onAction = onAction,
                host = host,
            )
        }
        item(key = "game_language") {
            HomeGameLanguageCard(
                uiState = uiState,
                onSelectLang = host.onGameLanguageChanged,
            )
        }
        item(key = "save_grid") {
            SaveSlotGridSection(
                uiState = uiState,
                onAction = onAction,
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
                text = uiState.t("perm_required_msg", "請先開啟「所有檔案存取權」以讀取離線資源包與存檔。"),
                style = MaterialTheme.typography.bodyMedium,
            )
            Button(onClick = onGrantStorage) {
                Text(uiState.t("btn_grant_storage", "授予存取權限"))
            }
        }
    }
}

@Composable
private fun LauncherActionBar(
    uiState: ConsoleUiState,
    activeSlot: SlotSummary?,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
) {
    val st = uiState.status
    val packs = st.packs
    val isTransferring = packs.isActiveTransfer()
    val hasPackError = !isTransferring && packs.state == "error" && packs.error.isNotBlank()
    val ecoLabel = if (st.economyMode == "normal") {
        uiState.t("eco_normal", "正常消耗")
    } else {
        uiState.t("eco_sandbox", "無限資源")
    }
    val targetSlotId = activeSlot?.id?.ifEmpty { null } ?: st.activeSlotId
    val nextEconomy = if (st.economyMode == "normal") "sandbox" else "normal"
    val progLine = formatSlotProgress(st.rank, st.masterRank, st.mainPart, st.mainChapter, st.mainChars + st.suppChars)

    ElevatedCard(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(18.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f).padding(end = 10.dp)) {
                    Text(
                        text = activeSlot?.name ?: "Slot 1",
                        style = MaterialTheme.typography.titleLarge,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = progLine,
                        style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                AssistChip(
                    onClick = {
                        if (targetSlotId.isNotEmpty()) {
                            onAction(ConsoleAction.ToggleEconomy(targetSlotId, nextEconomy))
                        }
                    },
                    enabled = st.coreReady && targetSlotId.isNotEmpty(),
                    leadingIcon = { Icon(Icons.Rounded.SwapHoriz, contentDescription = null) },
                    label = { Text(ecoLabel, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                )
            }
            if (isTransferring) {
                PackTransferProgressSection(uiState = uiState, packs = packs)
            } else if (!st.assetsReady && hasPackError) {
                PackInlineErrorBox(uiState = uiState, packs = packs)
            }
            LauncherActionButtons(
                uiState = uiState,
                isTransferring = isTransferring,
                onAction = onAction,
                host = host,
            )
        }
    }
}

@Composable
private fun LauncherActionButtons(
    uiState: ConsoleUiState,
    isTransferring: Boolean,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
) {
    val st = uiState.status
    val editLabel = uiState.t("btn_edit_progress", "調整進度")
    val onOpenEditor = { onAction(ConsoleAction.OpenSaveEditor(null)) }
    when {
        isTransferring -> Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            OutlinedButton(
                onClick = { onAction(ConsoleAction.CancelPackDownload) },
                modifier = Modifier.weight(1f),
            ) {
                Icon(Icons.Rounded.Close, contentDescription = null)
                Spacer(Modifier.width(6.dp))
                Text(uiState.t("btn_cancel_download", "取消下載"), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            EditProgressTonalButton(
                label = editLabel,
                enabled = st.coreReady,
                onClick = onOpenEditor,
                modifier = Modifier.weight(1f),
            )
        }
        st.assetsReady -> Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Button(onClick = host.onLaunchGame, enabled = st.coreReady, modifier = Modifier.weight(1f)) {
                Icon(Icons.Rounded.PlayArrow, contentDescription = null)
                Spacer(Modifier.width(6.dp))
                Text(uiState.t("btn_launch", "啟動遊戲"), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            EditProgressTonalButton(
                label = editLabel,
                enabled = st.coreReady,
                onClick = onOpenEditor,
                modifier = Modifier.weight(1f),
            )
        }
        else -> LauncherDownloadButtons(
            uiState = uiState,
            editLabel = editLabel,
            onDownloadClick = {
                if (!st.hasStoragePermission) host.onGrantStorage() else onAction(ConsoleAction.StartPackDownload)
            },
            onOpenEditor = onOpenEditor,
        )
    }
}

@Composable
private fun LauncherDownloadButtons(
    uiState: ConsoleUiState,
    editLabel: String,
    onDownloadClick: () -> Unit,
    onOpenEditor: () -> Unit,
) {
    val st = uiState.status
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(
            onClick = onDownloadClick,
            enabled = !st.hasStoragePermission || st.coreReady,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Icon(Icons.Rounded.CloudDownload, contentDescription = null)
            Spacer(Modifier.width(6.dp))
            Text(
                text = formatDownloadButtonLabel(uiState, st.packs),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        EditProgressTonalButton(
            label = editLabel,
            enabled = st.coreReady,
            onClick = onOpenEditor,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun EditProgressTonalButton(
    label: String,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    FilledTonalButton(onClick = onClick, enabled = enabled, modifier = modifier) {
        Icon(Icons.Rounded.Tune, contentDescription = null)
        Spacer(Modifier.width(6.dp))
        Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun HomeGameLanguageCard(
    uiState: ConsoleUiState,
    onSelectLang: (String) -> Unit,
) {
    val currentLang = uiState.status.config.language
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                text = uiState.t("section_language", "遊戲顯示語言"),
                style = MaterialTheme.typography.titleMedium,
            )
            SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                HomeGameLanguages.forEachIndexed { idx, (code, label) ->
                    SegmentedButton(
                        selected = currentLang == code,
                        onClick = { onSelectLang(code) },
                        shape = SegmentedButtonDefaults.itemShape(index = idx, count = HomeGameLanguages.size),
                    ) {
                        Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
    }
}

@Preview(name = "Home Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Home Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun HomeScreenPreview() {
    val sample = ConsoleUiState(
        loading = false,
        status = ConsoleStatus(
            coreReady = true,
            hasStoragePermission = true,
            assetsReady = true,
            economyMode = "normal",
            rank = SAMPLE_RANK,
            mainPart = 1,
            mainChapter = SAMPLE_P1_CH,
            mainChars = SAMPLE_MAIN_CHARS,
            suppChars = SAMPLE_SUPP_CHARS,
            activeSlotId = "slot_2",
            slots = listOf(
                SlotSummary(
                    "slot_1", "全解鎖存檔", "full_max", "sandbox", "隊長",
                    SAMPLE_RANK, SAMPLE_MR, 2, SAMPLE_P2_CH, SAMPLE_MAIN_CHARS, SAMPLE_SUPP_CHARS,
                    false, SAMPLE_UPDATED_AT,
                ),
                SlotSummary(
                    "slot_2", "第 1 部全破", "part1_clear", "normal", "隊長",
                    SAMPLE_RANK, 0, 1, SAMPLE_P1_CH, SAMPLE_MAIN_CHARS, SAMPLE_SUPP_CHARS,
                    true, SAMPLE_UPDATED_AT,
                ),
            ),
        ),
    )
    val dummyHost = ConsoleHostCallbacks({}, {}, {}, {}, {}, {}, {})
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            HomeScreen(uiState = sample, onAction = {}, host = dummyHost)
        }
    }
}
