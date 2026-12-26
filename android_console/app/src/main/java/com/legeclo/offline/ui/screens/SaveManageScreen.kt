package com.legeclo.offline.ui.screens

import android.content.res.Configuration
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.RestartAlt
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.Upload
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleHostCallbacks
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SlotSummary
import com.legeclo.offline.ui.theme.LegecloOfflineTheme

private val ACTIVE_CARD_BORDER = 1.5.dp
private val BADGE_BOX_SIZE = 28.dp
private val BADGE_ICON_SIZE = 16.dp
private val MINI_ACTION_ICON_SIZE = 16.dp
private const val PREVIEW_RANK = 100
private const val PREVIEW_MR = 20
private const val PREVIEW_P1_CH = 152
private const val PREVIEW_P2_CH = 205
private const val PREVIEW_MAIN_CHARS = 301
private const val PREVIEW_SUPP_CHARS = 138
private const val PREVIEW_TS = 1_766_763_000L

@Composable
fun SaveManageScreen(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
    modifier: Modifier = Modifier,
) {
    val slots = uiState.status.slots
    var modals by remember { mutableStateOf(SlotModalState()) }

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "toolbar") {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.End,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                FilledTonalButton(
                    onClick = { modals = modals.copy(showNew = true) },
                    enabled = uiState.status.coreReady,
                ) {
                    Icon(Icons.Rounded.Add, contentDescription = null)
                    Spacer(Modifier.width(6.dp))
                    Text(uiState.t("btn_new_slot", "新增存檔"))
                }
            }
        }
        itemsIndexed(slots, key = { _, slot -> slot.id }) { index, slot ->
            SaveManageSlotCard(
                index = index,
                slot = slot,
                canDelete = slots.size > 1,
                uiState = uiState,
                onAction = onAction,
                host = host,
                onOpenModal = { modals = it(modals) },
            )
        }
    }

    SlotModalsHost(
        uiState = uiState,
        modals = modals,
        onUpdateModals = { modals = it },
        onAction = onAction,
    )
}

@Composable
private fun SaveManageSlotCard(
    index: Int,
    slot: SlotSummary,
    canDelete: Boolean,
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    host: ConsoleHostCallbacks,
    onOpenModal: ((SlotModalState) -> SlotModalState) -> Unit,
) {
    val cs = MaterialTheme.colorScheme
    val cardColors = if (slot.active) {
        CardDefaults.cardColors(containerColor = cs.primaryContainer, contentColor = cs.onPrimaryContainer)
    } else {
        CardDefaults.cardColors(containerColor = cs.surfaceContainerLow, contentColor = cs.onSurface)
    }
    val border = if (slot.active) {
        BorderStroke(ACTIVE_CARD_BORDER, cs.primary)
    } else {
        BorderStroke(1.dp, cs.outlineVariant)
    }

    Card(modifier = Modifier.fillMaxWidth(), colors = cardColors, border = border) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            SaveManageCardHeader(
                slotNo = formatSlotNumber(index),
                slot = slot,
                uiState = uiState,
                onToggleEconomy = { nextEco -> onAction(ConsoleAction.ToggleEconomy(slot.id, nextEco)) },
            )
            SaveManageCardProgress(slot = slot, uiState = uiState)
            SaveManagePrimaryActions(
                slot = slot,
                uiState = uiState,
                onUseSlot = { onAction(ConsoleAction.SelectSlot(slot.id)) },
                onEditProgress = { onAction(ConsoleAction.OpenSaveEditor(slot.id)) },
            )
            HorizontalDivider(color = cs.outlineVariant)
            SaveManageSecondaryActions(
                slot = slot,
                canDelete = canDelete,
                uiState = uiState,
                onRename = { onOpenModal { it.copy(rename = slot) } },
                onDuplicate = { onAction(ConsoleAction.DuplicateSlot(slot.id)) },
                onExport = { host.onExportSlot(slot.id) },
                onImport = { host.onImportSlot(slot.id) },
                onReset = { onOpenModal { it.copy(reset = slot) } },
                onDelete = { onOpenModal { it.copy(delete = slot) } },
            )
        }
    }
}

@Composable
private fun SaveManageCardHeader(
    slotNo: String,
    slot: SlotSummary,
    uiState: ConsoleUiState,
    onToggleEconomy: (String) -> Unit,
) {
    val nextEco = if (slot.economyMode == "normal") "sandbox" else "normal"
    val ecoLabel = if (slot.economyMode == "normal") {
        uiState.t("eco_normal", "正常消耗")
    } else {
        uiState.t("eco_sandbox", "無限資源")
    }

    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SaveManageSlotTitle(
            slotNo = slotNo,
            slot = slot,
            activeLabel = uiState.t("slot_active", "使用中"),
            modifier = Modifier
                .weight(1f)
                .padding(end = 8.dp),
        )
        AssistChip(
            onClick = { onToggleEconomy(nextEco) },
            enabled = uiState.status.coreReady,
            leadingIcon = { Icon(Icons.Rounded.SwapHoriz, contentDescription = null) },
            label = { Text(ecoLabel, maxLines = 1, overflow = TextOverflow.Ellipsis) },
        )
    }
}

@Composable
private fun SaveManageSlotTitle(
    slotNo: String,
    slot: SlotSummary,
    activeLabel: String,
    modifier: Modifier = Modifier,
) {
    val cs = MaterialTheme.colorScheme
    val badge = modeBadgeStyle(slot.mode, slot.active)
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Surface(
            shape = MaterialTheme.shapes.small,
            color = badge.containerColor,
            contentColor = badge.contentColor,
            modifier = Modifier.size(BADGE_BOX_SIZE),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(badge.icon, contentDescription = null, modifier = Modifier.size(BADGE_ICON_SIZE))
            }
        }
        Column(modifier = Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = slotNo,
                    style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                    color = if (slot.active) cs.onPrimaryContainer else cs.onSurfaceVariant,
                )
                if (slot.active) {
                    Surface(shape = MaterialTheme.shapes.extraLarge, color = cs.primary, contentColor = cs.onPrimary) {
                        Text(
                            text = activeLabel,
                            style = MaterialTheme.typography.labelSmall,
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                        )
                    }
                }
            }
            Text(
                text = slot.name.ifEmpty { slotNo },
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SaveManageCardProgress(slot: SlotSummary, uiState: ConsoleUiState) {
    val cs = MaterialTheme.colorScheme
    val secondaryColor = if (slot.active) cs.onPrimaryContainer else cs.onSurfaceVariant
    val ts = formatSlotTimestamp(slot.updatedAt)

    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(
            text = formatSlotProgressDetail(uiState, slot),
            style = MaterialTheme.typography.bodyMedium.copy(fontFeatureSettings = "tnum"),
            color = secondaryColor,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
        if (ts.isNotEmpty()) {
            Text(
                text = ts,
                style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                color = secondaryColor,
            )
        }
    }
}

@Composable
private fun SaveManagePrimaryActions(
    slot: SlotSummary,
    uiState: ConsoleUiState,
    onUseSlot: () -> Unit,
    onEditProgress: () -> Unit,
) {
    val enabled = uiState.status.coreReady
    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        if (!slot.active) {
            Button(onClick = onUseSlot, enabled = enabled, modifier = Modifier.weight(1f)) {
                Icon(Icons.Rounded.Check, contentDescription = null)
                Spacer(Modifier.width(6.dp))
                Text(uiState.t("btn_use_slot", "套用"), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        FilledTonalButton(onClick = onEditProgress, enabled = enabled, modifier = Modifier.weight(1f)) {
            Icon(Icons.Rounded.Tune, contentDescription = null)
            Spacer(Modifier.width(6.dp))
            Text(uiState.t("btn_edit_progress", "調整進度"), maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

private data class SlotMiniAction(
    val icon: ImageVector,
    val label: String,
    val tint: Color,
    val onClick: () -> Unit,
)

@Suppress("LongParameterList")
@Composable
private fun SaveManageSecondaryActions(
    slot: SlotSummary,
    canDelete: Boolean,
    uiState: ConsoleUiState,
    onRename: () -> Unit,
    onDuplicate: () -> Unit,
    onExport: () -> Unit,
    onImport: () -> Unit,
    onReset: () -> Unit,
    onDelete: () -> Unit,
) {
    val enabled = uiState.status.coreReady
    val defaultTint = if (slot.active) {
        MaterialTheme.colorScheme.onPrimaryContainer
    } else {
        MaterialTheme.colorScheme.onSurfaceVariant
    }
    val row1 = listOf(
        SlotMiniAction(Icons.Rounded.Edit, uiState.t("btn_rename_short", "改名"), defaultTint, onRename),
        SlotMiniAction(Icons.Rounded.ContentCopy, uiState.t("btn_copy_short", "複製"), defaultTint, onDuplicate),
        SlotMiniAction(Icons.Rounded.Upload, uiState.t("btn_export_short", "匯出"), defaultTint, onExport),
    )
    val row2 = buildList<SlotMiniAction?> {
        add(SlotMiniAction(Icons.Rounded.Download, uiState.t("btn_import_short", "匯入"), defaultTint, onImport))
        add(SlotMiniAction(Icons.Rounded.RestartAlt, uiState.t("btn_reset_short", "重置"), defaultTint, onReset))
        add(
            if (canDelete) {
                SlotMiniAction(
                    Icons.Rounded.Delete,
                    uiState.t("btn_delete_short", "刪除"),
                    MaterialTheme.colorScheme.error,
                    onDelete,
                )
            } else {
                null
            }
        )
    }
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        listOf(row1, row2).forEach { items ->
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                items.forEach { item ->
                    if (item == null) {
                        Spacer(Modifier.weight(1f))
                    } else {
                        SlotMiniActionButton(
                            icon = item.icon,
                            label = item.label,
                            tint = item.tint,
                            enabled = enabled,
                            onClick = item.onClick,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SlotMiniActionButton(
    icon: ImageVector,
    label: String,
    tint: Color,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    TextButton(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier,
        contentPadding = PaddingValues(horizontal = 4.dp, vertical = 4.dp),
        colors = ButtonDefaults.textButtonColors(contentColor = tint),
    ) {
        Icon(icon, contentDescription = null, modifier = Modifier.size(MINI_ACTION_ICON_SIZE))
        Spacer(Modifier.width(4.dp))
        Text(label, style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Preview(name = "Saves Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Saves Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun SaveManageScreenPreview() {
    val sample = ConsoleUiState(
        loading = false,
        status = ConsoleStatus(
            coreReady = true,
            slots = listOf(
                SlotSummary(
                    "slot_1", "全解鎖存檔", "full_max", "sandbox", "隊長",
                    PREVIEW_RANK, PREVIEW_MR, 2, PREVIEW_P2_CH, PREVIEW_MAIN_CHARS, PREVIEW_SUPP_CHARS,
                    true, PREVIEW_TS,
                ),
                SlotSummary(
                    "slot_2", "第 1 部全破", "part1_clear", "normal", "隊長",
                    PREVIEW_RANK, 0, 1, PREVIEW_P1_CH, PREVIEW_MAIN_CHARS, PREVIEW_SUPP_CHARS,
                    false, PREVIEW_TS,
                ),
            ),
        ),
    )
    val dummyHost = ConsoleHostCallbacks({}, {}, {}, {}, {}, {}, {})
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            SaveManageScreen(uiState = sample, onAction = {}, host = dummyHost)
        }
    }
}
