package com.legeclo.offline.ui.screens

import android.content.res.Configuration
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.RestartAlt
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.Upload
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SlotSummary
import com.legeclo.offline.ui.theme.LegecloOfflineTheme

private const val PREVIEW_RANK = 100
private const val PREVIEW_MR = 20
private const val PREVIEW_P1_CH = 152
private const val PREVIEW_P2_CH = 205
private const val PREVIEW_MAIN_CHARS = 301
private const val PREVIEW_SUPP_CHARS = 138

private data class SlotModalState(
    val menu: SlotSummary? = null,
    val rename: SlotSummary? = null,
    val reset: SlotSummary? = null,
    val delete: SlotSummary? = null,
)

@Composable
fun SavesScreen(
    uiState: ConsoleUiState,
    showNewSlotSheet: Boolean,
    onDismissNewSlotSheet: () -> Unit,
    onCreateSlot: (mode: String, name: String) -> Unit,
    onSelectSlot: (String) -> Unit,
    onOpenSaveEditor: (String) -> Unit,
    onDuplicateSlot: (String) -> Unit,
    onToggleEconomy: (String, String) -> Unit,
    onRenameSlot: (String, String) -> Unit,
    onExportSlot: (String) -> Unit,
    onImportSlot: (String) -> Unit,
    onResetSlot: (String, String) -> Unit,
    onDeleteSlot: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val slots = uiState.status.slots
    var modals by remember { mutableStateOf(SlotModalState()) }

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 16.dp, top = 12.dp, end = 16.dp, bottom = 96.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        items(slots, key = { it.id }) { slot ->
            SlotSummaryCard(
                uiState = uiState,
                slot = slot,
                onSelect = { onSelectSlot(slot.id) },
                onEditProgress = { onOpenSaveEditor(slot.id) },
                onToggleEconomy = {
                    val next = if (slot.economyMode == "normal") "sandbox" else "normal"
                    onToggleEconomy(slot.id, next)
                },
                onMoreClick = { modals = modals.copy(menu = slot) },
            )
        }
    }

    if (showNewSlotSheet) {
        PresetPickerSheet(
            uiState = uiState,
            title = uiState.t("btn_new_slot", "新增存檔"),
            showNameField = true,
            onDismiss = onDismissNewSlotSheet,
            onPick = { mode, name ->
                onDismissNewSlotSheet()
                onCreateSlot(mode, name)
            },
        )
    }

    SlotModalsHost(
        uiState = uiState,
        modals = modals,
        canDelete = slots.size > 1,
        onUpdateModals = { modals = it },
        onDuplicateSlot = onDuplicateSlot,
        onToggleEconomy = onToggleEconomy,
        onRenameSlot = onRenameSlot,
        onExportSlot = onExportSlot,
        onImportSlot = onImportSlot,
        onResetSlot = onResetSlot,
        onDeleteSlot = onDeleteSlot,
    )
}

@Composable
private fun SlotModalsHost(
    uiState: ConsoleUiState,
    modals: SlotModalState,
    canDelete: Boolean,
    onUpdateModals: (SlotModalState) -> Unit,
    onDuplicateSlot: (String) -> Unit,
    onToggleEconomy: (String, String) -> Unit,
    onRenameSlot: (String, String) -> Unit,
    onExportSlot: (String) -> Unit,
    onImportSlot: (String) -> Unit,
    onResetSlot: (String, String) -> Unit,
    onDeleteSlot: (String) -> Unit,
) {
    modals.menu?.let { target ->
        SlotActionsSheet(
            uiState = uiState,
            slot = target,
            canDelete = canDelete,
            onDismiss = { onUpdateModals(modals.copy(menu = null)) },
            onDuplicate = { onUpdateModals(modals.copy(menu = null)); onDuplicateSlot(target.id) },
            onRename = { onUpdateModals(modals.copy(menu = null, rename = target)) },
            onToggleEco = {
                onUpdateModals(modals.copy(menu = null))
                val next = if (target.economyMode == "normal") "sandbox" else "normal"
                onToggleEconomy(target.id, next)
            },
            onExport = { onUpdateModals(modals.copy(menu = null)); onExportSlot(target.id) },
            onImport = { onUpdateModals(modals.copy(menu = null)); onImportSlot(target.id) },
            onReset = { onUpdateModals(modals.copy(menu = null, reset = target)) },
            onDelete = { onUpdateModals(modals.copy(menu = null, delete = target)) },
        )
    }
    modals.rename?.let { target ->
        RenameSlotDialog(
            uiState = uiState,
            initialName = target.name,
            onDismiss = { onUpdateModals(modals.copy(rename = null)) },
            onConfirm = { newName ->
                onUpdateModals(modals.copy(rename = null))
                onRenameSlot(target.id, newName)
            },
        )
    }
    modals.reset?.let { target ->
        PresetPickerSheet(
            uiState = uiState,
            title = uiState.t("btn_reset_save", "重置存檔"),
            showNameField = false,
            onDismiss = { onUpdateModals(modals.copy(reset = null)) },
            onPick = { mode, _ ->
                onUpdateModals(modals.copy(reset = null))
                onResetSlot(target.id, mode)
            },
        )
    }
    modals.delete?.let { target ->
        DeleteSlotDialog(
            uiState = uiState,
            onDismiss = { onUpdateModals(modals.copy(delete = null)) },
            onConfirm = {
                onUpdateModals(modals.copy(delete = null))
                onDeleteSlot(target.id)
            },
        )
    }
}

@Composable
private fun DeleteSlotDialog(uiState: ConsoleUiState, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(uiState.t("btn_delete", "刪除存檔")) },
        text = { Text(uiState.t("confirm_delete_slot", "確定刪除此存檔？")) },
        confirmButton = { TextButton(onClick = onConfirm) { Text(uiState.t("btn_confirm", "確定")) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(uiState.t("btn_cancel", "取消")) } },
    )
}

@Composable
private fun SlotSummaryCard(
    uiState: ConsoleUiState,
    slot: SlotSummary,
    onSelect: () -> Unit,
    onEditProgress: () -> Unit,
    onToggleEconomy: () -> Unit,
    onMoreClick: () -> Unit,
) {
    val cardColors = if (slot.active) {
        CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.primaryContainer,
            contentColor = MaterialTheme.colorScheme.onPrimaryContainer,
        )
    } else {
        CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow)
    }
    val rankPart = if (slot.masterRank > 0) "Rank ${slot.rank}+${slot.masterRank}" else "Rank ${slot.rank}"
    val mainPart = if (slot.mainPart > 0) "P${slot.mainPart}-${slot.mainChapter}" else "0"
    val ecoText = if (slot.economyMode == "normal") {
        uiState.t("eco_normal", "正常消耗")
    } else {
        uiState.t("eco_sandbox", "無限資源")
    }
    val subtitle = "$rankPart · ${uiState.t("label_main_story", "主線")} $mainPart · " +
        "${slot.mainChars + slot.suppChars}/439 · $ecoText"

    Card(modifier = Modifier.fillMaxWidth(), colors = cardColors) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Column(modifier = Modifier.weight(1f)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (slot.active) Icon(Icons.Rounded.CheckCircle, contentDescription = null)
                        Text(
                            text = slot.name,
                            style = MaterialTheme.typography.titleMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Text(text = subtitle, style = MaterialTheme.typography.bodySmall)
                }
                IconButton(onClick = onMoreClick) {
                    Icon(Icons.Rounded.MoreVert, contentDescription = "More")
                }
            }
            SlotCardActionsRow(
                uiState = uiState,
                slot = slot,
                onSelect = onSelect,
                onEditProgress = onEditProgress,
                onToggleEconomy = onToggleEconomy,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SlotCardActionsRow(
    uiState: ConsoleUiState,
    slot: SlotSummary,
    onSelect: () -> Unit,
    onEditProgress: () -> Unit,
    onToggleEconomy: () -> Unit,
) {
    val nextEcoText = if (slot.economyMode == "normal") {
        uiState.t("eco_sandbox", "無限資源")
    } else {
        uiState.t("eco_normal", "正常消耗")
    }
    FlowRow(
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (!slot.active) {
            Button(onClick = onSelect) { Text(uiState.t("btn_use_slot", "套用")) }
        }
        FilledTonalButton(onClick = onEditProgress) {
            Icon(Icons.Rounded.Tune, contentDescription = null)
            Text(" " + uiState.t("btn_edit_progress", "調整進度"))
        }
        OutlinedButton(onClick = onToggleEconomy) {
            Icon(Icons.Rounded.SwapHoriz, contentDescription = null)
            Text(" $nextEcoText", maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PresetPickerSheet(
    uiState: ConsoleUiState,
    title: String,
    showNameField: Boolean,
    onDismiss: () -> Unit,
    onPick: (mode: String, name: String) -> Unit,
) {
    var slotName by remember { mutableStateOf("") }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(text = title, style = MaterialTheme.typography.titleLarge)
            if (showNameField) {
                OutlinedTextField(
                    value = slotName,
                    onValueChange = { slotName = it },
                    label = { Text(uiState.t("slot_name_hint", "存檔名稱")) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            PresetOptionItem(
                title = uiState.t("mode_fresh", "從零開荒"),
                desc = uiState.t("mode_fresh_desc", "Rank 1・含序章教學・正常消耗資源"),
                onClick = { onPick("fresh", slotName) },
            )
            HorizontalDivider()
            PresetOptionItem(
                title = uiState.t("mode_part1_clear", "第 1 部全破・中期進度"),
                desc = uiState.t("mode_part1_clear_desc", "Rank 100・第 1 部 217 角色 Lv.100・養成與常駐進度過半"),
                onClick = { onPick("part1_clear", slotName) },
            )
            HorizontalDivider()
            PresetOptionItem(
                title = uiState.t("mode_full_max", "全解鎖・滿練度"),
                desc = uiState.t("mode_full_max_desc", "全劇情與全圖鑑 Lv.120 滿養成・無限資源"),
                onClick = { onPick("full_max", slotName) },
            )
            Spacer(Modifier.height(16.dp))
        }
    }
}

@Composable
private fun PresetOptionItem(title: String, desc: String, onClick: () -> Unit) {
    ListItem(
        onClick = onClick,
        supportingContent = { Text(desc) },
    ) { Text(title) }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SlotActionsSheet(
    uiState: ConsoleUiState,
    slot: SlotSummary,
    canDelete: Boolean,
    onDismiss: () -> Unit,
    onDuplicate: () -> Unit,
    onRename: () -> Unit,
    onToggleEco: () -> Unit,
    onExport: () -> Unit,
    onImport: () -> Unit,
    onReset: () -> Unit,
    onDelete: () -> Unit,
) {
    val nextEco = if (slot.economyMode == "normal") {
        uiState.t("eco_sandbox", "無限資源")
    } else {
        uiState.t("eco_normal", "正常消耗")
    }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(modifier = Modifier.padding(bottom = 20.dp)) {
            ListItem(
                onClick = onToggleEco,
                leadingContent = { Icon(Icons.Rounded.SwapHoriz, contentDescription = null) },
            ) { Text(uiState.t("btn_switch_economy", "切換經濟模式") + " → $nextEco") }
            ListItem(
                onClick = onDuplicate,
                leadingContent = { Icon(Icons.Rounded.ContentCopy, contentDescription = null) },
            ) { Text(uiState.t("btn_duplicate", "複製存檔")) }
            ListItem(
                onClick = onRename,
                leadingContent = { Icon(Icons.Rounded.Edit, contentDescription = null) },
            ) { Text(uiState.t("btn_rename", "重新命名")) }
            ListItem(
                onClick = onExport,
                leadingContent = { Icon(Icons.Rounded.Upload, contentDescription = null) },
            ) { Text(uiState.t("btn_export_save", "匯出存檔")) }
            ListItem(
                onClick = onImport,
                leadingContent = { Icon(Icons.Rounded.Download, contentDescription = null) },
            ) { Text(uiState.t("btn_import_save", "匯入存檔")) }
            ListItem(
                onClick = onReset,
                leadingContent = { Icon(Icons.Rounded.RestartAlt, contentDescription = null) },
            ) { Text(uiState.t("btn_reset_save", "重置存檔")) }
            if (canDelete) {
                HorizontalDivider()
                ListItem(
                    onClick = onDelete,
                    leadingContent = {
                        Icon(Icons.Rounded.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error)
                    },
                ) { Text(uiState.t("btn_delete", "刪除存檔"), color = MaterialTheme.colorScheme.error) }
            }
        }
    }
}

@Composable
private fun RenameSlotDialog(
    uiState: ConsoleUiState,
    initialName: String,
    onDismiss: () -> Unit,
    onConfirm: (String) -> Unit,
) {
    var text by remember(initialName) { mutableStateOf(initialName) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(uiState.t("btn_rename", "重新命名")) },
        text = {
            OutlinedTextField(
                value = text,
                onValueChange = { text = it },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
        },
        confirmButton = { TextButton(onClick = { onConfirm(text) }) { Text(uiState.t("btn_confirm", "確定")) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(uiState.t("btn_cancel", "取消")) } },
    )
}

@Preview(name = "Saves Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Saves Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun SavesScreenPreview() {
    val sampleSlots = listOf(
        SlotSummary(
            "slot_1", "全解鎖", "full_max", "sandbox", "隊長",
            PREVIEW_RANK, PREVIEW_MR, 2, PREVIEW_P2_CH, PREVIEW_MAIN_CHARS, PREVIEW_SUPP_CHARS, true,
        ),
        SlotSummary(
            "slot_2", "第 1 部全破", "part1_clear", "normal", "隊長",
            PREVIEW_RANK, 0, 1, PREVIEW_P1_CH, PREVIEW_MAIN_CHARS, PREVIEW_SUPP_CHARS, false,
        ),
    )
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            SavesScreen(
                uiState = ConsoleUiState(loading = false, status = ConsoleStatus(slots = sampleSlots)),
                showNewSlotSheet = false,
                onDismissNewSlotSheet = {},
                onCreateSlot = { _, _ -> },
                onSelectSlot = {},
                onOpenSaveEditor = {},
                onDuplicateSlot = {},
                onToggleEconomy = { _, _ -> },
                onRenameSlot = { _, _ -> },
                onExportSlot = {},
                onImportSlot = {},
                onResetSlot = { _, _ -> },
                onDeleteSlot = {},
            )
        }
    }
}
