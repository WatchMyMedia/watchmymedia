package media.watchmy.client.tv.live

import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.media3.common.util.UnstableApi
import androidx.tv.material3.Text
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.liveTVError
import media.watchmy.client.presentation.live.LiveChannelsViewModel
import media.watchmy.client.presentation.live.LiveGuideViewModel
import media.watchmy.client.presentation.live.LiveWatching
import media.watchmy.client.presentation.live.editLiveNumber
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.HintBar
import media.watchmy.client.tv.components.InitialFocus
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.Notice
import media.watchmy.client.tv.components.OptionsDialog
import media.watchmy.client.tv.components.RailSection
import media.watchmy.client.tv.components.RemoteKey
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonSize
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvScaffold
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.tv.components.tryFocus
import media.watchmy.client.tv.navigation.TvRoutes
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.ShowsLiveChannels
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow

/**
 * Live TV's Guide tab: with listings (API level 13 and `capabilities.guide`)
 * the guide; without them, every available channel as a tile that plays.
 * Recordings and Reminders are tabs beside it, opened as sections so Back
 * from them goes Home. The number keys open Go to channel anywhere here.
 *
 * Back from the full picture comes here with the channel still playing
 * ([LocalLiveWatching]): the guide shows it in the details' corner, and
 * says that Back from here leaves Live TV and stops it. Without listings
 * there is no corner for it, so it stops.
 */
@Composable
fun LiveChannelsScreen(
    state: LiveChannelsViewModel.State,
    onSelect: (LiveChannel) -> Unit,
    onWatch: (LiveChannel) -> Unit,
    onRefresh: () -> Unit,
    onNavigate: (Any) -> Unit,
    modifier: Modifier = Modifier,
    // The tabs open Recordings and Reminders as sections, so Back from them goes Home; these stay for the callers.
    @Suppress("UNUSED_PARAMETER") onReminders: () -> Unit = {},
    @Suppress("UNUSED_PARAMETER") onRecordings: () -> Unit = {},
    target: LiveGuideViewModel.Target? = null,
    onTargetShown: () -> Unit = {},
) {
    ShowsLiveChannels()
    val holder = LocalLiveWatching.current
    val watched = holder?.let { watchedChannel(it) }?.let { w -> state.channels.firstOrNull { it.id == w.id } ?: w }
    val showsGuide = state.listings && state.channels.isNotEmpty()
    LaunchedEffect(watched != null, showsGuide) { if (watched != null && !showsGuide) holder?.stop() }
    val memory = rememberFocusMemory()
    val guideTab = remember { FocusRequester() }
    var number by remember { mutableStateOf<String?>(null) }
    var navigating by remember { mutableStateOf(false) }
    var unavailable by remember { mutableStateOf<LiveChannel?>(null) }
    val channels = state.channels
    val tabs = liveTabs(recordings = state.capabilities.recording || state.capabilities.canRecord, reminders = state.extras)
    fun watch(channel: LiveChannel) {
        if (!channel.available) unavailable = channel else {
            number = null
            navigating = true
            onSelect(channel)
            onWatch(channel)
        }
    }
    TvScaffold(RailSection.LiveTV, onNavigate, modifier.onPreviewKeyEvent { event ->
        // Moving in the guide counts as being there, for the channel's Still watching.
        if (event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0) holder?.noteInput()
        val char = liveNumberKey(event.nativeKeyEvent.keyCode)
        if (char == null || !state.available || number != null) false else {
            if (event.type == KeyEventType.KeyDown && event.nativeKeyEvent.repeatCount == 0 && char in '0'..'9') number = editLiveNumber("", char)
            true
        }
    }) {
        val content = Modifier.fillMaxSize().padding(start = ContentStart, top = SafeY)
        when {
            showsGuide -> TvGuideContent(
                state.selectedId, state.extras, memory, tabs, guideTab, onSelect, ::watch, onGoTo = { number = "" }, onNavigate = onNavigate, navigating = navigating, modifier = content,
                target = target, onTargetShown = onTargetShown,
                watchingId = watched?.id,
                backHint = watched?.let { "Leaves Live TV, and ${it.number} stops" },
                picture = if (holder != null && watched != null) ({ SectionPicture(holder, watched) }) else null,
            )
            else -> Column(content) {
                LiveTabsHeader(LiveTab.Guide, tabs, onNavigate, first = guideTab)
                when {
                    state.loading && channels.isEmpty() -> {
                        GuideSkeleton()
                        InitialFocus(guideTab)
                    }
                    state.error != null && channels.isEmpty() -> {
                        val retry = remember { FocusRequester() }
                        LiveStateMessage(
                            "Live TV isn’t answering", state.error.orEmpty(), Modifier.padding(top = 150.dp),
                            note = if (LiveTab.Recordings in tabs) "Recordings you already have still play." else null,
                        ) {
                            TvButton("Try again", onRefresh, Modifier.focusRequester(retry), style = TvButtonStyle.Primary, growFrom = TransformOrigin(0f, 0.5f))
                            if (LiveTab.Recordings in tabs) TvButton("Recordings", { onNavigate(TvRoutes.LiveRecordings) })
                        }
                        InitialFocus(retry)
                    }
                    !state.available -> {
                        val retry = remember { FocusRequester() }
                        LiveStateMessage("Live TV isn’t available", "This server or account can’t watch Live TV. An admin looks after tuners and who may watch in the web app.", Modifier.padding(top = 150.dp)) {
                            TvButton("Try again", onRefresh, Modifier.focusRequester(retry), style = TvButtonStyle.Primary, growFrom = TransformOrigin(0f, 0.5f))
                        }
                        InitialFocus(retry)
                    }
                    channels.isEmpty() -> {
                        val retry = remember { FocusRequester() }
                        LiveStateMessage("No channels yet", "An admin can scan the tuner for channels and turn them on in the web app.", Modifier.padding(top = 150.dp)) {
                            TvButton("Try again", onRefresh, Modifier.focusRequester(retry), style = TvButtonStyle.Primary, growFrom = TransformOrigin(0f, 0.5f))
                        }
                        InitialFocus(retry)
                    }
                    else -> ChannelTiles(state, memory, navigating, ::watch)
                }
            }
        }
        number?.let { initial -> ChannelNumberDialog(channels, initial, ::watch, onDismiss = { number = null }) }
        unavailable?.let { channel -> LiveMessageDialog("${channel.number} · ${channel.name}", liveTVError(channel.reason), onDismiss = { unavailable = null }) }
    }
}

/** The tabs a server and person have: Guide always, Recordings where it records, Reminders where it keeps them. */
internal fun liveTabs(recordings: Boolean, reminders: Boolean): List<LiveTab> =
    listOfNotNull(LiveTab.Guide, LiveTab.Recordings.takeIf { recordings }, LiveTab.Reminders.takeIf { reminders })

/** Without listings: every channel as a tile, five across, that plays on OK. */
@Composable
private fun ChannelTiles(state: LiveChannelsViewModel.State, memory: FocusMemory, navigating: Boolean, onWatch: (LiveChannel) -> Unit) {
    val channels = state.channels
    val grid = rememberLazyGridState()
    Column(Modifier.fillMaxSize().padding(top = 36.dp)) {
        Text("Channels", style = TvType.Title, color = WmmColors.Text)
        Text(
            "There are no programme listings yet, so this is a list of channels. They all play.",
            style = TvType.Body, color = WmmColors.TextSoft, modifier = Modifier.padding(top = 10.dp).widthIn(max = 900.dp),
        )
        LazyVerticalGrid(
            columns = GridCells.Fixed(5),
            state = grid,
            modifier = Modifier.weight(1f).padding(end = TvSafeEnd - 12.dp),
            // Room for the focused tile's growth and ring; none at the foot, so the next row peeks.
            contentPadding = PaddingValues(start = 12.dp, top = 40.dp, end = 12.dp, bottom = 24.dp),
            horizontalArrangement = Arrangement.spacedBy(28.dp),
            verticalArrangement = Arrangement.spacedBy(28.dp),
        ) {
            items(channels, key = { it.id }) { channel ->
                LiveChannelCard(channel, { onWatch(channel) }, Modifier.focusMemory(memory, channel.id))
            }
        }
        HintBar(listOf(KeyHint(RemoteKey.Ok, "Watch")), Modifier.padding(top = 16.dp, bottom = SafeY))
    }
    LaunchedEffect(channels.map { it.id }, state.selectedId, navigating) {
        if (navigating) return@LaunchedEffect
        val id = (state.selectedId ?: memory.key)?.takeIf { candidate -> channels.any { it.id == candidate } } ?: channels.firstOrNull()?.id
        val index = channels.indexOfFirst { it.id == id }
        if (index >= 0 && id != memory.key) grid.scrollToItem(index)
        withFrameNanos { }
        if (id != null) memory.requester(id).tryFocus()
    }
}

/** The guide while its listings load: grey where the hero and the rows will be, the Guide tab focused meanwhile. */
@Composable
private fun GuideSkeleton() {
    Column(Modifier.fillMaxWidth().padding(top = 36.dp, end = TvSafeEnd)) {
        Skeleton(260.dp, 26.dp)
        Skeleton(560.dp, 52.dp, Modifier.padding(top = 16.dp))
        Skeleton(820.dp, 28.dp, Modifier.padding(top = 18.dp))
        Skeleton(700.dp, 28.dp, Modifier.padding(top = 12.dp))
        Column(Modifier.padding(top = 96.dp, start = ChannelColumn + ChannelGap), verticalArrangement = Arrangement.spacedBy(RowGap)) {
            repeat(6) { Skeleton(null, RowHeight) }
        }
    }
}

/** Which picker the guide's buttons have open. */
private enum class GuidePicker { Channels, Day }

/**
 * The guide: its buttons above the details of the focused programme and
 * the grid. In the Live TV section it has the section's tabs; over the
 * player's picture ([overPicture]) it is headed Guide instead, with no
 * tabs, so nothing in it leaves Live TV by accident. With a channel playing
 * ([watchingId]) the picture ([picture]) takes the details' corner, the
 * channel's row is marked, and focus opens on what it has on.
 */
@Composable
internal fun TvGuideContent(
    selectedId: String?,
    extras: Boolean,
    memory: FocusMemory,
    tabs: List<LiveTab>,
    guideTab: FocusRequester,
    onSelect: (LiveChannel) -> Unit,
    onWatch: (LiveChannel) -> Unit,
    onGoTo: () -> Unit,
    onNavigate: (Any) -> Unit,
    navigating: Boolean,
    modifier: Modifier = Modifier,
    target: LiveGuideViewModel.Target? = null,
    onTargetShown: () -> Unit = {},
    overPicture: Boolean = false,
    goTo: FocusRequester? = null,
    watchingId: String? = null,
    backHint: String? = null,
    picture: (@Composable () -> Unit)? = null,
) {
    val services = LocalAppServices.current
    // The TV's guide opens on Favourites when the person has some.
    val model = viewModel { LiveGuideViewModel(services.live, services.servers, services.auth, opensOnFavourites = true) }
    val state by model.state.collectAsStateWithLifecycle()
    val recordingActions = rememberTvRecordingActions()
    val recordingState by recordingActions.state.collectAsStateWithLifecycle()
    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    val personal = state.personal && extras
    val canRecord = recordingState.canRecord
    var picker by remember { mutableStateOf<GuidePicker?>(null) }
    var choices by remember { mutableStateOf<Pair<LiveChannel, media.watchmy.client.model.LiveProgramme>?>(null) }
    // Pressed a key in the tabs while the listings loaded: focus stays where the person put it.
    var moved by remember { mutableStateOf(false) }
    // A search card's or reminder's programme, or the one being watched: the guide opens there, focus on it once it is in.
    var focusOn by remember { mutableStateOf<LiveGuideViewModel.Target?>(null) }
    // Opened with a channel playing: on what it has on now, wherever the guide was left.
    var toWatched by remember { mutableStateOf(watchingId != null && target == null) }
    LaunchedEffect(Unit) {
        model.setSpan(120)
        model.show(true, watchingId ?: selectedId)
    }
    LaunchedEffect(target) {
        val t = target ?: return@LaunchedEffect
        toWatched = false
        model.open(t)
        focusOn = t
        onTargetShown()
    }
    LaunchedEffect(toWatched, state.guide, state.windowStartMs, state.shownFilter) {
        if (!toWatched) return@LaunchedEffect
        val guide = state.guide ?: return@LaunchedEffect
        val row = guide.rows.firstOrNull { it.channel.id == watchingId && it.listings }
        val on = row?.programmes?.firstOrNull { it.airingAt(now) }
        when {
            row == null || on == null -> toWatched = false
            !state.showsNow -> model.toNow()
            state.rows.none { it.channel.id == row.channel.id } ->
                if (state.shownFilter == media.watchmy.client.model.LiveGuideFilter.All) toWatched = false else model.filter(media.watchmy.client.model.LiveGuideFilter.All)
            else -> {
                toWatched = false
                model.select(row.channel, on)
                if (!moved) focusOn = LiveGuideViewModel.Target(row.channel.id, on.id, on.startMs)
            }
        }
    }
    // The target's programme once it is selected: the grid brings it into view and focuses it.
    val reveal = focusOn?.let { t ->
        state.selection?.takeIf { it.channel.id == t.channelId && (it.programme.id == t.programmeId || it.programme.startMs == t.startMs) }
    }
    val moves = remember(model) {
        TvGuideMoves(model::earlier, model::later, model::pickDay, model::filter) { channel, programme ->
            model.select(channel, programme)
            onSelect(channel)
        }
    }
    val rows = state.rows
    fun toGrid(): Boolean {
        val selection = state.selection
        val fallback = selection?.let { cellKey(it.channel.id, it.programme.id) } ?: rows.firstOrNull()?.let { r -> r.programmes.firstOrNull { it.airingAt(now) }?.let { cellKey(r.channel.id, it.id) } ?: channelKey(r.channel.id) }
        return memory.restore(fallback)
    }
    // ▼ from the tabs and buttons goes back to the programme the grid had focused.
    val headerKeys = Modifier.onPreviewKeyEvent { event ->
        if (event.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
        moved = true
        event.key == Key.DirectionDown && state.guide != null && toGrid()
    }
    val pictureRoom = if (picture != null) GuidePictureRoom else 0.dp
    Box(modifier) {
        Column(Modifier.fillMaxSize()) {
            if (overPicture) Row(
                headerKeys.fillMaxWidth().heightIn(min = 64.dp).padding(end = TvSafeEnd + pictureRoom),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("Guide", style = TvType.Heading.copy(fontWeight = FontWeight.Bold), color = WmmColors.Text, maxLines = 1, modifier = Modifier.padding(end = 20.dp))
                TvButton(state.filterLabel(), { picker = GuidePicker.Channels }, Modifier.focusRequester(guideTab), size = TvButtonSize.Small, growFrom = TransformOrigin(0f, 0.5f))
                TvButton(state.dayLabel(), { picker = GuidePicker.Day }, size = TvButtonSize.Small, enabled = state.days.size > 1)
                TvButton("Go to channel", onGoTo, if (goTo != null) Modifier.focusRequester(goTo) else Modifier, size = TvButtonSize.Small)
            } else LiveTabsHeader(
                LiveTab.Guide, tabs, onNavigate,
                modifier = headerKeys.padding(end = pictureRoom),
                first = guideTab,
                onShowing = { toGrid() },
                // The picture playing takes the corner the time and Go to channel had; the number keys still go to a channel.
                clock = picture == null,
            ) {
                TvButton(state.filterLabel(), { picker = GuidePicker.Channels }, size = TvButtonSize.Small)
                TvButton(state.dayLabel(), { picker = GuidePicker.Day }, size = TvButtonSize.Small, enabled = state.days.size > 1)
                if (picture == null) TvButton("Go to channel", onGoTo, size = TvButtonSize.Small)
            }
            Box(Modifier.fillMaxSize()) {
                when {
                    state.guide == null && state.error != null -> {
                        val retry = remember { FocusRequester() }
                        LiveStateMessage("The listings didn’t load", state.error.orEmpty(), Modifier.padding(top = 150.dp), note = "Channels still play: choose one with Go to channel.") {
                            TvButton("Try again", model::refresh, Modifier.focusRequester(retry), style = TvButtonStyle.Primary, growFrom = TransformOrigin(0f, 0.5f))
                        }
                        InitialFocus(retry)
                    }
                    state.guide == null -> {
                        GuideSkeleton()
                        LaunchedEffect(Unit) {
                            withFrameNanos { }
                            if (!moved) guideTab.tryFocus()
                        }
                    }
                    else -> LiveTvGuide(
                        state, rows, now, format, memory, moves, onWatch,
                        onChoices = { channel, programme -> choices = channel to programme },
                        guideTab = guideTab,
                        personal = personal,
                        canRecord = canRecord,
                        looks = GuideHeroLooks(ownPicture = picture == null, watchingId = watchingId, backHint = backHint),
                        reveal = reveal,
                        onRevealed = { focusOn = null },
                    )
                }
                Notice(recordingState.notice, recordingActions::clearError)
            }
        }
        picture?.let { Box(Modifier.align(Alignment.TopEnd).padding(end = TvSafeEnd)) { it() } }
    }
    picker?.let { open ->
        when (open) {
            GuidePicker.Channels -> OptionsDialog(
                title = "Channels",
                options = if (personal) state.filters else media.watchmy.client.model.LiveGuideFilter.offered(false),
                selected = state.shownFilter,
                label = { it.label },
                onSelect = { moves.onFilter(it); picker = null },
                onDismiss = { picker = null },
                context = "Which channels the guide shows",
            )
            GuidePicker.Day -> OptionsDialog(
                title = "Day",
                options = state.days.indices.toList(),
                selected = state.dayIndex,
                label = { state.days[it].label },
                onSelect = { moves.onDay(it); picker = null },
                onDismiss = { picker = null },
                context = "The guide starts at this day’s first listing",
            )
        }
    }
    choices?.let { (channel, programme) ->
        TvProgrammeChoices(
            channel, programme, state, now, format, recordingActions,
            ProgrammeChoiceActions(
                onRemind = model::remind,
                onForget = model::forget,
                onStar = model::toggleFavourite,
                onWatch = onWatch,
                onRecordings = { onNavigate(TvRoutes.LiveRecordings) },
            ),
            onDismiss = { choices = null },
        )
    }
    recordingState.clash?.let { clash -> TvRecordingClash(clash, recordingActions) }
    // Focus starts on what is on the channel watched last, or comes back to where it was, unless the person has moved since.
    LaunchedEffect(state.guide != null, navigating, toWatched) {
        if (state.guide == null || navigating || focusOn != null || moved || toWatched) return@LaunchedEffect
        withFrameNanos { }
        toGrid()
    }
}

/**
 * The channel playing, in the Live TV guide's corner: the same picture as
 * the player's, drawn here while the guide is the screen showing.
 */
@OptIn(UnstableApi::class)
@Composable
private fun SectionPicture(holder: LiveWatching, channel: LiveChannel, modifier: Modifier = Modifier) {
    val controller = holder.current.collectAsStateWithLifecycle().value ?: return
    val state by controller.state.collectAsStateWithLifecycle()
    val player by controller.player.collectAsStateWithLifecycle()
    val now = rememberLiveNow()
    LiveGuidePicture(channel, state, now, modifier) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            player?.let { LiveVideo(it) }
            if (player == null) LiveFakeBackdrop(channel)
        }
    }
}
