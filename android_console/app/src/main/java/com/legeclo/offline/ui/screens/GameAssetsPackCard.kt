package com.legeclo.offline.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Inventory2
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearWavyProgressIndicator
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.isActiveTransfer
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PackEntry
import com.legeclo.offline.ui.model.PacksStatus

private const val PERCENT_SCALE = 100
private val INLINE_ERROR_ICON_SIZE = 18.dp

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun PackTransferProgressSection(
    uiState: ConsoleUiState,
    packs: PacksStatus,
    modifier: Modifier = Modifier,
) {
    val progress = overallPackProgress(packs)
    val pct = (progress * PERCENT_SCALE).toInt().coerceIn(0, PERCENT_SCALE)
    val capacity = formatTransferCapacity(packs.overallDownloadedBytes, packs.overallTotalBytes)
    val packCount = if (packs.totalPacks > 0) {
        uiState.t("assets_progress_packs", "{done} / {total} 套件")
            .replace("{done}", packs.installedPacks.toString())
            .replace("{total}", packs.totalPacks.toString())
    } else {
        ""
    }
    val metricsRight = listOf(capacity, packCount).filter { it.isNotEmpty() }.joinToString(" · ")
    val activeLabel = packs.activePackLabel.ifEmpty { packs.currentPack }

    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        LinearWavyProgressIndicator(progress = { progress }, modifier = Modifier.fillMaxWidth())
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "$pct%",
                style = MaterialTheme.typography.labelLarge.copy(fontFeatureSettings = "tnum"),
                color = MaterialTheme.colorScheme.primary,
            )
            if (metricsRight.isNotEmpty()) {
                Text(
                    text = metricsRight,
                    style = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum"),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Text(
            text = formatTransferPhaseLine(uiState, packs),
            style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (activeLabel.isNotEmpty()) {
            Text(
                text = activeLabel,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
internal fun PackInlineErrorBox(
    uiState: ConsoleUiState,
    packs: PacksStatus,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = MaterialTheme.shapes.small,
        color = MaterialTheme.colorScheme.errorContainer,
        contentColor = MaterialTheme.colorScheme.onErrorContainer,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                Icons.Rounded.ErrorOutline,
                contentDescription = null,
                modifier = Modifier.size(INLINE_ERROR_ICON_SIZE),
            )
            Text(
                text = "${uiState.t("pack_download_failed", "資源包下載失敗")}：${formatPackErrorDetail(packs)}",
                style = MaterialTheme.typography.bodySmall,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
internal fun GameAssetsPackCard(
    uiState: ConsoleUiState,
    onStartDownload: () -> Unit,
    onCancelDownload: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val st = uiState.status
    val packs = st.packs
    val isTransferring = packs.isActiveTransfer()

    Card(modifier = modifier.fillMaxWidth()) {
        Column {
            Column(
                modifier = Modifier.padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                GameAssetsCardHeader(uiState = uiState, assetsReady = st.assetsReady, packs = packs)
                when {
                    isTransferring -> {
                        PackTransferProgressSection(uiState = uiState, packs = packs)
                        OutlinedButton(
                            onClick = onCancelDownload,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Icon(Icons.Rounded.Close, contentDescription = null)
                            Spacer(Modifier.width(6.dp))
                            Text(uiState.t("btn_cancel_download", "取消下載"))
                        }
                    }
                    st.assetsReady -> GameAssetsCompleteBody(
                        uiState = uiState,
                        packs = packs,
                        assetsRoot = st.assetsRoot,
                    )
                    else -> GameAssetsIncompleteBody(
                        uiState = uiState,
                        packs = packs,
                        downloadEnabled = !st.hasStoragePermission || st.coreReady,
                        onStartDownload = onStartDownload,
                    )
                }
            }
            if (packs.packs.isNotEmpty()) {
                HorizontalDivider()
                PackDetailsExpandableSection(uiState = uiState, packs = packs)
            }
        }
    }
}

@Composable
private fun GameAssetsCardHeader(
    uiState: ConsoleUiState,
    assetsReady: Boolean,
    packs: PacksStatus,
) {
    val cs = MaterialTheme.colorScheme
    val isTransferring = packs.isActiveTransfer()
    val statusText = when {
        packs.state == "verifying" -> uiState.t("dl_verifying", "校驗中...")
        packs.state == "extracting" -> uiState.t("dl_extracting", "解壓中...")
        isTransferring -> uiState.t("dl_downloading", "下載中...")
        assetsReady -> uiState.t("assets_status_complete", "已完整安裝")
        else -> uiState.t("assets_status_incomplete", "尚未完整安裝")
    }
    val badgeBg = if (assetsReady || isTransferring) cs.primaryContainer else cs.tertiaryContainer
    val badgeFg = if (assetsReady || isTransferring) cs.onPrimaryContainer else cs.onTertiaryContainer

    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            modifier = Modifier.weight(1f),
        ) {
            Icon(Icons.Rounded.Inventory2, contentDescription = null)
            Text(
                text = uiState.t("section_game_assets", "遊戲資源包"),
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Surface(shape = MaterialTheme.shapes.extraLarge, color = badgeBg, contentColor = badgeFg) {
            Text(
                text = statusText,
                style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
            )
        }
    }
}

@Composable
private fun GameAssetsCompleteBody(
    uiState: ConsoleUiState,
    packs: PacksStatus,
    assetsRoot: String,
) {
    val summaryParts = buildList {
        if (packs.overallTotalBytes > 0L) add(formatByteSize(packs.overallTotalBytes, compact = true))
        if (packs.totalPacks > 0) {
            add(
                uiState.t("assets_progress_packs", "{done} / {total} 套件")
                    .replace("{done}", packs.installedPacks.toString())
                    .replace("{total}", packs.totalPacks.toString())
            )
        }
    }.joinToString(" · ")

    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (summaryParts.isNotEmpty()) {
            Text(
                text = summaryParts,
                style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
        if (assetsRoot.isNotEmpty()) {
            Text(
                text = assetsRoot,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun GameAssetsIncompleteBody(
    uiState: ConsoleUiState,
    packs: PacksStatus,
    downloadEnabled: Boolean,
    onStartDownload: () -> Unit,
) {
    val hasPartial = packs.installedPacks > 0 || packs.overallDownloadedBytes > 0L
    val hasError = packs.state == "error" && packs.error.isNotBlank()
    val missingBytes = resolveRemainingBytes(packs)
    val packsLabel = if (packs.totalPacks > 0) {
        uiState.t("assets_progress_packs", "{done} / {total} 套件")
            .replace("{done}", packs.installedPacks.toString())
            .replace("{total}", packs.totalPacks.toString())
    } else {
        ""
    }
    val missingLabel = if (missingBytes > 0L) {
        uiState.t("assets_missing_size", "尚缺 {size}")
            .replace("{size}", formatByteSize(missingBytes, compact = true))
    } else {
        ""
    }
    val summaryLine = listOf(packsLabel, missingLabel).filter { it.isNotEmpty() }.joinToString(" · ")

    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (hasPartial) {
            LinearWavyProgressIndicator(
                progress = { overallPackProgress(packs) },
                modifier = Modifier.fillMaxWidth(),
            )
        }
        if (summaryLine.isNotEmpty()) {
            Text(
                text = summaryLine,
                style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (hasError) {
            PackInlineErrorBox(uiState = uiState, packs = packs)
        }
        Button(
            onClick = onStartDownload,
            enabled = downloadEnabled,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Icon(Icons.Rounded.CloudDownload, contentDescription = null)
            Spacer(Modifier.width(6.dp))
            Text(
                text = formatDownloadButtonLabel(uiState, packs),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun PackDetailsExpandableSection(
    uiState: ConsoleUiState,
    packs: PacksStatus,
) {
    var expanded by remember { mutableStateOf(false) }
    val done = if (packs.totalPacks > 0) packs.installedPacks else packs.packs.count { it.installed }
    val total = if (packs.totalPacks > 0) packs.totalPacks else packs.packs.size
    val title = uiState.t("assets_pack_details", "檢視套件明細（{done} / {total}）")
        .replace("{done}", done.toString())
        .replace("{total}", total.toString())
    val readyText = uiState.t("status_ready", "就緒")
    val missingText = uiState.t("status_missing", "未配置")

    Column {
        ListItem(
            onClick = { expanded = !expanded },
            trailingContent = {
                Icon(
                    if (expanded) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                    contentDescription = null,
                )
            },
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
            )
        }
        if (expanded) {
            Column(
                modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                packs.packs.forEach { pack ->
                    PackDetailRow(pack = pack, readyText = readyText, missingText = missingText)
                }
            }
        }
    }
}

@Composable
private fun PackDetailRow(
    pack: PackEntry,
    readyText: String,
    missingText: String,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f).padding(end = 10.dp)) {
            Text(
                text = pack.label.ifEmpty { pack.id },
                style = MaterialTheme.typography.bodySmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = formatByteSize(pack.sizeBytes),
                style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Text(
            text = if (pack.installed) readyText else missingText,
            style = MaterialTheme.typography.labelMedium,
            color = if (pack.installed) {
                MaterialTheme.colorScheme.primary
            } else {
                MaterialTheme.colorScheme.onSurfaceVariant
            },
        )
    }
}
