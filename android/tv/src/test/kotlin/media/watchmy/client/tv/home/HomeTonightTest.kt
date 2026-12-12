package media.watchmy.client.tv.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiState
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.TONIGHT_EYEBROW
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.quietTvFakes
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.ui.LocalAppServices
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Tonight on the TV's Home, on the fakes: with Tonight on, a row after
 * Continue watching whose line says when the picks are for, and the focused
 * pick's words are why it was picked. The offer to turn it on is the TV
 * Settings' switch, not a row on Home.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HomeTonightTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var latency = 0L

    @Before fun fast() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restore() {
        fakeLatencyMs = latency
    }

    private fun show(services: FakeAppServices) {
        val home: HomeData = runBlocking { services.library.arrangedHome() }
        val actions = TvRowActions({}, {}, {}, { _, _, _ -> }, {}, null, {}, onHideContinue = {})
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                TvTheme { ArrangedHomeContent(home, services.library, rememberFocusMemory(), actions, emptyList(), {}, liveListings = false, onLiveGuide = {}, onEditRows = {}) }
            }
        }
        compose.waitForIdle()
    }

    @Test fun `Tonight's picks are a row, each with the reason it was picked`() {
        val services = quietTvFakes(several = false, ai = AiState.Own)
        runBlocking { services.ai.setTonight(true) }
        show(services)
        assertTrue("its name is the next row's", exists("Tonight", substring = true))
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        assertTrue(exists(TONIGHT_EYEBROW))
        assertTrue("the first pick's reason", exists(services.ai.tonightNow()!!.picks.first().reason!!))
        assertTrue(exists("from what you could watch and what you finished", substring = true))
    }

    @Test fun `the offer isn't a row on the TV`() {
        val services = quietTvFakes(several = false, ai = AiState.Own)
        show(services)
        assertFalse(exists("not turned on", substring = true))
        assertFalse(exists("Get picks for tonight", substring = true))
        assertFalse(exists(TONIGHT_EYEBROW))
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring, ignoreCase = true), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
}
