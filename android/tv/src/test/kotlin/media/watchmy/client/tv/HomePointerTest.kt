package media.watchmy.client.tv

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performMouseInput
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeData
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TestTags
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * A pointer remote's wheel on the TV's Home, on the fakes: Home moves a row
 * at a time, never scrolls, so a notch down or up goes to the next or the
 * row before as ▼ and ▲ do, and the D-pad goes on from the row it reached.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomePointerTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val home = FakeData.home()

    @Before
    fun start() {
        fakeLatencyMs = 0
        val services = quietTvFakes(several = false)
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) { TvApp() }
        }
        compose.waitForIdle()
    }

    @Test
    fun `a wheel notch moves between Home's rows as down and up do, and the D-pad goes on from there`() {
        val first = home.continueWatching.first().title
        assertEquals(first, focused())

        wheel(1f)
        assertTrue("A notch down brings Live TV's row, as the fakes arrange it: ${focused()}", focused().endsWith("Watch live"))
        wheel(-1f)
        assertEquals("A notch up goes back to the first card", first, focused())

        press(Key.DirectionDown)
        assertTrue("Down goes on from the row the wheel left: ${focused()}", focused().endsWith("Watch live"))
        press(Key.DirectionUp)
        assertEquals(first, focused())
        wheel(-1f)
        assertEquals("Up from the first row stays, as the D-pad's does", first, focused())
    }

    private fun wheel(notches: Float) {
        compose.onNodeWithTag(TestTags.HOME).performMouseInput {
            moveTo(center)
            scroll(notches)
        }
        compose.waitForIdle()
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    /** The focused element's title: a card's first line, or its description. */
    private fun focused(): String {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.Text)?.firstOrNull { it.text.isNotBlank() && !BADGES.matches(it.text) }?.text
            ?: node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: error("The focused element has no text")
    }

    private companion object {
        /** Quality and New badges come before a poster's title. */
        val BADGES = Regex("4K|1080p|720p|SD|HDR|HDR10|New|Dolby Vision", RegexOption.IGNORE_CASE)
    }
}
