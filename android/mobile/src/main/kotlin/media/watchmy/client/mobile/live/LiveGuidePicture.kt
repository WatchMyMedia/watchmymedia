package media.watchmy.client.mobile.live

import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.compose.state.rememberPresentationState
import media.watchmy.client.mobile.components.WithName
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LivePlaybackController
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.changing
import media.watchmy.client.model.onAt
import media.watchmy.client.model.progressAt
import media.watchmy.client.model.takeoverKey
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.LiveMark
import media.watchmy.client.ui.components.LiveProgress
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow

/**
 * The channel on in Live TV, leading the tablet guide's panel: the picture
 * with Pause, Full screen and the Live mark, and its label ("4.1 NFLD ·
 * Valley Bake-Off · 18 min left"). It has no channel buttons; a channel is
 * picked in the guide beside it. Leaving the app stops the channel, as the
 * player does, and the takeover warning and Still watching show here too.
 */
@OptIn(UnstableApi::class)
@Composable
internal fun GuidePicture(controller: LivePlaybackController, channels: List<LiveChannel>, onFullScreen: (LiveChannel) -> Unit, modifier: Modifier = Modifier) {
    val state by controller.state.collectAsStateWithLifecycle()
    val player by controller.player.collectAsStateWithLifecycle()
    val presentation = player?.let { rememberPresentationState(it) }
    // Live playback keeps a tuner: leaving the app releases it, from the guide as from the player.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { controller.stop() }
    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    var dismissedTakeover by rememberSaveable { mutableStateOf<String?>(null) }
    val picked = state.target?.channel
    if (picked != null) {
        val channel = channels.firstOrNull { it.id == picked.id } ?: picked
        val on = channel.onAt(now)
        val tuning = state.changing || state.status == PlayerStatus.Loading
        Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(
                Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(12.dp)).background(Color.Black)
                    .semantics { contentDescription = "Playing: ${channel.number} ${channel.name}" + (on?.let { ", ${it.title}" } ?: "") },
            ) {
                LiveVideo(player, presentation?.videoSizeDp, Modifier.fillMaxSize())
                if (tuning) {
                    Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = .5f)))
                    Row(Modifier.align(Alignment.Center), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        CircularProgressIndicator(Modifier.size(20.dp), color = WmmColors.Accent, strokeWidth = 2.dp)
                        Text("Tuning ${channel.number}…", color = Color.White, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                    }
                } else if (state.status == PlayerStatus.Playing || state.status == PlayerStatus.Paused) {
                    val playName = if (state.status == PlayerStatus.Paused) "Resume live TV" else "Pause live TV"
                    WithName(playName, Modifier.align(Alignment.Center)) {
                        IconButton(
                            onClick = { controller.noteUserInput(); controller.togglePlayPause() },
                            modifier = Modifier.size(52.dp),
                            colors = IconButtonDefaults.iconButtonColors(containerColor = Color.White, contentColor = WmmColors.Ground),
                        ) { Icon(if (state.status == PlayerStatus.Paused) WmmIcons.Play else WmmIcons.Pause, contentDescription = playName, modifier = Modifier.size(26.dp)) }
                    }
                }
                WithName("Full screen", Modifier.align(Alignment.TopEnd).padding(4.dp)) {
                    IconButton(onClick = { onFullScreen(channel) }, modifier = Modifier.size(44.dp).background(Color.Black.copy(alpha = .45f), RoundedCornerShape(22.dp))) {
                        Icon(WmmIcons.FullScreen, contentDescription = "Full screen", tint = Color.White)
                    }
                }
                if (state.atLiveEdge && state.status == PlayerStatus.Playing) LiveMark(Modifier.align(Alignment.BottomStart).padding(10.dp), fontSize = 11.sp)
                if (on != null && !tuning) LiveProgress(on.progressAt(now), Modifier.align(Alignment.BottomStart).fillMaxWidth(), height = 3.dp, track = Color.Transparent)
            }
            Text(pictureLabel(channel, now), color = WmmColors.Text, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
            LivePauseNote(state)
            state.session?.takeIf { it.takeoverAtMs != null && !it.state.terminal && it.takeoverKey() != dismissedTakeover }?.let { session ->
                RecordingTakeover(session, format, onDismiss = { dismissedTakeover = session.takeoverKey() }, Modifier.fillMaxWidth())
            }
        }
        if (state.askStillWatching) {
            AlertDialog(
                onDismissRequest = {},
                title = { Text("Are you still watching?") },
                text = { Text("Keep watching ${channel.number} · ${channel.name}? The tuner will be released if you don’t respond.") },
                confirmButton = { TextButton(onClick = { controller.answerStillWatching(true) }) { Text("Keep watching", color = WmmColors.Accent) } },
                dismissButton = { TextButton(onClick = { controller.answerStillWatching(false) }) { Text("Stop watching", color = WmmColors.Accent) } },
            )
        }
    }
}
