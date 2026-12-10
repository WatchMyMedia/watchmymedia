package media.watchmy.client.core.playback.player

import androidx.media3.common.Timeline
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.LoadControl
import androidx.media3.exoplayer.analytics.PlayerId
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.TrackGroupArray
import androidx.media3.exoplayer.trackselection.ExoTrackSelection
import androidx.media3.exoplayer.upstream.Allocator

/**
 * Media3's load control with one exception to its byte target: a player
 * that waits to play with [STARVED_BUFFER_US] already in hand is short of
 * one track, not of time, so from then on that stream loads on until the
 * media takes [limitBytes].
 *
 * Without it a muxed stream whose sound runs out before its picture locks
 * up: the target is spent on picture the player can't show yet, so nothing
 * loads the sound it waits for. The default target (about 144 MB for video
 * and audio) holds only 17 s of a 68 Mbps 4K stream, and a Google TV
 * Streamer sat that way with 16 s in hand and its passthrough sound run dry
 * on 2026-12-10, until the viewer left the player. It ran dry about once a
 * minute: the target held the stream right at the point where the sound
 * runs out, so the larger allowance stays for the rest of the stream, not
 * only while the player waits.
 *
 * Every other call goes to [inner] by hand: Kotlin's `by` doesn't pass on
 * an interface's Java default methods, and LoadControl's defaults for the
 * calls Media3 makes say they aren't implemented.
 */
@UnstableApi
internal class StarvedLoadControl(
    private val inner: LoadControl,
    private val limitBytes: Long = heapLimitBytes(),
) : LoadControl {
    /** The stream (Media3's period) that has starved; a new load is a new period and starts at Media3's target. */
    private var starvedPeriod: Any? = null

    override fun shouldContinueLoading(parameters: LoadControl.Parameters): Boolean {
        if (inner.shouldContinueLoading(parameters)) return true
        val period = parameters.mediaPeriodId.periodUid
        if (starved(parameters)) starvedPeriod = period
        return period == starvedPeriod && inner.getAllocator(parameters.playerId).totalBytesAllocated < limitBytes
    }

    override fun onPrepared(playerId: PlayerId) = inner.onPrepared(playerId)

    override fun onTracksSelected(
        parameters: LoadControl.Parameters,
        trackGroups: TrackGroupArray,
        trackSelections: Array<out ExoTrackSelection?>,
    ) = inner.onTracksSelected(parameters, trackGroups, trackSelections)

    override fun onStopped(playerId: PlayerId) = inner.onStopped(playerId)

    override fun onReleased(playerId: PlayerId) = inner.onReleased(playerId)

    override fun getAllocator(playerId: PlayerId): Allocator = inner.getAllocator(playerId)

    override fun getBackBufferDurationUs(playerId: PlayerId): Long = inner.getBackBufferDurationUs(playerId)

    override fun retainBackBufferFromKeyframe(playerId: PlayerId): Boolean = inner.retainBackBufferFromKeyframe(playerId)

    override fun shouldStartPlayback(parameters: LoadControl.Parameters): Boolean = inner.shouldStartPlayback(parameters)

    override fun shouldContinuePreloading(playerId: PlayerId, timeline: Timeline, mediaPeriodId: MediaSource.MediaPeriodId, bufferedDurationUs: Long): Boolean =
        inner.shouldContinuePreloading(playerId, timeline, mediaPeriodId, bufferedDurationUs)

    private fun starved(p: LoadControl.Parameters): Boolean =
        p.playWhenReady && p.rebuffering && p.bufferedDurationUs >= STARVED_BUFFER_US

    companion object {
        /**
         * In hand while still waiting: Media3 plays on 2 s after a rebuffer
         * once its tracks have what they need, so this long is no wait on the
         * network.
         */
        const val STARVED_BUFFER_US = 10_000_000L

        /**
         * The most the media may take while starved: Media3's own largest
         * target, and never more than half the app's heap (192 MB of a
         * Google TV Streamer's 384 MB), so a low-memory device gets nothing
         * past its usual target.
         */
        fun heapLimitBytes(maxHeapBytes: Long = Runtime.getRuntime().maxMemory()): Long =
            minOf(DefaultLoadControl.DEFAULT_MAX_BUFFER_SIZE.toLong(), maxHeapBytes / 2)
    }
}
