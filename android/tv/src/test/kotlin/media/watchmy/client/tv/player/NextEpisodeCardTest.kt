package media.watchmy.client.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.TextLayoutResult
import media.watchmy.client.model.UpNext
import media.watchmy.client.model.UpNextPrompt
import org.junit.Assert.assertFalse
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** Up next says all of what it knows about the episode: the longest of it, a season's finale's, was cut in the middle of a word. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class NextEpisodeCardTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private fun assertNothingCut() {
        val finale = UpNext(9102, 1308, 100, "Harbor Lights", 3, 8, "Squall Line", null, runtimeMs = 108 * 60_000L, seasonFinale = true)
        val play = FocusRequester()
        compose.setContent { MockupScale { NextEpisodeCard(UpNextPrompt(finale, 8_000), null, {}, {}, play) } }
        compose.onNodeWithText("1 h 48 min · would end at", substring = true).assertExists()
        compose.onNodeWithText("Season finale").assertExists()
        compose.onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsActions.GetTextLayoutResult), useUnmergedTree = true).fetchSemanticsNodes().forEach { node ->
            val layout = mutableListOf<TextLayoutResult>().also { node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(it) }.first()
            assertFalse("${node.config[SemanticsProperties.Text]} is cut", layout.hasVisualOverflow)
        }
    }

    @Test fun `a season's finale fits whole`() = assertNothingCut()

    @Test fun `and with the TV's largest text`() {
        RuntimeEnvironment.setFontScale(1.3f)
        assertNothingCut()
    }
}
