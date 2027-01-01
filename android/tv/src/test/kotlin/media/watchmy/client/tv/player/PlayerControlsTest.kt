package media.watchmy.client.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.text.TextLayoutResult
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.StandardTestDispatcher
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakePlaybackController
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.AudioOption
import media.watchmy.client.model.GROWING_EDGE_MARGIN_MS
import media.watchmy.client.model.GrowingRecording
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlaybackMode
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.UpNext
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.turnAnimationsOff
import media.watchmy.client.ui.ProvideAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * What opens from the player's controls and how it goes: Quality's menu from
 * its own control, the controls that stay up behind it and behind a panel,
 * and focus, which moves at once and is only ever in one place, whatever is
 * still sliding or fading.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class PlayerControlsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Before fun fast() {
        fakeLatencyMs = 0
    }

    /** Harbor Lights at 10:00 (or [request], [from] another place), playing, with focus on Pause. */
    private fun play(request: PlayRequest = PlayRequest(9101, title = ""), from: Long = 600_000): FakePlaybackController {
        val player = FakePlaybackController(CoroutineScope(StandardTestDispatcher()))
        compose.setContent {
            ProvideAppServices(FakeAppServices(tv = true)) {
                TvTheme { PlayerScreen(request.copy(startMs = from), onExit = {}, controller = player) }
            }
        }
        compose.runOnIdle {
            player.play()
            player.seekTo(from)
        }
        compose.waitForIdle()
        press(Key.DirectionDown)
        return player
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    /** What the one focused node says: its description, else its words. */
    private fun focused(): String {
        val node = compose.onNode(isFocused()).fetchSemanticsNode()
        return node.config.getOrNull(SemanticsProperties.ContentDescription)?.firstOrNull()
            ?: node.config.getOrNull(SemanticsProperties.Text)?.joinToString(" ") { it.text }
            ?: ""
    }

    private fun open(control: String) {
        repeat(8) { if (!focused().startsWith(control)) press(Key.DirectionRight) }
        assertTrue("$control has focus: ${focused()}", focused().startsWith(control))
        press(Key.DirectionCenter)
    }

    /** The controls are drawn, and none of them can be reached or is read aloud. */
    private fun assertControlsBehind() {
        compose.onNodeWithTag(PLAYER_CONTROLS).assertExists()
        assertEquals(
            "nothing in the controls is there for TalkBack or a key", 0,
            compose.onAllNodes(hasAnyAncestor(hasTestTag(PLAYER_CONTROLS))).fetchSemanticsNodes().size,
        )
    }

    @Test fun `Quality opens on the choice in use, stops at both ends and leaves the sideways keys alone`() {
        play()
        open("Quality")
        compose.onNode(isFocused()).assertIsSelected()
        assertTrue(focused(), focused().startsWith("Automatic"))
        press(Key.DirectionUp)
        assertTrue("▲ stops at the first: ${focused()}", focused().startsWith("Automatic"))
        press(Key.DirectionDown)
        assertTrue(focused(), focused().startsWith("Original"))
        press(Key.DirectionLeft)
        press(Key.DirectionRight)
        assertTrue("◀ ▶ do nothing: ${focused()}", focused().startsWith("Original"))
        repeat(9) { press(Key.DirectionDown) }
        assertEquals("▼ stops at the last", "360p 1 Mbps", focused())
    }

    @Test fun `a choice applies at once and leaves the menu open, and Back goes to Quality`() {
        val player = play()
        open("Quality")
        repeat(3) { press(Key.DirectionDown) }
        press(Key.DirectionCenter)
        assertEquals(StreamQuality.FullHd, player.state.value.quality)
        assertEquals("the menu stays, with focus where it was", "1080p 8 Mbps", focused())
        compose.onNode(isFocused()).assertIsSelected()

        back()
        compose.onNodeWithText("360p").assertDoesNotExist()
        assertEquals("Quality 1080p", focused())

        press(Key.DirectionCenter)
        assertEquals("it opens again on the choice in use", "1080p 8 Mbps", focused())
    }

    @Test fun `the controls stay up under Quality's menu, only to be seen, and hide by themselves without it`() {
        play()
        open("Quality")
        assertControlsBehind()
        compose.mainClock.advanceTimeBy(HIDE_AFTER_MS * 3)
        compose.waitForIdle()
        assertControlsBehind()
        assertTrue(focused(), focused().startsWith("Automatic"))

        back()
        compose.mainClock.advanceTimeBy(HIDE_AFTER_MS + 1_000)
        compose.waitForIdle()
        compose.onNodeWithTag(PLAYER_CONTROLS).assertDoesNotExist()
    }

    @Test fun `the controls stay up under a panel opened from them, and not under one that wasn't`() {
        play()
        open("Playback info")
        assertControlsBehind()
        back()
        back()
        compose.onNodeWithTag(PLAYER_CONTROLS).assertDoesNotExist()

        // The Menu key opens Audio & subtitles over the picture alone.
        press(Key.Menu)
        compose.onNodeWithText("Audio & subtitles").assertExists()
        compose.onNodeWithTag(PLAYER_CONTROLS).assertDoesNotExist()
    }

    @Test fun `focus is back on the control while its panel is still sliding away`() {
        play()
        open("Playback info")
        compose.onNodeWithText("Close").assertIsFocused()

        compose.mainClock.autoAdvance = false
        back()
        repeat(3) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
        }
        assertEquals("Playback info Playing as it is", focused())
        assertEquals("what is leaving is a picture: nothing of it is left to reach or read", 0, compose.onAllNodes(hasText("Close")).fetchSemanticsNodes().size)

        // Nor does a key wait for it.
        compose.onRoot().performKeyInput { pressKey(Key.DirectionLeft) }
        compose.mainClock.advanceTimeByFrame()
        assertTrue(focused(), focused().startsWith("Quality"))
    }

    @Test fun `keys pressed faster than the ring glides leave one focus, where the last one put it`() {
        play()
        compose.mainClock.autoAdvance = false
        // Four presses inside one glide.
        repeat(4) {
            compose.onRoot().performKeyInput { pressKey(Key.DirectionRight, pressDurationMillis = 8) }
            compose.mainClock.advanceTimeByFrame()
        }
        assertEquals(1, compose.onAllNodes(isFocused()).fetchSemanticsNodes().size)
        val fast = focused()
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        assertEquals("nothing was queued", fast, focused())
        assertTrue(fast, fast.startsWith("Next episode"))
    }

    /** Where Playback info's Close is a few frames after its control is pressed, and once the panel is in its place. */
    private fun closeOnTheWay(): Pair<Float, Float> {
        play()
        repeat(8) { if (!focused().startsWith("Playback info")) press(Key.DirectionRight) }
        compose.mainClock.autoAdvance = false
        compose.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        repeat(4) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
        }
        fun left() = compose.onNodeWithText("Close").assertIsFocused().fetchSemanticsNode().boundsInRoot.left
        val early = left()
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        return early to left()
    }

    @Test fun `a panel has focus while it is still sliding in`() {
        val (early, there) = closeOnTheWay()
        assertTrue("$early is still to the right of $there", early > there + 1 && early < there + 64)
    }

    @Test fun `with the TV's animations off a panel opens in its place`() {
        turnAnimationsOff()
        val (early, there) = closeOnTheWay()
        assertEquals(there, early, 0f)
        back()
        compose.onNode(hasText("Close") and hasClickAction()).assertDoesNotExist()
        assertEquals("Playback info Playing as it is", focused())
    }

    @Test fun `Go live is one press from Pause on a recording still being made, and gives focus back to it once the play has caught up`() {
        val player = play(PlayRequest(9101, title = "", recordingId = "7"), from = 180_000)
        assertEquals("Pause", focused())
        press(Key.DirectionRight)
        assertEquals("how far behind what has recorded it is", "Go live 20:00 behind", focused())

        press(Key.DirectionCenter)
        val now = player.progress.value
        assertEquals("just before what has recorded so far", now.durationMs - GROWING_EDGE_MARGIN_MS, now.positionMs)
        assertEquals("Pause", focused())
        compose.onNodeWithText("Go live").assertDoesNotExist()
        press(Key.DirectionRight)
        assertTrue(focused(), focused().startsWith("Audio & subtitles"))

        // Behind again, it is back in its place, and focus stays where it was.
        compose.runOnIdle { player.seekTo(now.durationMs - 90_000) }
        compose.waitForIdle()
        assertTrue(focused(), focused().startsWith("Audio & subtitles"))
        press(Key.DirectionLeft)
        assertEquals("Go live 1:30 behind", focused())
    }

    @Test fun `a file that isn't being recorded has no Go live`() {
        play()
        compose.onNodeWithText("Go live").assertDoesNotExist()
    }

    /** What a line of words on the screen was laid out as. */
    private fun laidOut(words: String): TextLayoutResult {
        val found = mutableListOf<TextLayoutResult>()
        compose.onNodeWithText(words, useUnmergedTree = true).fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action?.invoke(found)
        return found.first()
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `the next episode's whole title fits in the room at the end of the row`() {
        play(PlayRequest(19335, title = ""))
        compose.onNode(hasText("Episodes") and hasClickAction()).assertExists()
        assertFalse(laidOut("S03 E08 · Squall Line").hasVisualOverflow)
    }

    /** The controls alone over [state], with [season] under Episodes, at the TV's [text] size. */
    private fun controls(
        state: PlayerUiState,
        season: String,
        text: Float = 1f,
        focus: ChromeFocus = ChromeFocus(null, FocusRequester(), FocusRequester(), PickerSection.entries.associateWith { FocusRequester() }, episodes = FocusRequester()),
        opened: PickerSection? = null,
        progress: () -> PlaybackProgress = { PlaybackProgress(0, state.durationMs) },
    ) {
        RuntimeEnvironment.setFontScale(text)
        compose.setContent {
            MockupScale {
                Box(Modifier.fillMaxSize()) {
                    PlayerChrome(
                        state, positionMs = { progress().positionMs }, progress = progress, focus = focus,
                        actions = remember { ChromeActions({}, {}, {}, {}) },
                        episodes = season, opened = opened?.let { OpenedFrom(focus.openers.getValue(it)) },
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    /** Each of its values the longest it can be, but for a next episode. */
    private val longest = PlayerUiState(
        status = PlayerStatus.Playing, title = "Harbor Lights", durationMs = 3_120_000, mode = PlaybackMode.Transcode,
        quality = StreamQuality.Auto, autoStep = StreamQuality.FullHd,
        audio = listOf(AudioOption(1, "English · EAC3 5.1 (Default)", "en", true)), selectedAudio = 1,
    )

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `every value is whole while the row has room, a season numbered by its year too`() {
        controls(longest, season = "Season 2024")
        for (value in listOf("Season 2024", "Auto · 1080p", "Video converted")) assertFalse("$value is cut", laidOut(value).hasVisualOverflow)
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `and with the TV's largest text`() {
        controls(longest, season = "Season 2024", text = 1.3f)
        assertEquals("the text is that size", 1.3f, compose.density.fontScale, 0.01f)
        for (value in listOf("Season 2024", "Auto · 1080p", "Video converted")) assertFalse("$value is cut", laidOut(value).hasVisualOverflow)
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `with the largest text and every control there, names stay, and a season or a quality is whole or not there`() {
        val next = UpNext(9102, 1308, 100, "Harbor Lights", 3, 8, "Squall Line", null)
        controls(longest.copy(nextEpisode = next), season = "Season 2024", text = 1.3f)
        val names = listOf("Episodes", "Audio & subtitles", "Quality", "Playback info", "Next episode")
        names.forEach { assertFalse("$it is cut", laidOut(it).hasVisualOverflow) }
        for (value in listOf("Season 2024", "Auto · 1080p", "Video converted")) {
            val there = compose.onNodeWithText(value, useUnmergedTree = true).fetchSemanticsNode().layoutInfo.isPlaced
            assertTrue("$value is cut", !there || !laidOut(value).hasVisualOverflow)
        }
        assertTrue("the shortest are the last to go", compose.onNodeWithText("Season 2024", useUnmergedTree = true).fetchSemanticsNode().layoutInfo.isPlaced)
        val places = names.map { compose.onNode(hasText(it) and hasClickAction()).fetchSemanticsNode().boundsInRoot }
        places.zipWithNext { a, b -> assertTrue("$a runs into $b", a.right < b.left) }
        assertTrue("the last one is inside the safe area: ${places.last()}", places.last().right <= MOCKUP_WIDTH - 96)
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `Go live's count moves nothing beside it from one second to the next`() {
        var behind by mutableLongStateOf(71_000)
        controls(longest.copy(growing = GrowingRecording(0, 3_600_000)), season = "Season 3") { PlaybackProgress(0, behind) }
        fun places() = listOf("Go live", "Quality", "Playback info").map { compose.onNode(hasText(it) and hasClickAction()).fetchSemanticsNode().boundsInRoot }
        fun count(seconds: Int) {
            compose.runOnIdle { behind = seconds * 1_000L }
            compose.waitForIdle()
            compose.onNodeWithText("1:${seconds - 60} behind").assertExists()
        }
        val first = places()
        // Among them a 4, which is a hair narrower than the others.
        for (seconds in listOf(72, 74, 75, 84, 88, 104, 111)) {
            count(seconds)
            assertEquals("at $seconds s", first, places())
        }
    }

    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    @Test fun `the tint that says Quality is open goes with it when Go live comes in before it`() {
        val focus = ChromeFocus(null, FocusRequester(), FocusRequester(), PickerSection.entries.associateWith { FocusRequester() })
        var behind by mutableLongStateOf(5_000)
        controls(longest.copy(growing = GrowingRecording(0, 3_600_000)), season = "Season 3", focus = focus, opened = PickerSection.Quality) { PlaybackProgress(0, behind) }
        /** How gold the line along the top of Quality's control is, in its middle. */
        fun gold(): Float {
            val x = ControlsStart.value + focus.quality.bounds!!.center.x
            val top = 1080 - ControlsFoot.value - ControlSize.Full.height.value
            return compose.onRoot().captureToImage().toPixelMap()[x.toInt(), top.toInt()].run { red - blue }
        }
        val before = focus.quality.bounds!!.left
        assertTrue("${gold()}", gold() > 0.3f)
        compose.runOnIdle { behind = 71_000 }
        compose.waitForIdle()
        assertTrue("Go live moved it", focus.quality.bounds!!.left > before)
        assertTrue("${gold()}", gold() > 0.3f)
    }

    /** Where the open menu's choice in focus is. */
    private fun choice() = compose.onNode(isFocused()).fetchSemanticsNode().boundsInRoot

    @Test fun `Quality's menu stays where it opened while Go live comes and goes beside its control`() {
        val player = play(PlayRequest(9101, title = "", recordingId = "7"), from = 23 * 60_000 - 5_000)
        open("Quality")
        val opened = choice()
        compose.runOnIdle { player.seekTo(180_000) }
        compose.waitForIdle()
        assertEquals("Go live came, before Quality", opened, choice())
        compose.runOnIdle { player.seekTo(23 * 60_000 - 5_000) }
        compose.waitForIdle()
        assertEquals("and went", opened, choice())

        // Opened again with Go live there, it is over its control where that is now.
        compose.runOnIdle { player.seekTo(180_000) }
        back()
        assertTrue(focused(), focused().startsWith("Quality"))
        val control = choice()
        press(Key.DirectionCenter)
        assertTrue("it opens further along: ${choice().left}", choice().left > opened.left)
        assertTrue("and over its control: $control", choice().left < control.right && choice().right > control.left)
    }

    @Test fun `Pause says its name aloud with focus and without`() {
        play()
        compose.onNodeWithContentDescription("Pause").assertIsFocused()
        press(Key.DirectionRight)
        compose.onNodeWithContentDescription("Pause").assertExists()
    }
}
