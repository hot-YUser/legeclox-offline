package com.legeclo.offline.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SaveInspector
import org.json.JSONObject
import kotlin.math.roundToInt

private const val MEMORY_BOOK_HALF = 5
private const val MEMORY_BOOK_MAX = 10
private const val LEGEND_MASTERY_MAX_GROUPS = 3
private const val TENMEI_MAX_LV = 120
private const val MASTER_MASTERY_MAX_LV = 40

@Composable
internal fun SaveEditorSystemsTab(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    onMutate: SaveMutateCallback,
    modifier: Modifier = Modifier,
) {
    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "memory_book") { MemoryBookCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "gear_card") { EquipmentsAndAmuletsCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "oracle") { OracleLiberatorCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "legend_pass") {
            Card(modifier = Modifier.fillMaxWidth()) {
                ListItem(
                    trailingContent = {
                        Switch(
                            checked = insp.activeLegendPass,
                            onCheckedChange = { checked ->
                                val p = JSONObject().put("active_legend_pass", checked)
                                onMutate("set_account_systems", p, false)
                            },
                        )
                    },
                ) { Text(uiState.t("editor_sys_legend_pass", "傳奇通行證與每日增益")) }
            }
        }
    }
}

@Composable
private fun MemoryBookCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    val rule = insp.unlocks["memory_book"]
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(
                text = "${uiState.t("editor_sys_memory_book", "記憶之書")} (Avg Lv.${insp.memoryBookLvAvg})",
                style = MaterialTheme.typography.titleMedium,
            )
            if (rule != null && !rule.unlocked) {
                LockedGateBanner(
                    uiState = uiState,
                    rule = rule,
                    onAutoUnlock = {
                        val p = JSONObject().put("memory_book_level", MEMORY_BOOK_MAX)
                        onMutate("set_account_systems", p, true)
                    },
                )
            } else {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(
                        onClick = { onMutate("set_account_systems", JSONObject().put("memory_book_level", 0), false) },
                    ) { Text(uiState.t("editor_opt_zero", "歸零")) }
                    FilledTonalButton(
                        onClick = {
                            val p = JSONObject().put("memory_book_level", MEMORY_BOOK_HALF)
                            onMutate("set_account_systems", p, false)
                        },
                    ) { Text(uiState.t("editor_opt_half", "Lv.5")) }
                    Button(
                        onClick = {
                            val p = JSONObject().put("memory_book_level", MEMORY_BOOK_MAX)
                            onMutate("set_account_systems", p, false)
                        },
                    ) { Text(uiState.t("editor_opt_max", "全滿")) }
                }
            }
        }
    }
}

@Composable
private fun EquipmentsAndAmuletsCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(
                text = "${uiState.t("editor_sys_equipments", "裝備圖鑑")} (${insp.equipmentsCount})",
                style = MaterialTheme.typography.titleSmall,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilledTonalButton(
                    onClick = { onMutate("set_account_systems", JSONObject().put("equipments", "all_lv1"), false) },
                ) { Text(uiState.t("editor_opt_lv1", "全取得 Lv.1")) }
                Button(
                    onClick = { onMutate("set_account_systems", JSONObject().put("equipments", "all_max"), false) },
                ) { Text(uiState.t("editor_opt_max", "全滿")) }
            }
            HorizontalDivider()
            Text(
                text = "${uiState.t("editor_sys_amulets", "護符圖鑑")} (${insp.amuletsCount})",
                style = MaterialTheme.typography.titleSmall,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilledTonalButton(
                    onClick = { onMutate("set_account_systems", JSONObject().put("amulets", "all_lv1"), false) },
                ) { Text(uiState.t("editor_opt_lv1", "全取得 Lv.1")) }
                Button(
                    onClick = { onMutate("set_account_systems", JSONObject().put("amulets", "all_max"), false) },
                ) { Text(uiState.t("editor_opt_max", "全滿")) }
            }
        }
    }
}

@Composable
private fun OracleLiberatorCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    val rule = insp.unlocks["legend_mastery"]
    var lmGroups by remember(insp.legendMasteryGroups) { mutableFloatStateOf(insp.legendMasteryGroups.toFloat()) }
    var tenmei by remember(insp.tenmeiMaxLv) { mutableFloatStateOf(insp.tenmeiMaxLv.toFloat()) }
    var masterLv by remember(insp.masterMasteryLv) { mutableFloatStateOf(insp.masterMasteryLv.toFloat()) }

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(uiState.t("editor_sys_oracle", "神諭解放者（需主線 2-120）"), style = MaterialTheme.typography.titleMedium)
            if (rule != null && !rule.unlocked) {
                LockedGateBanner(
                    uiState = uiState,
                    rule = rule,
                    onAutoUnlock = {
                        val p = JSONObject()
                            .put("legend_mastery_groups", LEGEND_MASTERY_MAX_GROUPS)
                            .put("tenmei_level", TENMEI_MAX_LV)
                            .put("master_mastery_level", MASTER_MASTERY_MAX_LV)
                        onMutate("set_account_systems", p, true)
                    },
                )
            } else {
                EditorLabeledSlider(
                    label = "${uiState.t("editor_sys_legend_mastery", "傳奇習得組數")}: ${lmGroups.roundToInt()}",
                    value = lmGroups,
                    range = 0f..LEGEND_MASTERY_MAX_GROUPS.toFloat(),
                    onValueChange = { lmGroups = it },
                )
                EditorLabeledSlider(
                    label = "${uiState.t("editor_sys_tenmei", "天命強化等級")}: ${tenmei.roundToInt()}",
                    value = tenmei,
                    range = 0f..TENMEI_MAX_LV.toFloat(),
                    onValueChange = { tenmei = it },
                )
                EditorLabeledSlider(
                    label = "${uiState.t("editor_sys_master_mastery", "大師習得等級")}: ${masterLv.roundToInt()}",
                    value = masterLv,
                    range = 0f..MASTER_MASTERY_MAX_LV.toFloat(),
                    onValueChange = { masterLv = it },
                )
                Button(
                    onClick = {
                        val p = JSONObject()
                            .put("legend_mastery_groups", lmGroups.roundToInt())
                            .put("tenmei_level", tenmei.roundToInt())
                            .put("master_mastery_level", masterLv.roundToInt())
                        onMutate("set_account_systems", p, false)
                    },
                ) { Text(uiState.t("btn_apply", "套用")) }
            }
        }
    }
}
