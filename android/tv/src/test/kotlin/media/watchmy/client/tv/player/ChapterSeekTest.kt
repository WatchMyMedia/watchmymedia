package media.watchmy.client.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performKeyPress
import androidx.compose.ui.test.pressKey
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.test.StandardTestDispatcher
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeData
import media.watchmy.client.fake.FakePlaybackController
import media.watchmy.client.fake.fakeLatencyMs
import media.watchmy.client.model.Chapter
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.ui.ProvideAppServices
import media.watchmy.client.ui.components.CHAPTER_NAME_TAG
import media.watchmy.client.ui.components.SEEK_THUMBNAIL_TAG
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import android.view.KeyEvent as NativeKeyEvent

/**
 * Chapters on the TV player: the scrubber names the chapter while seeking, a
 * named chapter's name shows over the target's tile, and a held ▶ stops at a
 * chapter's start, where letting go plays from it. On the fakes, at a 1080p
 * TV's size; the fake player only moves when told.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class ChapterSeekTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Before fun fast() {
        fakeLatencyMs = 0
    }

    /** Playing Harbor Lights at 1:10, in its first chapter, with [chapters]. */
    private fun play(chapters: List<Chapter> = FakeData.chapters): FakePlaybackController {
        val player = FakePlaybackController(CoroutineScope(StandardTestDispatcher()), chapters = chapters)
        compose.setContent {
            ProvideAppServices(FakeAppServices(tv = true)) {
                PlayerScreen(PlayRequest(9101, startMs = 70_000, title = ""), onExit = {}, controller = player)
            }
        }
        compose.runOnIdle {
            player.play()
            player.seekTo(70_000)
        }
        compose.waitForIdle()
        // From Skip intro, which has focus as it shows, down to the scrubber.
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        compose.waitForIdle()
        return player
    }

    private val scrubber get() = compose.onNodeWithContentDescription("Position", substring = true)
    private val name get() = compose.onNodeWithTag(CHAPTER_NAME_TAG)
    private fun said() = scrubber.fetchSemanticsNode().config[SemanticsProperties.ContentDescription].single()

    /** ▶ as the remote sends it: down at [atMs], [repeat] times repeated so far. */
    private fun right(atMs: Long, repeat: Int) {
        val down = NativeKeyEvent(0, atMs, NativeKeyEvent.ACTION_DOWN, NativeKeyEvent.KEYCODE_DPAD_RIGHT, repeat)
        compose.onRoot().performKeyPress(KeyEvent(down))
        compose.waitForIdle()
    }

    private fun letGo(atMs: Long) {
        compose.onRoot().performKeyPress(KeyEvent(NativeKeyEvent(0, atMs, NativeKeyEvent.ACTION_UP, NativeKeyEvent.KEYCODE_DPAD_RIGHT, 0)))
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(SeekState.SEND_AFTER_MS + 100)
        compose.waitForIdle()
    }

    @Test fun `a press names the chapter over the tile, and the scrubber says it`() {
        play()
        name.assertDoesNotExist()
        assertTrue(said(), said().endsWith(", chapter 1 of 8, Previously"))

        right(atMs = 10_000, repeat = 0)
        name.assertIsDisplayed()
        val chip = name.getBoundsInRoot()
        val tile = compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).getBoundsInRoot()
        assertTrue("over the tile", chip.bottom < tile.top)
        assertTrue(said(), said().startsWith("Position 1:20 of "))
        letGo(10_100)
        name.assertDoesNotExist()
    }

    @Test fun `a held key stops at the next chapter's start, and letting go there plays from it`() {
        val player = play()
        // Down at 1:10: 1:20, then a 10 s step every 200 ms, until the next would pass 1:45.
        right(atMs = 10_000, repeat = 0)
        (1..12).forEach { right(atMs = 10_000 + it * 50L, repeat = it) }
        assertTrue(said(), said().startsWith("Position 1:45 of "))
        assertTrue(said(), said().endsWith(", chapter 2 of 8, The storm warning"))
        // Held at the start for half a second, whatever the key does.
        (13..19).forEach { right(atMs = 10_000 + it * 50L, repeat = it) }
        assertTrue(said(), said().startsWith("Position 1:45 of "))

        letGo(10_000 + 19 * 50L + 20)
        assertEquals(105_000L, player.progress.value.positionMs)
    }

    @Test fun `a chapter without a name gets no name, but the scrubber still says which it is`() {
        play(chapters = listOf(Chapter(0), Chapter(105_000), Chapter(545_000)))
        right(atMs = 10_000, repeat = 0)
        compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).assertIsDisplayed()
        name.assertDoesNotExist()
        assertTrue(said(), said().endsWith(", chapter 1 of 3"))
        letGo(10_100)
    }

    @Test fun `without chapters a held key runs on as before`() {
        val player = play(chapters = emptyList())
        right(atMs = 10_000, repeat = 0)
        (1..12).forEach { right(atMs = 10_000 + it * 50L, repeat = it) }
        assertTrue(said(), !said().contains("chapter"))
        letGo(10_000 + 12 * 50L + 20)
        // 1:20 from the press and three 10 s steps: past where a chapter would have stopped it.
        assertEquals(110_000L, player.progress.value.positionMs)
    }
}
