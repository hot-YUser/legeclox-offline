package com.legeclo.offline.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.LockOpen
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.UnlockRule
import org.json.JSONObject

internal typealias SaveMutateCallback = (op: String, params: JSONObject, autoUnlock: Boolean) -> Unit

internal fun formatUnlockReq(rule: UnlockRule): String = when {
    rule.reqRank > 0 -> "Rank ${rule.reqRank}"
    rule.reqPart > 0 -> "${rule.reqPart}-${rule.reqChapter}"
    else -> rule.label
}

@Composable
internal fun LockedGateBanner(
    uiState: ConsoleUiState,
    rule: UnlockRule,
    onAutoUnlock: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val reqStr = formatUnlockReq(rule)
    val msg = uiState.t("editor_locked_req", "未解鎖（需 {req}）").replace("{req}", reqStr)
    Surface(
        modifier = modifier.fillMaxWidth(),
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        shape = MaterialTheme.shapes.medium,
    ) {
        Column(
            modifier = Modifier.padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.Lock,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    text = msg,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            FilledTonalButton(onClick = onAutoUnlock) {
                Icon(Icons.Rounded.LockOpen, contentDescription = null)
                Spacer(Modifier.width(6.dp))
                Text(uiState.t("editor_btn_auto_unlock", "推進至此解鎖並套用"))
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun EditorLabeledSlider(
    label: String,
    value: Float,
    range: ClosedFloatingPointRange<Float>,
    onValueChange: (Float) -> Unit,
) {
    val clamped = value.coerceIn(range.start, range.endInclusive)
    val sliderState = remember(range) { SliderState(value = clamped, trackRange = range) }
    LaunchedEffect(clamped) {
        if (sliderState.value != clamped) sliderState.value = clamped
    }
    Column {
        Text(label, style = MaterialTheme.typography.labelLarge)
        Slider(
            state = sliderState,
            onValueChange = { next ->
                sliderState.value = next
                onValueChange(next)
            },
        )
    }
}
