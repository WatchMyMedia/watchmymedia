package media.watchmy.client.mobile.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasScrollAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import media.watchmy.client.fake.FakeAiRepository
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
 * Questions about the scene in a phone's player, on the fakes: they come
 * out beside their icon, under Back, whenever the controls show, and fold
 * into it after three seconds untouched or at a press on another control;
 * folded, a tap on the icon opens its menu. Asking pauses and the answer
 * rises from the bottom with Resume; Resume plays on, with the questions
 * folded, and is in reach while the answer is awaited. Without AI, and on a
 * trailer file, the player is as it was.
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

    /** Harbor Lights at [atMs] (10:00 unless said), playing, with the controls up; or [trailer], its trailer file. */
    private fun play(services: FakeAppServices, atMs: Long = 600_000, trailer: Boolean = false) {
        services.ai.modelMs = 0
        val counted = object : AppServices by services {
            override val playback = object : PlaybackControllerFactory by services.playback {
                override fun create(): PlaybackController = services.playback.create().also { player = it }

                override fun createOn(serverId: String?): PlaybackController = create()
            }
        }
        compose.setContent {
            ProvideAppServices(counted) {
                WatchMyMediaPhoneTheme { PlayerScreen(PlayRequest(9101, startMs = 600_000, title = "Harbor Lights", subtitle = "S03 E07 · The Long Dark", trailer = trailer), onExit = {}) }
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

    private val icon get() = compose.onNode(hasContentDescription("Ask about this moment") and hasClickAction())

    private fun iconShown() = compose.onAllNodes(hasContentDescription("Ask about this moment") and hasClickAction()).fetchSemanticsNodes().isNotEmpty()

    /** Paused, so the controls stay up while the questions fold. */
    private fun pause() {
        compose.onNode(hasContentDescription("Pause") and hasClickAction()).performClick()
        compose.waitForIdle()
    }

    @Test fun `the questions are out beside their icon with the controls, and fold at another control or three seconds untouched`() {
        play(FakeAppServices(ai = AiState.Own))
        assertTrue(iconShown())
        assertTrue(exists("Who is in this scene?"))
        assertTrue(exists("Ask something else…"))
        pause()
        assertFalse("a press on another control folds them", exists("Who is in this scene?"))
        assertTrue(iconShown())
        // Out again, from the field's ×, with the controls up while paused.
        icon.performClick()
        compose.onNode(hasText("Ask something else…") and hasClickAction()).performClick()
        compose.onNode(hasContentDescription("Close") and hasClickAction()).performClick()
        compose.waitForIdle()
        assertTrue(exists("Who is in this scene?"))
        compose.mainClock.advanceTimeBy(SceneIcon.FOLD_AFTER_MS - 500)
        compose.waitForIdle()
        assertTrue("not before three seconds", exists("Who is in this scene?"))
        compose.mainClock.advanceTimeBy(1_000)
        compose.waitForIdle()
        assertFalse("after them", exists("Who is in this scene?"))
        assertTrue("the controls stay while paused", iconShown())
    }

    @Test fun `folded, a tap on the icon opens its menu, and a question there asks`() {
        play(FakeAppServices(ai = AiState.Own))
        pause()
        assertFalse(exists("What just happened?"))
        icon.performClick()
        compose.waitForIdle()
        // The menu: the three, then Ask something else…
        for (q in listOf("Who is in this scene?", "What just happened?", "What have I missed?", "Ask something else…")) assertTrue(q, exists(q))
        compose.onNode(hasText("What just happened?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("The harbourmaster told Maren", substring = true) }
        assertEquals(PlayerStatus.Paused, player!!.state.value.status)
    }

    @Test fun `out, a tap on the icon folds them`() {
        play(FakeAppServices(ai = AiState.Own))
        icon.performClick()
        compose.waitForIdle()
        assertFalse(exists("Who is in this scene?"))
        assertTrue(iconShown())
    }

    @Test fun `after an answer the controls come back with the questions folded`() {
        play(FakeAppServices(ai = AiState.Own))
        compose.onNode(hasText("What just happened?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("The harbourmaster told Maren", substring = true) }
        compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).performClick()
        compose.waitForIdle()
        assertTrue(iconShown())
        assertFalse(exists("Who is in this scene?"))
    }

    @Test fun `a trailer file has no questions`() {
        play(FakeAppServices(ai = AiState.Own), trailer = true)
        assertFalse(iconShown())
        assertFalse(exists("Who is in this scene?"))
    }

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
        compose.onNode(hasText("Ask something else…") and hasClickAction()).performClick()
        compose.waitForIdle()
        assertEquals(PlayerStatus.Paused, player!!.state.value.status)
        compose.onNode(hasContentDescription("Close") and hasClickAction()).performClick()
        compose.waitForIdle()
        assertEquals(PlayerStatus.Playing, player!!.state.value.status)

        compose.onNode(hasText("Ask something else…") and hasClickAction()).performClick()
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

    /** Asks What just happened? and waits for its answer, as long as [FakeAiRepository.sceneLong] makes it. */
    private fun askLong() {
        val services = FakeAppServices(ai = AiState.Own)
        services.ai.sceneLong = true
        play(services)
        compose.onNode(hasText("What just happened?") and hasClickAction()).performClick()
        compose.waitUntil(5_000) { exists("The harbourmaster told Maren", substring = true) }
    }

    /** The answer's words, where they start and end down the screen, whether in sight or scrolled out of it. */
    private fun answerText() = compose.onNode(hasText(FakeAiRepository.LONG_ANSWER_END, substring = true), useUnmergedTree = true).fetchSemanticsNode()

    private fun answerTop() = answerText().positionInRoot.y

    private fun answerBottom() = answerText().let { it.positionInRoot.y + it.size.height }

    /** What scrolls the answer's words. */
    private val answerBody get() = compose.onNode(hasScrollAction() and hasAnyDescendant(hasText(FakeAiRepository.LONG_ANSWER_END, substring = true)))

    /** A long answer scrolls under the finger to its end, and Resume stays in reach the whole way. */
    private fun readsToTheEnd() {
        val viewport = answerBody.fetchSemanticsNode().boundsInRoot
        assertTrue("the words run past their room: ${answerBottom()} > ${viewport.bottom}", answerBottom() > viewport.bottom)
        compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).assertIsDisplayed()
        val before = answerTop()
        answerBody.performTouchInput { swipeUp() }
        compose.waitForIdle()
        assertTrue("a swipe moves them", answerTop() < before)
        answerBody.performSemanticsAction(SemanticsActions.ScrollBy) { it(0f, 100_000f) }
        compose.waitForIdle()
        assertTrue("their end comes into sight: ${answerBottom()} <= ${viewport.bottom}", answerBottom() <= viewport.bottom + 1)
        compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).assertIsDisplayed()
    }

    @Test fun `a long answer scrolls to its end, with Resume in reach`() {
        askLong()
        readsToTheEnd()
    }

    @Test @Config(qualifiers = "w800dp-h1280dp-port")
    fun `on a tablet held upright the answer opens under the picture, and a long one scrolls`() {
        askLong()
        val picture = 800f * 9 / 16 * compose.density.density
        val resume = compose.onNode(hasText("Resume at", substring = true) and hasClickAction()).fetchSemanticsNode().boundsInRoot
        assertTrue("under the picture: ${answerBody.fetchSemanticsNode().boundsInRoot.top} >= $picture", answerBody.fetchSemanticsNode().boundsInRoot.top >= picture)
        assertTrue("Resume too: ${resume.top}", resume.top >= picture)
        readsToTheEnd()
    }

    @Test fun `without AI there are no questions and no icon`() {
        play(FakeAppServices())
        assertFalse(exists("Who is in this scene?"))
        assertFalse(iconShown())
    }
}
