package media.watchmy.client.model

import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** More to watch: one card from each of Home's rows, under the title Home leads with on a TV. */
class MoreToWatchTest {
    private fun cw(fileId: Long, showId: Long?, movieId: Long? = null, tmdb: Long? = null, server: Where = Where.Here) = ContinueItem(
        if (showId != null) ContinueItem.Kind.Episode else ContinueItem.Kind.Movie, "Title $fileId", null, null, null, null,
        fileId = fileId, movieId = movieId, showId = showId, episodeId = showId?.let { it * 10 + fileId }, season = 1, episode = 1,
        positionMs = 600_000, durationMs = 3_000_000, tmdbId = tmdb, where = server,
    )

    private fun item(kind: ItemKind, id: Long, watched: Boolean = false, tmdb: Long? = null, server: Where = Where.Here, subtitle: String? = null) = BrowseItem(
        kind, id, 1, "Title $id", 2024, "", emptyList(), null, null, null, null, false, false, subtitle, watched, null, null, 101, "2026-11-21",
        tmdbId = tmdb, where = server,
    )

    private fun episode(showId: Long, id: Long, hasFile: Boolean = true, watched: Boolean = false) = EpisodeCard(
        id, showId, "Show $showId", 4, 1, "Open Late", "", "2026-11-28", null, null, null, hasFile, id, false, watched, runtimeMin = 48,
    )

    private fun continueRow(vararg items: ContinueItem) = ScreenRow(RowIds.CONTINUE, RowStyle.Continue, "Continue watching", continueItems = items.toList())
    private fun shows(vararg items: BrowseItem) = ScreenRow(RowIds.RECENTLY_ADDED_SHOWS, RowStyle.Poster, "Recently added · TV Shows", items = items.toList())
    private fun movies(vararg items: BrowseItem) = ScreenRow(RowIds.RECENTLY_ADDED_MOVIES, RowStyle.Poster, "Recently added · Movies", items = items.toList())
    private fun aired(vararg items: EpisodeCard) = ScreenRow(RowIds.RECENTLY_AIRED, RowStyle.Episode, "Recently aired", episodes = items.toList())
    private fun released(vararg items: BrowseItem) = ScreenRow(RowIds.RECENTLY_RELEASED, RowStyle.Wide, "Recently released", items = items.toList())
    private val live = ScreenRow(RowIds.LIVE, RowStyle.Live, "On now")
    private fun list(id: Long, vararg items: BrowseItem) = ScreenRow(RowIds.list(id), RowStyle.Poster, "Weekend list", subtitle = "8 of 12", items = items.toList(), listId = id)

    private val lead = cw(1, showId = 100)
    private val show = { id: Long -> item(ItemKind.Show, id) }
    private val movie = { id: Long -> item(ItemKind.Movie, id) }

    private fun List<MoreToWatch>.picked() = map { it.row.id to it.index }

    @Test
    fun `rows in the person's order give a card each, in that order`() {
        val rows = listOf(released(movie(7)), continueRow(cw(2, showId = 200)), shows(show(300)))
        val cards = moreToWatch(lead.homeTitle, rows)
        assertEquals(listOf(RowIds.RECENTLY_RELEASED to 0, RowIds.CONTINUE to 0, RowIds.RECENTLY_ADDED_SHOWS to 0), cards.picked())
        assertEquals(listOf("Recently released", "Continue watching", "Recently added"), cards.map { it.label })

        // Moved up in Edit rows, a row's card moves up; hidden, it isn't sent, and its card goes.
        val moved = moreToWatch(lead.homeTitle, listOf(shows(show(300)), released(movie(7))))
        assertEquals(listOf(RowIds.RECENTLY_ADDED_SHOWS, RowIds.RECENTLY_RELEASED), moved.map { it.row.id })
    }

    @Test
    fun `Continue watching gives the title after the lead's, and the lead's show is on screen already`() {
        // homeLead takes the lead's title out of Continue watching; its show's newest episode is in Recently aired too.
        val rows = listOf(continueRow(cw(2, showId = 200)), aired(episode(100, 1001), episode(400, 4001)))
        val cards = moreToWatch(lead.homeTitle, rows)
        assertEquals(listOf(RowIds.CONTINUE to 0, RowIds.RECENTLY_AIRED to 1), cards.picked())
    }

    @Test
    fun `a show an earlier card shows counts once, whichever episode, and its row gives its next title`() {
        val rows = listOf(continueRow(cw(2, showId = 200)), shows(show(200), show(300)), aired(episode(300, 3001), episode(500, 5001)))
        assertEquals(listOf(RowIds.CONTINUE to 0, RowIds.RECENTLY_ADDED_SHOWS to 1, RowIds.RECENTLY_AIRED to 1), moreToWatch(lead.homeTitle, rows).picked())
    }

    @Test
    fun `the same title on another server is the same title`() {
        val cabin = Where(serverId = "srv-cabin", serverName = "Cabin server")
        val movieLead = cw(1, showId = null, movieId = 9, tmdb = 777)
        val rows = listOf(movies(item(ItemKind.Movie, 55, tmdb = 777, server = cabin), movie(56)))
        assertEquals(listOf(RowIds.RECENTLY_ADDED_MOVIES to 1), moreToWatch(movieLead.homeTitle, rows).picked())
    }

    @Test
    fun `a title that can't be watched from here is passed over, a finished one too`() {
        val rows = listOf(
            aired(episode(600, 6001, hasFile = false), episode(700, 7001, watched = true), episode(800, 8001)),
            list(3, item(ItemKind.Movie, 21, watched = true), movie(22)),
        )
        assertEquals(listOf(RowIds.RECENTLY_AIRED to 2, RowIds.list(3) to 1), moreToWatch(lead.homeTitle, rows).picked())
    }

    @Test
    fun `a row whose titles are all on screen already gives none`() {
        val rows = listOf(shows(show(200)), released(item(ItemKind.Show, 200)), continueRow(cw(3, showId = 100)))
        assertEquals(listOf(RowIds.RECENTLY_ADDED_SHOWS to 0), moreToWatch(lead.homeTitle, rows).picked())
    }

    @Test
    fun `eight at most, so nine rows give eight cards`() {
        val rows = (1L..9L).map { list(it, movie(it * 10)) }
        val cards = moreToWatch(lead.homeTitle, rows)
        assertEquals(MORE_TO_WATCH_MAX, cards.size)
        assertEquals((1L..8L).map { RowIds.list(it) }, cards.map { it.row.id })
    }

    @Test
    fun `with nothing in progress the server's pick leads, and there is no Continue watching card`() {
        val pick = Hero(Hero.Kind.Movie, "Recently added", "The Salt Road", "", "", null, null, null, 9, null, 90)
        val rows = listOf(movies(item(ItemKind.Movie, 9), movie(10)), shows(show(300)))
        val cards = moreToWatch(pick.homeTitle, rows)
        assertEquals("the pick is on screen already", listOf(RowIds.RECENTLY_ADDED_MOVIES to 1, RowIds.RECENTLY_ADDED_SHOWS to 0), cards.picked())
        assertTrue(cards.none { it.row.style == RowStyle.Continue })
    }

    @Test
    fun `Live TV gives a card only where the TV draws its row`() {
        val home = listOf(continueRow(cw(2, showId = 200)), live, shows(show(300)))
        assertEquals(listOf(RowIds.CONTINUE, RowIds.RECENTLY_ADDED_SHOWS), moreToWatch(lead.homeTitle, home.drawn(live = false)).map { it.row.id })
        val drawn = moreToWatch(lead.homeTitle, home.drawn(live = true))
        assertEquals(listOf(RowIds.CONTINUE, RowIds.LIVE, RowIds.RECENTLY_ADDED_SHOWS), drawn.map { it.row.id })
        assertEquals("live", drawn[1].key)
    }

    @Test
    fun `a row that arrives late adds its card at the end, and the cards before keep their places`() {
        val first = moreToWatch(lead.homeTitle, listOf(continueRow(cw(2, showId = 200)), shows(show(300))))
        // Live TV's channels come in, and its row is drawn before the shows: its card joins at the end.
        val later = moreToWatch(lead.homeTitle, listOf(continueRow(cw(2, showId = 200)), live, shows(show(300))), before = first)
        assertEquals(listOf(RowIds.CONTINUE, RowIds.RECENTLY_ADDED_SHOWS, RowIds.LIVE), later.map { it.row.id })

        // Another server's title joins a row at its front: the card on screen stays as it is.
        val merged = moreToWatch(lead.homeTitle, listOf(continueRow(cw(2, showId = 200)), live, shows(show(900), show(300))), before = later)
        assertEquals(listOf(RowIds.CONTINUE to 0, RowIds.RECENTLY_ADDED_SHOWS to 1, RowIds.LIVE to 0), merged.picked())
    }

    @Test
    fun `a card whose title took the lead gives way to the row's next, in the same place`() {
        val before = moreToWatch(lead.homeTitle, listOf(continueRow(cw(2, showId = 200), cw(3, showId = 300)), shows(show(400))))
        // Remove from Continue watching: the second title leads now, and leaves the row.
        val after = moreToWatch(cw(2, showId = 200).homeTitle, listOf(continueRow(cw(3, showId = 300)), shows(show(400))), before = before)
        assertEquals(listOf(RowIds.CONTINUE, RowIds.RECENTLY_ADDED_SHOWS), after.map { it.row.id })
        assertEquals(3L, after[0].row.continueItems[after[0].index].fileId)
    }

    @Test
    fun `no rows with anything leave the lead standing alone`() {
        assertEquals(emptyList<MoreToWatch>(), moreToWatch(lead.homeTitle, emptyList()))
        assertEquals(emptyList<MoreToWatch>(), moreToWatch(lead.homeTitle, listOf(continueRow(), shows()).drawn(live = false)))
    }

    @Test
    fun `each card says what it is, as its row would`() {
        val today = LocalDate.parse("2026-11-29")
        assertEquals("S04 E01 · aired yesterday · 48 min", episode(300, 3001).moreToWatchLine(today))
        assertEquals("Out Nov 21 · 1 h 41 min", movie(7).moreToWatchLine(released()))
        assertEquals("1 h 41 min · added today", item(ItemKind.Movie, 8, subtitle = "added today").moreToWatchLine(movies()))
        assertEquals("2024 · 1 h 41 min", movie(9).moreToWatchLine(list(3)))
        assertEquals(
            "2 new episodes · S03 E07 · added today",
            item(ItemKind.Show, 300, subtitle = "S03 E07 · added today").copy(newEpisodeCount = 2).moreToWatchLine(shows()),
        )
        val cabin = Where(serverId = "srv-cabin", serverName = "Cabin server")
        assertEquals("1 h 41 min · On Cabin", item(ItemKind.Movie, 8, server = cabin).moreToWatchLine(movies()))
    }
}
