package com.legeclo.offline

import com.lemonappdev.konsist.api.Konsist
import com.lemonappdev.konsist.api.verify.assertFalse
import org.junit.Test

class Material3DesignSystemContractTest {

    private fun nonThemeUiFiles() = Konsist.scopeFromProduction()
        .files
        .filter { it.text.contains("@Composable") }
        .filterNot { it.packagee?.name?.contains(".ui.theme") == true }

    @Test
    fun `UI layers must not hardcode raw colors`() {
        nonThemeUiFiles().assertFalse { file ->
            file.text.contains(
                Regex("""Color\(\s*0x|Color\.(White|Black|Gray|LightGray|DarkGray|Red|Blue|Green|Yellow|Cyan|Magenta)""")
            )
        }
    }

    @Test
    fun `UI layers must use MaterialTheme typography tokens instead of hardcoded fontSize or TextStyle`() {
        nonThemeUiFiles().assertFalse { file ->
            file.text.contains(Regex("""fontSize\s*=|TextStyle\("""))
        }
    }

    @Test
    fun `UI layers must not override default shapes on Material 3 components`() {
        nonThemeUiFiles().assertFalse { file ->
            file.text.contains(
                Regex("""\b(Button|FilledTonalButton|ElevatedButton|OutlinedButton|TextButton|Card|ElevatedCard|OutlinedCard|FilterChip|AssistChip|InputChip|SuggestionChip|NavigationBar)\s*\([^)]*\bshape\s*=""")
            )
        }
    }
}
