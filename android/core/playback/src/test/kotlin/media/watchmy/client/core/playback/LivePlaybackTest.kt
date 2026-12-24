package media.watchmy.client.core.playback

import java.io.IOException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.yield
import media.watchmy.client.core.playback.player.PlayerFailure
import media.watchmy.client.core.playback.player.PlayerFault
import media.watchmy.client.core.playback.player.PlayerPhase
import media.watchmy.client.model.ApiException
import media.watchmy.client.model.ClientInfo
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveCapabilities
import media.watchmy.client.model.LiveChange
import media.watchmy.client.model.LiveMeasurement
import media.watchmy.client.model.LiveOutputDirective
import media.watchmy.client.model.LivePlaybackState
import media.watchmy.client.model.LivePlaybackGateway
import media.watchmy.client.model.PlaybackProfile
import media.watchmy.client.model.LiveSession
import media.watchmy.client.model.LiveSessionState
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.LogEvent
import media.watchmy.client.model.LogEvent.Kind
import media.watchmy.client.model.MediaToken
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.changeFailed
import media.watchmy.client.model.changing
import org.junit.Assert.*
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class LivePlaybackTest {
    @Test fun `a live target starts at the live edge without any file progress or library dependencies`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertTrue(h.media.loads.single().atLiveEdge)
        assertEquals(StreamQuality.FullHd, h.gateway.requests.single().quality)
        assertEquals(1, h.media.liveTokens.size)
        assertTrue(h.media.loads.single().subtitles.isEmpty())
        assertNull(h.media.loads.single().audioOrdinal)
        h.close()
    }

    @Test fun `starting session is polled without loading media until the server says playing`() = runTest {
        val h = harness()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        assertTrue(h.media.loads.isEmpty())
        assertEquals(PlayerStatus.Loading, h.controller.state.value.status)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
        advanceTimeBy(1_000)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(1, h.media.loads.size)
        h.close()
    }

    @Test fun `a server that never finishes tuning is stopped after the client deadline`() = runTest {
        val h = harness()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(35_000)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.media.loads.isEmpty())
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `server playing does not bypass the deadline while the device never becomes ready`() = runTest {
        val h = harness()
        h.media.readyOnLoad = false
        h.controller.start(ONE)
        runCurrent()
        assertEquals(PlayerStatus.Buffering, h.controller.state.value.status)
        advanceTimeBy(35_000)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.controller.state.value.error!!.contains("Tuning took too long"))
        assertTrue(h.gateway.allocated.isEmpty())
        assertEquals(PlayerPhase.Idle, h.media.phase)
        h.close()
    }

    @Test fun `a previous channel becoming ready cannot mask a stalled retune`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        h.media.readyOnLoad = false
        h.controller.start(TWO)
        runCurrent()
        advanceTimeBy(35_000)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertEquals(listOf("start one", "stop one", "start two", "stop two"), h.gateway.events)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `a pending start is released before the newest channel and skips intermediate selections`() = runTest {
        val h = harness()
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeStart = { if (it.target == ONE) hold.await() }
        h.controller.start(ONE)
        runCurrent()
        h.controller.start(TWO)
        h.controller.start(THREE)
        runCurrent()
        assertEquals(1, h.gateway.requests.size)
        hold.complete(Unit)
        runCurrent()
        assertEquals(listOf("start one", "stop one", "start three"), h.gateway.events)
        assertEquals(1, h.gateway.maximumTuners)
        assertEquals(THREE, h.controller.state.value.target)
        assertEquals(listOf("3.1 · Third"), h.media.loads.map { it.title })
        h.close()
    }

    @Test fun `leaving during a start deletes its late session without showing it`() = runTest {
        val h = harness()
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeStart = { hold.await() }
        h.controller.start(ONE)
        runCurrent()
        h.controller.release()
        hold.complete(Unit)
        runCurrent()
        assertEquals(listOf("start one", "stop one"), h.gateway.events)
        assertTrue(h.media.loads.isEmpty())
        assertTrue(h.media.released)
        assertTrue(h.gateway.allocated.isEmpty())
    }

    @Test fun `an account change during start never attaches the previous account and still cleans its session`() = runTest {
        val h = harness()
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeStart = { hold.await() }
        h.controller.start(ONE)
        runCurrent()
        h.gateway.active.value = false
        runCurrent()
        hold.complete(Unit)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.media.loads.isEmpty())
        assertTrue(h.gateway.allocated.isEmpty())
        h.controller.start(TWO)
        runCurrent()
        assertEquals(1, h.gateway.requests.size)
        h.close()
    }

    @Test fun `an account change stops media immediately and uses the old binding for cleanup`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.gateway.active.value = false
        runCurrent()
        assertEquals(PlayerPhase.Idle, h.media.phase)
        assertTrue(h.gateway.allocated.isEmpty())
        assertEquals(1, h.gateway.binds)
        h.close()
    }

    @Test fun `a lost start reply is resolved with its original key before another tuner is acquired`() = runTest {
        val h = harness()
        h.gateway.loseStartReply = true
        h.controller.start(ONE)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        h.controller.start(TWO)
        runCurrent()
        assertEquals(listOf("start one", "stop one", "start two"), h.gateway.events)
        assertEquals(h.gateway.requests[0].id, h.gateway.requests[1].id)
        assertEquals(1, h.gateway.maximumTuners)
        h.close()
    }

    @Test fun `transport ApiException and proxy errors preserve the allocated request key`() = runTest {
        for (status in listOf(null, 0, 408, 500, 502, 504)) {
            val h = harness()
            h.gateway.loseStartReply = true
            h.gateway.lostReplyError = ApiException(status, "Lost response")
            h.controller.start(ONE)
            runCurrent()
            h.controller.start(TWO)
            runCurrent()
            assertEquals(status.toString(), h.gateway.requests[0].id, h.gateway.requests[1].id)
            assertEquals(1, h.gateway.maximumTuners)
            assertEquals(listOf("start one", "stop one", "start two"), h.gateway.events)
            h.close()
            runCurrent()
        }
    }

    @Test fun `failed release blocks new allocation and retry releases the original before retuning`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.gateway.stopError = IOException("offline")
        h.controller.start(TWO)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        assertEquals(1, h.gateway.requests.size)
        assertEquals(PlayerPhase.Idle, h.media.phase)
        h.gateway.stopError = null
        h.controller.retry()
        runCurrent()
        assertEquals(listOf("start one", "stop one", "start two"), h.gateway.events)
        assertEquals(1, h.gateway.maximumTuners)
        h.close()
    }

    @Test fun `terminal server reasons stop fetching media and release ownership`() = runTest {
        for (reason in listOf("tuners_busy", "no_signal", "tuner_unavailable", "access_changed", "stopped_by_admin")) {
            val h = harness()
            h.controller.start(ONE)
            runCurrent()
            h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Stopped, reason = reason)
            advanceTimeBy(10_000)
            runCurrent()
            assertEquals(reason, PlayerStatus.Error, h.controller.state.value.status)
            assertNotNull(h.controller.state.value.error)
            assertEquals(PlayerPhase.Idle, h.media.phase)
            assertTrue(h.gateway.allocated.isEmpty())
            h.close()
        }
    }

    @Test fun `a failed heartbeat stops reads so a broken control connection cannot hold the tuner`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.gateway.heartbeatError = IOException("offline")
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        assertEquals(PlayerPhase.Idle, h.media.phase)
        assertTrue(h.gateway.allocated.isEmpty())
        val count = h.gateway.beats.size
        advanceTimeBy(60_000)
        runCurrent()
        assertEquals(count, h.gateway.beats.size)
        h.close()
    }

    @Test fun `a late heartbeat never revives the player after stop`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeHeartbeat = { hold.await() }
        advanceTimeBy(10_000)
        runCurrent()
        h.controller.stop()
        hold.complete(Unit)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertEquals(1, h.media.loads.size)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `pause and subsequent input survive a heartbeat already in flight`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeHeartbeat = { hold.await() }
        advanceTimeBy(10_000)
        runCurrent()
        h.controller.pause()
        hold.complete(Unit)
        runCurrent()
        h.gateway.beforeHeartbeat = {}
        advanceTimeBy(250)
        runCurrent()
        assertTrue(h.gateway.beats.last().paused)
        assertTrue(h.gateway.beats.last().interacted)
        advanceTimeBy(10_000)
        runCurrent()
        assertFalse(h.gateway.beats.last().interacted)
        h.close()
    }

    @Test fun `brief pause resumes in the buffer but expired position resumes at live without retuning`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.controller.pause()
        runCurrent()
        advanceTimeBy(5_000)
        h.controller.play()
        runCurrent()
        assertEquals(0, h.media.liveSeeks)
        h.controller.pause()
        runCurrent()
        advanceTimeBy(61_000)
        h.controller.play()
        runCurrent()
        assertEquals(1, h.media.liveSeeks)
        assertEquals(1, h.gateway.requests.size)
        assertTrue(h.controller.state.value.message!!.contains("pause passed"))
        h.close()
    }

    @Test fun `pause countdown does not accelerate between heartbeats and expires after five minutes`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.controller.pause()
        runCurrent()
        advanceTimeBy(5_000)
        runCurrent()
        assertEquals(295, h.controller.state.value.session!!.pauseRemainingSeconds)
        advanceTimeBy(295_000)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.gateway.allocated.isEmpty())
        h.controller.play()
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(2, h.gateway.requests.size)
        h.close()
    }

    @Test fun `still watching asks after four hours and releases after another minute`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(4 * 60 * 60_000L)
        runCurrent()
        assertTrue(h.controller.state.value.askStillWatching)
        advanceTimeBy(60_000)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `continue watching extends the session only after viewer input`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(4 * 60 * 60_000L)
        runCurrent()
        h.controller.answerStillWatching(true)
        runCurrent()
        assertFalse(h.controller.state.value.askStillWatching)
        assertTrue(h.gateway.beats.last().interacted)
        advanceTimeBy(60_000)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        h.close()
    }

    @Test fun `token renewal changes future media requests without loading a new source or starting a session`() = runTest {
        val h = harness()
        h.gateway.tokenLifetime = 40 * 60_000L
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(38 * 60_000L)
        runCurrent()
        assertEquals("Not before its last minute", 1, h.media.liveTokens.size)
        advanceTimeBy(60_500)
        runCurrent()
        assertEquals(2, h.media.liveTokens.size)
        assertEquals(1, h.gateway.requests.size)
        assertEquals(1, h.media.loads.size)
        h.close()
    }

    @Test fun `a token that seems to have expired by this device's clock is still trusted for half an hour`() = runTest {
        val h = harness()
        h.gateway.tokenLifetime = -60 * 60_000L
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(5 * 60_000L)
        runCurrent()
        assertEquals("No renewal loop", 1, h.media.liveTokens.size)
        h.close()
    }

    @Test fun `fixed quality honors mobile data and does not offer Automatic`() = runTest {
        val h = harness(metered = true)
        h.preferences.quality.value = StreamQuality.Auto
        h.preferences.setMobileQuality(StreamQuality.Low)
        h.controller.start(ONE)
        runCurrent()
        assertEquals(StreamQuality.Low, h.gateway.requests.single().quality)
        h.controller.selectQuality(StreamQuality.Auto)
        runCurrent()
        assertEquals(1, h.gateway.requests.size)
        h.controller.selectQuality(StreamQuality.Sd)
        runCurrent()
        assertEquals(StreamQuality.Sd, h.preferences.device.value.mobileQuality)
        assertEquals(StreamQuality.Auto, h.preferences.quality.value)
        assertEquals(1, h.gateway.maximumTuners)
        assertEquals(listOf("start one", "stop one", "start one"), h.gateway.events)
        h.close()
    }

    @Test fun `Automatic is gated by capabilities and sends the device profile`() = runTest {
        val h = harness()
        h.preferences.quality.value = StreamQuality.Auto
        h.controller.start(ONE)
        runCurrent()
        assertEquals(StreamQuality.FullHd, h.gateway.requests.single().quality)
        assertFalse(h.controller.state.value.automaticAvailable)
        h.gateway.automatic = true
        h.controller.selectQuality(StreamQuality.Auto)
        runCurrent()
        // The loaded session cannot offer a choice until a fresh capabilities read.
        assertEquals(1, h.gateway.requests.size)
        h.controller.start(TWO)
        runCurrent()
        assertEquals("A channel change goes by the capabilities held", 1, h.gateway.capabilityReads)
        assertFalse(h.controller.state.value.automaticAvailable)
        assertEquals(StreamQuality.FullHd, h.gateway.requests.last().quality)
        // Once they are old, a start reads them again in the background, and the picker offers Automatic.
        advanceTimeBy(5 * 60_000L)
        h.controller.start(ONE)
        runCurrent()
        assertEquals(2, h.gateway.capabilityReads)
        assertTrue(h.controller.state.value.automaticAvailable)
        h.controller.start(TWO)
        runCurrent()
        assertEquals(StreamQuality.Auto, h.gateway.requests.last().quality)
        assertEquals(1, h.gateway.maximumTuners)
        assertEquals("Android Live TV", h.gateway.profiles.last().name)
        h.close()
    }

    @Test fun `a channel change keeps the media token while it is fresh`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.controller.start(TWO)
        runCurrent()
        h.controller.start(THREE)
        runCurrent()
        assertEquals(3, h.gateway.requests.size)
        assertEquals(1, h.gateway.tokenReads)
        assertEquals(listOf("token-1"), h.media.liveTokens.map { it.token }.distinct())
        h.close()
    }

    @Test fun `a tuning channel's status is asked at every tick, one call at a time`() = runTest {
        val h = harness()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(1_010)
        runCurrent()
        // The first tick carries the start's input as a heartbeat; the rest ask for the status.
        assertEquals(4, h.gateway.statusCalls + h.gateway.beats.size)
        assertEquals(3, h.gateway.statusCalls)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
        advanceTimeBy(250)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(1, h.media.loads.size)
        h.close()
    }

    @Test fun `a server that waits is asked once while the channel tunes, and plays the moment it does`() = runTest {
        val h = harness()
        h.gateway.statusWaits = true
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(3_000)
        runCurrent()
        assertEquals("No status every tick", 0, h.gateway.statusCalls)
        assertEquals(listOf(10_000L), h.gateway.waits)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
        h.gateway.played.complete(Unit)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(1, h.media.loads.size)
        advanceTimeBy(5_000)
        runCurrent()
        assertEquals("None once it plays", 1, h.gateway.waits.size)
        h.close()
    }

    @Test fun `a waiting read that runs out is asked again at the next tick`() = runTest {
        val h = harness()
        h.gateway.statusWaits = true
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        // Asked at the first tick (250 ms), out until 10.25 s, then again at the next tick.
        advanceTimeBy(10_400)
        runCurrent()
        assertEquals(1, h.gateway.waits.size)
        advanceTimeBy(200)
        runCurrent()
        assertEquals(2, h.gateway.waits.size)
        assertEquals(0, h.gateway.statusCalls)
        assertEquals(PlayerStatus.Loading, h.controller.state.value.status)
        h.close()
    }

    @Test fun `heartbeats and a stop never wait behind a held status read`() = runTest {
        val h = harness()
        h.gateway.statusWaits = true
        h.gateway.holdForever = true
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        val first = h.gateway.beats.size
        advanceTimeBy(10_500)
        runCurrent()
        assertTrue("The ten-second heartbeat went out", h.gateway.beats.size > first)
        assertEquals("One read out at a time", 1, h.gateway.waits.size)
        val tuning = h.gateway.view()
        val stopping = async { h.controller.stopAndRelease() }
        runCurrent()
        assertTrue("The DELETE went out at once", stopping.isCompleted)
        assertTrue(h.gateway.allocated.isEmpty())
        // The held read answers late: the stopped session stays stopped.
        h.gateway.nextReply = tuning.copy(state = LiveSessionState.Playing)
        h.gateway.played.complete(Unit)
        runCurrent()
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.media.loads.isEmpty())
        h.close()
    }

    @Test fun `a channel change asks the new session's status without waiting for the old read`() = runTest {
        val h = harness()
        h.gateway.statusWaits = true
        h.gateway.holdForever = true
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(300)
        runCurrent()
        assertEquals(1, h.gateway.waits.size)
        h.controller.start(TWO)
        runCurrent()
        advanceTimeBy(300)
        runCurrent()
        assertEquals(2, h.gateway.waits.size)
        assertEquals(PlayerStatus.Loading, h.controller.state.value.status)
        h.close()
    }

    @Test fun `a waiting read that fails ends the session and gives the tuner back`() = runTest {
        val h = harness()
        h.gateway.statusWaits = true
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        advanceTimeBy(300)
        runCurrent()
        h.gateway.awaitError = IOException("connection reset")
        h.gateway.played.complete(Unit)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        assertTrue("The tuner was given back", h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `initial frame cannot acknowledge a prepared output before its own frame`() = runTest {
        val h = harness()
        h.gateway.automatic = true
        h.preferences.quality.value = StreamQuality.Auto
        h.gateway.startDirective = LiveOutputDirective(1, "http://srv/new/live.m3u8", "1080", "720", "bandwidth")
        h.media.renderOnLoad = { it == 1 }
        h.controller.start(ONE)
        runCurrent()
        assertEquals(StreamQuality.Auto, h.controller.state.value.quality)
        assertEquals(2, h.media.loads.size)
        assertTrue("initial frame is not the switch frame", h.gateway.measurements.none { it.switchGeneration == 1L })
        assertEquals(1, h.gateway.requests.size)
        h.media.transfer = media.watchmy.client.core.playback.player.TransferSample(4_000_000, 800)
        h.media.bufferAheadMs = 8_000
        h.gateway.nextReply = h.gateway.view().copy(directive = null, outputGeneration = 1, actualQuality = StreamQuality.Hd)
        h.media.renderFrame()
        runCurrent()
        assertEquals(1L, h.gateway.measurements.last().switchGeneration)
        assertEquals(4_000_000L, h.gateway.measurements.last().throughputBps)
        assertEquals(8_000L, h.gateway.measurements.last().bufferedMs)
        assertEquals(StreamQuality.Hd, h.controller.state.value.session?.actualQuality)
        assertEquals(1, h.gateway.requests.size)
        h.close()
    }

    @Test fun `Automatic's heartbeat measures the player on its own thread and keeps the channel`() = runTest {
        val h = harness()
        h.gateway.automatic = true
        h.preferences.quality.value = StreamQuality.Auto
        h.controller.start(ONE)
        runCurrent()
        assertTrue(h.controller.state.value.session!!.automatic)
        val before = h.gateway.measurements.size
        h.media.transfer = media.watchmy.client.core.playback.player.TransferSample(6_000_000, 400)
        h.media.bufferAheadMs = 12_000
        advanceTimeBy(10_500)
        runCurrent()
        assertTrue("The measured heartbeat went out", h.gateway.measurements.size > before)
        runCurrent()
        val m = h.gateway.measurements.last()
        assertEquals(6_000_000L, m.throughputBps)
        assertEquals(12_000L, m.bufferedMs)
        assertEquals(LivePlaybackState.Playing, m.state)
        assertEquals("The channel plays on", PlayerStatus.Playing, h.controller.state.value.status)
        assertNull(h.controller.state.value.error)
        assertEquals(1, h.gateway.allocated.size)
        h.close()
    }

    @Test fun `failed output load reports failure and restores the old stream on the same tuner`() = runTest {
        val h = harness()
        h.gateway.automatic = true
        h.preferences.quality.value = StreamQuality.Auto
        h.controller.start(ONE)
        runCurrent()
        val old = h.media.loads.single().url
        h.media.failNextLoad = IOException("new output failed")
        h.gateway.nextReply = h.gateway.view().copy(directive = LiveOutputDirective(2, "http://srv/new/live.m3u8", "1080", "720", "bandwidth"))
        advanceTimeBy(10_500)
        runCurrent()
        assertEquals(old, h.media.loads.last().url)
        assertTrue(h.gateway.measurements.any { it.switchFailedGeneration == 2L })
        assertEquals(1, h.gateway.requests.size)
        assertEquals(1, h.gateway.maximumTuners)
        h.close()
    }

    @Test fun `backgrounding and repeated stop release the tuner exactly once`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.visibility.set(false)
        h.controller.stop()
        h.controller.stop()
        runCurrent()
        assertEquals(listOf("start one", "stop one"), h.gateway.events)
        h.controller.play()
        runCurrent()
        assertEquals("A headset cannot retune a background player", 1, h.gateway.requests.size)
        h.visibility.set(true)
        h.controller.retry()
        runCurrent()
        assertEquals(2, h.gateway.requests.size)
        h.close()
    }

    @Test fun `behind-live-window recovers at live with no tuner restart and bounds repeated recovery`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        repeat(3) {
            h.media.fail(PlayerFailure(PlayerFailure.Kind.BehindLiveWindow, "expired"))
            runCurrent()
        }
        assertEquals(2, h.media.liveSeeks)
        assertEquals(1, h.gateway.requests.size)
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    private fun TestScope.harness(metered: Boolean = false): Harness {
        val clock = TestClock(testScheduler)
        val gateway = Gateway(clock)
        val media = FakeMediaPlayer(clock)
        val prefs = FakePreferences()
        val visibility = FakeVisibility()
        val dispatcher = StandardTestDispatcher(testScheduler)
        var ids = 0
        return Harness(
            RealLivePlaybackController(gateway, prefs, CLIENT, { media }, visibility = visibility,
                network = MeteredNetwork { metered }, clock = clock, dispatcher = dispatcher, io = OffMainDispatcher(StandardTestDispatcher(testScheduler)),
                requestId = { "request-${++ids}" }), gateway, media, prefs, visibility,
        )
    }

    @Test fun `a refused start and a stopped session keep the server's reason for a cast's state`() = runTest {
        val h = harness()
        h.gateway.beforeStart = { throw ApiException(409, "tuners_busy") }
        h.controller.start(ONE)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        assertEquals("tuners_busy", h.controller.state.value.reason)
        assertTrue(h.controller.state.value.error!!.startsWith("All tuners are in use"))
        h.gateway.beforeStart = {}
        h.controller.retry()
        runCurrent()
        assertNull("a new start clears it", h.controller.state.value.reason)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Stopped, reason = "stopped_by_admin")
        advanceTimeBy(10_500)
        runCurrent()
        assertEquals("stopped_by_admin", h.controller.state.value.reason)
        h.close()
    }

    @Test fun `stop and release returns once the server has the tuner back`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeStop = { hold.await() }
        val stopping = async { h.controller.stopAndRelease() }
        runCurrent()
        assertFalse("waits for the DELETE", stopping.isCompleted)
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        hold.complete(Unit)
        runCurrent()
        assertTrue(stopping.isCompleted)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }


    @Test fun `from the change's level a channel change is one start naming the channel left, which plays on until the new one plays`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        assertEquals(listOf("start one", "change two for one", "start two"), h.gateway.events)
        val state = h.controller.state.value
        assertEquals(TWO, state.target)
        assertEquals(LiveChange(ONE.channel, moving = true), state.change)
        assertTrue(state.changing)
        assertEquals("the old picture is still the only one loaded, and still playing", 1, h.media.loads.size)
        assertEquals(PlayerPhase.Ready, h.media.phase)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
        advanceTimeBy(1_000)
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(listOf("1.1 · First", "2.1 · Second"), h.media.loads.map { it.title })
        assertNull("the change is over once the new channel plays", h.controller.state.value.change)
        assertFalse("the server ends the old one once the new one is read", "stop one" in h.gateway.events)
        h.close()
    }

    @Test fun `a server with no room for both ends the old channel first, and its last frame stays`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.gateway.keepsReplaced = false
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        assertEquals(listOf("start one", "change two for one", "end one", "start two"), h.gateway.events)
        assertEquals(LiveChange(ONE.channel, moving = false), h.controller.state.value.change)
        assertEquals("the old stream stops, keeping its last frame", PlayerPhase.Idle, h.media.phase)
        assertEquals(1, h.gateway.maximumTuners)
        h.close()
    }

    @Test fun `below the change's level a channel change stops the old channel first`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        assertEquals(listOf("start one", "stop one", "start two"), h.gateway.events)
        assertEquals(LiveChange(ONE.channel, moving = false), h.controller.state.value.change)
        assertTrue(h.controller.state.value.changing)
        assertEquals(PlayerPhase.Idle, h.media.phase)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
        advanceTimeBy(1_000)
        runCurrent()
        assertNull(h.controller.state.value.change)
        h.close()
    }

    @Test fun `a first channel is no change`() = runTest {
        val h = harness()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        runCurrent()
        assertNull(h.controller.state.value.change)
        assertFalse(h.controller.state.value.changing)
        h.close()
    }

    @Test fun `picking the channel already playing changes nothing`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        h.controller.start(LiveTarget(ONE.channel.copy(name = "First, renamed")))
        runCurrent()
        assertEquals(listOf("start one"), h.gateway.events)
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        h.close()
    }

    @Test fun `Stay during a change shows the old channel again at once and ends the new one`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        val one = h.controller.state.value.session!!
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        h.controller.stay()
        assertEquals("at once, before the server answers", ONE, h.controller.state.value.target)
        runCurrent()
        val state = h.controller.state.value
        assertEquals(PlayerStatus.Playing, state.status)
        assertEquals(one.id, state.session?.id)
        assertNull(state.change)
        assertEquals(listOf("start one", "change two for one", "start two", "stop two"), h.gateway.events)
        assertEquals("nothing loaded again", 1, h.media.loads.size)
        advanceTimeBy(10_500)
        runCurrent()
        assertEquals("heartbeats go to the channel stayed on", one.id, h.gateway.beats.last().id)
        h.close()
    }

    @Test fun `a refused change keeps the old channel playing and offers it first`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        val one = h.controller.state.value.session!!
        h.gateway.beforeStart = { if (it.target == TWO) throw ApiException(409, "tuners_busy") }
        h.controller.start(TWO)
        runCurrent()
        val state = h.controller.state.value
        assertEquals(PlayerStatus.Error, state.status)
        assertEquals(LiveChange(ONE.channel, moving = true, failed = true), state.changeFailed)
        assertEquals(PlayerPhase.Ready, h.media.phase)
        assertFalse("stop one" in h.gateway.events)
        val asked = h.gateway.requests.size
        h.controller.stay()
        runCurrent()
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(one.id, h.controller.state.value.session?.id)
        assertEquals(ONE, h.controller.state.value.target)
        assertEquals("no tune: it was still playing", asked, h.gateway.requests.size)
        assertEquals(1, h.media.loads.size)
        h.close()
    }

    @Test fun `a failed change whose old channel was ended offers it again as a tune`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.gateway.keepsReplaced = false
        h.controller.start(ONE)
        runCurrent()
        h.gateway.beforeStart = { if (it.target == TWO) throw ApiException(409, "tuners_busy") }
        h.controller.start(TWO)
        runCurrent()
        assertEquals(LiveChange(ONE.channel, moving = false, failed = true), h.controller.state.value.changeFailed)
        h.controller.stay()
        runCurrent()
        assertEquals(ONE, h.gateway.requests.last().target)
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertEquals(ONE, h.controller.state.value.target)
        assertNull(h.controller.state.value.change)
        h.close()
    }

    @Test fun `a second pick during a change keeps the first picture and ends only the channel tuning`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        h.controller.start(THREE)
        runCurrent()
        assertEquals(listOf("start one", "change two for one", "start two", "change three for two", "end two", "start three"), h.gateway.events)
        assertEquals(LiveChange(ONE.channel, moving = true), h.controller.state.value.change)
        assertEquals(PlayerPhase.Ready, h.media.phase)
        assertEquals(setOf("one", "three"), h.gateway.allocated.values.map { it.channel.id }.toSet())
        h.close()
    }

    @Test fun `stopping during a change ends both channels`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        h.controller.stop()
        runCurrent()
        assertTrue(h.gateway.allocated.isEmpty())
        assertEquals(PlayerStatus.Ended, h.controller.state.value.status)
        assertNull("a stop is no failed change", h.controller.state.value.change)
        assertEquals(PlayerPhase.Idle, h.media.phase)
        h.close()
    }

    @Test fun `a change that never tunes lets the new channel go and keeps the old one playing`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        runCurrent()
        advanceTimeBy(35_000)
        runCurrent()
        val state = h.controller.state.value
        assertEquals(PlayerStatus.Error, state.status)
        assertTrue(state.error!!.contains("Tuning took too long"))
        assertEquals(LiveChange(ONE.channel, moving = true, failed = true), state.changeFailed)
        assertEquals(listOf("one"), h.gateway.allocated.values.map { it.channel.id })
        assertEquals(PlayerPhase.Ready, h.media.phase)
        h.close()
    }

    @Test fun `a lost change reply is settled with its request ID and keeps the old channel`() = runTest {
        val h = harness()
        h.gateway.changes = true
        h.controller.start(ONE)
        runCurrent()
        h.gateway.initialState = LiveSessionState.Starting
        h.gateway.loseStartReply = true
        h.controller.start(TWO)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        assertEquals(LiveChange(ONE.channel, moving = true, failed = true), h.controller.state.value.changeFailed)
        h.controller.stay()
        runCurrent()
        assertEquals("the lost start is asked again by its own key, then stopped", listOf("request-2", "request-2"), h.gateway.requests.drop(1).map { it.id })
        assertEquals(listOf("one"), h.gateway.allocated.values.map { it.channel.id })
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        h.close()
    }

    private inner class Harness(val controller: RealLivePlaybackController, val gateway: Gateway, val media: FakeMediaPlayer,
        val preferences: FakePreferences, val visibility: FakeVisibility) {
        fun close() { controller.release() }
    }

    private data class Request(val target: LiveTarget, val quality: StreamQuality, val id: String)
    private data class Beat(val id: String, val paused: Boolean, val interacted: Boolean, val events: List<LogEvent>? = null)
    private class Gateway(private val clock: Clock) : LivePlaybackGateway {
        override val active = MutableStateFlow(true)
        override val isCurrent get() = active.value
        var binds = 0
        override fun bind(): LivePlaybackGateway { binds++; return this }
        val requests = mutableListOf<Request>()
        val beats = mutableListOf<Beat>()
        val events = mutableListOf<String>()
        val allocated = mutableMapOf<String, LiveSession>()
        private val byRequest = mutableMapOf<String, LiveSession>()
        var maximumTuners = 0
        var automatic = false
        val profiles = mutableListOf<PlaybackProfile>()
        val measurements = mutableListOf<LiveMeasurement>()
        var startDirective: LiveOutputDirective? = null
        var capabilityReads = 0
        var statusCalls = 0
        val tokenReads get() = tokens
        override suspend fun liveCapabilities(): LiveCapabilities {
            capabilityReads++
            return LiveCapabilities(automatic = automatic, statusWaits = statusWaits, changes = changes)
        }
        /** A level-42 server: a change is one start that names the session left. */
        var changes = false
        /** Whether it has a tuner and a conversion free to keep the session left playing. */
        var keepsReplaced = true
        /** Each kept session's id, by the session replacing it. */
        private val replacedBy = mutableMapOf<String, String>()
        override suspend fun change(target: LiveTarget, quality: StreamQuality, requestId: String, client: ClientInfo, profile: PlaybackProfile, replaces: String): LiveSession {
            events += "change ${target.channel.id} for ${allocated[replaces]?.channel?.id ?: replaces}"
            // A retry of a request already started answers as before and ends nothing.
            if (requestId in byRequest) return start(target, quality, requestId, client)
            run {
                // As the server does: of the session named and the one it replaces, keep the one on screen if it plays; end the rest.
                val named = allocated[replaces]
                var keep = named?.let { n -> replacedBy[n.id]?.let(allocated::get)?.takeIf { it.state == LiveSessionState.Playing } ?: n }
                val leave = listOfNotNull(named?.takeIf { it != keep }).toMutableList()
                if (keep != null && (keep.state != LiveSessionState.Playing || !keepsReplaced)) {
                    leave += keep
                    keep = null
                }
                leave.forEach { allocated.remove(it.id)?.let { s -> events += "end ${s.channel.id}" } }
                val lose = loseStartReply
                loseStartReply = false
                val started = start(target, quality, requestId, client)
                if (keep != null) {
                    val replacing = started.copy(replacing = keep.id)
                    replacedBy[started.id] = keep.id
                    byRequest[requestId] = replacing
                    allocated[started.id] = replacing
                }
                if (lose) throw lostReplyError
            }
            return byRequest.getValue(requestId)
        }
        /** A level-28 server: status reads wait while the session starts, until [played] or their time is up. */
        var statusWaits = false
        val waits = mutableListOf<Long>()
        var played = CompletableDeferred<Unit>()
        /** Set, a waiting read never times out: it answers only once [played]. */
        var holdForever = false
        var awaitError: Exception? = null
        override suspend fun awaitStatus(sessionId: String, waitMs: Long): LiveSession {
            waits += waitMs
            if (holdForever) played.await() else withTimeoutOrNull(waitMs) { played.await() }
            awaitError?.let { throw it }
            return nextReply ?: allocated.getValue(sessionId)
        }
        override suspend fun startNegotiated(target: LiveTarget, quality: StreamQuality, requestId: String, client: ClientInfo, profile: PlaybackProfile): LiveSession {
            profiles += profile
            return start(target, quality, requestId, client)
        }
        var beforeStart: suspend (Request) -> Unit = {}
        var beforeHeartbeat: suspend () -> Unit = {}
        var loseStartReply = false
        var lostReplyError: Exception = IOException("lost reply")
        var stopError: Exception? = null
        var heartbeatError: Exception? = null
        var nextReply: LiveSession? = null
        /** Whether a heartbeat's answer asks for what the player tells. */
        var asks = false
        var initialState = LiveSessionState.Playing
        var tokenLifetime = 6 * 60 * 60_000L
        private var tokens = 0
        override suspend fun start(target: LiveTarget, quality: StreamQuality, requestId: String, client: ClientInfo): LiveSession {
            val request = Request(target, quality, requestId)
            requests += request
            beforeStart(request)
            val session = byRequest.getOrPut(requestId) {
                val result = LiveSession("session-${byRequest.size}", target.channel, initialState, quality, "http://srv/api/live-tv/sessions/$requestId/hls/live.m3u8",
                    automatic = quality == StreamQuality.Auto, actualQuality = StreamQuality.FullHd.takeIf { quality == StreamQuality.Auto }, directive = startDirective)
                events += "start ${target.channel.id}"
                allocated[result.id] = result
                maximumTuners = maxOf(maximumTuners, allocated.size)
                result
            }
            if (loseStartReply) { loseStartReply = false; throw lostReplyError }
            return session
        }
        fun view() = allocated.values.last()
        override suspend fun status(sessionId: String): LiveSession {
            statusCalls++
            return nextReply ?: allocated.getValue(sessionId)
        }
        override suspend fun heartbeat(sessionId: String, paused: Boolean, interacted: Boolean, measurement: LiveMeasurement?, events: List<LogEvent>?): LiveSession {
            beats += Beat(sessionId, paused, interacted, events)
            measurement?.let { measurements += it }
            beforeHeartbeat()
            heartbeatError?.let { throw it }
            return (nextReply ?: allocated.getValue(sessionId).copy(paused = paused)).copy(wantsEvents = asks)
        }
        var beforeStop: suspend () -> Unit = {}
        override suspend fun stop(sessionId: String) {
            beforeStop()
            stopError?.let { throw it }
            allocated.remove(sessionId)?.let { events += "stop ${it.channel.id}" }
        }
        override suspend fun mediaToken() = MediaToken("token-${++tokens}", clock.wallMs() + tokenLifetime, serverUrl = "http://srv")
    }

    private companion object {
        val ONE = LiveTarget(LiveChannel("one", "tuner", "1.1", "First"))
        val TWO = LiveTarget(LiveChannel("two", "tuner", "2.1", "Second"))
        val THREE = LiveTarget(LiveChannel("three", "tuner", "3.1", "Third"))
    }
    @Test fun `a recording takeover retains a direct watch offer after releasing the live session`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        runCurrent()
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Stopped, reason = "recording", takeoverRecordingId = "recording-1", takeoverTitle = "Inspector Vane")
        advanceTimeBy(10_000)
        runCurrent()
        val state = h.controller.state.value
        assertEquals("recording", state.reason)
        assertNull(state.session)
        assertEquals("recording-1", state.takeoverRecording?.recordingId)
        assertEquals("Inspector Vane", state.takeoverRecording?.title)
        assertEquals("watch it from the start", 0L, state.takeoverRecording?.startMs)
        h.close()
    }

    /** The server warns with takeoverAt, then drops the warning once its time passes, as `warnLocked` does. */
    private fun TestScope.warnOfTakeover(h: Harness, atMs: Long) {
        h.controller.start(ONE)
        runCurrent()
        h.gateway.nextReply = h.gateway.view().copy(takeoverAtMs = TestClock.WALL_START + atMs, takeoverRecordingId = "recording-1", takeoverTitle = "Inspector Vane")
        advanceTimeBy(10_500)
        runCurrent()
        assertEquals("recording-1", h.controller.state.value.session?.takeoverRecordingId)
    }

    @Test fun `a stream that fails once the takeover is due ends for the recording, not a lost signal`() = runTest {
        val h = harness()
        warnOfTakeover(h, atMs = 25_000)
        advanceTimeBy(15_000)
        runCurrent()
        h.gateway.nextReply = null
        advanceTimeBy(5_000)
        runCurrent()
        assertNull("the server no longer sends the warning", h.controller.state.value.session?.takeoverRecordingId)
        // The session is stopping: its playlist and segments answer 404.
        h.media.fail(PlayerFailure(PlayerFailure.Kind.Http, "gone", httpStatus = 404))
        runCurrent()
        val state = h.controller.state.value
        assertEquals("recording", state.reason)
        assertEquals("recording-1", state.takeoverRecording?.recordingId)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `a playlist that ends once the takeover is due ends for the recording`() = runTest {
        val h = harness()
        warnOfTakeover(h, atMs = 15_000)
        advanceTimeBy(5_000)
        runCurrent()
        h.media.end()
        runCurrent()
        assertEquals("recording", h.controller.state.value.reason)
        assertEquals("recording-1", h.controller.state.value.takeoverRecording?.recordingId)
        h.close()
    }

    @Test fun `a heartbeat that says stopping for a recording keeps the offer when the stream then fails`() = runTest {
        val h = harness()
        warnOfTakeover(h, atMs = 15_000)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Stopping, reason = "recording")
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals("recording", h.controller.state.value.reason)
        h.media.fail(PlayerFailure(PlayerFailure.Kind.Http, "gone", httpStatus = 404))
        h.media.end()
        runCurrent()
        assertEquals("recording", h.controller.state.value.reason)
        assertEquals("recording-1", h.controller.state.value.takeoverRecording?.recordingId)
        h.close()
    }

    @Test fun `a heartbeat refused once the takeover is due ends for the recording`() = runTest {
        val h = harness()
        warnOfTakeover(h, atMs = 15_000)
        h.gateway.heartbeatError = ApiException(404, "not_found")
        advanceTimeBy(10_000)
        runCurrent()
        assertEquals("recording", h.controller.state.value.reason)
        assertEquals("recording-1", h.controller.state.value.takeoverRecording?.recordingId)
        h.close()
    }

    @Test fun `a stream that fails before the takeover is due is still a lost signal`() = runTest {
        val h = harness()
        warnOfTakeover(h, atMs = 120_000)
        h.media.fail(PlayerFailure(PlayerFailure.Kind.Http, "gone", httpStatus = 404))
        runCurrent()
        assertNotEquals("recording", h.controller.state.value.reason)
        assertNull(h.controller.state.value.takeoverRecording)
        h.close()
    }

    @Test fun `a withdrawn takeover is forgotten`() = runTest {
        val h = harness()
        warnOfTakeover(h, atMs = 60_000)
        h.gateway.nextReply = null
        advanceTimeBy(10_000)
        runCurrent()
        advanceTimeBy(50_000)
        runCurrent()
        h.media.end()
        runCurrent()
        assertEquals("signal_lost", h.controller.state.value.reason)
        h.close()
    }

    // --- what the player tells the server's log ---

    /** Starts [target] on a server that asks, and lets its first heartbeat be answered. Its picture comes half a second after the pick. */
    private fun TestScope.asked(h: Harness, target: LiveTarget = ONE) {
        h.gateway.asks = true
        h.media.readyOnLoad = false
        h.controller.start(target)
        advance(500)
        h.media.ready()
        advance(10_500)
    }

    private fun TestScope.advance(ms: Long) {
        advanceTimeBy(ms)
        runCurrent()
    }

    private val Harness.told: List<LogEvent> get() = gateway.beats.flatMap { it.events.orEmpty() }

    private fun Harness.told(session: String): List<Pair<Kind, Long?>> = gateway.beats.filter { it.id == session }.flatMap { it.events.orEmpty() }.map { it.kind to it.tookMs }

    private fun failure(kind: PlayerFailure.Kind = PlayerFailure.Kind.Decoder, code: String = "ERROR_CODE_DECODING_FAILED") =
        PlayerFailure(kind, code, fault = PlayerFault(code))

    @Test fun `a channel nobody asks sends no events, makes nothing to hold them and no last heartbeat`() = runTest {
        val h = harness()
        h.controller.start(ONE)
        advance(10_500)
        h.controller.goLive()
        h.controller.pause()
        advance(1_000)
        h.controller.play()
        advance(10_000)
        assertTrue(h.gateway.beats.size > 3)
        assertNull(h.media.loadLog)
        val beats = h.gateway.beats.size
        h.media.fail(failure())
        runCurrent()
        assertEquals(beats, h.gateway.beats.size)
        assertTrue(h.gateway.beats.all { it.events == null })
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `every heartbeat after an answer that asks has events, at a fixed quality as in Automatic`() = runTest {
        for (quality in listOf(StreamQuality.FullHd, StreamQuality.Auto)) {
            val h = harness()
            h.gateway.automatic = true
            h.preferences.quality.value = quality
            asked(h)
            advance(20_000)
            assertEquals(quality == StreamQuality.Auto, h.gateway.measurements.isNotEmpty())
            val lists = h.gateway.beats.map { it.events }
            assertNull("The first isn't asked yet", lists.first())
            assertTrue(lists.drop(1).none { it == null })
            assertEquals(emptyList<LogEvent>(), lists.last())
            assertEquals(listOf(Kind.Started to 500L), h.told.map { it.kind to it.tookMs })
            h.gateway.asks = false
            advance(20_000)
            assertNull(h.gateway.beats.last().events)
            assertNull(h.media.loadLog)
            h.close()
        }
    }

    @Test fun `only a heartbeat's answer asks or stops asking, not a status answer`() = runTest {
        for (waits in listOf(false, true)) {
            val h = harness()
            h.gateway.statusWaits = waits
            h.gateway.initialState = LiveSessionState.Starting
            h.gateway.asks = true
            h.controller.start(ONE)
            advance(3_000)
            val statuses = h.gateway.statusCalls + h.gateway.waits.size
            assertTrue(statuses > 0)
            // Playing by a status answer, which says nothing of events.
            h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
            h.gateway.played.complete(Unit)
            advance(1_000)
            assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
            advance(10_000)
            assertEquals(listOf(Kind.Started), h.told.map { it.kind })
            h.close()
        }
        val h = harness()
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(ONE)
        advance(1_000)
        assertEquals("One heartbeat, not asked", 1, h.gateway.beats.size)
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing, wantsEvents = true)
        advance(1_000)
        assertEquals(PlayerStatus.Playing, h.controller.state.value.status)
        assertNull(h.media.loadLog)
        h.close()
    }

    @Test fun `a channel's waits, jumps, steps and errors have no place in it`() = runTest {
        val h = harness()
        asked(h)
        h.media.buffer()
        advance(1_500)
        h.media.ready()
        runCurrent()
        h.controller.goLive()
        advance(1_500)
        h.gateway.allocated.replaceAll { _, s -> s.copy(actualQuality = StreamQuality.FullHd) }
        advance(10_000)
        h.gateway.allocated.replaceAll { _, s -> s.copy(actualQuality = StreamQuality.Hd) }
        advance(10_000)
        repeat(3) { h.media.loadLog!!.loadFailed(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 503")) }
        advance(10_000)
        assertEquals(
            listOf(
                LogEvent(Kind.Waited, tookMs = 1_500), LogEvent(Kind.Jumped), LogEvent(Kind.Quality, from = "1080p", to = "720p"),
                LogEvent(Kind.Error, code = "ERROR_CODE_IO_BAD_HTTP_STATUS", message = "HTTP 503"),
            ),
            h.told.drop(1).map { it.copy(agoMs = 0) },
        )
        h.close()
    }

    @Test fun `resuming after a pause longer than the buffer is a jump back to live, and a short one is none`() = runTest {
        val h = harness()
        asked(h)
        h.controller.pause()
        advance(5_000)
        h.controller.play()
        advance(10_500)
        assertEquals(listOf(Kind.Started), h.told.map { it.kind })
        h.controller.pause()
        advance(h.controller.state.value.session!!.bufferSeconds * 1_000L)
        h.controller.play()
        advance(10_500)
        assertEquals(listOf(Kind.Started, Kind.Jumped), h.told.map { it.kind })
        h.close()
    }

    @Test fun `the buffer expiring is an error, a jump back to live and a wait`() = runTest {
        val h = harness()
        asked(h)
        h.media.fail(failure(PlayerFailure.Kind.BehindLiveWindow, "ERROR_CODE_BEHIND_LIVE_WINDOW"))
        h.media.buffer()
        advance(2_000)
        h.media.ready()
        advance(10_000)
        assertEquals(
            listOf(Triple(Kind.Error, null, "ERROR_CODE_BEHIND_LIVE_WINDOW"), Triple(Kind.Jumped, null, null), Triple(Kind.Waited, 2_000L, null)),
            h.told.drop(1).map { Triple(it.kind, it.tookMs, it.code) },
        )
        assertTrue("A jump away from it isn't getting past it", h.told.none { it.recovered == true })
        h.close()
    }

    @Test fun `the buffer expiring while it is paused keeps nobody waiting`() = runTest {
        val h = harness()
        asked(h)
        h.controller.pause()
        advance(1_000)
        h.media.fail(failure(PlayerFailure.Kind.BehindLiveWindow, "ERROR_CODE_BEHIND_LIVE_WINDOW"))
        h.media.buffer()
        advance(20_000)
        h.media.ready()
        h.controller.play()
        advance(10_500)
        assertEquals(listOf(Kind.Started, Kind.Error, Kind.Jumped), h.told.map { it.kind })
        h.close()
    }

    @Test fun `a channel an error ended tells of it with one last heartbeat before the tuner goes back`() = runTest {
        val h = harness()
        asked(h)
        var beatWhile = -1
        h.gateway.beforeHeartbeat = { beatWhile = h.gateway.allocated.size }
        val beats = h.gateway.beats.size
        h.media.fail(failure())
        runCurrent()
        assertEquals(beats + 1, h.gateway.beats.size)
        assertEquals(listOf(Triple(Kind.Error, "ERROR_CODE_DECODING_FAILED", false)), h.gateway.beats.last().events?.map { Triple(it.kind, it.code, it.recovered) })
        assertEquals("while it still had the tuner", 1, beatWhile)
        assertTrue(h.gateway.allocated.isEmpty())
        // Nothing follows at once: the next channel begins not asked.
        assertNull(h.media.loadLog)
        h.controller.start(TWO)
        runCurrent()
        advance(250)
        assertNull(h.gateway.beats.first { it.id != "session-0" }.events)
        h.close()
    }

    @Test fun `the tuner waits one second at most for the last heartbeat`() = runTest {
        val h = harness()
        asked(h)
        h.gateway.beforeHeartbeat = { CompletableDeferred<Unit>().await() }
        h.media.fail(failure())
        advance(999)
        assertEquals(1, h.gateway.allocated.size)
        advance(1)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `leaving gives the tuner back at once, with nothing told and nothing waited for`() = runTest {
        for (leave in listOf<Harness.() -> Unit>({ controller.stop() }, { visibility.set(false) }, { controller.release() })) {
            val h = harness()
            asked(h)
            h.controller.goLive()
            runCurrent()
            val beats = h.gateway.beats.size
            h.leave()
            runCurrent()
            assertEquals(beats, h.gateway.beats.size)
            assertTrue(h.gateway.allocated.isEmpty())
            h.close()

            // Also during the second a failure's last heartbeat has.
            val failed = harness()
            asked(failed)
            failed.gateway.beforeHeartbeat = { CompletableDeferred<Unit>().await() }
            failed.media.fail(failure())
            advance(300)
            assertEquals(1, failed.gateway.allocated.size)
            failed.leave()
            runCurrent()
            assertTrue(failed.gateway.allocated.isEmpty())
            failed.close()
        }
    }

    @Test fun `a refused heartbeat ends the channel, and no other follows it with events`() = runTest {
        val h = harness()
        asked(h)
        h.media.buffer()
        advance(1_000)
        h.media.ready()
        val refused = CompletableDeferred<Unit>()
        h.gateway.beforeHeartbeat = { refused.await(); throw ApiException(422, "unknown_field") }
        advance(10_000)
        val beats = h.gateway.beats.size
        assertEquals(listOf(Kind.Waited), h.gateway.beats.last().events?.map { it.kind })
        // Something more happens while the server makes up its mind.
        h.media.buffer()
        advance(1_000)
        h.media.ready()
        runCurrent()
        refused.complete(Unit)
        runCurrent()
        assertEquals(PlayerStatus.Error, h.controller.state.value.status)
        assertEquals(beats, h.gateway.beats.size)
        assertTrue(h.gateway.allocated.isEmpty())
        h.close()
    }

    @Test fun `another account gets no last heartbeat of this one's`() = runTest {
        val h = harness()
        asked(h)
        h.controller.goLive()
        runCurrent()
        val beats = h.gateway.beats.size
        h.gateway.active.value = false
        runCurrent()
        assertEquals(beats, h.gateway.beats.size)
        h.close()
    }

    @Test fun `the channel that follows is asked as this one was, and this one's last events wait for nothing`() = runTest {
        for (changes in listOf(false, true)) {
            val h = harness()
            h.gateway.changes = changes
            asked(h)
            h.media.buffer()
            advance(1_000)
            // Its last heartbeat gets no answer.
            h.gateway.beforeHeartbeat = { if (h.gateway.beats.last().id == "session-0") CompletableDeferred<Unit>().await() }
            h.controller.start(TWO)
            advance(500)
            assertEquals("The next one is asked for at once", "two", h.gateway.allocated.values.last().channel.id)
            advance(2_500)
            h.media.ready()
            advance(10_500)
            assertEquals("session-1", h.controller.state.value.session?.id)
            assertEquals(listOf(Kind.Started to 500L, Kind.Waited to 1_000L), h.told("session-0"))
            assertEquals("timed from the pick, and nothing of the one before", listOf(Kind.Started to 3_000L), h.told("session-1"))
            assertTrue(h.gateway.beats.filter { it.id == "session-1" }.none { it.events == null })
            h.close()
        }
    }

    @Test fun `a heartbeat of the channel left that fails takes nothing from the one that follows`() = runTest {
        for (changes in listOf(false, true)) for (inFlight in listOf(false, true)) {
            val h = harness()
            h.gateway.changes = changes
            asked(h)
            val gone = CompletableDeferred<Unit>()
            h.gateway.beforeHeartbeat = {
                if (h.gateway.beats.last().id == "session-0") {
                    gone.await()
                    throw ApiException(404, "session_not_found")
                }
                // The next one's first is still out when it fails: nothing but the ask passed on lets that be told.
                if (h.gateway.beats.count { it.id == "session-1" } == 1) CompletableDeferred<Unit>().await()
            }
            // Either the heartbeat that was due is still out at the change, or the change itself sends its last events.
            if (inFlight) advance(9_500) else h.media.loadLog!!.loadFailed(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 503"))
            h.controller.start(TWO)
            runCurrent()
            val left = h.gateway.beats.last()
            gone.complete(Unit)
            advance(500)
            h.media.ready()
            advance(500)
            val firsts = h.gateway.beats.count { it.id == "session-1" }
            h.media.fail(failure())
            advance(1_000)
            h.close()
            val case = "changes=$changes inFlight=$inFlight"
            assertEquals(case, "session-0" to (if (inFlight) emptyList() else listOf(Kind.Error)), left.id to left.events?.map { it.kind })
            assertEquals(case, 1, firsts)
            val told = h.gateway.beats.filter { it.id == "session-1" }.flatMap { it.events.orEmpty() }
            assertEquals(case, listOf(Kind.Started to null, Kind.Error to false), told.map { it.kind to it.recovered })
        }
    }

    @Test fun `a channel with nothing more to tell sends no last heartbeat when another follows`() = runTest {
        for (changes in listOf(false, true)) {
            val h = harness()
            h.gateway.changes = changes
            asked(h)
            val beats = h.gateway.beats.count { it.id == "session-0" }
            h.controller.start(TWO)
            advance(500)
            assertEquals("session-1", h.controller.state.value.session?.id)
            assertEquals(beats, h.gateway.beats.count { it.id == "session-0" })
            h.close()
        }
    }

    @Test fun `a last heartbeat says the channel was paused, and is nobody's press`() = runTest {
        for (paused in listOf(false, true)) {
            val h = harness()
            asked(h)
            if (paused) h.controller.pause()
            advance(1_000)
            h.media.loadLog!!.loadFailed(PlayerFault("ERROR_CODE_IO_BAD_HTTP_STATUS", "HTTP 503"))
            h.controller.start(TWO)
            runCurrent()
            val last = h.gateway.beats.last { it.id == "session-0" }
            assertEquals(listOf(Kind.Error), last.events?.map { it.kind })
            assertEquals(paused to false, last.paused to last.interacted)
            h.close()
        }
    }

    @Test fun `a status read while the next channel tunes takes none of its events`() = runTest {
        val h = harness()
        asked(h)
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        advance(1_000)
        val reads = h.gateway.statusCalls
        // The server settles on another step while it tunes.
        h.gateway.allocated.replaceAll { _, s -> s.copy(actualQuality = StreamQuality.FullHd) }
        advance(1_000)
        h.gateway.allocated.replaceAll { _, s -> s.copy(actualQuality = StreamQuality.Hd) }
        advance(3_000)
        assertTrue("Read, and with no heartbeat since", h.gateway.statusCalls > reads + 2)
        assertEquals(emptyList<Pair<Kind, Long?>>(), h.told("session-1"))
        h.gateway.allocated.replaceAll { _, s -> s.copy(state = LiveSessionState.Playing) }
        advance(1_000)
        h.media.ready()
        advance(10_500)
        assertEquals(listOf(Kind.Quality, Kind.Started), h.told("session-1").map { it.first })
        h.close()
    }

    @Test fun `a channel picked while another is asked for keeps what there is to tell`() = runTest {
        val h = harness()
        asked(h)
        val hold = CompletableDeferred<Unit>()
        h.gateway.beforeStart = { hold.await() }
        h.controller.selectQuality(StreamQuality.Hd)
        advance(500)
        val before = h.controller.state.value.session
        h.controller.start(TWO)
        hold.complete(Unit)
        advance(500)
        h.media.ready()
        advance(10_500)
        val after = h.controller.state.value.session
        h.close()
        assertNull("The server hadn't answered yet", before)
        assertEquals("two", after?.channel?.id)
        assertEquals(listOf(Kind.Quality, Kind.Started), h.told.drop(1).map { it.kind })
    }

    @Test fun `a channel stopped for a recording is no error of the player's`() = runTest {
        val h = harness()
        h.gateway.asks = true
        warnOfTakeover(h, atMs = 25_000)
        advance(15_000)
        // Its playlist and segments went with the tuner.
        h.media.fail(failure(PlayerFailure.Kind.Http, "ERROR_CODE_IO_BAD_HTTP_STATUS"))
        advance(1_000)
        assertEquals("recording", h.controller.state.value.reason)
        assertNotNull(h.gateway.beats.last().events)
        assertEquals(emptyList<LogEvent>(), h.told.filter { it.kind == Kind.Error })
        h.close()
    }

    @Test fun `a channel that ends while its stream is loaded again stopped on the error that was for`() = runTest {
        val h = harness()
        asked(h)
        h.media.fail(failure(PlayerFailure.Kind.BehindLiveWindow, "ERROR_CODE_BEHIND_LIVE_WINDOW"))
        h.media.buffer()
        advance(11_000)
        assertEquals(listOf(null), h.told.filter { it.kind == Kind.Error }.map { it.recovered })
        h.media.end()
        advance(1_000)
        assertEquals("signal_lost", h.controller.state.value.reason)
        assertEquals(listOf("ERROR_CODE_BEHIND_LIVE_WINDOW" to null, "ERROR_CODE_BEHIND_LIVE_WINDOW" to false), h.told.filter { it.kind == Kind.Error }.map { it.code to it.recovered })
        h.close()
    }

    @Test fun `a frame of the channel before isn't the next one's first picture, whenever it comes`() = runTest {
        for (changes in listOf(false, true)) {
            // Each turn later, the old channel's frame comes a step further into what the next one's answer sets off, to after its load.
            val drawn = (0..40).count { turns ->
                val h = harness()
                h.gateway.changes = changes
                h.gateway.statusWaits = true
                asked(h)
                h.gateway.initialState = LiveSessionState.Starting
                h.controller.start(TWO)
                advance(3_000)
                h.gateway.allocated.replaceAll { _, s -> s.copy(state = LiveSessionState.Playing) }
                val loads = h.media.loads.size
                h.gateway.played.complete(Unit)
                val drew = async {
                    repeat(turns) { yield() }
                    (h.media.loads.size == loads).also { if (it) h.media.renderFrame() }
                }
                runCurrent()
                assertEquals(loads + 1, h.media.loads.size)
                advance(2_000)
                h.media.ready()
                advance(10_500)
                h.close()
                assertEquals("changes=$changes turns=$turns", listOf(Kind.Started to 5_000L), h.told("session-1"))
                drew.await()
            }
            assertTrue("$drawn", drawn in 1..40)
        }
    }

    @Test fun `a channel begins with its first frame, and waits until there is enough to play`() = runTest {
        val h = harness()
        h.gateway.asks = true
        h.media.readyOnLoad = false
        h.controller.start(ONE)
        advance(500)
        h.media.renderFrame()
        advance(750)
        h.media.ready()
        advance(20_000)
        h.close()
        assertEquals(listOf(Kind.Started to 500L, Kind.Waited to 750L), h.told.map { it.kind to it.tookMs })
    }

    @Test fun `a channel that never shows a frame begins when the player plays it`() = runTest {
        val h = harness()
        h.media.renderOnReady = false
        asked(h)
        advance(10_000)
        assertEquals(listOf(Kind.Started to 500L), h.told.map { it.kind to it.tookMs })
        h.close()
    }

    @Test fun `the next channel's loads are followed from the first, and the last one's no more`() = runTest {
        for (changes in listOf(false, true)) {
            val h = harness()
            h.gateway.changes = changes
            asked(h)
            val before = h.media.loadLogs.size
            h.controller.start(TWO)
            advance(500)
            assertEquals(before + 1, h.media.loadLogs.size)
            assertNotNull("Known to the player as it loads", h.media.loadLogs.last())
            assertSame(h.media.loadLog, h.media.loadLogs.last())
            h.close()
        }
    }

    @Test fun `what the channel being left still loads isn't told of the one it changes to`() = runTest {
        val h = harness()
        h.gateway.changes = true
        asked(h)
        assertNotNull(h.media.loadLog)
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        advance(1_000)
        assertNull("The player still shows the old one", h.media.loadLog)
        h.media.fail(failure())
        advance(1_000)
        assertEquals(emptyList<Pair<Kind, Long?>>(), h.told("session-1"))
        h.gateway.nextReply = h.gateway.view().copy(state = LiveSessionState.Playing)
        advance(1_000)
        assertNotNull(h.media.loadLog)
        h.close()
    }

    @Test fun `Stay goes on with the channel's picture, which is no first one`() = runTest {
        val h = harness()
        h.gateway.changes = true
        asked(h)
        h.gateway.initialState = LiveSessionState.Starting
        h.controller.start(TWO)
        advance(1_000)
        h.controller.stay()
        advance(20_500)
        assertEquals("session-0", h.controller.state.value.session?.id)
        assertEquals(emptyList<LogEvent>(), h.gateway.beats.last().events)
        assertEquals(listOf(Kind.Started), h.told.map { it.kind })
        h.close()
    }

    @Test fun `a picked quality is the first event of its session`() = runTest {
        val h = harness()
        asked(h)
        h.controller.selectQuality(StreamQuality.Hd)
        advance(500)
        h.media.ready()
        advance(10_500)
        assertEquals(2, h.gateway.requests.size)
        val events = h.gateway.beats.filter { it.id == "session-1" }.flatMap { it.events.orEmpty() }.map { it.copy(agoMs = 0) }
        assertEquals(listOf(LogEvent(Kind.Quality, from = "1080p", to = "720p", why = "picked in the player"), LogEvent(Kind.Started, tookMs = 500)), events)
        h.close()
    }

    @Test fun `an output that fails is told as an error, got past once the old one plays`() = runTest {
        val h = harness()
        h.gateway.automatic = true
        h.preferences.quality.value = StreamQuality.Auto
        asked(h)
        h.media.renderOnReady = false
        h.gateway.nextReply = h.gateway.view().copy(directive = LiveOutputDirective(2, "http://srv/new/live.m3u8", "1080", "720", "bandwidth"))
        advance(10_000)
        assertEquals("http://srv/new/live.m3u8", h.media.loads.last().url)
        h.media.fail(failure())
        advance(1_000)
        h.media.ready()
        advance(10_000)
        assertEquals(1, h.told.count { it.kind == Kind.Error && it.code == "ERROR_CODE_DECODING_FAILED" })
        assertTrue(h.told.none { it.recovered == false })
        assertEquals(1, h.gateway.requests.size)
        h.close()
    }
}
