package media.watchmy.client.tv.rows

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.lazy.LazyListState
import media.watchmy.client.ui.imageFor
import androidx.compose.foundation.layout.size
import media.watchmy.client.tv.components.PosterHeight
import media.watchmy.client.tv.components.PosterWidth
import media.watchmy.client.tv.components.TvPalette
import media.watchmy.client.tv.components.TvType
import media.watchmy.client.tv.components.WideCardHeight
import media.watchmy.client.tv.components.WideCardWidth
import media.watchmy.client.tv.watchlists.holdFor
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import media.watchmy.client.model.cardKey
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.IntOffset
import androidx.compose.foundation.layout.offset
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Icon
import androidx.tv.material3.Text
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.BrowseRequest
import media.watchmy.client.model.BrowseRequests
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ImageSize
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibraryRepository
import media.watchmy.client.model.LibraryType
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.RowLink
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.SeeAllWords
import media.watchmy.client.model.airedLine
import media.watchmy.client.model.browseRequest
import media.watchmy.client.model.cardCount
import media.watchmy.client.model.codeBadge
import media.watchmy.client.model.formatDate
import media.watchmy.client.model.heading
import media.watchmy.client.model.lineIn
import media.watchmy.client.model.ofReleases
import media.watchmy.client.model.playRequest
import media.watchmy.client.model.remainingLine
import media.watchmy.client.model.cardSubtitle
import media.watchmy.client.model.seeAllType
import media.watchmy.client.model.seeAllWords
import media.watchmy.client.tv.components.ArtBadge
import media.watchmy.client.tv.components.ArtProgress
import media.watchmy.client.tv.components.TitleMarks
import media.watchmy.client.tv.components.ArtWatched
import media.watchmy.client.tv.components.AtOnce
import media.watchmy.client.tv.components.CardRow
import media.watchmy.client.tv.components.FocusMemory
import media.watchmy.client.tv.components.MediaCard
import media.watchmy.client.tv.components.RowArtCard
import media.watchmy.client.tv.components.SectionHeader
import media.watchmy.client.tv.components.focusMemory
import media.watchmy.client.ui.WmmColors
import media.watchmy.client.ui.components.BadgeStyle
import media.watchmy.client.ui.components.PosterOnBlur
import media.watchmy.client.ui.components.WmmIcons
import media.watchmy.client.ui.open

/** What a row's cards do on the TV: open, play, say a file isn't matched, and Hold OK's mark on a movie (none without [onToggleWatched]). */
internal class TvRowActions(
    val onPlay: (PlayRequest) -> Unit,
    val onOpenShow: (Long) -> Unit,
    val onOpenMovie: (Long) -> Unit,
    val onOpenEpisode: (showId: Long, season: Int, episodeId: Long) -> Unit,
    val onNotMatched: () -> Unit,
    val onToggleWatched: ((BrowseItem) -> Unit)?,
    val onOpenList: (Long) -> Unit,
    /** Hold OK on a Continue watching card offers Remove from Continue watching, where the server can ([media.watchmy.client.model.ServerFeatures.hideFromContinue]). */
    val onHideContinue: ((ContinueItem) -> Unit)? = null,
)

/**
 * A row's See all on the TV: what its last card says, and
 * what OK on it does. [list] draws the list glyph instead of the grid's.
 */
internal class TvSeeAll(val words: SeeAllWords, val list: Boolean, val onClick: () -> Unit)

/**
 * A Home row's See all: a list's page, or its library's TV Shows or Movies
 * at the grid, sorted the row's way ([requests] carries the sort there,
 * [onOpenLibrary] goes). Null for a row without a link, and for a library
 * Home has no section for (one of several of its type).
 * Continue watching and Live TV have no link.
 */
internal fun tvHomeSeeAll(row: ScreenRow, home: HomeData, requests: BrowseRequests, actions: TvRowActions, onOpenLibrary: (LibraryType) -> Unit): TvSeeAll? {
    val link = row.seeAll ?: return null
    val type = home.seeAllType(row)
    val words = seeAllWords(link, type, row.heading().first) ?: return null
    return TvSeeAll(words, list = link is RowLink.ToList) {
        when (link) {
            is RowLink.ToList -> actions.onOpenList(link.listId)
            is RowLink.Library -> type?.let {
                requests.post(link.browseRequest())
                onOpenLibrary(it)
            }
        }
    }
}

/**
 * A See all on a row above the TV Shows or Movies grid: a list's page, or
 * the grid below, sorted the row's way ([onOpen]). A link to another library
 * than the grid's ([libraryId]) has none.
 */
internal fun tvLibrarySeeAll(row: ScreenRow, type: LibraryType, libraryId: Long?, actions: TvRowActions, onOpen: (BrowseRequest) -> Unit): TvSeeAll? {
    val link = row.seeAll ?: return null
    if (link is RowLink.Library && link.libraryId != libraryId) return null
    val words = seeAllWords(link, type, row.heading().first) ?: return null
    return TvSeeAll(words, list = link is RowLink.ToList) {
        when (link) {
            is RowLink.ToList -> actions.onOpenList(link.listId)
            is RowLink.Library -> onOpen(link.browseRequest())
        }
    }
}

/** Tells the screen which card of a row has focus: its index in the row and its focus key (Home's panel follows it). */
internal typealias OnFocusItem = (index: Int, key: String) -> Unit

/**
 * Registers the card with [memory] under [key] and reports its focus to [onFocusItem]. [canFocus], read as focus
 * moves: Home's rows other than the focused one don't take focus, so ▶ at a row's end can't land in the row below.
 */
/** Draws a row's cards [lift] higher than their place, read as they are laid out, so a moving lift composes nothing again. */
internal fun Modifier.lifted(lift: () -> Dp): Modifier = if (lift === NoLift) this else offset { IntOffset(0, -lift().roundToPx()) }

/** No lift: a row's cards where they are laid out. */
internal val NoLift: () -> Dp = { 0.dp }

internal fun Modifier.rowCard(memory: FocusMemory, key: String, index: Int, onFocusItem: OnFocusItem?, canFocus: (() -> Boolean)? = null): Modifier =
    (if (canFocus == null) this else focusProperties { this.canFocus = canFocus() })
        .focusMemory(memory, key)
        .then(if (onFocusItem == null) Modifier else Modifier.onFocusChanged { if (it.isFocused) onFocusItem(index, key) })

/**
 * One arranged row on the TV (Home's, or a library's): its heading
 * and the line beside it, then its cards by style, as Home's rows have
 * always looked; a row with somewhere to go ends with a See all card
 * ([seeAll]: a list's page, or its library's grid). The
 * Live TV row is the screen's to draw. Home passes [onFocusItem], so the
 * words above the row follow the focused card, and [place] ("row 2 of 7"),
 * which TalkBack says with the row's name though the screen doesn't show
 * it. [enter] is the card focus first comes to from outside the
 * row ([CardRow]). [named] makes the heading a heading and names the row
 * after it, so TalkBack says which row focus has come into.
 */
@Composable
internal fun TvArrangedRow(
    row: ScreenRow,
    library: LibraryRepository,
    memory: FocusMemory,
    actions: TvRowActions,
    modifier: Modifier = Modifier,
    onFocusItem: OnFocusItem? = null,
    seeAll: TvSeeAll? = null,
    enter: FocusRequester = FocusRequester.Default,
    named: Boolean = false,
    /** False on Home, whose row screen says the rest above the row: a poster then carries its title alone. */
    posterLines: Boolean = true,
    /** A merged row's end while another server is still out, or didn't answer ([ElsewhereEnd]). */
    elsewhere: ElsewhereEnd? = null,
    /** Home's row: said after its name ("row 2 of 7"); it is named as [named] makes a row. */
    place: String? = null,
    /** False on Home, where no card says New; elsewhere an episode's card does. */
    newOnEpisodes: Boolean = true,
    /** Between the heading and the row's room for its focused card: Home's rows sit their cards closer to the name. */
    headingGap: Dp = 10.dp,
    /** The row's list position, where the screen keeps it (Home's, to bring a row back to its start). */
    listState: LazyListState? = null,
    /** How far up its cards are drawn from their place, read as it is laid out: Home's slice of the next row sits closer to its name. */
    cardsLift: () -> Dp = NoLift,
    /** Whether its cards take focus now ([rowCard]); null: always. */
    canFocus: (() -> Boolean)? = null,
) {
    val (title, small) = row.heading()
    val spoken = listOfNotNull(title, place).joinToString(", ")
    Column(modifier) {
        SectionHeader(title, small = small, bottom = headingGap, modifier = if (named || place != null) Modifier.semantics(mergeDescendants = true) { heading() } else Modifier)
        CardRow(Modifier.lifted(cardsLift).then(if (named || place != null) Modifier.semantics { contentDescription = spoken } else Modifier), enter = enter, state = listState) {
            // A card's key in the list is its focus key: one name for it, whichever server it is on.
            if (row.style != RowStyle.Live) {
                items(row.cardCount, key = { i -> row.cardKey(i)!! }) { i -> RowCard(row, i, library, actions, Modifier.rowCard(memory, row.cardKey(i)!!, i, onFocusItem, canFocus), posterLines, newOnEpisodes) }
            }
            if (elsewhere != null) item("elsewhere") { ElsewhereTile(elsewhere, wide = row.style != RowStyle.Poster, modifier = Modifier.rowCard(memory, "${row.id}:elsewhere", row.cardCount, onFocusItem, canFocus)) }
            if (seeAll != null) {
                item("see-all") { SeeAllCard(seeAll, wide = row.style != RowStyle.Poster, modifier = Modifier.rowCard(memory, "${row.id}:all", row.cardCount, onFocusItem, canFocus)) }
            }
        }
    }
}

/**
 * The card at [index] of [row], as the row draws it, with what OK and Hold
 * OK do there. A movie's or show's card carries its [TitleMarks]; an
 * episode's says New where [newOnEpisodes] (not on Home).
 */
@Composable
internal fun RowCard(row: ScreenRow, index: Int, library: LibraryRepository, actions: TvRowActions, modifier: Modifier = Modifier, posterLines: Boolean = true, newOnEpisodes: Boolean = true) {
    when (row.style) {
        RowStyle.Continue -> row.continueItems.getOrNull(index)?.let { c ->
            MediaCard(
                title = c.title,
                subtitle = c.cardSubtitle,
                imageUrl = library.imageFor(c.where, c.stillPath ?: c.backdropPath, ImageSize.W780),
                artWidth = WideCardWidth,
                artHeight = WideCardHeight,
                onClick = { actions.onPlay(c.playRequest()) },
                onLongClick = continueHold(c, actions),
                modifier = modifier,
            ) {
                // The next episode of a show starts from the beginning: no bar.
                if (!c.next) ArtProgress(c.progress)
            }
        }
        RowStyle.Episode -> row.episodes.getOrNull(index)?.let { e ->
            MediaCard(
                title = e.showTitle,
                subtitle = e.airedLine(),
                imageUrl = library.imageFor(e.where, e.stillPath ?: e.showBackdropPath, ImageSize.W780),
                artWidth = WideCardWidth,
                artHeight = WideCardHeight,
                seed = e.showTitle,
                // Select opens the episode on its show, focused on Play; holding it plays at once. Another server's opens there, in place.
                onClick = { e.openEpisode(actions) },
                onLongClick = remember(e, actions) { AtOnce { e.playRequest()?.let(actions.onPlay) ?: e.openEpisode(actions) } },
                modifier = modifier,
            ) {
                if (newOnEpisodes && e.isNew) ArtBadge("New", Modifier.align(Alignment.TopStart).padding(10.dp), BadgeStyle.Gold)
                if (!e.hasFile) ArtBadge("Not in library", Modifier.align(Alignment.TopEnd).padding(10.dp), BadgeStyle.Warn)
                ArtBadge(e.codeBadge, Modifier.align(Alignment.BottomStart).padding(10.dp))
                ArtWatched(e.watched)
            }
        }
        RowStyle.Poster -> row.items.getOrNull(index)?.let { item ->
            MediaCard(
                title = item.title,
                subtitle = if (posterLines) item.lineIn(row) else null,
                imageUrl = library.imageFor(item.where, item.posterPath, ImageSize.W342),
                artWidth = PosterWidth,
                artHeight = PosterHeight,
                onClick = { item.open(actions.onOpenShow, actions.onOpenMovie, actions.onPlay, actions.onNotMatched, actions.onOpenEpisode) },
                onLongClick = holdFor(item, actions.onToggleWatched),
                modifier = modifier,
                subtitleLine = posterLines,
            ) {
                TitleMarks(item)
            }
        }
        RowStyle.Wide -> row.items.getOrNull(index)?.let { m ->
            // Words follow the row, not the shape: a row of releases puts the date on the picture; any other row says
            // under the card what its poster would (on Home, whose row screen says the rest above the row, nothing).
            val releases = row.ofReleases
            val backdrop = library.imageFor(m.where, m.backdropPath, ImageSize.W780)
            val poster = if (backdrop == null) library.imageFor(m.where, m.posterPath, ImageSize.W342) else null
            MediaCard(
                title = m.title,
                subtitle = m.lineIn(row).takeIf { posterLines && !releases },
                imageUrl = backdrop,
                artWidth = WideCardWidth,
                artHeight = WideCardHeight,
                onClick = { if (m.kind == ItemKind.Movie && m.where.serverId == null) actions.onOpenMovie(m.id) else m.open(actions.onOpenShow, actions.onOpenMovie, actions.onPlay, actions.onNotMatched) },
                onLongClick = holdFor(m, actions.onToggleWatched),
                modifier = modifier,
            ) {
                if (poster != null) PosterOnBlur(poster, library.imageFor(m.where, m.posterPath, ImageSize.W92) ?: poster)
                if (releases) {
                    formatDate(m.releaseDate)?.let { ArtBadge(it, Modifier.align(Alignment.BottomStart).padding(10.dp)) }
                    ArtWatched(m.watched)
                } else {
                    TitleMarks(m)
                }
            }
        }
        RowStyle.Live -> Unit
    }
}

/**
 * Hold OK on a Continue watching card: a menu with the title's page (the
 * episode, for one partway through; the show, for its next episode; else
 * the movie) and Remove from Continue watching, which keeps the place; with
 * no way to remove it (an older server), the page, as before.
 */
@Composable
private fun continueHold(c: ContinueItem, actions: TvRowActions): () -> Unit {
    val host = media.watchmy.client.tv.watchlists.LocalCardMenu.current
    val hide = actions.onHideContinue
    return remember(c, host, hide, actions) {
        if (host == null || hide == null) {
            { c.openPage(actions) }
        } else {
            {
                host.open = media.watchmy.client.tv.watchlists.CardMenu(
                    c.title,
                    c.remainingLine,
                    listOf(
                        media.watchmy.client.tv.watchlists.CardMenuEntry(c.pageWords, WmmIcons.Info) { c.openPage(actions) },
                        media.watchmy.client.tv.watchlists.CardMenuEntry(media.watchmy.client.model.REMOVE_FROM_CONTINUE, WmmIcons.Close) { hide(c) },
                    ),
                )
            }
        }
    }
}

/** What Hold OK's menu calls a Continue watching card's page: "Go to the episode", "Go to the show" for a next episode, "Go to the movie". */
internal val ContinueItem.pageWords: String
    get() = when {
        showId == null -> "Go to the movie"
        next || episodeId == null || season == null -> "Go to the show"
        else -> "Go to the episode"
    }

/** An episode card's page: its show with it on top, from the server it is on. */
private fun media.watchmy.client.model.EpisodeCard.openEpisode(actions: TvRowActions) {
    if (media.watchmy.client.ui.InPlace.open(where.serverId, media.watchmy.client.model.DeepLink.Show(showId, season, episodeId))) return
    actions.onOpenEpisode(showId, season, episodeId)
}

/** The page [pageWords] names, from the server the title is on: the episode on its show's page, the show, or the movie. */
private fun ContinueItem.openPage(actions: TvRowActions) {
    val show = showId
    val movie = movieId
    val s = season
    val e = episodeId
    val episode = !next && show != null && s != null && e != null
    val page = when {
        show != null -> if (episode) media.watchmy.client.model.DeepLink.Show(show, s, e) else media.watchmy.client.model.DeepLink.Show(show)
        movie != null -> media.watchmy.client.model.DeepLink.Movie(movie)
        else -> return
    }
    if (media.watchmy.client.ui.InPlace.open(where.serverId, page)) return
    when {
        episode -> actions.onOpenEpisode(show, s, e)
        show != null -> actions.onOpenShow(show)
        movie != null -> actions.onOpenMovie(movie)
    }
}

/**
 * A row's last card, the size of the row's
 * artwork as it grows with the row ([RowArtCard]): on a list's row See all,
 * with the titles the library doesn't have;
 * on a built-in row "See all TV shows" over "By last aired" with the grid
 * glyph, read aloud as one.
 */
@Composable
private fun SeeAllCard(seeAll: TvSeeAll, wide: Boolean, modifier: Modifier = Modifier) {
    RowArtCard(
        width = if (wide) WideCardWidth else PosterWidth,
        height = if (wide) WideCardHeight else PosterHeight,
        onClick = seeAll.onClick,
        modifier = modifier.semantics { contentDescription = seeAll.words.spoken },
    ) { focused ->
        Column(
            Modifier
                .fillMaxSize()
                .background(if (focused) TvPalette.Lift else WmmColors.Surface2, RoundedCornerShape(14.dp))
                .padding(horizontal = 18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Icon(if (seeAll.list) WmmIcons.ListView else WmmIcons.Grid, contentDescription = null, tint = WmmColors.Accent, modifier = Modifier.size(36.dp))
            Text(seeAll.words.title, style = TvType.Body.copy(fontWeight = FontWeight.SemiBold), color = WmmColors.Text, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
            seeAll.words.detail?.let { detail ->
                Text(detail, style = TvType.Caption, color = TvPalette.Muted, textAlign = TextAlign.Center, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/** Lays the content wider than its grid cell by [start] and [end], so a row in a padded grid starts at the screen's edge. */
internal fun Modifier.bleed(start: Dp, end: Dp): Modifier = layout { measurable, constraints ->
    val extra = (start + end).roundToPx()
    val placeable = measurable.measure(constraints.copy(minWidth = constraints.minWidth + extra, maxWidth = constraints.maxWidth + extra))
    layout(constraints.maxWidth, placeable.height) { placeable.place(-start.roundToPx(), 0) }
}


/**
 * The end of a row filled from every server: [stillAsking] names a server
 * still out (a placeholder that takes no focus, so focus stops at the last
 * card), [notAnswered] one that didn't answer, with Try again ([onRetry]).
 */
@androidx.compose.runtime.Immutable
internal class ElsewhereEnd(val stillAsking: List<String>, val notAnswered: List<String>, val onRetry: () -> Unit)

@Composable
private fun ElsewhereTile(end: ElsewhereEnd, wide: Boolean, modifier: Modifier = Modifier) {
    val width = if (wide) WideCardWidth else PosterWidth
    val height = if (wide) WideCardHeight else PosterHeight
    if (end.notAnswered.isEmpty()) {
        Box(
            Modifier.size(width, height).background(WmmColors.Surface, RoundedCornerShape(14.dp)).padding(horizontal = 18.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(media.watchmy.client.model.stillAsking(end.stillAsking.map { media.watchmy.client.model.serverHeading(it) }), style = TvType.Second, color = TvPalette.Muted, textAlign = TextAlign.Center, maxLines = 3)
        }
        return
    }
    RowArtCard(width = width, height = height, onClick = end.onRetry, modifier = modifier) { focused ->
        Column(
            Modifier.fillMaxSize().background(if (focused) TvPalette.Lift else WmmColors.Surface2, RoundedCornerShape(14.dp)).padding(horizontal = 18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(media.watchmy.client.model.notOnHome(end.notAnswered.first()), style = TvType.Caption, color = WmmColors.TextSoft, textAlign = TextAlign.Center, maxLines = 3, overflow = TextOverflow.Ellipsis)
            Text("Try again", style = TvType.Body.copy(fontWeight = FontWeight.SemiBold), color = WmmColors.Text, maxLines = 1)
        }
    }
}
