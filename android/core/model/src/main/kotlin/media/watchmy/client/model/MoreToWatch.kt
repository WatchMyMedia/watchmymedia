package media.watchmy.client.model

import java.time.LocalDate
import java.time.format.TextStyle
import java.time.temporal.ChronoUnit
import java.util.Locale

/*
 * More to watch: under the title a TV's Home opens on, one card from each of
 * Home's rows, in the person's order, so the first screen shows what else is
 * here as well as what they were watching. The rows still follow, a screen
 * each. The Samsung, LG and Apple TV apps pick the cards by the same rule,
 * and all three run the same cases (web/src/lib/moreToWatch.cases.json).
 */

/** At most this many cards; the rows past them are still below, a screen each. */
const val MORE_TO_WATCH_MAX = 8

/** The heading over the cards. */
const val MORE_TO_WATCH = "More to watch"

/** Live TV's row as Home names it: "On now" where the server has listings, else "Live TV". */
fun liveRowName(listings: Boolean): String = if (listings) ON_NOW else LIVE_TV

/** Live TV's row with listings, and what is on now. */
const val ON_NOW = "On now"

/** Live TV, the row without listings and the section. */
const val LIVE_TV = "Live TV"

/** Live TV's card in More to watch, which is its first channel: its key in the strip. */
private const val LIVE_CARD = "live"

/**
 * One card of More to watch: the card at [index] of [row], which it does and
 * offers what it does there. A Live TV row's card is its first channel, the
 * screen's to draw.
 */
data class MoreToWatch(val row: ScreenRow, val index: Int) {
    /** Tells this card from its row's others, whichever server it is on ([cardKey]): what keeps a card in its place. */
    val key: String get() = row.cardKey(index) ?: LIVE_CARD

    /** The name on its picture: its row's, and Live TV's as its row is named ([liveRowName]). */
    fun label(liveListings: Boolean): String = if (row.style == RowStyle.Live) liveRowName(liveListings) else row.heading().first

    /** What it is of, which no card after it shows again; null for Live TV's. */
    val title: HomeTitle? get() = row.titleAt(index)
}

/**
 * More to watch as it was last given: every row id it was given, in order,
 * and the cards it gave. The next pick keeps those cards while the row ids
 * stay the same ([moreToWatch]).
 */
data class MoreToWatchPick(val rowIds: List<String>, val cards: List<MoreToWatch>)

/**
 * A title as More to watch tells one from another: a show is one title
 * whichever episode a card is of, and a title on several servers is one (its
 * TMDB id says so). [keys] are the ways to know it.
 */
class HomeTitle internal constructor(internal val keys: Set<TitleKey>)

/** One way to know a title: by its id on a server ([serverId] null is the server in use), or by its TMDB id. */
internal sealed interface TitleKey {
    data class Local(val kind: String, val serverId: String?, val id: Long) : TitleKey

    data class Tmdb(val kind: String, val tmdbId: Long) : TitleKey
}

/** What Continue watching's card is of: its show for an episode, else its movie. */
val ContinueItem.homeTitle: HomeTitle
    get() = if (kind == ContinueItem.Kind.Episode) title("show", where.serverId, showId, tmdbId) else title("movie", where.serverId, movieId, tmdbId)

/**
 * What the server's pick is of: its show for an episode or a show, else its
 * movie. It carries no TMDB id; [moreToWatch] finds it in Home's rows.
 */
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
        if (id != null) add(TitleKey.Local(kind, serverId, id))
        if (tmdbId != null && tmdbId > 0) add(TitleKey.Tmdb(kind, tmdbId))
    },
)

/**
 * More to watch for Home's [rows] under [lead]. [rows] are every row Home
 * has, in the person's order, empty ones and the lead's own Continue watching
 * included; Live TV's gives a card only where the TV draws its row ([live]:
 * it has a channel to show).
 *
 * Each row gives its first card whose title isn't on screen yet (not the
 * lead's, not one an earlier card shows) and can be watched from here: an
 * episode with a file, not watched; a movie or show not finished (watched
 * with nothing in progress; one being watched again counts); never a file
 * TMDB hasn't matched. Up to [MORE_TO_WATCH_MAX]; a row with nothing left
 * gives none.
 *
 * [before] is what the strip showed last. While its row ids are these, in
 * this order, its cards come first, in their order, each keeping its title
 * while its row still has it and it isn't on screen already, and the other
 * rows follow in the person's order: a row that answered late (another
 * server's, Live TV once its channels are in) adds its card at the end, so
 * nothing on screen moves. When the rows changed (Edit rows moved, hid or
 * added one; Continue watching came back), it starts again in the person's
 * order.
 */
fun moreToWatch(lead: HomeTitle?, rows: List<ScreenRow>, live: Boolean, before: MoreToWatchPick? = null): MoreToWatchPick {
    val ids = rows.map { it.id }
    val seen = HashSet<TitleKey>()
    lead?.let { seen += it.keysAmong(rows) }
    val kept = before?.takeIf { it.rowIds == ids }?.cards.orEmpty()
    val byId = rows.associateBy { it.id }
    val keptRows = kept.mapNotNull { byId[it.row.id] }.distinctBy { it.id }
    val keptIds = keptRows.mapTo(HashSet()) { it.id }
    val was = kept.associate { it.row.id to it.title }
    val cards = mutableListOf<MoreToWatch>()
    for (row in keptRows + rows.filter { it.id !in keptIds }) {
        if (cards.size == MORE_TO_WATCH_MAX) break
        val index = row.pick(seen, was[row.id], live) ?: continue
        row.titleAt(index)?.let { seen += it.keys }
        cards += MoreToWatch(row, index)
    }
    return MoreToWatchPick(ids, cards)
}

/**
 * The lead's ways to be known, with those of its title where Home's rows
 * have it on the server in use (by kind and id there): the server's pick
 * carries no TMDB id, and its title on another server is still the same.
 */
private fun HomeTitle.keysAmong(rows: List<ScreenRow>): Set<TitleKey> {
    val here = keys.filterTo(HashSet()) { it is TitleKey.Local && it.serverId == null }
    if (here.isEmpty()) return keys
    val found = rows.flatMap { row -> (0 until row.cardCount).mapNotNull { row.titleAt(it) } }.filter { t -> t.keys.any { it in here } }
    return keys + found.flatMap { it.keys }
}

/** The row's card for More to watch: the title it showed before ([was]) while it still can, else its first that can. */
private fun ScreenRow.pick(seen: Set<TitleKey>, was: HomeTitle?, live: Boolean): Int? {
    if (style == RowStyle.Live) return if (live) 0 else null
    fun open(i: Int) = watchable(i) && titleAt(i)?.keys?.none { it in seen } == true
    val indices = 0 until cardCount
    if (was != null) indices.firstOrNull { i -> open(i) && titleAt(i)?.keys?.any { it in was.keys } == true }?.let { return it }
    return indices.firstOrNull(::open)
}

private fun ScreenRow.watchable(i: Int): Boolean = when (style) {
    RowStyle.Continue -> true
    RowStyle.Episode -> episodes[i].let { it.hasFile && !it.watched }
    RowStyle.Poster, RowStyle.Wide -> items[i].let { it.kind != ItemKind.Unmatched && !it.finished }
    RowStyle.Live -> true
}

/** Watched, with nothing in progress: a title being watched again isn't finished. */
private val BrowseItem.finished: Boolean get() = watched && (progress ?: 0f) <= 0f

private fun ScreenRow.titleAt(i: Int): HomeTitle? = when (style) {
    RowStyle.Continue -> continueItems.getOrNull(i)?.homeTitle
    RowStyle.Episode -> episodes.getOrNull(i)?.homeTitle
    RowStyle.Poster, RowStyle.Wide -> items.getOrNull(i)?.homeTitle
    RowStyle.Live -> null
}

/**
 * What the card says under its title, since the lead above stays as it is:
 * Continue watching's "S02 E04 · 12 min left · ends 8:24 PM" from [nowMs]
 * in [format]'s zone, an episode's "S04 E01 · aired yesterday · 48 min", a
 * title's as [BrowseItem.moreToWatchLine]. A title on another server ends
 * with the server words its row's own card uses. None for Live TV's, which
 * says what is on.
 */
fun MoreToWatch.line(nowMs: Long, format: LiveClockFormat): String? = when (row.style) {
    RowStyle.Continue -> row.continueItems[index].moreToWatchLine(nowMs, format)
    RowStyle.Episode -> row.episodes[index].moreToWatchLine(format.zoned(nowMs).toLocalDate())
    RowStyle.Poster, RowStyle.Wide -> row.items[index].moreToWatchLine(row, nowMs, format)
    RowStyle.Live -> null
}

/**
 * "S02 E04 · 12 min left · ends 8:24 PM", or "1 h 5 min left · ends 9:17 PM"
 * for a movie, the card's own "Next · S03 E04 · 42 min" for the next episode
 * of a show (with no end, as every app says it), and "· from Cabin" where
 * Resume plays another server's copy.
 */
fun ContinueItem.moreToWatchLine(nowMs: Long, format: LiveClockFormat): String = listOfNotNull(
    remainingLine,
    endsAt(remainingMs, nowMs, format).takeUnless { next },
    where.cardLine(resumes = true),
).joinToString(" · ")

/**
 * What a movie's or show's card says under its title in More to watch: in a
 * row of additions, "2 new episodes · added today" for a show, its episode
 * code when it has none new ("S03 E07 · added Nov 12"), and
 * "1 h 58 min · added Tuesday" for a movie, the day it was added
 * ([addedAtMs], an instant) worded in [format]'s zone as it is at [nowMs];
 * "Out Nov 21 · 1 h 48 min" in a row of releases (a calendar day, which no
 * zone moves); "2024 · 1 h 41 min" or "2019 · 3 seasons" from a list; and
 * "· On Cabin" after it for a title only another server has.
 */
fun BrowseItem.moreToWatchLine(row: ScreenRow, nowMs: Long, format: LiveClockFormat): String {
    val runtime = runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60_000L) }
    val added = addedAtMs?.takeIf { row.ofAdditions }?.let { addedLine(format.zoned(it).toLocalDate(), format.zoned(nowMs).toLocalDate()) }
    val parts = when {
        row.listId != null -> listOf(year?.toString(), if (kind == ItemKind.Show) seasonCount?.let { plural(it, "season") } else runtime)
        kind == ItemKind.Show -> listOf(newEpisodeCount?.takeIf { it > 0 }?.let { plural(it, "new episode") } ?: subtitle?.let(::spacedCode), added)
        kind == ItemKind.Movie && row.ofReleases && releaseDate != null -> listOf(monthDay(releaseDate)?.let { "Out $it" }, runtime)
        else -> listOf(runtime, added)
    }
    return (parts + where.cardLine()).filterNot { it.isNullOrBlank() }.distinct().joinToString(" · ")
}

/** A row of additions, whose cards say when they were added: Recently added, or a row whose See all sorts by when added. */
private val ScreenRow.ofAdditions: Boolean
    get() = id == RowIds.RECENTLY_ADDED_SHOWS || id == RowIds.RECENTLY_ADDED_MOVIES || id == RowIds.RECENTLY_ADDED || sortsBy(ItemSort.Added)

/** A row of releases: Recently released, or a row whose See all sorts by release date. */
private val ScreenRow.ofReleases: Boolean get() = id == RowIds.RECENTLY_RELEASED || sortsBy(ItemSort.Released)

private fun ScreenRow.sortsBy(sort: ItemSort): Boolean = (seeAll as? RowLink.Library)?.sort == sort

/** "added today", "added yesterday", the weekday from two to six days ago ("added Tuesday"), else "added Nov 12" (with the year when it isn't this year). */
internal fun addedLine(added: LocalDate, today: LocalDate): String {
    val day = when (ChronoUnit.DAYS.between(added, today)) {
        0L -> "today"
        1L -> "yesterday"
        in 2L..6L -> added.dayOfWeek.getDisplayName(TextStyle.FULL, Locale.ENGLISH)
        else -> if (added.year == today.year) monthDay(added) else "${monthDay(added)}, ${added.year}"
    }
    return "added $day"
}

/** A show card's line from the server ("S03E07", "Season 1") with the episode code spaced as the apps write it: "S03 E07". */
private fun spacedCode(subtitle: String): String = EPISODE_CODE.replace(subtitle) { "S${it.groupValues[1]} E${it.groupValues[2]}" }

private val EPISODE_CODE = Regex("""\bS(\d+)E(\d+)\b""")

/** "S04 E01 · aired yesterday · 48 min", and "· On Cabin" for an episode only another server has. */
fun EpisodeCard.moreToWatchLine(today: LocalDate = LocalDate.now()): String = listOfNotNull(
    episodeCode(season, episode),
    formatDay(airDate, today)?.let { "aired $it" },
    runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60_000L) },
    where.cardLine(),
).joinToString(" · ")
