package media.watchmy.client.tv.player

import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.dp
import media.watchmy.client.tv.turnAnimationsOff
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The one focus shape of a player's controls, on its way: it appears where
 * focus first is, glides to the next control, turns round in mid glide
 * without jumping, and with the TV's animations off is always there at once.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class ControlRingTest {
    @get:Rule val compose = createComposeRule()

    private lateinit var ring: ControlRing
    private val requesters = List(3) { FocusRequester() }
    private var width by mutableStateOf(100.dp)

    /** Three controls in a row, a tenth of a screen each, with focus on the first. */
    private fun show() {
        compose.setContent { Controls() }
        focus(0)
        compose.waitForIdle()
    }

    @Composable
    private fun Controls() {
        ring = rememberControlRing(RingLook.Control)
        Row(Modifier.focusGroup().controlRing(ring), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
            requesters.forEach { requester -> RingTarget(ring, onClick = {}, modifier = Modifier.focusRequester(requester)) { Box(Modifier.size(width, 40.dp)) } }
        }
    }

    private fun focus(i: Int) = compose.runOnUiThread { requesters[i].requestFocus() }

    private fun left() = compose.runOnUiThread { ring.shape?.left ?: error("the shape isn't drawn") }

    /** Where control [i]'s left edge is. */
    private fun edge(i: Int) = with(compose.density) { ((width + 20.dp) * i).toPx() }

    private fun frames(n: Int) = repeat(n) {
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()
    }

    @Test fun `it appears in place, then glides to the next control`() {
        compose.mainClock.autoAdvance = false
        compose.setContent { Controls() }
        frames(2)
        focus(0)
        frames(3)
        assertEquals("nothing to come from, so no glide", edge(0), left(), 0.5f)
        frames(30)

        focus(1)
        frames(4)
        val onTheWay = left()
        assertTrue("$onTheWay is between the two", onTheWay > edge(0) && onTheWay < edge(1))
        compose.mainClock.advanceTimeBy(GLIDE_MS + 50L)
        assertEquals(edge(1), left(), 0.5f)
    }

    @Test fun `a key in mid glide turns it round from where it is`() {
        show()
        compose.mainClock.autoAdvance = false
        focus(1)
        frames(4)
        val turned = left()
        focus(0)
        frames(2)
        val after = left()
        assertTrue("it goes on from $turned, not from an end: $after", after in edge(0)..edge(1) && after != edge(0))
        compose.mainClock.advanceTimeBy(GLIDE_MS + 50L)
        assertEquals(edge(0), left(), 0.5f)

        // And one that goes on past the next control never stops at it.
        focus(1)
        frames(2)
        focus(2)
        compose.mainClock.advanceTimeBy(GLIDE_MS + 50L)
        assertEquals(edge(2), left(), 0.5f)
    }

    @Test fun `a control that grows takes it along with no glide`() {
        show()
        compose.mainClock.autoAdvance = false
        compose.runOnUiThread { width = 140.dp }
        frames(3)
        val shape = compose.runOnUiThread { ring.shape }
        assertNotNull(shape)
        assertEquals(with(compose.density) { 140.dp.toPx() }, shape!!.width, 0.5f)
    }

    @Test fun `with the TV's animations off it is at once where focus is`() {
        turnAnimationsOff()
        show()
        compose.mainClock.autoAdvance = false
        focus(2)
        frames(2)
        assertEquals(edge(2), left(), 0.5f)
    }
}
