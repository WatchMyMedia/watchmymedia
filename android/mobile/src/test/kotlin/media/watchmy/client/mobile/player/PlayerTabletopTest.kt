package media.watchmy.client.mobile.player

import android.content.pm.ActivityInfo
import androidx.activity.ComponentActivity
import androidx.compose.material3.adaptive.HingeInfo
import androidx.compose.material3.adaptive.Posture
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlaybackControllerFactory
import media.watchmy.client.ui.ProvideAppServices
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

/**
 * The file player on a book-style foldable's inner screen held sideways, at
 * 1 px a dp: half open on a table, the picture stands on the upper half and
 * the controls lie on the lower; laid flat, it is the tablet's player, and
 * nothing is lost either way.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w820dp-h791dp-land-mdpi")
class PlayerTabletopTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L
    private var created = 0
    private var player: PlaybackController? = null
    private val tabletop = Posture(isTabletop = true, hingeList = listOf(HingeInfo(Rect(0f, 395f, 820f, 395f), isFlat = false, isVertical = false, isSeparating = true, isOccluding = false)))
    private val flat = Posture(hingeList = listOf(HingeInfo(Rect(0f, 395f, 820f, 395f), isFlat = true, isVertical = false, isSeparating = false, isOccluding = false)))
    private val posture = mutableStateOf(tabletop)

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    /** Harbor Lights S03 E07 at 10:00, playing ([fileId] is the fakes' season's copy of it). */
    private fun play(fileId: Long = 9101) {
        val services = FakeAppServices()
        val counted = object : AppServices by services {
            override val playback = object : PlaybackControllerFactory by services.playback {
                override fun create(): PlaybackController = services.playback.create().also { created++; player = it }

                override fun createOn(serverId: String?): PlaybackController = create()
            }
        }
        compose.setContent {
            ProvideAppServices(counted) {
                CompositionLocalProvider(LocalPosture provides posture.value) {
                    WatchMyMediaPhoneTheme { PlayerScreen(PlayRequest(fileId, startMs = 600_000, title = "Harbor Lights", subtitle = "S03 E07 · The Long Dark"), onExit = {}) }
                }
            }
        }
        compose.waitUntil(5_000) { player != null }
        compose.runOnIdle { player!!.play() }
        compose.waitForIdle()
    }

    private fun exists(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty()
    private fun named(description: String) = compose.onAllNodes(hasContentDescription(description)).fetchSemanticsNodes().isNotEmpty()

    private fun fold(to: Posture) {
        compose.runOnIdle { posture.value = to }
        // The new posture is composed on the next idle; only then does the hold start.
        compose.waitForIdle()
        // A fold that goes away is held a moment before the layout follows.
        compose.mainClock.advanceTimeBy(FOLD_SETTLE_MS + 100)
        compose.waitForIdle()
    }

    @Test
    fun `half open on a table, the controls lie below the fold and stay, and the screen isn't turned`() {
        play(fileId = 19337)
        assertTrue(named("Use the whole screen"))
        assertTrue(named("Close the player"))
        compose.onNodeWithText("Episodes").assertIsSelected()
        // The picture carries none of the controls laid over it when flat.
        assertFalse(named("Lock rotation"))
        compose.waitUntil(5_000) { exists("Now playing") }
        compose.mainClock.advanceTimeBy(ControlsState.HIDE_DELAY_MS * 3)
        compose.waitForIdle()
        assertTrue("The controls below the fold cover nothing, so they stay", named("Use the whole screen"))
        assertNotEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation)
    }

    @Test
    fun `laid flat, the tab below the fold opens beside the picture, on the same play, and folding takes it back`() {
        play()
        compose.onNodeWithText("Audio & subtitles").performClick()
        compose.waitForIdle()
        assertTrue(exists("AUDIO"))
        val before = compose.runOnIdle { player!!.progress.value.positionMs }

        fold(flat)
        assertTrue("Audio & subtitles is the panel beside the picture", named("Close Audio, subtitles and quality"))
        assertFalse(named("Use the whole screen"))

        fold(tabletop)
        compose.onNodeWithText("Audio & subtitles").assertIsSelected()
        assertFalse(named("Close Audio, subtitles and quality"))
        compose.runOnIdle {
            assertEquals("One play throughout", 1, created)
            assertTrue(player!!.progress.value.positionMs >= before)
        }
    }

    @Test
    fun `Use the whole screen is the flat player until Back, and laying it flat starts over`() {
        play()
        compose.onNodeWithContentDescription("Use the whole screen").performClick()
        compose.waitForIdle()
        assertFalse(named("Use the whole screen"))
        assertTrue(named("Back"))
        assertFalse("nothing is pinned while the fold is half open", named("Lock rotation"))
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertTrue("Back from the whole screen goes back to the tabletop", named("Use the whole screen"))

        compose.onNodeWithContentDescription("Use the whole screen").performClick()
        fold(flat)
        fold(tabletop)
        assertTrue(named("Use the whole screen"))
        compose.runOnIdle { assertEquals(1, created) }
    }
}
