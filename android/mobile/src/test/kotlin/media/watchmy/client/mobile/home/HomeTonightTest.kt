package media.watchmy.client.mobile.home

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiState
import media.watchmy.client.model.TONIGHT_NOT_NOW
import media.watchmy.client.model.TONIGHT_TURN_ON
import media.watchmy.client.model.TonightState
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

/**
 * Tonight on a phone's Home, on the fakes: the offer with Turn on Tonight
 * and Not now, then the picks, each with its reason, and Worth asking for;
 * yesterday's picks say why today's are missing. Without AI, Home is as it
 * was.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class HomeTonightTest {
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
                WatchMyMediaPhoneTheme { HomeScreen(onPlay = {}, onOpenShow = {}, onOpenMovie = {}, onNavigate = {}) }
            }
        }
        compose.waitForIdle()
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    private fun scrollTo(text: String, substring: Boolean = false) {
        compose.onAllNodes(hasScrollToNodeAction()).onFirst().performScrollToNode(hasText(text, substring = substring))
        compose.waitForIdle()
    }

    @Test fun `the offer turns Tonight on, and Home shows the picks with their reasons`() {
        val services = FakeAppServices(ai = AiState.Own)
        show(services)
        scrollTo(TONIGHT_TURN_ON)
        assertTrue(exists("Get picks for tonight, with a reason for each"))
        compose.onNode(hasText(TONIGHT_TURN_ON)).performClick()
        compose.waitForIdle()
        assertEquals(TonightState.On, services.ai.tonightNow()!!.state)
        val first = services.ai.tonightNow()!!.picks.first()
        scrollTo(first.reason!!)
        assertTrue(exists(first.reason!!))
        assertTrue(exists("Picked by AI from", substring = true))
        scrollTo("Worth asking for")
        assertTrue(exists("The Lamplighter"))
    }

    @Test fun `Not now puts the offer away for good`() {
        val services = FakeAppServices(ai = AiState.Own)
        show(services)
        scrollTo(TONIGHT_NOT_NOW)
        compose.onNode(hasText(TONIGHT_NOT_NOW)).performClick()
        compose.waitForIdle()
        assertEquals(TonightState.Off, services.ai.tonightNow()!!.state)
        assertFalse(exists(TONIGHT_TURN_ON))
    }

    @Test fun `stale picks say today's couldn't be made`() {
        val services = FakeAppServices(ai = AiState.Own)
        runBlocking { services.ai.setTonight(true) }
        services.ai.tonightStale = true
        show(services)
        scrollTo("today’s couldn’t be made", substring = true)
        assertTrue(exists("yesterday’s picks · today’s couldn’t be made", substring = true))
    }

    @Test fun `without AI there is no Tonight`() {
        show(FakeAppServices())
        assertFalse(exists(TONIGHT_TURN_ON))
        assertFalse(exists("Picked by AI from", substring = true))
    }
}
