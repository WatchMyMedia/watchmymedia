package media.watchmy.client.tv.player

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.chapterDescription
import media.watchmy.client.model.endOf
import media.watchmy.client.model.indexAt
import media.watchmy.client.model.markStarts
import media.watchmy.client.ui.components.ChapterName
import media.watchmy.client.ui.components.ChapterNameStyle
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.PlayerUiState
import media.watchmy.client.model.SCENE_ROW_LABEL
import media.watchmy.client.model.behindRecording
import media.watchmy.client.model.cardTitle
import media.watchmy.client.model.formatClock
import media.watchmy.client.model.fractionOf
import media.watchmy.client.model.recordingEdgeMs
import media.watchmy.client.model.scrubberBands
import media.watchmy.client.model.tracks
import media.watchmy.client.tv.components.SafeX
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvClock
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.model.endsAt
import media.watchmy.client.tv.components.rememberNow
import media.watchmy.client.tv.components.timeLeft
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.PrefetchSeekThumbnails
import media.watchmy.client.ui.components.ScrubberLayout
import media.watchmy.client.ui.components.SeekThumbnail
import media.watchmy.client.ui.components.SeekThumbnailStyle
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.tv.components.HintBar
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.RemoteKey
import androidx.tv.material3.Icon
import androidx.compose.foundation.layout.size
import androidx.compose.ui.unit.sp

/** The chrome's focus targets, owned by the screen so it can move focus between them. */
internal class ChromeFocus(
    val skip: FocusRequester?,
    val scrubber: FocusRequester,
    val playPause: FocusRequester,
    /** Each panel's button, by the section it opens on (Audio and Subtitles share Audio & subtitles). */
    val openers: Map<PickerSection, FocusRequester>,
    /** The Episodes button's, for an episode. */
    val episodes: FocusRequester? = null,
    /** Where Quality is in its row, which its menu opens from. */
    val quality: ControlAnchor = ControlAnchor(),
    /** The first question about the scene, where ▲ from the scrubber goes when there is no Skip (the player opens their icon first); null without them. */
    val questions: FocusRequester? = null,
)

/** What the chrome's controls do. */
internal class ChromeActions(
    val onTogglePlay: () -> Unit,
    val onOpenPicker: (PickerSection) -> Unit,
    val onPlayNext: () -> Unit,
    val onFocusArea: (FocusArea) -> Unit,
    val onSeekTo: (Long) -> Unit = {},
    val onOpenEpisodes: () -> Unit = {},
)

/**
 * What is open from one of the controls: the one it came from ([control],
 * its focus target) and, for a panel at the side, how far across the screen
 * it starts ([edge]).
 */
@Immutable
internal data class OpenedFrom(val control: FocusRequester, val edge: Dp = Dp.Unspecified)

/** Which of the chrome is up: what is playing and the clock, the scrubber with the buttons, and the [foot]'s shade, which Up next sits on too. */
@Immutable
internal data class ChromeShown(val title: Boolean = true, val controls: Boolean = true, val foot: Boolean = controls)

/** The dark washes behind the chrome, top and bottom, so its words read over any picture. */
private val TitleShade = Brush.verticalGradient(listOf(Color.Black.copy(alpha = 0.78f), Color.Transparent))
private val ControlsShade = Brush.verticalGradient(listOf(Color.Transparent, Color.Black.copy(alpha = 0.92f)))

/**
 * Over [TitleShade] while the questions are out. They have no box, so all of
 * their contrast is the shade's: with this it is 0.72 or darker down to the
 * foot of their keys' line, which keeps even that line's grey at 4.5:1 over a
 * white picture, and fades below it.
 */
private val QuestionsShadeHeight = 460.dp
private val QuestionsShade = Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.5f), 268f / 460f to Color.Black.copy(alpha = 0.72f), 1f to Color.Transparent)

/**
 * The controls over the video: what is playing at the top left and the
 * clock at the top right, all inside the safe area; at the foot the
 * scrubber, with the time, how long is left and when it ends under it, and
 * the buttons: Pause, Episodes for an episode, Audio & subtitles, Quality,
 * Playback info, and Next episode at the far end when there is one. No
 * Back button: the remote has one.
 *
 * [positionMs] is the scrubber's position (a seek's target while the viewer
 * is seeking) and [progress] the player's; only the scrubber row reads
 * them, so the rest stays put while the position moves. While [seek] has a
 * target, a seek thumbnail shows it above the scrubber with the step beside
 * the time, when the file has them, and the buttons step back.
 *
 * [shown] is which of it is up; each part comes from its own edge of the
 * screen and leaves the same way. While something is [opened] from one of
 * the buttons they stay up under it, faded back with the scrubber, the one it
 * came from marked: only to be seen, with no focus, no pointer (the screen
 * covers them) and nothing for TalkBack.
 */
@Composable
internal fun BoxScope.PlayerChrome(
    state: PlayerUiState,
    positionMs: () -> Long,
    progress: () -> PlaybackProgress,
    focus: ChromeFocus,
    actions: ChromeActions,
    seek: SeekState? = null,
    /** "Season 3" for an episode with a list to open; null hides Episodes. */
    episodes: String? = null,
    /** The questions about the scene in their icon, under what is playing; null where they aren't offered. */
    questions: (@Composable () -> Unit)? = null,
    /** The questions are out of their icon. */
    asking: Boolean = false,
    shown: ChromeShown = ChromeShown(),
    opened: OpenedFrom? = null,
    /** The room at the right that what is playing keeps clear of: an answer's panel. */
    titleEnd: Dp = SafeX,
) {
    val title = rememberReveal(shown.title, Slide.Title)
    Shade(title, TitleShade, Modifier.align(Alignment.TopCenter).fillMaxWidth().height(300.dp))
    Shade(rememberReveal(asking && shown.title, Slide.Questions), QuestionsShade, Modifier.align(Alignment.TopCenter).fillMaxWidth().height(QuestionsShadeHeight))
    Revealed(title, Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize()) {
            Column(Modifier.align(Alignment.TopStart).padding(start = SafeX, top = SafeY, end = titleEnd), verticalArrangement = Arrangement.spacedBy(22.dp)) {
                TitleBlock(state)
                questions?.invoke()
            }
            TvClock()
            if (shown.controls && opened == null) GoLive(state, progress, focus, actions, Modifier.align(Alignment.TopEnd).padding(top = SafeY + 44.dp, end = ControlsEnd))
        }
    }
    val controls = rememberReveal(shown.controls, Slide.Controls)
    Shade(rememberReveal(shown.foot, Slide.Controls), ControlsShade, Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(460.dp))
    Revealed(controls, Modifier.align(Alignment.BottomStart).fillMaxWidth()) {
        val behind = opened != null
        val back = rememberFade(if (behind) STEPPED_BACK else 1f)
        Column(
            Modifier
                .controlsGroup(behind)
                .fillMaxWidth()
                .padding(bottom = ControlsFoot),
        ) {
            ScrubberRow(
                state, positionMs, progress, seek, focus, actions,
                Modifier.padding(horizontal = SafeX).graphicsLayer {
                    alpha = back.value
                    compositingStrategy = CompositingStrategy.ModulateAlpha
                },
            )
            Spacer(Modifier.height(8.dp))
            TransportRow(state, focus, actions, episodes, seek, opened, Modifier.padding(start = ControlsStart, end = ControlsEnd))
        }
    }
}

/** Go live, only while the play is more than 10 s behind what has recorded; focus goes back to the scrubber as it leaves. */
@Composable
private fun GoLive(state: PlayerUiState, progress: () -> PlaybackProgress, focus: ChromeFocus, actions: ChromeActions, modifier: Modifier = Modifier) {
    val behind by remember(progress, state.growing != null) { derivedStateOf { state.growing != null && progress().behindRecording() } }
    if (!behind) return
    PlayerControls(modifier.onFocusChanged { if (it.hasFocus) actions.onFocusArea(FocusArea.Buttons) }) {
        PlayerControl("Go live", { actions.onSeekTo(progress().recordingEdgeMs()); runCatching { focus.scrubber.requestFocus() } }, icon = WmmIcons.GoLive)
    }
}

/**
 * What is playing: for an episode the show in a smaller line over the
 * episode ("S3 E7 · The Long Dark"), for a movie its title alone, and a
 * Recording mark for a recording still being made.
 */
@Composable
internal fun TitleBlock(state: PlayerUiState, modifier: Modifier = Modifier) {
    Column(modifier.widthIn(max = 1200.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        if (state.growing != null) RecordingMark()
        val over = state.title.takeIf { state.subtitle != null }
        if (over != null) Text(over, style = TvType.Second, color = WmmColors.TextSoft, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(state.subtitle ?: state.title, style = TvType.Heading, color = WmmColors.Text, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** The Recording mark, a dot and the word on red: a recording still being made. */
@Composable
private fun RecordingMark() {
    val shape = RoundedCornerShape(8.dp)
    Row(
        Modifier
            .padding(bottom = 6.dp)
            .background(WmmColors.RecordFill, shape)
            .border(2.dp, WmmColors.Record, shape)
            .heightIn(min = 38.dp)
            .padding(horizontal = 10.dp, vertical = 3.dp)
            .semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(WmmIcons.Record, contentDescription = null, tint = Color.White, modifier = Modifier.size(22.dp))
        Text("Recording", style = TvType.Kicker.copy(letterSpacing = 0.sp), color = Color.White)
    }
}

/**
 * The scrubber across the safe area, and under it the time, the keys it
 * takes while it has focus, and how long is left and when it would end
 * ("29 min left · ends 8:41 PM"). It alone reads the position, so a tick
 * redraws nothing else; it also reads the clock, which moves once a minute.
 */
@Composable
private fun ScrubberRow(
    state: PlayerUiState,
    shownMs: () -> Long,
    progress: () -> PlaybackProgress,
    seek: SeekState?,
    focus: ChromeFocus,
    actions: ChromeActions,
    modifier: Modifier = Modifier,
) {
    val positionMs = shownMs()
    val (playerMs, _, bufferedMs) = progress()
    var focused by remember { mutableStateOf(false) }
    val bands = remember(state.segments, state.durationMs) { scrubberBands(state.segments, state.durationMs) }
    val trickplay = state.trickplay
    trickplay?.let { PrefetchSeekThumbnails(it) { progress().positionMs } }
    val chapters = state.chapters
    val marks = remember(chapters, state.durationMs) { chapters.markStarts().map { fractionOf(it, state.durationMs) } }
    // While seeking, the chapter the target is in, and its name when it has one.
    val seeking = seek?.targetMs != null
    val inChapter = if (seeking) chapters.indexAt(positionMs) else -1
    val span = chapters.getOrNull(inChapter)?.let { fractionOf(it.startMs, state.durationMs)..fractionOf(chapters.endOf(inChapter, state.durationMs), state.durationMs) }
    val chapterName = chapters.getOrNull(inChapter)?.name
    // No times until the duration is known (the first moments of loading).
    val known = state.durationMs > 0
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        ScrubberLayout(
            fraction = { fractionOf(shownMs(), state.durationMs) },
            gap = 0.dp,
            previewLift = 40.dp,
            // The layout measures one element either side of the track: empty ones, as the times sit under it.
            elapsed = { Spacer(Modifier) },
            track = {
                ScrubberTrack(
                    progress = fractionOf(positionMs, state.durationMs),
                    played = fractionOf(playerMs, state.durationMs),
                    buffered = fractionOf(playerMs + bufferedMs, state.durationMs),
                    bands = bands,
                    focused = focused,
                    marks = marks,
                    chapter = span,
                    stop = seek?.stopMs?.let { fractionOf(it, state.durationMs) },
                    modifier = Modifier
                        .focusRequester(focus.scrubber)
                        .focusProperties {
                            // Up to the questions is the player's own key: they are folded into their icon until then.
                            up = focus.skip ?: FocusRequester.Cancel
                            down = focus.playPause
                        }
                        .onFocusChanged {
                            focused = it.isFocused
                            if (it.isFocused) actions.onFocusArea(FocusArea.Scrubber)
                        }
                        .semantics {
                            contentDescription = "Position ${formatClock(positionMs)} of ${formatClock(state.durationMs)}${chapterDescription(chapters, positionMs)}"
                            progressBarRangeInfo = ProgressBarRangeInfo(positionMs.toFloat(), 0f..state.durationMs.coerceAtLeast(1).toFloat())
                        }
                        .focusable(),
                )
            },
            remaining = { Spacer(Modifier) },
            modifier = Modifier.fillMaxWidth(),
            // Both fade as a seek starts and ends; meanwhile they follow the thumb as it goes.
            preview = {
                Sliding(trickplay?.takeIf { seeking }, Slide.SeekPicture) { pictures ->
                    SeekThumbnail(pictures, shownMs, SeekThumbnailStyle.Tv, chip = { SeekStepChip(stepMs = { seek?.stepMs ?: 0 }, atChapter = { seek?.stopMs != null }) })
                }
            },
            label = { Sliding(chapterName, Slide.SeekPicture) { ChapterName(it, ChapterNameStyle.Tv) } },
            labelGap = ChapterNameStyle.Tv.gap,
        )
        Row(Modifier.fillMaxWidth().heightIn(min = 40.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(if (known) formatClock(positionMs) else "", style = Tabular, color = WmmColors.Text, maxLines = 1)
            Spacer(Modifier.weight(1f))
            // The keys the scrubber takes, only while it has focus and nothing is moving.
            if (focused && seek?.targetMs == null) ScrubberKeys(paused = state.status == PlayerStatus.Paused, questions = focus.questions != null)
            // While a key is held, what letting go does: at a chapter's start, where it plays from.
            if (seek != null && seek.held) {
                val at = when {
                    seek.stopMs == null -> formatClock(positionMs)
                    chapterName != null -> "the start of $chapterName"
                    else -> "the chapter’s start"
                }
                HeldKey(forward = seek.stepMs > 0, does = if (state.status == PlayerStatus.Paused) "Let go to move to $at" else "Let go to play from $at")
            }
            Spacer(Modifier.weight(1f))
            if (known) TimeLeft(state, positionMs)
        }
    }
}

/** "29 min left · ends 8:41 PM", against the wall clock; a recording still being made has no end yet, so it says how long it is. */
@Composable
private fun TimeLeft(state: PlayerUiState, positionMs: Long) {
    if (state.growing != null) {
        Text(formatClock(state.durationMs), style = Tabular, color = WmmColors.TextSoft, maxLines = 1)
        return
    }
    val now by rememberNow()
    val format = rememberLiveClockFormat()
    val remaining = (state.durationMs - positionMs).coerceAtLeast(0)
    val line = buildAnnotatedString {
        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.Text)) { append(timeLeft(remaining)) }
        withStyle(SpanStyle(color = WmmColors.TextSoft)) { append(" · ${endsAt(remaining, now, format)}") }
    }
    Text(line, style = Tabular, maxLines = 1)
}

/** Left and Right for 10 seconds, and OK for Pause, with the keys in their caps; Up to ask about this moment. */
@Composable
private fun ScrubberKeys(paused: Boolean, questions: Boolean) {
    HintBar(
        listOfNotNull(
            KeyHint(RemoteKey.LeftRight, "10 seconds, hold to go faster"),
            KeyHint(RemoteKey.Ok, if (paused) "Play" else "Pause"),
            KeyHint(RemoteKey.Up, SCENE_ROW_LABEL).takeIf { questions },
        ),
        Modifier.clearAndSetSemantics {},
    )
}

/** The key being held, and what letting it go does. */
@Composable
private fun HeldKey(forward: Boolean, does: String) {
    HintBar(listOf(KeyHint(if (forward) RemoteKey.Right else RemoteKey.Left, does)), Modifier.clearAndSetSemantics {})
}

private val Tabular = TvType.Second.copy(fontFeatureSettings = "tnum")

/** How wide each control's value may be, so that a long one never moves the controls after it. */
private object ValueWidth {
    val Episodes = 118.dp
    val Tracks = 240.dp

    /** "Auto · 720p", the longest there is. */
    val Quality = 132.dp
    val Info = 176.dp
    val Next = 166.dp
}

/**
 * The buttons under the scrubber: Pause, Episodes, Audio & subtitles,
 * Quality and Playback info, then Next episode at the far end, each with
 * what it is set to under its name. ◀ ▶ move along them and stop at the
 * ends; ▲ goes back to the scrubber; ▼ stops. They step back while the
 * viewer seeks and behind what is [opened] from one of them.
 */
@Composable
private fun TransportRow(state: PlayerUiState, focus: ChromeFocus, actions: ChromeActions, episodes: String?, seek: SeekState?, opened: OpenedFrom?, modifier: Modifier = Modifier) {
    val playing = state.status == PlayerStatus.Playing || state.status == PlayerStatus.Buffering
    val tracks = state.tracks
    val seeking by remember(seek) { derivedStateOf { seek?.targetMs != null } }
    val tracksFocus = focus.openers.getValue(PickerSection.Audio)
    val qualityFocus = focus.openers.getValue(PickerSection.Quality)
    val infoFocus = focus.openers.getValue(PickerSection.Info)
    PlayerControls(
        modifier
            .fillMaxWidth()
            .focusProperties {
                onExit = {
                    if (requestedFocusDirection == FocusDirection.Left || requestedFocusDirection == FocusDirection.Right || requestedFocusDirection == FocusDirection.Down) cancelFocusChange()
                }
            }
            .onFocusChanged { if (it.hasFocus) actions.onFocusArea(FocusArea.Buttons) },
        stand = rememberControlsStand(steppedBack = opened != null || seeking, edge = opened?.edge ?: Dp.Unspecified),
    ) {
        PlayerControl(
            if (playing) "Pause" else "Play",
            actions.onTogglePlay,
            Modifier.focusRequester(focus.playPause),
            icon = if (playing) WmmIcons.Pause else WmmIcons.Play,
            nameWithFocus = true,
        )
        // Episodes before the rest, for an episode with a list to open.
        val episodesFocus = focus.episodes
        if (episodes != null && episodesFocus != null) {
            PlayerControl(
                "Episodes", actions.onOpenEpisodes, Modifier.focusRequester(episodesFocus),
                icon = WmmIcons.Episodes, value = episodes, maxValueWidth = ValueWidth.Episodes, open = opened?.control === episodesFocus,
            )
        }
        if (offersTracks(tracks)) {
            PlayerControl(
                "Audio & subtitles", { actions.onOpenPicker(PickerSection.Audio) }, Modifier.focusRequester(tracksFocus),
                icon = WmmIcons.Subtitles, value = tracksSummary(tracks), maxValueWidth = ValueWidth.Tracks, open = opened?.control === tracksFocus,
            )
        }
        PlayerControl(
            "Quality", { actions.onOpenPicker(PickerSection.Quality) }, Modifier.focusRequester(qualityFocus),
            icon = WmmIcons.Quality, value = qualitySummary(tracks), maxValueWidth = ValueWidth.Quality, open = opened?.control === qualityFocus, anchor = focus.quality,
        )
        PlayerControl(
            "Playback info", { actions.onOpenPicker(PickerSection.Info) }, Modifier.focusRequester(infoFocus),
            icon = WmmIcons.Info, value = playbackSummary(tracks), maxValueWidth = ValueWidth.Info, open = opened?.control === infoFocus,
        )
        state.nextEpisode?.let { next ->
            PlayerControl("Next episode", actions.onPlayNext, icon = WmmIcons.Next, value = next.cardTitle, maxValueWidth = ValueWidth.Next, atEnd = true)
        }
    }
}
