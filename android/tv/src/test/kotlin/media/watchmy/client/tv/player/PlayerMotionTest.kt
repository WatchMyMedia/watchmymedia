package media.watchmy.client.tv.player

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PixelMap
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import media.watchmy.client.tv.turnAnimationsOff
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * What comes and goes over the video, stopped part of the way: what is on
 * the screen is measured there, as a slide or a fade that no longer ran
 * would leave everything else about it right.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PlayerMotionTest {
    @get:Rule val compose = createComposeRule()

    private var shown by mutableStateOf(true)
    private lateinit var reveal: Reveal

    /** A white square at the left that comes and goes as a panel does. */
    private fun show() {
        compose.setContent {
            MockupScale {
                Box(Modifier.fillMaxSize().background(Color.Black)) {
                    reveal = rememberReveal(shown, Slide.Panel)
                    Revealed(reveal) { Box(Modifier.size(SIZE.dp).background(Color.White).testTag("content")) }
                }
            }
        }
        compose.waitForIdle()
        compose.mainClock.autoAdvance = false
    }

    private fun turn(shown: Boolean, ms: Long) {
        compose.runOnUiThread { this.shown = shown }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }

    private fun screen() = compose.onRoot().captureToImage().toPixelMap()

    /** Where the square starts, along its middle. */
    private fun PixelMap.left() = (0 until width).firstOrNull { this[it, SIZE / 2].red > 0.05f }

    @Test fun `it slides out and fades, as a picture of what was there`() {
        show()
        assertEquals(0, screen().left())
        turn(false, ms = 60)
        assertTrue("on its way: ${reveal.away}", reveal.drawn && reveal.away > 0f && reveal.away < 1f)
        compose.onNodeWithTag("content").assertDoesNotExist()
        val going = screen()
        val left = going.left() ?: error("nothing of it is drawn")
        assertEquals("moved as far as it says", 64 * reveal.away, left.toFloat(), 2f)
        val light = going[left + SIZE / 2, SIZE / 2].red
        assertTrue("and fading: $light", light > 0.1f && light < 0.9f)

        turn(false, ms = 400)
        assertFalse(reveal.drawn)
        assertEquals(null, screen().left())
    }

    @Test fun `asked for again halfway, it turns round from where it is`() {
        show()
        turn(false, ms = 60)
        turn(true, ms = 0)
        compose.onNodeWithTag("content").assertExists()
        val turned = reveal.away
        assertTrue("it hadn't gone, and isn't back at once: $turned", turned > 0f && turned < 1f)
        assertEquals(64 * turned, screen().left()!!.toFloat(), 2f)
        turn(true, ms = 40)
        assertTrue("${reveal.away} is nearer its place than $turned", reveal.away > 0f && reveal.away < turned)
        turn(true, ms = 400)
        assertEquals(0f, reveal.away, 0f)
        assertEquals(0, screen().left())
    }

    @Test fun `with the TV's animations off nothing slides, out or in`() {
        turnAnimationsOff()
        show()
        turn(false, ms = 60)
        assertEquals(0f, reveal.away, 0f)
        assertTrue("still there or gone, in its place", screen().left() in listOf(0, null))
        turn(false, ms = 400)
        turn(true, ms = 40)
        assertEquals(0f, reveal.away, 0f)
        assertEquals(0, screen().left())
    }

    private companion object {
        const val SIZE = 200
    }
}
