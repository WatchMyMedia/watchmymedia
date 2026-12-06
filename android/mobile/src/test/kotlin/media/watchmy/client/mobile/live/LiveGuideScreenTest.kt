package media.watchmy.client.mobile.live

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import kotlinx.coroutines.runBlocking
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.LiveCapabilities
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.presentation.live.LiveChannelsViewModel
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class LiveGuideScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val services = FakeAppServices()
    private var latency = 0L

    @Before fun noLatency() { latency = fakeLatencyMs; fakeLatencyMs = 0 }
    @After fun restore() { fakeLatencyMs = latency }

    private fun open(
        guideLevel: Boolean = true,
        onWatch: (LiveChannel) -> Unit = {},
        watching: LiveWatching? = null,
        onFullScreen: (LiveChannel) -> Unit = onWatch,
    ) {
        val channels = runBlocking { services.live.channels() }
        val state = LiveChannelsViewModel.State(
            supported = true, guideLevel = guideLevel, capabilities = LiveCapabilities(true, true, true, guide = true),
            channels = channels, selectedId = "live-4-1",
        )
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalLiveWatching provides watching) {
                WatchMyMediaPhoneTheme { LiveChannelsScreen(state, "Sam", {}, {}, onWatch, {}, {}, onFullScreen = onFullScreen) }
            }
        }
        compose.waitForIdle()
    }

    @Test fun `the guide selects what is on the channel watched last and its details watch it`() {
        var watched: LiveChannel? = null
        open(onWatch = { watched = it })
        compose.onNodeWithContentDescription("Selected programme").assertExists()
        compose.onNodeWithText("Today").assertExists()
        compose.onNodeWithText("Tomorrow").assertExists()
        compose.onNode(hasText("Details") and hasClickAction()).performClick()
        compose.onNodeWithContentDescription("Close details").assertExists()
        compose.onAllNodesWithText("Watch 4.1").onLast().performClick()
        assertEquals("live-4-1", watched?.id)
    }

    @Test fun `a channel the feed doesn't list still plays and stale listings say so`() {
        services.live.stale = true
        var watched: LiveChannel? = null
        open(onWatch = { watched = it })
        compose.onNodeWithText("Listings last updated", substring = true).assertExists()
        compose.onNodeWithContentDescription("Watch 4.3, no listings").performClick()
        assertEquals("live-4-3", watched?.id)
    }

    @Test fun `without the listings level the channel-only list stays as it was`() {
        open(guideLevel = false)
        compose.onAllNodesWithText("No listings available").onLast().assertExists()
        compose.onNodeWithText("Details").assertDoesNotExist()
        compose.onNodeWithContentDescription("Selected programme").assertDoesNotExist()
    }

    /** Live TV's holder with [id] playing, as the full picture leaves it when Back returns to the guide. */
    private fun playing(id: String): Pair<LiveWatching, RecordingLiveController> {
        val controller = RecordingLiveController()
        val watching = LiveWatching({ controller })
        watching.watch(runBlocking { services.live.channels() }.first { it.id == id })
        return watching to controller
    }

    @Test
    @Config(qualifiers = "w1280dp-h800dp-land-xhdpi")
    fun `on a tablet the panel leads with the channel on, and a programme on another channel offers Watch`() {
        val (watching, controller) = playing("live-2-1")
        var full: LiveChannel? = null
        var watched: LiveChannel? = null
        open(watching = watching, onWatch = { watched = it }, onFullScreen = { full = it })
        compose.onNodeWithContentDescription("Playing: 2.1 HRBR-HD", substring = true).assertExists()
        compose.onNodeWithText("2.1 HRBR-HD · ", substring = true).assertExists()
        compose.onNodeWithContentDescription("Pause live TV").performClick()
        compose.runOnIdle { assertEquals(PlayerStatus.Paused, controller.state.value.status) }
        // The selected programme is on 4.1, which isn't the channel on: Watch 4.1, not Full screen.
        compose.onAllNodes(hasText("Full screen") and hasClickAction()).assertCountEquals(0)
        compose.onAllNodesWithText("Watch 4.1").onFirst().performClick()
        assertEquals("live-4-1", watched?.id)
        compose.onNodeWithContentDescription("Full screen").performClick()
        assertEquals("live-2-1", full?.id)
        // Nothing here tunes: the guide draws the controller the full picture left.
        assertEquals(1, controller.starts)
    }

    @Test
    @Config(qualifiers = "w1280dp-h800dp-land-xhdpi")
    fun `on a tablet the programme being watched offers Full screen in place of Watch`() {
        val (watching, _) = playing("live-4-1")
        var full: LiveChannel? = null
        open(watching = watching, onFullScreen = { full = it })
        compose.onAllNodesWithText("Watch 4.1").assertCountEquals(0)
        compose.onNode(hasText("Full screen") and hasClickAction()).performClick()
        assertEquals("live-4-1", full?.id)
    }

    @Test
    @Config(qualifiers = "w1280dp-h800dp-land-xhdpi")
    fun `on a tablet with nothing on the panel has no picture`() {
        open(watching = LiveWatching({ RecordingLiveController() }))
        compose.onNodeWithContentDescription("Playing:", substring = true).assertDoesNotExist()
        compose.onAllNodesWithText("Watch 4.1").onFirst().assertExists()
    }
}
