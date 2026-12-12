package media.watchmy.client.model

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow

// Rows people arrange on Home and each library's Movies or TV screen, and rows
// made from lists. The server orders and fills the
// rows; the apps draw them by style and skip a style they don't know.

/** The server API level that brought arranged rows and rows made from lists; below it the screens keep their fixed rows. */
const val ROWS_API_LEVEL = 22

/** The screens a person arranges: Home, and each library's Movies or TV screen. */
object RowScreens {
    const val HOME = "home"

    fun library(libraryId: Long): String = "library-$libraryId"

    /** The library a `library-<id>` screen is for; null for Home and anything else. */
    fun libraryId(screen: String): Long? = screen.removePrefix("library-").takeIf { screen.startsWith("library-") }?.toLongOrNull()
}

/** The built-in rows' IDs; a list's row is `list:<id>`. */
object RowIds {
    const val CONTINUE = "continue"

    /** New from shows you follow (from [FOLLOWS_API_LEVEL]): an episode row the server fills. */
    const val FOLLOWED = "followed"
    const val LIVE = "live"
    const val RECENTLY_ADDED_SHOWS = "recentlyAddedShows"
    const val RECENTLY_AIRED = "recentlyAired"
    const val RECENTLY_ADDED_MOVIES = "recentlyAddedMovies"
    const val RECENTLY_RELEASED = "recentlyReleased"

    /** A library screen's Recently added. */
    const val RECENTLY_ADDED = "recentlyAdded"

    fun list(listId: Long): String = "list:$listId"
}

/**
 * How a row is drawn. The server sends the style as a plain string; [of]
 * is null for one this app doesn't know, and that row is skipped.
 */
enum class RowStyle(val wire: String) {
    /** 2:3 posters ([ScreenRow.items]). */
    Poster("poster"),

    /** 16:9 cards ([ScreenRow.items]): Recently released by default, and any row of titles someone turns wide. */
    Wide("wide"),

    /** Episode cards ([ScreenRow.episodes]), as Recently aired. */
    Episode("episode"),

    /** Continue watching ([ScreenRow.continueItems]). */
    Continue("continue"),

    /** No items: the app draws its Live TV row (On now, or Watch a channel) in this place. */
    Live("live"),
    ;

    companion object {
        fun of(value: String): RowStyle? = entries.firstOrNull { it.wire == value }
    }
}

/** Where a row's See all goes; a kind this app doesn't know has no See all. */
sealed interface RowLink {
    /** The library's grid with these options. */
    data class Library(val libraryId: Long, val sort: ItemSort? = null, val filter: ItemFilter? = null, val genre: String? = null, val decade: Int? = null) : RowLink

    /** The list's page. */
    data class ToList(val listId: Long) : RowLink
}

/** Where a list comes from, for the row's line ("From TMDB"). [kind] is a plain string: tmdb, mdblist, library or import. */
data class RowSource(val kind: String, val name: String, val url: String? = null)

/** One row of a screen, in the person's order. */
data class ScreenRow(
    val id: String,
    val style: RowStyle,
    val title: String,
    /** Lists: "18 of 50 · From TMDB". */
    val subtitle: String? = null,
    val items: List<BrowseItem> = emptyList(),
    val episodes: List<EpisodeCard> = emptyList(),
    val continueItems: List<ContinueItem> = emptyList(),
    val seeAll: RowLink? = null,
    val source: RowSource? = null,
    val listId: Long? = null,
    /**
     * The title puts what the row holds first ("Movies · Recently added"), as
     * Home's built-in titles do from [ROW_FORMATS_API_LEVEL]; older servers
     * send "Recently added · Movies". [category] reads it.
     */
    val typeFirst: Boolean = false,
    /**
     * The person's Tonight row ([AI_API_LEVEL]): its picks are [items], each
     * with its reason; with [TonightState.Offer] it has no cards and offers
     * to turn Tonight on, which only the phone and tablet draw.
     */
    val tonight: Tonight? = null,
) {
    /** It has something to draw. A Live TV row is the app's to fill, so it always has; so has Tonight's offer. */
    val hasContent: Boolean
        get() = when (style) {
            RowStyle.Poster, RowStyle.Wide -> items.isNotEmpty() || tonight?.state == TonightState.Offer
            RowStyle.Episode -> episodes.isNotEmpty()
            RowStyle.Continue -> continueItems.isNotEmpty()
            RowStyle.Live -> true
        }
}

/**
 * The row's heading as the screens draw it: the title, and the smaller words
 * beside it. A list's line ("18 of 50 · From TMDB") goes beside its name; a
 * built-in title splits at its dot, the bold part first: "Movies" beside
 * "Recently added" from [ROW_FORMATS_API_LEVEL], "Recently added" beside
 * "Movies" from older servers.
 */
fun ScreenRow.heading(): Pair<String, String?> {
    if (subtitle != null) return title to subtitle
    val dot = title.indexOf(" · ")
    if (dot <= 0) return title to null
    return title.substring(0, dot) to title.substring(dot + 3).ifBlank { null }
}

/**
 * What the row is, where it is named in a few words (the TV's and tablet's
 * panel kicker, More to watch): "Recently added" from Home's "Movies ·
 * Recently added" ([ScreenRow.typeFirst]), and from an older server's
 * "Recently added · Movies"; a list's name, or a one-part title, as it is.
 */
fun ScreenRow.category(): String {
    val (first, second) = heading()
    return if (typeFirst && subtitle == null && second != null) second else first
}

/**
 * A row of releases, whose cards say when each came out: Recently released,
 * or a row whose See all sorts by release date. Only these put a release
 * date on a wide card, or "Released …" in the panel: a wide row says nothing
 * about which row it is.
 */
val ScreenRow.ofReleases: Boolean get() = id == RowIds.RECENTLY_RELEASED || (seeAll as? RowLink.Library)?.sort == ItemSort.Released

/**
 * The line under a title's card in [row], whichever format the row is drawn
 * in: the release date in a row of releases ([ofReleases]), else what the
 * server says of it (a show's newest episode, "Season 1") or its year.
 */
fun BrowseItem.lineIn(row: ScreenRow): String? =
    (if (row.ofReleases) formatDate(releaseDate) else null) ?: subtitle ?: year?.toString()

/** Home in the person's order: [HomeData.rows] is set, and the fixed arrays are empty. */
val HomeData.arranged: Boolean get() = rows != null

/**
 * The rows this app draws, in order: the Live TV row only where there are
 * channels to put in it ([live]), and Tonight's offer only where it is
 * drawn as a row ([offers]: the TV asks in Settings instead). The tablet's
 * Continue beside the hero and the TV's first focus go by the first of these.
 */
fun List<ScreenRow>.drawn(live: Boolean, offers: Boolean = true): List<ScreenRow> =
    filter { it.hasContent && (it.style != RowStyle.Live || live) && (offers || it.tonight?.state != TonightState.Offer) }

/** Every episode card Home holds: Recently aired's, and arranged rows' (the hero names its episode from them). */
val HomeData.episodeCards: List<EpisodeCard> get() = recentlyAired + rows.orEmpty().flatMap { it.episodes }

/**
 * Continue watching as Home has it: the arranged Continue row's, else the
 * fixed array. Null when Home is arranged without a Continue row (the person
 * hid it, or nothing is partway), so a caller that needs the list asks for it.
 */
val HomeData.continueRow: List<ContinueItem>?
    get() {
        val rows = rows ?: return continueWatching
        return rows.firstOrNull { it.style == RowStyle.Continue }?.continueItems
    }

/** Home without [item] in Continue watching, fixed or arranged: taken off the row, its place kept on the server. */
fun HomeData.withoutContinue(item: ContinueItem): HomeData {
    fun List<ContinueItem>.without() = filterNot { it.fileId == item.fileId && it.kind == item.kind && it.where.serverId == item.where.serverId }
    return copy(continueWatching = continueWatching.without(), rows = rows?.map { r -> if (r.style == RowStyle.Continue) r.copy(continueItems = r.continueItems.without()) else r })
}

/** Every movie and show card on Home, fixed or arranged. */
internal val HomeData.allItems: List<BrowseItem>
    get() = recentlyAddedShows + recentlyAddedMovies + recentlyReleased + rows.orEmpty().flatMap { it.items }

/** The rows as they read once [target] is marked: as [HomeData.withWatched] does for the fixed rows. */
fun List<ScreenRow>.withWatched(target: WatchTarget, watched: Boolean): List<ScreenRow> {
    fun List<BrowseItem>.marked(kind: ItemKind, id: Long) = map { if (it.kind == kind && it.id == id) it.withWatched(watched) else it }
    fun List<EpisodeCard>.marked(which: (EpisodeCard) -> Boolean) = map { if (it.hasFile && which(it)) it.copy(watched = watched) else it }
    val episode = ContinueItem.Kind.Episode
    return map { row ->
        when (target) {
            is WatchTarget.Movie -> row.copy(
                items = row.items.marked(ItemKind.Movie, target.id),
                continueItems = row.continueItems.filterNot { it.kind == ContinueItem.Kind.Movie && it.movieId == target.id },
            )
            is WatchTarget.Episode -> row.copy(
                episodes = row.episodes.marked { it.episodeId == target.id },
                continueItems = row.continueItems.filterNot { it.kind == episode && it.episodeId == target.id },
            )
            is WatchTarget.Season -> row.copy(
                episodes = row.episodes.marked { it.showId == target.showId && it.season == target.number },
                continueItems = row.continueItems.filterNot { it.kind == episode && it.showId == target.showId && it.season == target.number },
            )
            is WatchTarget.Show -> row.copy(
                items = row.items.marked(ItemKind.Show, target.id),
                episodes = row.episodes.marked { it.showId == target.id },
                continueItems = row.continueItems.filterNot { it.kind == episode && it.showId == target.id },
            )
        }
    }
}

/** Who a list is for. */
enum class ListOwner { Me, Everyone }

/** One row a person can place on a screen, for the editor. */
data class RowLayoutEntry(
    val id: String,
    val title: String,
    /** As [ScreenRow.style], the style it is drawn in, a plain string: [drawable] is false for one this app can't draw. */
    val style: String,
    val kind: Kind,
    /** Hidden by the person, or a list made for another screen and not placed here yet: Add a row offers it. */
    val hidden: Boolean,
    /** Drawn now: not hidden, has something to show, and within the screen's 30 rows. */
    val shown: Boolean,
    /** Why a row that isn't hidden isn't drawn ("Nothing from this list is in your library yet"). */
    val note: String? = null,
    val listId: Long? = null,
    val owner: ListOwner? = null,
    /**
     * The styles the person can choose for it, from [ROW_FORMATS_API_LEVEL]:
     * poster and wide for a row of titles, none for the others (and none from
     * an older server).
     */
    val styles: List<String> = emptyList(),
    /** The style it has when the person hasn't chosen one: the household's choice, else the built-in one. */
    val defaultStyle: String? = null,
) {
    enum class Kind { Builtin, List, Other }

    /** This app draws its style; a row from a newer server is still placed, for the apps that draw it. */
    val drawable: Boolean get() = RowStyle.of(style) != null

    /** Posters or Wide cards can be chosen for it: its [styles] hold both, and it is drawn as one of them. */
    val formatChoosable: Boolean
        get() = RowStyle.Poster.wire in styles && RowStyle.Wide.wire in styles && (style == RowStyle.Poster.wire || style == RowStyle.Wide.wire)
}

/** The two formats a row of titles can take, as every editor names them. */
object RowFormats {
    const val POSTERS = "Posters"
    const val WIDE = "Wide cards"

    /** "Posters" or "Wide cards" for a style; null for any other. */
    fun name(style: String): String? = when (style) {
        RowStyle.Poster.wire -> POSTERS
        RowStyle.Wide.wire -> WIDE
        else -> null
    }
}

/** A screen's rows in order, for the editor. [customized] false: it follows the household's default. */
data class RowLayout(val screen: String, val rows: List<RowLayoutEntry>, val customized: Boolean)

/**
 * One row in a saved order. [style] is its format, for a row whose format can
 * be chosen; null leaves the format saved for it as it is.
 */
data class RowPlacement(val id: String, val hidden: Boolean, val style: String? = null)

/** The order to save: every row, hidden ones too, so each keeps its place, and each row of titles its format. */
fun List<RowLayoutEntry>.placements(): List<RowPlacement> = map { RowPlacement(it.id, it.hidden, it.style.takeIf { _ -> it.formatChoosable }) }

/** [id] moved [by] places (−1 up, +1 down), stopping at the ends. */
fun List<RowLayoutEntry>.moved(id: String, by: Int): List<RowLayoutEntry> {
    val from = indexOfFirst { it.id == id }
    if (from < 0) return this
    return movedFrom(from, (from + by).coerceIn(0, lastIndex))
}

/** The row at [from] put at [to], as a drag leaves it. */
fun List<RowLayoutEntry>.movedFrom(from: Int, to: Int): List<RowLayoutEntry> {
    if (from !in indices || to !in indices || from == to) return this
    return toMutableList().apply { add(to, removeAt(from)) }
}

/** [id] hidden or shown again in its place. */
fun List<RowLayoutEntry>.withHidden(id: String, hidden: Boolean): List<RowLayoutEntry> =
    map { if (it.id == id) it.copy(hidden = hidden, shown = !hidden && it.shown) else it }

/** [id] drawn in [style] (poster or wide), where it can be: a style its [RowLayoutEntry.styles] don't hold changes nothing. */
fun List<RowLayoutEntry>.withStyle(id: String, style: String): List<RowLayoutEntry> =
    map { if (it.id == id && it.formatChoosable && style in it.styles) it.copy(style = style) else it }

/** Add a row: [id] shown again where it was. */
fun List<RowLayoutEntry>.added(id: String): List<RowLayoutEntry> = withHidden(id, false)

/** What Add a row offers: the hidden rows. */
val List<RowLayoutEntry>.addable: List<RowLayoutEntry> get() = filter { it.hidden }

/** The same rows in the same order, hidden alike and in the same formats: nothing to save. */
fun List<RowLayoutEntry>.sameOrderAs(other: List<RowLayoutEntry>): Boolean = placements() == other.placements()

/** A screen draws at most this many rows; the editor says so past it. */
const val MAX_ROWS_ON_SCREEN = 30

/** More rows are shown than the screen draws: the editor's notice. */
val List<RowLayoutEntry>.overLimit: Boolean get() = count { !it.hidden } > MAX_ROWS_ON_SCREEN

/** "18 of 50" for a list's row, from what the list has. */
private fun MediaList.countLine(): String = "$inLibrary of $entries"

/** Who a list is for, as the editor names it: "For everyone", "Your list". */
fun ListOwner.label(): String = when (this) {
    ListOwner.Me -> "Your list"
    ListOwner.Everyone -> "For everyone"
}

/**
 * The line under a row in the editor: "Built in",
 * "For everyone · 18 of 50 · From TMDB", "Your list · 9 of 24 · Imported",
 * with "Hidden · " before it when hidden, and the format of a row of titles
 * after it ("Built in · Wide cards"). [list] is the row's list, when the
 * lists could be read.
 */
fun RowLayoutEntry.editorLine(list: MediaList? = null): String {
    val line = when {
        !drawable -> "Shown in newer versions of the app"
        kind == RowLayoutEntry.Kind.List -> listOfNotNull(WatchlistWords.KICKER.takeIf { list?.isWatchlist == true } ?: owner?.label() ?: "List", list?.countLine(), list?.fromLine()).joinToString(" · ")
        style == RowStyle.Live.wire -> "Built in · On now, or Watch a channel"
        else -> "Built in"
    }
    val format = RowFormats.name(style)?.takeIf { formatChoosable }
    val withFormat = if (format != null) "$line · $format" else line
    return if (hidden) "Hidden · $withFormat" else withFormat
}

/** Why a row that isn't hidden isn't drawn ("Not shown: too many rows"), under its line. */
val RowLayoutEntry.notShown: String? get() = note.takeIf { !hidden && !shown }

/**
 * The line under a row Add a row offers: "Hidden · Built in",
 * "From TMDB · 12 of 20 in your library", "From your library · 16 movies".
 */
fun RowLayoutEntry.addLine(list: MediaList? = null): String {
    if (kind != RowLayoutEntry.Kind.List || list == null) return editorLine(list)
    if (list.sourceKind == "library") {
        val noun = when (list.mediaType) {
            "movie" -> "movie"
            "tv" -> "show"
            else -> "title"
        }
        return listOfNotNull(list.fromLine(), plural(list.inLibrary, noun)).joinToString(" · ")
    }
    if (list.isWatchlist) return listOf(WatchlistWords.KICKER, "${list.countLine()} in your library").joinToString(" · ")
    return listOfNotNull(list.fromLine(), "${list.countLine()} in your library").joinToString(" · ")
}

/** A heading in Add a row with its rows; [empty] says there is nothing of its kind at all. */
data class AddRowGroup(val name: String, val rows: List<RowLayoutEntry>, val empty: String? = null)

/**
 * Add a row's groups: the hidden built-in rows, the
 * household's lists and the person's own. A list group says it has none
 * only when there are no such lists at all; one whose lists are all on the
 * screen already is left out, as is a group of built-in rows with none hidden.
 */
fun addRowGroups(entries: List<RowLayoutEntry>, lists: List<MediaList>): List<AddRowGroup> {
    val hidden = entries.addable
    fun listGroup(name: String, owner: ListOwner, empty: String): AddRowGroup? {
        val rows = hidden.filter { it.kind == RowLayoutEntry.Kind.List && (it.owner ?: lists.firstOrNull { l -> l.id == it.listId }?.owner) == owner }
        val any = lists.any { it.owner == owner } || entries.any { it.kind == RowLayoutEntry.Kind.List && it.owner == owner }
        return when {
            rows.isNotEmpty() -> AddRowGroup(name, rows)
            !any -> AddRowGroup(name, emptyList(), empty)
            else -> null
        }
    }
    val builtins = hidden.filter { it.kind != RowLayoutEntry.Kind.List }
    return listOfNotNull(
        AddRowGroup("Built-in rows", builtins).takeIf { builtins.isNotEmpty() },
        listGroup("For everyone", ListOwner.Everyone, "No lists for everyone yet."),
        listGroup("Your lists", ListOwner.Me, "You have no lists yet."),
    )
}

/** Add a row's line about making lists, which phones, tablets and TVs don't do (watchlists they do). */
const val LISTS_ON_THE_WEB = "Lists from TMDB, MDBList and imports are made in WatchMyMedia on the web."

/** The TMDB notice its terms ask for, in About. */
const val TMDB_NOTICE = "This product uses the TMDB API but is not endorsed or certified by TMDB."

/** A list a row is made from. */
data class MediaList(
    val id: Long,
    val name: String,
    /** movie, tv or all; a plain string. */
    val mediaType: String,
    /** tmdb, mdblist, library or import; a plain string. */
    val sourceKind: String,
    val owner: ListOwner?,
    val canEdit: Boolean,
    /** The screen its row was made on: home or library-<id>. */
    val screen: String,
    val limit: Int,
    val entries: Int,
    val inLibrary: Int,
    val notFound: Int = 0,
    val fetching: Boolean = false,
    val fetchedAtMs: Long? = null,
    val nextFetchAtMs: Long? = null,
    /** Why the last fetch failed ("MDBList refused the key"); the list keeps its last good entries. */
    val error: String? = null,
    val errorAtMs: Long? = null,
    val createdAtMs: Long? = null,
    /** The server's words for From <name> ("TMDB", "an IMDb export"); older servers of this level send none. */
    val sourceName: String? = null,
    /** The list's page on TMDB or mdblist.com, when it has one. */
    val sourceUrl: String? = null,
    /** Watchlists: a finished title leaves it. */
    val removeWatched: Boolean = false,
) {
    /** Fetched again from its source; imports and library lists are not. */
    val refreshable: Boolean get() = sourceKind == "tmdb" || sourceKind == "mdblist"

    /** One of the person's watchlists, which they save to and change here. */
    val isWatchlist: Boolean get() = sourceKind == WATCHLIST_KIND
}

/** "TMDB", "MDBList": a source's name as people read it; null for one this app doesn't know. */
fun listSourceName(kind: String): String? = when (kind) {
    "tmdb" -> "TMDB"
    "mdblist" -> "MDBList"
    "library" -> "your library"
    "import" -> "an import"
    else -> null
}

/** "From TMDB", "From your library", "Imported"; null for a source this app doesn't know and the server doesn't name. */
fun MediaList.fromLine(): String? = when (sourceKind) {
    "import" -> "Imported"
    else -> (sourceName?.takeIf { it.isNotBlank() } ?: listSourceName(sourceKind))?.let { "From $it" }
}

/** The list page's kicker: "List · For everyone", "Your list", "Watchlist". */
fun MediaList.kicker(): String = if (isWatchlist) WatchlistWords.KICKER else when (owner) {
    ListOwner.Me -> "Your list"
    ListOwner.Everyone -> "List · For everyone"
    null -> "List"
}

/** "From TMDB · Updated 3 h ago", "Imported Nov 2 · from an IMDb export", "From your library": under the list page's name. */
fun MediaList.sourceLine(now: Long = System.currentTimeMillis()): String? {
    // A watchlist is the person's own: it comes from nowhere and is never fetched.
    if (isWatchlist) return null
    if (sourceKind == "import") {
        val imported = listOfNotNull("Imported", createdAtMs?.let { monthDay(java.time.Instant.ofEpochMilli(it).atZone(java.time.ZoneId.systemDefault())) }).joinToString(" ")
        return listOfNotNull(imported, sourceName?.takeIf { it.isNotBlank() }?.let { "from $it" }).joinToString(" · ")
    }
    val from = fromLine() ?: return null
    val updated = fetchedAtMs?.takeIf { refreshable }?.let { "Updated ${formatAgo(it, now)}" }
    return listOfNotNull(from, updated).joinToString(" · ")
}

/** The question Delete asks: "Delete Halloween?". */
fun MediaList.deleteQuestion(): String = WatchlistWords.deleteQuestion(name)

/**
 * What deleting the list does, under the question: a watchlist's titles
 * stay in the library; another list's row goes from every screen, for
 * everyone only when it is the household's.
 */
fun MediaList.deleteBody(): String = when {
    isWatchlist -> WatchlistWords.deleteBody(inLibrary)
    owner == ListOwner.Everyone -> "Its row goes from every screen, for everyone who sees it. This can’t be undone."
    else -> "Its row goes from every screen. This can’t be undone."
}

/** "18 of 50 in your library · 2 not found"; a watchlist's "12 titles · 9 in your library". */
fun MediaList.summaryLine(): String = if (isWatchlist) WatchlistWords.line(entries, inLibrary) else listOfNotNull("$inLibrary of $entries in your library", notFound.takeIf { it > 0 }?.let { "$it not found" }).joinToString(" · ")

/** "Couldn’t update this list: MDBList refused the key. It’s shown as it was 2 days ago." when the last fetch failed. */
fun MediaList.errorLine(now: Long = System.currentTimeMillis()): String? = error?.let { e ->
    val reason = e.trimEnd('.')
    val asWas = fetchedAtMs?.let { " It’s shown as it was ${formatAgo(it, now)}." }.orEmpty()
    "Couldn’t update this list: $reason.$asWas"
}

/** One title on a list, in the list's order. */
data class MediaListEntry(
    val rank: Int,
    val mediaType: MediaType?,
    /** Null when TMDB couldn't find the title (imports). */
    val tmdbId: Long?,
    val title: String,
    val year: Int?,
    /** TMDB's poster, for a title the library doesn't have. */
    val posterPath: String?,
    /** False for an imported title TMDB couldn't find: Not found. */
    val found: Boolean,
    /** The library's movie or show, when it has the title. */
    val item: BrowseItem? = null,
    /** What Request would do; null when the person may not request or requests aren't set up. */
    val requestState: RequestableState? = null,
    /** On one of the person's watchlists, as the server read it. */
    val watchlisted: Boolean = false,
    /** Watchlists: when the title was saved. */
    val addedAtMs: Long? = null,
) {
    val inLibrary: Boolean get() = item != null

    /** Request offered: missing, found on TMDB, and requestable. */
    val requestable: Boolean get() = item == null && found && tmdbId != null && mediaType != null && requestState == RequestableState.Requestable

    /** The entry as the request sheet takes it; null when it can't be asked for. */
    fun requestSubject(): Requestable? {
        val type = mediaType ?: return null
        val id = tmdbId ?: return null
        return Requestable(type, id, title, year, overview = "", posterPath = posterPath, state = requestState ?: RequestableState.Requestable)
    }

    /** The line under a missing entry's title: "1988 · Not in your library", or "Not found on TMDB". */
    val missingLine: String
        get() = if (!found) "Not found on TMDB" else listOfNotNull(year?.toString(), "Not in your library").joinToString(" · ")

    /** What a missing entry's poster says where it has no Request: "Requested", "Downloading", or "Not in library" without requests. */
    val missingStatus: String?
        get() = when {
            !found || requestable -> null
            requestState == RequestableState.Requested -> "Requested"
            requestState == RequestableState.Downloading -> "Downloading"
            requestState == RequestableState.Available -> "Available soon"
            else -> "Not in library"
        }
}

/**
 * The entry's key in a list page's grid: its rank, except on a watchlist,
 * whose entries are numbered afresh with every read (a removal moves every
 * title after it up one), so there it is the title itself.
 */
fun MediaListEntry.gridKey(watchlist: Boolean): String {
    val title = watchlistTitle()?.key
    return if (watchlist && title != null) "${title.type}:${title.tmdbId}" else "rank:$rank"
}

/** A page of a list's entries. */
data class MediaListEntries(val items: List<MediaListEntry>, val total: Int, val inLibrary: Int)

/** rows.changed or lists.changed, so the screens that show them read them again. */
sealed interface RowsChange {
    /** A screen's layout changed; [screen] null after a reconnection, when any may have. */
    data class Layout(val screen: String?) : RowsChange

    /** A list was made, changed, deleted or refreshed with new entries; [listId] null after a reconnection. */
    data class Lists(val listId: Long?) : RowsChange

    /**
     * Whether a screen showing [screen] reads again: its layout, or any list
     * (a list's row may be on it). Home's also comes when a watchlist is
     * made, renamed or deleted, which is a row on every screen.
     */
    fun affects(screen: String): Boolean = when (this) {
        is Layout -> this.screen == null || this.screen == screen || this.screen == RowScreens.HOME
        is Lists -> true
    }
}

/**
 * Arranging rows and reading lists on the server in use.
 * Below [ROWS_API_LEVEL] [supported] is false and nothing else is
 * called. Methods throw [ApiException].
 */
interface RowsRepository {
    /** The server arranges rows: [ROWS_API_LEVEL] or later. */
    val supported: Boolean

    suspend fun layout(screen: String): RowLayout

    /** Saves [rows] in order; the reply is the layout as the server now has it. */
    suspend fun saveLayout(screen: String, rows: List<RowPlacement>): RowLayout

    /** Back to the household's default. */
    suspend fun resetLayout(screen: String): RowLayout

    /** The person's own lists, then the household's. */
    suspend fun lists(): List<MediaList>

    suspend fun list(id: Long): MediaList

    /**
     * A page of the list's entries. [sort] and [type] (a watchlist's page's
     * sorts and chips, from [WATCHLISTS_API_LEVEL]) are left out when null,
     * so older servers are asked as before.
     */
    suspend fun entries(id: Long, offset: Int = 0, limit: Int = MAX_LIST_ENTRIES, sort: ListSort? = null, type: MediaType? = null): MediaListEntries

    /** Fetches the list again now (409 while a fetch runs). */
    suspend fun refreshList(id: Long): MediaList

    suspend fun deleteList(id: Long)

    val changes: Flow<RowsChange>

    companion object {
        /** The most entries a list keeps. */
        const val MAX_LIST_ENTRIES = 250
    }

    /** Where nothing is arranged: an older server, or no server. */
    object Unavailable : RowsRepository {
        override val supported: Boolean = false

        private fun none(): Nothing = throw ApiException(404, "Update the server to arrange rows.")

        override suspend fun layout(screen: String): RowLayout = none()

        override suspend fun saveLayout(screen: String, rows: List<RowPlacement>): RowLayout = none()

        override suspend fun resetLayout(screen: String): RowLayout = none()

        override suspend fun lists(): List<MediaList> = emptyList()

        override suspend fun list(id: Long): MediaList = none()

        override suspend fun entries(id: Long, offset: Int, limit: Int, sort: ListSort?, type: MediaType?): MediaListEntries = none()

        override suspend fun refreshList(id: Long): MediaList = none()

        override suspend fun deleteList(id: Long) = none()

        override val changes: Flow<RowsChange> = emptyFlow()
    }
}
