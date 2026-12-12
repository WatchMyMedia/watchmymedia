package media.watchmy.client.tv.search

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performTextReplacement
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiState
import media.watchmy.client.tv.TvApp
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.ui.LocalAppServices
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

/**
 * Ask on the TV's Search, on the fakes: words that read as a question put
 * Ask and Search titles for these words over the results; typing sends
 * nothing; Ask's answer takes the results' place, with the filters it was
 * read as, each taken off with OK, and focus on its first title.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class SearchAskTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var latency = 0L

    @Before fun fast() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restore() {
        fakeLatencyMs = latency
    }

    private fun open(ai: AiState?): FakeAppServices {
        val services = quietTvFakes(ai = ai)
        compose.setContent { CompositionLocalProvider(LocalAppServices provides services) { TvApp() } }
        compose.waitForIdle()
        press(Key.DirectionLeft)
        repeat(6) { if (focused() != "Search") press(Key.DirectionUp) }
        press(Key.DirectionCenter)
        return services
    }

    /** Types [words] as the TV's own keyboard would, into the field the on-screen keys edit. */
    private fun type(words: String) {
        compose.onNode(hasSetTextAction()).performTextReplacement(words)
        ShadowLooper.idleMainLooper(1, TimeUnit.SECONDS)
        compose.waitForIdle()
    }

    @Test fun `a question offers Ask over the results, and sends nothing until asked`() {
        val services = open(AiState.Own)
        type("har")
        assertFalse("a word or two is a title", exists("Ask: har"))
        type("crime movies I haven't seen")
        assertTrue(exists("Ask: crime movies I haven't seen"))
        assertTrue(exists("Answered from your library. Sends these words to Anthropic."))
        assertTrue(exists("Search titles for these words"))
        assertEquals(0, services.ai.asks)
    }

    @Test fun `Ask's answer takes the results' place, with its filters, and a filter comes off with OK`() {
        val services = open(AiState.Own)
        type("crime movies I haven't seen")
        compose.onNode(hasText("Ask: crime movies I haven't seen")).performClick()
        compose.waitUntil(5_000) { exists("In your library", substring = true) }
        assertTrue("focus on the first title: ${focused()}", focused() == "Cold Harbour Road")
        assertTrue(exists("Remove: Genre Crime", substring = true, description = true))
        compose.onNode(hasContentDescription("Remove: Genre Crime", substring = true)).performClick()
        compose.waitForIdle()
        assertFalse(exists("Remove: Genre Crime", substring = true, description = true))
        assertEquals("taking a filter off asks no model", 1, services.ai.asks)
    }

    @Test fun `without AI Search is as it was`() {
        open(null)
        type("crime movies I haven't seen")
        assertFalse(exists("Ask: crime movies I haven't seen"))
        assertFalse(exists("Search titles for these words"))
    }

    private fun exists(text: String, substring: Boolean = false, description: Boolean = false) =
        compose.onAllNodes(if (description) hasContentDescription(text, substring = substring) else hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    private fun focused(): String {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.Text)?.firstOrNull { it.text.isNotBlank() }?.text
            ?: node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: ""
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }
}
