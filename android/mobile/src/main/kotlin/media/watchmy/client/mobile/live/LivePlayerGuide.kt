package media.watchmy.client.mobile.live

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import media.watchmy.client.mobile.components.FilledButton
import media.watchmy.client.mobile.components.InlineError
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.LiveClockFormat
import media.watchmy.client.model.LiveGuideFilter
import media.watchmy.client.model.LiveGuideRow
import media.watchmy.client.model.LiveProgramme
import media.watchmy.client.model.episodeLine
import media.watchmy.client.model.liveMinutesLeft
import media.watchmy.client.model.liveStartsIn
import media.watchmy.client.presentation.live.LiveGuideViewModel
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow

private val LiveRed = Color(0xFFFCA5A5)

/**
 * The guide inside the player: under the picture on a phone held upright, and
 * beside the small picture on its side ([aside] holds the room for it at the
 * top start). The selected programme with Watch 2.1, then Favourites, the day
 * and Go to channel, then the grid [spanMinutes] at a time. Moving tunes
 * nothing; Watch, or a channel's name, picks the channel through [onWatch].
 * The programme playing ([watchingId]) offers [onFullScreen] where there is
 * one, as on its side, and otherwise says Watching.
 */
@Composable
internal fun PlayerGuide(
    watchingId: String?,
    onWatch: (LiveChannel) -> Unit,
    modifier: Modifier = Modifier,
    spanMinutes: Int = 60,
    aside: (@Composable ColumnScope.() -> Unit)? = null,
    onFullScreen: (() -> Unit)? = null,
    compact: Boolean = false,
) {
    val services = LocalAppServices.current
    val model = viewModel { LiveGuideViewModel(services.live, services.servers, services.auth) }
    val state by model.state.collectAsStateWithLifecycle()
    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    var query by rememberSaveable { mutableStateOf("") }
    var finding by rememberSaveable { mutableStateOf(false) }
    var details by rememberSaveable { mutableStateOf(false) }
    val device = rememberLiveDevice()
    val context = LocalContext.current
    val ask = rememberReminderAsk()
    val extras = remember(model, device, context) {
        GuideExtras(
            onStar = model::toggleFavourite,
            onRemind = { channel, programme -> model.remind(programme); ask.after(context, channel, programme) },
            onForget = model::forget,
            device = device,
        )
    }.takeIf { state.personal }
    LaunchedEffect(model) { model.show(true, watchingId) }
    LaunchedEffect(model, spanMinutes) { model.setSpan(spanMinutes) }
    val typed = query.trim()
    val rows = state.rows.filter { typed.isEmpty() || it.channel.number.contains(typed, ignoreCase = true) || it.channel.name.contains(typed, ignoreCase = true) }
    if (compact) {
        CompactGuide(state, rows, now, format, watchingId, onWatch, onPick = model::select, onEarlier = model::earlier, onLater = model::later, onDetails = { details = true }, onRetry = model::refresh, modifier = modifier)
    } else Column(modifier) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            aside?.let { Column(content = it) }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                state.error?.let { InlineError("Couldn’t load listings. Channels still play. $it", model::refresh) }
                state.notice?.let { InlineError(it, model::dismissNotice) }
                if (state.stale) StaleListingsNote(state.updatedAtMs, format)
                state.selection?.let { selection ->
                    val playing = selection.channel.id == watchingId && selection.programme.airingAt(now)
                    GuideProgrammeCard(
                        selection, now, format, playing = playing,
                        onWatch = { if (playing) onFullScreen?.invoke() else onWatch(selection.channel) },
                        onDetails = { details = true },
                        fullScreen = playing && onFullScreen != null,
                    )
                }
                GuideTools(
                    state, finding,
                    onFavourites = { model.filter(if (state.shownFilter == LiveGuideFilter.Favourites) LiveGuideFilter.All else LiveGuideFilter.Favourites) },
                    onDay = model::pickDay,
                    onFind = { finding = !finding; if (!finding) query = "" },
                )
                if (finding) {
                    OutlinedTextField(
                        value = query, onValueChange = { query = it },
                        placeholder = { Text("Go to channel: 7.1 or a name") },
                        leadingIcon = { Icon(WmmIcons.Search, contentDescription = null) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth().semantics { contentDescription = "Go to a channel by number or name" },
                    )
                }
            }
        }
        GuideTimeHeader(state, format, model::earlier, model::later)
        LazyColumn(Modifier.weight(1f)) {
            items(rows, key = { it.channel.id }) { row ->
                GuideRow(row, state, now, format, onPick = model::select, onWatch = onWatch, watching = row.channel.id == watchingId)
            }
            if (rows.isEmpty()) item("none") {
                Text(
                    when {
                        state.loading -> "Loading listings…"
                        typed.isNotEmpty() -> "No channel matches “$typed”."
                        else -> "No channels show this. Choose All channels to see every channel."
                    },
                    color = WmmColors.TextMuted, fontSize = 14.sp, modifier = Modifier.padding(16.dp),
                )
            }
        }
    }
    if (details) state.selection?.let { selection ->
        val playing = selection.channel.id == watchingId && selection.programme.airingAt(now)
        ProgrammeSheet(
            selection, now, format,
            onWatch = { details = false; onWatch(selection.channel) }, onClose = { details = false },
            extras = extras, personal = state.personalFor(selection),
            onFullScreen = onFullScreen?.takeIf { playing }?.let { full -> { details = false; full() } },
        )
    }
    ReminderAskDialog(ask, state.leadMinutes, device)
}

/**
 * The guide where there is little height, below a foldable's fold: the
 * grid's rows first, a little shorter, and under them the programme chosen
 * in one line ("2.1 HRBR · Inspector Vane · 48 min left") with Watch 2.1,
 * or Watching for the one playing. The day, Favourites and Go to channel
 * are in the guide laid flat or on the Live TV page.
 */
@Composable
private fun CompactGuide(
    state: LiveGuideViewModel.State,
    rows: List<LiveGuideRow>,
    now: Long,
    format: LiveClockFormat,
    watchingId: String?,
    onWatch: (LiveChannel) -> Unit,
    onPick: (LiveChannel, LiveProgramme) -> Unit,
    onEarlier: () -> Unit,
    onLater: () -> Unit,
    onDetails: () -> Unit,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier) {
        state.error?.let { InlineError("Couldn’t load listings. Channels still play. $it", onRetry, Modifier.padding(horizontal = 16.dp, vertical = 4.dp)) }
        GuideTimeHeader(state, format, onEarlier, onLater, channelWidth = CompactChannelWidth, height = 36.dp)
        LazyColumn(Modifier.weight(1f)) {
            items(rows, key = { it.channel.id }) { row ->
                GuideRow(row, state, now, format, onPick = onPick, onWatch = onWatch, channelWidth = CompactChannelWidth, height = 40.dp, watching = row.channel.id == watchingId)
            }
            if (rows.isEmpty()) item("none") {
                Text(if (state.loading) "Loading listings…" else "No channels show this.", color = WmmColors.TextMuted, fontSize = 14.sp, modifier = Modifier.padding(16.dp))
            }
        }
        state.selection?.let { selection ->
            val (channel, programme) = selection
            val airing = programme.airingAt(now)
            val playing = channel.id == watchingId && airing
            val line = listOfNotNull(
                programme.title,
                if (airing) liveMinutesLeft(now, programme.endMs) else format.span(programme.startMs, programme.endMs),
            ).joinToString(" · ")
            Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 12.dp, top = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(
                    Modifier.weight(1f).clickable(role = Role.Button, onClick = onDetails)
                        .semantics(mergeDescendants = true) { contentDescription = "Details: ${programme.title}, on ${channel.number} ${channel.name}" }
                        .padding(vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(channel.number, color = WmmColors.Text, fontWeight = FontWeight.Bold, fontSize = 13.sp)
                    Text("${channel.name} · $line", color = WmmColors.TextSoft, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                when {
                    playing -> Text("Watching", color = WmmColors.Accent, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(end = 4.dp))
                    else -> FilledButton(watchLabel(channel, null, later = !airing), { onWatch(channel) }, icon = WmmIcons.Play, enabled = channel.available)
                }
            }
        }
    }
}

/** The channel column of the compact guide. */
private val CompactChannelWidth = 72.dp

/**
 * The selected programme above the player's grid: "2.1 HRBR · On now ·
 * 8:00–9:00 PM", its title, episode and time left, and Watch 2.1. The one
 * playing says Watching instead, or Full screen where the picture is small.
 */
@Composable
private fun GuideProgrammeCard(
    selection: LiveGuideViewModel.Selection,
    now: Long,
    format: LiveClockFormat,
    playing: Boolean,
    onWatch: () -> Unit,
    onDetails: () -> Unit,
    fullScreen: Boolean,
    modifier: Modifier = Modifier,
) {
    val (channel, programme) = selection
    val airing = programme.airingAt(now)
    val whenText = if (airing) "On now" else format.dayName(programme.startMs, now).takeIf { it != "Today" } ?: liveStartsIn(now, programme.startMs)
    Row(
        modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(WmmColors.Surface).border(1.dp, WmmColors.Line, RoundedCornerShape(12.dp))
            .padding(start = 12.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(
            Modifier.weight(1f).clickable(role = Role.Button, onClick = onDetails)
                .semantics(mergeDescendants = true) { contentDescription = "Details: ${programme.title}, ${if (airing) "on now" else whenText} on ${channel.number} ${channel.name}" }
                .padding(vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(3.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(channel.number, color = WmmColors.Text, fontWeight = FontWeight.Bold, fontSize = 12.sp)
                Text("${channel.name} ·", color = WmmColors.TextMuted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                Text(whenText, color = if (airing) LiveRed else WmmColors.TextMuted, fontSize = 12.sp, maxLines = 1)
                Text("· ${format.span(programme.startMs, programme.endMs)}", color = WmmColors.TextMuted, fontSize = 12.sp, maxLines = 1)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(programme.title, color = WmmColors.Text, fontWeight = FontWeight.Bold, fontSize = 17.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                ProgrammeTags(programme)
            }
            val line = listOfNotNull(programme.episodeLine(), liveMinutesLeft(now, programme.endMs).takeIf { airing }).joinToString(" · ")
            if (line.isNotEmpty()) Text(line, color = WmmColors.TextMuted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        when {
            fullScreen -> FilledButton("Full screen", onWatch, icon = WmmIcons.FullScreen)
            playing -> Text("Watching", color = WmmColors.Accent, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(end = 12.dp))
            airing -> FilledButton(watchLabel(channel, null), onWatch, icon = WmmIcons.Play, enabled = channel.available)
            else -> FilledButton(watchLabel(channel, null, later = true), onWatch, icon = WmmIcons.Play, enabled = channel.available)
        }
    }
}

/** Favourites, the day and Go to channel: the guide's tools in the player. */
@Composable
private fun GuideTools(
    state: LiveGuideViewModel.State,
    finding: Boolean,
    onFavourites: () -> Unit,
    onDay: (Int) -> Unit,
    onFind: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var days by remember { mutableStateOf(false) }
    val chip = FilterChipDefaults.filterChipColors(
        selectedContainerColor = WmmColors.Accent.copy(alpha = .18f), selectedLabelColor = WmmColors.Accent,
        labelColor = WmmColors.TextSoft, containerColor = Color.Transparent,
        iconColor = WmmColors.TextSoft, selectedLeadingIconColor = WmmColors.Accent, selectedTrailingIconColor = WmmColors.Accent,
    )
    Row(modifier.horizontalScroll(rememberScrollState()).semantics { contentDescription = "Guide tools" }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        if (LiveGuideFilter.Favourites in state.filters) {
            val on = state.shownFilter == LiveGuideFilter.Favourites
            FilterChip(
                selected = on, onClick = onFavourites, label = { Text("Favourites", fontSize = 13.sp) }, colors = chip,
                leadingIcon = { Icon(if (on) WmmIcons.FavouriteOn else WmmIcons.Favourite, contentDescription = null, modifier = Modifier.size(16.dp)) },
            )
        }
        Box {
            FilterChip(
                selected = false, onClick = { days = true }, colors = chip,
                label = { Text(state.days.getOrNull(state.dayIndex)?.label ?: "Today", fontSize = 13.sp) },
                trailingIcon = { Icon(WmmIcons.Expand, contentDescription = null, modifier = Modifier.size(16.dp)) },
            )
            DropdownMenu(expanded = days, onDismissRequest = { days = false }, containerColor = WmmColors.Surface2) {
                state.days.forEachIndexed { index, day ->
                    DropdownMenuItem(text = { Text(day.label, color = if (index == state.dayIndex) WmmColors.Accent else WmmColors.Text) }, onClick = { days = false; onDay(index) })
                }
            }
        }
        FilterChip(
            selected = finding, onClick = onFind, label = { Text("Go to channel", fontSize = 13.sp) }, colors = chip,
            leadingIcon = { Icon(WmmIcons.Search, contentDescription = null, modifier = Modifier.size(16.dp)) },
        )
    }
}
