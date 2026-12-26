package com.legeclo.offline

import android.content.ContextWrapper
import com.legeclo.offline.ui.isActiveTransfer
import com.legeclo.offline.ui.model.ConsoleHostCallbacks
import com.legeclo.offline.ui.model.ConsoleStatus
import com.legeclo.offline.ui.model.ConsoleUiState
import com.legeclo.offline.ui.model.PacksStatus
import com.legeclo.offline.ui.model.SlotSummary
import com.legeclo.offline.ui.model.TranslationsStatus
import com.legeclo.offline.ui.screens.formatByteSize
import com.legeclo.offline.ui.screens.formatDownloadButtonLabel
import com.legeclo.offline.ui.screens.formatPackErrorDetail
import com.legeclo.offline.ui.screens.formatSlotProgressDetail
import com.legeclo.offline.ui.screens.formatTransferCapacity
import com.legeclo.offline.ui.screens.formatTransferEta
import com.legeclo.offline.ui.screens.formatTransferPhaseLine
import com.legeclo.offline.ui.screens.overallPackProgress
import com.legeclo.offline.ui.screens.resolveRemainingBytes
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class ConsolePackContractTest {

    @get:Rule
    val tempFolder = TemporaryFolder()

    @Test
    fun `isActiveTransfer recognizes downloading verifying and extracting`() {
        assertTrue(PacksStatus(state = "downloading").isActiveTransfer())
        assertTrue(PacksStatus(state = "verifying").isActiveTransfer())
        assertTrue(PacksStatus(state = "extracting").isActiveTransfer())
        assertFalse(PacksStatus(state = "idle").isActiveTransfer())
        assertFalse(PacksStatus(state = "done").isActiveTransfer())
        assertFalse(PacksStatus(state = "error").isActiveTransfer())
        assertFalse(PacksStatus(state = "cancelled").isActiveTransfer())
    }

    @Test
    fun `formatDownloadButtonLabel switches between full resume and retry`() {
        val ui = ConsoleUiState()
        val gb16 = 17_609_365_914L
        val gb5 = 5_368_709_120L

        assertEquals(
            "下載完整資源包（16.4 GB）",
            formatDownloadButtonLabel(ui, PacksStatus(state = "idle", overallTotalBytes = gb16, remainingBytes = gb16)),
        )
        assertEquals(
            "繼續下載（剩餘 5.0 GB）",
            formatDownloadButtonLabel(
                ui,
                PacksStatus(state = "cancelled", installedPacks = 10, overallTotalBytes = gb16, remainingBytes = gb5),
            ),
        )
        assertEquals(
            "重新下載（剩餘 5.0 GB）",
            formatDownloadButtonLabel(
                ui,
                PacksStatus(state = "error", installedPacks = 10, overallTotalBytes = gb16, remainingBytes = gb5),
            ),
        )
    }

    @Test
    fun `formatTransferEta and phase lines match contract`() {
        val ui = ConsoleUiState()
        assertEquals("預估剩餘時間計算中...", formatTransferEta(ui, -1L))
        assertEquals("預估剩餘 45 秒", formatTransferEta(ui, 45L))
        assertEquals("預估剩餘 10 分 12 秒", formatTransferEta(ui, 612L))
        assertEquals("預估剩餘 1 小時 5 分", formatTransferEta(ui, 3900L))

        assertEquals("校驗中...", formatTransferPhaseLine(ui, PacksStatus(state = "verifying")))
        assertEquals(
            "解壓中... 45%",
            formatTransferPhaseLine(ui, PacksStatus(state = "extracting", activePackProgress = 0.45)),
        )
        assertEquals(
            "10.0 MB/s · 預估剩餘 2 分 0 秒",
            formatTransferPhaseLine(
                ui,
                PacksStatus(state = "downloading", speedBps = 10_485_760L, etaSeconds = 120L),
            ),
        )
        assertEquals("5.00 / 16.40 GB", formatTransferCapacity(5_368_709_120L, 17_609_365_914L))
        assertEquals("512.0 MB", formatByteSize(536_870_912L))
        assertEquals(0.5f, overallPackProgress(PacksStatus(overallDownloadedBytes = 50L, overallTotalBytes = 100L)), 0.001f)
    }

    @Test
    fun `formatSlotProgressDetail covers prologue normal and master rank`() {
        val ui = ConsoleUiState()
        val prologue = SlotSummary("s1", "新檔", "fresh", "normal", "隊長", 1, 0, 0, 0, 5, 3, true)
        val part1 = SlotSummary("s2", "中部", "part1_clear", "normal", "隊長", 100, 0, 1, 152, 140, 77, false)
        val full = SlotSummary("s3", "滿檔", "full_max", "sandbox", "隊長", 100, 20, 2, 205, 301, 138, false)

        assertEquals("Rank 1 · 序章 · 8 角色", formatSlotProgressDetail(ui, prologue))
        assertEquals("Rank 100 · 第 1 部 152 章 · 217 角色", formatSlotProgressDetail(ui, part1))
        assertEquals("Rank 100 · MR 20 · 第 2 部 205 章 · 439 角色", formatSlotProgressDetail(ui, full))
    }

    @Test
    fun `remaining bytes fallback error label and default translation mode`() {
        val gb16 = 17_609_365_914L
        assertEquals(gb16, resolveRemainingBytes(PacksStatus(installedPacks = 0, overallTotalBytes = gb16, remainingBytes = 0L)))
        assertEquals(0L, resolveRemainingBytes(PacksStatus(installedPacks = 17, overallTotalBytes = gb16, remainingBytes = 0L)))
        assertEquals(
            "核心共用資源: network timeout",
            formatPackErrorDetail(
                PacksStatus(
                    state = "error",
                    currentPack = "common-core",
                    activePackLabel = "核心共用資源",
                    error = "network timeout",
                ),
            ),
        )
        assertEquals("ai", TranslationsStatus().mode)
    }

    @Test
    fun `OfflineConfig resolves app-private filesDir subdirectories without storage permission gates`() {
        val stdFilesDir = tempFolder.newFolder("std_files")
        val offlineFilesDir = tempFolder.newFolder("offline_files")
        val stdCtx = fakeFilesContext("jp.co.dmm.dmmgames.legeclox", stdFilesDir)
        val offlineCtx = fakeFilesContext("jp.co.dmm.dmmgames.legeclox.offline", offlineFilesDir)

        assertEquals(18592, OfflineConfig.resolvePort(stdCtx))
        assertEquals(18593, OfflineConfig.resolvePort(offlineCtx))

        val stdAssets = OfflineConfig.resolveSharedRoot(stdCtx)
        val stdSave = OfflineConfig.resolveSaveDir(stdCtx)
        assertEquals(File(stdFilesDir, "offline_assets"), stdAssets)
        assertEquals(File(stdFilesDir, "offline_save"), stdSave)
        assertTrue(stdAssets.isDirectory)
        assertTrue(stdSave.isDirectory)

        val offAssets = OfflineConfig.resolveSharedRoot(offlineCtx)
        val offSave = OfflineConfig.resolveSaveDir(offlineCtx)
        assertEquals(File(offlineFilesDir, "offline_assets"), offAssets)
        assertEquals(File(offlineFilesDir, "offline_save"), offSave)
        assertTrue(offAssets.isDirectory)
        assertTrue(offSave.isDirectory)

        val configMethods = OfflineConfig::class.java.declaredMethods.map { it.name }
        assertTrue(configMethods.none { it.contains("Storage", ignoreCase = true) })

        val statusFields = ConsoleStatus::class.java.declaredFields.map { it.name }
        assertTrue(statusFields.none { it.contains("Permission", ignoreCase = true) })

        val callbackFields = ConsoleHostCallbacks::class.java.declaredFields.map { it.name }
        assertTrue(callbackFields.none { it.contains("Storage", ignoreCase = true) })
    }

    private fun fakeFilesContext(pkg: String, filesDir: File): ContextWrapper =
        object : ContextWrapper(null) {
            override fun getPackageName(): String = pkg
            override fun getFilesDir(): File = filesDir
        }
}
