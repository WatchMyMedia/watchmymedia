package media.watchmy.client.model

import org.junit.Assert.assertEquals
import org.junit.Test

/** Long words in a panel or sheet: which edges fade, and where Up and Down take them on a TV. */
class LongTextTest {
    @Test
    fun `nothing fades when everything fits`() {
        assertEquals(FadeEdges.None, fadeEdges(offset = 0, max = 0))
        assertEquals(FadeEdges.None, fadeEdges(offset = 0, max = -4))
    }

    @Test
    fun `the bottom fades while there is more below, the top while there is more above`() {
        assertEquals(FadeEdges(top = false, bottom = true), fadeEdges(offset = 0, max = 500))
        assertEquals(FadeEdges(top = true, bottom = true), fadeEdges(offset = 200, max = 500))
        assertEquals(FadeEdges(top = true, bottom = false), fadeEdges(offset = 500, max = 500))
    }

    @Test
    fun `Down moves six tenths of what is visible, and stops at the end`() {
        assertEquals(ReadMove.To(240), readMove(down = true, offset = 0, max = 1000, visible = 400))
        assertEquals(ReadMove.To(480), readMove(down = true, offset = 240, max = 1000, visible = 400))
        assertEquals(ReadMove.To(1000), readMove(down = true, offset = 900, max = 1000, visible = 400))
    }

    @Test
    fun `Down at the end leaves for the button focus came from`() {
        assertEquals(ReadMove.LeaveDown, readMove(down = true, offset = 1000, max = 1000, visible = 400))
        // A body that stopped overflowing under focus leaves at once.
        assertEquals(ReadMove.LeaveDown, readMove(down = true, offset = 0, max = 0, visible = 400))
    }

    @Test
    fun `Up moves back the same step, stops at the top, and leaves from there`() {
        assertEquals(ReadMove.To(760), readMove(down = false, offset = 1000, max = 1000, visible = 400))
        assertEquals(ReadMove.To(0), readMove(down = false, offset = 100, max = 1000, visible = 400))
        assertEquals(ReadMove.LeaveUp, readMove(down = false, offset = 0, max = 1000, visible = 400))
    }

    @Test
    fun `an offset past either end counts as that end`() {
        assertEquals(ReadMove.LeaveDown, readMove(down = true, offset = 1200, max = 1000, visible = 400))
        assertEquals(ReadMove.LeaveUp, readMove(down = false, offset = -10, max = 1000, visible = 400))
    }

    @Test
    fun `a body too short to see still moves`() {
        assertEquals(ReadMove.To(1), readMove(down = true, offset = 0, max = 1000, visible = 0))
    }
}
