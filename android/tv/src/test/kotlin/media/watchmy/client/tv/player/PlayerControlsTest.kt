package media.watchmy.client.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsSelected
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
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.StandardTestDispatcher
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakePlaybackController
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.tv.TvTheme
import media.watchmy.client.tv.turnAnimationsOff
import media.watchmy.client.ui.ProvideAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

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

    /** Harbor Lights at 10:00, playing, with focus on Pause. */
    private fun play(): FakePlaybackController {
        val player = FakePlaybackController(CoroutineScope(StandardTestDispatcher()))
        compose.setContent {
            ProvideAppServices(FakeAppServices(tv = true)) {
                TvTheme { PlayerScreen(PlayRequest(9101, startMs = 600_000, title = ""), onExit = {}, controller = player) }
            }
        }
        compose.runOnIdle {
            player.play()
            player.seekTo(600_000)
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

    @Test fun `with the TV's animations off a menu and a panel are there, and gone, at once`() {
        turnAnimationsOff()
        play()
        open("Quality")
        assertTrue(focused(), focused().startsWith("Automatic"))
        back()
        compose.onNodeWithText("360p").assertDoesNotExist()
        open("Playback info")
        compose.onNodeWithText("Close").assertIsFocused()
        back()
        compose.onNode(hasText("Close") and hasClickAction()).assertDoesNotExist()
        assertEquals("Playback info Playing as it is", focused())
    }

    @Test fun `Pause says its name aloud with focus and without`() {
        play()
        compose.onNodeWithContentDescription("Pause").assertIsFocused()
        press(Key.DirectionRight)
        compose.onNodeWithContentDescription("Pause").assertExists()
    }
}
