package media.watchmy.client.presentation.live

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import media.watchmy.client.model.AppServices
import media.watchmy.client.model.LastChannels
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.LiveTarget
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.changeFailed
import media.watchmy.client.model.changing
import media.watchmy.client.model.lastChannelKey

/**
 * The channel playing while the person is in Live TV. One controller, made at
 * the first pick, serves the full picture and the guide alike, so opening the
 * guide, or going back to it from the full picture, never stops the channel.
 * It goes when the person leaves Live TV ([leave]): another section, or
 * another play.
 *
 * A channel changes only when the person picks one ([watch]). The channel
 * left becomes Last channel, kept on the device for this server and account
 * ([key], from [lastChannelKey]) so it outlives the player and the app.
 * Staying on the channel a change is leaving ([stay]) puts Last channel back
 * as it was.
 */
class LiveWatching(
    private val create: () -> LivePlaybackController,
    private val lastChannels: LastChannels = LastChannels.None,
    private val key: String? = null,
) {
    private val held = MutableStateFlow<LivePlaybackController?>(null)

    /** The controller while there is one; null before the first pick and after [leave]. */
    val current: StateFlow<LivePlaybackController?> = held.asStateFlow()

    private val last = MutableStateFlow(key?.let(lastChannels::recalled))

    /** Last channel's id, the channel watched before this one; null until there has been one. */
    val lastChannelId: StateFlow<String?> = last.asStateFlow()

    /** Last channel as it was before the pick of a change still under way, for [stay]. */
    private var lastBefore: String? = null
    private var released = false

    /** The controller, made now if there is none yet. */
    fun controller(): LivePlaybackController = held.value ?: create().also { held.value = it }

    /**
     * Picks [channel]: the full picture changes to it, and the channel being
     * left becomes Last channel. Picking the channel a change is leaving stays
     * on it, and picking the one already playing changes nothing.
     */
    fun watch(channel: LiveChannel) {
        if (released) return
        val controller = controller()
        val state = controller.state.value
        val change = state.change
        if (change != null && change.from.id == channel.id && (state.changing || state.changeFailed != null)) {
            stay()
            return
        }
        val from = state.leaving()
        if (from != null && from.id != channel.id && !(state.target?.channel?.id == channel.id && state.status in ON)) {
            // A pick during a change replaces it: the channel left is still the one the change is leaving.
            if (change == null) lastBefore = last.value
            keep(from.id)
        }
        controller.start(LiveTarget(channel))
    }

    /** Goes to Last channel, if it is in [channels]; the channel left becomes Last channel in its place. */
    fun watchLast(channels: List<LiveChannel>): Boolean {
        val channel = lastChannel(channels) ?: return false
        watch(channel)
        return true
    }

    /** Stays on the channel a change is leaving, during the change or after it failed; Last channel goes back to what it was. */
    fun stay() {
        val controller = held.value ?: return
        val change = controller.state.value.change ?: return
        controller.stay()
        if (last.value == change.from.id) keep(lastBefore)
        lastBefore = null
    }

    /** On now's entries for [channels]: Last channel first, then each channel. */
    fun onNow(channels: List<LiveChannel>): OnNow = OnNow(lastChannel(channels), channels)

    /**
     * Last channel from [channels], as On now's first entry and the Last key
     * offer it: none while it is the channel on screen or tuning, or once it
     * is no longer listed. During a change, and after one failed, it is the
     * channel being left: the way back, which picking stays on.
     */
    fun lastChannel(channels: List<LiveChannel>): LiveChannel? {
        val id = last.value ?: return null
        val state = held.value?.state?.value
        if (state != null && id == state.target?.channel?.id && state.status in ON) return null
        return channels.firstOrNull { it.id == id }
    }

    /**
     * The channel being watched: the one playing, or the one a change is
     * leaving while it tunes, or the one tuning when nothing played before.
     */
    fun watching(): LiveChannel? {
        val state = held.value?.state?.value ?: return null
        return state.change?.takeIf { !it.failed }?.from
            ?: state.target?.channel?.takeIf { state.status in ON }
    }

    /** Moving in the guide or in On now counts as the person being there, for Still watching. */
    fun noteInput() { held.value?.noteUserInput() }

    /** Stops the channel and keeps the controller, as leaving the full picture for Home does. */
    fun stop() { held.value?.stop() }

    /** The person left Live TV: the channel stops and the controller goes. */
    fun leave() {
        held.value?.release()
        held.value = null
        lastBefore = null
    }

    /** The signed-in screens went (a switch of server or account). */
    fun release() {
        leave()
        released = true
    }

    private fun keep(id: String?) {
        last.value = id
        key?.let { lastChannels.keep(it, id) }
    }

    private fun LivePlayerState.leaving(): LiveChannel? =
        change?.from ?: target?.channel?.takeIf { status in listOf(PlayerStatus.Playing, PlayerStatus.Paused, PlayerStatus.Buffering) }

    companion object {
        private val ON = listOf(PlayerStatus.Loading, PlayerStatus.Playing, PlayerStatus.Paused, PlayerStatus.Buffering)

        /** The holder for the server and account in use now, whose Last channel it keeps. */
        fun forSignIn(services: AppServices): LiveWatching = LiveWatching(
            services.livePlayback::create, services.lastChannels,
            lastChannelKey(services.servers.current.value?.server?.id, services.auth.user.value?.id),
        )
    }
}

/**
 * On now's entries: Last channel first when there is one, then every channel
 * in the order given. [last] stays in the list below too, where it is in
 * channel order.
 */
data class OnNow(val last: LiveChannel?, val channels: List<LiveChannel>) {
    /** The entry focus opens on: Last channel when there is one, so ◀ then OK goes back; else the channel being watched. */
    fun opening(watchingId: String?): String? = last?.id?.let { LAST } ?: watchingId

    companion object {
        /** Last channel's key in On now, apart from the same channel's own row. */
        const val LAST = "last"
    }
}
