package media.watchmy.client.tv.live

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.tv.material3.Text
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.liveMinutesLeft
import media.watchmy.client.model.onAt
import media.watchmy.client.model.progressAt
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.LiveProgress
import kotlin.math.roundToInt

/**
 * The channel playing while Live TV is open, held by the nav host for as
 * long as the Live TV guide or the player is on top, so the guide and the
 * player draw the same channel and moving between them never stops it.
 * Null outside the nav host (a cast to this TV, tests, previews), where the
 * player keeps a holder of its own.
 */
@Suppress("ComposeCompositionLocalUsage")
internal val LocalLiveWatching = staticCompositionLocalOf<LiveWatching?> { null }

/**
 * The player's holder: the nav host's, or, given a [controller] (a cast,
 * a test) or outside the nav host, one of the player's own that goes with it.
 */
@Composable
internal fun rememberLiveWatching(controller: LivePlaybackController?): LiveWatching {
    val shared = LocalLiveWatching.current
    if (controller == null && shared != null) return shared
    val services = LocalAppServices.current
    val own = remember(services, controller) { LiveWatching({ controller ?: services.livePlayback.create() }) }
    DisposableEffect(own) { onDispose { own.release() } }
    return own
}

/**
 * The channel being watched, read as state so a change of channel or of
 * its playing draws again: the one playing, or the one a change is leaving
 * while it tunes. Null while nothing plays.
 */
@Composable
internal fun watchedChannel(holder: LiveWatching): LiveChannel? {
    val controller by holder.current.collectAsStateWithLifecycle()
    val state = controller?.state?.collectAsStateWithLifecycle()?.value ?: return null
    // Read above so this draws again when it changes; the holder decides which channel it is.
    return if (state.target == null) null else holder.watching()
}

/** The picture in the guide's corner: as wide as the details' own picture was, 16:9. */
internal val GuidePictureWidth = 528.dp
internal val GuidePictureHeight = 297.dp

/** Between the details and the picture beside them. */
internal val GuidePictureGap = 48.dp

/** How much of a row the picture and its gap take at the right of the guide's top. */
internal val GuidePictureRoom = GuidePictureWidth + GuidePictureGap

/** The picture's label: "4.1 NFLD · Valley Bake-Off · 18 min left". */
internal fun guidePictureLabel(channel: LiveChannel, state: LivePlayerState, now: Long): String {
    val on = channel.onAt(now)
    return buildList {
        on?.let { add(it.title) }
        when {
            state.status == PlayerStatus.Paused -> add(pausedLeft(state))
            on != null -> add(liveMinutesLeft(now, on.endMs))
        }
    }.joinToString(" · ")
}

/** "Paused · the tuner is given back in 4:12": a paused channel behind the guide still gives its tuner back. */
private fun pausedLeft(state: LivePlayerState): String {
    val pause = state.session?.pauseRemainingSeconds ?: 300
    return "Paused · tuner given back in ${pause / 60}:${(pause % 60).toString().padStart(2, '0')}"
}

/**
 * The channel playing, in the guide's top right corner where the focused
 * programme's picture was: Live (or Paused) on it, how far the programme
 * has got along its foot, and under it what it is. [video] draws the
 * picture itself; over the player's guide it is empty, since the player's
 * own picture moves under this place ([onPlaced] says where it is). It
 * reads as one thing to TalkBack and takes no focus.
 */
@Composable
internal fun LiveGuidePicture(
    channel: LiveChannel,
    state: LivePlayerState,
    now: Long,
    modifier: Modifier = Modifier,
    onPlaced: ((Rect) -> Unit)? = null,
    video: @Composable () -> Unit = {},
) {
    val on = channel.onAt(now)
    val label = guidePictureLabel(channel, state, now)
    val shape = RoundedCornerShape(14.dp)
    Column(
        modifier.width(GuidePictureWidth).clearAndSetSemantics {
            contentDescription = "Playing: ${channel.number} ${channel.name}" + (on?.let { ", ${it.title}" } ?: "")
        },
    ) {
        Box(
            Modifier.size(GuidePictureWidth, GuidePictureHeight)
                .then(if (onPlaced != null) Modifier.onGloballyPositioned { onPlaced(it.boundsInRoot()) } else Modifier)
                .clip(shape),
        ) {
            video()
            if (state.status == PlayerStatus.Paused) PlainTag("Paused", Modifier.padding(14.dp))
            else RecTag("Live", Modifier.padding(14.dp))
            on?.let { LiveProgress(it.progressAt(now), Modifier.align(Alignment.BottomStart).fillMaxWidth(), height = 6.dp, track = Color.White.copy(alpha = .22f)) }
            Box(Modifier.fillMaxSize().border(2.dp, Color.White.copy(alpha = .14f), shape))
        }
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(color = WmmColors.Text, fontWeight = FontWeight.Bold)) { append("${channel.number} ${channel.name}") }
                if (label.isNotEmpty()) append(" · $label")
            },
            style = TvType.Caption, color = TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(top = 10.dp),
        )
    }
}

/**
 * Where the player's picture is: the whole screen, or [slot] (the guide's
 * corner, in the player's own coordinates) as [progress] goes from 0 to 1.
 * Both are read as the picture is laid out, so the move lays it out again
 * each frame without drawing anything else again, and the picture stays
 * where it is in the composition, never made again.
 */
internal fun Modifier.livePicturePlace(progress: () -> Float, slot: () -> Rect?): Modifier = layout { measurable, constraints ->
    val width = constraints.maxWidth
    val height = constraints.maxHeight
    val small = slot()
    val p = if (small == null) 0f else progress().coerceIn(0f, 1f)
    fun between(full: Float, corner: Float?) = full + ((corner ?: full) - full) * p
    val left = between(0f, small?.left).roundToInt()
    val top = between(0f, small?.top).roundToInt()
    val w = between(width.toFloat(), small?.width).roundToInt().coerceAtLeast(1)
    val h = between(height.toFloat(), small?.height).roundToInt().coerceAtLeast(1)
    val placeable = measurable.measure(Constraints.fixed(w, h))
    layout(width, height) { placeable.place(left, top) }
}

/** The mark by the channel being watched, in the guide: three gold bars, as a level meter shows playing. */
@Composable
internal fun PlayingMark(modifier: Modifier = Modifier) {
    Row(
        modifier.size(24.dp).padding(start = 4.dp, end = 4.dp, bottom = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
        verticalAlignment = Alignment.Bottom,
    ) {
        for (bar in listOf(10, 16, 12)) Box(Modifier.width(4.dp).height(bar.dp).background(WmmColors.Accent, RoundedCornerShape(1.dp)))
    }
}

/** The banner's mark while a change tunes, where Live will be: a spinner and Tuning. */
@Composable
internal fun TuningTag(modifier: Modifier = Modifier) {
    Row(
        modifier.border(2.dp, TvPalette.Line3, RoundedCornerShape(8.dp)).height(44.dp).padding(horizontal = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        CircularProgressIndicator(Modifier.size(26.dp), color = WmmColors.Accent, trackColor = Color.White.copy(alpha = .25f), strokeWidth = 4.dp)
        Text("Tuning", style = TvType.Caption.copy(fontWeight = FontWeight.Bold), color = WmmColors.TextSoft, maxLines = 1)
    }
}

/** What a change that failed offers, and what each of its buttons does. */
internal class ChangeFailedActions(val onBack: () -> Unit, val onOnNow: () -> Unit, val onRetry: () -> Unit)

/**
 * A change of channel that failed, over the dimmed picture of the channel
 * it was leaving: why, in the player's usual words, then the way back
 * first and focused ("Back to 4.1 NFLD"), On now, and Try again on the
 * channel that failed.
 */
@Composable
internal fun LiveChangeFailed(
    problem: LiveProblem,
    from: LiveChannel,
    to: LiveChannel,
    actions: ChangeFailedActions,
    focus: FocusRequester,
    modifier: Modifier = Modifier,
    listings: Boolean = true,
) {
    val shape = RoundedCornerShape(28.dp)
    Box(modifier.fillMaxSize().background(Color.Black.copy(alpha = .62f)), contentAlignment = Alignment.Center) {
        Column(
            Modifier.width(1040.dp).background(Color(0xFF151517), shape).border(2.dp, WmmColors.Line2, shape).padding(56.dp)
                .focusGroup().semantics { liveRegion = LiveRegionMode.Assertive },
            verticalArrangement = Arrangement.spacedBy(24.dp),
        ) {
            Text(problem.title, style = TvType.Title, color = WmmColors.Text)
            Text(problem.body, style = TvType.Body, color = WmmColors.TextSoft)
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(24.dp), verticalAlignment = Alignment.CenterVertically) {
                TvButton("Back to ${from.number} ${from.name}", actions.onBack, Modifier.focusRequester(focus), style = TvButtonStyle.Primary, growFrom = TransformOrigin(0f, 0.5f))
                TvButton(if (listings) "On now" else "Channels", actions.onOnNow)
                TvButton("Try ${to.number} again", actions.onRetry)
            }
        }
    }
}
