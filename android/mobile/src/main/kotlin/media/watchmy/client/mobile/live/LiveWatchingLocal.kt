package media.watchmy.client.mobile.live

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.MutableStateFlow
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.liveMinutesLeft
import media.watchmy.client.model.nextAt
import media.watchmy.client.model.onAt
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.ui.LocalAppServices

/**
 * The channel playing while the person is in Live TV. The nav host holds it
 * while the Live TV guide or the player is the page on top, so the player and
 * the tablet's guide draw one controller; null where there is no nav host.
 */
// One holder for the nav host's Live TV pages, handed down as the watchlist's controls are.
@Suppress("ComposeCompositionLocalUsage")
internal val LocalLiveWatching = staticCompositionLocalOf<LiveWatching?> { null }

/**
 * The nav host's [LiveWatching], or one of the screen's own, released when it
 * goes, where a screen is drawn on its own (tests, the harness).
 */
@Composable
internal fun rememberLiveWatching(): LiveWatching {
    val held = LocalLiveWatching.current
    val services = LocalAppServices.current
    val own = remember(services, held) { if (held == null) LiveWatching.forSignIn(services) else null }
    DisposableEffect(own) { onDispose { own?.release() } }
    return held ?: own!!
}

/** A channel playing, tuning or paused: the states with a picture to show. */
internal val LIVE_ON = listOf(PlayerStatus.Loading, PlayerStatus.Playing, PlayerStatus.Paused, PlayerStatus.Buffering)

/** The channel on in Live TV: its [controller], and the [channelId] being watched (during a change, the one it is leaving). */
internal class ChannelOn(val controller: LivePlaybackController, val channelId: String)

/** [watching]'s channel while one is on, for the guide's picture; null before the first pick, after a stop and outside Live TV. */
@Composable
internal fun rememberChannelOn(watching: LiveWatching?): ChannelOn? {
    val none = remember { MutableStateFlow<LivePlaybackController?>(null) }
    val stopped = remember { MutableStateFlow(LivePlayerState(status = PlayerStatus.Ended)) }
    val held by (watching?.current ?: none).collectAsStateWithLifecycle()
    val state by (held?.state ?: stopped).collectAsStateWithLifecycle()
    val id = state.change?.takeIf { !it.failed }?.from?.id ?: state.target?.channel?.id
    val controller = held
    return remember(controller, id, state.status in LIVE_ON || state.askStillWatching) {
        if (controller != null && id != null && (state.status in LIVE_ON || state.askStillWatching)) ChannelOn(controller, id) else null
    }
}

/** "48 min left · then Night Ferry at 9:00": what is on and what comes next, for On now. */
internal fun onNowThen(channel: LiveChannel, now: Long, format: LiveClockFormat): String? {
    val on = channel.onAt(now) ?: return null
    val next = channel.nextAt(now)
    return listOfNotNull(liveMinutesLeft(now, on.endMs), next?.let { "then ${it.title} at ${format.shortTime(it.startMs)}" }).joinToString(" · ")
}

/** "4.1 NFLD · Valley Bake-Off · 18 min left": the picture's label in the guide and on its side. */
internal fun pictureLabel(channel: LiveChannel, now: Long): String =
    "${channel.number} ${channel.name}" + (channel.onAt(now)?.let { " · ${it.title} · ${liveMinutesLeft(now, it.endMs)}" } ?: "")

/**
 * Moving through On now or the guide counts as the person being there, for
 * Still watching: every touch that starts inside, before the list takes it.
 */
internal fun Modifier.countsAsLiveInput(onInput: () -> Unit): Modifier = pointerInput(onInput) {
    awaitPointerEventScope {
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            if (event.type == PointerEventType.Press || event.type == PointerEventType.Scroll) onInput()
        }
    }
}
