package com.legeclo.offline.ui.screens

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.EditorCatalogData
import com.legeclo.offline.ui.model.EditorCharMeta
import com.legeclo.offline.ui.model.SaveInspector
import org.json.JSONObject
import kotlin.math.roundToInt

private const val MAX_VISIBLE_CHARS = 60
private const val MAX_STARS = 6
private const val MAX_FAVORABILITY = 20
private const val MAX_BOARD_STAGE = 4
private const val MAX_CLASS_LEVEL = 4

private val EraVersionPresets = listOf(
    "1.15.0" to "editor_ver_v1_early",
    "1.99.9" to "editor_ver_v1_all",
    "2.99.9" to "editor_ver_v2",
    "3.99.9" to "editor_ver_v3",
    "4.3.0" to "editor_ver_v43",
    "5.1.0" to "editor_ver_v51",
)

private fun filterCatalogChars(catalog: EditorCatalogData?, query: String): List<EditorCharMeta> {
    val q = query.trim().lowercase()
    return catalog?.chars.orEmpty()
        .asSequence()
        .filter {
            q.isEmpty() ||
                it.id.lowercase().contains(q) ||
                it.ja.lowercase().contains(q) ||
                it.tw.lowercase().contains(q) ||
                it.en.lowercase().contains(q)
        }
        .take(MAX_VISIBLE_CHARS)
        .toList()
}

@Composable
internal fun SaveEditorCharsTab(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    catalog: EditorCatalogData?,
    onMutate: SaveMutateCallback,
    modifier: Modifier = Modifier,
) {
    var query by remember { mutableStateOf("") }
    var editChar by remember { mutableStateOf<EditorCharMeta?>(null) }
    val lang = uiState.status.config.language
    val filteredChars = remember(catalog, query) { filterCatalogChars(catalog, query) }

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "batch_acquire") { BatchAcquireCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "batch_upgrade") { BatchUpgradeCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "char_search") {
            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                label = { Text(uiState.t("editor_char_search", "搜尋單一角色")) },
                leadingIcon = { Icon(Icons.Rounded.Search, contentDescription = null) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
        }
        items(filteredChars, key = { it.id }) { meta ->
            val owned = insp.ownedChars[meta.id]
            val badge = if (owned != null) {
                "Lv.${owned.level} ★${owned.breakLimit}"
            } else {
                uiState.t("editor_char_unowned", "未持有")
            }
            Card(modifier = Modifier.fillMaxWidth()) {
                ListItem(
                    onClick = { editChar = meta },
                    supportingContent = { Text("${meta.id} · v${meta.ver}") },
                    trailingContent = { Text(badge, style = MaterialTheme.typography.labelLarge) },
                ) { Text(meta.localizedName(lang)) }
            }
        }
    }

    editChar?.let { target ->
        SingleCharacterSheet(
            uiState = uiState,
            insp = insp,
            meta = target,
            owned = insp.ownedChars[target.id],
            onDismiss = { editChar = null },
            onApply = { params, autoUnlock ->
                editChar = null
                onMutate("edit_character", params, autoUnlock)
            },
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun BatchAcquireCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    val ownedCount = insp.mainCharsCount + insp.suppCharsCount
    val header = "${uiState.t("editor_char_batch", "角色批次取得與養成")} ($ownedCount/${insp.totalChars})"

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(text = header, style = MaterialTheme.typography.titleMedium)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                FilledTonalButton(
                    onClick = { onMutate("batch_characters", JSONObject().put("acquire", "all"), false) },
                ) { Text(uiState.t("editor_acquire_all", "全 439 角色")) }
                OutlinedButton(
                    onClick = { onMutate("batch_characters", JSONObject().put("acquire", "ssr"), false) },
                ) { Text(uiState.t("editor_acquire_ssr", "全部 SSR")) }
                OutlinedButton(
                    onClick = { onMutate("batch_characters", JSONObject().put("acquire", "sr"), false) },
                ) { Text(uiState.t("editor_acquire_sr", "全部 SR")) }
                OutlinedButton(
                    onClick = { onMutate("batch_characters", JSONObject().put("acquire", "r"), false) },
                ) { Text(uiState.t("editor_acquire_r", "全部 R")) }
            }
            Text(uiState.t("editor_acquire_ver", "按版本年代取得"), style = MaterialTheme.typography.labelLarge)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                EraVersionPresets.forEach { (ver, labelKey) ->
                    FilterChip(
                        selected = false,
                        onClick = {
                            val p = JSONObject().put("acquire", "by_version").put("max_version", ver)
                            onMutate("batch_characters", p, false)
                        },
                        label = { Text(uiState.t(labelKey, "≤ v$ver")) },
                    )
                }
            }
        }
    }
}

@Composable
private fun BatchUpgradeCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    val cap = insp.charLevelCap.coerceAtLeast(1)
    var lv by remember(cap) { mutableFloatStateOf(cap.toFloat()) }
    var stars by remember { mutableFloatStateOf(MAX_STARS.toFloat()) }
    var fav by remember { mutableFloatStateOf(MAX_FAVORABILITY.toFloat()) }
    val capHint = uiState.t("editor_char_max_cap_hint", "目前上限 Lv.{cap}")
        .replace("{cap}", cap.toString())

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = capHint,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_level", "角色等級")}: Lv.${lv.roundToInt()}",
                value = lv,
                range = 1f..cap.toFloat(),
                onValueChange = { lv = it },
            )
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_break_limit", "星級")}: ★${stars.roundToInt()}",
                value = stars,
                range = 1f..MAX_STARS.toFloat(),
                onValueChange = { stars = it },
            )
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_fav", "好感度")}: Lv.${fav.roundToInt()}",
                value = fav,
                range = 1f..MAX_FAVORABILITY.toFloat(),
                onValueChange = { fav = it },
            )
            Button(
                onClick = {
                    val p = JSONObject()
                        .put("level", lv.roundToInt())
                        .put("break_limit", stars.roundToInt())
                        .put("favorability", fav.roundToInt())
                    onMutate("batch_characters", p, false)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }
            HorizontalDivider()
            BatchGatedUpgradesSection(uiState = uiState, insp = insp, onMutate = onMutate)
        }
    }
}

@Composable
private fun BatchGatedUpgradesSection(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    var board by remember { mutableFloatStateOf(0f) }
    var cls by remember { mutableFloatStateOf(0f) }
    val boardRule = insp.unlocks["support_board"]
    val clsRule = insp.unlocks["class_up"]

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (boardRule != null && !boardRule.unlocked) {
            LockedGateBanner(
                uiState = uiState,
                rule = boardRule,
                onAutoUnlock = {
                    onMutate("batch_characters", JSONObject().put("training_board", MAX_BOARD_STAGE), true)
                },
            )
        } else {
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_board", "強化盤")}: ${board.roundToInt()}",
                value = board,
                range = 0f..MAX_BOARD_STAGE.toFloat(),
                onValueChange = { board = it },
            )
            FilledTonalButton(
                onClick = {
                    onMutate("batch_characters", JSONObject().put("training_board", board.roundToInt()), false)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }
        }
        HorizontalDivider()
        if (clsRule != null && !clsRule.unlocked) {
            LockedGateBanner(
                uiState = uiState,
                rule = clsRule,
                onAutoUnlock = {
                    onMutate("batch_characters", JSONObject().put("class_level", MAX_CLASS_LEVEL), true)
                },
            )
        } else {
            EditorLabeledSlider(
                label = "${uiState.t("editor_char_class", "大師職階")}: ${cls.roundToInt()}",
                value = cls,
                range = 0f..MAX_CLASS_LEVEL.toFloat(),
                onValueChange = { cls = it },
            )
            FilledTonalButton(
                onClick = {
                    onMutate("batch_characters", JSONObject().put("class_level", cls.roundToInt()), false)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }
        }
        HorizontalDivider()
        BatchEngageRow(uiState = uiState, onMutate = onMutate)
    }
}

@Composable
private fun BatchEngageRow(uiState: ConsoleUiState, onMutate: SaveMutateCallback) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(uiState.t("editor_char_engage", "婚約狀態"), style = MaterialTheme.typography.labelLarge)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilledTonalButton(
                onClick = { onMutate("batch_characters", JSONObject().put("engage", true), false) },
            ) { Text(uiState.t("btn_engage_all", "可婚約全開 (244)")) }
            OutlinedButton(
                onClick = { onMutate("batch_characters", JSONObject().put("engage", false), false) },
            ) { Text(uiState.t("btn_engage_none", "全部取消")) }
        }
    }
}
