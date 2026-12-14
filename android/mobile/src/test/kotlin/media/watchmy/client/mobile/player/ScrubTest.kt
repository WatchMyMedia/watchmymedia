package media.watchmy.client.mobile.player

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.click
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performTouchInput
import media.watchmy.client.fake.FakeAppServices
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.ui.ProvideAppServices
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * A held scrubber on the phone player tells the player each position, so the
 * picture can follow it, and the release seeks to the position last shown;
 * a tap still only seeks.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w915dp-h412dp-land")
class ScrubTest {
    @get:Rule val compose = createComposeRule()

    private val scrubs = mutableListOf<Long>()
    private val seeks = mutableListOf<Long>()
    private var cancels = 0
    private val actions = ControlsActions(
        onBack = {}, onTogglePlay = {}, onSeekBy = {}, onSeekTo = { seeks += it }, onScrubbing = {}, onPicker = {},
        onPictureInPicture = null, onToggleRotationLock = {}, onPlayNext = {},
        onScrub = { scrubs += it }, onScrubCancel = { cancels++ },
    )

    private val state = PlayerUiState(status = PlayerStatus.Playing, title = "Harbor Lights", durationMs = 3_120_000)

    private fun show() = compose.setContent {
        ProvideAppServices(FakeAppServices()) {
            PlayerControls(state, progress = { PlaybackProgress(660_000, 3_120_000, 30_000) }, rotationLocked = false, actions = actions)
        }
    }

    private val scrubber get() = compose.onNodeWithContentDescription("Seek")

    @Test fun `a held drag reports each position and the release seeks to the last`() {
        show()
        scrubber.performTouchInput {
            down(center)
            moveBy(Offset(60f, 0f))
            moveBy(Offset(60f, 0f))
        }
        compose.waitForIdle()
        assertTrue("Reported as it moves", scrubs.size >= 2)
        assertTrue("Moving on", scrubs.zipWithNext().all { (a, b) -> b >= a })
        assertTrue("No seek while held", seeks.isEmpty())

        scrubber.performTouchInput { up() }
        compose.waitForIdle()
        assertEquals("Lands where the scrubber showed", listOf(scrubs.last()), seeks)
        assertEquals(0, cancels)
    }

    @Test fun `a tap seeks without a scrub`() {
        show()
        scrubber.performTouchInput { click(center) }
        compose.waitForIdle()
        assertEquals(1, seeks.size)
        assertTrue(scrubs.isEmpty())
    }
}
