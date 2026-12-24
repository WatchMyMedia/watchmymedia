package media.watchmy.client.core.playback

import media.watchmy.client.core.playback.player.PlayerFault
import media.watchmy.client.model.LogEvent
import media.watchmy.client.model.LogEvent.Kind
import media.watchmy.client.model.LogEvent.Track
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the collector keeps of what a player tells it, and what a report takes. The controllers' use of it is in their own tests. */
class LogEventsTest {
    private var now = 1_000_000L
    private var wall = 5_000_000L
    private var at: Long? = 60_000

    private val clock = object : Clock {
        override fun elapsedMs() = now

        override fun wallMs() = wall
    }

    private fun make(shownAt: Long? = 0, tookMs: Long? = null, status: PlayerStatus = PlayerStatus.Playing) = LogEvents(clock, shownAt, tookMs, status) { at }

    /** A play that shows its picture, whose server asks. */
    private fun asked(shownAt: Long? = 0, tookMs: Long? = null, status: PlayerStatus = PlayerStatus.Playing): LogEvents =
        checkNotNull(heard(null, asks = true, told = null) { make(shownAt, tookMs, status) })

    private fun LogEvents.told(last: Boolean = false): List<LogEvent> = checkNotNull(take(last)).events

    private fun LogEvents.kinds(last: Boolean = false) = told(last).map { it.kind to it.tookMs }

    private fun LogEvents.errors(last: Boolean = false) = told(last).filter { it.kind == Kind.Error }.map { it.code to it.recovered }

    private fun LogEvents.plays() = sees(PlayerStatus.Playing)

    private fun fault(code: String, words: String? = null) = PlayerFault(code, words)

    // --- when events are sent ---

    @Test
    fun `nothing is made until an answer asks`() {
        var made = 0
        for (asks in listOf(false, null)) assertNull(heard(null, asks, null) { made++; make() })
        assertEquals(0, made)
        assertTrue(heard(null, true, null) { made++; make() } != null)
        assertEquals(1, made)
    }

    @Test
    fun `every report has a list while it is asked, empty when nothing happened`() {
        val log = asked()
        assertEquals(emptyList<LogEvent>(), log.told())
        log.jumped(0, 5_000)
        now += 1_000
        assertSame(log, heard(log, true, null) { error("one is enough") })
        assertEquals(1, log.told().size)
        assertEquals(emptyList<LogEvent>(), log.told())
    }

    @Test
    fun `an answer that no longer asks lets go of everything`() {
        val log = asked()
        log.jumped(0, 5_000)
        assertNull(heard(log, false, null) { make() })
        assertEquals(emptyList<LogEvent>(), asked().told())
    }

    @Test
    fun `a report takes 20, the oldest first, and the rest go with the next`() {
        val log = asked()
        for (i in 1..45) { log.jumped(0, i * 10_000L); now += 1_000 }
        val sent = List(4) { log.told() }
        assertEquals(listOf(20, 20, 5, 0), sent.map { it.size })
        assertEquals((1..45).map { it * 10_000L }, sent.flatten().map { it.toMs })
    }

    @Test
    fun `60 are held at most, and the newest is left out`() {
        val log = asked()
        for (i in 1..90) { log.jumped(0, i * 10_000L); now += 1_000 }
        assertEquals((1..60).map { it * 10_000L }, List(5) { log.told() }.flatten().map { it.toMs })
    }

    @Test
    fun `what a failed report took is kept, and the next report goes without events`() {
        val log = asked()
        log.jumped(0, 5_000)
        now += 2_000
        val lost = log.take()
        log.sees(PlayerStatus.Playing)
        log.jumped(5_000, 9_000)
        assertSame(log, heard(log, null, lost) { error("none") })
        assertNull("A server put back to a version that refuses events answers this one", log.take())
        heard(log, true, null) { error("none") }
        now += 3_000
        assertEquals(
            listOf(LogEvent(Kind.Jumped, agoMs = 5_000, positionMs = 0, toMs = 5_000), LogEvent(Kind.Jumped, agoMs = 3_000, positionMs = 5_000, toMs = 9_000)),
            log.told(),
        )
    }

    @Test
    fun `what failed reports took goes back in the order it happened, whichever fails first`() {
        val log = asked()
        val lost = (1..3).map { log.jumped(0, it * 10_000L); now += 1_000; checkNotNull(log.take()) }
        log.jumped(0, 40_000)
        now += 1_000
        listOf(0, 2, 1).forEach { lost[it].back() }
        assertEquals(listOf(10_000L to 4_000L, 20_000L to 3_000L, 30_000L to 2_000L, 40_000L to 1_000L), log.told().map { it.toMs to it.agoMs })
    }

    @Test
    fun `no more than the limit are held when a failed report's come back`() {
        val log = asked()
        for (i in 1..60) { log.jumped(0, i * 10_000L); now += 1_000 }
        val lost = checkNotNull(log.take())
        for (i in 1..20) { log.jumped(0, i * 7_000L); now += 1_000 }
        lost.back()
        val held = List(5) { log.told() }.flatten()
        assertEquals(60, held.size)
        assertEquals(10_000L, held.first().toMs)
    }

    @Test
    fun `how long ago is counted from the report, on the clock that only goes forward`() {
        val log = asked()
        log.waiting()
        now += 2_000
        wall = 9_000_000_000
        log.plays()
        wall = 10
        now += 500
        assertEquals(listOf(LogEvent(Kind.Waited, agoMs = 500, tookMs = 2_000, positionMs = 60_000)), log.told())
    }

    @Test
    fun `the channel that follows is asked as this one was, and has nothing of it`() {
        val log = asked()
        log.jumped()
        now += 2_000
        assertEquals(emptyList<LogEvent>(), log.next().told())
        log.asked = false
        assertNull(log.next().take())
    }

    // --- started ---

    @Test
    fun `the first picture is told once, and no wait before it`() {
        val log = asked(shownAt = null)
        log.waiting()
        now += 900
        log.showed(3_100, PlayerStatus.Playing)
        now += 200
        log.showed(3_100, PlayerStatus.Playing)
        log.plays()
        assertEquals(listOf(LogEvent(Kind.Started, agoMs = 200, tookMs = 3_100)), log.told())
    }

    @Test
    fun `a first picture just before the server asks is told, and not one long before or untimed`() {
        assertEquals(listOf(LogEvent(Kind.Started, agoMs = 9_000, tookMs = 2_400)), asked(shownAt = now - 9_000, tookMs = 2_400).told())
        assertEquals(emptyList<LogEvent>(), asked(shownAt = now - 60_000, tookMs = 2_400).told())
        assertEquals("Playback waited for the viewer", emptyList<LogEvent>(), asked(shownAt = now - 100).told())
    }

    // --- waited ---

    @Test
    fun `a wait is told once it is over, with where, and not under half a second`() {
        val log = asked()
        log.waiting()
        now += 499
        log.plays()
        log.waiting()
        at = 61_000
        now += 300
        log.waiting() // still the same one
        now += 700
        assertEquals(emptyList<LogEvent>(), log.told())
        log.plays()
        now += 50
        assertEquals(listOf(LogEvent(Kind.Waited, agoMs = 50, tookMs = 1_000, positionMs = 60_000)), log.told())
    }

    @Test
    fun `a wait says when it was for a jump, and not once the picture has moved since`() {
        val log = asked()
        log.jumped(60_000, 90_000)
        now += 100
        at = 90_000
        log.waiting()
        now += 2_000
        log.plays()
        now += 1_000
        log.waiting()
        now += 800
        log.plays()
        assertEquals(
            listOf(Triple(2_000L, 90_000L, true), Triple(800L, 90_000L, null)),
            log.told().filter { it.kind == Kind.Waited }.map { Triple(it.tookMs, it.positionMs, it.afterJump) },
        )
    }

    @Test
    fun `a wait for where one jump went is for where the next goes, and one before any jump stays where it was`() {
        val log = asked()
        log.jumped(60_000, 70_000)
        log.waiting()
        now += 300
        log.jumped(70_000, 90_000)
        now += 2_000
        log.plays()
        log.waiting()
        now += 2_000
        log.jumped(60_000, 5_000)
        now += 500
        log.plays()
        assertEquals(
            listOf(Triple(2_300L, 90_000L, true), Triple(2_500L, 60_000L, null)),
            log.told(last = true).filter { it.kind == Kind.Waited }.map { Triple(it.tookMs, it.positionMs, it.afterJump) },
        )
    }

    @Test
    fun `a jump explains a wait that begins within ten seconds`() {
        fun after(ms: Long): LogEvent {
            val log = asked()
            log.jumped(60_000, 90_000)
            now += ms
            log.waiting()
            now += 700
            return log.told(last = true).last()
        }
        assertEquals(true, after(9_999).afterJump)
        assertNull(after(10_000).afterJump)
    }

    @Test
    fun `a wait ends at a pause, at the end and at the play's last report`() {
        for (over in listOf(PlayerStatus.Paused, PlayerStatus.Ended, PlayerStatus.Error)) {
            val log = asked()
            log.sees(PlayerStatus.Buffering)
            now += 700
            log.sees(over)
            log.sees(PlayerStatus.Buffering)
            now += 600
            assertEquals(listOf(Kind.Waited to 700L, Kind.Waited to 600L), log.kinds(last = true))
        }
    }

    @Test
    fun `a wait ends when playback stops on an error, and the time after it is none`() {
        val log = asked()
        log.waiting()
        now += 2_000
        log.error(fault("x"), AfterError.Stopped)
        log.sees(PlayerStatus.Error)
        now += 300_000
        assertEquals(listOf(Kind.Waited to 2_000L, Kind.Error to null), log.kinds(last = true))
    }

    @Test
    fun `a wait under way when the server first asks isn't told, and the next one is`() {
        for (status in listOf(PlayerStatus.Buffering, PlayerStatus.Loading)) {
            val log = asked(status = status)
            log.sees(status)
            now += 3_000
            log.plays()
            log.waiting()
            now += 800
            log.plays()
            assertEquals(listOf(Kind.Waited to 800L), log.kinds())
        }
    }

    @Test
    fun `a first picture that stands still while the rest loads is a wait`() {
        val log = asked(shownAt = null, status = PlayerStatus.Loading)
        log.sees(PlayerStatus.Loading)
        now += 2_000
        log.showed(2_000, PlayerStatus.Loading)
        now += 1_500
        log.plays()
        assertEquals(listOf(Kind.Started to 2_000L, Kind.Waited to 1_500L), log.kinds())
    }

    @Test
    fun `a moment of ready that doesn't move is the same wait, and one that does ended it when it began`() {
        val log = asked()
        log.waiting()
        repeat(4) {
            now += 250
            log.sees(PlayerStatus.Playing, moved = false)
            now += 250
            log.sees(PlayerStatus.Buffering)
        }
        assertEquals(emptyList<LogEvent>(), log.told())
        now += 250
        log.sees(PlayerStatus.Playing, moved = false)
        now += 500
        log.plays()
        assertEquals(listOf(LogEvent(Kind.Waited, agoMs = 500, tookMs = 2_250, positionMs = 60_000)), log.told())
    }

    // --- jumped ---

    @Test
    fun `quick presses are one jump, and one that goes nowhere is none`() {
        val log = asked()
        log.jumped(60_000, 60_400)
        now += 5_000
        log.jumped(60_000, 70_000)
        now += 300
        log.jumped(70_000, 80_000)
        now += 300
        log.jumped(80_000, 90_000)
        now += 5_000
        log.jumped(95_000, 20_000)
        now += 5_000
        // Forward and back again.
        log.jumped(20_000, 30_000)
        now += 300
        log.jumped(30_000, 20_000)
        now += 1_000
        assertEquals(
            listOf(LogEvent(Kind.Jumped, agoMs = 11_300, positionMs = 60_000, toMs = 90_000), LogEvent(Kind.Jumped, agoMs = 6_300, positionMs = 95_000, toMs = 20_000)),
            log.told(),
        )
    }

    @Test
    fun `a jump just made waits for the next report, unless that was the last`() {
        val log = asked()
        log.quality(StreamQuality.Auto, StreamQuality.Hd, PICKED)
        log.jumped(60_000, 70_000)
        assertEquals("A seek is reported at once", listOf(Kind.Quality), log.told().map { it.kind })
        now += 300
        log.jumped(70_000, 80_000)
        assertEquals(emptyList<LogEvent>(), log.told())
        now += 1_000
        assertEquals(listOf(LogEvent(Kind.Jumped, agoMs = 1_000, positionMs = 60_000, toMs = 80_000)), log.told())
        log.jumped(80_000, 90_000)
        assertEquals(listOf(LogEvent(Kind.Jumped, positionMs = 80_000, toMs = 90_000)), log.told(last = true))
    }

    @Test
    fun `a channel only goes back to live, and has no places`() {
        at = null
        val log = asked()
        log.jumped()
        log.jumped()
        log.waiting()
        now += 1_500
        log.plays()
        assertEquals(listOf(LogEvent(Kind.Jumped, agoMs = 1_500), LogEvent(Kind.Waited, tookMs = 1_500, afterJump = true)), log.told())
    }

    // --- quality and tracks ---

    @Test
    fun `a change of quality is in the menu's words, with why when it is known`() {
        val log = asked()
        log.quality(StreamQuality.Auto, StreamQuality.Hd, PICKED)
        log.quality(StreamQuality.Original, StreamQuality.Uhd, "Raised to 4K for your connection.")
        log.quality(StreamQuality.FullHd, StreamQuality.Hd)
        log.quality(StreamQuality.Hd, StreamQuality.Hd, PICKED)
        log.quality(null, StreamQuality.Hd)
        log.quality(StreamQuality.Hd, null)
        assertEquals(
            listOf(
                LogEvent(Kind.Quality, from = "Automatic", to = "720p", why = "picked in the player"),
                LogEvent(Kind.Quality, from = "Original", to = "4K", why = "Raised to 4K for your connection."),
                LogEvent(Kind.Quality, from = "1080p", to = "720p"),
            ),
            log.told(),
        )
    }

    @Test
    fun `a track is told when it changes, once it is listed, and off for no subtitles`() {
        val log = asked()
        log.track(Track.Sound, 1, "English · EAC3 5.1")
        log.track(Track.Subtitles, null, null)
        assertEquals("As it was when the server asked", emptyList<LogEvent>(), log.told())
        repeat(3) { log.track(Track.Sound, 2, "French · AC3 5.1") }
        log.track(Track.Subtitles, "d12", null) // downloaded, and not in the list yet
        log.track(Track.Subtitles, "d12", "English")
        log.track(Track.Subtitles, null, null)
        assertEquals(
            listOf(
                LogEvent(Kind.Track, track = Track.Sound, to = "French · AC3 5.1"),
                LogEvent(Kind.Track, track = Track.Subtitles, to = "English"),
                LogEvent(Kind.Track, track = Track.Subtitles, to = "off"),
            ),
            log.told(),
        )
    }

    // --- errors ---

    @Test
    fun `an error has the player's code and words, and where playback stopped`() {
        val log = asked()
        log.error(fault("ERROR_CODE_DECODING_FAILED", "no frame"), AfterError.Stopped)
        log.error(null, AfterError.Stopped)
        assertEquals(listOf(LogEvent(Kind.Error, positionMs = 60_000, code = "ERROR_CODE_DECODING_FAILED", message = "no frame", recovered = false)), log.told())
    }

    @Test
    fun `an error tried again is told once, without recovered, and as got past only once that is known`() {
        val log = asked()
        assertTrue(log.loadFailed(fault("BAD_STATUS", "HTTP 500")))
        now += 1_000
        assertEquals(listOf(LogEvent(Kind.Error, agoMs = 1_000, positionMs = 60_000, code = "BAD_STATUS", message = "HTTP 500")), log.told())
        repeat(18) { now += 5_000; assertFalse(log.loadFailed(fault("BAD_STATUS"))) }
        assertEquals(emptyList<LogEvent>(), log.told())
        // Got past, the next is another. That one is known to be got past before it is sent.
        log.gotPast("BAD_STATUS")
        log.loadFailed(fault("BAD_STATUS"))
        log.loadFailed(fault("TIMEOUT"))
        log.gotPast("BAD_STATUS")
        assertEquals(listOf("BAD_STATUS" to true, "TIMEOUT" to null), log.errors())
    }

    @Test
    fun `an error got past after its report failed is told so with the next`() {
        val log = asked()
        log.loadFailed(fault("BAD_STATUS"))
        val lost = checkNotNull(log.take())
        log.gotPast("BAD_STATUS")
        lost.back()
        assertEquals(listOf("BAD_STATUS" to true), log.errors())
    }

    @Test
    fun `the player's own tries begin no wait, and the picture moving again is what gets past them`() {
        val log = asked()
        log.plays()
        log.loadFailed(fault("BAD_STATUS"))
        now += 3_000
        log.plays() // with what it has
        assertEquals(listOf(LogEvent(Kind.Error, agoMs = 3_000, positionMs = 60_000, code = "BAD_STATUS")), log.told())
        log.loadFailed(fault("TIMEOUT"))
        log.waiting()
        now += 2_000
        log.plays()
        assertEquals(listOf(Triple(Kind.Error, null, true), Triple(Kind.Waited, 2_000L, null)), log.told().map { Triple(it.kind, it.tookMs, it.recovered) })
        assertTrue("It is a new one from here", log.loadFailed(fault("BAD_STATUS")))
    }

    @Test
    fun `playing on after a pause forgets an error without calling it got past, unless the app had loaded the stream again`() {
        val log = asked()
        log.plays()
        log.loadFailed(fault("BAD_STATUS"))
        log.paused()
        now += 5_000
        log.plays()
        assertTrue("The same one from here on is another", log.loadFailed(fault("BAD_STATUS")))
        assertEquals(listOf("BAD_STATUS" to null, "BAD_STATUS" to null), log.errors())
        log.paused()
        log.plays()
        log.loadFailed(fault("BAD_STATUS"))
        log.paused()
        log.plays()
        log.error(fault("BAD_STATUS"), AfterError.Stopped)
        assertEquals("and so is the one playback stops on", listOf("BAD_STATUS" to null, "BAD_STATUS" to false), log.errors())
        log.plays()
        log.error(fault("DECODING_FAILED"), AfterError.Reloaded)
        now += 100
        log.paused()
        now += 5_000
        log.plays()
        assertEquals(listOf("DECODING_FAILED" to true), log.errors())
        log.gaveUp()
        assertEquals("Playback stopped later isn't for it", emptyList<Pair<String?, Boolean?>>(), log.errors())
    }

    @Test
    fun `jumping away from an error isn't getting past it, and the same one where it went is another`() {
        val log = asked()
        log.loadFailed(fault("BAD_STATUS"))
        log.waiting()
        now += 2_000
        log.jumped(60_000, 5_000)
        now += 100
        log.plays()
        assertEquals(listOf(Kind.Error to null, Kind.Jumped to null, Kind.Waited to null), log.told(last = true).map { it.kind to it.recovered })
        log.loadFailed(fault("BAD_STATUS"))
        log.jumped(5_000, 90_000)
        at = 90_000
        log.loadFailed(fault("BAD_STATUS"))
        assertEquals(listOf(Kind.Error to 60_000L, Kind.Jumped to 5_000L, Kind.Error to 90_000L), log.told(last = true).map { it.kind to it.positionMs })
    }

    @Test
    fun `a wait that a jump explains gets past no error but the one the app loaded the stream again for`() {
        val waits = listOf<Pair<String, LogEvents.() -> Unit>>(
            "for where it went" to { jumped(60_000, 90_000); waiting() },
            "that it ended" to { waiting(); jumped(60_000, 90_000) },
        )
        for ((wait, begin) in waits) for (log in listOf(asked(), asked(status = PlayerStatus.Buffering))) {
            log.begin()
            log.loadFailed(fault("BAD_STATUS"))
            now += 2_000
            log.plays()
            assertTrue("What failed in a wait $wait may still be to come", log.loadFailed(fault("BAD_STATUS")))
            assertEquals(wait, listOf("BAD_STATUS" to null, "BAD_STATUS" to null), log.errors())
            log.waiting()
            now += 2_000
            log.plays()
            log.begin()
            log.loadFailed(fault("BAD_STATUS"))
            log.error(fault("TIMEOUT"), AfterError.Reloaded)
            now += 2_000
            log.plays()
            assertEquals(wait, listOf("BAD_STATUS" to null, "TIMEOUT" to true), log.errors())
            // The picture has moved since: the next wait is one as any other.
            log.loadFailed(fault("BAD_STATUS"))
            log.waiting()
            now += 2_000
            log.plays()
            assertEquals(wait, listOf("BAD_STATUS" to true), log.errors())
        }
    }

    @Test
    fun `while the app loads the stream again the picture waits, and it is got past once that plays`() {
        val log = asked()
        log.plays()
        log.error(fault("TIMEOUT"), AfterError.Reloaded)
        now += 4_000
        log.plays()
        assertEquals(
            listOf(LogEvent(Kind.Error, agoMs = 4_000, positionMs = 60_000, code = "TIMEOUT", recovered = true), LogEvent(Kind.Waited, tookMs = 4_000, positionMs = 60_000)),
            log.told(),
        )
    }

    @Test
    fun `a stream the app loads again while it is paused keeps nobody waiting, until it is to play`() {
        for (log in listOf(asked().apply { sees(PlayerStatus.Paused) }, asked(status = PlayerStatus.Paused))) {
            log.error(fault("TIMEOUT"), AfterError.Reloaded)
            now += 60_000
            assertEquals("The last report ends a wait, and there is none", listOf(Kind.Error to null), log.kinds(last = true))
            log.sees(PlayerStatus.Buffering)
            now += 1_500
            log.plays()
            assertEquals("Played again, it waits as any other", listOf(Kind.Waited to 1_500L), log.kinds())
            log.sees(PlayerStatus.Paused)
            log.plays()
            log.error(fault("TIMEOUT"), AfterError.Reloaded)
            now += 700
            assertEquals("and so does one loaded again while it plays", listOf(Kind.Error to null, Kind.Waited to 700L), log.kinds(last = true))
        }
    }

    @Test
    fun `the first picture coming is getting past an error before it`() {
        for (then in listOf(AfterError.Retried, AfterError.Reloaded)) for (status in listOf(PlayerStatus.Playing, PlayerStatus.Loading)) {
            val log = asked(shownAt = null)
            log.error(fault("TIMEOUT"), then)
            now += 1_000
            log.showed(4_000, status)
            assertEquals("$then $status", listOf(Kind.Error to true, Kind.Started to null), log.told().map { it.kind to it.recovered })
        }
    }

    @Test
    fun `a wait already under way when the server first asks gets past an error in it as any other does`() {
        val log = asked(status = PlayerStatus.Buffering)
        log.loadFailed(fault("TIMEOUT"))
        now += 1_000
        log.plays()
        assertEquals(listOf(LogEvent(Kind.Error, agoMs = 1_000, positionMs = 60_000, code = "TIMEOUT", recovered = true)), log.told())
    }

    @Test
    fun `an error playback stops on in the end is told as that alone, unless it was sent before`() {
        val log = asked()
        log.loadFailed(fault("BAD_STATUS"))
        now += 9_000
        log.error(fault("BAD_STATUS"), AfterError.Stopped)
        assertEquals(listOf(LogEvent(Kind.Error, positionMs = 60_000, code = "BAD_STATUS", recovered = false)), log.told())
        log.error(fault("BAD_STATUS"), AfterError.Reloaded)
        assertEquals(listOf("BAD_STATUS" to null), log.errors())
        log.error(fault("BAD_STATUS"), AfterError.Stopped)
        assertEquals(listOf("BAD_STATUS" to false), log.errors())
    }

    @Test
    fun `the app giving up on loading the stream again stops playback on the error it was for`() {
        val log = asked()
        log.loadFailed(fault("BAD_STATUS"))
        log.error(fault("TIMEOUT"), AfterError.Reloaded)
        now += 3_000
        log.gaveUp()
        now += 1_000
        assertEquals(
            listOf(
                LogEvent(Kind.Error, agoMs = 4_000, positionMs = 60_000, code = "BAD_STATUS"),
                LogEvent(Kind.Waited, agoMs = 1_000, tookMs = 3_000, positionMs = 60_000),
                LogEvent(Kind.Error, agoMs = 1_000, positionMs = 60_000, code = "TIMEOUT", recovered = false),
            ),
            log.told(),
        )
        // Once is enough, and with nothing being loaded again it was no player's error.
        log.gaveUp()
        assertEquals(emptyList<LogEvent>(), log.told())
    }

    @Test
    fun `long words are cut between words, and a code to its length`() {
        val log = asked()
        log.error(fault("x", "word ".repeat(98) + "https://films.example/a/" + "b".repeat(400)), AfterError.Stopped)
        log.error(fault("y".repeat(300), "z".repeat(900)), AfterError.Stopped)
        val (first, second) = log.told()
        assertEquals("word ".repeat(98).trim(), first.message)
        assertEquals(100 to 500, second.code?.length to second.message?.length)
    }

    @Test
    fun `an error with a long code is got past by that code`() {
        val log = asked()
        log.loadFailed(fault("y".repeat(300)))
        log.gotPast("y".repeat(300))
        assertEquals(listOf("y".repeat(100) to true), log.errors())
    }

    @Test
    fun `no place is before the start, and nothing is said in blank words`() {
        val log = asked()
        at = -40
        log.error(fault("x", "  "), AfterError.Stopped)
        log.quality(StreamQuality.Auto, StreamQuality.Hd, " ")
        log.jumped(-40, 30_000)
        now += 5_000
        log.jumped(30_000, -400)
        log.waiting()
        now += 2_000
        log.plays()
        assertEquals(
            listOf(
                LogEvent(Kind.Error, positionMs = 0, code = "x", recovered = false),
                LogEvent(Kind.Quality, from = "Automatic", to = "720p"),
                LogEvent(Kind.Jumped, positionMs = 0, toMs = 30_000),
                LogEvent(Kind.Jumped, positionMs = 30_000, toMs = 0),
                LogEvent(Kind.Waited, tookMs = 2_000, positionMs = 0, afterJump = true),
            ),
            log.told().map { it.copy(agoMs = 0) },
        )
    }
}
