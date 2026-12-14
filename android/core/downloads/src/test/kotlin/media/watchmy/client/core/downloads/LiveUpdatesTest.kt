package media.watchmy.client.core.downloads

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Which download's notification asks to be a Live Update. */
class LiveUpdatesTest {
    private var now = 1_800_000_000_000L
    private val live = LiveUpdates { now }

    @Test
    fun `a download the person just started is a Live Update for the whole of its run`() {
        val started = now - 5_000
        assertTrue(live.promote("d1", started, allowed = true))
        now += 30 * 60_000
        assertTrue("Still the same run, long after the minute", live.promote("d1", started, allowed = true))
    }

    @Test
    fun `one started more than a minute before it runs is plain progress`() {
        assertFalse("Waited its turn behind another", live.promote("d2", now - LiveUpdates.FRESH_MS - 1, allowed = true))
        assertTrue("Just inside the minute", live.promote("d3", now - LiveUpdates.FRESH_MS, allowed = true))
    }

    @Test
    fun `one the person didn't start, or nothing running, is plain progress`() {
        assertFalse("Not held here, or resumed by the app after a restart", live.promote("d1", null, allowed = true))
        assertFalse(live.promote(null, now, allowed = true))
    }

    @Test
    fun `a run that stops ends its Live Update, and the next run needs to be fresh`() {
        val started = now
        assertTrue(live.promote("d1", started, allowed = true))
        // Waiting for Wi-Fi: nothing runs.
        assertFalse(live.promote(null, started, allowed = true))
        now += 10 * 60_000
        assertFalse("Back on Wi-Fi by itself", live.promote("d1", started, allowed = true))
        assertTrue("Resumed by the person", live.promote("d1", now, allowed = true))
    }

    @Test
    fun `the next download in the queue is plain progress`() {
        assertTrue(live.promote("d1", now, allowed = true))
        now += 5 * 60_000
        assertFalse(live.promote("d2", now - 5 * 60_000, allowed = true))
    }

    @Test
    fun `nothing is asked while Android refuses Live Updates to the app`() {
        assertFalse(live.promote("d1", now, allowed = false))
        assertTrue("Turned back on during the run", live.promote("d1", now, allowed = true))
    }

    @Test
    fun `one the person swiped away is never asked for again`() {
        assertTrue(live.promote("d1", now, allowed = true))
        live.dismissed("d1")
        assertFalse(live.promote("d1", now, allowed = true))
        assertTrue("Another download still may", live.promote("d2", now, allowed = true))
    }
}
