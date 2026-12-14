package media.watchmy.client.mobile.live

import android.content.pm.ActivityInfo
import androidx.activity.ComponentActivity
import androidx.compose.material3.adaptive.HingeInfo
import androidx.compose.material3.adaptive.Posture
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeLiveChannels
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.mobile.player.FOLD_SETTLE_MS
import media.watchmy.client.mobile.player.LocalPosture
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.LivePlaybackControllerFactory
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WatchMyMediaPhoneTheme
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** Two halves of a screen [width] wide, folded across at [at], half open or [flat]. */
private fun folded(width: Float, at: Float, flat: Boolean = false) = Posture(
    isTabletop = !flat,
    hingeList = listOf(HingeInfo(Rect(0f, at, width, at), isFlat = flat, isVertical = false, isSeparating = !flat, isOccluding = false)),
)

/**
 * Live TV on a flip phone set down half open (1 px a dp): the picture on the
 * half standing up, the channel and On now on the half lying flat, and a
 * fold half open is never turned to landscape.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h1006dp-port-mdpi")
class LiveTabletopTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val controller = RecordingLiveController()
    private var created = 0
    private val visible = mutableStateOf(true)
    private val posture = mutableStateOf(folded(412f, 503f))
    private val services = object : AppServices by FakeAppServices() {
        override val livePlayback = LivePlaybackControllerFactory { created++; controller }
    }
    private var latency = 0L

    @Before fun noLatency() { latency = fakeLatencyMs; fakeLatencyMs = 0 }
    @After fun restore() { fakeLatencyMs = latency }

    private val first = FakeLiveChannels[0]
    private val second = FakeLiveChannels[1]

    private fun open(listings: Boolean = true) {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalPosture provides posture.value) {
                WatchMyMediaPhoneTheme {
                    if (visible.value) LivePlayerScreen(LiveTarget(first), FakeLiveChannels, onExit = { visible.value = false }, listings = listings)
                }
            }
        }
        compose.waitForIdle()
    }

    private fun fold(to: Posture) {
        compose.runOnIdle { posture.value = to }
        // The new posture is composed on the next idle; only then does the hold start.
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(FOLD_SETTLE_MS + 100)
        compose.waitForIdle()
    }

    private fun named(description: String) = compose.onAllNodes(hasContentDescription(description)).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun `half open, On now lies under the picture and picks a channel in place`() {
        open()
        assertTrue(named("Use the whole screen"))
        assertTrue(named("Pause live TV"))
        compose.onNodeWithText("Guide").assertExists()
        // On now and Guide take the row; Quality is an icon that says its setting.
        compose.onNodeWithContentDescription("Quality · ", substring = true).assertExists()
        compose.onNodeWithText("Quality", substring = true).assertDoesNotExist()
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.runOnIdle {
            assertEquals(second, controller.state.value.target?.channel)
            assertEquals(1, created)
        }
        compose.onNodeWithContentDescription("Pause live TV").performClick()
        compose.runOnIdle { assertEquals(PlayerStatus.Paused, controller.state.value.status) }
        compose.runOnIdle { assertNotEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation) }
    }

    @Test
    fun `Full screen asked for before the fold gives way once it is half open`() {
        posture.value = Posture()
        open()
        val original = compose.activity.requestedOrientation
        compose.onNodeWithContentDescription("Full screen").performClick()
        compose.runOnIdle { assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation) }
        fold(folded(412f, 503f))
        compose.runOnIdle { assertEquals(original, compose.activity.requestedOrientation) }
        assertTrue(named("Use the whole screen"))
    }

    @Test
    fun `Use the whole screen shows the full picture without turning, and Back folds it again`() {
        open()
        compose.onNodeWithContentDescription("Use the whole screen").performClick()
        compose.waitForIdle()
        assertFalse(named("Use the whole screen"))
        compose.onNodeWithText("On now").assertExists()
        compose.runOnIdle { assertNotEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation) }
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertTrue(named("Use the whole screen"))
        assertTrue(visible.value)
        compose.runOnIdle { assertEquals(0, controller.stops) }
    }

    @Test
    fun `a failed change says so below the fold, with the way back`() {
        controller.tuneSlowly = true
        open()
        compose.onNodeWithContentDescription("Watch ${second.number} ${second.name}", substring = true).performClick()
        compose.onNodeWithText("Stay on ${first.number}").assertExists()
        compose.runOnIdle { controller.failChange() }
        compose.waitForIdle()
        compose.onNodeWithText("Can’t play ${second.number} ${second.name}").assertExists()
        compose.onNodeWithText("Back to ${first.number} ${first.name}").performClick()
        compose.runOnIdle {
            assertEquals(1, controller.stays)
            assertEquals(first, controller.state.value.target?.channel)
        }
    }
}

/** Live TV on a book-style foldable's inner screen held sideways: laid flat, what was open below the fold stays open. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w820dp-h791dp-land-mdpi")
class LiveTabletopBookTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val controller = RecordingLiveController()
    private val posture = mutableStateOf(folded(820f, 395f))
    private val services = object : AppServices by FakeAppServices() {
        override val livePlayback = LivePlaybackControllerFactory { controller }
    }
    private var latency = 0L

    @Before fun noLatency() { latency = fakeLatencyMs; fakeLatencyMs = 0 }
    @After fun restore() { fakeLatencyMs = latency }

    private fun open() {
        compose.setContent {
            CompositionLocalProvider(LocalAppServices provides services, LocalPosture provides posture.value) {
                WatchMyMediaPhoneTheme { LivePlayerScreen(LiveTarget(FakeLiveChannels[0]), FakeLiveChannels, onExit = {}, listings = true) }
            }
        }
        compose.waitForIdle()
    }

    private fun fold(to: Posture) {
        compose.runOnIdle { posture.value = to }
        // The new posture is composed on the next idle; only then does the hold start.
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(FOLD_SETTLE_MS + 100)
        compose.waitForIdle()
    }

    private fun named(description: String) = compose.onAllNodes(hasContentDescription(description)).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun `On now open below the fold is the panel beside the full picture`() {
        open()
        assertTrue(named("Picture in picture") || named("Use the whole screen"))
        compose.onNodeWithText("Quality", substring = true).assertExists()
        fold(folded(820f, 395f, flat = true))
        assertTrue(named("Close On now"))
        fold(folded(820f, 395f))
        assertFalse(named("Close On now"))
        compose.onNodeWithText("On now").assertExists()
    }

    @Test
    fun `the guide open below the fold stays open in the player, rather than leaving for the guide page`() {
        open()
        compose.onNodeWithText("Guide").performClick()
        compose.waitForIdle()
        // Below the fold the guide is its rows, without the tools that need the guide's full height.
        val second = FakeLiveChannels[1]
        assertTrue(compose.onAllNodes(hasContentDescription("Watch ${second.number} ${second.name}", substring = true)).fetchSemanticsNodes().isNotEmpty())
        assertFalse(named("Guide tools"))
        fold(folded(820f, 395f, flat = true))
        assertTrue(named("Close the guide"))
    }
}
