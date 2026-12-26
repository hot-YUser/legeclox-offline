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
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.ErrorOutline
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
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearWavyProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleHostCallbacks
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.SlotSummary
import com.legeclo.offline.ui.theme.LegecloOfflineTheme

private const val PERCENT_SCALE = 100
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
    val isDownloading = st.packs.state == "downloading" || st.packs.state == "extracting"
    val hasPackError = st.packs.state == "error" && st.packs.error.isNotBlank()

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        if (!st.hasStoragePermission) {
            item(key = "perm") { PermissionWarningCard(uiState = uiState, onGrantStorage = host.onGrantStorage) }
        }
        if (isDownloading) {
            item(key = "dl") {
                DownloadProgressCard(
                    packs = st.packs,
                    cancelLabel = uiState.t("btn_cancel_download", "取消下載"),
                    onCancel = { onAction(ConsoleAction.CancelPackDownload) },
                )
            }
        } else {
            if (hasPackError) {
                item(key = "pack_error") {
                    PackDownloadErrorCard(uiState = uiState, packs = st.packs)
                }
            }
            if (st.hasStoragePermission && st.coreReady && !st.assetsBaseReady) {
                item(key = "missing") {
                    MissingAssetsCard(
                        uiState = uiState,
                        onDownload = { onAction(ConsoleAction.StartPackDownload(it)) },
                    )
                }
            }
        }
        item(key = "launcher") {
            LauncherActionBar(
                uiState = uiState,
                activeSlot = activeSlot,
                onLaunchGame = host.onLaunchGame,
                onOpenSaveEditor = { onAction(ConsoleAction.OpenSaveEditor(null)) },
                onToggleEconomy = { id, eco -> onAction(ConsoleAction.ToggleEconomy(id, eco)) },
            )
        }
        item(key = "save_grid") {
            SaveSlotGridSection(
                uiState = uiState,
                onAction = onAction,
                onExportSlot = host.onExportSlot,
                onImportSlot = host.onImportSlot,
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
internal fun DownloadProgressCard(packs: PacksStatus, cancelLabel: String, onCancel: () -> Unit) {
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
                style = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum"),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
internal fun PackDownloadErrorCard(
    uiState: ConsoleUiState,
    packs: PacksStatus,
    modifier: Modifier = Modifier,
) {
    val detail = if (packs.currentPack.isNotEmpty()) {
        "${packs.currentPack}: ${packs.error}"
    } else {
        packs.error
    }
    Card(
        modifier = modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.errorContainer,
            contentColor = MaterialTheme.colorScheme.onErrorContainer,
        ),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Rounded.ErrorOutline, contentDescription = null)
                Text(
                    text = uiState.t("pack_download_failed", "資源包下載失敗"),
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            Text(
                text = detail,
                style = MaterialTheme.typography.bodyMedium,
            )
        }
    }
}

internal fun LazyListScope.packTransferBannerItem(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
) {
    val packs = uiState.status.packs
    val isDownloading = packs.state == "downloading" || packs.state == "extracting"
    val hasPackError = packs.state == "error" && packs.error.isNotBlank()
    if (isDownloading) {
        item(key = "dl") {
            DownloadProgressCard(
                packs = packs,
                cancelLabel = uiState.t("btn_cancel_download", "取消下載"),
                onCancel = { onAction(ConsoleAction.CancelPackDownload) },
            )
        }
    } else if (hasPackError) {
        item(key = "pack_error") {
            PackDownloadErrorCard(uiState = uiState, packs = packs)
        }
    }
}

@Composable
private fun LauncherActionBar(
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
                    onClick = { if (targetSlotId.isNotEmpty()) onToggleEconomy(targetSlotId, nextEconomy) },
                    enabled = st.coreReady && targetSlotId.isNotEmpty(),
                    leadingIcon = { Icon(Icons.Rounded.SwapHoriz, contentDescription = null) },
                    label = { Text(ecoLabel, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                )
            }
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Button(onClick = onLaunchGame, enabled = st.coreReady, modifier = Modifier.weight(1f)) {
                    Icon(Icons.Rounded.PlayArrow, contentDescription = null)
                    Spacer(Modifier.width(6.dp))
                    Text(uiState.t("btn_launch", "啟動遊戲"), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                FilledTonalButton(onClick = onOpenSaveEditor, enabled = st.coreReady, modifier = Modifier.weight(1f)) {
                    Icon(Icons.Rounded.Tune, contentDescription = null)
                    Spacer(Modifier.width(6.dp))
                    Text(uiState.t("btn_edit_progress", "調整進度"), maxLines = 1, overflow = TextOverflow.Ellipsis)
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
            assetsBaseReady = true,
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
