package com.legeclo.offline.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Flag
import androidx.compose.material.icons.rounded.MilitaryTech
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PrimaryTab
import com.legeclo.offline.ui.model.SlotSummary
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private const val GRID_COLUMNS = 2
private const val MILLIS_PER_SECOND = 1000L
private val SLOT_CARD_MIN_HEIGHT = 140.dp
private val ACTIVE_BORDER_WIDTH = 1.5.dp
private val DASH_STROKE_WIDTH = 1.5.dp
private val DASH_LENGTH = 6.dp
private val DASH_GAP = 5.dp
private val DASH_CORNER_RADIUS = 12.dp
private val CHECK_ICON_SIZE = 16.dp
private val MODE_BADGE_SIZE = 28.dp
private val MODE_ICON_SIZE = 16.dp
private val ADD_BADGE_SIZE = 34.dp
private val MANAGE_ICON_SIZE = 18.dp

internal data class SlotModalState(
    val showNew: Boolean = false,
    val rename: SlotSummary? = null,
    val reset: SlotSummary? = null,
    val resetConfirm: Pair<SlotSummary, String>? = null,
    val delete: SlotSummary? = null,
)

private sealed interface SaveGridCell {
    data class SlotCell(val index: Int, val slot: SlotSummary) : SaveGridCell
    data object AddCell : SaveGridCell
}

internal data class ModeBadgeStyle(
    val icon: ImageVector,
    val containerColor: Color,
    val contentColor: Color,
)

internal fun formatSlotProgress(
    rank: Int,
    masterRank: Int,
    mainPart: Int,
    mainChapter: Int,
    totalChars: Int,
): String {
    val lv = if (masterRank > 0) "Lv.$rank+$masterRank" else "Lv.$rank"
    val story = if (mainPart > 0) "P$mainPart-$mainChapter" else "0"
    return "$lv · $story · $totalChars"
}

internal fun formatSlotTimestamp(updatedAtSec: Long): String {
    if (updatedAtSec <= 0L) return ""
    return SimpleDateFormat("MM/dd HH:mm", Locale.US).format(Date(updatedAtSec * MILLIS_PER_SECOND))
}

@Composable
internal fun modeBadgeStyle(mode: String, active: Boolean): ModeBadgeStyle {
    val cs = MaterialTheme.colorScheme
    val icon = when (mode) {
        "fresh" -> Icons.Rounded.Flag
        "part1_clear" -> Icons.Rounded.MilitaryTech
        else -> Icons.Rounded.AutoAwesome
    }
    if (active) return ModeBadgeStyle(icon, cs.primary, cs.onPrimary)
    return when (mode) {
        "fresh" -> ModeBadgeStyle(icon, cs.secondaryContainer, cs.onSecondaryContainer)
        "part1_clear" -> ModeBadgeStyle(icon, cs.tertiaryContainer, cs.onTertiaryContainer)
        else -> ModeBadgeStyle(icon, cs.primaryContainer, cs.onPrimaryContainer)
    }
}

@Composable
fun SaveSlotGridSection(
    uiState: ConsoleUiState,
    onAction: (ConsoleAction) -> Unit,
    modifier: Modifier = Modifier,
) {
    val slots = uiState.status.slots
    var showNewSheet by remember { mutableStateOf(false) }
    val cells: List<SaveGridCell> = remember(slots) {
        buildList(slots.size + 1) {
            slots.forEachIndexed { idx, slot -> add(SaveGridCell.SlotCell(idx, slot)) }
            add(SaveGridCell.AddCell)
        }
    }

    Column(modifier = modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        SaveGridHeader(
            uiState = uiState,
            slotCount = slots.size,
            onManageClick = { onAction(ConsoleAction.SelectTab(PrimaryTab.SAVES)) },
        )
        cells.chunked(GRID_COLUMNS).forEach { rowCells ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(IntrinsicSize.Max),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                rowCells.forEach { cell ->
                    when (cell) {
                        is SaveGridCell.SlotCell -> SaveSlotGridCard(
                            index = cell.index,
                            slot = cell.slot,
                            uiState = uiState,
                            onClick = { if (!cell.slot.active) onAction(ConsoleAction.SelectSlot(cell.slot.id)) },
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        )
                        SaveGridCell.AddCell -> NewSaveSlotCard(
                            label = uiState.t("btn_new_slot", "新增存檔"),
                            onClick = { showNewSheet = true },
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        )
                    }
                }
                if (rowCells.size < GRID_COLUMNS) Spacer(Modifier.weight(1f))
            }
        }
    }

    if (showNewSheet) {
        PresetPickerSheet(
            uiState = uiState,
            title = uiState.t("btn_new_slot", "新增存檔"),
            showNameField = true,
            onDismiss = { showNewSheet = false },
            onPick = { mode, name ->
                showNewSheet = false
                onAction(ConsoleAction.CreateSlot(mode, name))
            },
        )
    }
}

@Composable
private fun SaveGridHeader(
    uiState: ConsoleUiState,
    slotCount: Int,
    onManageClick: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(text = uiState.t("tab_save", "存檔"), style = MaterialTheme.typography.titleMedium)
            Surface(
                shape = MaterialTheme.shapes.extraLarge,
                color = MaterialTheme.colorScheme.surfaceContainerHighest,
            ) {
                Text(
                    text = slotCount.toString(),
                    style = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum"),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                )
            }
        }
        TextButton(onClick = onManageClick) {
            Text(uiState.t("btn_manage_saves", "管理"))
            Spacer(Modifier.width(4.dp))
            Icon(
                Icons.AutoMirrored.Rounded.ArrowForward,
                contentDescription = null,
                modifier = Modifier.size(MANAGE_ICON_SIZE),
            )
        }
    }
}

@Composable
fun SaveSlotGridCard(
    index: Int,
    slot: SlotSummary,
    uiState: ConsoleUiState,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val cs = MaterialTheme.colorScheme
    val cardColors = if (slot.active) {
        CardDefaults.cardColors(containerColor = cs.primaryContainer, contentColor = cs.onPrimaryContainer)
    } else {
        CardDefaults.cardColors(containerColor = cs.surfaceContainerLow, contentColor = cs.onSurface)
    }
    val border = if (slot.active) {
        BorderStroke(ACTIVE_BORDER_WIDTH, cs.primary)
    } else {
        BorderStroke(1.dp, cs.outlineVariant)
    }
    val slotNo = formatSlotNumber(index)

    Card(
        onClick = onClick,
        modifier = modifier.heightIn(min = SLOT_CARD_MIN_HEIGHT),
        colors = cardColors,
        border = border,
    ) {
        Column(
            modifier = Modifier
                .fillMaxHeight()
                .padding(12.dp),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            SaveSlotCardTopRow(slotNo = slotNo, active = slot.active, uiState = uiState)
            SaveSlotCardBody(slotNo = slotNo, slot = slot)
            SaveSlotCardFooter(slot = slot, uiState = uiState)
        }
    }
}

@Composable
private fun SaveSlotCardTopRow(
    slotNo: String,
    active: Boolean,
    uiState: ConsoleUiState,
) {
    val cs = MaterialTheme.colorScheme
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = slotNo,
            style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
            color = if (active) cs.onPrimaryContainer else cs.onSurfaceVariant,
        )
        if (active) {
            Icon(
                Icons.Rounded.CheckCircle,
                contentDescription = uiState.t("slot_active", "使用中"),
                modifier = Modifier.size(CHECK_ICON_SIZE),
                tint = cs.primary,
            )
        }
    }
}

@Composable
private fun SaveSlotCardBody(slotNo: String, slot: SlotSummary) {
    val cs = MaterialTheme.colorScheme
    val badge = modeBadgeStyle(slot.mode, slot.active)
    val totalChars = slot.mainChars + slot.suppChars
    val prog = formatSlotProgress(slot.rank, slot.masterRank, slot.mainPart, slot.mainChapter, totalChars)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Surface(
                shape = MaterialTheme.shapes.small,
                color = badge.containerColor,
                contentColor = badge.contentColor,
                modifier = Modifier.size(MODE_BADGE_SIZE),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(badge.icon, contentDescription = null, modifier = Modifier.size(MODE_ICON_SIZE))
                }
            }
            Text(
                text = slot.name.ifEmpty { slotNo },
                style = MaterialTheme.typography.titleSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Text(
            text = prog,
            style = MaterialTheme.typography.bodySmall.copy(fontFeatureSettings = "tnum"),
            color = if (slot.active) cs.onPrimaryContainer else cs.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun SaveSlotCardFooter(slot: SlotSummary, uiState: ConsoleUiState) {
    val cs = MaterialTheme.colorScheme
    val ecoShort = if (slot.economyMode == "normal") {
        uiState.t("eco_normal_short", "正常")
    } else {
        uiState.t("eco_sandbox_short", "無限")
    }
    val ts = formatSlotTimestamp(slot.updatedAt)
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Surface(
            shape = MaterialTheme.shapes.extraLarge,
            color = if (slot.active) cs.primary else cs.surfaceContainerHighest,
            contentColor = if (slot.active) cs.onPrimary else cs.onSurfaceVariant,
        ) {
            Text(
                text = ecoShort,
                style = MaterialTheme.typography.labelSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
            )
        }
        if (ts.isNotEmpty()) {
            Text(
                text = ts,
                style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                color = if (slot.active) cs.onPrimaryContainer else cs.onSurfaceVariant,
                maxLines = 1,
            )
        }
    }
}

@Composable
fun NewSaveSlotCard(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val dashColor = MaterialTheme.colorScheme.outlineVariant
    Surface(
        onClick = onClick,
        shape = MaterialTheme.shapes.medium,
        color = MaterialTheme.colorScheme.surface,
        contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = modifier
            .heightIn(min = SLOT_CARD_MIN_HEIGHT)
            .drawBehind {
                val strokePx = DASH_STROKE_WIDTH.toPx()
                val radiusPx = DASH_CORNER_RADIUS.toPx()
                val half = strokePx / 2f
                drawRoundRect(
                    color = dashColor,
                    topLeft = Offset(half, half),
                    size = Size(size.width - strokePx, size.height - strokePx),
                    cornerRadius = CornerRadius(radiusPx, radiusPx),
                    style = Stroke(
                        width = strokePx,
                        pathEffect = PathEffect.dashPathEffect(
                            floatArrayOf(DASH_LENGTH.toPx(), DASH_GAP.toPx()),
                        ),
                    ),
                )
            },
    ) {
        Column(
            modifier = Modifier
                .fillMaxHeight()
                .padding(14.dp),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Surface(
                shape = MaterialTheme.shapes.extraLarge,
                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                modifier = Modifier.size(ADD_BADGE_SIZE),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(Icons.Rounded.Add, contentDescription = null)
                }
            }
            Spacer(Modifier.height(8.dp))
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
