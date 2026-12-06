package media.watchmy.client.mobile.live

import androidx.media3.common.Player
import kotlinx.coroutines.flow.MutableStateFlow
import media.watchmy.client.model.LiveChange
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.LiveSession
import media.watchmy.client.model.LiveSessionState
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality

/**
 * A live controller that plays at once and counts what the screens ask of it.
 * With [tuneSlowly] a change of channel stays tuning, over the channel it
 * leaves, until the test calls [tuned] or [failChange].
 */
internal class RecordingLiveController : LivePlaybackController {
    override val state = MutableStateFlow(LivePlayerState())
    override val player = MutableStateFlow<Player?>(null)
    var tuneSlowly = false
    var starts = 0
    var stops = 0
    var stays = 0
    var retries = 0
    var releases = 0

    override fun start(target: LiveTarget) {
        starts++
        val before = state.value
        val from = before.change?.from ?: before.target?.channel?.takeIf { before.status == PlayerStatus.Playing || before.status == PlayerStatus.Paused }
        if (tuneSlowly && from != null && from.id != target.channel.id) {
            state.value = before.copy(target = target, status = PlayerStatus.Loading, change = LiveChange(from, moving = true), error = null)
        } else {
            state.value = before.copy(target = target, status = PlayerStatus.Playing, change = null, error = null, session = session(target))
        }
    }

    /** The change being tuned plays. */
    fun tuned() {
        state.value = state.value.copy(status = PlayerStatus.Playing, change = null, session = state.value.target?.let(::session))
    }

    /** The change being tuned fails, as a busy tuner would. */
    fun failChange() {
        val change = state.value.change ?: return
        state.value = state.value.copy(status = PlayerStatus.Error, error = "All tuners are in use.", change = change.copy(failed = true))
    }

    override fun stay() {
        val change = state.value.change ?: return
        stays++
        state.value = state.value.copy(target = LiveTarget(change.from), status = PlayerStatus.Playing, change = null, error = null, session = session(LiveTarget(change.from)))
    }

    override fun play() { state.value = state.value.copy(status = PlayerStatus.Playing) }
    override fun pause() { state.value = state.value.copy(status = PlayerStatus.Paused, atLiveEdge = false) }
    override fun togglePlayPause() { if (state.value.status == PlayerStatus.Paused) play() else pause() }
    override fun goLive() { state.value = state.value.copy(status = PlayerStatus.Playing, atLiveEdge = true) }
    override fun selectQuality(quality: StreamQuality) { state.value = state.value.copy(quality = quality) }
    override fun noteUserInput() = Unit
    override fun answerStillWatching(keepWatching: Boolean) = Unit
    override fun retry() {
        retries++
        state.value.target?.let(::start)
    }
    override fun stop() { stops++; state.value = state.value.copy(status = PlayerStatus.Ended, session = null, change = null) }
    override fun release() { releases++; stop() }

    private fun session(target: LiveTarget) = LiveSession("test-$starts", target.channel, LiveSessionState.Playing, state.value.quality, null)
}
