package com.legeclo.offline.ui.screens

import android.content.res.Configuration
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.School
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.SaveInspector
import com.legeclo.offline.ui.model.UnlockRule
import com.legeclo.offline.ui.theme.LegecloOfflineTheme
import org.json.JSONObject

private const val TAB_PROGRESS = 0
private const val TAB_RESOURCES = 1
private const val TAB_CHARS = 2
private const val TAB_SYSTEMS = 3
private const val SAMPLE_RANK = 100
private const val SAMPLE_P1_CH = 152
private const val SAMPLE_ORACLE_CH = 120
private const val SAMPLE_MAIN_CHARS = 301
private const val SAMPLE_SUPP_CHARS = 138

@Composable
fun SaveEditorScreen(
    uiState: ConsoleUiState,
    onMutate: (op: String, params: JSONObject, autoUnlock: Boolean) -> Unit,
    onSelectEconomy: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val insp = uiState.inspector
    Box(modifier = modifier.fillMaxSize()) {
        when {
            insp == null -> CircularProgressIndicator(modifier = Modifier.align(Alignment.Center))
            !insp.tutorialDone -> TutorialGuardView(
                uiState = uiState,
                onCompleteTutorial = { onMutate("complete_tutorial", JSONObject(), false) },
            )
            else -> SaveEditorTabsBody(
                uiState = uiState,
                insp = insp,
                onMutate = onMutate,
                onSelectEconomy = onSelectEconomy,
            )
        }
    }
}

@Composable
private fun SaveEditorTabsBody(
    uiState: ConsoleUiState,
    insp: SaveInspector,
    onMutate: SaveMutateCallback,
    onSelectEconomy: (String) -> Unit,
) {
    var tabIndex by remember { mutableIntStateOf(TAB_PROGRESS) }
    val tabLabels = listOf(
        uiState.t("editor_tab_progress", "進度"),
        uiState.t("editor_tab_resources", "物資"),
        uiState.t("editor_tab_chars", "角色"),
        uiState.t("editor_tab_systems", "養成"),
    )

    Column(modifier = Modifier.fillMaxSize()) {
        SingleChoiceSegmentedButtonRow(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 8.dp),
        ) {
            tabLabels.forEachIndexed { idx, label ->
                SegmentedButton(
                    selected = tabIndex == idx,
                    onClick = { tabIndex = idx },
                    shape = SegmentedButtonDefaults.itemShape(index = idx, count = tabLabels.size),
                ) {
                    Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
        when (tabIndex) {
            TAB_PROGRESS -> SaveEditorProgressTab(uiState = uiState, insp = insp, onMutate = onMutate)
            TAB_RESOURCES -> SaveEditorResourcesTab(
                uiState = uiState,
                insp = insp,
                catalog = uiState.catalog,
                onMutate = onMutate,
                onSelectEconomy = onSelectEconomy,
            )
            TAB_CHARS -> SaveEditorCharsTab(
                uiState = uiState,
                insp = insp,
                catalog = uiState.catalog,
                onMutate = onMutate,
            )
            TAB_SYSTEMS -> SaveEditorSystemsTab(uiState = uiState, insp = insp, onMutate = onMutate)
        }
    }
}

@Composable
private fun TutorialGuardView(
    uiState: ConsoleUiState,
    onCompleteTutorial: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .fillMaxSize()
            .padding(20.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = CardDefaults.cardColors(
                containerColor = MaterialTheme.colorScheme.secondaryContainer,
                contentColor = MaterialTheme.colorScheme.onSecondaryContainer,
            ),
        ) {
            Column(modifier = Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Icon(Icons.Rounded.School, contentDescription = null)
                Text(
                    text = uiState.t("editor_tutorial_title", "此存檔尚處於序章教學階段"),
                    style = MaterialTheme.typography.titleLarge,
                )
                Text(
                    text = uiState.t("editor_tutorial_msg", "請先完成序章教學（Rank 3・主線 1-3）再自由調整各項進度。"),
                    style = MaterialTheme.typography.bodyMedium,
                )
                Button(onClick = onCompleteTutorial) {
                    Text(uiState.t("editor_btn_complete_tutorial", "一鍵完成序章教學"))
                }
            }
        }
    }
}

private fun sampleInspector(): SaveInspector = SaveInspector(
    slotId = "slot_2",
    slotName = "第 1 部全破",
    tutorialDone = true,
    playerRank = SAMPLE_RANK,
    masterRank = 0,
    charLevelCap = SAMPLE_RANK,
    mainPart = 1,
    mainChapter = SAMPLE_P1_CH,
    mainCharsCount = SAMPLE_MAIN_CHARS,
    suppCharsCount = SAMPLE_SUPP_CHARS,
    unlocks = mapOf(
        "master_rank" to UnlockRule(true, 0, 0, SAMPLE_RANK, "Master Rank"),
        "legend_mastery" to UnlockRule(false, 2, SAMPLE_ORACLE_CH, 0, "Oracle Liberator"),
    ),
)

@Preview(name = "SaveEditor Light", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "SaveEditor Dark", showBackground = true, uiMode = Configuration.UI_MODE_NIGHT_YES)
@Composable
private fun SaveEditorScreenPreview() {
    LegecloOfflineTheme(dynamicColor = false) {
        Surface {
            SaveEditorScreen(
                uiState = ConsoleUiState(loading = false, inspector = sampleInspector()),
                onMutate = { _, _, _ -> },
                onSelectEconomy = {},
            )
        }
    }
}
