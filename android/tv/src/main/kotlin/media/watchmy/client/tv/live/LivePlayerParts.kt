package media.watchmy.client.tv.live

import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.C
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.compose.ContentFrame
import androidx.tv.material3.Text
import media.watchmy.client.model.LIVE_QUALITIES
import media.watchmy.client.model.LiveCastSender
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LivePlayerState
import media.watchmy.client.model.PlayerStatus
import media.watchmy.client.model.StreamQuality
import media.watchmy.client.model.episodeLine
import media.watchmy.client.model.liveMinutesLeft
import media.watchmy.client.model.liveQualityLabel
import media.watchmy.client.model.liveTVError
import media.watchmy.client.model.nextAt
import media.watchmy.client.model.onAt
import media.watchmy.client.model.progressAt
import media.watchmy.client.model.splitLabel
import media.watchmy.client.presentation.live.OnNow
import media.watchmy.client.presentation.live.nextLiveChannel
import media.watchmy.client.tv.components.FocusGrowth
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.FocusableBox
import media.watchmy.client.tv.components.HintBar
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.PanelSide
import media.watchmy.client.tv.components.RemoteKey
import media.watchmy.client.tv.components.SafeX
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvSidePanel
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.player.ControlAnchor
import media.watchmy.client.tv.player.ControlsEnd
import media.watchmy.client.tv.player.ControlsFoot
import media.watchmy.client.tv.player.ControlsStart
import media.watchmy.client.tv.player.MatchFrameRate
import media.watchmy.client.tv.player.PickerChoice
import media.watchmy.client.tv.player.PickerRow
import media.watchmy.client.tv.player.PlayerControl
import media.watchmy.client.tv.player.PlayerControls
import media.watchmy.client.tv.player.ProblemButton
import media.watchmy.client.tv.player.PromptControls
import media.watchmy.client.tv.player.PromptInset
import media.watchmy.client.tv.player.controlsGroup
import media.watchmy.client.tv.player.rememberControlsStand
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.LiveProgress
import media.watchmy.client.ui.components.ProgrammePicture
import media.watchmy.client.ui.components.WmmIcons

@Composable
internal fun LiveFakeBackdrop(channel: LiveChannel, modifier: Modifier = Modifier) {
    Box(modifier.fillMaxSize().background(Brush.linearGradient(listOf(Color(0xFF172D38), WmmColors.Ground, Color(0xFF301C29)))), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(channel.number, style = TvType.Display.copy(fontSize = 110.sp, lineHeight = 116.sp), color = WmmColors.Text.copy(alpha = .3f))
            Text(channel.name, style = TvType.CardTitle, color = TvPalette.Muted)
        }
    }
}

/** The dark under the banner and the controls, so their words read over any picture: deep enough to the top of the banner, which has no box either. */
internal val LiveChromeShade = Brush.verticalGradient(0f to Color.Transparent, .42f to Color.Black.copy(alpha = .6f), .88f to Color.Black.copy(alpha = .94f), 1f to Color.Black.copy(alpha = .94f))
internal val LiveChromeShadeHeight = 600.dp

/** "0:31 behind live": how far a paused or rewound channel is behind what is on now. */
internal fun behindLiveLabel(behindMs: Long?): String {
    if (behindMs == null || behindMs < 1_000) return "Behind live"
    val seconds = behindMs / 1_000
    val hours = seconds / 3_600
    val minutes = seconds % 3_600 / 60
    val rest = (seconds % 60).toString().padStart(2, '0')
    return if (hours > 0) "$hours:${minutes.toString().padStart(2, '0')}:$rest behind live" else "$minutes:$rest behind live"
}

/**
 * The channel's banner, along the foot of the screen at every change and
 * with the controls: the programme's picture, the channel's number and
 * name with Live (or how far behind live it is), what is on, how far it
 * has got, the time left, its times and what is next. With the controls
 * hidden, the keys that do something no button shows. While a change
 * tunes ([tuning]) it is the new channel's, with Tuning where Live will
 * be, and Back stays on the channel being left ([stayOn]).
 */
@Composable
internal fun LiveChannelBanner(
    state: LivePlayerState,
    channel: LiveChannel,
    controls: Boolean,
    modifier: Modifier = Modifier,
    listings: Boolean = false,
    now: Long = 0L,
    format: LiveClockFormat? = null,
    cast: LiveCastSender? = null,
    behindMs: Long? = null,
    tuning: Boolean = false,
    stayOn: LiveChannel? = null,
) {
    val on = channel.onAt(now).takeIf { listings && format != null }
    val next = channel.nextAt(now).takeIf { listings && format != null }
    Row(
        modifier.fillMaxWidth().padding(start = SafeX, end = SafeX, bottom = if (controls) BannerOverControls else SafeY),
        horizontalArrangement = Arrangement.spacedBy(36.dp),
        verticalAlignment = Alignment.Bottom,
    ) {
        ProgrammePicture(on, channel, Modifier.width(320.dp).clip(RoundedCornerShape(14.dp)))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(channel.number, style = TvType.Title, color = WmmColors.Text, maxLines = 1)
                Text(channel.name, style = TvType.CardTitle, color = WmmColors.TextSoft, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                when {
                    tuning -> TuningTag(Modifier.padding(start = 8.dp))
                    state.status == PlayerStatus.Paused -> PlainTag("Paused", Modifier.padding(start = 8.dp))
                    state.atLiveEdge -> RecTag("Live", Modifier.padding(start = 8.dp))
                    else -> PlainTag(behindLiveLabel(behindMs), Modifier.padding(start = 8.dp))
                }
            }
            if (on != null && format != null) {
                Text(
                    buildAnnotatedString {
                        append(on.title)
                        on.episodeLine()?.let { line -> withStyle(SpanStyle(color = WmmColors.TextSoft, fontWeight = FontWeight.Medium)) { append(" · $line") } }
                    },
                    style = TvType.Heading, color = WmmColors.Text, maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
                LiveProgress(on.progressAt(now), Modifier.width(640.dp).padding(top = 4.dp), height = 8.dp, track = Color.White.copy(alpha = .22f))
                Text(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = WmmColors.Text)) { append(liveMinutesLeft(now, on.endMs)) }
                        append(" · ${format.span(on.startMs, on.endMs)}")
                        next?.let { append(" · next: ${it.title} at ${format.time(it.startMs)}") }
                    },
                    style = TvType.Body, color = WmmColors.TextSoft, maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            } else {
                Text("No listings for this channel", style = TvType.Body, color = WmmColors.TextSoft)
            }
            if (state.status == PlayerStatus.Paused && cast == null) {
                val pause = state.session?.pauseRemainingSeconds ?: 300
                Text(
                    "The tuner is given back in ${pause / 60}:${(pause % 60).toString().padStart(2, '0')} if this stays paused. Play goes live if it has been.",
                    style = TvType.Second, color = TvPalette.Muted,
                )
            }
            // Cast Connect: the TV keeps Up, Down and OK; the rest is on the phone.
            if (cast != null) HintBar(listOf(KeyHint(RemoteKey.UpDown, "Change channel"), KeyHint(RemoteKey.Ok, "Controls")))
        }
        cast?.let { CastFromBox(it.name) }
        if (!controls && cast == null) {
            val hints = if (stayOn != null) listOf(KeyHint(RemoteKey.Back, "Stay on ${stayOn.number}")) else listOfNotNull(
                KeyHint(RemoteKey.LeftUpDown, if (listings) "On now" else "Channels"),
                KeyHint(RemoteKey.Right, "Guide").takeIf { listings },
                KeyHint(RemoteKey.Ok, "Controls"),
            )
            HintBar(hints, vertical = true)
        }
    }
}

/** The banner's foot over the controls. */
private val BannerOverControls = 204.dp

/** An outlined tag in its own words (`.tag`), not upper case: "Watching", "0:31 behind live"; [gold] for the channel being watched. */
@Composable
internal fun PlainTag(text: String, modifier: Modifier = Modifier, gold: Boolean = false) {
    Text(
        text,
        modifier = modifier.border(2.dp, if (gold) WmmColors.Accent else TvPalette.Line3, RoundedCornerShape(8.dp)).heightIn(min = 38.dp).padding(horizontal = 10.dp, vertical = 3.dp),
        style = TvType.Caption.copy(fontWeight = FontWeight.Bold),
        color = if (gold) WmmColors.Accent else WmmColors.TextSoft,
        maxLines = 1,
    )
}

@Composable
internal fun LiveTuning(state: LivePlayerState, channel: LiveChannel, modifier: Modifier = Modifier) {
    Row(modifier.background(Color.Black.copy(alpha = .65f), RoundedCornerShape(20.dp)).padding(horizontal = 32.dp, vertical = 24.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
        CircularProgressIndicator(Modifier.size(42.dp), color = WmmColors.Accent, strokeWidth = 4.dp)
        Text(if (state.status == PlayerStatus.Loading) "Tuning ${channel.number}…" else "Buffering ${channel.number}…", style = TvType.CardTitle, color = WmmColors.Text)
    }
}

@Composable
internal fun LiveNotice(message: String, modifier: Modifier = Modifier) {
    Text(message, style = TvType.Second, color = WmmColors.Text, textAlign = TextAlign.Center,
        modifier = modifier.widthIn(max = 1100.dp).background(Color(0xEE101012), RoundedCornerShape(22.dp)).padding(horizontal = 32.dp, vertical = 18.dp).semantics { liveRegion = LiveRegionMode.Polite })
}

/**
 * The live player's controls, along the foot inside the safe area: Pause,
 * Go live (dimmed while live, and still focusable), Record (which records
 * this programme and then reads Recording), On now (Channels without
 * listings), Quality, and Guide at the right. Go live says how far behind
 * the channel is, Record until when, and Quality what it is set to, whose
 * menu opens from it ([quality]) with the controls stepped back under it
 * ([choosing]). A cast channel keeps Pause, Go live, the channel buttons
 * and Stop casting; the rest is on the phone.
 */
@Composable
internal fun LiveControls(
    state: LivePlayerState,
    channels: List<LiveChannel>,
    current: LiveChannel,
    playFocus: FocusRequester,
    channelFocus: FocusRequester,
    qualityFocus: FocusRequester,
    onToggle: () -> Unit,
    onLive: () -> Unit,
    onPrevious: () -> Unit,
    onNext: () -> Unit,
    onChannels: () -> Unit,
    onQuality: () -> Unit,
    onGuide: () -> Unit,
    modifier: Modifier = Modifier,
    listings: Boolean = false,
    cast: Boolean = false,
    record: LiveRecordButton? = null,
    recordFocus: FocusRequester? = null,
    behindMs: Long? = null,
    quality: ControlAnchor = remember { ControlAnchor() },
    choosing: Boolean = false,
) {
    PlayerControls(
        modifier.controlsGroup(behind = choosing).fillMaxWidth().padding(start = ControlsStart, end = ControlsEnd, bottom = ControlsFoot),
        stand = rememberControlsStand(steppedBack = choosing),
    ) {
        val paused = state.status == PlayerStatus.Paused
        PlayerControl(if (paused) "Play" else "Pause", onToggle, Modifier.focusRequester(playFocus), icon = if (paused) WmmIcons.Play else WmmIcons.Pause, nameWithFocus = true)
        PlayerControl(
            "Go live", onLive, enabled = !state.atLiveEdge, icon = WmmIcons.GoLive,
            value = if (state.atLiveEdge) "You’re live" else behindLiveLabel(behindMs).removeSuffix(" live"),
        )
        if (cast) {
            val previous = nextLiveChannel(channels, current.id, -1)
            val next = nextLiveChannel(channels, current.id, 1)
            // The channel keys as chevrons, named Channel down and Channel up.
            PlayerControl("Ch ${previous?.number.orEmpty()}", onPrevious, enabled = previous != null, icon = WmmIcons.ChannelDown, spoken = "Channel down, ${previous?.number.orEmpty()}")
            PlayerControl("Ch ${next?.number.orEmpty()}", onNext, enabled = next != null, icon = WmmIcons.ChannelUp, spoken = "Channel up, ${next?.number.orEmpty()}")
            PlayerControl("Stop casting", onGuide, icon = WmmIcons.Stop, atEnd = true)
            return@PlayerControls
        }
        if (record != null) PlayerControl(
            if (record.recording) "Recording" else if (record.busy) "Recording…" else "Record",
            record.onClick,
            if (recordFocus != null) Modifier.focusRequester(recordFocus) else Modifier,
            icon = WmmIcons.Record, iconTint = RecRim, value = record.until?.let { "Until $it" },
        )
        PlayerControl(if (listings) "On now" else "Channels", onChannels, Modifier.focusRequester(channelFocus), icon = WmmIcons.ListView)
        PlayerControl("Quality", onQuality, Modifier.focusRequester(qualityFocus), icon = WmmIcons.Quality, value = state.liveQualityLabel(), open = choosing, anchor = quality)
        PlayerControl("Guide", onGuide, icon = WmmIcons.Guide, atEnd = true)
    }
}

/** The live player's Record button: whether this programme records, until when ("8:30 PM", its end), and what OK does. */
internal class LiveRecordButton(val recording: Boolean, val busy: Boolean, val until: String?, val onClick: () -> Unit)

/**
 * On now, from the left over the picture: Last channel first when there is
 * one ([last]), then every channel with what it has on, how long is left
 * and what is next, the one being watched marked Watching. Focus opens on
 * the entry [memory] holds (the player puts Last channel there, or the
 * channel before or after the one playing). Moving tunes nothing: OK
 * changes channel and closes, or only closes on the one being watched;
 * ▲ stops at the first entry, ▼ at the last, ◀ goes nowhere, and ▶ and
 * Back close it.
 */
@Composable
internal fun LiveChannelsPanel(
    channels: List<LiveChannel>,
    currentId: String,
    focus: FocusRequester,
    memory: FocusMemory,
    onWatch: (LiveChannel) -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
    listings: Boolean = false,
    now: Long = 0L,
    format: LiveClockFormat? = null,
    last: LiveChannel? = null,
) {
    val keys = remember(channels, last) { listOfNotNull(OnNow.LAST.takeIf { last != null }) + channels.map { it.id } }
    val remembered = memory.key?.takeIf { it in keys } ?: currentId
    val selectedIndex = keys.indexOf(remembered).coerceAtLeast(0)
    // The entry in focus, for the hint: read only by the hint, so a move draws nothing else again.
    val focused = remember { mutableStateOf<String?>(null) }
    val current = channels.firstOrNull { it.id == currentId }
    fun pick(channel: LiveChannel) = if (channel.id == currentId) onClose() else onWatch(channel)
    Box(modifier.fillMaxSize()) {
        TvSidePanel(
            title = if (listings) "On now" else "Channels",
            side = PanelSide.Left,
            width = 800.dp,
            dim = Color.Transparent,
            context = listOfNotNull(
                if (format != null) "Every channel · ${format.time(now)}" else "Every channel",
                current?.let { "${it.number} keeps playing while you look" },
            ).joinToString(". "),
            modifier = Modifier.focusGroup(),
        ) {
            if (channels.isEmpty()) {
                Text("The channels are no longer available. The guide reloads them.", style = TvType.Body, color = WmmColors.TextSoft)
                TvButton("Close", onClose, Modifier.focusRequester(focus))
            } else LazyColumn(
                Modifier.weight(1f),
                state = rememberLazyListState(initialFirstVisibleItemIndex = selectedIndex),
                // Room for the focused row's ring.
                contentPadding = androidx.compose.foundation.layout.PaddingValues(vertical = 8.dp, horizontal = 8.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                itemsIndexed(keys, key = { _, key -> key }) { index, key ->
                    // ▲ stops at the first entry and ▼ at the last; ◀ goes nowhere, so focus never leaves the list.
                    val ends = Modifier.onPreviewKeyEvent { event ->
                        if (event.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                        when (event.nativeKeyEvent.keyCode) {
                            android.view.KeyEvent.KEYCODE_DPAD_LEFT -> true
                            android.view.KeyEvent.KEYCODE_DPAD_UP -> index == 0
                            android.view.KeyEvent.KEYCODE_DPAD_DOWN -> index == keys.lastIndex
                            else -> false
                        }
                    }
                    val place = Modifier.focusMemory(memory, key).onFocusChanged { if (it.isFocused) focused.value = key }.then(ends)
                        .then(if (index == selectedIndex) Modifier.focusRequester(focus) else Modifier)
                    if (key == OnNow.LAST && last != null) LastChannelRow(last, listings, now, onClick = { memory.focused(key); pick(last) }, modifier = place)
                    else channels.firstOrNull { it.id == key }?.let { channel ->
                        ChannelRow(
                            channel, watching = channel.id == currentId, listings = listings, now = now, format = format,
                            onClick = { memory.focused(channel.id); pick(channel) },
                            modifier = place,
                        )
                    }
                }
            }
            OnNowHints(focused, last, channels, currentId)
        }
    }
}

/** On now's keys: OK watches the entry in focus (and does no more than close on the one being watched); ▶ closes. */
@Composable
private fun OnNowHints(focused: androidx.compose.runtime.State<String?>, last: LiveChannel?, channels: List<LiveChannel>, currentId: String) {
    val key = focused.value
    val channel = if (key == OnNow.LAST) last else channels.firstOrNull { it.id == key }
    HintBar(listOfNotNull(KeyHint(RemoteKey.Ok, "Watch ${channel?.number.orEmpty()}".trim()).takeIf { channel?.id != currentId }, KeyHint(RemoteKey.Right, "Close")))
}

/** On now's first entry (`.chrow`): the channel watched before this one, by name, with what it has on. */
@Composable
private fun LastChannelRow(channel: LiveChannel, listings: Boolean, now: Long, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val on = channel.onAt(now).takeIf { listings }
    FocusableBox(onClick = onClick, modifier = modifier.fillMaxWidth(), cornerRadius = 16.dp, focusedScale = FocusGrowth.ROW, growFrom = TransformOrigin(0f, 0.5f)) { focused ->
        Row(
            Modifier.fillMaxWidth().heightIn(min = 84.dp).background(if (focused) TvPalette.Lift else Color.Transparent, RoundedCornerShape(16.dp)).padding(horizontal = 22.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(22.dp),
        ) {
            Box(Modifier.width(86.dp), contentAlignment = Alignment.CenterStart) {
                androidx.tv.material3.Icon(WmmIcons.FromTheStart, contentDescription = null, tint = WmmColors.Text, modifier = Modifier.size(34.dp))
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text("Last channel", style = TvType.BodyStrong, color = WmmColors.Text, maxLines = 1)
                Text(
                    listOfNotNull("${channel.number} ${channel.name}", on?.title).joinToString(" · "),
                    style = TvType.Caption, color = TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/** A channel in On now (`.chrow`): its number, what it has on, the time left and what is next. */
@Composable
private fun ChannelRow(channel: LiveChannel, watching: Boolean, listings: Boolean, now: Long, onClick: () -> Unit, modifier: Modifier = Modifier, format: LiveClockFormat? = null) {
    val on = channel.onAt(now).takeIf { listings }
    val next = channel.nextAt(now).takeIf { listings }
    FocusableBox(onClick = onClick, modifier = modifier.fillMaxWidth(), cornerRadius = 16.dp, focusedScale = FocusGrowth.ROW, growFrom = TransformOrigin(0f, 0.5f)) { focused ->
        Row(
            Modifier.fillMaxWidth().heightIn(min = 104.dp).background(if (focused) TvPalette.Lift else Color.Transparent, RoundedCornerShape(16.dp)).padding(horizontal = 22.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(22.dp),
        ) {
            Text(channel.number, style = TvType.Heading.copy(fontWeight = FontWeight.Bold), color = if (channel.available) WmmColors.Text else TvPalette.Muted, modifier = Modifier.width(86.dp), maxLines = 1)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(on?.title ?: channel.name, style = TvType.BodyStrong, color = if (channel.available) WmmColors.Text else TvPalette.Muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    when {
                        !channel.available -> liveTVError(channel.reason)
                        on == null -> if (listings) "${channel.name} · no listings" else "Plays live"
                        on.live && format != null -> "Live · until ${format.time(on.endMs)}"
                        next != null -> "${liveMinutesLeft(now, on.endMs)} · then ${next.title}" + (format?.let { " at ${it.time(next.startMs)}" } ?: "")
                        else -> liveMinutesLeft(now, on.endMs)
                    },
                    style = TvType.Caption, color = TvPalette.Muted, maxLines = 2, overflow = TextOverflow.Ellipsis,
                )
            }
            if (watching) PlainTag("Watching", gold = true)
        }
    }
}

/** Live TV's qualities for Quality's menu: the fixed ones, and Automatic where the server has it. */
internal fun liveQualityRows(quality: StreamQuality, automatic: Boolean): List<PickerRow> =
    LIVE_QUALITIES.filter { it != StreamQuality.Auto || automatic }.map { option ->
        val (label, detail) = splitLabel(option.label)
        PickerRow(PickerChoice.Quality(option), label, detail, selected = option == quality)
    }

/** What a choice in that menu does, under it. */
internal fun liveQualityNotes(automatic: Boolean): List<String> = listOf(
    "A choice here is this TV’s, for Live TV.",
    if (automatic) "Automatic changes with the connection, without tuning again. Another choice starts the channel again at live." else "Changing quality starts the channel again at live.",
)

/** What the player says when a channel stops or won't start, and what its buttons do. */
internal enum class ProblemAction { KeepWatching, Retry, WatchRecording, OpenRecordings }

internal data class LiveProblem(val title: String, val body: String, val note: String?, val action: ProblemAction, val actionLabel: String, val leaveLabel: String)

/**
 * The player's problem in words: why it stopped and what to do, never the
 * tuner's make or a technical code. [takeover] names the recording that
 * took the tuner, when the server said.
 */
internal fun liveProblem(state: LivePlayerState, channel: LiveChannel, takeover: String? = null): LiveProblem = when {
    state.askStillWatching -> LiveProblem(
        "Still watching ${channel.number}?",
        "Nothing has been pressed for four hours. Live TV stops soon, so the tuner is free for someone else.",
        null, ProblemAction.KeepWatching, "Keep watching", "Stop",
    )
    state.takeoverRecording != null || state.reason == "recording" -> LiveProblem(
        "Stopped for a recording",
        "${takeover ?: "A recording"} needed the tuner you were using.",
        "Recordings come first, so a show someone asked for is never missed.",
        if (state.takeoverRecording != null) ProblemAction.WatchRecording else ProblemAction.OpenRecordings,
        if (state.takeoverRecording != null) "Watch it from the start" else "Open Recordings",
        "Back to the guide",
    )
    state.reason == "tuners_busy" -> LiveProblem(
        "The tuners are busy",
        "Every tuner is in use, for watching or for a recording. Try again when one comes free, or watch a channel that’s already on.",
        null, ProblemAction.Retry, "Try again", "Back to the guide",
    )
    state.reason == "no_signal" -> LiveProblem(
        "No signal on ${channel.number}",
        "The antenna isn’t picking this channel up right now. Weather can do that, and it usually comes back by itself.",
        null, ProblemAction.Retry, "Try again", "Back to the guide",
    )
    state.reason in listOf("signal_lost", "stream_stalled") -> LiveProblem(
        "${channel.number} stopped coming through",
        "The broadcast stopped. It usually comes back when you try again; a lower quality can help.",
        null, ProblemAction.Retry, "Try again", "Back to the guide",
    )
    state.reason == "tuner_unavailable" -> LiveProblem(
        "The tuner isn’t answering",
        "Live TV can’t reach the antenna tuner. Whoever looks after the server can check that it is on and connected.",
        null, ProblemAction.Retry, "Try again", "Back to the guide",
    )
    else -> {
        val error = state.error ?: state.reason?.let(::liveTVError)
        LiveProblem(
            error?.substringBefore('.')?.takeIf { it.isNotBlank() } ?: "Live TV stopped",
            error ?: "The tuner was given back. Try again to watch live.",
            null, ProblemAction.Retry, "Try again", "Back to the guide",
        )
    }
}

/**
 * A channel that stopped or won't start, full screen: the channel at the
 * top left, the problem in words a third of the way down ([rise] brings
 * them in), and its buttons, the first focused.
 */
@Composable
internal fun LivePlayerProblem(problem: LiveProblem, channel: LiveChannel, onAction: () -> Unit, onLeave: () -> Unit, focus: FocusRequester, modifier: Modifier = Modifier, rise: Modifier = Modifier) {
    Box(modifier.fillMaxSize().background(Brush.linearGradient(listOf(Color(0xFF2A2A30), Color(0xFF0B0B0D))))) {
        Row(Modifier.padding(start = SafeX, top = 58.dp), horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(channel.number, style = TvType.Title, color = WmmColors.Text)
            Text(channel.name, style = TvType.CardTitle, color = WmmColors.TextSoft, maxLines = 1)
        }
        LiveStateMessage(
            problem.title, problem.body, rise.padding(start = SafeX, top = 330.dp).focusGroup().semantics { liveRegion = LiveRegionMode.Assertive },
            note = problem.note,
        ) {
            PromptControls(listOf(ProblemButton(problem.actionLabel, onAction), ProblemButton(problem.leaveLabel, onLeave)), focus, Modifier.padding(start = PromptInset))
        }
    }
}

/**
 * The channel's picture, with the TV's display preference (Match frame rate)
 * and no file playback fields in live state.
 *
 * The surface keeps the last frame it showed when the player loads another
 * stream: a channel change, a new quality or Automatic's new output. Media3's
 * frame otherwise covers the surface in black from that load until the new
 * stream's first frame, which on a TV was half a second of black between the
 * old channel's picture and the new one's. A player that hasn't shown a frame
 * yet starts covered, as before.
 */
@OptIn(UnstableApi::class)
@Composable
internal fun LiveVideo(player: Player, modifier: Modifier = Modifier) {
    val device by LocalAppServices.current.preferences.device.collectAsStateWithLifecycle()
    var frameRate by remember(player) { mutableStateOf<Float?>(null) }
    DisposableEffect(player) {
        fun read(tracks: Tracks): Float? = tracks.groups.asSequence()
            .filter { it.type == C.TRACK_TYPE_VIDEO }
            .flatMap { group -> (0 until group.length).asSequence().filter { group.isTrackSelected(it) }.map { group.getTrackFormat(it).frameRate } }
            .firstOrNull { it > 0 }
        frameRate = read(player.currentTracks)
        val listener = object : Player.Listener {
            override fun onTracksChanged(tracks: Tracks) { frameRate = read(tracks) }
        }
        player.addListener(listener)
        onDispose { player.removeListener(listener) }
    }
    MatchFrameRate(frameRate, enabled = device.matchFrameRate)
    ContentFrame(
        player, modifier.fillMaxSize(), contentScale = ContentScale.Fit,
        keepContentOnReset = true,
        shutter = { Box(Modifier.fillMaxSize().background(Color.Black).testTag(LIVE_VIDEO_COVER)) },
    )
}

/** What covers [LiveVideo]'s surface before the player's first frame. */
internal const val LIVE_VIDEO_COVER = "live-video-cover"
