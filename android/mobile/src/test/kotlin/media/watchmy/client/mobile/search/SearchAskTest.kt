package media.watchmy.client.mobile.search

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextReplacement
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiState
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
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
 * Ask on a phone's Search, on the fakes: offered over the results for words
 * that read as a question, sent only by Ask, answered with the filters it
 * was read as, which come off one at a time without asking again.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class SearchAskTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    private fun show(services: FakeAppServices) {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                WatchMyMediaPhoneTheme { SearchScreen(onOpenShow = {}, onOpenMovie = {}, onPlay = {}, onNavigate = {}) }
            }
        }
        compose.waitForIdle()
    }

    private fun type(words: String) {
        compose.onAllNodes(hasSetTextAction()).onFirst().performTextReplacement(words)
        ShadowLooper.idleMainLooper(1, TimeUnit.SECONDS)
        compose.waitForIdle()
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    @Test fun `a question offers Ask, and typing sends nothing`() {
        val services = FakeAppServices(ai = AiState.Own)
        show(services)
        type("har")
        assertFalse(exists("Ask: har"))
        type("crime movies I haven't seen")
        assertTrue(exists("Ask: crime movies I haven't seen"))
        assertTrue(exists("From your library. Sends these words to Anthropic."))
        assertEquals(0, services.ai.asks)
    }

    @Test fun `Ask answers in the results' place, and a filter comes off without asking again`() {
        val services = FakeAppServices(ai = AiState.Own)
        show(services)
        type("crime movies I haven't seen")
        compose.onNode(hasText("Ask: crime movies I haven't seen")).performClick()
        compose.waitUntil(5_000) { exists("Cold Harbour Road") }
        compose.onAllNodes(hasContentDescription("Genre Crime", substring = true)).onFirst().performClick()
        compose.waitForIdle()
        assertEquals(1, services.ai.asks)
        assertFalse(compose.onAllNodes(hasContentDescription("Genre Crime", substring = true)).fetchSemanticsNodes().isNotEmpty())
    }

    @Test fun `without AI Search is as it was`() {
        show(FakeAppServices())
        type("crime movies I haven't seen")
        assertFalse(exists("Ask: crime movies I haven't seen"))
    }
}
