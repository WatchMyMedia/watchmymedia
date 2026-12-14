package media.watchmy.client.core.playback

import media.watchmy.client.core.playback.player.PlayerFailure
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlayState
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamProtocol
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * A held scrubber: the picture follows it in Media3's scrubbing mode where
 * seeks are quick (direct play, a download), the play holds what it shows
 * and does until the release, and the release lands exactly where the
 * scrubber was let go.
 */
class ScrubbingTest {
    private val h = Harness()

    @After
    fun tearDown() = h.release()

    private val request = PlayRequest(1, 0, "Harbor Lights")

    private fun direct() = h.start(request, decision(protocol = StreamProtocol.File))

    @Test
    fun `on direct play the picture follows the scrubber, and the release lands where it was let go`() {
        direct()
        h.advance(60_000)
        val reports = h.gateway.reports.size
        h.controller.scrub(10 * MIN)
        h.run()
        assertTrue("In scrubbing mode while held", h.player.scrubbing)
        h.controller.scrub(12 * MIN)
        h.controller.scrub(11 * MIN)
        h.run()
        assertEquals(listOf(10 * MIN, 12 * MIN, 11 * MIN), h.player.seeks)
        // Held for a while: no heartbeat, and the play is still where the scrub began.
        h.advance(30_000)
        assertEquals(reports, h.gateway.reports.size)
        assertEquals(60_000L, h.progress.positionMs)

        h.controller.seekTo(11 * MIN + 500)
        h.run()
        assertFalse("Off once let go", h.player.scrubbing)
        assertEquals(11 * MIN + 500, h.player.seeks.last())
        assertEquals(11 * MIN + 500, h.progress.positionMs)
        assertEquals(PlayerStatus.Playing, h.state.status)
        // The landed seek is reported at once, as any seek's is.
        assertEquals(11 * MIN + 500, h.gateway.reports.last().positionMs)
        h.advance(10_000)
        assertEquals(11 * MIN + 10_500, h.progress.positionMs)
    }

    @Test
    fun `dragging through the credits and the end neither marks it watched nor leaves`() {
        direct()
        h.controller.scrub(47 * MIN)
        h.controller.scrub(50 * MIN)
        h.run()
        h.player.end()
        h.advance(5_000)
        assertTrue(h.watchNext.removals.isEmpty())
        assertTrue(h.events.isEmpty())
        assertTrue(h.gateway.reports.none { it.state == PlayState.Stopped })

        h.controller.seekTo(20 * MIN)
        h.run()
        assertEquals(PlayerStatus.Playing, h.state.status)
        assertEquals(20 * MIN, h.progress.positionMs)
        assertTrue("Still not watched", h.watchNext.removals.isEmpty())
    }

    @Test
    fun `a cancelled drag goes back to where the scrub began`() {
        direct()
        h.advance(60_000)
        h.controller.scrub(30 * MIN)
        h.run()
        h.controller.cancelScrub()
        h.run()
        assertFalse(h.player.scrubbing)
        assertEquals(60_000L, h.player.seeks.last())
        assertEquals(60_000L, h.progress.positionMs)
    }

    @Test
    fun `a download follows the scrubber too`() {
        h.start(request, decision().copy(isOffline = true))
        h.controller.scrub(5 * MIN)
        h.run()
        assertTrue(h.player.scrubbing)
        assertEquals(listOf(5 * MIN), h.player.seeks)
    }

    @Test
    fun `a server's HLS stream only seeks on the release, as before`() {
        h.start(request, decision())
        h.controller.scrub(10 * MIN)
        h.controller.scrub(12 * MIN)
        h.run()
        assertFalse(h.player.scrubbing)
        assertTrue("No seek a segment at a time on the server", h.player.seeks.isEmpty())
        h.controller.seekTo(12 * MIN)
        h.run()
        assertEquals(listOf(12 * MIN), h.player.seeks)
        assertFalse(h.player.scrubbing)
    }

    @Test
    fun `a player that can't scrub only seeks on the release`() {
        h.player.canScrub = false
        direct()
        h.controller.scrub(10 * MIN)
        h.run()
        assertFalse(h.player.scrubbing)
        assertTrue(h.player.seeks.isEmpty())
    }

    @Test
    fun `leaving the app with the scrubber held goes back to where it began`() {
        direct()
        h.advance(60_000)
        h.controller.scrub(30 * MIN)
        h.run()
        h.visibility.set(false)
        h.run()
        assertFalse(h.player.scrubbing)
        assertEquals(60_000L, h.gateway.reports.last().positionMs)
    }

    @Test
    fun `a failure ends the scrub and is handled as any other`() {
        direct()
        h.controller.scrub(30 * MIN)
        h.run()
        h.player.fail(PlayerFailure(PlayerFailure.Kind.Network, "gone"))
        h.run()
        assertFalse(h.player.scrubbing)
        // Loaded again from where the player got to, as after any network failure.
        assertEquals(2, h.player.loads.size)
        assertEquals(30 * MIN, h.player.loads.last().startPositionMs)
        assertEquals(PlayerStatus.Playing, h.state.status)
    }
}
