package com.legeclo.offline.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.RestartAlt
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.Upload
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleAction
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SlotSummary

@Composable
internal fun SlotModalsHost(
    uiState: ConsoleUiState,
    modals: SlotModalState,
    canDelete: Boolean,
    onUpdateModals: (SlotModalState) -> Unit,
    onAction: (ConsoleAction) -> Unit,
    onExportSlot: (String) -> Unit,
    onImportSlot: (String) -> Unit,
) {
    val closeAndRun: (SlotModalState, () -> Unit) -> Unit = { next, fn -> onUpdateModals(next); fn() }
    if (modals.showNew) {
        PresetPickerSheet(
            uiState = uiState,
            title = uiState.t("btn_new_slot", "新增存檔"),
            showNameField = true,
            onDismiss = { onUpdateModals(modals.copy(showNew = false)) },
            onPick = { m, n -> closeAndRun(modals.copy(showNew = false)) { onAction(ConsoleAction.CreateSlot(m, n)) } },
        )
    }
    modals.menu?.let { target ->
        SlotActionsSheet(
            uiState = uiState,
            slot = target,
            canDelete = canDelete,
            onDismiss = { onUpdateModals(modals.copy(menu = null)) },
            onAction = { act -> closeAndRun(modals.copy(menu = null)) { onAction(act) } },
            onRename = { onUpdateModals(modals.copy(menu = null, rename = target)) },
            onExport = { closeAndRun(modals.copy(menu = null)) { onExportSlot(target.id) } },
            onImport = { closeAndRun(modals.copy(menu = null)) { onImportSlot(target.id) } },
            onReset = { onUpdateModals(modals.copy(menu = null, reset = target)) },
            onDelete = { onUpdateModals(modals.copy(menu = null, delete = target)) },
        )
    }
    modals.rename?.let { target ->
        RenameSlotDialog(
            uiState = uiState,
            initialName = target.name,
            onDismiss = { onUpdateModals(modals.copy(rename = null)) },
            onConfirm = { nm ->
                closeAndRun(modals.copy(rename = null)) { onAction(ConsoleAction.RenameSlot(target.id, nm)) }
            },
        )
    }
    modals.reset?.let { target ->
        PresetPickerSheet(
            uiState = uiState,
            title = uiState.t("btn_reset_save", "重置存檔"),
            showNameField = false,
            onDismiss = { onUpdateModals(modals.copy(reset = null)) },
            onPick = { mode, _ -> onUpdateModals(modals.copy(reset = null, resetConfirm = target to mode)) },
        )
    }
    SlotConfirmDialogsHost(
        uiState = uiState,
        modals = modals,
        onUpdateModals = onUpdateModals,
        onAction = onAction,
    )
}

@Composable
private fun SlotConfirmDialogsHost(
    uiState: ConsoleUiState,
    modals: SlotModalState,
    onUpdateModals: (SlotModalState) -> Unit,
    onAction: (ConsoleAction) -> Unit,
) {
    modals.resetConfirm?.let { (target, mode) ->
        ConfirmSlotActionDialog(
            uiState = uiState,
            title = uiState.t("btn_reset_save", "重置存檔"),
            message = uiState.t("confirm_reset", "重置將覆寫此存檔目前進度，確定繼續？"),
            onDismiss = { onUpdateModals(modals.copy(resetConfirm = null)) },
            onConfirm = {
                onUpdateModals(modals.copy(resetConfirm = null))
                onAction(ConsoleAction.ResetSlot(target.id, mode))
            },
        )
    }
    modals.delete?.let { target ->
        ConfirmSlotActionDialog(
            uiState = uiState,
            title = uiState.t("btn_delete", "刪除存檔"),
            message = uiState.t("confirm_delete_slot", "確定刪除此存檔？此操作無法復原。"),
            onDismiss = { onUpdateModals(modals.copy(delete = null)) },
            onConfirm = {
                onUpdateModals(modals.copy(delete = null))
                onAction(ConsoleAction.DeleteSlot(target.id))
            },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SlotActionsSheet(
    uiState: ConsoleUiState,
    slot: SlotSummary,
    canDelete: Boolean,
    onDismiss: () -> Unit,
    onAction: (ConsoleAction) -> Unit,
    onRename: () -> Unit,
    onExport: () -> Unit,
    onImport: () -> Unit,
    onReset: () -> Unit,
    onDelete: () -> Unit,
) {
    val nextEcoCode = if (slot.economyMode == "normal") "sandbox" else "normal"
    val nextEcoLabel = if (nextEcoCode == "normal") {
        uiState.t("eco_normal", "正常消耗")
    } else {
        uiState.t("eco_sandbox", "無限資源")
    }
    val switchEcoText = uiState.t("btn_switch_economy_to", "切換經濟模式 → {mode}").replace("{mode}", nextEcoLabel)

    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(modifier = Modifier.padding(bottom = 20.dp)) {
            Text(
                text = slot.name,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
            )
            ListItem(
                onClick = { onAction(ConsoleAction.OpenSaveEditor(slot.id)) },
                leadingContent = { Icon(Icons.Rounded.Tune, contentDescription = null) },
            ) { Text(uiState.t("btn_edit_progress", "調整進度")) }
            ListItem(
                onClick = { onAction(ConsoleAction.ToggleEconomy(slot.id, nextEcoCode)) },
                leadingContent = { Icon(Icons.Rounded.SwapHoriz, contentDescription = null) },
            ) { Text(switchEcoText) }
            ListItem(
                onClick = { onAction(ConsoleAction.DuplicateSlot(slot.id)) },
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
fun RenameSlotDialog(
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

@Composable
private fun ConfirmSlotActionDialog(
    uiState: ConsoleUiState,
    title: String,
    message: String,
    onDismiss: () -> Unit,
    onConfirm: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = { Text(message) },
        confirmButton = { TextButton(onClick = onConfirm) { Text(uiState.t("btn_confirm", "確定")) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(uiState.t("btn_cancel", "取消")) } },
    )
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
            ListItem(
                onClick = { onPick("fresh", slotName) },
                supportingContent = { Text(uiState.t("mode_fresh_desc", "Rank 1・含序章教學・正常消耗資源")) },
            ) { Text(uiState.t("mode_fresh", "從零開荒")) }
            HorizontalDivider()
            ListItem(
                onClick = { onPick("part1_clear", slotName) },
                supportingContent = { Text(uiState.t("mode_part1_clear_desc", "Rank 100・第 1 部 217 角色 Lv.100")) },
            ) { Text(uiState.t("mode_part1_clear", "第 1 部全破・中期進度")) }
            HorizontalDivider()
            ListItem(
                onClick = { onPick("full_max", slotName) },
                supportingContent = { Text(uiState.t("mode_full_max_desc", "全劇情與全圖鑑 Lv.120 滿養成・無限資源")) },
            ) { Text(uiState.t("mode_full_max", "全解鎖・滿練度")) }
            Spacer(Modifier.height(16.dp))
        }
    }
}
