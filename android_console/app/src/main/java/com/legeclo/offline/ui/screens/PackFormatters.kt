package com.legeclo.offline.ui.screens

import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.SlotSummary
import java.util.Locale

private const val BYTES_PER_KB = 1_024.0
private const val BYTES_PER_MB = 1_048_576.0
private const val BYTES_PER_GB = 1_073_741_824.0
private const val SECONDS_PER_MINUTE = 60L
private const val SECONDS_PER_HOUR = 3_600L
private const val PERCENT_SCALE = 100
private const val TWO_DIGIT_THRESHOLD = 10

internal fun overallPackProgress(packs: PacksStatus): Float = when {
    packs.overallTotalBytes > 0L ->
        (packs.overallDownloadedBytes.toDouble() / packs.overallTotalBytes.toDouble()).toFloat().coerceIn(0f, 1f)
    packs.totalPacks > 0 ->
        (packs.installedPacks.toFloat() / packs.totalPacks.toFloat()).coerceIn(0f, 1f)
    else -> 0f
}

internal fun formatByteSize(bytes: Long, compact: Boolean = false): String = when {
    bytes >= BYTES_PER_GB -> String.format(Locale.US, if (compact) "%.1f GB" else "%.2f GB", bytes / BYTES_PER_GB)
    bytes >= BYTES_PER_MB -> String.format(Locale.US, "%.1f MB", bytes / BYTES_PER_MB)
    bytes >= BYTES_PER_KB -> String.format(Locale.US, "%.0f KB", bytes / BYTES_PER_KB)
    else -> "$bytes B"
}

internal fun formatTransferCapacity(doneBytes: Long, totalBytes: Long): String = when {
    totalBytes >= BYTES_PER_GB ->
        String.format(Locale.US, "%.2f / %.2f GB", doneBytes / BYTES_PER_GB, totalBytes / BYTES_PER_GB)
    totalBytes > 0L ->
        String.format(Locale.US, "%.1f / %.1f MB", doneBytes / BYTES_PER_MB, totalBytes / BYTES_PER_MB)
    else -> ""
}

internal fun formatTransferSpeed(speedBps: Long): String = when {
    speedBps <= 0L -> ""
    speedBps >= BYTES_PER_MB -> String.format(Locale.US, "%.1f MB/s", speedBps / BYTES_PER_MB)
    else -> String.format(Locale.US, "%.0f KB/s", speedBps / BYTES_PER_KB)
}

internal fun formatTransferEta(uiState: ConsoleUiState, etaSeconds: Long): String {
    if (etaSeconds < 0L) {
        return uiState.t("dl_eta_calc", "預估剩餘時間計算中...")
    }
    val hours = etaSeconds / SECONDS_PER_HOUR
    val minutes = (etaSeconds % SECONDS_PER_HOUR) / SECONDS_PER_MINUTE
    val seconds = etaSeconds % SECONDS_PER_MINUTE
    val etaPart = when {
        hours > 0L -> uiState.t("eta_hm", "{h} 小時 {m} 分")
            .replace("{h}", hours.toString())
            .replace("{m}", minutes.toString())
        minutes > 0L -> uiState.t("eta_ms", "{m} 分 {s} 秒")
            .replace("{m}", minutes.toString())
            .replace("{s}", seconds.toString())
        else -> uiState.t("eta_s", "{s} 秒")
            .replace("{s}", seconds.toString())
    }
    return uiState.t("dl_eta_remain", "預估剩餘 {eta}").replace("{eta}", etaPart)
}

internal fun formatTransferPhaseLine(uiState: ConsoleUiState, packs: PacksStatus): String = when (packs.state) {
    "verifying" -> uiState.t("dl_verifying", "校驗中...")
    "extracting" -> {
        val pct = (packs.activePackProgress * PERCENT_SCALE).toInt().coerceIn(0, PERCENT_SCALE)
        "${uiState.t("dl_extracting", "解壓中...")} $pct%"
    }
    else -> {
        val speed = formatTransferSpeed(packs.speedBps)
        val eta = formatTransferEta(uiState, packs.etaSeconds)
        if (speed.isNotEmpty()) "$speed · $eta" else eta
    }
}

internal fun resolveRemainingBytes(packs: PacksStatus): Long = when {
    packs.remainingBytes > 0L -> packs.remainingBytes
    packs.installedPacks == 0 && packs.overallTotalBytes > 0L -> packs.overallTotalBytes
    else -> 0L
}

internal fun formatDownloadButtonLabel(uiState: ConsoleUiState, packs: PacksStatus): String {
    val remBytes = resolveRemainingBytes(packs)
    val fullBytes = if (packs.overallTotalBytes > 0L) packs.overallTotalBytes else remBytes
    val remText = if (remBytes > 0L) formatByteSize(remBytes, compact = true) else "0 B"
    val fullText = if (fullBytes > 0L) formatByteSize(fullBytes, compact = true) else "..."
    return when {
        packs.state == "error" -> uiState.t("btn_retry_download", "重新下載（剩餘 {size}）")
            .replace("{size}", remText)
        packs.installedPacks > 0 -> uiState.t("btn_resume_download", "繼續下載（剩餘 {size}）")
            .replace("{size}", remText)
        else -> uiState.t("btn_download_full", "下載完整資源包（{size}）")
            .replace("{size}", fullText)
    }
}

internal fun formatPackErrorDetail(packs: PacksStatus): String {
    val label = packs.activePackLabel.ifEmpty { packs.currentPack }
    return if (label.isNotEmpty()) "$label: ${packs.error}" else packs.error
}

internal fun formatSlotNumber(index: Int): String =
    if (index + 1 < TWO_DIGIT_THRESHOLD) "NO.0${index + 1}" else "NO.${index + 1}"

internal fun formatSlotProgressDetail(uiState: ConsoleUiState, slot: SlotSummary): String {
    val chars = (slot.mainChars + slot.suppChars).toString()
    return when {
        slot.mainPart <= 0 -> uiState.t("save_progress_prologue", "Rank {rank} · 序章 · {chars} 角色")
            .replace("{rank}", slot.rank.toString())
            .replace("{chars}", chars)
        slot.masterRank > 0 -> uiState.t(
            "save_progress_detail_mr",
            "Rank {rank} · MR {mr} · 第 {part} 部 {chapter} 章 · {chars} 角色",
        )
            .replace("{rank}", slot.rank.toString())
            .replace("{mr}", slot.masterRank.toString())
            .replace("{part}", slot.mainPart.toString())
            .replace("{chapter}", slot.mainChapter.toString())
            .replace("{chars}", chars)
        else -> uiState.t(
            "save_progress_detail",
            "Rank {rank} · 第 {part} 部 {chapter} 章 · {chars} 角色",
        )
            .replace("{rank}", slot.rank.toString())
            .replace("{part}", slot.mainPart.toString())
            .replace("{chapter}", slot.mainChapter.toString())
            .replace("{chars}", chars)
    }
}
