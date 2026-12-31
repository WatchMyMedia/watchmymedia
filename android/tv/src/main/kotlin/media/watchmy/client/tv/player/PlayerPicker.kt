package media.watchmy.client.tv.player

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.Arrangement
import media.watchmy.client.tv.components.KeepInViewSpec
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.PlaybackProgress
import media.watchmy.client.model.PlayerTracks
import media.watchmy.client.model.SOUND_HEADING
import media.watchmy.client.model.SoundSetting
import media.watchmy.client.tv.components.tryFocus
import media.watchmy.client.tv.components.OptionRow
import media.watchmy.client.tv.components.PanelGroup
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvReadBody
import media.watchmy.client.tv.components.TvSidePanel
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.WidePanelWidth
import media.watchmy.client.tv.components.readingButtons
import media.watchmy.client.tv.components.rememberTvReading
import media.watchmy.client.ui.WmmColors

/**
 * Whether the player offers subtitles: the file has its own (or downloaded)
 * tracks, or the server's OpenSubtitles search has answered. The Audio &
 * subtitles panel's Subtitles group follows it, so a file with none of its
 * own still reaches what was found online. Until the search answers, or when
 * the server has no provider, [PlayerTracks.online] is null.
 */
internal fun offersSubtitles(tracks: PlayerTracks): Boolean = tracks.subtitles.isNotEmpty() || tracks.online != null

/** Audio & subtitles' sections in order, each with its rows. Empty ones (no audio tracks listed, say) are left out. */
internal fun pickerSections(tracks: PlayerTracks): List<Pair<PickerSection, List<PickerRow>>> = listOf(
    PickerSection.Audio to audioRows(tracks),
    PickerSection.Subtitles to if (offersSubtitles(tracks)) subtitleRows(tracks) else emptyList(),
).filter { it.second.isNotEmpty() }

/** Whether the Audio & subtitles panel has anything to pick. */
internal fun offersTracks(tracks: PlayerTracks): Boolean = tracks.audio.isNotEmpty() || offersSubtitles(tracks)

/**
 * The panel a section is in: Audio and Subtitles share Audio & subtitles;
 * Quality has its menu and Playback info its own panel.
 */
internal val PickerSection.panel: PickerSection
    get() = if (this == PickerSection.Subtitles) PickerSection.Audio else this

/**
 * Audio & subtitles, from the right: the Audio and Subtitles groups in one
 * panel. Each group's selected row (or its first) carries its section's
 * requester in [focus], so the screen can open the panel on the row asked
 * for. Choosing applies at once and keeps the panel open; Back closes it.
 * The rows are built when [tracks] change, not while the countdowns and the
 * Skip button run. The screen draws the dim beside it, lighter while the
 * timing has focus ([onTimingFocus]), so its cues can be seen moving.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun PickerSheet(
    tracks: PlayerTracks,
    focus: Map<PickerSection, FocusRequester>,
    onChoose: (PickerChoice) -> Unit,
    modifier: Modifier = Modifier,
    extras: TvPickerExtras = TvPickerExtras(),
    /**
     * A sound row's small list of Off, Medium and High, in place of the
     * panel's rows until a choice or Back; the screen holds it, as Back
     * reaches the screen first.
     */
    choosing: SoundSetting? = null,
    onChoosing: (SoundSetting?) -> Unit = {},
    onTimingFocus: (Boolean) -> Unit = {},
) {
    var area by remember { mutableStateOf(PanelArea.Track) }
    val soundRows = remember { SoundSetting.entries.associateWith { FocusRequester() } }
    val choiceFocus = remember { FocusRequester() }
    val timingRow = remember { FocusRequester() }
    // The row a list was opened from, which focus goes back to.
    var back by remember { mutableStateOf<SoundSetting?>(null) }
    LaunchedEffect(choosing) {
        if (choosing != null) {
            back = choosing
            choiceFocus.tryFocus()
        } else {
            back?.let { soundRows.getValue(it).tryFocus() }
            back = null
        }
    }
    val sound = tracks.sound
    val timing = tracks.timing?.takeIf { it.changeable }
    val open = choosing
    val timed = area.timing && open == null
    LaunchedEffect(timed) { onTimingFocus(timed) }
    Revealed(rememberReveal(open == null, Slide.Covered)) { TvSidePanel("Audio & subtitles", modifier, dim = Color.Transparent) {
        val sections = remember(tracks) { pickerSections(tracks) }
        // With the keys' line at the foot, the rows take the room down to it (a spacer beside them would take half).
        val keys = sound != null || timing != null
        val list = Modifier.weight(1f, fill = keys)
        // The focused row scrolls in with room around it, so its ring and growth aren't cut at the list's edges.
        val density = LocalDensity.current
        val room = remember(density) { with(density) { KeepInViewSpec(leading = 40.dp.toPx(), trailing = 56.dp.toPx()) } }
        CompositionLocalProvider(LocalBringIntoViewSpec provides room) { Column(
            list.verticalScroll(rememberScrollState()).padding(vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            for ((s, rows) in sections) {
                val focusAt = rows.indexOfFirst { it.selected }.coerceAtLeast(0)
                PanelGroup(if (s == PickerSection.Audio) "Audio" else "Subtitles", Modifier.padding(bottom = GroupGap).semantics { heading() })
                rows.forEachIndexed { i, row ->
                    key(row.choice) {
                        row.heading?.let {
                            Text(it, Modifier.padding(start = 24.dp, top = 12.dp, bottom = GroupGap), style = TvType.Caption.copy(fontWeight = FontWeight.SemiBold), color = WmmColors.TextSoft)
                        }
                        val m = if (i == focusAt) Modifier.focusRequester(focus.getValue(s)) else Modifier
                        PickerOption(row, onClick = { onChoose(row.choice) }, modifier = m.onFocusChanged { if (it.isFocused) area = PanelArea.Track })
                        row.footer?.let { PanelNote(it) }
                    }
                }
                if (s == PickerSection.Audio && sound != null) {
                    Column(Modifier.onFocusChanged { if (it.hasFocus) area = PanelArea.Sound }, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        SoundRows(sound, soundRows, onOpen = onChoosing, onSound = extras.onSound)
                    }
                }
                if (s == PickerSection.Subtitles && timing != null) {
                    TimingRows(timing, extras.admin, timingRow, extras.onTiming) { on ->
                        area = when (on) {
                            TimingFocus.Row -> PanelArea.Timing
                            TimingFocus.Reset -> if (timing.resetsToShared) PanelArea.ResetShared else PanelArea.Reset
                            TimingFocus.SaveForEveryone -> PanelArea.SaveForEveryone
                            TimingFocus.Saved -> PanelArea.Saved
                        }
                    }
                }
            }
        } }
        if (keys) {
            PickerKeys(onTiming = area == PanelArea.Timing, ok = area.ok, back = "Closes this panel")
        }
    } }
    // A sound's levels slide in over the panel's rows, and back off them.
    Sliding(open?.let { o -> sound?.let { o to it.level(o) } }, Slide.Inside) { (setting, now) ->
        TvSidePanel(setting.label, modifier, kicker = "Audio & subtitles · $SOUND_HEADING", dim = Color.Transparent) {
            SoundChoices(setting, now, choiceFocus) { level ->
                onChoosing(null)
                if (level != now) extras.onSound(setting, level)
            }
            Box(Modifier.weight(1f))
            PickerKeys(onTiming = false, ok = "Chooses", back = "Returns")
        }
    }
}

/** Which part of Audio & subtitles has focus, for the keys' line ([ok]) and the dim beside the panel. */
private enum class PanelArea(val timing: Boolean, val ok: String) {
    Track(false, "Chooses"),
    Sound(false, "Opens its choices"),
    Timing(true, "Chooses"),
    Reset(true, "Puts it back in step"),
    ResetShared(true, "Goes back to the timing for everyone"),
    SaveForEveryone(true, "Saves for everyone"),
    Saved(true, "Saved"),
}

/** How dark the video is beside a panel, and while the timing in it has focus: the cues beside the panel show through. */
internal const val PANEL_DIM = 0.45f
internal const val TIMING_DIM = 0.35f

/**
 * How dark the video is beside [section]. Quality's menu leaves it as it is:
 * what is being chosen is how it looks. [timing], that the subtitles' timing
 * has focus, counts only beside its own panel, which goes without saying
 * that it no longer has.
 */
internal fun pickerDim(section: PickerSection?, timing: Boolean): Float = when (section?.panel) {
    PickerSection.Quality -> 0f
    PickerSection.Audio -> if (timing) TIMING_DIM else PANEL_DIM
    else -> PANEL_DIM
}

/** A row of a panel: the choice and its words under it, a gold tick when it is the one in use. Dimmed when it can't be chosen. */
@Composable
private fun PickerOption(row: PickerRow, onClick: () -> Unit, modifier: Modifier = Modifier) {
    OptionRow(
        text = row.label,
        selected = row.selected,
        onClick = { if (row.enabled) onClick() },
        modifier = modifier,
        description = row.detail,
        enabled = row.enabled,
    )
}

/**
 * Playback info, from the right and wider than the other panels: what is
 * happening in one sentence ([playbackStory]), then the video, the sound,
 * the subtitles, the quality, the stream, how far ahead it has loaded and
 * the server. Close has the focus; Back closes it too. Rows past the
 * panel's foot are read with the Up key from Close ([TvReadBody]).
 */
@Composable
internal fun PlaybackInfoPanel(
    tracks: PlayerTracks,
    serverName: String?,
    progress: () -> PlaybackProgress,
    closeFocus: FocusRequester,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    TvSidePanel(title = "Playback info", modifier = modifier, width = WidePanelWidth, dim = Color.Transparent) {
        Text(playbackStory(tracks), style = TvType.CardTitle.copy(fontWeight = FontWeight.Medium), color = WmmColors.Text)
        val lines = remember(tracks, serverName) { playbackInfo(tracks, serverName) }
        val reading = rememberTvReading()
        TvReadBody(
            reading,
            Modifier
                .fillMaxWidth()
                .drawBehind { drawLine(TvPalette.Lift, Offset(0f, 0f), Offset(size.width, 0f), 2.dp.toPx()) }
                .padding(top = 24.dp),
            spacing = 12.dp,
        ) {
            for (line in lines) InfoRow(line.what, line.value)
            Buffered(progress)
        }
        TvButton("Close", onClose, Modifier.padding(top = 12.dp).readingButtons(reading).focusRequester(closeFocus))
    }
}

/** How far ahead the player has loaded, read here alone, so the panel's other rows stay put as it moves. */
@Composable
private fun Buffered(progress: () -> PlaybackProgress) {
    val seconds = progress().bufferedMs / 1_000
    InfoRow("Buffered", "$seconds s ahead")
}

@Composable
private fun InfoRow(what: String, value: String) {
    Row(horizontalArrangement = Arrangement.spacedBy(28.dp), verticalAlignment = Alignment.Top) {
        Text(what, Modifier.width(InfoKeyWidth), style = TvType.Second, color = TvPalette.Muted)
        Text(value, Modifier.weight(1f), style = TvType.Second, color = WmmColors.Text)
    }
}

/** The width of Playback info's left column ("Subtitles", "Buffered"). */
private val InfoKeyWidth = 150.dp
