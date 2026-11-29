package media.watchmy.client.model

import java.time.LocalDate

/*
 * More to watch: under the title a TV's Home opens on, one card from each of
 * Home's rows, in the person's order, so the first screen shows what else is
 * here as well as what they were watching. The rows still follow, a screen
 * each.
 */

/** At most this many cards; the rows past them are still below, a screen each. */
const val MORE_TO_WATCH_MAX = 8

/** The heading over the cards. */
const val MORE_TO_WATCH = "More to watch"

/**
 * One card of More to watch: the card at [index] of [row], which it does and
 * offers what it does there. A Live TV row's card is its first channel, the
 * screen's to draw.
 */
data class MoreToWatch(val row: ScreenRow, val index: Int) {
    /** Tells this card from its row's others, whichever server it is on: what keeps a card in its place. */
    val key: String get() = row.cardIdAt(index)

    /** The name on its picture: its row's. */
    val label: String get() = row.heading().first
}

/**
 * A title as More to watch tells one from another: a show is one title
 * whichever episode a card is of, and a title on several servers is one (its
 * TMDB id says so). [keys] are the ways to know it.
 */
class HomeTitle internal constructor(internal val keys: Set<String>)

/** What Continue watching's card is of: its show for an episode, else its movie. */
val ContinueItem.homeTitle: HomeTitle
    get() = if (kind == ContinueItem.Kind.Episode) title("show", where.serverId, showId, tmdbId) else title("movie", where.serverId, movieId, tmdbId)

/** What the server's pick is of: its show for an episode or a show, else its movie. */
val Hero.homeTitle: HomeTitle
    get() = if (kind == Hero.Kind.Movie) title("movie", null, movieId, null) else title("show", null, showId, null)

private val BrowseItem.homeTitle: HomeTitle
    get() = when (kind) {
        ItemKind.Movie -> title("movie", where.serverId, id, tmdbId)
        ItemKind.Show -> title("show", where.serverId, id, tmdbId)
        ItemKind.Unmatched -> title("file", where.serverId, id, null)
    }

private val EpisodeCard.homeTitle: HomeTitle get() = title("show", where.serverId, showId, showTmdbId)

private fun title(kind: String, serverId: String?, id: Long?, tmdbId: Long?): HomeTitle = HomeTitle(
    buildSet {
        if (id != null) add("$kind:${serverId.orEmpty()}:$id")
        if (tmdbId != null && tmdbId > 0) add("$kind:tmdb:$tmdbId")
    },
)

/**
 * More to watch for Home's [rows] (those drawn, in the person's order, the
 * lead's title already out of Continue watching) under [lead]: from each row
 * its first card whose title isn't on screen yet (not the lead, not one an
 * earlier card shows) and can be watched from here (not finished, not an
 * episode the library doesn't have), up to [MORE_TO_WATCH_MAX]. A row with
 * nothing left gives none; a Live TV row, drawn only where there are
 * channels, gives its first.
 *
 * [before] is what the screen shows already: those rows keep their places
 * and their cards while they can, and a row that arrives later (another
 * server's, Live TV once its channels are in) adds its card at the end, so
 * nothing on screen moves.
 */
fun moreToWatch(lead: HomeTitle?, rows: List<ScreenRow>, before: List<MoreToWatch> = emptyList()): List<MoreToWatch> {
    val seen = HashSet<String>().apply { lead?.let { addAll(it.keys) } }
    val shown = before.associate { it.row.id to it.key }
    val byId = rows.associateBy { it.id }
    val kept = before.mapNotNull { byId[it.row.id] }.distinctBy { it.id }
    val order = kept + rows.filter { it.id !in shown }
    val cards = mutableListOf<MoreToWatch>()
    for (row in order) {
        if (cards.size == MORE_TO_WATCH_MAX) break
        val index = row.pick(seen, shown[row.id]) ?: continue
        row.titleAt(index)?.let { seen += it.keys }
        cards += MoreToWatch(row, index)
    }
    return cards
}

/** The row's card for More to watch: the one it showed before while it still can, else its first that can. */
private fun ScreenRow.pick(seen: Set<String>, before: String?): Int? {
    if (style == RowStyle.Live) return 0
    fun open(i: Int) = watchable(i) && titleAt(i)?.keys?.none { it in seen } != false
    val count = cardCount
    if (before != null) (0 until count).firstOrNull { cardIdAt(it) == before && open(it) }?.let { return it }
    return (0 until count).firstOrNull(::open)
}

private fun ScreenRow.watchable(i: Int): Boolean = when (style) {
    RowStyle.Continue -> true
    RowStyle.Episode -> episodes[i].let { it.hasFile && !it.watched }
    RowStyle.Poster, RowStyle.Wide -> !items[i].watched
    RowStyle.Live -> true
}

private fun ScreenRow.titleAt(i: Int): HomeTitle? = when (style) {
    RowStyle.Continue -> continueItems.getOrNull(i)?.homeTitle
    RowStyle.Episode -> episodes.getOrNull(i)?.homeTitle
    RowStyle.Poster, RowStyle.Wide -> items.getOrNull(i)?.homeTitle
    RowStyle.Live -> null
}

/** The card at [i] within its row, on whichever server: a file partway through, an episode, or a title. */
private fun ScreenRow.cardIdAt(i: Int): String = when (style) {
    RowStyle.Continue -> continueItems[i].let { "${it.where.serverId.orEmpty()}:f${it.fileId}" }
    RowStyle.Episode -> episodes[i].let { "${it.where.serverId.orEmpty()}:e${it.episodeId}" }
    RowStyle.Poster, RowStyle.Wide -> items[i].let { "${it.where.serverId.orEmpty()}:${it.kind}${it.id}" }
    RowStyle.Live -> "live"
}

/**
 * What a movie's or show's card says under its title in More to watch,
 * where the lead above stays as it is: "2 new episodes · S03 E07 · added
 * today" for a show, "Out Nov 21 · 1 h 48 min" in a row of
 * releases, "2024 · 1 h 41 min" from a list, "1 h 58 min · added today"
 * otherwise; "· On Cabin" after it for a title only another server has.
 */
fun BrowseItem.moreToWatchLine(row: ScreenRow): String {
    val runtime = runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60_000L) }
    val parts = when {
        row.listId != null -> listOf(year?.toString(), if (kind == ItemKind.Show) seasonCount?.let { plural(it, "season") } else runtime)
        kind == ItemKind.Show -> listOf(newEpisodeCount?.takeIf { it > 0 }?.let { plural(it, "new episode") } ?: episodesLeftLine(), subtitle)
        kind == ItemKind.Movie && row.style == RowStyle.Wide && releaseDate != null -> listOf(monthDay(releaseDate)?.let { "Out $it" }, runtime)
        kind == ItemKind.Unmatched -> listOf(fileName)
        else -> listOf(runtime, subtitle)
    }
    return (parts + where.cardLine()).filterNot { it.isNullOrBlank() }.distinct().joinToString(" · ")
}

/** "S04 E01 · aired yesterday · 48 min", and "· On Cabin" for an episode only another server has. */
fun EpisodeCard.moreToWatchLine(today: LocalDate = LocalDate.now()): String = listOfNotNull(
    episodeCode(season, episode),
    formatDay(airDate, today)?.let { "aired $it" },
    runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60_000L) },
    where.cardLine(),
).joinToString(" · ")
