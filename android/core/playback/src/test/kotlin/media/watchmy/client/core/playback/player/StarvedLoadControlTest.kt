package media.watchmy.client.core.playback.player

import androidx.media3.common.C
import androidx.media3.common.Timeline
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.LoadControl
import androidx.media3.exoplayer.analytics.PlayerId
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.TrackGroupArray
import androidx.media3.exoplayer.upstream.Allocator
import androidx.media3.exoplayer.upstream.DefaultAllocator
import androidx.media3.test.utils.FakeTimeline
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * A player waiting with plenty in hand loads past Media3's byte target, up
 * to a limit, so a track that ran out first (the sound of a 68 Mbps stream,
 * on a Google TV Streamer) can come in, and that stream keeps the limit;
 * any other wait, and any other stream, is Media3's own.
 */
@androidx.annotation.OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class StarvedLoadControlTest {
    /** Media3's answer, and an allocator holding [allocated] bytes. */
    private class Inner(var loads: Boolean = false) : LoadControl {
        val allocator = DefaultAllocator(true, C.DEFAULT_BUFFER_SEGMENT_SIZE)

        fun allocate(bytes: Long) = repeat((bytes / C.DEFAULT_BUFFER_SEGMENT_SIZE).toInt()) { allocator.allocate() }

        override fun getAllocator(playerId: PlayerId): Allocator = allocator

        override fun shouldContinueLoading(parameters: LoadControl.Parameters) = loads
    }

    private val limit = 64L * C.DEFAULT_BUFFER_SEGMENT_SIZE
    private val inner = Inner()
    private val control = StarvedLoadControl(inner, limit)

    /** One period, as Media3's own load control reads the stream's address from it. */
    private val timeline: Timeline = FakeTimeline()

    private val stream = MediaSource.MediaPeriodId(timeline.getUidOfPeriod(0))

    private fun parameters(
        inHandMs: Long,
        playWhenReady: Boolean = true,
        rebuffering: Boolean = true,
        period: MediaSource.MediaPeriodId = stream,
    ) = LoadControl.Parameters(
        PlayerId.UNSET,
        timeline,
        period,
        3_857_500_000L,
        inHandMs * 1_000,
        1f,
        playWhenReady,
        rebuffering,
        C.TIME_UNSET,
        C.TIME_UNSET,
    )

    @Test
    fun loadsWheneverMedia3Would() {
        inner.loads = true
        inner.allocate(2 * limit)
        assertTrue(control.shouldContinueLoading(parameters(inHandMs = 1_000, rebuffering = false)))
    }

    @Test
    fun aPlayerWaitingWithPlentyInHandLoadsPastTheTarget() {
        inner.allocate(limit / 2)
        assertTrue(control.shouldContinueLoading(parameters(inHandMs = 16_000)))
    }

    @Test
    fun butNotPastTheLimit() {
        inner.allocate(limit)
        assertFalse(control.shouldContinueLoading(parameters(inHandMs = 16_000)))
    }

    @Test
    fun aPlayerWaitingOnTheNetworkIsMedia3s() {
        assertFalse(control.shouldContinueLoading(parameters(inHandMs = 2_000)))
    }

    @Test
    fun aPlayingOrPausedPlayerIsMedia3s() {
        assertFalse("playing with its target full", control.shouldContinueLoading(parameters(inHandMs = 16_000, rebuffering = false)))
        assertFalse("paused", control.shouldContinueLoading(parameters(inHandMs = 16_000, playWhenReady = false, rebuffering = false)))
    }

    @Test
    fun aStreamThatStarvedKeepsTheLimitOnceItPlaysOn() {
        // Back at Media3's target the sound would run out again: the stream sat right where it runs dry.
        inner.allocate(limit / 2)
        assertTrue(control.shouldContinueLoading(parameters(inHandMs = 16_000)))
        assertTrue("playing", control.shouldContinueLoading(parameters(inHandMs = 20_000, rebuffering = false)))
        assertTrue("paused", control.shouldContinueLoading(parameters(inHandMs = 20_000, playWhenReady = false, rebuffering = false)))
        inner.allocate(limit / 2)
        assertFalse("at the limit", control.shouldContinueLoading(parameters(inHandMs = 22_000, rebuffering = false)))
    }

    @Test
    fun aNewStreamStartsAtMedia3sTargetAgain() {
        inner.allocate(limit / 2)
        assertTrue(control.shouldContinueLoading(parameters(inHandMs = 16_000)))
        val next = MediaSource.MediaPeriodId(Any())
        assertFalse(control.shouldContinueLoading(parameters(inHandMs = 16_000, rebuffering = false, period = next)))
    }

    @Test
    fun theLimitIsHalfTheHeapUpToMedia3sLargestTarget() {
        val mb = 1L shl 20
        assertEquals(192 * mb, StarvedLoadControl.heapLimitBytes(384 * mb))
        assertEquals(128 * mb, StarvedLoadControl.heapLimitBytes(256 * mb))
        assertEquals(DefaultLoadControl.DEFAULT_MAX_BUFFER_SIZE.toLong(), StarvedLoadControl.heapLimitBytes(1024 * mb))
    }

    @Test
    fun everythingElseIsMedia3s() {
        // Each call Media3 makes reaches its own load control: LoadControl's defaults for them throw.
        val real = StarvedLoadControl(DefaultLoadControl.Builder().setBackBuffer(30_000, true).build())
        real.onPrepared(PlayerId.UNSET)
        real.onTracksSelected(parameters(inHandMs = 0), TrackGroupArray.EMPTY, emptyArray())
        // The back buffer the phone keeps.
        assertEquals(30_000_000L, real.getBackBufferDurationUs(PlayerId.UNSET))
        assertTrue(real.retainBackBufferFromKeyframe(PlayerId.UNSET))
        assertTrue(real.shouldStartPlayback(parameters(inHandMs = 16_000)))
        assertFalse(real.shouldStartPlayback(parameters(inHandMs = 500)))
        real.onStopped(PlayerId.UNSET)
        real.onReleased(PlayerId.UNSET)
    }
}
