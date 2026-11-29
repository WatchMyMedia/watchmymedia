package media.watchmy.client.tv.home

import media.watchmy.client.model.mergedAcrossServers
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.pager.VerticalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.snapshots.SnapshotStateMap
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.unit.Dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.collectLatest
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.LiveChannel
import media.watchmy.client.model.MoreToWatch
import media.watchmy.client.model.MoreToWatchPick
import media.watchmy.client.model.moreToWatch
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.headingLine
import media.watchmy.client.model.pictureUrl
import media.watchmy.client.model.drawn
import media.watchmy.client.model.seeAllType
import media.watchmy.client.tv.components.ContentEnd
import media.watchmy.client.tv.components.SafeY
import media.watchmy.client.tv.components.TvButtonStyle
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.rows.OnFocusItem
import media.watchmy.client.tv.rows.TvArrangedRow
import media.watchmy.client.tv.rows.TvRowActions
import media.watchmy.client.model.cardKey
import media.watchmy.client.tv.rows.tvHomeSeeAll
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.totalsLine
import media.watchmy.client.tv.components.ContentStart
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.TvButton
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.tv.components.stopBringIntoView
import media.watchmy.client.ui.LocalAppServices
import media.watchmy.client.ui.ShowsLiveChannels
import media.watchmy.client.ui.TestTags
import media.watchmy.client.ui.open
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.rememberLiveNow
import media.watchmy.client.ui.components.rememberLiveClockFormat
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.onBack

/**
 * Home in the person's order as screens. The first is the lead ([HomeLead]):
 * a large card to resume what the person was watching, with how long is
 * left and when it ends, or the server's pick when nothing is in progress;
 * focus starts on its Resume (or Play). Under it, More to watch: a card from
 * each row ([moreToWatch]), which ▼ from the lead's buttons goes into, on
 * the card it had; ▲ from there goes back to the button used last, ▼ to the
 * first row's screen, and Back to Resume before Back leaves. Then one row a screen: the focused
 * card's picture fills the screen, with its title, how long is left and when
 * it ends, and two lines about it above the row; the next row's name sits
 * along the foot. The last screen is Edit rows and the totals. ▼ at a row
 * pages down and ▲ pages up (the D-pad pages, never a fling); each row comes
 * back to the card it had focus on; Back from a later screen goes to the
 * first one first.
 * Live TV sits in its place. A row with somewhere to go ends in See all: a
 * list's page, or its library's grid sorted the row's way ([onOpenLibrary]).
 *
 * Focus moves first and the pager follows it: ▼ puts focus on the next
 * row's card at once and the screen slides after, so a key pressed during
 * the slide acts on the row arriving, and the page showing is always the
 * one that holds focus.
 */
@OptIn(ExperimentalFoundationApi::class)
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
    /** Every merged row's end while another server is out or didn't answer: each row is a screen of its own, so each ends with it. */
    elsewhere: media.watchmy.client.tv.rows.ElsewhereEnd? = null,
    /** Hears the shape of Home's first screen as it draws, for the skeleton the next load shows. */
    onFirstScreen: (HomeShape) -> Unit = {},
) {
    val live = liveChannels.any { it.available }
    val requests = LocalAppServices.current.browseRequests
    // The lead leaves Continue watching, which keeps the rest.
    val (lead, rows) = remember(home, live) { homeLead(home.hero, home.rows.orEmpty().drawn(live)) }
    // More to watch, from every row Home has, in the person's order (the lead's title is passed over in its own row).
    // What it gave last is kept while Home is on screen, so a row that answers later (another server's, Live TV once
    // its channels are in) joins at the end and no card moves; rows moved or hidden in Edit rows start it again.
    val stripShown = remember { arrayOf<MoreToWatchPick?>(null) }
    val strip = remember(lead, home, live) {
        if (lead == null) emptyList() else moreToWatch(lead.title, home.rows.orEmpty(), live, stripShown[0]).also { stripShown[0] = it }.cards
    }
    val firstScreen = when {
        lead == null -> HomeShape.Rows
        strip.isEmpty() -> HomeShape.Lead
        else -> HomeShape.LeadAndMore
    }
    val reportShape by rememberUpdatedState(onFirstScreen)
    LaunchedEffect(firstScreen) { reportShape(firstScreen) }
    // The strip's card that had focus last, and the lead's button ▼ left from, for the way back each way.
    var stripFocus by rememberSaveable { mutableStateOf<String?>(null) }
    var leadButton by rememberSaveable { mutableStateOf<String?>(null) }
    var inStrip by remember { mutableStateOf(false) }
    val pages = remember(lead != null, rows) { homePages(lead != null, rows) }
    val pager = rememberPagerState { pages.size }
    val available = liveChannels.filter { it.available }
    // The card each row last had focus on, by row id, so a page restores it (FocusMemory keeps only the last key overall).
    // Saved with the screen: after Back from a page, ▲ into a row left scrolled sideways finds its card again.
    val lastFocus = rememberSaveable(saver = RowFocusSaver) { mutableStateMapOf<String, String>() }
    val leadKey = lead?.key
    // The page Home is on or heading to: the one that holds focus (each page reports it), or one asked for that could not take focus yet.
    var goal by remember { mutableStateOf<PageGoal?>(null) }

    fun firstKey(row: ScreenRow): String? = if (row.style == RowStyle.Live) available.firstOrNull()?.let { "live:${it.id}" } else row.cardKey()
    fun focus(key: String?): Boolean = key != null && runCatching { memory.requester(key).requestFocus() }.getOrDefault(false)

    /** More to watch's card it had last, else its first; false with none. */
    fun focusStrip(): Boolean = strip.isNotEmpty() && (focus(stripFocus) || focus(strip.first().focusKey))

    /**
     * Puts focus on [page]: the lead's main button (coming up from the first row, [fromBelow], More to watch's card
     * it left), or the card its row last had, else the row's first. False while the page is not composed.
     */
    fun focusPage(page: HomePage, fromBelow: Boolean = false): Boolean = when (page) {
        HomePage.Lead -> (fromBelow && focusStrip()) || focus(leadKey)
        is HomePage.Row -> focus(lastFocus[page.row.id]) || focus(firstKey(page.row))
        HomePage.End -> focus("end:edit")
    }

    fun ask(page: HomePage) {
        goal = PageGoal(page.key, focus = true, ask = (goal?.ask ?: 0) + 1)
    }

    /**
     * Goes to [target]. Focus moves there at once (the screens either side of the one showing are composed) and the
     * pager follows it; a page too far away to be composed is scrolled to first and takes focus on arrival. One page
     * move at a time, unless [interrupting] (Back).
     */
    fun pageTo(target: Int, interrupting: Boolean = false, fromBelow: Boolean = false) {
        if (target !in pages.indices || (pager.isScrollInProgress && !interrupting)) return
        if (!focusPage(pages[target], fromBelow)) ask(pages[target])
    }

    val currentPages by rememberUpdatedState(pages)
    val focusOn by rememberUpdatedState<(HomePage) -> Boolean> { focusPage(it) }

    // The pager follows the goal, whatever set it: ▲ ▼, a focus search, or focus coming back from the rail or a closed page.
    LaunchedEffect(pager) {
        snapshotFlow { goal?.let { g -> currentPages.indexOfFirst { it.key == g.key }.takeIf { it >= 0 }?.let { it to g } } }
            .collectLatest { target ->
                val (index, wanted) = target ?: return@collectLatest
                // Nothing else scrolls the pager. Should a scroll be cut short all the same, go again rather than rest between pages.
                var tries = 0
                while ((pager.currentPage != index || pager.currentPageOffsetFraction != 0f) && tries++ < SCROLL_TRIES) {
                    try {
                        pager.animateScrollToPage(index)
                    } catch (_: CancellationException) {
                        currentCoroutineContext().ensureActive()
                    }
                }
                if (wanted.focus) {
                    // The page composes as it comes into view: its cards may be a frame or two behind.
                    repeat(FOCUS_FRAMES) {
                        if (currentPages.getOrNull(index)?.let(focusOn) == true) return@collectLatest
                        withFrameNanos { }
                    }
                }
            }
    }

    LaunchedEffect(Unit) {
        // The first row's cards compose inside the pager's first page a frame after it: try again once if they weren't there yet.
        val fallback = home.arrangedFirstFocusKey(liveChannels) ?: liveChannels.firstOrNull { it.available }?.let { "live:${it.id}" }
        repeat(2) {
            withFrameNanos { }
            if (memory.restore(fallback)) return@LaunchedEffect
        }
        // Neither is there (the remembered card has gone, and the lead is not on the page showing): the page showing takes focus.
        pages.getOrNull(pager.currentPage)?.let(::ask)
    }

    // The strip can change under focus: Mark watched or Remove from Continue watching on its card, or a quiet reload
    // that makes the card's title the lead. The focused card leaves with it, and nothing would take focus: the card
    // now in its row's place takes it, else the first (else the lead's button), a frame later, once it is composed.
    // Where focus was is read as the strip changes, before the card it was on has gone.
    val stripBefore = remember { arrayOf<List<MoreToWatch>>(emptyList()) }
    val focusWas = remember(strip) { Snapshot.withoutReadObservation { stripFocus.takeIf { inStrip } } }
    LaunchedEffect(strip) {
        val before = stripBefore[0]
        stripBefore[0] = strip
        val was = focusWas
        if (was == null || strip.any { it.focusKey == was }) return@LaunchedEffect
        val row = before.firstOrNull { it.focusKey == was }?.row?.id
        withFrameNanos { }
        val now = strip.firstOrNull { it.row.id == row } ?: strip.firstOrNull()
        if (now == null || !focus(now.focusKey)) focus(leadKey)
    }

    // After Remove from Continue watching, the next title takes the lead and Remove keeps the focus; with none left,
    // the first screen (the server's pick, or the first row) takes it.
    var afterRemove by remember { mutableStateOf(false) }
    LaunchedEffect(lead, afterRemove) {
        if (!afterRemove) return@LaunchedEffect
        withFrameNanos { }
        afterRemove = false
        if (memory.focus(LEAD_REMOVE)) return@LaunchedEffect
        currentPages.firstOrNull()?.let { if (!focusPage(it)) ask(it) }
    }

    // Back from a row page goes to the first page before leaving Home, also while the pager is still on its way down.
    val awayFromTop by remember { derivedStateOf { pager.currentPage > 0 || goal.let { it != null && it.key != currentPages.first().key } } }

    val now = rememberLiveNow()
    val format = rememberLiveClockFormat()
    val liveRepository = LocalAppServices.current.live

    @Composable
    fun RowBlock(row: ScreenRow, modifier: Modifier = Modifier, onFocusIndex: (Int) -> Unit = {}) {
        val counter = "Row ${rows.indexOf(row) + 1} of ${rows.size}"
        val onFocusItem: OnFocusItem = { i, key ->
            lastFocus[row.id] = key
            onFocusIndex(i)
        }
        // Its page polls the channels while it is the one showing, below; composed beside the one showing, it doesn't.
        if (row.style == RowStyle.Live) LiveRow(liveChannels, liveListings, memory, onWatchLive, onLiveGuide, modifier, counter, onFocusItem, polls = false)
        else {
            // Kept across focus moves, which redraw the page, so the card's click stays the same one.
            val seeAll = remember(row, home, actions, onOpenLibrary) { tvHomeSeeAll(row, home, requests, actions, onOpenLibrary) }
            TvArrangedRow(row, library, memory, actions, modifier, counter, onFocusItem, seeAll = seeAll, posterLines = false, elsewhere = elsewhere?.takeIf { row.mergedAcrossServers })
        }
    }

    fun nextName(index: Int): String = when (val next = pages.getOrNull(index + 1)) {
        is HomePage.Row -> next.row.headingLine(liveListings)
        else -> "End of Home"
    }

    VerticalPager(
        state = pager,
        modifier = Modifier.fillMaxSize().testTag(TestTags.HOME).onBack(enabled = awayFromTop) { pageTo(0, interrupting = true) },
        beyondViewportPageCount = 1,
        userScrollEnabled = false,
        key = { pages[it].key },
    ) { index ->
        val page = pages[index]
        // The page that holds focus is the goal, and a card focused inside it never moves the pager by itself. Not a
        // focus group: the rail's way back restores the row or the hero button it left, which a group here would hide.
        Box(Modifier.fillMaxSize().onFocusChanged { if (it.hasFocus) goal = PageGoal(page.key, focus = false) }.stopBringIntoView()) {
            when (page) {
                HomePage.Lead -> Box(Modifier.fillMaxSize()) {
                    // ▼ from its buttons goes into More to watch, or with none pages to the first row; ▲ has nowhere to go.
                    val down = {
                        leadButton = memory.key
                        if (!focusStrip()) pageTo(index + 1)
                    }
                    val more: (@Composable () -> Unit)? = if (strip.isEmpty()) null else {
                        {
                            MoreToWatchStrip(
                                strip, available, liveListings, library, memory, actions, onWatchLive,
                                onFocusCard = { stripFocus = it },
                                modifier = Modifier
                                    .onFocusChanged { inStrip = it.hasFocus }
                                    // The lead stays as it is while focus is here; Back goes to Resume before it leaves.
                                    .onBack(enabled = inStrip) { focus(leadKey) }
                                    .pageKeys(up = { focus(leadButton) || focus(leadKey) }, down = { pageTo(index + 1) }),
                            )
                        }
                    }
                    lead?.let { LeadScreen(it, home, library, memory, actions, buttons = Modifier.pageKeys(up = null, down = down), onRemoved = { afterRemove = true }, more = more) }
                    PeekLine(nextName(index), up = false, Modifier.align(Alignment.BottomStart))
                }
                is HomePage.Row -> {
                    val row = page.row
                    // Live TV's channels are asked again every half minute while its screen shows, not from the screen above.
                    if (row.style == RowStyle.Live && pager.currentPage == index) ShowsLiveChannels()
                    var focused by rememberSaveable(row.id) { mutableIntStateOf(0) }
                    val focus = remember(row, focused, available, now) { row.homeFocusAt(focused, available, now, format, home.seeAllType(row)) }
                    val place = RowPlace.of(row.style)
                    Box(Modifier.fillMaxSize()) {
                        RowBackdrop(focus?.pictureUrl(library, liveRepository, ImageSize.W1280), focus?.seed ?: row.title, posters = row.style == RowStyle.Poster)
                        if (focus != null) HomeFocusPanel(focus, Modifier.padding(start = ContentStart, top = place.panelTop).width(900.dp))
                        PrefetchNeighbours(row, focused, available, library, liveRepository, now, format)
                        Box(Modifier.padding(top = place.rowTop)) {
                            RowBlock(row, Modifier.pageKeys(up = { pageTo(index - 1, fromBelow = true) }, down = { pageTo(index + 1) })) { focused = it }
                        }
                        if (row.style == RowStyle.Live) LiveKeyHints(Modifier.align(Alignment.BottomEnd))
                        else PeekLine(nextName(index), up = false, Modifier.align(Alignment.BottomStart))
                    }
                }
                HomePage.End -> Box(Modifier.fillMaxSize()) {
                    Column(Modifier.padding(start = ContentStart, top = 304.dp).width(1100.dp)) {
                        Text("That's everything on Home", style = TvType.Title, color = WmmColors.Text)
                        Text("Move, hide and add rows. Your order follows you to every device.", style = TvType.Body, color = WmmColors.TextSoft, modifier = Modifier.padding(top = 20.dp).widthIn(max = 820.dp))
                        Row(Modifier.padding(top = 32.dp).pageKeys(up = { pageTo(index - 1) }, down = null), horizontalArrangement = Arrangement.spacedBy(24.dp)) {
                            TvButton("Edit rows", onEditRows, Modifier.focusMemory(memory, "end:edit"), style = TvButtonStyle.Primary, icon = WmmIcons.Sliders, growFrom = TransformOrigin(0f, 0.5f))
                            TvButton("Back to the top", { pageTo(0) }, Modifier.focusMemory(memory, "end:top"))
                        }
                        Text(home.totalsLine(), style = TvType.Second, color = TvPalette.Muted, modifier = Modifier.padding(top = 28.dp))
                    }
                    val before = pages.getOrNull(index - 1)?.row?.headingLine(liveListings) ?: "Home"
                    PeekLine(before, up = true, Modifier.align(Alignment.BottomStart))
                }
            }
        }
    }
}

/**
 * Where a row screen puts the focused card's panel and the row under it: a
 * wide row's panel has room for the episode and two lines about it; a poster
 * row is taller, so both sit higher.
 */
private class RowPlace(val panelTop: Dp, val rowTop: Dp) {
    companion object {
        private val Wide = RowPlace(panelTop = 146.dp, rowTop = 570.dp)
        private val Posters = RowPlace(panelTop = 94.dp, rowTop = 482.dp)
        private val Live = RowPlace(panelTop = 94.dp, rowTop = 540.dp)

        fun of(style: RowStyle): RowPlace = when (style) {
            RowStyle.Poster -> Posters
            RowStyle.Live -> Live
            else -> Wide
        }
    }
}

/** On the Live row, what OK and Hold OK do, since Hold OK's choices are a shortcut a button doesn't show here. */
@Composable
private fun LiveKeyHints(modifier: Modifier = Modifier) {
    Row(modifier.padding(end = ContentEnd, bottom = SafeY), horizontalArrangement = Arrangement.spacedBy(40.dp), verticalAlignment = Alignment.CenterVertically) {
        KeyHint("OK", "Watch")
        KeyHint("Hold OK", "Record, or see the guide")
    }
}

/** A key cap and what it does (`.kc`), at 22 sp. */
@Composable
internal fun KeyHint(key: String, does: String, modifier: Modifier = Modifier) {
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier
                .padding(end = 12.dp)
                .defaultMinSize(minWidth = 44.dp, minHeight = 40.dp)
                .border(2.dp, TvPalette.Line3, RoundedCornerShape(10.dp))
                .padding(horizontal = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(key, style = TvType.Caption.copy(fontWeight = FontWeight.Bold), color = WmmColors.TextSoft)
        }
        Text(does, style = TvType.Caption, color = TvPalette.Muted, maxLines = 1)
    }
}

/**
 * The page Home's pager goes to. [focus]: put focus on it on arrival, for a page that was not composed when it was
 * asked for; [ask] tells one such request from the next.
 */
private data class PageGoal(val key: String, val focus: Boolean, val ask: Int = 0)

/** Scrolls tried before leaving the pager where it is; nothing else moves it, so one is the rule. */
private const val SCROLL_TRIES = 3

/** Frames a page asked for is given to compose its cards before focus gives up on it. */
private const val FOCUS_FRAMES = 10

/** Saves each row's last focused card (row id to card key) with the screen. */
private val RowFocusSaver = listSaver<SnapshotStateMap<String, String>, String>(
    save = { map -> map.flatMap { (row, card) -> listOf(row, card) } },
    restore = { saved -> mutableStateMapOf<String, String>().apply { saved.chunked(2).forEach { (row, card) -> put(row, card) } } },
)
