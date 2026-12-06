package media.watchmy.client.mobile.rows

import media.watchmy.client.ui.InPlace
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.cardLine
import media.watchmy.client.ui.imageFor
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.gestures.FlingBehavior
import androidx.compose.foundation.gestures.ScrollableDefaults
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import media.watchmy.client.mobile.components.CardAction
import media.watchmy.client.mobile.components.PlayGlyph
import media.watchmy.client.mobile.components.PosterCard
import media.watchmy.client.mobile.components.TonalButton
import media.watchmy.client.mobile.components.WideCard
import media.watchmy.client.mobile.components.watchToggle
import media.watchmy.client.mobile.components.withWatchlist
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.EpisodeCard
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.WatchTarget
import media.watchmy.client.model.airedLine
import media.watchmy.client.model.codeBadge
import media.watchmy.client.model.formatDate
import media.watchmy.client.model.heading
import media.watchmy.client.model.lineIn
import media.watchmy.client.model.ofReleases
import media.watchmy.client.model.playRequest
import media.watchmy.client.model.REMOVE_FROM_CONTINUE
import media.watchmy.client.model.cardSubtitle
import media.watchmy.client.model.watchTarget
import media.watchmy.client.ui.Inter
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.Badge
import media.watchmy.client.ui.components.BadgeStyle
import media.watchmy.client.ui.components.PosterOnBlur
import media.watchmy.client.ui.components.ProgressStrip
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.open
import media.watchmy.client.ui.components.WatchedCheck

/**
 * What a row's cards do, for Home and the Movies and TV screens alike: open
 * a show, movie or episode, play, say a file isn't matched, mark watched,
 * and on Home take a card off Continue watching ([onHideContinue], null
 * where the server can't).
 */
internal class RowActions(
    val onPlay: (PlayRequest) -> Unit,
    val onOpenShow: (Long) -> Unit,
    val onOpenMovie: (Long) -> Unit,
    val onOpenEpisode: (showId: Long, season: Int, episodeId: Long) -> Unit,
    val onNotMatched: () -> Unit,
    val onSetWatched: (WatchTarget, Boolean) -> Unit,
    val onHideContinue: ((ContinueItem) -> Unit)? = null,
)

/** A Continue watching card's key in its row; it carries the card's server, as two servers' ids can be the same. */
private fun continueKey(item: ContinueItem) = "${item.where.serverId}:${item.fileId}"

/** What [KeepStart] last saw first in its row. */
private class FirstKey(var key: Any?)

/**
 * Keeps a row at its start when cards arrive in front of the first one while
 * it is there, as when the show just finished comes back to the front of
 * Continue watching with its next episode. A keyed lazy row otherwise keeps
 * the card that was first in view, and the new ones wait off to the left. A
 * row scrolled along keeps its place.
 */
@Composable
internal fun LazyListState.KeepStart(firstKey: Any?) {
    val seen = remember { FirstKey(firstKey) }
    if (seen.key == firstKey) return
    seen.key = firstKey
    // Asked before the row measures its new cards, which it then lays out from the start.
    stayAtStart()
}

/** Back at the start on the next layout if it is there now; read without observing, so nothing composes again as the row scrolls. */
private fun LazyListState.stayAtStart() = Snapshot.withoutReadObservation {
    if (firstVisibleItemIndex == 0 && firstVisibleItemScrollOffset == 0) requestScrollToItem(0)
}

/**
 * A Continue watching card's long press, wherever it is drawn: Mark watched
 * (another server's card is marked on its own page), its movie's or show's
 * page (another server's opens there, in place), and Remove from Continue
 * watching where the server can.
 */
internal fun ContinueItem.cardActions(actions: RowActions): List<CardAction> {
    val here = where.serverId == null
    return listOfNotNull(
        watchTarget()?.takeIf { here }?.let { t -> CardAction("Mark watched", WmmIcons.Watched) { actions.onSetWatched(t, true) } },
        movieId?.let { id -> CardAction("Go to movie", WmmIcons.Info) { if (!InPlace.open(where.serverId, DeepLink.Movie(id))) actions.onOpenMovie(id) } },
        showId?.let { id -> CardAction("Go to show", WmmIcons.Info) { if (!InPlace.open(where.serverId, DeepLink.Show(id))) actions.onOpenShow(id) } },
        actions.onHideContinue?.let { hide -> CardAction(REMOVE_FROM_CONTINUE, WmmIcons.Close) { hide(this) } },
    )
}

/** Over a Continue watching card's picture: the play glyph, and how far in it is, which the next episode of a show (not started) has none of. */
@Composable
internal fun BoxScope.ContinueArtOverlay(item: ContinueItem) {
    PlayGlyph()
    if (!item.next) ProgressStrip(item.progress, Modifier.align(Alignment.BottomStart))
}

private val Title = TextStyle(fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 18.sp, color = WmmColors.Text)
private val Small = TextStyle(fontFamily = Inter, fontWeight = FontWeight.Medium, fontSize = 13.sp, color = WmmColors.TextMuted)

/**
 * A row's heading: the title, the
 * words beside it ("Movies", or a list's "18 of 50 · From TMDB"), [counter]
 * ("· Row 2 of 7" on the tablet's Home screens) and See all when there is
 * somewhere to go, read aloud as the row's last card is ("See all TV shows,
 * by last aired").
 */
@Composable
internal fun ArrangedRowHeading(row: ScreenRow, tablet: Boolean, seeAll: RowSeeAll?, edge: Dp = if (tablet) 24.dp else 16.dp, counter: String? = null) {
    val (title, small) = row.heading()
    Row(
        Modifier.fillMaxWidth().padding(start = edge, end = if (tablet) edge else 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.Bottom) {
            Text(title, style = Title, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false).alignByBaseline().semantics { heading() })
            if (small != null) Text(small, style = Small, maxLines = 1, modifier = Modifier.alignByBaseline())
            if (counter != null) Text("· $counter", style = Small, maxLines = 1, modifier = Modifier.alignByBaseline())
        }
        if (seeAll != null) {
            TextButton(onClick = seeAll.onClick, modifier = Modifier.semantics { contentDescription = seeAll.words.spoken }) {
                Text("See all", color = WmmColors.Accent, fontFamily = Inter, fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                if (!tablet) Icon(WmmIcons.Opens, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(18.dp))
            }
        }
    }
}

/**
 * One arranged row by its style, as Home's rows have always looked: posters,
 * 16:9 cards, Recently aired's episodes or Continue watching. The Live TV row
 * is the screen's to draw. With [seeAll], a poster, 16:9 or episode row ends
 * in a See all card the size of its cards, and its heading has See all.
 * The tablet's Home screens pass the row's [state]
 * and a snapping [flingBehavior], outline the card at [lead] (the one the
 * row snapped to) and show [counter] by the heading.
 */
@Composable
internal fun ArrangedRow(
    row: ScreenRow,
    library: LibraryRepository,
    tablet: Boolean,
    actions: RowActions,
    seeAll: RowSeeAll?,
    modifier: Modifier = Modifier,
    /** The space before the heading and the first card: the screen's margin, or none inside a padded grid. */
    edge: Dp = if (tablet) 24.dp else 16.dp,
    state: LazyListState = rememberLazyListState(),
    flingBehavior: FlingBehavior = ScrollableDefaults.flingBehavior(),
    lead: Int = -1,
    counter: String? = null,
) {
    val spacing = when {
        tablet -> 16.dp
        row.style == RowStyle.Poster -> 8.dp
        row.style == RowStyle.Wide -> 10.dp
        else -> 12.dp
    }
    if (row.style == RowStyle.Continue) state.KeepStart(row.continueItems.firstOrNull()?.let(::continueKey))
    Column(modifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        ArrangedRowHeading(row, tablet, seeAll, edge, counter)
        LazyRow(state = state, flingBehavior = flingBehavior, contentPadding = PaddingValues(horizontal = edge), horizontalArrangement = Arrangement.spacedBy(spacing)) {
            when (row.style) {
                // Keys carry the card's server: two servers' ids can be the same.
                RowStyle.Poster -> itemsIndexed(row.items, key = { _, it -> "${it.where.serverId}${it.kind}${it.id}" }) { i, item -> PosterRowCard(row, item, library, tablet, actions, outlined = i == lead) }
                RowStyle.Wide -> itemsIndexed(row.items, key = { _, it -> "${it.where.serverId}${it.kind}${it.id}" }) { i, item -> WideRowCard(row, item, library, tablet, actions, outlined = i == lead) }
                RowStyle.Episode -> itemsIndexed(row.episodes, key = { _, it -> "${it.where.serverId}:${it.episodeId}" }) { i, ep -> EpisodeRowCard(ep, library, actions, outlined = i == lead) }
                RowStyle.Continue -> itemsIndexed(row.continueItems, key = { _, it -> continueKey(it) }) { i, item ->
                    WideCard(
                        title = item.title,
                        subtitle = item.cardSubtitle,
                        imageUrl = library.imageFor(item.where, item.stillPath ?: item.backdropPath, ImageSize.W780),
                        seed = item.title,
                        width = 232.dp,
                        outlined = i == lead,
                        onClick = { actions.onPlay(item.playRequest()) },
                        actions = item.cardActions(actions),
                    ) { ContinueArtOverlay(item) }
                }
                RowStyle.Live -> Unit
            }
            val card = seeAllCardSize(row.style, tablet)
            if (seeAll != null && card != null) {
                item(key = SEE_ALL_KEY, contentType = SEE_ALL_KEY) { SeeAllCard(seeAll, card.first, card.second, tablet) }
            }
        }
    }
}

/** The See all card's key in its row. */
internal const val SEE_ALL_KEY = "see-all"

/** The line under a title's card in [row], poster or wide: [lineIn], and the server a title only another server has is on. */
private fun BrowseItem.cardLineIn(row: ScreenRow): String? = listOfNotNull(lineIn(row), where.cardLine()).joinToString(" · ").ifEmpty { null }

@Composable
private fun PosterRowCard(row: ScreenRow, item: BrowseItem, library: LibraryRepository, tablet: Boolean, actions: RowActions, outlined: Boolean = false) {
    PosterCard(
        item,
        library.imageFor(item.where, item.posterPath, ImageSize.W342),
        item.cardLineIn(row),
        { item.open(actions.onOpenShow, actions.onOpenMovie, actions.onPlay, actions.onNotMatched, actions.onOpenEpisode) },
        item.watchTarget()?.takeIf { item.where.serverId == null }?.let { t -> { w: Boolean -> actions.onSetWatched(t, w) } },
        width = if (tablet) 150.dp else 116.dp,
        outlined = outlined,
    )
}

/**
 * A title in a wide row: its backdrop, its title and the line its poster has
 * in the same row ([cardLineIn]), New and the watched tick as on a poster. In
 * a row of releases the date is on the picture instead of under it. A title
 * with no backdrop shows its poster at the left over a blurred copy of it
 * ([PosterOnBlur]); one with no picture at all, the placeholder.
 */
@Composable
private fun WideRowCard(row: ScreenRow, item: BrowseItem, library: LibraryRepository, tablet: Boolean, actions: RowActions, outlined: Boolean = false) {
    val releases = row.ofReleases
    val backdrop = library.imageFor(item.where, item.backdropPath, ImageSize.W780)
    val poster = if (backdrop == null) library.imageFor(item.where, item.posterPath, ImageSize.W342) else null
    WideCard(
        title = item.title,
        subtitle = if (releases) null else item.cardLineIn(row),
        imageUrl = backdrop,
        seed = item.title,
        width = if (tablet) 240.dp else 160.dp,
        outlined = outlined,
        onClick = { if (item.kind == ItemKind.Movie && item.where.serverId == null) actions.onOpenMovie(item.id) else item.open(actions.onOpenShow, actions.onOpenMovie, actions.onPlay, actions.onNotMatched) },
        actions = listOfNotNull(item.watchTarget()?.takeIf { item.where.serverId == null }?.let { t -> watchToggle(item.watched) { actions.onSetWatched(t, it) } }).withWatchlist(item),
    ) {
        if (poster != null) PosterOnBlur(poster, library.imageFor(item.where, item.posterPath, ImageSize.W92) ?: poster)
        // On a phone a poster at the left would sit under New, so New goes to the other corner, and the tick under it.
        val newAtEnd = poster != null && !tablet
        if (releases) {
            formatDate(item.releaseDate)?.let { Badge(it, Modifier.align(Alignment.BottomStart).padding(6.dp)) }
        } else {
            if (item.isNew) Badge("New", Modifier.align(if (newAtEnd) Alignment.TopEnd else Alignment.TopStart).padding(6.dp), style = BadgeStyle.Gold)
            item.progress?.takeIf { it > 0f && !item.watched }?.let { ProgressStrip(it, Modifier.align(Alignment.BottomStart)) }
        }
        if (item.watched) WatchedCheck(Modifier.align(if (newAtEnd && item.isNew) Alignment.BottomEnd else Alignment.TopEnd).padding(6.dp))
    }
}

@Composable
private fun EpisodeRowCard(ep: EpisodeCard, library: LibraryRepository, actions: RowActions, outlined: Boolean = false) {
    // A tap opens the episode's page; the long-press menu still plays at once.
    val request = ep.playRequest()
    WideCard(
        title = ep.showTitle,
        subtitle = ep.airedLine(),
        imageUrl = library.imageFor(ep.where, ep.stillPath ?: ep.showBackdropPath, ImageSize.W780),
        seed = ep.showTitle,
        width = 232.dp,
        outlined = outlined,
        onClick = { if (!InPlace.open(ep.where.serverId, DeepLink.Show(ep.showId, ep.season, ep.episodeId))) actions.onOpenEpisode(ep.showId, ep.season, ep.episodeId) },
        actions = listOfNotNull(
            request?.let { r -> CardAction("Play", WmmIcons.Play) { actions.onPlay(r) } },
            watchToggle(ep.watched) { actions.onSetWatched(WatchTarget.Episode(ep.episodeId), it) }.takeIf { ep.where.serverId == null },
        ),
    ) {
        if (ep.isNew) Badge("New", Modifier.align(Alignment.TopStart).padding(8.dp), style = BadgeStyle.Gold)
        if (!ep.hasFile) {
            Badge("Not in library", Modifier.align(Alignment.TopEnd).padding(8.dp), style = BadgeStyle.Warn)
        } else if (ep.watched) {
            WatchedCheck(Modifier.align(Alignment.TopEnd).padding(8.dp))
        }
        Badge(ep.codeBadge, Modifier.align(Alignment.BottomStart).padding(8.dp))
    }
}

/** Edit Home, or a library's Edit rows, at the end of its rows. */
@Composable
internal fun EditRowsButton(label: String, onClick: () -> Unit, tablet: Boolean, modifier: Modifier = Modifier, edge: Dp = if (tablet) 24.dp else 16.dp) {
    Row(modifier.fillMaxWidth().padding(horizontal = edge)) {
        TonalButton(label, onClick, icon = WmmIcons.Edit)
        Spacer(Modifier.weight(1f))
    }
}

/** The editor for [screen]: a page on a phone, a dialog over the screen on a tablet. */
internal fun rowEditorRoute(screen: String, name: String, tablet: Boolean): Any =
    if (tablet) media.watchmy.client.mobile.navigation.MobileRoutes.EditRowsDialog(screen, name) else media.watchmy.client.mobile.navigation.MobileRoutes.EditRows(screen, name)

/**
 * Lays the content [by] wider on each side than the grid cell it is in, so a
 * row inside a padded grid scrolls to the screen's edges, as Home's do.
 */
internal fun Modifier.bleed(by: Dp): Modifier = layout { measurable, constraints ->
    val extra = (by * 2).roundToPx()
    val placeable = measurable.measure(constraints.copy(minWidth = constraints.minWidth + extra, maxWidth = constraints.maxWidth + extra))
    layout(constraints.maxWidth, placeable.height) { placeable.place(-by.roundToPx(), 0) }
}
