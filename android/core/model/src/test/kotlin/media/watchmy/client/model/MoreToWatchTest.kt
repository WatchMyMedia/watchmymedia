package media.watchmy.client.model

import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.util.Locale
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * More to watch: one card from each of Home's rows, under the title Home
 * leads with on a TV. The rule's cases are shared with the Samsung, LG and
 * Apple TV apps (web/src/lib/moreToWatch.cases.json, whose `about` says the
 * rule): each runs through [moreToWatch] and [line] here, from the cases'
 * neutral shape, and the tests after them cover what the cases leave out.
 */
class MoreToWatchTest {
    private val cases: JsonObject = run {
        val path = System.getProperty("wmm.moreToWatchCases") ?: error("wmm.moreToWatchCases isn't set: core:model's build file points it at the shared cases")
        Json.parseToJsonElement(File(path).readText()).jsonObject
    }

    /** The server the app is on: an item without a server is on it. */
    private val here = cases.text("server")!!

    /** Ids the cases leave out (a file's, an episode's), each new. */
    private var nextId = 10_000L

    @Test
    fun `every shared case picks its cards`() {
        val all = cases["cases"]!!.jsonArray.map { it.jsonObject }
        assertTrue("the cases are there", all.isNotEmpty())
        for (case in all) {
            val name = case.text("name")!!
            val rows = case["rows"]!!.jsonArray.map { row(it.jsonObject) }
            val before = case["before"]?.jsonObject?.let { b ->
                MoreToWatchPick(b["rows"]!!.jsonArray.map { it.jsonPrimitive.content }, b["cards"]!!.jsonArray.map { keptCard(it.jsonObject, rows) })
            }
            val pick = moreToWatch(lead(case["lead"]!!.jsonObject), rows, case.flag("live"), before)
            val expected = case["expected"]!!.jsonArray.map { it.jsonObject.let { c -> c.text("row") to c.text("title") } }
            assertEquals(name, expected, pick.cards.map { it.row.id to it.name() })
            assertEquals("$name: the pick remembers the rows it was given", rows.map { it.id }, pick.rowIds)
        }
    }

    @Test
    fun `every shared line reads as the cases say`() {
        val lines = cases["lines"]!!.jsonObject
        val now = Instant.parse(lines.text("now")).toEpochMilli()
        val zone = ZoneId.of(lines.text("timeZone"))
        assertEquals("today is now's day", lines.text("today"), Instant.ofEpochMilli(now).atZone(zone).toLocalDate().toString())
        val format = LiveClockFormat(zone, twentyFourHour = false, locale = Locale.forLanguageTag(lines.text("locale")!!))
        val all = lines["cases"]!!.jsonArray.map { it.jsonObject }
        assertTrue("the lines are there", all.isNotEmpty())
        for (case in all) {
            val row = case["row"]!!.jsonObject
            val card = MoreToWatch(row(row, listOf(case["item"]!!.jsonObject)), 0)
            assertEquals(case.text("name"), case.text("line"), card.line(now, format))
        }
    }

    @Test
    fun `a title on another server ends with the server words its row's own card uses`() {
        val cabin = Where(serverId = "srv-cabin", serverName = "Cabin server")
        val format = LiveClockFormat(ZoneId.of("UTC"), locale = Locale.US)
        val now = Instant.parse("2026-11-29T20:12:00Z").toEpochMilli()
        val movie = MoreToWatch(row(JsonObject(mapOf()), id = "recentlyAddedMovies", style = RowStyle.Poster, items = listOf(browseItem(ItemKind.Movie, 8, runtimeMin = 101, where = cabin))), 0)
        assertEquals("1 h 41 min · On Cabin", movie.line(now, format))
        val partway = ContinueItem(ContinueItem.Kind.Movie, "Film", null, null, null, null, 1, 1, null, null, null, null, positionMs = 600_000, durationMs = 1_200_000, where = cabin)
        assertEquals("Resume plays the Cabin server's copy", "10 min left · ends 8:22 PM · from Cabin", MoreToWatch(ScreenRow(RowIds.CONTINUE, RowStyle.Continue, "Continue watching", continueItems = listOf(partway)), 0).line(now, format))
        val next = ContinueItem(ContinueItem.Kind.Episode, "Show", null, null, null, null, 2, null, 9, 90, 3, 4, positionMs = 0, durationMs = 42 * 60_000L, next = true)
        fun line(c: ContinueItem) = MoreToWatch(ScreenRow(RowIds.CONTINUE, RowStyle.Continue, "Continue watching", continueItems = listOf(c)), 0).line(now, format)
        assertEquals("the next episode says its card's line, with no end", "Next · S03 E04 · 42 min", line(next))
        assertEquals("no length", "Next · S03 E04", line(next.copy(durationMs = 0)))
        assertEquals("New · S03 E04 · 42 min · from Cabin", line(next.copy(isNew = true, where = cabin)))
        val aired = EpisodeCard(7, 3, "Show", 4, 1, "Open Late", "", "2026-11-28", null, null, null, true, 70, false, runtimeMin = 48, where = cabin)
        assertEquals("S04 E01 · aired yesterday · 48 min · On Cabin", MoreToWatch(ScreenRow(RowIds.RECENTLY_AIRED, RowStyle.Episode, "Recently aired", episodes = listOf(aired)), 0).line(now, format))
    }

    @Test
    fun `a day added in another year says the year, and a row sorted by when added says it too`() {
        val today = java.time.LocalDate.parse("2026-11-29")
        assertEquals("added Dec 30, 2025", addedLine(java.time.LocalDate.parse("2025-12-30"), today))
        assertEquals("added Nov 22", addedLine(java.time.LocalDate.parse("2026-11-22"), today))
        val format = LiveClockFormat(ZoneId.of("America/New_York"), locale = Locale.US)
        val now = Instant.parse("2026-11-29T20:12:00Z").toEpochMilli()
        // 02:00 UTC on the 29th is the evening of the 28th in New York: the line's own zone decides the day.
        val late = browseItem(ItemKind.Movie, 9, runtimeMin = 90, addedAtMs = Instant.parse("2026-11-29T02:00:00Z").toEpochMilli())
        val sortedByAdded = ScreenRow("list-of-new", RowStyle.Poster, "New here", items = listOf(late), seeAll = RowLink.Library(1, sort = ItemSort.Added))
        assertEquals("1 h 30 min · added yesterday", MoreToWatch(sortedByAdded, 0).line(now, format))
        // A wide row isn't a row of releases by its look: it says what other rows say.
        val wide = ScreenRow("wide", RowStyle.Wide, "Something wide", items = listOf(browseItem(ItemKind.Movie, 10, runtimeMin = 90, releaseDate = "2026-11-21")))
        assertEquals("1 h 30 min", MoreToWatch(wide, 0).line(now, format))
    }

    @Test
    fun `cards are told apart by server, and Live TV's card goes by its row's name`() {
        val cabin = Where(serverId = "srv-cabin", serverName = "Cabin server")
        val row = ScreenRow(RowIds.RECENTLY_ADDED_MOVIES, RowStyle.Poster, "Recently added · Movies", items = listOf(browseItem(ItemKind.Movie, 5), browseItem(ItemKind.Movie, 5, where = cabin)))
        assertNotEquals("the same number on two servers", MoreToWatch(row, 0).key, MoreToWatch(row, 1).key)
        assertEquals("Recently added", MoreToWatch(row, 0).label(liveListings = true))
        val live = MoreToWatch(ScreenRow(RowIds.LIVE, RowStyle.Live, "Live TV"), 0)
        assertEquals("live", live.key)
        assertEquals(ON_NOW, live.label(liveListings = true))
        assertEquals(LIVE_TV, live.label(liveListings = false))
    }

    @Test
    fun `a pick given back with the same rows keeps every card`() {
        val rows = listOf(
            ScreenRow(RowIds.RECENTLY_ADDED_SHOWS, RowStyle.Poster, "Recently added · TV Shows", items = listOf(browseItem(ItemKind.Show, 3), browseItem(ItemKind.Show, 4))),
            ScreenRow(RowIds.RECENTLY_ADDED_MOVIES, RowStyle.Poster, "Recently added · Movies", items = listOf(browseItem(ItemKind.Movie, 5))),
        )
        val first = moreToWatch(null, rows, live = false)
        assertEquals(first, moreToWatch(null, rows, live = false, before = first))
        assertEquals(listOf(MoreToWatch(rows[0], 0), MoreToWatch(rows[1], 0)), first.cards)
    }

    // The neutral shape, as the app's own types.

    private fun lead(o: JsonObject): HomeTitle = when (o.text("from")) {
        "continue" -> continueItem(o).homeTitle
        "pick" -> Hero(
            kind = when (o.text("type")) {
                "movie" -> Hero.Kind.Movie
                "episode" -> Hero.Kind.Episode
                else -> Hero.Kind.Show
            },
            kicker = "", title = "", facts = "", overview = "", backdropPath = null, posterPath = null,
            showId = o.number("showId"), movieId = o.number("movieId"), episodeId = null, fileId = null,
        ).homeTitle
        else -> error("a lead comes from continue or pick: $o")
    }

    private fun row(o: JsonObject, items: List<JsonObject> = o["items"]?.jsonArray.orEmpty().map { it.jsonObject }): ScreenRow =
        row(o, o.text("id")!!, RowStyle.of(o.text("style")!!) ?: error("no style ${o.text("style")}"), items.map { item(it, RowStyle.of(o.text("style")!!)!!) })

    private fun row(o: JsonObject, id: String, style: RowStyle, items: List<Any>): ScreenRow = ScreenRow(
        id, style, title = id,
        items = items.filterIsInstance<BrowseItem>(),
        episodes = items.filterIsInstance<EpisodeCard>(),
        continueItems = items.filterIsInstance<ContinueItem>(),
        seeAll = o.text("sort")?.let { sort -> RowLink.Library(1, sort = ItemSort.entries.first { it.name.equals(sort, ignoreCase = true) }) },
        listId = if (o.flag("list")) 3L else null,
    )

    private fun item(o: JsonObject, style: RowStyle): Any = when (style) {
        RowStyle.Continue -> continueItem(o)
        RowStyle.Episode -> episodeCard(o)
        RowStyle.Poster, RowStyle.Wide -> browseItem(
            kind = when (o.text("type")) {
                "movie" -> ItemKind.Movie
                "show" -> ItemKind.Show
                else -> ItemKind.Unmatched
            },
            id = o.number("id")!!, tmdbId = o.number("tmdbId"), watched = o.flag("watched"), progress = o.decimal("progress")?.toFloat(),
            subtitle = o.text("subtitle"), runtimeMin = o.whole("runtimeMin"), releaseDate = o.text("releaseDate"), year = o.whole("year"),
            newEpisodeCount = o.whole("newEpisodeCount"), seasonCount = o.whole("seasonCount"), where = where(o.text("server")),
            addedAtMs = o.text("addedAt")?.let { Instant.parse(it).toEpochMilli() },
        )
        RowStyle.Live -> error("Live TV's row has no items")
    }

    private fun continueItem(o: JsonObject): ContinueItem {
        val episode = o.text("type") == "episode"
        return ContinueItem(
            if (episode) ContinueItem.Kind.Episode else ContinueItem.Kind.Movie, "Title", null, null, null, null,
            fileId = nextId++, movieId = o.number("movieId"), showId = o.number("showId"), episodeId = if (episode) nextId++ else null,
            season = o.whole("seasonNumber"), episode = o.whole("episodeNumber"), positionMs = o.number("positionMs") ?: 600_000, durationMs = o.number("durationMs") ?: 3_000_000,
            tmdbId = o.number("tmdbId"), where = where(o.text("server")), next = o.flag("next"), isNew = o.flag("isNew"),
        )
    }

    private fun episodeCard(o: JsonObject): EpisodeCard {
        val hasFile = o.flag("hasFile")
        return EpisodeCard(
            nextId++, o.number("showId")!!, "Show", o.whole("seasonNumber") ?: 1, o.whole("episodeNumber") ?: 1, "Episode", "", o.text("airDate"), null, null, null,
            hasFile, if (hasFile) nextId++ else null, false, watched = o.flag("watched"), runtimeMin = o.whole("runtimeMin"), showTmdbId = o.number("showTmdbId"), where = where(o.text("server")),
        )
    }

    private fun browseItem(
        kind: ItemKind,
        id: Long,
        tmdbId: Long? = null,
        watched: Boolean = false,
        progress: Float? = null,
        subtitle: String? = null,
        runtimeMin: Int? = null,
        releaseDate: String? = null,
        year: Int? = null,
        newEpisodeCount: Int? = null,
        seasonCount: Int? = null,
        where: Where = Where.Here,
        addedAtMs: Long? = null,
    ) = BrowseItem(
        kind, id, 1, "Title $id", year, "", emptyList(), null, null, null, null, false, false, subtitle, watched, progress, null, runtimeMin, releaseDate,
        tmdbId = tmdbId, newEpisodeCount = newEpisodeCount, seasonCount = seasonCount, addedAtMs = addedAtMs, where = where,
    )

    /** The server an item is on: the app's own is the server in use. */
    private fun where(server: String?): Where = server?.takeIf { it != here }?.let { Where(serverId = it, serverName = it) } ?: Where.Here

    /**
     * A card the strip showed before, from its row and its title alone
     * (`type:id@server`): the title in the row it was in, drawn as that row
     * is drawn now.
     */
    private fun keptCard(o: JsonObject, rows: List<ScreenRow>): MoreToWatch {
        val rowId = o.text("row")!!
        val title = o.text("title")!!
        val style = rows.firstOrNull { it.id == rowId }?.style ?: RowStyle.Poster
        if (title == "live") return MoreToWatch(ScreenRow(rowId, RowStyle.Live, rowId), 0)
        val (type, id) = title.substringBefore('@').split(':').let { it[0] to it[1].toLong() }
        val where = where(title.substringAfter('@'))
        val entry: Any = when (style) {
            RowStyle.Continue -> ContinueItem(
                if (type == "show") ContinueItem.Kind.Episode else ContinueItem.Kind.Movie, "Title", null, null, null, null,
                fileId = nextId++, movieId = id.takeIf { type == "movie" }, showId = id.takeIf { type == "show" }, episodeId = null, season = 1, episode = 1,
                positionMs = 600_000, durationMs = 3_000_000, where = where,
            )
            RowStyle.Episode -> EpisodeCard(nextId++, id, "Show", 1, 1, "Episode", "", null, null, null, null, true, nextId++, false, where = where)
            else -> browseItem(if (type == "movie") ItemKind.Movie else if (type == "show") ItemKind.Show else ItemKind.Unmatched, id, where = where)
        }
        return MoreToWatch(row(JsonObject(mapOf()), rowId, style, listOf(entry)), 0)
    }

    /** A card as the cases name it: `type:id@server` with its local id (an episode is its show's), or `live`. */
    private fun MoreToWatch.name(): String {
        fun on(where: Where) = where.serverId ?: here
        return when (row.style) {
            RowStyle.Live -> "live"
            RowStyle.Continue -> row.continueItems[index].let { if (it.kind == ContinueItem.Kind.Episode) "show:${it.showId}@${on(it.where)}" else "movie:${it.movieId}@${on(it.where)}" }
            RowStyle.Episode -> row.episodes[index].let { "show:${it.showId}@${on(it.where)}" }
            RowStyle.Poster, RowStyle.Wide -> row.items[index].let {
                val type = when (it.kind) {
                    ItemKind.Movie -> "movie"
                    ItemKind.Show -> "show"
                    ItemKind.Unmatched -> "file"
                }
                "$type:${it.id}@${on(it.where)}"
            }
        }
    }

    private fun JsonObject.text(key: String): String? = this[key]?.jsonPrimitive?.contentOrNull

    private fun JsonObject.number(key: String): Long? = this[key]?.jsonPrimitive?.longOrNull

    private fun JsonObject.whole(key: String): Int? = this[key]?.jsonPrimitive?.intOrNull

    private fun JsonObject.decimal(key: String): Double? = this[key]?.jsonPrimitive?.doubleOrNull

    private fun JsonObject.flag(key: String): Boolean = this[key]?.jsonPrimitive?.booleanOrNull ?: false
}
