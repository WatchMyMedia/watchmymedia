package media.watchmy.client.mobile.detail

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiState
import media.watchmy.client.model.ShowArrival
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

/** Recap on a phone's show page, on the fakes: beside Resume, made once, a failure drawn in place. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class ShowPageRecapTest {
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
        services.ai.modelMs = 0
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services) {
                WatchMyMediaPhoneTheme { ShowPageScreen(showId = 100, arrival = ShowArrival.Show, onPlay = {}, onBack = {}) }
            }
        }
        compose.waitForIdle()
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    @Test fun `Recap opens the story so far once, and says when it was last watched`() {
        val services = FakeAppServices(ai = AiState.Own)
        show(services)
        assertTrue(exists("You last watched 3 weeks ago"))
        compose.onNode(hasText("Recap") and hasClickAction()).performScrollTo().performClick()
        compose.waitUntil(5_000) { exists("The harbour closed in the first storm", substring = true) }
        assertTrue(exists("The story so far"))
        assertEquals(1, services.ai.recapsMade)
    }

    @Test fun `a recap that couldn't be made says why, and Try again makes it`() {
        val services = FakeAppServices(ai = AiState.Server)
        services.ai.recapFailure = AiFailure("provider", own = false, providerName = "Anthropic")
        show(services)
        compose.onNode(hasText("Recap") and hasClickAction()).performScrollTo().performClick()
        compose.waitUntil(5_000) { exists("Couldn’t make the recap") }
        services.ai.recapFailure = null
        compose.onNode(hasText("Try again") and hasClickAction()).performScrollTo().performClick()
        compose.waitUntil(5_000) { exists("The harbour closed in the first storm", substring = true) }
    }

    @Test fun `without AI there is no Recap`() {
        show(FakeAppServices())
        assertFalse(exists("Recap"))
    }
}
