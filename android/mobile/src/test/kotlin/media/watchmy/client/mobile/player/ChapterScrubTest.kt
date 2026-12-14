package media.watchmy.client.mobile.player

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.fake.FakeData
import media.watchmy.client.model.AudioOption
import media.watchmy.client.model.Chapter
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.ui.ProvideAppServices
import media.watchmy.client.ui.components.CHAPTER_NAME_TAG
import media.watchmy.client.ui.components.SEEK_THUMBNAIL_TAG
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import kotlin.math.abs

/**
 * Chapters on the phone and tablet scrubber: dragging into a named chapter
 * shows its name over the seek thumbnail (or over the thumb without one),
 * kept inside the screen; a chapter without a name shows none; and the
 * scrubber tells TalkBack which chapter it is at.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w915dp-h412dp-land")
class ChapterScrubTest {
    @get:Rule val compose = createComposeRule()

    private val durationMs = 3_120_000L
    private val state = PlayerUiState(
        status = PlayerStatus.Playing,
        title = "Harbor Lights",
        subtitle = "S03 E07 · The Long Dark",
        durationMs = durationMs,
        audio = listOf(AudioOption(1, "English · EAC3 5.1 (Default)", "en", true)),
        selectedAudio = 1,
        trickplay = FakeData.trickplay,
        // The fake episode's, the third without a name.
        chapters = FakeData.chapters.mapIndexed { i, c -> if (i == 2) c.copy(name = null) else c },
    )
    private val actions = ControlsActions({}, {}, {}, {}, {}, {}, null, {}, {})

    private fun show(state: PlayerUiState) = compose.setContent {
        ProvideAppServices(FakeAppServices()) {
            PlayerControls(state, progress = { PlaybackProgress(660_000, durationMs, 30_000) }, rotationLocked = false, actions = actions)
        }
    }

    private val scrubber get() = compose.onNodeWithContentDescription("Seek")
    private val name get() = compose.onNodeWithTag(CHAPTER_NAME_TAG)
    private fun said() = scrubber.fetchSemanticsNode().config[SemanticsProperties.StateDescription]

    /** Drags the scrubber's thumb to [ms]. */
    private fun dragTo(ms: Long) = scrubber.performTouchInput { moveTo(Offset(width * ms / durationMs.toFloat(), centerY)) }

    @Test fun `dragging into a named chapter shows its name over the thumbnail, and one without a name shows none`() {
        show(state)
        name.assertDoesNotExist()
        assertEquals("11:00 of 52:00, chapter 3 of 8", said())

        scrubber.performTouchInput { down(center) }
        dragTo(1_390_000)
        name.assertIsDisplayed()
        assertTrue(said(), said().endsWith(", chapter 4 of 8, The lighthouse"))
        val chip = name.getBoundsInRoot()
        val tile = compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).getBoundsInRoot()
        assertTrue("over the thumbnail", chip.bottom < tile.top)
        assertAbout("6 dp above it", 6.dp, tile.top - chip.bottom)
        assertAbout("centred with it", (tile.left + tile.right) / 2, (chip.left + chip.right) / 2, within = 1.dp)

        dragTo(700_000)
        name.assertDoesNotExist()
        assertTrue(said(), said().endsWith(", chapter 3 of 8"))

        scrubber.performTouchInput { up() }
        name.assertDoesNotExist()
    }

    /** With real fonts: the default graphics mode measures text far narrower than a device. */
    @Test @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun `a long name stops short of the screen's edge, and so does the thumbnail, each on its own`() {
        show(state)
        val screen = compose.onRoot().getBoundsInRoot()
        scrubber.performTouchInput { down(center) }
        dragTo(1_800_000)
        val long = name.getBoundsInRoot()
        assertAbout("no wider than 240 dp", 240.dp, long.right - long.left)

        // The credits, at the right end.
        scrubber.performTouchInput { moveTo(Offset(width - 1f, centerY)) }
        assertTrue("inside the right edge", name.getBoundsInRoot().right <= screen.right - 16.dp + 0.5.dp)
        assertAbout("the thumbnail too", screen.right - 16.dp, compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).getBoundsInRoot().right)
        scrubber.performTouchInput { up() }
    }

    @Test fun `without thumbnails the name shows over the thumb`() {
        show(state.copy(trickplay = null))
        val track = scrubber.getBoundsInRoot()
        scrubber.performTouchInput { down(center) }
        dragTo(1_390_000)
        val chip = name.getBoundsInRoot()
        assertTrue("above the track", chip.bottom < track.top)
        compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).assertDoesNotExist()
        scrubber.performTouchInput { up() }
    }

    @Test fun `a file without chapters is as before`() {
        show(state.copy(chapters = emptyList<Chapter>()))
        assertEquals("11:00 of 52:00", said())
        scrubber.performTouchInput { down(center) }
        dragTo(1_390_000)
        name.assertDoesNotExist()
        compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).assertIsDisplayed()
        scrubber.performTouchInput { up() }
    }

    @Test @Config(qualifiers = "w1280dp-h800dp-land")
    fun `on a tablet the name sits 8 dp over the thumbnail`() {
        show(state)
        scrubber.performTouchInput { down(center) }
        dragTo(1_390_000)
        val chip = name.getBoundsInRoot()
        val tile = compose.onNodeWithTag(SEEK_THUMBNAIL_TAG).getBoundsInRoot()
        assertAbout("8 dp above it", 8.dp, tile.top - chip.bottom)
        scrubber.performTouchInput { up() }
    }

    private fun assertAbout(message: String, expected: Dp, actual: Dp, within: Dp = 0.5.dp) =
        assertTrue("$message: expected $expected, was $actual", abs((expected - actual).value) <= within.value)
}
