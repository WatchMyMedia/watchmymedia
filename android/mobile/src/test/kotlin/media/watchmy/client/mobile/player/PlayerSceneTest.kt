package media.watchmy.client.mobile.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AI_SLOW_AFTER_MS
import media.watchmy.client.model.AI_STILL_WORKING
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiState
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlaybackControllerFactory
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.ui.ProvideAppServices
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
 * Questions about the scene in a phone's player, on the fakes: the row is
 * at the top whenever the controls show; asking pauses and the answer rises
 * from the bottom with Resume; Resume plays on, and is in reach while the
 * answer is awaited. Without AI the player is as it was.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w891dp-h411dp-land-xxhdpi")
class PlayerSceneTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private var latency = 0L
    private var player: PlaybackController? = null

    @Before fun noLatency() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restoreLatency() {
        fakeLatencyMs = latency
    }

    /** Harbor Lights at [atMs] (10:00 unless said), playing, with the controls up. */
    private fun play(services: FakeAppServices, atMs: Long = 600_000) {
        services.ai.modelMs = 0
        val counted = object : AppServices by services {
            override val playback = object : PlaybackControllerFactory by services.playback {
                override fun create(): PlaybackController = services.playback.create().also { player = it }

                override fun createOn(serverId: String?): PlaybackController = create()
            }
        }
        compose.setContent {
            ProvideAppServices(counted) {
                WatchMyMediaPhoneTheme { PlayerScreen(PlayRequest(9101, startMs = 600_000, title = "Harbor Lights", subtitle = "S03 E07 · The Long Dark"), onExit = {}) }
            }
        }
        compose.waitUntil(5_000) { player != null }
        compose.runOnIdle {
            player!!.play()
            player!!.seekTo(atMs)
        }
        compose.waitForIdle()
    }

    private fun exists(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    @Test fun `asking pauses, the answer rises with Resume, and Resume plays on`() {
        play(FakeAppServices(ai = AiState.Own))
        assertTrue(exists("Who is in this scene?"))
        compose.onNode(hasText("What just happened?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("The harbourmaster told Maren", substring = true) }
        assertEquals(PlayerStatus.Paused, player!!.state.value.status)
        assertTrue(exists("Made by AI", substring = true))
        compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).performClick()
        compose.waitForIdle()
        assertFalse(exists("The harbourmaster told Maren", substring = true))
        assertEquals(PlayerStatus.Playing, player!!.state.value.status)
    }

    @Test fun `Skip Intro waits under an answer and comes back with Resume`() {
        // The fakes' intro runs from 1:00 to 1:45.
        play(FakeAppServices(ai = AiState.Own), atMs = 70_000)
        assertTrue(exists("Skip Intro"))
        compose.onNode(hasText("What just happened?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("The harbourmaster told Maren", substring = true) }
        assertFalse(exists("Skip Intro"))
        compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).performClick()
        compose.waitForIdle()
        assertTrue(exists("Skip Intro"))
    }

    @Test fun `typing a question pauses, × plays on, and Ask keeps it paused for the answer`() {
        play(FakeAppServices(ai = AiState.Own))
        compose.onNode(hasContentDescription("Type a question") and hasClickAction()).performClick()
        compose.waitForIdle()
        assertEquals(PlayerStatus.Paused, player!!.state.value.status)
        compose.onNode(hasContentDescription("Close") and hasClickAction()).performClick()
        compose.waitForIdle()
        assertEquals(PlayerStatus.Playing, player!!.state.value.status)

        compose.onNode(hasContentDescription("Type a question") and hasClickAction()).performClick()
        compose.onNode(hasSetTextAction()).performTextInput("What light does he mean?")
        compose.onNode(hasText("Ask") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("north buoy", substring = true) }
        assertEquals(PlayerStatus.Paused, player!!.state.value.status)
    }

    @Test fun `a failure is drawn in the answer with Try again`() {
        val services = FakeAppServices(ai = AiState.Server)
        services.ai.sceneFailure = AiFailure("provider", own = false, providerName = "Anthropic")
        play(services)
        compose.onNode(hasText("Who is in this scene?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("Try again") }
        services.ai.sceneFailure = null
        compose.onNode(hasText("Try again") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("Maren and the harbourmaster", substring = true) }
    }

    @Test fun `while it waits Resume is in reach, and after eight seconds it says it is still working`() {
        val services = FakeAppServices(ai = AiState.Own)
        play(services)
        services.ai.modelMs = 60_000
        compose.onNode(hasText("Who is in this scene?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("Paused while you wait.", substring = true) }
        assertFalse("not at once", exists(AI_STILL_WORKING, substring = true))
        compose.mainClock.advanceTimeBy(AI_SLOW_AFTER_MS - 1_000)
        compose.waitForIdle()
        assertFalse("not before eight seconds", exists(AI_STILL_WORKING, substring = true))
        compose.mainClock.advanceTimeBy(1_500)
        compose.waitForIdle()
        assertTrue("after them", exists(AI_STILL_WORKING, substring = true))

        compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).performClick()
        compose.waitForIdle()
        assertFalse(exists("Paused while you wait.", substring = true))
        assertEquals(PlayerStatus.Playing, player!!.state.value.status)
    }

    @Test fun `who is in the scene leads with the scene, then each person's story, then what picks them out`() {
        play(FakeAppServices(ai = AiState.Own))
        compose.onNode(hasText("Who is in this scene?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("Maren and the harbourmaster", substring = true) }
        val scene = top("Maren and the harbourmaster")
        val name = top("Maren Holt")
        val story = top("The ferry’s skipper.")
        val how = top("On the left, at the wheel.")
        assertTrue("the scene first: $scene, $name", scene < name)
        assertTrue("the story under the name: $name, $story", name < story)
        assertTrue("what picks her out last: $story, $how", story < how)
        assertTrue("and how it knows, with it", exists("Named in the subtitles a minute before.", substring = true))
    }

    /** Where the first text holding [text] starts, down the screen. */
    private fun top(text: String) =
        compose.onAllNodes(hasText(text, substring = true), useUnmergedTree = true).fetchSemanticsNodes().first().boundsInRoot.top

    @Test fun `without AI there is no row of questions`() {
        play(FakeAppServices())
        assertFalse(exists("Who is in this scene?"))
    }
}
