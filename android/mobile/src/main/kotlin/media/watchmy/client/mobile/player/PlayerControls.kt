package media.watchmy.client.mobile.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import media.watchmy.client.mobile.components.CastButton
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.behindRecording
import media.watchmy.client.model.recordingEdgeMs
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.countdownSeconds
import media.watchmy.client.model.episodeCode
import media.watchmy.client.model.tracks
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.mobile.components.WithName
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.semantics

/** What the touch controls can ask of the player screen. */
internal class ControlsActions(
    val onBack: () -> Unit,
    val onTogglePlay: () -> Unit,
    val onSeekBy: (Long) -> Unit,
    val onSeekTo: (Long) -> Unit,
    val onScrubbing: (Boolean) -> Unit,
    val onPicker: (PickerTab) -> Unit,
    val onPictureInPicture: (() -> Unit)?,
    val onToggleRotationLock: () -> Unit,
    val onPlayNext: () -> Unit,
    val onEpisodes: (() -> Unit)? = null,
    /** Fit or fill (PlayerFitFill), offered when the picture isn't the screen's shape. */
    val onToggleFill: (() -> Unit)? = null,
    /** The scrubber is held there: the picture follows where it can (PlaybackController.scrub). */
    val onScrub: (Long) -> Unit = {},
    /** A held scrubber's drag was cancelled. */
    val onScrubCancel: () -> Unit = {},
)

/**
 * The touch controls: back and the title, the
 * stream chip, picture in picture and rotation lock along the top; replay,
 * play/pause and forward in the middle; the scrubber; and Audio, Subtitles,
 * Quality and Next episode along the bottom. Only the scrubber reads
 * [progress], so the rest stays put while the position moves. While a drag
 * shows a seek thumbnail the middle buttons make way for it (PlayerScrub).
 */
@Composable
internal fun PlayerControls(
    state: PlayerUiState,
    progress: () -> PlaybackProgress,
    rotationLocked: Boolean,
    actions: ControlsActions,
    remote: Boolean = false,
    portrait: Boolean = false,
    rotationLockWorks: Boolean = true,
    filled: Boolean = false,
    /** The questions about this moment in their icon, under Back, where the person has them. */
    questions: (@Composable (Modifier) -> Unit)? = null,
) {
    var scrubbing by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxWidth().height(if (questions != null) 168.dp else 120.dp).background(Brush.verticalGradient(listOf(Color.Black.copy(alpha = 0.78f), Color.Transparent))))
        Box(
            Modifier.align(Alignment.BottomStart).fillMaxWidth().height(180.dp)
                .background(Brush.verticalGradient(listOf(Color.Transparent, Color.Black.copy(alpha = 0.85f)))),
        )
        // Clear of the system bars, which show while this is a remote (and take no room while hidden), and of the camera cutout.
        Box(Modifier.fillMaxSize().windowInsetsPadding(playerControlsInsets)) {
            // What each part shows, rather than the whole state, so the countdowns skip them.
            TopBar(state.title, state.subtitle, streamChip(state.tracks), rotationLocked, actions, remote, rotationLockWorks, state.canCast, filled)
            if (!(scrubbing && state.trickplay != null)) Transport(state.status, actions, Modifier.align(Alignment.Center))
            ScrubberRow(
                progress = progress,
                segments = state.segments,
                trickplay = state.trickplay,
                chapters = state.chapters,
                onSeek = actions.onSeekTo,
                onScrubbing = {
                    scrubbing = it
                    actions.onScrubbing(it)
                },
                onScrub = actions.onScrub,
                onScrubCancel = actions.onScrubCancel,
                modifier = Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = if (portrait) 12.dp else if (LocalConfiguration.current.smallestScreenWidthDp >= 600) 64.dp else 56.dp),
            )
            questions?.invoke(Modifier.align(Alignment.TopStart).padding(start = 12.dp, end = 16.dp, top = 60.dp))
            if (state.growing != null) GrowingRecording(progress, actions.onSeekTo, Modifier.align(Alignment.TopEnd).padding(top = 68.dp, end = 16.dp))
            if (!portrait) BottomBar(state, actions)
        }
    }
}

/** A recording still recording: the Recording mark, and Go live while the play is more than 10 s behind what has recorded. */
@Composable
private fun GrowingRecording(progress: () -> PlaybackProgress, onSeekTo: (Long) -> Unit, modifier: Modifier = Modifier) {
    val behind by remember(progress) { derivedStateOf { progress().behindRecording() } }
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Icon(WmmIcons.Record, contentDescription = null, tint = WmmColors.Error, modifier = Modifier.size(14.dp))
            Text("Recording", color = WmmColors.Error, fontWeight = FontWeight.Bold)
        }
        if (behind) {
            androidx.compose.material3.TextButton(onClick = { onSeekTo(progress().recordingEdgeMs()) }) {
                Icon(WmmIcons.GoLive, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.padding(end = 6.dp).size(18.dp))
                Text("Go live", color = WmmColors.Accent)
            }
        }
    }
}

@Composable
private fun BoxScope.TopBar(title: String, subtitle: String?, chip: String?, rotationLocked: Boolean, actions: ControlsActions, remote: Boolean, rotationLockWorks: Boolean, canCast: Boolean, filled: Boolean) {
    Row(
        Modifier.align(Alignment.TopStart).fillMaxWidth().padding(start = 12.dp, end = 12.dp, top = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        RoundButton(WmmIcons.Back, "Back", actions.onBack)
        Column(Modifier.weight(1f).padding(start = 4.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(title, style = PlayerType.Title, maxLines = 1, overflow = TextOverflow.Ellipsis)
            subtitle?.let { Text(it, style = PlayerType.Subtitle, maxLines = 1, overflow = TextOverflow.Ellipsis) }
        }
        chip?.let { StreamChip(it, Modifier.padding(end = 6.dp)) }
        actions.onToggleFill?.let { FillButton(filled, it) }
        actions.onPictureInPicture?.let { RoundButton(WmmIcons.PictureInPicture, "Picture in picture", it, iconSize = 22.dp) }
        if (canCast) CastButton(overArt = true)
        // A remote follows the phone's own rotation; a large screen on Android 16 turns as the system says.
        if (!remote && rotationLockWorks) {
            RoundButton(
                WmmIcons.Locked,
                if (rotationLocked) "Unlock rotation" else "Lock rotation",
                actions.onToggleRotationLock,
                iconSize = 22.dp,
                tint = if (rotationLocked) WmmColors.Accent else WmmColors.Text,
            )
        }
    }
}

@Composable
internal fun StreamChip(text: String, modifier: Modifier = Modifier) {
    val shape = RoundedCornerShape(14.dp)
    Box(
        // At least 28 dp, and taller at a large font size: at 200% its line alone is about that.
        modifier.heightIn(min = 28.dp).background(Color.Black.copy(alpha = 0.45f), shape).border(1.dp, Color.White.copy(alpha = 0.14f), shape).padding(horizontal = 10.dp, vertical = 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(text, style = PlayerType.Chip, maxLines = 1)
    }
}

/** Fill, on while the picture fills the screen: a switch on a 48 dp target around the 28 dp chip. */
@Composable
private fun FillButton(filled: Boolean, onToggle: () -> Unit) {
    val shape = RoundedCornerShape(14.dp)
    Box(
        Modifier.minimumInteractiveComponentSize().toggleable(value = filled, role = Role.Switch, onValueChange = { onToggle() }),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            Modifier.heightIn(min = 28.dp)
                .background(if (filled) PlayerColors.Light else Color.Black.copy(alpha = 0.45f), shape)
                .border(1.dp, Color.White.copy(alpha = if (filled) 0f else 0.14f), shape)
                .padding(horizontal = 10.dp, vertical = 2.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text("Fill", style = PlayerType.Chip.copy(color = if (filled) WmmColors.Ground else PlayerType.Chip.color, fontWeight = FontWeight.SemiBold), maxLines = 1)
        }
    }
}

/**
 * Back 10 seconds, play or pause, and forward 10 seconds: over the picture
 * on round shades, or on the tabletop's flat half without them
 * ([overPicture] false) and a little smaller.
 */
@Composable
internal fun Transport(status: PlayerStatus, actions: ControlsActions, modifier: Modifier, overPicture: Boolean = true, gap: Dp = 56.dp) {
    val shade = if (overPicture) Color.Black.copy(alpha = 0.35f) else Color.Transparent
    val play = if (overPicture) 72.dp else 64.dp
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(gap)) {
        RoundButton(WmmIcons.Back10, "Back 10 seconds", { actions.onSeekBy(-DoubleTapSeek.STEP_MS) }, size = 56.dp, iconSize = 30.dp, background = shade)
        Box(contentAlignment = Alignment.Center) {
            val playing = status == PlayerStatus.Playing || status == PlayerStatus.Buffering || status == PlayerStatus.Loading
            RoundButton(
                if (playing) WmmIcons.Pause else WmmIcons.Play,
                if (playing) "Pause" else "Play",
                actions.onTogglePlay,
                size = play,
                iconSize = if (overPicture) 34.dp else 30.dp,
                background = WmmColors.Text,
                tint = WmmColors.Ground,
            )
            if (status == PlayerStatus.Loading || status == PlayerStatus.Buffering) {
                CircularProgressIndicator(Modifier.size(play + 12.dp), color = WmmColors.Accent, strokeWidth = 3.dp, trackColor = Color.Transparent)
            }
        }
        RoundButton(WmmIcons.Forward10, "Forward 10 seconds", { actions.onSeekBy(DoubleTapSeek.STEP_MS) }, size = 56.dp, iconSize = 30.dp, background = shade)
    }
}

@Composable
private fun BoxScope.BottomBar(state: PlayerUiState, actions: ControlsActions) {
    // A phone held upright (the remote while casting) has room for the
    // pickers' words but not their values, which show from 600 dp. Next
    // episode is its picture alone there, with its name on a long press.
    val width = LocalConfiguration.current.screenWidthDp
    val narrow = width < 600
    val showDetail = actions.onEpisodes == null || width >= 1000
    Row(
        Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (narrow) {
            val pickers = listOfNotNull("Audio", "Subtitles", "Quality".takeIf { !state.isOffline })
            // The pictures give way on the narrowest phones, so the words always fit whole.
            val pictures = picturesFit(pickers, room = width.dp - 24.dp - (if (state.nextEpisode != null) 52.dp else 0.dp))
            BarButton(WmmIcons.Audio, "Audio", null, picture = pictures, spoken = currentAudio(state.tracks) ?: "default") { actions.onPicker(PickerTab.Audio) }
            BarButton(WmmIcons.Subtitles, "Subtitles", null, picture = pictures, spoken = currentSubtitle(state.tracks)) { actions.onPicker(PickerTab.Subtitles) }
            if (!state.isOffline) BarButton(WmmIcons.Quality, "Quality", null, picture = pictures, spoken = qualitySummary(state.tracks)) { actions.onPicker(PickerTab.Quality) }
        } else {
            BarButton(WmmIcons.Audio, "Audio", if (showDetail) currentAudio(state.tracks) else null, spoken = currentAudio(state.tracks)) { actions.onPicker(PickerTab.Audio) }
            BarButton(WmmIcons.Subtitles, "Subtitles", if (showDetail) currentSubtitle(state.tracks) else null, spoken = currentSubtitle(state.tracks)) { actions.onPicker(PickerTab.Subtitles) }
            if (!state.isOffline) BarButton(WmmIcons.Quality, "Quality", if (showDetail) qualitySummary(state.tracks) else null, spoken = qualitySummary(state.tracks)) { actions.onPicker(PickerTab.Quality) }
        }
        Spacer(Modifier.weight(1f))
        actions.onEpisodes?.let { BarButton(WmmIcons.Episodes, "Episodes", null, onClick = it) }
        state.nextEpisode?.let { next ->
            val code = episodeCode(next.season, next.episode)
            val countdown = state.upNext?.countdownMs
            if (narrow) {
                RoundButton(WmmIcons.Next, "Next episode, $code", actions.onPlayNext, size = 48.dp, iconSize = 22.dp)
            } else {
                BarButton(WmmIcons.Next, "Next episode", if (actions.onEpisodes != null && width in 600..999) null else countdown?.let { "$code · in ${countdownSeconds(it)}" } ?: code, onClick = actions.onPlayNext)
            }
        }
    }
}

/** Whether [labels], each a [BarButton] with its picture, fit side by side in [room]. */
@Composable
private fun picturesFit(labels: List<String>, room: Dp): Boolean {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(labels, room, density) {
        val words = labels.sumOf { measurer.measure(it, PlayerType.Button, maxLines = 1).size.width }
        with(density) { words.toDp() } + (24.dp + 26.dp) * labels.size + 4.dp * (labels.size - 1).coerceAtLeast(0) <= room
    }
}

/**
 * A word button along the foot of the player: its picture (unless [picture]
 * is off, where the words need the room), its [label] and, from 600 dp, its
 * [detail] ("English"). Where the detail isn't shown, TalkBack still says it
 * ([spoken]).
 */
@Composable
private fun BarButton(icon: ImageVector, label: String, detail: String?, picture: Boolean = true, spoken: String? = null, onClick: () -> Unit) {
    Row(
        Modifier.heightIn(min = if (LocalConfiguration.current.smallestScreenWidthDp >= 600) 48.dp else 40.dp).clip(RoundedCornerShape(24.dp)).clickable(role = Role.Button, onClick = onClick)
            .then(if (spoken != null && detail == null) Modifier.semantics(mergeDescendants = true) { stateDescription = spoken } else Modifier)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (picture) Icon(icon, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(20.dp))
        Text(label, style = PlayerType.Button, maxLines = 1)
        detail?.let { Text(it, style = PlayerType.ButtonDetail, maxLines = 1) }
    }
}

/** A round icon button: 48 dp and clear by default, as along the top of the controls. A long press shows its name. */
@Composable
internal fun RoundButton(
    icon: ImageVector,
    contentDescription: String,
    onClick: () -> Unit,
    size: Dp = 48.dp,
    iconSize: Dp = 24.dp,
    background: Color = Color.Transparent,
    tint: Color = WmmColors.Text,
) {
    WithName(contentDescription) {
        Box(
            Modifier.size(size).clip(CircleShape).background(background).clickable(role = Role.Button, onClickLabel = contentDescription, onClick = onClick),
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, contentDescription = contentDescription, tint = tint, modifier = Modifier.size(iconSize))
        }
    }
}
