package media.watchmy.client.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AI_SLOW_AFTER_MS
import media.watchmy.client.model.AI_STILL_WORKING
import media.watchmy.client.model.AiFailure
import media.watchmy.client.model.AiState
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.READ_MORE
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.PlaybackController
import media.watchmy.client.model.PlaybackControllerFactory
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.ui.ProvideAppServices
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
 * Questions about the scene on the TV's player, on the fakes at a 1080p TV's
 * size. They are folded into an icon that is never focused. The focus map:
 * ▲ from the scrubber (or from Skip) opens the icon and reaches the first
 * question; ◀ ▶ run along the three and Ask something else; ▼ and Back fold
 * them and go back to where focus came from. OK asks: the picture pauses
 * and the answer opens at the side on Resume, with the next question beside
 * it. Back closes it with the picture still paused and focus on the
 * questions; Resume, or Play, plays on with the controls away and the
 * questions folded. While the answer is awaited Resume keeps focus and Back
 * stops waiting and plays on. A trailer file has none.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class PlayerSceneTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var latency = 0L

    @Before fun fast() {
        latency = fakeLatencyMs
        fakeLatencyMs = 0
    }

    @After fun restore() {
        fakeLatencyMs = latency
    }

    /** The player the screen made, to read whether it plays. */
    private var player: PlaybackController? = null

    /** Harbor Lights at [atMs] (10:00, past its intro, unless said), playing, with the controls up; or [trailer], its trailer file. */
    private fun play(services: FakeAppServices = FakeAppServices(tv = true, ai = AiState.Own), atMs: Long = 600_000, trailer: Boolean = false): FakeAppServices {
        services.ai.modelMs = 0
        val counted = object : AppServices by services {
            override val playback = object : PlaybackControllerFactory by services.playback {
                override fun create(): PlaybackController = services.playback.create().also { player = it }

                override fun createOn(serverId: String?): PlaybackController = create()
            }
        }
        compose.setContent { ProvideAppServices(counted) { TvTheme { PlayerScreen(PlayRequest(9101, startMs = atMs, title = "", trailer = trailer), onExit = {}) } } }
        compose.waitUntil(5_000) { player != null }
        // The fake plays when told, as in the other player tests, so nothing ticks.
        compose.runOnIdle {
            player!!.play()
            player!!.seekTo(atMs)
        }
        compose.waitForIdle()
        return services
    }

    private fun status(): PlayerStatus? = player?.state?.value?.status

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    private fun focused(): String {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: node.config.getOrNull(SemanticsProperties.Text)?.joinToString(" ") { it.text }
            ?: ""
    }

    private fun shows(text: String, substring: Boolean = false) = compose.onAllNodes(hasText(text, substring = substring)).fetchSemanticsNodes().isNotEmpty()

    private val scrubber get() = compose.onNodeWithContentDescription("Position", substring = true)

    /** The icon, folded: read by its name. Open, its name is drawn beside it. */
    private fun folded() = compose.onAllNodes(hasContentDescription("Ask about this moment")).fetchSemanticsNodes().isNotEmpty() && !shows("Who is in this scene?")

    @Test fun `up from the scrubber opens the icon on the first question, and down or Back fold it`() {
        play()
        scrubber.assertIsFocused()
        assertTrue("folded at first", folded())
        press(Key.DirectionUp)
        assertEquals("Who is in this scene?", focused())
        assertTrue("its name beside it while open", shows("Ask about this moment"))
        press(Key.DirectionRight)
        assertEquals("What just happened?", focused())
        press(Key.DirectionRight)
        press(Key.DirectionRight)
        assertEquals("Ask something else", focused())
        press(Key.DirectionRight)
        assertEquals("▶ stops at the row's end", "Ask something else", focused())
        assertTrue("its keys say what OK and Back do", shows("The picture pauses while you read", substring = true))
        press(Key.DirectionDown)
        scrubber.assertIsFocused()
        assertTrue("▼ folds it", folded())
        press(Key.DirectionUp)
        back()
        scrubber.assertIsFocused()
        assertTrue("Back folds it", folded())
    }

    @Test fun `from Skip the questions open above it, and down or Back go back to Skip`() {
        // The fakes' intro runs from 1:00 to 1:45. Skip takes focus as it shows, and ▲ from the scrubber goes to it first.
        play(atMs = 70_000)
        compose.waitUntil(5_000) { shows("Skip intro") }
        assertTrue(focused(), focused().startsWith("Skip", ignoreCase = true))
        press(Key.DirectionDown)
        scrubber.assertIsFocused()
        press(Key.DirectionUp)
        assertTrue(focused(), focused().startsWith("Skip", ignoreCase = true))
        press(Key.DirectionUp)
        assertEquals("Who is in this scene?", focused())
        press(Key.DirectionDown)
        assertTrue(focused(), focused().startsWith("Skip", ignoreCase = true))
        assertTrue(folded())
        press(Key.DirectionUp)
        back()
        assertTrue(focused(), focused().startsWith("Skip", ignoreCase = true))
        assertTrue(folded())
    }

    @Test fun `asking pauses and opens the answer on Resume, and Back keeps it paused on the questions`() {
        play()
        press(Key.DirectionUp)
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("The harbourmaster told Maren", substring = true) }
        assertEquals("Resume", focused())
        assertTrue("another question is beside it", shows("Who is in this scene?"))
        assertTrue("and the questions row went with the controls", !shows("What have I missed?"))
        assertTrue("where it paused", shows("Paused at 10:", substring = true))
        assertTrue("how it was made", shows("Made by AI", substring = true))

        back()
        assertTrue("the answer has gone", !shows("The harbourmaster told Maren", substring = true))
        assertEquals("Who is in this scene?", focused())
        assertEquals(PlayerStatus.Paused, status())
    }

    @Test fun `Resume plays on with the controls away`() {
        play()
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("Maren and the harbourmaster", substring = true) }
        assertTrue("who is who, by number", shows("Ines Varga", substring = true))
        press(Key.DirectionCenter)
        compose.waitForIdle()
        assertTrue(!shows("Maren and the harbourmaster", substring = true))
        assertTrue("the controls went with it", !shows("Who is in this scene?"))
        assertEquals(PlayerStatus.Playing, status())
        // The controls come back with the questions folded.
        press(Key.DirectionDown)
        scrubber.assertIsFocused()
        assertTrue(folded())
    }

    @Test fun `while the answer is awaited Resume keeps focus, it says when it is still working, and Back plays on`() {
        val services = play()
        services.ai.modelMs = 60_000
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("Paused while you wait.", substring = true) }
        assertEquals("Resume", focused())
        assertTrue("the hint says what Back does", shows(SCENE_BACK_PLAYS_ON))
        assertTrue("not at once", !shows(AI_STILL_WORKING, substring = true))
        compose.mainClock.advanceTimeBy(AI_SLOW_AFTER_MS + 500)
        compose.waitForIdle()
        assertTrue("after eight seconds", shows(AI_STILL_WORKING, substring = true))
        assertEquals("Resume", focused())

        back()
        assertTrue("it stopped waiting", !shows("Paused while you wait.", substring = true))
        assertEquals(PlayerStatus.Playing, status())
    }

    @Test fun `who is in the scene leads with the scene, then each person's story, then what picks them out`() {
        play()
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("Maren and the harbourmaster", substring = true) }
        val scene = top("Maren and the harbourmaster")
        val name = top("Maren Holt")
        val story = top("The ferry’s skipper.")
        val how = top("On the left, at the wheel.")
        assertTrue("the scene first: $scene, $name", scene < name)
        assertTrue("the story under the name: $name, $story", name < story)
        assertTrue("what picks her out last: $story, $how", story < how)
    }

    /** Where the first text holding [text] starts, down the screen. */
    private fun top(text: String) =
        compose.onAllNodes(hasText(text, substring = true), useUnmergedTree = true).fetchSemanticsNodes().first().boundsInRoot.top

    @Test fun `a failure is drawn in the panel with Try again`() {
        val services = FakeAppServices(tv = true, ai = AiState.Server)
        services.ai.sceneFailure = AiFailure("provider", own = false, providerName = "Anthropic")
        play(services)
        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("Try again") }
        assertEquals("Resume", focused())
        services.ai.sceneFailure = null
        press(Key.DirectionRight)
        assertEquals("Try again", focused())
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("Maren and the harbourmaster", substring = true) }
    }

    @Test fun `Ask something else opens the keyboard where the TV has no speech for apps`() {
        play()
        press(Key.DirectionUp)
        repeat(3) { press(Key.DirectionRight) }
        press(Key.DirectionCenter)
        assertTrue(shows("About this moment. The picture stays paused until you ask."))
        assertEquals(PlayerStatus.Paused, status())
        back()
        assertTrue(!shows("About this moment. The picture stays paused until you ask."))
        assertEquals("Who is in this scene?", focused())
    }

    @Test fun `a keyboard's letters and spaces type the question, not the player's shortcuts`() {
        play()
        // The fake starts playing by itself a moment after it loads: let that pass before the keyboard pauses it.
        compose.waitUntil(5_000) {
            ShadowLooper.idleMainLooper(100, TimeUnit.MILLISECONDS)
            status() == PlayerStatus.Playing && player!!.state.value.online != null
        }
        press(Key.DirectionUp)
        repeat(3) { press(Key.DirectionRight) }
        press(Key.DirectionCenter)
        assertEquals(PlayerStatus.Paused, status())
        // Space, K, J and L play, pause and seek with nothing open.
        for (k in listOf(Key.K, Key.Spacebar, Key.J, Key.L)) press(k)
        assertTrue("the keyboard is still open", shows("About this moment. The picture stays paused until you ask."))
        assertEquals(PlayerStatus.Paused, status())
        assertTrue("the field has what was typed", shows("k jl"))
    }

    /** Asks What just happened? on [services] and waits for the answer, with focus on Resume. */
    private fun askHappened(services: FakeAppServices) {
        play(services)
        press(Key.DirectionUp)
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        compose.waitUntil(5_000) { shows("The harbourmaster told Maren", substring = true) }
        assertEquals("Resume", focused())
    }

    /** The answer's words have focus: the focused element holds them. */
    private fun answerFocused() = compose.onAllNodes(isFocused() and hasAnyDescendant(hasText("The harbourmaster told Maren", substring = true))).fetchSemanticsNodes().isNotEmpty()

    /** How the answer was made, the last line under its words, is in sight. */
    private fun endInSight() = runCatching { compose.onNode(hasText("Made by AI", substring = true), useUnmergedTree = true).assertIsDisplayed() }.isSuccess

    @Test fun `a long answer is read with up and down, and down at its end goes back to Resume`() {
        val services = FakeAppServices(tv = true, ai = AiState.Own)
        services.ai.sceneLong = true
        askHappened(services)
        assertTrue("the hint says how to read on", shows(READ_MORE))
        assertFalse("the end is out of sight", endInSight())

        press(Key.DirectionUp)
        assertTrue("up from Resume reaches the words: ${focused()}", answerFocused())
        assertFalse("the hint goes while the words have focus", shows(READ_MORE))
        press(Key.DirectionUp)
        assertTrue("up at the top stays on the words", answerFocused())

        var presses = 0
        while (!endInSight() && presses < 30) {
            press(Key.DirectionDown)
            presses++
            assertTrue("down moves the words, keeping focus", answerFocused())
        }
        assertTrue("down reaches the end", endInSight())
        assertTrue("in more than one press: $presses", presses > 1)
        assertTrue("the buttons stay", shows("Resume"))

        press(Key.DirectionDown)
        assertEquals("down at the end goes back to Resume", "Resume", focused())
        assertTrue("and the hint is back", shows(READ_MORE))
    }

    @Test fun `down at the end goes back to the button focus went up from`() {
        val services = FakeAppServices(tv = true, ai = AiState.Own)
        services.ai.sceneLong = true
        askHappened(services)
        press(Key.DirectionRight)
        val next = focused()
        assertTrue(next, next != "Resume")
        press(Key.DirectionUp)
        assertTrue(answerFocused())
        while (!endInSight()) press(Key.DirectionDown)
        press(Key.DirectionDown)
        assertEquals(next, focused())
    }

    @Test fun `a short answer takes no focus and shows no hint`() {
        askHappened(FakeAppServices(tv = true, ai = AiState.Own))
        assertTrue(endInSight())
        assertFalse(shows(READ_MORE))
        press(Key.DirectionUp)
        assertEquals("Resume", focused())
    }

    @Test fun `a trailer file has no questions`() {
        play(trailer = true)
        press(Key.DirectionUp)
        scrubber.assertIsFocused()
        assertTrue(!shows("Who is in this scene?"))
        assertTrue(compose.onAllNodes(hasContentDescription("Ask about this moment")).fetchSemanticsNodes().isEmpty())
    }

    @Test fun `without AI the player is as it was`() {
        play(FakeAppServices(tv = true))
        press(Key.DirectionUp)
        scrubber.assertIsFocused()
        assertTrue(!shows("Who is in this scene?"))
    }
}
