package media.watchmy.client.tv.home

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.cardKey
import media.watchmy.client.model.drawn
import media.watchmy.client.model.headingLine
import media.watchmy.client.model.mergedAcrossServers
import media.watchmy.client.model.seeAllType
import media.watchmy.client.model.totalsLine
import media.watchmy.client.tv.components.ContentEnd
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.KeyHint
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.stopBringIntoView
import media.watchmy.client.tv.rows.ElsewhereEnd
import media.watchmy.client.tv.rows.OnFocusItem
import media.watchmy.client.tv.rows.TvArrangedRow
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.tv.rows.tvHomeSeeAll
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.ShowsLiveChannels
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.rememberLiveNow
import media.watchmy.client.ui.onBack

/**
 * Home in the person's rows, from the first screen. It opens on their first
 * row (Continue watching when anything is in progress), with focus on its
 * first card. The focused card's picture fills the screen behind the words
 * about it at the top ([HomeFocusPanel]), which follow focus along the row;
 * on Continue watching and On now, where OK plays, a keys line says what OK
 * and Hold OK do. Under the focused row, the next row's name and the top of
 * its cards show; nothing there takes focus. A focused row always ends at
 * one height ([FocusedRowEnd]), so that slice stays put whether the row is
 * posters or wide cards. Under the last row, "That's everything on Home"
 * names the end, which ▼ goes to: Edit rows, Back to the top and the totals.
 *
 * ▼ brings the next row up into the focused row's place and ▲ the one
 * before back, sliding the rows in about 300 ms (not at all with the
 * system's animations off); a held key's repeats are swallowed. Each row
 * comes back to the card it had. Back goes to the first row's first card
 * from anywhere else on Home, and from there leaves as Back does elsewhere.
 * A row with somewhere to go ends in See all: a list's page, or its
 * library's grid sorted the row's way ([onOpenLibrary]).
 *
 * Focus moves first and the rows follow it: ▼ puts focus on the next row's
 * card at once and the rows slide after, so a key pressed during the slide
 * acts on the row arriving. The rows either side of the focused one are
 * composed for that, and take focus only once they are the focused row.
 */
@Composable
internal fun ArrangedHomeContent(
    home: HomeData,
    library: LibraryRepository,
    memory: FocusMemory,
    actions: TvRowActions,
    liveChannels: List<LiveChannel>,
    onWatchLive: (LiveChannel) -> Unit,
    liveListings: Boolean,
    onLiveGuide: () -> Unit,
    onEditRows: () -> Unit,
    onOpenLibrary: (LibraryType) -> Unit = {},
    /** Every merged row's end while another server is out or didn't answer. */
    elsewhere: ElsewhereEnd? = null,
    /** Hears the shape of Home's first screen as it draws, for the skeleton the next load shows. */
    onFirstScreen: (HomeShape) -> Unit = {},
) {
    val live = liveChannels.any { it.available }
    val requests = LocalAppServices.current.browseRequests
    val rows = remember(home, live) { home.rows.orEmpty().drawn(live) }
    val pages = remember(rows) { homePages(rows) }
    val tops = remember(pages) { trackTops(pages) }
    val rowPages = remember(pages) { pages.withIndex().mapNotNull { (i, page) -> (page as? HomePage.Row)?.let { i to it } } }
    val available = remember(liveChannels) { liveChannels.filter { it.available } }
    val firstShape = if (rows.firstOrNull()?.style == RowStyle.Poster) HomeShape.Posters else HomeShape.Rows
    val reportShape by rememberUpdatedState(onFirstScreen)
    LaunchedEffect(firstShape) { reportShape(firstShape) }

    // The page showing, by key, and its place, for when its row has gone and the next one has moved up into it.
    // Saved with the screen: coming back from a title, Home is on the row it left.
    var shownKey by rememberSaveable { mutableStateOf<String?>(null) }
    var shownIndex by rememberSaveable { mutableIntStateOf(0) }
    val pagesNow = rememberUpdatedState(pages)
    // Read as focus moves (a row's cards ask it whether they may take focus) as well as here.
    val shown = remember { derivedStateOf { homePageAt(pagesNow.value.map(HomePage::key), shownKey, shownIndex) } }
    val current = shown.value
    // The card each row last had focus on (row id to card key), and its place in the row for the words above.
    // Saved with the screen: after Back from a title, ▲ into a row left scrolled sideways finds its card again.
    val lastFocus = rememberSaveable(saver = RowFocusSaver) { mutableStateMapOf<String, String>() }
    val focusedAt = rememberSaveable(saver = RowIndexSaver) { mutableStateMapOf<String, Int>() }
    // Each row's sideways position, kept while it is off screen, so a row comes back as it was left.
    val listStates = rememberSaveable(saver = ListStatesSaver) { HashMap<String, LazyListState>() }
    fun listState(id: String): LazyListState = listStates.getOrPut(id) { LazyListState() }
    // A page asked for that couldn't take focus yet: it isn't composed until the frame after.
    var pending by remember { mutableStateOf<PendingFocus?>(null) }
    // The page that holds focus. Its cards may take focus until focus has left it, as well as the page showing's: a
    // focused card that may no longer take focus loses it at once, and the window's own focus then lands on the first
    // card of the page showing (the row scrolled back to its start under the card asked for).
    var holder by remember { mutableStateOf<String?>(null) }
    fun mayFocus(key: String): Boolean = holder == key || pagesNow.value.getOrNull(shown.value)?.key == key

    fun firstKey(row: ScreenRow): String? = if (row.style == RowStyle.Live) available.firstOrNull()?.let { "live:${it.id}" } else row.cardKey()
    fun focus(key: String?): Boolean = key != null && runCatching { memory.requester(key).requestFocus() }.getOrDefault(false)

    /** Puts focus on [page]: the card its row last had, else the row's first; false while it isn't composed. */
    fun focusPage(page: HomePage): Boolean = when (page) {
        is HomePage.Row -> focus(lastFocus[page.row.id]) || focus(firstKey(page.row))
        HomePage.End -> focus(END_EDIT)
    }

    /** Goes to [target]: it becomes the page showing, so its cards may take focus, and then takes it. */
    fun goTo(target: Int) {
        val page = pagesNow.value.getOrNull(target) ?: return
        shownKey = page.key
        shownIndex = target
        if (!focusPage(page)) pending = PendingFocus(page.key, (pending?.ask ?: 0) + 1)
    }

    /** Back's way home: the first row, at its start, on its first card. */
    fun toFirstCard() {
        val first = pagesNow.value.firstOrNull() ?: return
        first.row?.let { row ->
            lastFocus.remove(row.id)
            focusedAt[row.id] = 0
            listState(row.id).requestScrollToItem(0)
        }
        goTo(0)
    }

    LaunchedEffect(pending) {
        val want = pending ?: return@LaunchedEffect
        repeat(FOCUS_FRAMES) {
            withFrameNanos { }
            val page = pagesNow.value.firstOrNull { it.key == want.key } ?: return@LaunchedEffect
            if (focusPage(page)) return@LaunchedEffect
        }
    }

    LaunchedEffect(Unit) {
        // The card focus had when Home was left, else the first row's first card; a frame later if the row
        // composes its cards a frame after Home.
        val fallback = home.arrangedFirstFocusKey(liveChannels)
        repeat(2) {
            withFrameNanos { }
            if (memory.restore(fallback)) return@LaunchedEffect
        }
        goTo(shown.value)
    }

    // The row showing has gone (Remove on Continue watching's last title, or a row emptied by a reload): the row now
    // in its place takes focus, once it is composed.
    val currentKey = pages[current].key
    LaunchedEffect(currentKey, current) {
        if (shownKey != null && shownKey != currentKey) goTo(current) else shownIndex = current
    }

    // Back from anywhere but the first row's first card goes there first, also while the rows are still sliding.
    val awayFromFirst by remember {
        derivedStateOf { shown.value > 0 || pagesNow.value.firstOrNull()?.row?.let { (focusedAt[it.id] ?: 0) > 0 } == true }
    }

    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    val liveRepository = LocalAppServices.current.live

    // The track: every page's block, one after another, moved so the focused row ends at FocusedRowEnd.
    val target = trackShift(pages, tops, current).value
    val shift = remember { Animatable(target) }
    var settled by remember { mutableIntStateOf(current) }
    LaunchedEffect(target) {
        shift.animateTo(target, tween(SLIDE_MS, easing = FastOutSlowInEasing))
        settled = current
    }
    val atEnd = pages[current] == HomePage.End
    val endShown by animateFloatAsState(if (atEnd) 1f else 0f, tween(SLIDE_MS), label = "homeEnd")
    // The rows composed: the focused one and those either side, and while sliding, the ones it is sliding from.
    val window = (minOf(current, settled) - 1).coerceAtLeast(0)..(maxOf(current, settled) + 1).coerceAtMost(pages.lastIndex)

    Box(
        Modifier
            .fillMaxSize()
            .clipToBounds()
            .testTag(TestTags.HOME)
            .onBack(enabled = awayFromFirst) { toFirstCard() }
            // Moving between rows is this screen's to do, never a scroll to bring a card into view.
            .stopBringIntoView()
            // A focus target between the rows and the screen's own: without it, the focus properties above Home (the
            // screen's focusRestorer) were read as the rows' own, and replaced the onExit that stops a run of ◀ at a
            // row's first card.
            .focusGroup(),
    ) {
        val row = pages[current].row ?: pages.getOrNull(current - 1)?.row
        val index = row?.let { focusedAt[it.id] } ?: 0
        val focus = row?.let { r -> remember(r, index, available, now) { r.homeFocusAt(index, available, now, format, home.seeAllType(r)) } }
        // The picture, the rows and the words make way for the end, which fades in over them.
        Box(Modifier.fillMaxSize().graphicsLayer { alpha = 1f - endShown }) {
            RowBackdrop(focus?.pictureUrl(library, liveRepository, ImageSize.W1280), focus?.seed ?: row?.title.orEmpty())
            if (row != null) PrefetchNeighbours(row, index, available, library, liveRepository, now, format)
            // A keyed group for every row, drawn only within the window, so a row is moved, never made again, when the
            // window moves on or a row above it goes: made again, it dropped the focus its card had. Keep the key first
            // in the loop's body: with a `continue` before it, the rows were matched by place, not key, and made again.
            for ((i, page) in rowPages) {
                key(page.key) {
                    if (i in window) {
                        val top = tops[i]
                        val height = page.blockHeight()
                        val role = when {
                            i == current -> BlockRole.Focused
                            i == current + 1 -> BlockRole.Next
                            else -> BlockRole.Away
                        }
                        Box(
                            Modifier
                                .offset { IntOffset(0, (top.value + shift.value).dp.roundToPx()) }
                                .fillMaxWidth()
                                // Whole while it ends where the focused row does or lower; gone under the words once it has moved up a row.
                                .graphicsLayer { alpha = rowAlpha(top.value + shift.value + height.value, FADED_AT, FocusedRowEnd.value) }
                                .then(
                                    when (role) {
                                        BlockRole.Focused -> Modifier
                                        // The slice reads as the next row's name; its cards are a picture of what is below.
                                        BlockRole.Next -> Modifier.clearAndSetSemantics { contentDescription = "Next row: " + page.row.headingLine(liveListings) }
                                        BlockRole.Away -> Modifier.clearAndSetSemantics { }
                                    },
                                )
                                .onFocusChanged {
                                    if (it.hasFocus) {
                                        holder = page.key
                                        shownKey = page.key
                                        shownIndex = i
                                    }
                                },
                        ) {
                            HomeRow(
                                page.row, i, rows.size, home, library, memory, actions, requests, liveChannels, liveListings, onWatchLive, onLiveGuide, onOpenLibrary, elsewhere,
                                polls = i == current,
                                listState = listState(page.row.id),
                                canFocus = remember(page.key) { { mayFocus(page.key) } },
                                onFocusItem = remember(page.row.id) {
                                    { at, card ->
                                        lastFocus[page.row.id] = card
                                        focusedAt[page.row.id] = at
                                    }
                                },
                                modifier = Modifier.pageKeys(up = { goTo(i - 1) }, down = { goTo(i + 1) }),
                            )
                        }
                    }
                }
            }
            // Under the last row, where the next row's name would be: what follows it.
            val last = pages.lastIndex - 1
            if (last >= 0 && last in window) {
                val top = tops[last] + pages[last].blockHeight() + RowGap
                // While the end shows, it says this itself.
                EndLine(Modifier.offset { IntOffset(0, (top.value + shift.value).dp.roundToPx()) }.then(if (atEnd) Modifier.clearAndSetSemantics { } else Modifier))
            }
            if (focus != null) {
                val keys = remember(focus, row, index) { keysFor(row, index, available, actions.onHideContinue != null) }
                HomeFocusPanel(focus, Modifier.padding(start = ContentStart, top = WordsTop).width(1000.dp), keys)
            }
        }
        if (pages.lastIndex in window) {
            EndScreen(
                home,
                memory,
                canFocus = { mayFocus(HomePage.End.key) },
                onEditRows = onEditRows,
                onTop = ::toFirstCard,
                modifier = Modifier
                    .graphicsLayer { alpha = endShown }
                    .then(if (atEnd) Modifier else Modifier.clearAndSetSemantics { })
                    .onFocusChanged {
                        if (it.hasFocus) {
                            holder = HomePage.End.key
                            shownKey = HomePage.End.key
                            shownIndex = pages.lastIndex
                        }
                    }
                    .pageKeys(up = { goTo(pages.lastIndex - 1) }, down = {}),
            )
        }
    }
}

/** A row on Home's track: Live TV's channels, or a row of titles; named with its [index] for TalkBack. */
@Composable
private fun HomeRow(
    row: ScreenRow,
    index: Int,
    count: Int,
    home: HomeData,
    library: LibraryRepository,
    memory: FocusMemory,
    actions: TvRowActions,
    requests: media.watchmy.client.model.BrowseRequests,
    liveChannels: List<LiveChannel>,
    liveListings: Boolean,
    onWatchLive: (LiveChannel) -> Unit,
    onLiveGuide: () -> Unit,
    onOpenLibrary: (LibraryType) -> Unit,
    elsewhere: ElsewhereEnd?,
    polls: Boolean,
    listState: LazyListState,
    canFocus: () -> Boolean,
    onFocusItem: OnFocusItem,
    modifier: Modifier = Modifier,
) {
    val place = "row ${index + 1} of $count"
    if (row.style == RowStyle.Live) {
        // Its channels are asked again every half minute while it is the focused row, not from the row above or below.
        if (polls) ShowsLiveChannels()
        LiveRow(liveChannels, liveListings, memory, onWatchLive, onLiveGuide, modifier, place, onFocusItem, polls = false, canFocus = canFocus, headingGap = 0.dp)
    } else {
        // Kept across focus moves, which redraw the words above, so the card's click stays the same one.
        val seeAll = remember(row, home, actions, onOpenLibrary) { tvHomeSeeAll(row, home, requests, actions, onOpenLibrary) }
        TvArrangedRow(
            row, library, memory, actions, modifier, onFocusItem,
            seeAll = seeAll,
            posterLines = false,
            elsewhere = elsewhere?.takeIf { row.mergedAcrossServers },
            place = place,
            newOnEpisodes = false,
            headingGap = 0.dp,
            listState = listState,
            canFocus = canFocus,
        )
    }
}

/** The keys line for the card at [index] of [row]: on Continue watching and on a channel on now, where OK plays. */
private fun keysFor(row: ScreenRow, index: Int, channels: List<LiveChannel>, canRemove: Boolean): List<KeyHint> = when (row.style) {
    RowStyle.Continue -> row.continueItems.getOrNull(index)?.let { continueKeys(it, canRemove) }.orEmpty()
    RowStyle.Live -> if (index < channels.size) LiveKeys else emptyList()
    else -> emptyList()
}

/** Under the last row, in the next row's place: the end's name, and its two buttons by name. */
@Composable
private fun EndLine(modifier: Modifier = Modifier) {
    Row(
        modifier.padding(start = ContentStart, end = ContentEnd).semantics(mergeDescendants = true) { },
        horizontalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        Text(END_TITLE, style = TvType.CardTitle, color = WmmColors.Text, modifier = Modifier.alignByBaseline(), maxLines = 1)
        Text("Edit rows · Back to the top", style = TvType.Second, color = TvPalette.Muted, modifier = Modifier.alignByBaseline(), maxLines = 1)
    }
}

/** The end of Home: what it is, the totals, then Edit rows and Back to the top. */
@Composable
private fun EndScreen(
    home: HomeData,
    memory: FocusMemory,
    canFocus: () -> Boolean,
    onEditRows: () -> Unit,
    onTop: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(modifier.fillMaxSize()) {
        Column(Modifier.padding(start = ContentStart, top = 304.dp).width(1100.dp)) {
            Text(END_TITLE, style = TvType.Title, color = WmmColors.Text)
            Text(home.totalsLine(), style = TvType.Body, color = WmmColors.TextSoft, modifier = Modifier.padding(top = 16.dp).widthIn(max = 1000.dp))
            Row(Modifier.padding(top = 44.dp), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                val focusable = Modifier.focusProperties { this.canFocus = canFocus() }
                TvButton("Edit rows", onEditRows, focusable.focusMemory(memory, END_EDIT), style = TvButtonStyle.Primary, icon = WmmIcons.Edit, growFrom = TransformOrigin(0f, 0.5f))
                TvButton("Back to the top", onTop, focusable.focusMemory(memory, "end:top"))
            }
        }
    }
}

private enum class BlockRole { Focused, Next, Away }

/** A page asked for before it was composed; [ask] tells one such request from the next. */
private data class PendingFocus(val key: String, val ask: Int)

internal const val END_TITLE = "That's everything on Home"

/** The end's Edit rows, where focus lands on it. */
internal const val END_EDIT = "end:edit"

/** How long the rows take to slide one row. */
private const val SLIDE_MS = 300

/** Where a row moving up has gone entirely, by where its block ends: under the words. */
private const val FADED_AT = 512f

/** Frames a page asked for is given to compose its cards before focus gives up on it. */
private const val FOCUS_FRAMES = 10

/** Saves each row's last focused card (row id to card key) with the screen. */
private val RowFocusSaver = listSaver<SnapshotStateMap<String, String>, String>(
    save = { map -> map.flatMap { (row, card) -> listOf(row, card) } },
    restore = { saved -> mutableStateMapOf<String, String>().apply { saved.chunked(2).forEach { (row, card) -> put(row, card) } } },
)

/** Saves each row's focused place (row id to index) with the screen. */
private val RowIndexSaver = listSaver<SnapshotStateMap<String, Int>, Any>(
    save = { map -> map.flatMap { (row, at) -> listOf(row, at) } },
    restore = { saved -> mutableStateMapOf<String, Int>().apply { saved.chunked(2).forEach { (row, at) -> put(row as String, at as Int) } } },
)

/** Saves each row's sideways position (first item and its offset) with the screen. */
private val ListStatesSaver = listSaver<HashMap<String, LazyListState>, Any>(
    save = { map -> map.flatMap { (row, state) -> listOf(row, state.firstVisibleItemIndex, state.firstVisibleItemScrollOffset) } },
    restore = { saved ->
        HashMap<String, LazyListState>().apply { saved.chunked(3).forEach { (row, at, offset) -> put(row as String, LazyListState(at as Int, offset as Int)) } }
    },
)
