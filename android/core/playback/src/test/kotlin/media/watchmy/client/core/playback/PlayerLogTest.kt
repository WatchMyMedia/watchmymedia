package media.watchmy.client.core.playback

import kotlinx.coroutines.CompletableDeferred
import media.watchmy.client.core.playback.player.FailedVideo
import media.watchmy.client.core.playback.player.PlayerFailure
import media.watchmy.client.core.playback.player.PlayerFault
import media.watchmy.client.core.playback.profile.ProfileProvider
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.DecisionRequest
import media.watchmy.client.model.LogEvent
import media.watchmy.client.model.LogEvent.Kind
import media.watchmy.client.model.LogEvent.Track
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlayState
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.ProgressReply
import media.watchmy.client.model.ProgressReport
import media.watchmy.client.model.QualityChange
import media.watchmy.client.model.Segment
import media.watchmy.client.model.SegmentKind
import media.watchmy.client.model.StreamProtocol
import media.watchmy.client.model.StreamQuality
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * What a file's or a recording's play tells the server's log with its
 * reports. What the collector makes of it is in LogEventsTest, and Live TV's
 * in LivePlaybackTest.
 */
class PlayerLogTest {
    private val h = Harness()

    @After
    fun tearDown() = h.release()

    private val request = PlayRequest(1, 0, "Harbor Lights")

    private fun answer(asks: Boolean, change: QualityChange? = null) = ProgressReply(completed = false, stopMessage = null, newPlayId = null, qualityChange = change, wantsEvents = asks)

    /** What the reports brought. */
    private val Harness.told: List<LogEvent> get() = gateway.reports.flatMap { it.events.orEmpty() }

    private val told: List<LogEvent> get() = h.told

    /** A play that has been asked and is 20 s in, whose picture came at once: there is nothing to tell of it yet. */
    private fun asked(harness: Harness = h, start: Harness.() -> Unit = { start(request, decision()) }) {
        harness.gateway.reply = { answer(asks = true) }
        harness.start()
        harness.advance(20_000)
        assertEquals(emptyList<LogEvent>(), harness.gateway.reports.last().events)
        assertEquals(emptyList<LogEvent>(), harness.told)
    }

    /** Starts a play whose first picture takes half a second. */
    private fun startSlowly(request: PlayRequest = this.request) {
        h.player.readyOnLoad = false
        h.start(request, decision())
        h.advance(500)
        h.player.ready()
        h.player.readyOnLoad = true
        h.run()
    }

    /** Another report, by the time any jump is old enough to be told: 10 s after the last, at the next look at the player. */
    private fun report() = h.advance(10_250)

    /** A decision with the tracks and the quality that were asked for. */
    private fun asWished(r: DecisionRequest) = decision(
        selectedAudio = r.audioIndex ?: ENGLISH.index, subtitles = listOf(textSub("s3"), textSub("x0")), sessionId = "s${h.gateway.decisions.size}",
    )

    private fun failure(kind: PlayerFailure.Kind, code: String, status: Int? = null) =
        PlayerFailure(kind, code, status, fault = PlayerFault(code, status?.let { "HTTP $it" }))

    // --- the ask ---

    @Test
    fun `a play nobody asks sends no events and makes nothing to hold them`() {
        h.start(request, decision())
        h.advance(20_000)
        h.controller.seekTo(5 * MIN)
        h.controller.selectQuality(StreamQuality.Hd)
        report()
        h.controller.stop()
        h.run()
        assertEquals(PlayState.Stopped, h.states.last())
        assertTrue(h.gateway.reports.size > 3)
        assertTrue(h.gateway.reports.all { it.events == null })
        assertNull(h.player.loadLog)
    }

    @Test
    fun `every report after an answer that asks has a list, until one doesn't`() {
        h.gateway.reply = { answer(asks = h.gateway.reports.size in 1..3) }
        startSlowly()
        h.advance(60_000)
        val sizes = h.gateway.reports.map { it.events?.size }
        assertEquals(listOf(null, 1, 0, 0, null, null), sizes.dropWhile { it == null }.let { listOf(null) + it }.take(6))
        assertNull("and the player's loads are let be again", h.player.loadLog)
    }

    @Test
    fun `events change nothing else in the reports`() {
        fun reports(asks: Boolean): List<ProgressReport> {
            val h = Harness()
            h.gateway.reply = { answer(asks) }
            h.start(request, decision())
            h.advance(15_000)
            h.player.buffer()
            h.player.stalls = media.watchmy.client.core.playback.player.Stalls(1, 3_000)
            h.advance(3_000)
            h.player.ready()
            h.controller.seekTo(5 * MIN)
            h.advance(15_000)
            h.release()
            return h.gateway.reports
        }
        val with = reports(asks = true)
        assertTrue(with.any { it.events?.isNotEmpty() == true })
        assertEquals(reports(asks = false), with.map { it.copy(events = null) })
    }

    @Test
    fun `a report's events are taken when it is sent, not when it is queued`() {
        asked { start(request, ::asWished) }
        val slow = CompletableDeferred<Unit>()
        h.gateway.holdReport = slow
        report()
        h.controller.seekTo(5 * MIN)
        h.advance(2_000) // the seek's report is built, and waits behind the slow one
        val sent = h.gateway.reports.size
        h.controller.selectAudio(COMMENTARY.index)
        h.advance(3_000)
        assertEquals(sent, h.gateway.reports.size)
        h.gateway.holdReport = null
        slow.complete(Unit)
        h.run()
        val events = checkNotNull(h.gateway.reports[sent].events)
        assertEquals(listOf(Kind.Jumped to 5_000L, Kind.Track to 3_000L), events.map { it.kind to it.agoMs })
    }

    @Test
    fun `a report that failed gives its events back, and the next goes without`() {
        asked { start(request, ::asWished) }
        h.controller.selectAudio(COMMENTARY.index)
        h.gateway.reply = { throw ApiException(422, "unknown field") }
        report()
        val failed = h.gateway.reports.last()
        assertEquals(listOf(Kind.Track), failed.events?.map { it.kind })
        h.gateway.reply = { answer(asks = true) }
        report()
        val plain = h.gateway.reports.last()
        assertNull("the position still gets there", plain.events)
        report()
        val again = checkNotNull(h.gateway.reports.last().events)
        assertEquals(listOf(Kind.Track to failed.events!!.single().agoMs + 20_000), again.map { it.kind to it.agoMs })
    }

    @Test
    fun `an answer to the play before says nothing of the next one`() {
        startSlowly()
        val slow = CompletableDeferred<Unit>()
        h.gateway.holdReport = slow
        h.advance(10_000)
        val out = h.gateway.reports.size
        h.start(PlayRequest(2, 0, "Lantern Bay"), decision(playId = "b2", sessionId = "s2"))
        h.gateway.holdReport = null
        // The report that was out is answered with an ask, while the next play is up.
        h.gateway.reply = { r -> answer(asks = r.fileId == 1L) }
        slow.complete(Unit)
        h.advance(20_000)
        val (first, second) = h.gateway.reports.drop(out).partition { it.fileId == 1L }
        assertEquals("the one it was for still tells what it had", listOf(PlayState.Stopped to listOf(Kind.Started)), first.map { it.state to it.events?.map { e -> e.kind } })
        assertTrue(second.size >= 2)
        assertTrue(second.all { it.events == null })
        assertNull(h.player.loadLog)
    }

    @Test
    fun `the player's loads are told of the play they are for, not of the one before`() {
        asked()
        assertTrue(h.player.loadLog != null)
        val slow = CompletableDeferred<Unit>()
        h.gateway.holdReport = slow
        report()
        h.start(PlayRequest(2, 0, "Lantern Bay"), decision(playId = "b2", sessionId = "s2"))
        assertNull("The next one isn't asked yet", h.player.loadLog)
        // The report that was out is answered, and the one behind it isn't yet.
        h.gateway.holdReport = CompletableDeferred()
        slow.complete(Unit)
        h.run()
        assertEquals(PlayState.Stopped, h.gateway.reports.last().state)
        assertNull(h.player.loadLog)
        h.gateway.holdReport!!.complete(Unit)
    }

    @Test
    fun `the next episode begins not asked, though this one was`() {
        asked()
        h.start(PlayRequest(2, 0, "Lantern Bay"), decision(playId = "b2", sessionId = "s2"))
        assertNull(h.gateway.reports.first { it.fileId == 2L }.events)
        report()
        assertEquals(emptyList<LogEvent>(), h.gateway.reports.last().events)
    }

    @Test
    fun `a recording's play is asked and answers as a file's`() {
        h.gateway.reply = { answer(asks = true) }
        startSlowly(PlayRequest(1, 0, "Inspector Vane", recordingId = "r1"))
        report()
        assertEquals("r1", h.gateway.reports.last().recordingId)
        assertEquals(listOf(Kind.Started), told.map { it.kind })
    }

    // --- started ---

    @Test
    fun `the first picture is timed from asking for the play`() {
        h.gateway.reply = { answer(asks = true) }
        h.gateway.hold = CompletableDeferred()
        h.player.readyOnLoad = false
        h.start(request, decision())
        h.advance(2_000)
        h.gateway.hold!!.complete(Unit)
        h.advance(1_000)
        h.player.renderFrame()
        h.advance(500)
        h.player.ready()
        h.advance(10_000)
        assertEquals("It stood still until there was enough to play", listOf(Kind.Started to 3_000L, Kind.Waited to 500L), told.map { it.kind to it.tookMs })
    }

    @Test
    fun `a play left before its first picture isn't timed`() {
        h.gateway.reply = { answer(asks = true) }
        h.player.readyOnLoad = false
        h.start(request, decision())
        h.advance(1_000)
        h.visibility.set(false)
        h.advance(8_000)
        h.visibility.set(true)
        h.controller.play()
        h.player.ready()
        h.advance(20_000)
        assertEquals(emptyList<LogEvent>(), h.gateway.reports.flatMap { it.events.orEmpty() })
    }

    @Test
    fun `a play that stopped on an error before its first picture isn't timed when it is tried again`() {
        // From the notification, the lock screen or a headset, which go on with the same play; and by another choice of the viewer's.
        for (again in listOf<Harness.() -> Unit>({ controller.play() }, { controller.selectQuality(StreamQuality.Hd) })) {
            val h = Harness()
            h.gateway.reply = { answer(asks = true) }
            h.player.readyOnLoad = false
            h.start(request, decision())
            h.advance(1_000)
            h.player.fail(failure(PlayerFailure.Kind.Source, "ERROR_CODE_PARSING_CONTAINER_MALFORMED"))
            h.advance(120_000)
            assertEquals(PlayerStatus.Error, h.state.status)
            h.again()
            h.advance(400)
            h.player.ready()
            h.advance(20_000)
            assertEquals(PlayerStatus.Playing, h.state.status)
            assertEquals("The minutes under the message were the viewer's", emptyList<LogEvent>(), h.told.filter { it.kind == Kind.Started })
            assertEquals("and the error is told all the same", listOf(false), h.told.filter { it.kind == Kind.Error }.map { it.recovered })
            h.release()
        }
    }

    @Test
    fun `a play the server refused at first isn't timed when it is tried again`() {
        h.gateway.reply = { answer(asks = true) }
        h.start(request) { throw ApiException(503, "Busy") }
        h.advance(42_000)
        assertEquals(PlayerStatus.Error, h.state.status)
        h.gateway.decide = { decision() }
        h.controller.play()
        h.advance(500)
        h.controller.play()
        h.advance(20_000)
        assertEquals(PlayerStatus.Playing, h.state.status)
        assertEquals(emptyList<LogEvent>(), told)
    }

    @Test
    fun `a play that never shows a frame begins when the player plays it`() {
        h.gateway.reply = { answer(asks = true) }
        h.player.renderOnReady = false
        startSlowly()
        h.advance(20_000)
        assertEquals(listOf(Kind.Started to 500L), told.map { it.kind to it.tookMs })
    }

    @Test
    fun `a frame of the play before isn't the next one's first picture`() {
        h.gateway.reply = { answer(asks = true) }
        h.start(request, decision())
        h.advance(1_000)
        // Shown just as the next play begins, and heard of after.
        h.player.renderFrame()
        h.player.readyOnLoad = false
        h.start(PlayRequest(2, 0, "Lantern Bay"), decision(playId = "b2", sessionId = "s2"))
        h.advance(1_500)
        h.player.ready()
        h.advance(20_000)
        assertEquals(listOf(Kind.Started to 1_500L), h.gateway.reports.filter { it.fileId == 2L }.flatMap { it.events.orEmpty() }.map { it.kind to it.tookMs })
    }

    // --- waits and jumps ---

    @Test
    fun `a wait is told when it ends, and where`() {
        asked()
        h.player.buffer()
        h.advance(2_500)
        assertEquals("not while it lasts", emptyList<LogEvent>(), told)
        h.player.ready()
        report()
        assertEquals(listOf(Triple(Kind.Waited, 2_500L, 20_000L)), told.map { Triple(it.kind, it.tookMs, it.positionMs) })
        assertNull(told.single().afterJump)
    }

    @Test
    fun `a pause ends a wait, and time paused is none`() {
        asked()
        h.player.buffer()
        h.advance(1_500)
        h.controller.pause()
        h.advance(60_000)
        h.controller.play()
        h.player.ready()
        report()
        assertEquals(listOf(Kind.Waited to 1_500L), told.map { it.kind to it.tookMs })
    }

    @Test
    fun `the play's last report ends a wait when it is made, and brings the jump just made`() {
        for (leave in listOf<Harness.() -> Unit>({ controller.stop() }, { visibility.set(false) })) {
            val h = Harness()
            asked(h)
            h.player.buffersOnSeek = true
            h.player.bufferAheadMs = 0
            h.player.buffer()
            h.advance(1_500)
            val slow = CompletableDeferred<Unit>()
            h.gateway.holdReport = slow
            h.advance(30_000 - 1_500)
            h.controller.seekTo(5 * MIN)
            h.advance(200)
            h.leave()
            h.advance(4_000)
            h.gateway.holdReport = null
            slow.complete(Unit)
            h.run()
            val last = h.gateway.reports.last()
            assertTrue(last.state in listOf(PlayState.Stopped, PlayState.Closed))
            assertEquals(listOf(Triple(Kind.Jumped, null, 4_200L), Triple(Kind.Waited, 30_200L, 4_000L)), last.events?.map { Triple(it.kind, it.tookMs, it.agoMs) })
            h.release()
        }
    }

    @Test
    fun `a jump and the wait for where it went`() {
        asked()
        h.player.buffersOnSeek = true
        h.controller.seekTo(5 * MIN)
        h.advance(1_250)
        h.player.ready()
        report()
        val (jump, wait) = told
        assertEquals(LogEvent(Kind.Jumped, positionMs = 20_000, toMs = 5 * MIN), jump.copy(agoMs = 0))
        assertEquals(LogEvent(Kind.Waited, tookMs = 1_250, positionMs = 5 * MIN, afterJump = true), wait.copy(agoMs = 0))
        assertEquals(2, told.size)
    }

    @Test
    fun `a jump that needs another session is one jump and one wait`() {
        asked { start(request) { r -> decision(vod = false, startMs = r.startMs ?: 0, sessionId = "s${gateway.decisions.size}") } }
        h.player.readyOnLoad = false
        h.gateway.hold = CompletableDeferred()
        h.controller.seekTo(20 * MIN)
        h.advance(1_000)
        h.gateway.hold!!.complete(Unit)
        h.advance(1_000)
        h.player.ready()
        report()
        assertEquals(
            listOf(LogEvent(Kind.Jumped, positionMs = 20_000, toMs = 20 * MIN), LogEvent(Kind.Waited, tookMs = 2_000, positionMs = 20 * MIN, afterJump = true)),
            told.map { it.copy(agoMs = 0) },
        )
    }

    @Test
    fun `a jump made while paused keeps nobody waiting`() {
        asked { start(request) { r -> decision(vod = false, startMs = r.startMs ?: 0, sessionId = "s${gateway.decisions.size}") } }
        h.controller.pause()
        h.gateway.hold = CompletableDeferred()
        h.controller.seekTo(20 * MIN)
        h.advance(3_000)
        h.gateway.hold!!.complete(Unit)
        h.run()
        h.controller.play()
        report()
        assertEquals(listOf(Kind.Jumped to null), told.map { it.kind to it.tookMs })
    }

    @Test
    fun `Skip intro is a jump too`() {
        asked { start(request, decision(segments = listOf(Segment(SegmentKind.Intro, 15_000, 45_000)))) }
        h.controller.skip()
        report()
        assertEquals(listOf(Triple(Kind.Jumped, 20_000L, 45_000L)), told.map { Triple(it.kind, it.positionMs, it.toMs) })
    }

    @Test
    fun `a held scrubber is one jump from where it was taken, none when let go of, and no wait meanwhile`() {
        asked { start(request, decision(protocol = StreamProtocol.File)) }
        h.player.buffersOnSeek = true
        h.controller.scrub(2 * MIN)
        h.advance(3_000)
        h.controller.cancelScrub()
        h.player.ready()
        h.advance(2_000)
        val from = h.progress.positionMs
        h.player.buffersOnSeek = false
        h.controller.scrub(3 * MIN)
        h.advance(3_000)
        h.controller.seekTo(4 * MIN)
        report()
        assertEquals(listOf(Triple(Kind.Jumped, from, 4 * MIN)), told.map { Triple(it.kind, it.positionMs, it.toMs) })
    }

    @Test
    fun `taking the scrubber ends the wait it was taken in`() {
        asked { start(request, decision(protocol = StreamProtocol.File)) }
        h.player.buffer()
        h.advance(1_500)
        h.controller.scrub(3 * MIN)
        h.advance(4_000)
        h.player.ready()
        h.controller.seekTo(4 * MIN)
        report()
        assertEquals(listOf(Kind.Waited to 1_500L, Kind.Jumped to null), told.map { it.kind to it.tookMs })
    }

    // --- quality and tracks ---

    @Test
    fun `a picked quality says so, and the network's default doesn't say why`() {
        h.prefs.device.value = h.prefs.device.value.copy(mobileQuality = StreamQuality.Sd)
        asked()
        h.metered = true
        h.controller.selectAudio(COMMENTARY.index)
        report()
        h.controller.selectQuality(StreamQuality.Hd)
        report()
        assertEquals(
            listOf(LogEvent(Kind.Quality, from = "Original", to = "480p"), LogEvent(Kind.Quality, from = "480p", to = "720p", why = "picked in the player")),
            told.filter { it.kind == Kind.Quality }.map { it.copy(agoMs = 0) },
        )
    }

    @Test
    fun `a step of Automatic's has the server's message, and going back from one that failed says so`() {
        val h = Harness(quality = StreamQuality.Auto)
        var step = StreamQuality.Hd
        asked(h) { start(request) { decision(autoStep = step, sessionId = "s${step.id}") } }
        step = StreamQuality.FullHd
        h.player.renderOnReady = false
        h.gateway.reply = { answer(asks = true, change = QualityChange(StreamQuality.FullHd, "Raised to 1080p for your connection.", 3)) }
        h.advance(5_000)
        h.gateway.reply = { answer(asks = true) }
        h.player.fail(failure(PlayerFailure.Kind.Decoder, "ERROR_CODE_DECODING_FAILED"))
        h.advance(10_000)
        val told = h.told
        assertEquals(
            listOf(
                LogEvent(Kind.Quality, from = "720p", to = "1080p", why = "Raised to 1080p for your connection."),
                LogEvent(Kind.Error, positionMs = 25_000, code = "ERROR_CODE_DECODING_FAILED", recovered = true),
                LogEvent(Kind.Quality, from = "1080p", to = "720p", why = "the new stream failed"),
            ),
            told.map { it.copy(agoMs = 0) },
        )
        h.release()
    }

    @Test
    fun `tracks are told by their labels, whoever changed them`() {
        asked { start(request, ::asWished) }
        h.controller.selectAudio(COMMENTARY.index)
        h.controller.selectSubtitle("s3")
        h.run()
        h.controller.selectSubtitle("x0")
        h.run()
        // It can't be loaded: the app turns it off.
        h.player.fail(PlayerFailure(PlayerFailure.Kind.Subtitle, "gone", subtitleId = "x0"))
        report()
        assertEquals(
            listOf(Track.Sound to COMMENTARY.label, Track.Subtitles to "Sub s3", Track.Subtitles to "Sub x0", Track.Subtitles to "off"),
            told.map { it.track to it.to },
        )
    }

    // --- errors ---

    @Test
    fun `a load the player tries again is told once, and as got past once it came`() {
        asked()
        val loads = checkNotNull(h.player.loadLog)
        repeat(3) { loads.loadFailed(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 503")) }
        report()
        assertEquals(listOf(LogEvent(Kind.Error, positionMs = 20_000, code = "ERROR_CODE_IO_BAD_HTTP_STATUS", message = "HTTP 503")), told.map { it.copy(agoMs = 0) })
        loads.gotPast("ERROR_CODE_IO_BAD_HTTP_STATUS")
        loads.loadFailed(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 503"))
        loads.gotPast("ERROR_CODE_IO_BAD_HTTP_STATUS")
        report()
        assertEquals(listOf(null, true), told.map { it.recovered })
    }

    @Test
    fun `an error the app loads the stream again for is told while nothing is known yet, and the wait once it plays`() {
        asked()
        h.player.readyOnLoad = false
        h.player.fail(failure(PlayerFailure.Kind.Http, "ERROR_CODE_IO_BAD_HTTP_STATUS", 404))
        h.advance(500)
        // Buffering is reported at once.
        assertEquals(listOf(Kind.Error to null), told.map { it.kind to it.recovered })
        h.advance(1_500)
        h.player.ready()
        report()
        assertEquals(2, h.gateway.decisions.size)
        assertEquals(
            listOf(
                LogEvent(Kind.Error, positionMs = 20_000, code = "ERROR_CODE_IO_BAD_HTTP_STATUS", message = "HTTP 404"),
                LogEvent(Kind.Waited, tookMs = 2_000, positionMs = 20_000),
            ),
            told.map { it.copy(agoMs = 0) },
        )
    }

    @Test
    fun `a stream loaded again while it is paused is an error and no wait, but for the one that follows playing`() {
        asked()
        h.controller.pause()
        h.player.readyOnLoad = false
        h.player.fail(failure(PlayerFailure.Kind.Http, "ERROR_CODE_IO_BAD_HTTP_STATUS", 404))
        h.advance(60_000)
        assertEquals(2, h.gateway.decisions.size)
        assertEquals(listOf(Kind.Error to null), told.map { it.kind to it.tookMs })
        h.controller.play()
        h.advance(1_500)
        h.player.ready()
        report()
        assertEquals(listOf(Kind.Error to null, Kind.Waited to 1_500L), told.map { it.kind to it.tookMs })
    }

    @Test
    fun `an error playback stops on ends the wait, and the time under its message is none`() {
        asked()
        h.player.buffer()
        h.advance(2_000)
        h.player.fail(failure(PlayerFailure.Kind.Source, "ERROR_CODE_PARSING_CONTAINER_MALFORMED"))
        h.advance(60_000)
        assertEquals(PlayerStatus.Error, h.state.status)
        assertEquals(
            listOf(Triple(Kind.Waited, 2_000L, null), Triple(Kind.Error, null, false)),
            told.map { Triple(it.kind, it.tookMs, it.recovered) },
        )
        // Play tries again: that is a wait of its own.
        h.player.readyOnLoad = false
        h.controller.play()
        h.advance(1_000)
        h.player.ready()
        report()
        assertEquals(Kind.Waited to 1_000L, told.last().let { it.kind to it.tookMs })
    }

    @Test
    fun `the server refusing to load the stream again stops playback on the error it was for`() {
        asked()
        h.gateway.decide = { throw ApiException(503, "Busy") }
        h.player.fail(failure(PlayerFailure.Kind.Network, "ERROR_CODE_IO_NETWORK_CONNECTION_FAILED"))
        report()
        assertEquals(PlayerStatus.Error, h.state.status)
        assertEquals(listOf(Kind.Error to false), told.map { it.kind to it.recovered })
    }

    @Test
    fun `an error of the stream being replaced is got past once the new one plays`() {
        asked { start(request, ::asWished) }
        h.gateway.hold = CompletableDeferred()
        h.controller.selectAudio(COMMENTARY.index)
        h.run()
        h.player.fail(failure(PlayerFailure.Kind.Network, "ERROR_CODE_IO_NETWORK_CONNECTION_FAILED"))
        h.advance(1_000)
        h.gateway.hold!!.complete(Unit)
        report()
        assertEquals("the one on its way is its next try", 2, h.gateway.decisions.size)
        assertEquals(listOf(Kind.Track to null, Kind.Error to true, Kind.Waited to null), told.map { it.kind to it.recovered })
    }

    @Test
    fun `an error of a decoder the app then asks around is told as any other it loads the stream again for`() {
        val provider = object : ProfileProvider {
            override fun current() = TV_PROFILE

            override fun videoLimit(mimeType: String) = null

            override fun decoderFailed(codec: String) = true
        }
        val failed = failure(PlayerFailure.Kind.Decoder, "ERROR_CODE_DECODING_FAILED")
        for (failure in listOf(failed.copy(video = FailedVideo("video/hevc", 1280, 720)), failed.copy(audioMimeType = "audio/eac3"))) {
            val h = Harness(profileProvider = provider)
            asked(h)
            h.player.readyOnLoad = false
            h.player.fail(failure)
            h.advance(1_000)
            h.player.ready()
            h.advance(10_250)
            assertEquals("asked again, around it", 2, h.gateway.decisions.size)
            assertEquals(listOf(Triple(Kind.Error, "ERROR_CODE_DECODING_FAILED", 20_000L), Triple(Kind.Waited, null, 20_000L)), h.told.map { Triple(it.kind, it.code, it.positionMs) })
            assertTrue(h.told.none { it.recovered == false })
            h.release()
        }
    }

    @Test
    fun `playback stops on the error the stream was loaded again for when that never gets going`() {
        asked()
        // Loaded each time while it is paused, and stuck from the moment it is to play.
        h.controller.pause()
        h.player.fail(failure(PlayerFailure.Kind.Network, "ERROR_CODE_IO_NETWORK_CONNECTION_FAILED"))
        h.run()
        h.player.buffer()
        h.controller.play()
        h.gateway.hold = CompletableDeferred()
        h.advance(2 * (STUCK_MS + 500))
        assertEquals("The app has tried a seek, and loads it again", 3, h.gateway.decisions.size)
        h.controller.pause()
        h.gateway.hold!!.complete(Unit)
        h.run()
        h.player.buffer()
        h.controller.play()
        h.advance(STUCK_MS + 500)
        assertEquals(PlayerStatus.Error, h.state.status)
        report()
        assertEquals(listOf(null, false), told.filter { it.kind == Kind.Error }.map { it.recovered })
        assertEquals(setOf("ERROR_CODE_IO_NETWORK_CONNECTION_FAILED"), told.mapNotNull { it.code }.toSet())
    }

    @Test
    fun `a stuck player given up on ends its wait, with no error of the player's`() {
        asked()
        h.player.buffer()
        h.advance(2 * (STUCK_MS + 500))
        h.player.buffer()
        h.advance(STUCK_MS + 500)
        assertEquals(PlayerStatus.Error, h.state.status)
        h.advance(30_000)
        assertTrue(told.isNotEmpty())
        assertEquals(setOf(Kind.Waited), told.map { it.kind }.toSet())
    }

    @Test
    fun `a player that says it plays and doesn't move is still the same wait`() {
        asked()
        h.player.frozen = true
        h.player.buffer()
        h.advance(300)
        repeat(6) {
            h.player.ready()
            h.advance(300)
            h.player.buffer()
            h.advance(300)
        }
        h.player.frozen = false
        h.player.ready()
        report()
        assertEquals(listOf(Kind.Waited to 3_900L), told.map { it.kind to it.tookMs })
    }
}
