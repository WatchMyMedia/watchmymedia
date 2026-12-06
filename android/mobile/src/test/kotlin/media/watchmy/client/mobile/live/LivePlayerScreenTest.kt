package media.watchmy.client.mobile.live

import android.content.pm.ActivityInfo
import android.content.res.Configuration
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.lifecycle.Lifecycle
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeLiveChannels
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.mobile.player.PipAction
import media.watchmy.client.mobile.player.PipButton
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.LivePlaybackControllerFactory
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** A tablet's window, for the tests whose layout is a tablet's. */
private const val TABLET = "w800dp-h1280dp-port-xhdpi"

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-port-xxhdpi")
class LivePlayerScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val controller = RecordingLiveController()
    private var created = 0
    private val visible = mutableStateOf(true)
    private val configuration = mutableStateOf(Configuration().apply {
        screenWidthDp = 411
        screenHeightDp = 891
        smallestScreenWidthDp = 411
    })
    private val services = object : AppServices by FakeAppServices() {
        override val livePlayback = LivePlaybackControllerFactory { created++; controller }
    }
    private var latency = 0L

    @Before fun noLatency() { latency = fakeLatencyMs; fakeLatencyMs = 0 }
    @After fun restore() { fakeLatencyMs = latency }

    private val first = FakeLiveChannels[0]
    private val second = FakeLiveChannels[1]

    /** Opens the player on 2.1; with [watching], under a nav host's holder that outlives it. */
    private fun open(listings: Boolean = false, watching: LiveWatching? = null, onGuide: () -> Unit = {}) {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalConfiguration provides configuration.value, LocalLiveWatching provides watching) {
                WatchMyMediaPhoneTheme {
                    if (visible.value) LivePlayerScreen(LiveTarget(first), FakeLiveChannels, onExit = { visible.value = false }, listings = listings, onGuide = onGuide)
                }
            }
        }
        compose.waitForIdle()
    }

    private fun sideways() {
        compose.runOnIdle { configuration.value = Configuration(configuration.value).apply { screenWidthDp = 891; screenHeightDp = 411 } }
        compose.waitForIdle()
    }

    private fun tablet() {
        configuration.value = Configuration(configuration.value).apply {
            screenWidthDp = 800
            screenHeightDp = 1280
            smallestScreenWidthDp = 800
        }
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    private fun target() = controller.state.value.target?.channel

    @Test
    fun `On now picks a channel in place on one controller, without file-player controls`() {
        open(listings = true)
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.runOnIdle {
            assertEquals(second, target())
            assertEquals(2, controller.starts)
            assertEquals("One controller for the whole of Live TV", 1, created)
            assertEquals(0, controller.releases)
        }
        assertTrue(visible.value)
        compose.onNodeWithContentDescription("Pause live TV").performClick()
        compose.runOnIdle { assertEquals(PlayerStatus.Paused, controller.state.value.status) }
        compose.onNodeWithText("Go live").performClick()
        compose.runOnIdle { assertEquals(PlayerStatus.Playing, controller.state.value.status) }
        compose.onNodeWithContentDescription("Next channel").assertDoesNotExist()
        compose.onNodeWithContentDescription("Previous channel").assertDoesNotExist()
        compose.onNodeWithContentDescription("Cast").assertDoesNotExist()
        compose.onNodeWithContentDescription("Forward 10 seconds").assertDoesNotExist()
        compose.onNodeWithText("Next episode").assertDoesNotExist()
        compose.onNodeWithText("Download").assertDoesNotExist()
    }

    @Test
    fun `upright, On now and Guide switch under the picture, and On now leads with Last channel`() {
        open(listings = true)
        compose.onNodeWithText("Guide").assertExists()
        compose.onNodeWithText("Quality", substring = true).assertExists()
        compose.onNodeWithContentDescription("Last channel", substring = true).assertDoesNotExist()

        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        val last = compose.onNodeWithContentDescription("Last channel, ${first.number} ${first.name}")
        val row = compose.onNodeWithContentDescription("Watch ${first.number} ${first.name}", substring = true)
        assertTrue("Last channel comes before the channels", last.fetchSemanticsNode().boundsInRoot.top < row.fetchSemanticsNode().boundsInRoot.top)
        compose.onNodeWithContentDescription("Watching ${second.number} ${second.name}", substring = true).assertExists()

        last.performClick()
        compose.runOnIdle {
            assertEquals(first, target())
            assertEquals(1, created)
        }
        // The channel just left is Last channel now.
        compose.onNodeWithContentDescription("Last channel, ${second.number} ${second.name}").assertExists()

        compose.onNodeWithText("Guide").performClick()
        compose.onNodeWithText("Go to channel").assertExists()
        compose.onNodeWithContentDescription("Last channel", substring = true).assertDoesNotExist()
    }

    @Test
    fun `Back upright leaves the player, and the channel stops and lets go of its tuner`() {
        open()
        compose.onNodeWithContentDescription("Back").performClick()
        compose.runOnIdle {
            assertFalse(visible.value)
            assertTrue(controller.stops > 0)
            assertEquals(1, controller.releases)
        }
    }

    @Test
    fun `Full screen turns the phone, and Back turns it upright still playing`() {
        open()
        compose.onNodeWithContentDescription("Full screen").performClick()
        compose.runOnIdle { assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation) }
        sideways()
        back()
        compose.runOnIdle {
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, compose.activity.requestedOrientation)
            assertTrue(visible.value)
            assertEquals(1, controller.starts)
            assertEquals(0, controller.stops)
        }
    }

    @Test
    fun `on its side Back closes On now first, then goes upright, and leaves where the window can't turn`() {
        open(listings = true)
        sideways()
        compose.onNodeWithText("On now").performClick()
        compose.onNodeWithContentDescription("Close On now").assertExists()
        compose.onNodeWithText("Full guide").assertExists()
        back()
        compose.onNodeWithContentDescription("Close On now").assertDoesNotExist()
        compose.runOnIdle { assertTrue(compose.activity.requestedOrientation != ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT) }
        back()
        compose.runOnIdle {
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, compose.activity.requestedOrientation)
            assertTrue(visible.value)
            assertEquals(0, controller.stops)
        }
        // Still on its side (a split screen): Back leaves.
        back()
        compose.runOnIdle {
            assertFalse(visible.value)
            assertEquals(1, controller.releases)
        }
    }

    @Test
    fun `on its side the bottom row has On now, Guide, Last channel and Quality, and On now picks in place`() {
        open(listings = true)
        sideways()
        compose.onNodeWithText("Guide").assertExists()
        compose.onNodeWithText("Quality", substring = true).assertExists()
        compose.onNodeWithText("On now").performClick()
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.onNodeWithContentDescription("Close On now").assertDoesNotExist()
        compose.runOnIdle { assertEquals(second, target()) }
        compose.onNodeWithText("Last channel ${first.number}").performClick()
        compose.runOnIdle {
            assertEquals(first, target())
            assertEquals(3, controller.starts)
            assertEquals(1, created)
        }
    }

    @Test
    fun `on its side the guide shrinks the picture, and the picture or Back goes back to it full`() {
        open(listings = true)
        sideways()
        compose.onNodeWithText("Guide").performClick()
        compose.onNodeWithContentDescription("Close the guide").assertExists()
        compose.onNodeWithText("Go to channel").assertExists()
        compose.onNodeWithContentDescription("Playing: ${first.number} ${first.name}. Full screen").performClick()
        compose.onNodeWithContentDescription("Close the guide").assertDoesNotExist()
        compose.onNodeWithText("Guide").performClick()
        back()
        compose.onNodeWithContentDescription("Close the guide").assertDoesNotExist()
        compose.runOnIdle {
            assertTrue(compose.activity.requestedOrientation != ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT)
            assertEquals(1, controller.starts)
        }
    }

    @Test
    @Config(qualifiers = TABLET)
    fun `tablet rotation follows the device without a forced full screen orientation`() {
        tablet()
        val original = compose.activity.requestedOrientation
        open()
        compose.onNodeWithContentDescription("Full screen").assertDoesNotExist()
        compose.runOnIdle { assertEquals(original, compose.activity.requestedOrientation) }
    }

    @Test
    @Config(qualifiers = TABLET)
    fun `tablet full screen has On now, Guide, Last channel and Quality, and Quality leaves On now`() {
        tablet()
        var guide = 0
        open(listings = true, onGuide = { guide++ })
        compose.onNodeWithText("On now").performClick()
        compose.onNodeWithText("Full guide").assertDoesNotExist()
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.runOnIdle { assertEquals(second, target()) }
        compose.onNodeWithText("Last channel ${first.number}").assertExists()
        compose.onNodeWithText("On now").performClick()
        // The panel's Last channel entry, beside the bottom row's Last channel button.
        val last = compose.onNode(hasContentDescription("Last channel, ${first.number} ${first.name}") and hasText("${first.number} ${first.name}"))
        val row = compose.onNodeWithContentDescription("Watch ${first.number} ${first.name}", substring = true)
        assertTrue(last.fetchSemanticsNode().boundsInRoot.top < row.fetchSemanticsNode().boundsInRoot.top)
        // Quality is in the bottom row, not in On now.
        compose.onNodeWithContentDescription("Close On now").performClick()
        compose.onNodeWithText("Quality", substring = true).performClick()
        compose.onNodeWithContentDescription("Close On now").assertDoesNotExist()
        compose.onNodeWithText("Close").performClick()
        compose.onNodeWithText("Guide").performClick()
        compose.runOnIdle {
            assertEquals(1, guide)
            assertEquals(0, controller.stops)
        }
    }

    @Test
    @Config(qualifiers = TABLET)
    fun `tablet Back goes back to the guide with the channel still playing`() {
        tablet()
        val watching = LiveWatching({ created++; controller })
        open(watching = watching)
        back()
        compose.runOnIdle {
            assertFalse(visible.value)
            assertEquals(0, controller.stops)
            assertEquals(0, controller.releases)
            assertSame(controller, watching.current.value)
            assertEquals(PlayerStatus.Playing, controller.state.value.status)
        }
    }

    @Test
    fun `a change shows Still showing and Stay on the old picture, and Back stays`() {
        open(listings = true)
        controller.tuneSlowly = true
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.onNodeWithText("Still showing ${first.number} ${first.name}").assertExists()
        compose.onNodeWithText("Stay on ${first.number}").assertExists()
        compose.onNodeWithText("Tuning ${second.number}…").assertExists()
        compose.onNodeWithContentDescription("Back, and stay on ${first.number}").assertExists()
        compose.onNodeWithContentDescription("Tuning ${second.number} ${second.name}", substring = true).assertExists()
        // During the change Last channel is the channel being left.
        compose.onNodeWithContentDescription("Last channel, ${first.number} ${first.name}").assertExists()
        back()
        compose.runOnIdle {
            assertTrue(visible.value)
            assertEquals(1, controller.stays)
            assertEquals(first, target())
            assertEquals(0, controller.releases)
        }
        compose.onNodeWithText("Still showing", substring = true).assertDoesNotExist()
    }

    @Test
    fun `Stay on keeps the channel on its side too, and a change that tunes plays`() {
        open(listings = true)
        sideways()
        controller.tuneSlowly = true
        compose.onNodeWithText("On now").performClick()
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.onNodeWithText("Stay on ${first.number}").performClick()
        compose.runOnIdle {
            assertEquals(1, controller.stays)
            assertEquals(first, target())
        }
        compose.onNodeWithText("On now").performClick()
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.runOnIdle { controller.tuned() }
        compose.onNodeWithText("Still showing", substring = true).assertDoesNotExist()
        compose.onNodeWithText("Last channel ${first.number}").assertExists()
    }

    @Test
    fun `a change that fails offers the channel left first, then On now and trying again`() {
        open(listings = true)
        controller.tuneSlowly = true
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.runOnIdle { controller.failChange() }
        compose.onNodeWithText("Can’t play ${second.number} ${second.name}").assertExists()
        compose.onNodeWithText("All tuners are in use.").assertExists()
        // The switch's On now and the sheet's.
        compose.onAllNodesWithText("On now").assertCountEquals(2)
        compose.onNodeWithText("Try ${second.number} again").performClick()
        compose.runOnIdle {
            assertEquals(1, controller.retries)
            assertEquals(second, target())
        }
        compose.runOnIdle { controller.failChange() }
        compose.onNodeWithText("Back to ${first.number} ${first.name}").performClick()
        compose.runOnIdle {
            assertEquals(1, controller.stays)
            assertEquals(first, target())
            assertEquals(PlayerStatus.Playing, controller.state.value.status)
        }
        compose.onNodeWithText("Can’t play", substring = true).assertDoesNotExist()
    }

    @Test
    fun `backgrounding releases the tuner and returning requires an explicit retry`() {
        open()
        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        assertTrue(controller.stops > 0)
        assertEquals(PlayerStatus.Ended, controller.state.value.status)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitForIdle()
        assertEquals("Returning does not restart the tuner", 1, controller.starts)
        compose.onNodeWithText("Go live").assertDoesNotExist()
        compose.onNodeWithText("Try again").performClick()
        compose.runOnIdle { assertEquals(2, controller.starts) }
    }

    @Test
    fun `the takeover warning is announced, offers Don't record it to its setter, and OK hides it`() {
        open()
        compose.runOnIdle {
            val session = controller.state.value.session!!
            controller.state.value = controller.state.value.copy(session = session.copy(takeoverAtMs = System.currentTimeMillis() + 120_000, takeoverRecordingId = "r1", takeoverCanCancel = true))
        }
        val warning = hasText("a recording needs this tuner. Watching stops then.", substring = true)
        compose.onNode(warning).assertExists()
        compose.onNode(SemanticsMatcher.keyIsDefined(SemanticsProperties.LiveRegion) and hasAnyDescendant(warning)).assertExists()
        compose.onNodeWithText("Don’t record it").assertExists()
        compose.onNodeWithText("OK").performClick()
        compose.onNode(warning).assertDoesNotExist()
    }

    @Test
    fun `someone who didn't set the recording sees the warning without Don't record it`() {
        open()
        compose.runOnIdle {
            val session = controller.state.value.session!!
            controller.state.value = controller.state.value.copy(session = session.copy(takeoverAtMs = System.currentTimeMillis() + 120_000, takeoverRecordingId = "r1"))
        }
        compose.onNodeWithText("a recording needs this tuner", substring = true).assertExists()
        compose.onNodeWithText("Don’t record it").assertDoesNotExist()
    }

    @OptIn(ExperimentalTestApi::class)
    @Test
    fun `a keyboard's Space pauses, and Page Up opens On now without changing channel`() {
        open(listings = true)
        compose.onRoot().performKeyInput { pressKey(Key.Spacebar) }
        compose.runOnIdle { assertEquals(PlayerStatus.Paused, controller.state.value.status) }
        compose.onRoot().performKeyInput { pressKey(Key.Spacebar) }
        sideways()
        compose.onRoot().performKeyInput { pressKey(Key.PageUp) }
        compose.onNodeWithContentDescription("Close On now").assertExists()
        compose.runOnIdle {
            assertEquals(first, target())
            assertEquals(1, controller.starts)
        }
    }

    @Test
    fun `sideways the controls hide 3 s after they show, and stay up in portrait`() {
        open()
        compose.mainClock.advanceTimeBy(3_500)
        compose.onNodeWithContentDescription("Pause live TV").assertExists()

        sideways()
        compose.onNodeWithContentDescription("Pause live TV").assertExists()
        compose.mainClock.advanceTimeBy(3_500)
        compose.onNodeWithContentDescription("Pause live TV").assertDoesNotExist()
    }

    @Test
    fun `in picture in picture the window shows the channel's tag and none of the controls`() {
        open()
        compose.runOnUiThread { compose.activity.onPictureInPictureModeChanged(true, Configuration(compose.activity.resources.configuration)) }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("Pause live TV").assertDoesNotExist()
        compose.onNodeWithContentDescription("Back").assertDoesNotExist()
        compose.onNodeWithText(first.number).assertExists()

        compose.runOnUiThread { compose.activity.onPictureInPictureModeChanged(false, Configuration(compose.activity.resources.configuration)) }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("Pause live TV").assertExists()
    }

    @Test
    fun `the picture-in-picture window plays and pauses, and has no channel buttons`() {
        assertEquals(listOf(PipButton(PipAction.PlayPause, "Pause")), livePipButtons(playing = true))
        assertEquals(listOf(PipButton(PipAction.PlayPause, "Play")), livePipButtons(playing = false))
    }
}
