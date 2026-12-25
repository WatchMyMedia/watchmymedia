package media.watchmy.client.tv.home

import media.watchmy.client.model.TonightState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.mutableStateOf
import media.watchmy.client.model.ServerFeatures
import media.watchmy.client.tv.components.FocusGrowth
import media.watchmy.client.tv.components.PosterHeight
import media.watchmy.client.tv.components.PosterWidth
import media.watchmy.client.tv.components.TvClock
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.WideCardHeight
import media.watchmy.client.tv.components.WideCardWidth
import media.watchmy.client.tv.watchlists.holdFor
import media.watchmy.client.tv.rows.lifted
import media.watchmy.client.tv.rows.NoLift
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.model.onAt
import androidx.compose.runtime.rememberUpdatedState
import media.watchmy.client.tv.live.TvRecordingClash
import media.watchmy.client.tv.live.rememberTvRecordingActions
import media.watchmy.client.tv.watchlists.LocalCardMenu
import media.watchmy.client.tv.watchlists.CardMenuEntry
import media.watchmy.client.tv.watchlists.CardMenu
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.activity.compose.ReportDrawnWhen
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import media.watchmy.client.model.LIVE_TV
import media.watchmy.client.model.ON_NOW
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.tv.material3.Text
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.Hero
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.tv.live.LiveChannelCard
import media.watchmy.client.model.RowScreens
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.arranged
import media.watchmy.client.model.drawn
import media.watchmy.client.tv.navigation.TvRoutes
import media.watchmy.client.tv.rows.OnFocusItem
import media.watchmy.client.tv.rows.TvArrangedRow
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.model.cardKey
import media.watchmy.client.tv.rows.rowCard
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.airedLine
import media.watchmy.client.model.codeBadge
import media.watchmy.client.model.formatDate
import media.watchmy.client.model.playRequest
import media.watchmy.client.model.remainingLine
import media.watchmy.client.model.totalsLine
import media.watchmy.client.model.HomeEmptyState
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.FocusRequester
import media.watchmy.client.tv.components.InitialFocus
import media.watchmy.client.tv.components.ArtBadge
import media.watchmy.client.tv.components.TitleMarks
import media.watchmy.client.ui.components.BadgeStyle
import media.watchmy.client.tv.components.ArtProgress
import media.watchmy.client.tv.components.ArtWatched
import media.watchmy.client.tv.components.AtOnce
import media.watchmy.client.tv.components.CardRow
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.EmptyState
import media.watchmy.client.tv.components.ErrorState
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.MediaCard
import media.watchmy.client.tv.components.Notice
import media.watchmy.client.tv.components.PivotSpec
import media.watchmy.client.tv.components.RailSection
import media.watchmy.client.tv.components.SectionHeader
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvScaffold
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.inter
import media.watchmy.client.tv.components.rememberFocusMemory
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.rememberNotMatchedNotice
import media.watchmy.client.ui.open
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.rememberLiveNow
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.tv.live.TvOnNowCard
import media.watchmy.client.tv.components.FocusableBox
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.background
import media.watchmy.client.ui.ReportShown
import media.watchmy.client.ui.ShowsLiveChannels

/**
 * Home. Arranged (servers that send `rows`): the person's rows, one focused
 * at a time under the words about its card, with the next one's name and
 * the top of its cards under it; ▲ ▼ move between them
 * ([ArrangedHomeContent]).
 * Fixed (older servers): the hero,
 * then Continue watching, Recently added shows, Recently aired, Recently
 * added movies and Recently released in one scrolling page, with the
 * library totals at the bottom and the focused row scrolled to the top.
 * A Recently aired episode, and the hero's Go to episode when it is one,
 * opens the episode's page; Continue watching resumes straight away.
 */
@Composable
fun HomeScreen(
    onPlay: (PlayRequest) -> Unit,
    onOpenShow: (Long) -> Unit,
    onOpenMovie: (Long) -> Unit,
    onNavigate: (Any) -> Unit,
    onOpenEpisode: (showId: Long, season: Int, episodeId: Long) -> Unit = { id, _, _ -> onOpenShow(id) },
    liveChannels: List<LiveChannel> = emptyList(),
    onWatchLive: (LiveChannel) -> Unit = {},
    liveListings: Boolean = false,
) {
    val services = LocalAppServices.current
    val vm = viewModel { HomeViewModel(services.library, services.auth, services.rows, others = media.watchmy.client.presentation.servers.OtherServers(services.servers, services.library)) }
    ReportShown(vm::setShown)
    val state by vm.state.collectAsStateWithLifecycle()
    val user by vm.user.collectAsStateWithLifecycle()
    val server by services.servers.current.collectAsStateWithLifecycle()
    val memory = rememberFocusMemory()
    // The first screen Home drew last, which its skeleton takes the shape of while it loads again (after a failure, or
    // with the screen restored); before any, an older server's fixed Home, else a first row of wide cards.
    var drawnShape by rememberSaveable { mutableStateOf<HomeShape?>(null) }
    val shape = drawnShape ?: if (ServerFeatures(server?.server?.apiLevel ?: 0).rows) HomeShape.Rows else HomeShape.Fixed
    // Fully drawn once Home has its rows or has settled on an error: a cold start's time to full display
    // (the startup benchmarks, :baselineprofile).
    ReportDrawnWhen { state.home != null || state.error != null }

    TvScaffold(RailSection.Home, onNavigate) {
        when {
            state.loading && state.home == null -> HomeSkeleton(serverName = server?.server?.name, shape = shape)
            state.home == null && state.error != null -> ErrorState(state.error.orEmpty(), vm::retry, title = "Couldn't load Home")
            state.home != null -> {
                val home = state.home!!
                if (home.nothingToDraw(liveChannels)) {
                    val empty = state.emptyState ?: HomeEmptyState(HomeEmptyState.Kind.Unavailable)
                    val address = server?.server?.baseUrl?.takeIf { user?.isAdmin == true && empty.offersSetup }
                    val focus = remember { FocusRequester() }
                    EmptyState(empty.title, empty.message(user?.isAdmin == true) + (address?.let { "\n\n$it" } ?: "")) {
                        TvButton("Try again", vm::retry, Modifier.focusRequester(focus))
                    }
                    InitialFocus(focus)
                } else {
                    if (home.arranged) {
                        ArrangedHomeContent(
                            home = home,
                            library = services.library,
                            memory = memory,
                            actions = TvRowActions(onPlay, onOpenShow, onOpenMovie, onOpenEpisode, rememberNotMatchedNotice(), vm::toggleMovieWatched, { id -> onNavigate(TvRoutes.MediaList(id)) }, vm::hideFromContinue.takeIf { state.canHideContinue }),
                            liveChannels = liveChannels,
                            onWatchLive = onWatchLive,
                            liveListings = liveListings,
                            onLiveGuide = { onNavigate(RailSection.LiveTV.route) },
                            onEditRows = { onNavigate(TvRoutes.RowSettings(RowScreens.HOME)) },
                            onOpenLibrary = { type -> onNavigate(if (type == LibraryType.Tv) RailSection.Shows.route else RailSection.Movies.route) },
                            elsewhere = media.watchmy.client.tv.rows.ElsewhereEnd(state.stillAsking, state.notAnswered, vm::retryElsewhere)
                                .takeIf { state.stillAsking.isNotEmpty() || state.notAnswered.isNotEmpty() },
                            onFirstScreen = { drawnShape = it },
                        )
                    } else HomeContent(
                        home = home,
                        library = services.library,
                        memory = memory,
                        onPlay = onPlay,
                        onOpenShow = onOpenShow,
                        onOpenMovie = onOpenMovie,
                        onOpenEpisode = onOpenEpisode,
                        onToggleWatched = vm::toggleMovieWatched,
                        liveChannels = liveChannels,
                        onWatchLive = onWatchLive,
                        liveListings = liveListings,
                        onLiveGuide = { onNavigate(RailSection.LiveTV.route) },
                    )
                    if (!home.arranged) SideEffect { drawnShape = HomeShape.Fixed }
                    if (!home.arranged) LaunchedEffect(Unit) {
                        withFrameNanos { }
                        memory.restore(fallback = home.firstFocusKey() ?: liveChannels.firstOrNull { it.available }?.let { "live:${it.id}" })
                    }
                }
            }
        }
        // The time, so "ends 8:41 PM" has something to be read against.
        TvClock()
        Notice(state.message, vm::messageShown)
    }
}

/**
 * Whether Home has nothing to draw, and shows its empty state: rows-first
 * Home, which draws no hero, when no row is drawn, whatever the hero; the
 * fixed Home of older servers when it has nothing at all.
 */
internal fun HomeData.nothingToDraw(liveChannels: List<LiveChannel>): Boolean =
    if (arranged) rows.orEmpty().drawn(live = liveChannels.any { it.available }, offers = false).isEmpty() else isEmpty() && liveChannels.isEmpty()

private fun HomeData.isEmpty() =
    hero == null && continueWatching.isEmpty() && recentlyAddedShows.isEmpty() && recentlyAired.isEmpty() && recentlyAddedMovies.isEmpty() && recentlyReleased.isEmpty() &&
        rows.orEmpty().none { it.style != RowStyle.Live && it.hasContent && it.tonight?.state != TonightState.Offer }

/** Arranged Home's first focus: the first card of the first row drawn (Continue watching's, when anything is in progress). */
internal fun HomeData.arrangedFirstFocusKey(liveChannels: List<LiveChannel>): String? {
    val first = rows.orEmpty().drawn(live = liveChannels.any { it.available }, offers = false).firstOrNull() ?: return null
    if (first.style == RowStyle.Live) return liveChannels.firstOrNull { it.available }?.let { "live:${it.id}" }
    return first.cardKey()
}

private fun HomeData.firstFocusKey(): String? = when {
    fixedLead() != null -> fixedLead()!!.key
    continueWatching.isNotEmpty() -> "cw:${continueWatching.first().fileId}"
    recentlyAddedShows.isNotEmpty() -> "shows:${recentlyAddedShows.first().id}"
    recentlyAired.isNotEmpty() -> "aired:${recentlyAired.first().episodeId}"
    recentlyAddedMovies.isNotEmpty() -> "movies:${recentlyAddedMovies.first().id}"
    else -> recentlyReleased.firstOrNull()?.let { "released:${it.id}" }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun HomeContent(
    home: HomeData,
    library: LibraryRepository,
    memory: FocusMemory,
    onPlay: (PlayRequest) -> Unit,
    onOpenShow: (Long) -> Unit,
    onOpenMovie: (Long) -> Unit,
    onOpenEpisode: (Long, Int, Long) -> Unit,
    onToggleWatched: (BrowseItem) -> Unit,
    liveChannels: List<LiveChannel>,
    onWatchLive: (LiveChannel) -> Unit,
    liveListings: Boolean,
    onLiveGuide: () -> Unit,
) {
    val density = LocalDensity.current
    val notMatched = rememberNotMatchedNotice()
    // A focused card's top lands at 124: its row heading sits at 72, as in the scrolled mockup.
    val spec = remember(density) { PivotSpec(with(density) { 124.dp.toPx() }) }
    CompositionLocalProvider(LocalBringIntoViewSpec provides spec) {
        LazyColumn(
            Modifier.fillMaxSize().testTag(TestTags.HOME),
            state = rememberLazyListState(),
            contentPadding = PaddingValues(bottom = 0.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // The lead: what the person was watching, else the server's pick.
            val lead = home.fixedLead()
            when (lead) {
                is HomeLead.Pick -> {
                    val hero = lead.hero
                    // An episode's season comes from its Recently aired card; without one the hero goes to the show.
                    val episode = hero.episodeId?.takeIf { hero.kind == Hero.Kind.Episode }?.let { id -> home.recentlyAired.firstOrNull { it.episodeId == id } }
                    val openEpisode = episode?.let { e -> { onOpenEpisode(e.showId, e.season, e.episodeId) } }
                    item("hero", contentType = "hero") { HeroSection(hero, home, library, memory, onPlay, onOpenShow, onOpenMovie, openEpisode) }
                }
                is HomeLead.Resume -> item("hero", contentType = "hero") {
                    val actions = remember(onPlay, onOpenShow, onOpenMovie, onOpenEpisode) { TvRowActions(onPlay, onOpenShow, onOpenMovie, onOpenEpisode, notMatched, onToggleWatched, {}) }
                    FixedResumeLead(lead, home, library, memory, actions)
                }
                null -> item("top", contentType = "top") { Box(Modifier.height(72.dp)) }
            }
            // The lead's title leaves the row, which keeps the rest.
            val continuing = if (lead is HomeLead.Resume) home.continueWatching.drop(1) else home.continueWatching

            if (continuing.isNotEmpty()) {
                // The rows are all a heading over a CardRow, so one row's composition can be reused for another.
                item("cw", contentType = "row") {
                    Column {
                        SectionHeader("Continue watching")
                        CardRow {
                            items(continuing, key = { it.fileId }) { c ->
                                MediaCard(
                                    title = c.title,
                                    subtitle = c.remainingLine,
                                    imageUrl = library.imageUrl(c.stillPath ?: c.backdropPath, ImageSize.W780),
                                    artWidth = WideCardWidth,
                                    artHeight = WideCardHeight,
                                    onClick = { onPlay(c.playRequest()) },
                                    onLongClick = { c.open(onOpenShow, onOpenMovie) },
                                    modifier = Modifier.focusMemory(memory, "cw:${c.fileId}"),
                                ) {
                                    if (!c.next) ArtProgress(c.progress)
                                }
                            }
                        }
                    }
                }
            }

            if (liveChannels.any { it.available }) {
                item("live", contentType = "row") { LiveRow(liveChannels, liveListings, memory, onWatchLive, onLiveGuide) }
            }

            if (home.recentlyAddedShows.isNotEmpty()) {
                item("shows", contentType = "row") {
                    Column {
                        SectionHeader("Recently added", small = "TV Shows")
                        CardRow {
                            items(home.recentlyAddedShows, key = { it.id }) { s ->
                                PosterCard(s, library, onClick = { s.open(onOpenShow, onOpenMovie, onPlay, notMatched, onOpenEpisode) }, modifier = Modifier.focusMemory(memory, "shows:${s.id}"))
                            }
                        }
                    }
                }
            }

            if (home.recentlyAired.isNotEmpty()) {
                item("aired", contentType = "row") {
                    Column {
                        SectionHeader("Recently aired", small = "Episodes")
                        CardRow {
                            items(home.recentlyAired, key = { it.episodeId }) { e ->
                                MediaCard(
                                    title = e.showTitle,
                                    subtitle = e.airedLine(),
                                    imageUrl = library.imageUrl(e.stillPath ?: e.showBackdropPath, ImageSize.W780),
                                    artWidth = WideCardWidth,
                                    artHeight = WideCardHeight,
                                    seed = e.showTitle,
                                    // Select opens the episode on its show, focused on Play; holding it plays at once.
                                    onClick = { onOpenEpisode(e.showId, e.season, e.episodeId) },
                                    onLongClick = remember(e, onPlay, onOpenEpisode) { AtOnce { e.playRequest()?.let(onPlay) ?: onOpenEpisode(e.showId, e.season, e.episodeId) } },
                                    modifier = Modifier.focusMemory(memory, "aired:${e.episodeId}"),
                                ) {
                                    if (!e.hasFile) ArtBadge("Not in library", Modifier.align(Alignment.TopEnd).padding(10.dp), BadgeStyle.Warn)
                                    ArtBadge(e.codeBadge, Modifier.align(Alignment.BottomStart).padding(10.dp))
                                    ArtWatched(e.watched)
                                }
                            }
                        }
                    }
                }
            }

            if (home.recentlyAddedMovies.isNotEmpty()) {
                item("movies", contentType = "row") {
                    Column {
                        SectionHeader("Recently added", small = "Movies")
                        CardRow {
                            items(home.recentlyAddedMovies, key = { it.id }) { m ->
                                PosterCard(
                                    m,
                                    library,
                                    onClick = { m.open(onOpenShow, onOpenMovie, onPlay, notMatched) },
                                    onLongClick = holdFor(m, onToggleWatched),
                                    modifier = Modifier.focusMemory(memory, "movies:${m.id}"),
                                )
                            }
                        }
                    }
                }
            }

            if (home.recentlyReleased.isNotEmpty()) {
                item("released", contentType = "row") {
                    Column {
                        SectionHeader("Recently released", small = "Movies")
                        CardRow {
                            items(home.recentlyReleased, key = { it.id }) { m ->
                                MediaCard(
                                    title = m.title,
                                    subtitle = null,
                                    imageUrl = library.imageUrl(m.backdropPath, ImageSize.W780),
                                    artWidth = WideCardWidth,
                                    artHeight = WideCardHeight,
                                    onClick = { onOpenMovie(m.id) },
                                    onLongClick = holdFor(m, onToggleWatched),
                                    modifier = Modifier.focusMemory(memory, "released:${m.id}"),
                                ) {
                                    formatDate(m.releaseDate)?.let { ArtBadge(it, Modifier.align(Alignment.BottomStart).padding(10.dp)) }
                                    ArtWatched(m.watched)
                                }
                            }
                        }
                    }
                }
            }

            item("totals", contentType = "totals") {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .padding(start = ContentStart, end = 58.dp, top = 8.dp)
                        .height(40.dp)
                        .drawBehind { drawLine(WmmColors.Line, Offset(0f, 0f), Offset(size.width, 0f), 1.dp.toPx()) },
                    contentAlignment = Alignment.CenterStart,
                ) {
                    Text(home.totalsLine(), style = inter(22.sp), color = WmmColors.TextFaint)
                }
            }
        }
    }
}

/**
 * Live TV's row: On now with listings, else Watch a channel. Arranged Home
 * passes [place], [onFocusItem], [canFocus], [headingGap] and [cardsLift], as
 * [TvArrangedRow] takes them. It polls the channels while composed
 * ([polls]); arranged Home polls only while the row is the focused one.
 */
@Composable
internal fun LiveRow(
    liveChannels: List<LiveChannel>,
    liveListings: Boolean,
    memory: FocusMemory,
    onWatchLive: (LiveChannel) -> Unit,
    onLiveGuide: () -> Unit,
    modifier: Modifier = Modifier,
    place: String? = null,
    onFocusItem: OnFocusItem? = null,
    polls: Boolean = true,
    canFocus: (() -> Boolean)? = null,
    headingGap: Dp = 10.dp,
    cardsLift: () -> Dp = NoLift,
) {
    if (polls) ShowsLiveChannels()
    val available = liveChannels.filter { it.available }
    val hold = rememberOnNowHold(onLiveGuide)
    val title = if (liveListings) ON_NOW else LIVE_TV
    // Named with its place for TalkBack, as Home's other rows are ([TvArrangedRow]'s place).
    val heading = if (place != null) Modifier.semantics(mergeDescendants = true) { heading() } else Modifier
    val named = if (place != null) Modifier.semantics { contentDescription = "$title, $place" } else Modifier
    if (liveListings) {
        val now = rememberLiveNow()
        val format = rememberLiveClockFormat()
        Column(modifier) {
            SectionHeader(ON_NOW, small = "$LIVE_TV · ${format.time(now)}", bottom = headingGap, modifier = heading)
            CardRow(named.lifted(cardsLift)) {
                itemsIndexed(available, key = { _, it -> it.id }) { i, channel ->
                    TvOnNowCard(channel, now, { onWatchLive(channel) }, Modifier.width(WideCardWidth).rowCard(memory, "live:${channel.id}", i, onFocusItem, canFocus), onLongClick = { hold(channel, now) })
                }
                item("guide") {
                    FocusableBox(onClick = onLiveGuide, modifier = Modifier.width(WideCardWidth).height(WideCardHeight).rowCard(memory, "live:guide", available.size, onFocusItem, canFocus), cornerRadius = 14.dp, focusedScale = FocusGrowth.CARD) { focused ->
                        Box(Modifier.fillMaxSize().background(if (focused) TvPalette.Lift else WmmColors.Surface2, RoundedCornerShape(14.dp)), contentAlignment = Alignment.Center) {
                            Text("Full guide", style = inter(22.sp, FontWeight.SemiBold), color = WmmColors.Text)
                        }
                    }
                }
            }
        }
    } else {
        Column(modifier) {
            SectionHeader(LIVE_TV, small = "Watch a channel", bottom = headingGap, modifier = heading)
            CardRow(named.lifted(cardsLift)) {
                itemsIndexed(available, key = { _, it -> it.id }) { i, channel ->
                    // Without listings there is nothing to record and no guide: a hold does nothing, rather than watch.
                    LiveChannelCard(channel, { onWatchLive(channel) }, Modifier.width(258.dp).rowCard(memory, "live:${channel.id}", i, onFocusItem, canFocus), onLongClick = {})
                }
            }
        }
    }
}

/**
 * What Hold OK does on an On now card: a menu with Record (Stop recording
 * while it records), where the server records, and See the guide. Without
 * the session's card menu (a screen on its own in a test), the guide.
 */
@Composable
private fun rememberOnNowHold(onLiveGuide: () -> Unit): (LiveChannel, Long) -> Unit {
    val menu = LocalCardMenu.current
    val recorder = rememberTvRecordingActions()
    val recording by recorder.state.collectAsStateWithLifecycle()
    recording.clash?.let { TvRecordingClash(it, recorder) }
    val canRecord = recording.canRecord
    val guide by rememberUpdatedState(onLiveGuide)
    return remember(menu, recorder, canRecord) {
        { channel, now ->
            val on = channel.onAt(now)
            val mark = on?.recording?.takeIf { it.active }
            val record = when {
                on == null || !canRecord -> null
                mark != null -> if (mark.canCancel) CardMenuEntry("Stop recording", WmmIcons.Stop) { recorder.cancel(mark.id) } else null
                else -> CardMenuEntry("Record", WmmIcons.Record) { recorder.record(on) }
            }
            val entries = listOfNotNull(record, CardMenuEntry("See the guide", WmmIcons.Guide) { guide() })
            if (menu == null) guide() else menu.open = CardMenu(on?.title ?: channel.name, "${channel.number} ${channel.name}", entries)
        }
    }
}

private fun ContinueItem.open(onOpenShow: (Long) -> Unit, onOpenMovie: (Long) -> Unit) {
    when {
        showId != null -> onOpenShow(showId!!)
        movieId != null -> onOpenMovie(movieId!!)
    }
}

/** A poster as in Recently added, with a show's count of episodes left and its bar, or a movie's tick and bar ([TitleMarks]). */
@Composable
private fun PosterCard(
    item: BrowseItem,
    library: LibraryRepository,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    onLongClick: (() -> Unit)? = null,
) {
    MediaCard(
        title = item.title,
        subtitle = item.subtitle,
        imageUrl = library.imageUrl(item.posterPath, ImageSize.W342),
        artWidth = PosterWidth,
        artHeight = PosterHeight,
        onClick = onClick,
        onLongClick = onLongClick,
        modifier = modifier,
    ) {
        TitleMarks(item, tickSize = 24.dp)
    }
}
