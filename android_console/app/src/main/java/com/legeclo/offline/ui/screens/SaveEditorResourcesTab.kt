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
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.EditorCatalogData
import com.legeclo.offline.ui.model.EditorItemMeta
import com.legeclo.offline.ui.model.SaveInspector
import org.json.JSONArray
import org.json.JSONObject

private const val MAX_VISIBLE_ITEMS = 60

private val SupplyPackDefs = listOf(
    "tickets" to "pack_tickets",
    "enhance" to "pack_enhance",
    "board_book" to "pack_board_book",
    "enchant" to "pack_enchant",
    "favor_engage" to "pack_favor_engage",
    "dice" to "pack_dice",
    "fragments" to "pack_fragments",
)

private val ItemGroupDefs = listOf(
    "" to "editor_item_group_all",
    "currency" to "editor_item_group_currency",
    "ticket" to "editor_item_group_ticket",
    "enhance" to "editor_item_group_enhance",
    "board_book" to "editor_item_group_board_book",
    "enchant" to "editor_item_group_enchant",
    "favor_engage" to "editor_item_group_favor_engage",
    "fragment" to "editor_item_group_fragment",
    "other" to "editor_item_group_other",
)

private fun filterCatalogItems(
    catalog: EditorCatalogData?,
    query: String,
    selectedGroup: String,
): List<EditorItemMeta> {
    val q = query.trim().lowercase()
    return catalog?.items.orEmpty()
        .asSequence()
        .filter { selectedGroup.isEmpty() || it.group == selectedGroup }
        .filter {
            q.isEmpty() ||
                it.id.lowercase().contains(q) ||
                it.ja.lowercase().contains(q) ||
                it.tw.lowercase().contains(q) ||
                it.en.lowercase().contains(q)
        }
        .take(MAX_VISIBLE_ITEMS)
        .toList()
}

@Composable
internal fun SaveEditorResourcesTab(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    catalog: EditorCatalogData?,
    onMutate: SaveMutateCallback,
    onSelectEconomy: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var query by remember { mutableStateOf("") }
    var selectedGroup by remember { mutableStateOf("") }
    var editItem by remember { mutableStateOf<EditorItemMeta?>(null) }
    val lang = uiState.status.config.language
    val filteredItems = remember(catalog, query, selectedGroup) {
        filterCatalogItems(catalog, query, selectedGroup)
    }

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "economy") {
            EconomyModeCard(
                uiState = uiState,
                economyMode = insp.economyMode,
                onSelect = onSelectEconomy,
            )
        }
        item(key = "currencies") { CurrenciesCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "supply_packs") { SupplyPacksCard(uiState = uiState, onMutate = onMutate) }
        item(key = "item_search") {
            ItemSearchHeader(
                uiState = uiState,
                query = query,
                selectedGroup = selectedGroup,
                onQueryChange = { query = it },
                onGroupChange = { selectedGroup = it },
            )
        }
        items(filteredItems, key = { it.id }) { item ->
            val currentAmt = insp.itemAmounts[item.id] ?: 0
            Card(modifier = Modifier.fillMaxWidth()) {
                ListItem(
                    onClick = { editItem = item },
                    supportingContent = { Text(item.id) },
                    trailingContent = { Text("×$currentAmt", style = MaterialTheme.typography.titleSmall) },
                ) { Text(item.localizedName(lang)) }
            }
        }
    }

    editItem?.let { target ->
        ItemAmountDialog(
            uiState = uiState,
            item = target,
            lang = lang,
            currentAmount = insp.itemAmounts[target.id] ?: 0,
            onDismiss = { editItem = null },
            onApply = { amt ->
                editItem = null
                val arr = JSONArray().put(
                    JSONObject().put("id", target.id).put("amount", amt).put("mode", "set")
                )
                onMutate("grant_resources", JSONObject().put("items", arr), false)
            },
        )
    }
}

@Composable
private fun EconomyModeCard(
    uiState: ConsoleUiState,
    economyMode: String,
    onSelect: (String) -> Unit,
) {
    val options = listOf(
        "normal" to uiState.t("eco_normal", "正常消耗"),
        "sandbox" to uiState.t("eco_sandbox", "無限資源"),
    )
    val desc = if (economyMode == "normal") {
        uiState.t("eco_normal_desc", "免費魔寶石、轉蛋券與素材依官方規則消耗（付費魔寶石與體力維持無限）")
    } else {
        uiState.t("eco_sandbox_desc", "抽卡與養成不消耗資源，適合自由測試與觀賞")
    }
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(
                text = uiState.t("editor_economy_mode", "資源消耗模式"),
                style = MaterialTheme.typography.titleMedium,
            )
            SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                options.forEachIndexed { idx, (code, label) ->
                    SegmentedButton(
                        selected = economyMode == code,
                        onClick = { if (economyMode != code) onSelect(code) },
                        shape = SegmentedButtonDefaults.itemShape(index = idx, count = options.size),
                    ) {
                        Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
            Text(
                text = desc,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun CurrenciesCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    var stoneText by remember(insp.freeStone) { mutableStateOf(insp.freeStone.toString()) }
    var goldText by remember(insp.gold) { mutableStateOf(insp.gold.toString()) }

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(uiState.t("editor_currencies", "基礎貨幣"), style = MaterialTheme.typography.titleMedium)
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = stoneText,
                    onValueChange = { stoneText = it.filter(Char::isDigit) },
                    label = { Text(uiState.t("label_free_stone", "免費魔寶石")) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    singleLine = true,
                    modifier = Modifier.weight(1f),
                )
                OutlinedTextField(
                    value = goldText,
                    onValueChange = { goldText = it.filter(Char::isDigit) },
                    label = { Text(uiState.t("label_gold", "金幣")) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    singleLine = true,
                    modifier = Modifier.weight(1f),
                )
            }
            Button(
                onClick = {
                    val p = JSONObject()
                    stoneText.toIntOrNull()?.let { p.put("free_stone", it) }
                    goldText.toIntOrNull()?.let { p.put("gold", it) }
                    onMutate("grant_resources", p, false)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SupplyPacksCard(uiState: ConsoleUiState, onMutate: SaveMutateCallback) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(uiState.t("editor_supply_packs", "一鍵補給官方物資包"), style = MaterialTheme.typography.titleMedium)
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SupplyPackDefs.forEach { (code, i18nKey) ->
                    FilledTonalButton(
                        onClick = {
                            val packs = JSONArray().put(code)
                            onMutate("grant_resources", JSONObject().put("supply_packs", packs), false)
                        },
                    ) { Text(uiState.t(i18nKey, code)) }
                }
            }
        }
    }
}

@Composable
private fun ItemSearchHeader(
    uiState: ConsoleUiState,
    query: String,
    selectedGroup: String,
    onQueryChange: (String) -> Unit,
    onGroupChange: (String) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(
            value = query,
            onValueChange = onQueryChange,
            label = { Text(uiState.t("editor_item_search", "搜尋官方道具名稱或 ID")) },
            leadingIcon = { Icon(Icons.Rounded.Search, contentDescription = null) },
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            ItemGroupDefs.forEach { (code, key) ->
                FilterChip(
                    selected = selectedGroup == code,
                    onClick = { onGroupChange(code) },
                    label = { Text(uiState.t(key, code)) },
                )
            }
        }
    }
}

@Composable
private fun ItemAmountDialog(
    uiState: ConsoleUiState,
    item: EditorItemMeta,
    lang: String,
    currentAmount: Int,
    onDismiss: () -> Unit,
    onApply: (Int) -> Unit,
) {
    var text by remember(item.id) { mutableStateOf(currentAmount.toString()) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(item.localizedName(lang)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("${item.id} (Max ${item.max})", style = MaterialTheme.typography.bodySmall)
                OutlinedTextField(
                    value = text,
                    onValueChange = { text = it.filter(Char::isDigit) },
                    label = { Text(uiState.t("editor_item_amount", "設定數量")) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        },
        confirmButton = {
            TextButton(onClick = { onApply(text.toIntOrNull()?.coerceIn(0, item.max) ?: currentAmount) }) {
                Text(uiState.t("editor_btn_set_item", "套用數量"))
            }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(uiState.t("btn_cancel", "取消")) } },
    )
}
