package com.legeclo.offline.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.EditorCharMeta
import com.legeclo.offline.ui.model.OwnedCharState
import com.legeclo.offline.ui.model.SaveInspector
import com.legeclo.offline.ui.model.UnlockRule
import org.json.JSONObject
import kotlin.math.roundToInt

private const val SHEET_MAX_STARS = 6
private const val SHEET_MAX_FAVORABILITY = 20
private const val SHEET_MAX_BOARD_STAGE = 4
private const val SHEET_MAX_CLASS_LEVEL = 4

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SingleCharacterSheet(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    meta: EditorCharMeta,
    owned: OwnedCharState?,
    onDismiss: () -> Unit,
    onApply: (JSONObject, Boolean) -> Unit,
) {
    ModalBottomSheet(onDismissRequest = onDismiss) {
        SingleCharacterSheetContent(
            uiState = uiState,
            insp = insp,
            meta = meta,
            owned = owned,
            onApply = onApply,
        )
    }
}

@Composable
private fun SingleCharacterSheetContent(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    meta: EditorCharMeta,
    owned: OwnedCharState?,
    onApply: (JSONObject, Boolean) -> Unit,
) {
    val cap = insp.charLevelCap.coerceAtLeast(1)
    var lv by remember(meta.id) { mutableFloatStateOf((owned?.level ?: cap).coerceIn(1, cap).toFloat()) }
    var stars by remember(meta.id) { mutableFloatStateOf((owned?.breakLimit ?: SHEET_MAX_STARS).toFloat()) }
    var fav by remember(meta.id) { mutableFloatStateOf((owned?.favorability ?: SHEET_MAX_FAVORABILITY).toFloat()) }
    var board by remember(meta.id) { mutableFloatStateOf((owned?.boardMax ?: 0).toFloat()) }
    var cls by remember(meta.id) { mutableFloatStateOf((owned?.classLevel ?: 0).toFloat()) }
    var engaged by remember(meta.id) { mutableStateOf(owned?.engaged ?: false) }
    val boardGate = if (meta.isSupport) insp.unlocks["support_board"] else insp.unlocks["main_board"]
    val boardLocked = boardGate != null && !boardGate.unlocked
    val clsGate = insp.unlocks["class_up"]
    val clsLocked = clsGate != null && !clsGate.unlocked
    val draft = buildSingleCharParams(meta, lv.roundToInt(), stars.roundToInt(), fav.roundToInt(), engaged)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 20.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(meta.localizedName(uiState.status.config.language), style = MaterialTheme.typography.titleLarge)
        Text("${meta.id} · v${meta.ver}", style = MaterialTheme.typography.bodySmall)
        SingleCharBaseSliders(uiState, cap, lv, stars, fav, { lv = it }, { stars = it }, { fav = it })
        SingleCharGatedControls(
            uiState = uiState,
            board = board,
            cls = cls,
            boardGate = boardGate.takeIf { boardLocked },
            clsGate = clsGate.takeIf { clsLocked },
            onBoardChange = { board = it },
            onClsChange = { cls = it },
            onUnlockApply = { field, v -> onApply(draft.put(field, v), true) },
        )
        if (meta.engageable) {
            SingleCharEngageRow(uiState = uiState, engaged = engaged, onCheckedChange = { engaged = it })
        }
        Button(
            onClick = {
                if (!boardLocked) draft.put("training_board", board.roundToInt())
                if (!clsLocked) draft.put("class_level", cls.roundToInt())
                onApply(draft, false)
            },
            modifier = Modifier.fillMaxWidth(),
        ) { Text(uiState.t("editor_char_add_edit", "取得並編輯")) }
        Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun SingleCharBaseSliders(
    uiState: ConsoleUiState,
    cap: Int,
    lv: Float,
    stars: Float,
    fav: Float,
    onLvChange: (Float) -> Unit,
    onStarsChange: (Float) -> Unit,
    onFavChange: (Float) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        EditorLabeledSlider(
            label = "${uiState.t("editor_char_level", "角色等級")}: Lv.${lv.roundToInt()}",
            value = lv,
            range = 1f..cap.toFloat(),
            onValueChange = onLvChange,
        )
        EditorLabeledSlider(
            label = "${uiState.t("editor_char_break_limit", "星級")}: ★${stars.roundToInt()}",
            value = stars,
            range = 1f..SHEET_MAX_STARS.toFloat(),
            onValueChange = onStarsChange,
        )
        EditorLabeledSlider(
            label = "${uiState.t("editor_char_fav", "好感度")}: Lv.${fav.roundToInt()}",
            value = fav,
            range = 1f..SHEET_MAX_FAVORABILITY.toFloat(),
            onValueChange = onFavChange,
        )
    }
}

@Composable
private fun SingleCharEngageRow(uiState: ConsoleUiState, engaged: Boolean, onCheckedChange: (Boolean) -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(uiState.t("editor_char_engage", "婚約狀態"), style = MaterialTheme.typography.titleSmall)
        Switch(checked = engaged, onCheckedChange = onCheckedChange)
    }
}

private fun buildSingleCharParams(
    meta: EditorCharMeta,
    lv: Int,
    stars: Int,
    fav: Int,
    engaged: Boolean,
): JSONObject = JSONObject()
    .put("character_id", meta.id)
    .put("level", lv)
    .put("break_limit", stars)
    .put("favorability", fav)
    .apply { if (meta.engageable) put("engage", engaged) }

@Composable
private fun SingleCharGatedControls(
    uiState: ConsoleUiState,
    board: Float,
    cls: Float,
    boardGate: UnlockRule?,
    clsGate: UnlockRule?,
    onBoardChange: (Float) -> Unit,
    onClsChange: (Float) -> Unit,
    onUnlockApply: (String, Int) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (boardGate != null) {
            LockedGateBanner(
                uiState = uiState,
                rule = boardGate,
                onAutoUnlock = { onUnlockApply("training_board", SHEET_MAX_BOARD_STAGE) },
            )
        } else {
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_board", "強化盤")}: ${board.roundToInt()}",
                value = board,
                range = 0f..SHEET_MAX_BOARD_STAGE.toFloat(),
                onValueChange = onBoardChange,
            )
        }
        if (clsGate != null) {
            LockedGateBanner(
                uiState = uiState,
                rule = clsGate,
                onAutoUnlock = { onUnlockApply("class_level", SHEET_MAX_CLASS_LEVEL) },
            )
        } else {
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_class", "大師職階")}: ${cls.roundToInt()}",
                value = cls,
                range = 0f..SHEET_MAX_CLASS_LEVEL.toFloat(),
                onValueChange = onClsChange,
            )
        }
    }
}
