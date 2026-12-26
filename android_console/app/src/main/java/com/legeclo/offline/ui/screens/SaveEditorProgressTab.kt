package com.legeclo.offline.ui.screens

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SaveInspector
import com.legeclo.offline.ui.model.UnlockRule
import org.json.JSONObject
import kotlin.math.roundToInt

private const val MAX_RANK = 100
private const val MAX_MASTER_RANK = 20
private const val MAX_PART1_CHAPTER = 152
private const val MAX_PART2_CHAPTER = 205
private const val MAX_TOWER_FLOOR = 80
private const val MILESTONE_CH_7 = 7
private const val MILESTONE_CH_12 = 12
private const val MILESTONE_CH_33 = 33
private const val MILESTONE_CH_49 = 49
private const val MILESTONE_CH_54 = 54
private const val MILESTONE_CH_67 = 67
private const val MILESTONE_CH_89 = 89
private const val MILESTONE_CH_120 = 120

private data class StoryMilestonePreset(val label: String, val part: Int, val chapter: Int)

private val StoryMilestones = listOf(
    StoryMilestonePreset("1-7", 1, MILESTONE_CH_7),
    StoryMilestonePreset("1-12", 1, MILESTONE_CH_12),
    StoryMilestonePreset("1-33", 1, MILESTONE_CH_33),
    StoryMilestonePreset("1-49", 1, MILESTONE_CH_49),
    StoryMilestonePreset("1-54", 1, MILESTONE_CH_54),
    StoryMilestonePreset("1-67", 1, MILESTONE_CH_67),
    StoryMilestonePreset("1-89", 1, MILESTONE_CH_89),
    StoryMilestonePreset("1-152", 1, MAX_PART1_CHAPTER),
    StoryMilestonePreset("2-120", 2, MILESTONE_CH_120),
    StoryMilestonePreset("2-205", 2, MAX_PART2_CHAPTER),
)

@Composable
internal fun SaveEditorProgressTab(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    onMutate: SaveMutateCallback,
    modifier: Modifier = Modifier,
) {
    val unlockedCount = insp.unlocks.values.count { it.unlocked }
    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "rank_card") { RankAndMasterRankCard(uiState = uiState, insp = insp, onMutate = onMutate) }
        item(key = "story_card") {
            MainStoryCard(uiState = uiState, insp = insp, unlockedCount = unlockedCount, onMutate = onMutate)
        }
        item(key = "clears_card") { ContentClearsCard(uiState = uiState, insp = insp, onMutate = onMutate) }
    }
}

@Composable
private fun RankAndMasterRankCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    var rankVal by remember(insp.playerRank) { mutableFloatStateOf(insp.playerRank.toFloat()) }
    var mrVal by remember(insp.masterRank) { mutableFloatStateOf(insp.masterRank.toFloat()) }
    val mrRule = insp.unlocks["master_rank"]
    val mrUnlocked = mrRule?.unlocked ?: (insp.playerRank >= MAX_RANK)

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            EditorLabeledSlider(
                label = "${uiState.t("editor_player_rank", "玩家等級（Rank 1–100）")}: Rank ${rankVal.roundToInt()}",
                value = rankVal,
                range = 1f..MAX_RANK.toFloat(),
                onValueChange = { rankVal = it },
            )
            Button(
                onClick = {
                    val p = JSONObject().put("player_rank", rankVal.roundToInt())
                    onMutate("set_account_progress", p, false)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }

            HorizontalDivider()

            if (!mrUnlocked && mrRule != null) {
                Text(uiState.t("editor_master_rank", "大師等級（MR 0–20）"), style = MaterialTheme.typography.titleSmall)
                LockedGateBanner(
                    uiState = uiState,
                    rule = mrRule,
                    onAutoUnlock = {
                        val p = JSONObject()
                            .put("player_rank", MAX_RANK)
                            .put("master_rank", mrVal.roundToInt().coerceAtLeast(1))
                        onMutate("set_account_progress", p, true)
                    },
                )
            } else {
                EditorLabeledSlider(
                    label = "${uiState.t("editor_master_rank", "大師等級（MR 0–20）")}: MR ${mrVal.roundToInt()}",
                    value = mrVal,
                    range = 0f..MAX_MASTER_RANK.toFloat(),
                    onValueChange = { mrVal = it },
                )
                FilledTonalButton(
                    onClick = {
                        val p = JSONObject().put("master_rank", mrVal.roundToInt())
                        onMutate("set_account_progress", p, false)
                    },
                ) { Text(uiState.t("btn_apply", "套用")) }
            }
        }
    }
}

@Composable
private fun MainStoryCard(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    unlockedCount: Int,
    onMutate: SaveMutateCallback,
) {
    var part by remember(insp.mainPart) { mutableIntStateOf(if (insp.mainPart >= 2) 2 else 1) }
    val maxCh = if (part == 2) MAX_PART2_CHAPTER else MAX_PART1_CHAPTER
    val minCh = if (part == 2) 1 else 0
    var chapter by remember(insp.mainPart, insp.mainChapter, part) {
        val init = if (insp.mainPart == part) insp.mainChapter else minCh
        mutableFloatStateOf(init.coerceIn(minCh, maxCh).toFloat())
    }
    val summary = uiState.t("editor_unlocked_count", "已解鎖 {n} 項系統功能")
        .replace("{n}", unlockedCount.toString())

    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(uiState.t("label_main_story", "主線"), style = MaterialTheme.typography.titleMedium)
            Text(
                text = summary,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                SegmentedButton(
                    selected = part == 1,
                    onClick = { part = 1 },
                    shape = SegmentedButtonDefaults.itemShape(index = 0, count = 2),
                ) { Text(uiState.t("editor_main_part1", "第 1 部")) }
                SegmentedButton(
                    selected = part == 2,
                    onClick = { part = 2 },
                    shape = SegmentedButtonDefaults.itemShape(index = 1, count = 2),
                ) { Text(uiState.t("editor_main_part2", "第 2 部")) }
            }
            EditorLabeledSlider(
                label = "P$part-${chapter.roundToInt()} / $maxCh",
                value = chapter,
                range = minCh.toFloat()..maxCh.toFloat(),
                onValueChange = { chapter = it },
            )
            Button(
                onClick = {
                    val p = JSONObject().put("main_part", part).put("main_chapter", chapter.roundToInt())
                    onMutate("set_account_progress", p, true)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }
            HorizontalDivider()
            MainStoryMilestonesRow(uiState = uiState, insp = insp, onMutate = onMutate)
        }
    }
}

@Composable
private fun MainStoryMilestonesRow(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(uiState.t("editor_milestones", "關鍵解鎖里程碑快選"), style = MaterialTheme.typography.labelLarge)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            StoryMilestones.forEach { ms ->
                val isSelected = insp.mainPart == ms.part && insp.mainChapter == ms.chapter
                FilterChip(
                    selected = isSelected,
                    onClick = {
                        val p = JSONObject().put("main_part", ms.part).put("main_chapter", ms.chapter)
                        onMutate("set_account_progress", p, true)
                    },
                    label = { Text(ms.label) },
                )
            }
        }
    }
}

@Composable
private fun ContentClearsCard(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(uiState.t("editor_content_clears", "常駐關卡通關"), style = MaterialTheme.typography.titleMedium)
            QuestClearRow(
                uiState = uiState,
                title = "${uiState.t("editor_sub_quests", "支線關卡")} (${insp.subQuestsCount})",
                rule = insp.unlocks["sub_quest"],
                paramKey = "sub_quests",
                onMutate = onMutate,
            )
            HorizontalDivider()
            QuestClearRow(
                uiState = uiState,
                title = "${uiState.t("editor_sp_quests", "SP 關卡")} (${insp.spQuestsCount})",
                rule = insp.unlocks["sp_quest"],
                paramKey = "sp_quests",
                onMutate = onMutate,
            )
            HorizontalDivider()
            QuestClearRow(
                uiState = uiState,
                title = "${uiState.t("editor_event_quests", "活動關卡")} (${insp.eventQuestsCount})",
                rule = null,
                paramKey = "event_quests",
                onMutate = onMutate,
            )
            HorizontalDivider()
            TowerFloorSection(uiState = uiState, insp = insp, onMutate = onMutate)
        }
    }
}

@Composable
private fun TowerFloorSection(uiState: ConsoleUiState, insp: SaveInspector, onMutate: SaveMutateCallback) {
    var towerFloor by remember(insp.towerHighestFloor) {
        mutableFloatStateOf(insp.towerHighestFloor.coerceIn(0, MAX_TOWER_FLOOR).toFloat())
    }
    val towerRule = insp.unlocks["tower"]

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (towerRule != null && !towerRule.unlocked) {
            Text(uiState.t("editor_tower_floor", "霸者之塔最高樓層（0–80）"), style = MaterialTheme.typography.titleSmall)
            LockedGateBanner(
                uiState = uiState,
                rule = towerRule,
                onAutoUnlock = {
                    onMutate("set_content_clears", JSONObject().put("tower_floor", MAX_TOWER_FLOOR), true)
                },
            )
        } else {
            EditorLabeledSlider(
                label = "${uiState.t("editor_tower_floor", "霸者之塔最高樓層（0–80）")}: ${towerFloor.roundToInt()}F",
                value = towerFloor,
                range = 0f..MAX_TOWER_FLOOR.toFloat(),
                onValueChange = { towerFloor = it },
            )
            FilledTonalButton(
                onClick = {
                    onMutate("set_content_clears", JSONObject().put("tower_floor", towerFloor.roundToInt()), false)
                },
            ) { Text(uiState.t("btn_apply", "套用")) }
        }
    }
}

@Composable
private fun QuestClearRow(
    uiState: ConsoleUiState,
    title: String,
    rule: UnlockRule?,
    paramKey: String,
    onMutate: SaveMutateCallback,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(title, style = MaterialTheme.typography.titleSmall)
        if (rule != null && !rule.unlocked) {
            LockedGateBanner(
                uiState = uiState,
                rule = rule,
                onAutoUnlock = { onMutate("set_content_clears", JSONObject().put(paramKey, "all"), true) },
            )
        } else {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                FilledTonalButton(
                    onClick = { onMutate("set_content_clears", JSONObject().put(paramKey, "all"), false) },
                ) { Text(uiState.t("editor_clear_all", "全通關")) }
                OutlinedButton(
                    onClick = { onMutate("set_content_clears", JSONObject().put(paramKey, "none"), false) },
                ) { Text(uiState.t("editor_clear_none", "歸零")) }
            }
        }
    }
}
